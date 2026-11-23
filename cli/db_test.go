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

// foreignDB creates another program's SQLite database and returns its path.
func foreignDB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "other-app.db")
	raw, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, err = raw.ExecContext(t.Context(), `CREATE TABLE notes (id INTEGER PRIMARY KEY, body TEXT)`)
	require.NoError(t, errors.Join(err, raw.Close()))
	return path
}

// content returns what the file at path holds.
func content(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Clean(path))
	require.NoError(t, err)
	return string(b)
}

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

	a, b := tree(t, "a.jpg"), tree(t, "b.jpg", "c.mp4", "d.mp4", "notes.txt")
	_, _, err = g.run("scan", a, b)
	require.NoError(t, err)
	stdout, _, err = g.run("db", "info")
	require.NoError(t, err)
	out := squeeze(stdout)
	assert.Contains(t, out, "\nsize ")
	assert.Contains(t, out, "ROOT PHOTOS VIDEOS UNDATED SCANNED\n")
	assert.Contains(t, out, a+" 1 0 0 ")
	assert.Contains(t, out, b+" 1 2 2 ")
	assert.Zero(t, g.loads, "--db needs no config file")
}

func TestDBInfo_anotherProgramsDatabase(t *testing.T) {
	t.Parallel()
	g := newGpaudit(t)
	g.db = foreignDB(t)
	before := content(t, g.db)
	for _, args := range [][]string{{"db", "info"}, {"scan", tree(t, "a.jpg")}} {
		_, _, err := g.run(args...)
		require.ErrorContains(t, err, "not a gpaudit database", "%v", args)
		assert.Equal(t, before, content(t, g.db), "%v", args)
	}
}

func TestDBInfo_imports(t *testing.T) {
	t.Parallel()
	g := newGpaudit(t)
	export := takeoutTree(t, "a.jpg", "a.jpg.json", "lost.mp4.json", "gpaudit-2023-10/b.jpg", "gpaudit-2023-10/b.jpg.json")
	_, _, err := g.run("import", export, "--incomplete")
	require.NoError(t, err)

	stdout, _, err := g.run("db", "info")
	require.NoError(t, err)
	out := squeeze(stdout)
	assert.Contains(t, out, "No roots are registered.\nnext: gpaudit scan DIR\n\n", "imports are shown without roots")
	assert.Contains(t, out, "IMPORT SOURCE COVERS ITEMS SIDECAR-ONLY UNPAIRED UNREADABLE IMPORTED\n")
	assert.Contains(t, out, "1 "+export+" 2023-10 2 1 0 0 ")

	_, _, err = g.run("scan", tree(t, "c.jpg"))
	require.NoError(t, err)
	stdout, _, err = g.run("db", "info")
	require.NoError(t, err)
	out = squeeze(stdout)
	assert.Contains(t, out, "ROOT PHOTOS VIDEOS UNDATED SCANNED\n")
	assert.Contains(t, out, "1 "+export+" 2023-10 2 1 0 0 ")

	empty := newGpaudit(t)
	stdout, _, err = empty.run("db", "info")
	require.NoError(t, err)
	assert.Contains(t, stdout, "No exports are imported.\nnext: gpaudit import DIR\n")
}
