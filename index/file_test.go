package index_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/car12o/gpaudit/index"
	"github.com/car12o/gpaudit/media"
)

// populated creates a database holding one root with one photo and one other
// file, closes it, and returns its path.
func populated(t *testing.T) string {
	t.Helper()
	db, path := newDB(t)
	apply(t, db, index.Scan{
		Root: "/r", ScannedAt: time.Date(2026, 11, 21, 20, 0, 0, 0, time.UTC),
		Put:   []media.File{{Path: "/r/a.jpg", Kind: media.KindPhoto, Model: "6300"}},
		Other: []index.Entry{{Path: "/r/notes.txt"}},
	})
	require.NoError(t, db.Close())
	return path
}

// roots returns the roots of the database at path.
func roots(t *testing.T, path string) []index.Root {
	t.Helper()
	db, err := index.Open(t.Context(), path)
	require.NoError(t, err)
	defer func() { assert.NoError(t, db.Close()) }()
	roots, err := db.Roots(t.Context())
	require.NoError(t, err)
	return roots
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	src, err := os.Open(filepath.Clean(from))
	require.NoError(t, err)
	dst, err := os.Create(filepath.Clean(to))
	require.NoError(t, err)
	_, err = io.Copy(dst, src)
	require.NoError(t, errors.Join(err, src.Close(), dst.Close()))
}

func TestCopy(t *testing.T) {
	t.Parallel()
	from := populated(t)
	ctx := t.Context()

	t.Run("copies every row", func(t *testing.T) {
		t.Parallel()
		to := filepath.Join(t.TempDir(), "copy.db")
		require.NoError(t, index.Copy(ctx, from, to))
		assert.Equal(t, roots(t, from), roots(t, to))
		assert.Equal(t, "6300", rawQuery[string](t, to, `SELECT model FROM local_file WHERE path = '/r/a.jpg'`))
		info, err := os.Stat(to)
		require.NoError(t, err)
		assert.Equal(t, fs.FileMode(0o600), info.Mode().Perm())
	})
	t.Run("refuses an existing target", func(t *testing.T) {
		t.Parallel()
		to := filepath.Join(t.TempDir(), "taken.db")
		require.NoError(t, os.WriteFile(to, []byte("keep"), 0o600))
		require.ErrorIs(t, index.Copy(ctx, from, to), fs.ErrExist)
		b, err := os.ReadFile(filepath.Clean(to))
		require.NoError(t, err)
		assert.Equal(t, "keep", string(b))
	})
	t.Run("copies a newer schema without migrating it", func(t *testing.T) {
		t.Parallel()
		newer, path := newDB(t)
		require.NoError(t, newer.Close())
		_ = rawQuery[int64](t, path, `INSERT INTO goose_db_version (version_id, is_applied) VALUES (7, 1) RETURNING version_id`)
		to := filepath.Join(t.TempDir(), "copy.db")
		require.NoError(t, index.Copy(ctx, path, to))
		assert.Equal(t, int64(7), rawQuery[int64](t, to, `SELECT MAX(version_id) FROM goose_db_version`))
	})
	t.Run("missing source", func(t *testing.T) {
		t.Parallel()
		to := filepath.Join(t.TempDir(), "copy.db")
		require.ErrorIs(t, index.Copy(ctx, filepath.Join(t.TempDir(), "none.db"), to), fs.ErrNotExist)
		assert.NoFileExists(t, to)
	})
	t.Run("a copy that fails leaves no file, and no journal that was there", func(t *testing.T) {
		t.Parallel()
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		to := filepath.Join(t.TempDir(), "copy.db")
		require.NoError(t, os.WriteFile(to+"-journal", []byte("not this copy's"), 0o600))
		require.ErrorIs(t, index.Copy(canceled, from, to), context.Canceled)
		assert.NoFileExists(t, to)
		assert.FileExists(t, to+"-journal")
	})
}

// TestCopy_leftoverJournal copies a database as a killed run leaves it: with
// the journal of a write transaction that never committed beside it.
func TestCopy_leftoverJournal(t *testing.T) {
	t.Parallel()
	path := populated(t)
	ctx := t.Context()
	raw, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	raw.SetMaxOpenConns(1)
	// With a cache this small the transaction writes pages to the database
	// file before it commits, which is what makes its journal one to roll back.
	_, err = raw.ExecContext(ctx, `PRAGMA cache_size = 1`)
	require.NoError(t, err)
	tx, err := raw.BeginTx(ctx, nil)
	require.NoError(t, err)
	for i := range 5000 {
		_, err := tx.ExecContext(ctx, `INSERT INTO local_file (root_id, path, size, mtime_ns, kind) VALUES (1, ?, 1, 1, 'photo')`,
			fmt.Sprintf("/r/uncommitted-%04d.jpg", i))
		require.NoError(t, err)
	}
	killed := filepath.Join(t.TempDir(), "gpaudit.db")
	copyFile(t, path, killed)
	copyFile(t, path+"-journal", killed+"-journal")
	require.NoError(t, tx.Rollback())
	require.NoError(t, raw.Close())

	to := filepath.Join(t.TempDir(), "copy.db")
	require.NoError(t, index.Copy(ctx, killed, to))
	assert.Equal(t, 2, rawQuery[int](t, to, `SELECT COUNT(*) FROM local_file`), "only what was committed")
	assert.NoFileExists(t, killed+"-journal", "SQLite rolled the journal back")
}

func TestRemove(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "gpaudit.db")
	require.NoError(t, os.WriteFile(path, []byte("db"), 0o600))
	require.NoError(t, os.WriteFile(path+"-journal", []byte("journal"), 0o600))
	require.NoError(t, index.Remove(path))
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Empty(t, entries)
	assert.NoError(t, index.Remove(path), "nothing left to remove")
}

func TestReset(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	// only asserts that path is the single file left in its directory.
	only := func(t *testing.T, path string) {
		t.Helper()
		entries, err := os.ReadDir(filepath.Dir(path))
		require.NoError(t, err)
		require.Len(t, entries, 1, "no temporary file and no journal left behind")
		assert.Equal(t, filepath.Base(path), entries[0].Name())
	}

	t.Run("replaces the database and removes its journal", func(t *testing.T) {
		t.Parallel()
		path := populated(t)
		require.NoError(t, os.WriteFile(path+"-journal", []byte("leftover"), 0o600))
		require.NoError(t, index.Reset(ctx, path))
		assert.Empty(t, roots(t, path))
		only(t, path)
		info, err := os.Stat(path)
		require.NoError(t, err)
		assert.Equal(t, fs.FileMode(0o600), info.Mode().Perm())
	})
	t.Run("replaces a newer schema", func(t *testing.T) {
		t.Parallel()
		path := populated(t)
		_ = rawQuery[int64](t, path, `INSERT INTO goose_db_version (version_id, is_applied) VALUES (7, 1) RETURNING version_id`)
		require.NoError(t, index.Reset(ctx, path))
		assert.Empty(t, roots(t, path))
	})
	t.Run("creates a database where there is none", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "gpaudit.db")
		require.NoError(t, index.Reset(ctx, path))
		assert.Empty(t, roots(t, path))
		only(t, path)
	})
	t.Run("a reset that fails keeps the old database", func(t *testing.T) {
		t.Parallel()
		path := populated(t)
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		require.ErrorIs(t, index.Reset(canceled, path), context.Canceled)
		assert.Len(t, roots(t, path), 1)
		only(t, path)
	})
}
