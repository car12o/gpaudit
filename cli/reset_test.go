package cli_test

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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
		g.stdin, g.terminal = "\n", true
		stdout, _, err := g.run("db", "reset")
		require.NoError(t, err)
		assert.Equal(t, "Nothing changed.\n", stdout)
		assert.Len(t, g.roots(), 1)
	})
	t.Run("an interactive yes resets", func(t *testing.T) {
		t.Parallel()
		g := setup(t)
		g.stdin, g.terminal = "y\n", true
		_, _, err := g.run("db", "reset")
		require.NoError(t, err)
		assert.Empty(t, g.roots())
	})
	t.Run("a run canceled at the question changes nothing", func(t *testing.T) {
		t.Parallel()
		g := setup(t)
		// A terminal at which nothing is typed: the read never returns.
		unanswered, typing := io.Pipe()
		t.Cleanup(func() { assert.NoError(t, typing.Close()) })
		g.input, g.terminal = unanswered, true
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, _, err := g.runContext(ctx, "db", "reset")
		require.ErrorIs(t, err, context.Canceled)
		assert.Len(t, g.roots(), 1)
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
	t.Run("a refused reset of a new location creates nothing", func(t *testing.T) {
		t.Parallel()
		g := newGpaudit(t)
		g.db = filepath.Join(t.TempDir(), "new", "gpaudit.db")
		g.stdin, g.terminal = "n\n", true
		_, _, err := g.run("db", "reset")
		require.NoError(t, err)
		assert.NoDirExists(t, filepath.Dir(g.db))

		_, _, err = g.run("db", "reset", "--yes")
		require.NoError(t, err)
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

func TestDBReset_questionNamesImports(t *testing.T) {
	t.Parallel()
	g := newGpaudit(t)
	_, _, err := g.run("scan", tree(t, "a.jpg"))
	require.NoError(t, err)
	g.stdin, g.terminal = "n\n", true
	_, stderr, err := g.run("db", "reset")
	require.NoError(t, err)
	assert.Equal(t, "Replace the database at "+g.db+" with an empty one? "+
		"Its imports are lost, and cannot be rebuilt once their exports are deleted. [y/N] ", stderr)
}
