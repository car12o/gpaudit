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

	empty, err := config.Load()
	require.NoError(t, err)
	loc := empty.Location()
	assert.Equal(t, defaultDB, loc.Path)
	assert.Equal(t, config.SourceDefault, loc.Source)

	writeConfig(t, configFile, `{"db": "/moved/gpaudit.db"}`)
	saved, err := config.Load()
	require.NoError(t, err)
	loc = saved.Location()
	assert.Equal(t, "/moved/gpaudit.db", loc.Path)
	assert.Equal(t, config.SourceConfig, loc.Source)
}

func TestAtFlag(t *testing.T) {
	t.Chdir(t.TempDir())
	wd, err := os.Getwd()
	require.NoError(t, err)
	tests := []struct {
		name string
		flag string
		want string
	}{
		{name: "absolute", flag: "/flag/x.db", want: "/flag/x.db"},
		{name: "relative", flag: "x.db", want: filepath.Join(wd, "x.db")},
		{name: "cleaned", flag: "/flag/./sub/../x.db", want: "/flag/x.db"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			loc, err := config.AtFlag(tt.flag)
			require.NoError(t, err)
			assert.Equal(t, tt.want, loc.Path)
			assert.Equal(t, config.SourceFlag, loc.Source)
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
	assert.Equal(t, filepath.Join(home, ".local", "share", "gpaudit", "gpaudit.db"), cfg.Location().Path)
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

func TestLocation_Find(t *testing.T) {
	configFile, defaultDB := env(t)
	flagDB := filepath.Join(t.TempDir(), "new", "dir", "x.db")
	configured := filepath.Join(t.TempDir(), "unmounted", "gpaudit.db")
	writeConfig(t, configFile, `{"db": "`+configured+`"}`)
	saved, err := config.Load()
	require.NoError(t, err)
	// creatable asserts that loc holds no database, that looking for one
	// creates nothing, and that CreateDir makes a private directory for one.
	creatable := func(t *testing.T, loc config.Location) {
		t.Helper()
		exists, err := loc.Find()
		require.NoError(t, err)
		assert.False(t, exists)
		assert.NoDirExists(t, filepath.Dir(loc.Path), "Find creates nothing")
		require.NoError(t, loc.CreateDir())
		info, err := os.Stat(filepath.Dir(loc.Path))
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o700), info.Mode().Perm())
	}

	t.Run("configured location missing", func(t *testing.T) {
		_, err := saved.Location().Find()
		require.ErrorContains(t, err, "database "+configured+", set in "+configFile+", does not exist")
		assert.NoDirExists(t, filepath.Dir(configured))
	})
	t.Run("flag location creatable", func(t *testing.T) {
		loc, err := config.AtFlag(flagDB)
		require.NoError(t, err)
		creatable(t, loc)
	})
	t.Run("default location creatable", func(t *testing.T) {
		require.NoError(t, os.Remove(configFile))
		cfg, err := config.Load()
		require.NoError(t, err)
		loc := cfg.Location()
		assert.Equal(t, defaultDB, loc.Path)
		creatable(t, loc)
	})
	t.Run("existing database", func(t *testing.T) {
		require.NoError(t, os.WriteFile(flagDB, nil, 0o600))
		loc, err := config.AtFlag(flagDB)
		require.NoError(t, err)
		exists, err := loc.Find()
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
	loc := reloaded.Location()
	assert.Equal(t, "/first/gpaudit.db", loc.Path)
	assert.Equal(t, config.SourceConfig, loc.Source)

	t.Run("failed save leaves the previous config", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root writes to a read-only directory")
		}
		dir := filepath.Dir(configFile)
		const readOnly, writable = 0o500, 0o700
		require.NoError(t, os.Chmod(dir, readOnly))                      //nolint:gosec // G302: a directory needs its execute bit
		t.Cleanup(func() { assert.NoError(t, os.Chmod(dir, writable)) }) //nolint:gosec // G302: a directory needs its execute bit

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
