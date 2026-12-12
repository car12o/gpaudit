package cli_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDBMove(t *testing.T) {
	t.Run("moves the database and remembers it", func(t *testing.T) {
		g := newConfigured(t)
		root := tree(t, "a.jpg", "b.mp4")
		_, _, err := g.run("scan", root)
		require.NoError(t, err)
		old := g.path()
		target := t.TempDir()

		stdout, _, err := g.run("db", "move", target)
		require.NoError(t, err)
		moved := filepath.Join(target, "gpaudit.db")
		assert.Contains(t, stdout, "Moved the database to "+moved)
		assert.JSONEq(t, `{"db": "`+moved+`"}`, g.configFile())
		assert.NoFileExists(t, old)
		assert.Equal(t, moved, g.path())

		stdout, _, err = g.run("db", "info")
		require.NoError(t, err)
		assert.Contains(t, squeeze(stdout), "database "+moved+" (config file)\n")
		assert.Contains(t, squeeze(stdout), root+" 1 1 1 ")
	})
	t.Run("onto an existing file changes nothing", func(t *testing.T) {
		g := newConfigured(t)
		_, _, err := g.run("scan", tree(t, "a.jpg"))
		require.NoError(t, err)
		taken := filepath.Join(t.TempDir(), "taken.db")
		require.NoError(t, os.WriteFile(taken, []byte("keep"), 0o600))

		_, _, err = g.run("db", "move", taken)
		require.ErrorContains(t, err, "file already exists")
		assert.Empty(t, g.configFile())
		assert.FileExists(t, g.path())
		assert.Len(t, g.roots(), 1)
		assert.Equal(t, "keep", content(t, taken))
	})
	t.Run("a failed config save leaves the database where it was", func(t *testing.T) {
		skipAsRoot(t)
		g := newConfigured(t)
		_, _, err := g.run("scan", tree(t, "a.jpg"))
		require.NoError(t, err)
		const readOnly, writable = 0o500, 0o700
		require.NoError(t, os.MkdirAll(g.configDir, writable))
		require.NoError(t, os.Chmod(g.configDir, readOnly))                      //nolint:gosec // G302: a directory needs its execute bit
		t.Cleanup(func() { assert.NoError(t, os.Chmod(g.configDir, writable)) }) //nolint:gosec // G302: a directory needs its execute bit
		target := filepath.Join(t.TempDir(), "moved.db")

		_, _, err = g.run("db", "move", target)
		require.ErrorContains(t, err, "save database location")
		assert.NoFileExists(t, target)
		assert.Empty(t, g.configFile())
		assert.Len(t, g.roots(), 1)
	})
	refused := []struct {
		name    string
		target  func(t *testing.T, g *gpaudit) string
		wantErr string
	}{
		{
			name: "into a directory that does not exist",
			target: func(t *testing.T, _ *gpaudit) string {
				t.Helper()
				return filepath.Join(t.TempDir(), "missing", "x.db")
			},
			wantErr: "missing does not exist",
		},
		{
			name: "below a file",
			target: func(t *testing.T, _ *gpaudit) string {
				t.Helper()
				file := filepath.Join(t.TempDir(), "file")
				require.NoError(t, os.WriteFile(file, nil, 0o600))
				return filepath.Join(file, "x.db")
			},
			wantErr: "file is not a directory",
		},
		{
			name:    "to where it already is",
			target:  func(_ *testing.T, g *gpaudit) string { return filepath.Dir(g.path()) },
			wantErr: "the database is already at ",
		},
	}
	for _, tt := range refused {
		t.Run(tt.name, func(t *testing.T) {
			g := newConfigured(t)
			_, _, err := g.run("scan", tree(t, "a.jpg"))
			require.NoError(t, err)
			_, _, err = g.run("db", "move", tt.target(t, g))
			require.ErrorContains(t, err, tt.wantErr)
			assert.Empty(t, g.configFile())
			assert.Len(t, g.roots(), 1)
		})
	}
	t.Run("with --db is refused", func(t *testing.T) {
		g := newConfigured(t)
		_, _, err := g.run("scan", tree(t, "a.jpg"))
		require.NoError(t, err)
		trial := filepath.Join(t.TempDir(), "trial.db")
		_, _, err = g.run("--db", trial, "scan", tree(t, "b.jpg"))
		require.NoError(t, err)
		target := filepath.Join(t.TempDir(), "kept.db")

		_, _, err = g.run("--db", trial, "db", "move", target)
		require.ErrorContains(t, err, "db move moves the configured database, so it cannot be combined with --db")
		assert.Empty(t, g.configFile(), "the configured database stays the one in use")
		assert.FileExists(t, trial)
		assert.NoFileExists(t, target)
	})
}
