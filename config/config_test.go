package config_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/car12o/gpaudit/config"
)

// env points the XDG directories at a temporary home and returns the config
// file path and the default database path.
func env(t *testing.T) (configFile, defaultDB string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "cfg"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	return filepath.Join(home, "cfg", "gpaudit", "config.json"), filepath.Join(home, "data", "gpaudit", "gpaudit.db")
}

func writeConfig(t *testing.T, file, body string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(file), 0o700))
	require.NoError(t, os.WriteFile(file, []byte(body), 0o600))
}

func TestConfig_Location(t *testing.T) {
	configFile, defaultDB := env(t)
	t.Chdir(t.TempDir())
	wd, err := os.Getwd()
	require.NoError(t, err)

	empty, err := config.Load()
	require.NoError(t, err)
	assert.Equal(t, configFile, empty.File())

	writeConfig(t, configFile, `{"db": "/moved/gpaudit.db"}`)
	saved, err := config.Load()
	require.NoError(t, err)

	tests := []struct {
		name       string
		cfg        config.Config
		flag       string
		wantPath   string
		wantSource config.Source
	}{
		{name: "default", cfg: empty, wantPath: defaultDB, wantSource: config.SourceDefault},
		{name: "config", cfg: saved, wantPath: "/moved/gpaudit.db", wantSource: config.SourceConfig},
		{name: "flag over config", cfg: saved, flag: "/flag/x.db", wantPath: "/flag/x.db", wantSource: config.SourceFlag},
		{name: "relative flag", cfg: empty, flag: "x.db", wantPath: filepath.Join(wd, "x.db"), wantSource: config.SourceFlag},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			loc, err := tt.cfg.Location(tt.flag)
			require.NoError(t, err)
			assert.Equal(t, tt.wantPath, loc.Path)
			assert.Equal(t, tt.wantSource, loc.Source)
		})
	}
}

func TestLoad_defaultWithoutXDGDataHome(t *testing.T) {
	env(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", "")
	cfg, err := config.Load()
	require.NoError(t, err)
	loc, err := cfg.Location("")
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(home, ".local", "share", "gpaudit", "gpaudit.db"), loc.Path)
}

func TestLoad_invalid(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		wantErr string
	}{
		{name: "malformed", body: `{"db": `, wantErr: "config %s: "},
		{name: "relative location", body: `{"db": "x.db"}`, wantErr: `config %s: db "x.db" is not an absolute path`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			configFile, _ := env(t)
			writeConfig(t, configFile, tt.body)
			_, err := config.Load()
			assert.ErrorContains(t, err, fmt.Sprintf(tt.wantErr, configFile))
		})
	}
}

func TestLocation_Prepare(t *testing.T) {
	configFile, defaultDB := env(t)
	flagDB := filepath.Join(t.TempDir(), "new", "dir", "x.db")
	configured := filepath.Join(t.TempDir(), "unmounted", "gpaudit.db")
	writeConfig(t, configFile, `{"db": "`+configured+`"}`)
	saved, err := config.Load()
	require.NoError(t, err)

	t.Run("configured location missing", func(t *testing.T) {
		loc, err := saved.Location("")
		require.NoError(t, err)
		_, err = loc.Prepare()
		require.ErrorContains(t, err, "database "+configured+", set in "+configFile+", does not exist")
		assert.NoDirExists(t, filepath.Dir(configured))
	})
	t.Run("flag location creatable", func(t *testing.T) {
		loc, err := saved.Location(flagDB)
		require.NoError(t, err)
		exists, err := loc.Prepare()
		require.NoError(t, err)
		assert.False(t, exists)
		assert.DirExists(t, filepath.Dir(flagDB))
	})
	t.Run("default location creatable", func(t *testing.T) {
		require.NoError(t, os.Remove(configFile))
		cfg, err := config.Load()
		require.NoError(t, err)
		loc, err := cfg.Location("")
		require.NoError(t, err)
		exists, err := loc.Prepare()
		require.NoError(t, err)
		assert.False(t, exists)
		assert.DirExists(t, filepath.Dir(defaultDB))
	})
	t.Run("existing database", func(t *testing.T) {
		require.NoError(t, os.WriteFile(flagDB, nil, 0o600))
		loc, err := saved.Location(flagDB)
		require.NoError(t, err)
		exists, err := loc.Prepare()
		require.NoError(t, err)
		assert.True(t, exists)
	})
}

func TestConfig_SaveDB(t *testing.T) {
	configFile, _ := env(t)
	cfg, err := config.Load()
	require.NoError(t, err)

	require.NoError(t, cfg.SaveDB("/first/gpaudit.db"))
	reloaded, err := config.Load()
	require.NoError(t, err)
	loc, err := reloaded.Location("")
	require.NoError(t, err)
	assert.Equal(t, "/first/gpaudit.db", loc.Path)
	assert.Equal(t, config.SourceConfig, loc.Source)

	t.Run("failed save leaves the previous config", func(t *testing.T) {
		dir := filepath.Dir(configFile)
		const readOnly, writable = 0o500, 0o700
		require.NoError(t, os.Chmod(dir, readOnly))
		t.Cleanup(func() { assert.NoError(t, os.Chmod(dir, writable)) })

		require.Error(t, cfg.SaveDB("/second/gpaudit.db"))
		b, err := os.ReadFile(filepath.Clean(configFile))
		require.NoError(t, err)
		assert.JSONEq(t, `{"db": "/first/gpaudit.db"}`, string(b))
		entries, err := os.ReadDir(dir)
		require.NoError(t, err)
		assert.Len(t, entries, 1, "no temporary file left behind")
	})
	t.Run("relative path refused", func(t *testing.T) {
		assert.ErrorContains(t, cfg.SaveDB("x.db"), "not an absolute path")
	})
}

func TestSource_String(t *testing.T) {
	assert.Equal(t, "--db flag", config.SourceFlag.String())
	assert.Equal(t, "config file", config.SourceConfig.String())
	assert.Equal(t, "default", config.SourceDefault.String())
}
