package index_test

import (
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

func TestCopy(t *testing.T) {
	t.Parallel()
	db, from := newDB(t)
	ctx := t.Context()
	require.NoError(t, db.Apply(ctx, index.Scan{Root: "/r", ScannedAt: time.Now(), Put: []media.File{
		{Path: "/r/a.jpg", Metadata: media.Metadata{Kind: media.KindPhoto}},
	}}))
	require.NoError(t, db.Close())

	t.Run("copies every row", func(t *testing.T) {
		t.Parallel()
		to := filepath.Join(t.TempDir(), "copy.db")
		require.NoError(t, index.Copy(ctx, from, to))
		cp, err := index.Open(ctx, to)
		require.NoError(t, err)
		t.Cleanup(func() { assert.NoError(t, cp.Close()) })
		roots, err := cp.Roots(ctx)
		require.NoError(t, err)
		require.Len(t, roots, 1)
		assert.Equal(t, 1, roots[0].Photos)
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
