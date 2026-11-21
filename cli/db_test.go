package cli_test

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDB_groups(t *testing.T) {
	t.Parallel()
	g := newGpaudit(t)
	stdout, _, err := g.run("db")
	require.NoError(t, err)
	assert.Contains(t, stdout, "\n  gpaudit db [command]\n")
	_, _, err = g.run("db", "bogus")
	require.ErrorContains(t, err, `unknown command "bogus" for "gpaudit db"`)
	_, _, err = g.run("db", "forget", "bogus")
	require.ErrorContains(t, err, `unknown command "bogus" for "gpaudit db forget"`)
}

func TestDBInfo(t *testing.T) {
	t.Parallel()
	g := newGpaudit(t)
	stdout, _, err := g.run("db", "info")
	require.NoError(t, err)
	assert.Contains(t, squeeze(stdout), "database "+g.db+" (--db flag)\n")
	assert.Contains(t, stdout, "No roots are registered.")

	a, b := tree(t, "a.jpg"), tree(t, "b.jpg", "c.mp4", "d.mp4")
	_, _, err = g.run("scan", a, b)
	require.NoError(t, err)
	stdout, _, err = g.run("db", "info")
	require.NoError(t, err)
	out := squeeze(stdout)
	assert.Contains(t, out, "\nsize ")
	assert.Contains(t, out, "ROOT PHOTOS VIDEOS UNDATED SCANNED\n")
	assert.Contains(t, out, a+" 1 0 0 ")
	assert.Contains(t, out, b+" 1 2 2 ")
}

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
		b, err := os.ReadFile(filepath.Clean(taken))
		require.NoError(t, err)
		assert.Equal(t, "keep", string(b))
	})
	t.Run("a failed config save leaves the database where it was", func(t *testing.T) {
		g := newConfigured(t)
		_, _, err := g.run("scan", tree(t, "a.jpg"))
		require.NoError(t, err)
		const readOnly, writable = 0o500, 0o700
		require.NoError(t, os.MkdirAll(g.configDir, writable))
		require.NoError(t, os.Chmod(g.configDir, readOnly))
		t.Cleanup(func() { assert.NoError(t, os.Chmod(g.configDir, writable)) })
		target := filepath.Join(t.TempDir(), "moved.db")

		_, _, err = g.run("db", "move", target)
		require.ErrorContains(t, err, "save database location")
		assert.NoFileExists(t, target)
		assert.Empty(t, g.configFile())
		assert.Len(t, g.roots(), 1)
	})
	t.Run("into a directory that does not exist", func(t *testing.T) {
		g := newConfigured(t)
		_, _, err := g.run("scan", tree(t, "a.jpg"))
		require.NoError(t, err)
		_, _, err = g.run("db", "move", filepath.Join(t.TempDir(), "missing", "x.db"))
		require.ErrorContains(t, err, "missing does not exist")
		assert.Len(t, g.roots(), 1)
	})
}

func TestDBForgetRoot(t *testing.T) {
	t.Parallel()
	setup := func(t *testing.T) (*gpaudit, string, string) {
		t.Helper()
		g := newGpaudit(t)
		gone, kept := tree(t, "a.jpg", "b.jpg"), tree(t, "c.jpg")
		_, _, err := g.run("scan", gone, kept)
		require.NoError(t, err)
		return g, gone, kept
	}
	t.Run("refuses without a terminal or --yes", func(t *testing.T) {
		t.Parallel()
		g, gone, _ := setup(t)
		_, _, err := g.run("db", "forget", "root", gone)
		require.ErrorContains(t, err, "Forget "+gone+" and its 2 indexed files? standard input is not a terminal, so pass --yes to confirm")
		assert.Len(t, g.roots(), 2)
	})
	t.Run("an interactive no changes nothing", func(t *testing.T) {
		t.Parallel()
		g, gone, _ := setup(t)
		g.stdin, g.stdinTTY = "n\n", true
		stdout, stderr, err := g.run("db", "forget", "root", gone)
		require.NoError(t, err)
		assert.Equal(t, "Forget "+gone+" and its 2 indexed files? [y/N] ", stderr)
		assert.Equal(t, "Nothing changed.\n", stdout)
		assert.Len(t, g.roots(), 2)
	})
	t.Run("an interactive yes forgets", func(t *testing.T) {
		t.Parallel()
		g, gone, kept := setup(t)
		g.stdin, g.stdinTTY = "yes\n", true
		stdout, _, err := g.run("db", "forget", "root", gone)
		require.NoError(t, err)
		assert.Equal(t, "Forgot "+gone+" and its 2 files\n", stdout)
		assert.Equal(t, []string{kept}, rootPaths(g.roots()))
	})
	t.Run("--yes forgets a root whose directory is gone", func(t *testing.T) {
		t.Parallel()
		g, gone, kept := setup(t)
		require.NoError(t, os.RemoveAll(gone))
		_, _, err := g.run("db", "forget", "root", gone+"/", "--yes")
		require.NoError(t, err)
		assert.Equal(t, []string{kept}, rootPaths(g.roots()))
	})
	t.Run("an unknown root", func(t *testing.T) {
		t.Parallel()
		g, gone, _ := setup(t)
		_, _, err := g.run("db", "forget", "root", filepath.Join(gone, "sub"), "--yes")
		require.ErrorContains(t, err, "is not a registered root")
	})
}

func TestDBReset(t *testing.T) {
	t.Parallel()
	setup := func(t *testing.T) *gpaudit {
		t.Helper()
		g := newGpaudit(t)
		_, _, err := g.run("scan", tree(t, "a.jpg"))
		require.NoError(t, err)
		return g
	}
	t.Run("refuses without a terminal or --yes", func(t *testing.T) {
		t.Parallel()
		g := setup(t)
		_, _, err := g.run("db", "reset")
		require.ErrorContains(t, err, "pass --yes to confirm")
		assert.Len(t, g.roots(), 1)
	})
	t.Run("an interactive no changes nothing", func(t *testing.T) {
		t.Parallel()
		g := setup(t)
		g.stdin, g.stdinTTY = "\n", true
		stdout, _, err := g.run("db", "reset")
		require.NoError(t, err)
		assert.Equal(t, "Nothing changed.\n", stdout)
		assert.Len(t, g.roots(), 1)
	})
	t.Run("an interactive yes resets", func(t *testing.T) {
		t.Parallel()
		g := setup(t)
		g.stdin, g.stdinTTY = "y\n", true
		_, _, err := g.run("db", "reset")
		require.NoError(t, err)
		assert.Empty(t, g.roots())
	})
	t.Run("--yes resets a newer schema and removes a leftover journal", func(t *testing.T) {
		t.Parallel()
		g := setup(t)
		raw, err := sql.Open("sqlite", g.db)
		require.NoError(t, err)
		_, err = raw.ExecContext(t.Context(), `INSERT INTO goose_db_version (version_id, is_applied) VALUES (7, 1)`)
		require.NoError(t, errors.Join(err, raw.Close()))
		_, _, err = g.run("db", "info")
		require.ErrorContains(t, err, "database schema version 7 is newer")
		require.NoError(t, os.WriteFile(g.db+"-journal", []byte("leftover"), 0o600))

		stdout, _, err := g.run("db", "reset", "--yes")
		require.NoError(t, err)
		assert.Contains(t, stdout, "Reset the database at "+g.db)
		assert.NoFileExists(t, g.db+"-journal")
		assert.Empty(t, g.roots())
	})
}

func TestDBReset_configuredDatabaseMissing(t *testing.T) {
	g := newConfigured(t)
	_, _, err := g.run("scan", tree(t, "a.jpg"))
	require.NoError(t, err)
	_, _, err = g.run("db", "move", t.TempDir())
	require.NoError(t, err)
	moved := g.path()
	require.NoError(t, os.Remove(moved))

	for _, args := range [][]string{{"db", "reset", "--yes"}, {"db", "info"}, {"scan"}} {
		_, _, err := g.run(args...)
		require.ErrorContains(t, err, "database "+moved+", set in ")
		assert.NoFileExists(t, moved)
	}
}
