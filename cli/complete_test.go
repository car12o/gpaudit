package cli_test

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// complete returns the completions gpaudit offers for args, the last of which is the word being typed.
func (g *gpaudit) complete(args ...string) string {
	g.t.Helper()
	stdout, _, err := g.run(append([]string{"__complete"}, args...)...)
	require.NoError(g.t, err)
	return stdout
}

func TestCompletion(t *testing.T) {
	t.Parallel()
	g := newGpaudit(t)
	a, b := tree(t, "a.jpg"), tree(t, "b.jpg")
	export := takeoutTree(t, "gpaudit-2023-10/a.jpg", "gpaudit-2023-10/a.jpg.json")
	_, _, err := g.run("scan", a, b)
	require.NoError(t, err)
	_, _, err = g.run("import", export)
	require.NoError(t, err)

	roots := a + "\n" + b + "\n:4\n"
	assert.Equal(t, roots, g.complete("list", "missing", "--root", ""))
	assert.Equal(t, roots, g.complete("db", "forget", "root", ""))
	assert.Equal(t, ":4\n", g.complete("db", "forget", "root", a, ""), "one DIR only")
	assert.Equal(t, "1\t"+export+" (2023-10)\n:4\n", g.complete("db", "forget", "import", ""))
}

func TestCompletion_writesNothing(t *testing.T) {
	t.Parallel()
	t.Run("a missing database", func(t *testing.T) {
		t.Parallel()
		g := newGpaudit(t)
		assert.Equal(t, ":4\n", g.complete("db", "forget", "import", ""))
		assert.Equal(t, ":4\n", g.complete("list", "missing", "--root", ""))
		assert.NoFileExists(t, g.db)
	})
	t.Run("a database at the previous schema", func(t *testing.T) {
		t.Parallel()
		g := newGpaudit(t)
		g.db = schema1DB(t)
		assert.Equal(t, ":4\n", g.complete("db", "forget", "root", ""))
		assert.Equal(t, ":4\n", g.complete("db", "forget", "import", ""))
		conn, err := sql.Open("sqlite", g.db)
		require.NoError(t, err)
		var version int64
		scanErr := conn.QueryRowContext(t.Context(), `SELECT MAX(version_id) FROM goose_db_version`).Scan(&version)
		require.NoError(t, errors.Join(scanErr, conn.Close()))
		assert.Equal(t, int64(1), version, "it is not migrated")
	})
}

// schema1DB creates a database that only the first migration built, as the
// previous release left it, holding one root, and returns its path.
func schema1DB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gpaudit.db")
	first, err := os.ReadFile(filepath.Join("..", "index", "migrations", "0001_schema.sql"))
	require.NoError(t, err)
	conn, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	p, err := goose.NewProvider(goose.DialectSQLite3, conn, fstest.MapFS{"0001_schema.sql": {Data: first}}, goose.WithDisableGlobalRegistry(true))
	require.NoError(t, err)
	_, err = p.Up(t.Context())
	require.NoError(t, err)
	_, err = conn.ExecContext(t.Context(), `INSERT INTO root (path, scanned_at) VALUES ('/r', '2026-11-21T20:00:00Z')`)
	require.NoError(t, errors.Join(err, conn.Close()))
	return path
}
