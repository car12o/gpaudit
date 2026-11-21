package index_test

import (
	"database/sql"
	"errors"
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

// newDB creates a database in a temporary directory and returns it with its path.
func newDB(t *testing.T) (*index.DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gpaudit.db")
	db, err := index.Create(t.Context(), path)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	return db, path
}

// rawQuery runs query on its own connection to path and returns the single value it selects.
func rawQuery[T any](t *testing.T, path, query string, args ...any) T {
	t.Helper()
	conn, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	var v T
	scanErr := conn.QueryRowContext(t.Context(), query, args...).Scan(&v)
	require.NoError(t, errors.Join(scanErr, conn.Close()))
	return v
}

func TestCreate(t *testing.T) {
	t.Parallel()
	_, path := newDB(t)
	assert.Equal(t, int64(1), rawQuery[int64](t, path, `SELECT MAX(version_id) FROM goose_db_version`))

	_, err := index.Create(t.Context(), path)
	assert.ErrorIs(t, err, fs.ErrExist)
}

func TestCreate_uriCharactersInPath(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "a ?#%25 b")
	require.NoError(t, os.Mkdir(dir, 0o700))
	path := filepath.Join(dir, "gpaudit.db")
	db, err := index.Create(t.Context(), path)
	require.NoError(t, err)
	require.NoError(t, db.Close())
	assert.FileExists(t, path)

	db, err = index.Open(t.Context(), path)
	require.NoError(t, err)
	assert.NoError(t, db.Close())
}

func TestOpen(t *testing.T) {
	t.Parallel()
	t.Run("migrations apply once", func(t *testing.T) {
		t.Parallel()
		db, path := newDB(t)
		require.NoError(t, db.Close())
		for range 2 {
			db, err := index.Open(t.Context(), path)
			require.NoError(t, err)
			require.NoError(t, db.Close())
		}
		assert.Equal(t, int64(2), rawQuery[int64](t, path, `SELECT COUNT(*) FROM goose_db_version`), "version 0 and migration 1")
	})
	t.Run("missing file", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "gpaudit.db")
		_, err := index.Open(t.Context(), path)
		require.ErrorIs(t, err, fs.ErrNotExist)
		assert.NoFileExists(t, path)
	})
	t.Run("newer schema", func(t *testing.T) {
		t.Parallel()
		db, path := newDB(t)
		require.NoError(t, db.Close())
		_ = rawQuery[int64](t, path, `INSERT INTO goose_db_version (version_id, is_applied) VALUES (7, 1) RETURNING version_id`)
		_, err := index.Open(t.Context(), path)
		schemaErr, ok := errors.AsType[*index.SchemaError](err)
		require.True(t, ok, "got %v", err)
		assert.Equal(t, index.SchemaError{Found: 7, Supported: 1}, *schemaErr)
		assert.ErrorContains(t, err, "database schema version 7 is newer than the highest this gpaudit supports (1)")
	})
}

func TestDB_Apply(t *testing.T) {
	t.Parallel()
	db, path := newDB(t)
	ctx := t.Context()
	mtime := time.Date(2024, 3, 1, 10, 0, 0, 123456789, time.UTC)
	photo := media.File{Path: "/r/a.jpg", Size: 10, ModTime: mtime, Metadata: media.Metadata{
		Kind: media.KindPhoto, Taken: time.Date(2021, 6, 1, 12, 0, 0, 0, time.UTC), SubSec: "059",
		Width: 4000, Height: 3000, Make: "Canon", Model: "6300",
	}}
	video := media.File{Path: "/r/b.mp4", Size: 20, ModTime: mtime, Metadata: media.Metadata{
		Kind: media.KindVideo, Duration: 22288 * time.Millisecond,
	}}
	scanned := time.Date(2026, 11, 21, 20, 0, 0, 0, time.UTC)
	require.NoError(t, db.Apply(ctx, index.Scan{Root: "/r", ScannedAt: scanned, Put: []media.File{photo, video}}))

	files, err := db.Files(ctx, "/r")
	require.NoError(t, err)
	assert.Equal(t, map[string]index.Stat{
		"/r/a.jpg": {Size: 10, ModTime: time.Unix(0, mtime.UnixNano())},
		"/r/b.mp4": {Size: 20, ModTime: time.Unix(0, mtime.UnixNano())},
	}, files)
	assert.Equal(t, "2021-06-01T12:00:00", rawQuery[string](t, path, `SELECT taken FROM local_file WHERE path = '/r/a.jpg'`))
	assert.Equal(t, int64(22288), rawQuery[int64](t, path, `SELECT duration_ms FROM local_file WHERE path = '/r/b.mp4'`))
	assert.Equal(t, 1, rawQuery[int](t, path, `SELECT COUNT(*) FROM local_file WHERE path = '/r/b.mp4' AND taken IS NULL AND make IS NULL`))

	photo.Size = 11
	rescanned := scanned.Add(time.Hour)
	require.NoError(t, db.Apply(ctx, index.Scan{Root: "/r", ScannedAt: rescanned, Put: []media.File{photo}, Delete: []string{"/r/b.mp4"}}))
	files, err = db.Files(ctx, "/r")
	require.NoError(t, err)
	assert.Equal(t, map[string]index.Stat{"/r/a.jpg": {Size: 11, ModTime: time.Unix(0, mtime.UnixNano())}}, files)

	roots, err := db.Roots(ctx)
	require.NoError(t, err)
	assert.Equal(t, []index.Root{{Path: "/r", ScannedAt: rescanned, Photos: 1}}, roots)

	undated := media.File{Path: "/r/c.mp4", Metadata: media.Metadata{Kind: media.KindVideo}}
	require.NoError(t, db.Apply(ctx, index.Scan{Root: "/r", ScannedAt: rescanned, Put: []media.File{undated}}))
	root, err := db.Root(ctx, "/r")
	require.NoError(t, err)
	assert.Equal(t, index.Root{Path: "/r", ScannedAt: rescanned, Photos: 1, Videos: 1, Undated: 1}, root)
	_, err = db.Root(ctx, "/other")
	assert.ErrorIs(t, err, index.ErrUnknownRoot)

	unknown, err := db.Files(ctx, "/other")
	require.NoError(t, err)
	assert.Empty(t, unknown)
}

func TestDB_Apply_rollback(t *testing.T) {
	t.Parallel()
	db, _ := newDB(t)
	ctx := t.Context()
	invalid := media.File{Path: "/r/c.bin", Size: 1, ModTime: time.Now()} // KindUnknown fails the kind CHECK
	err := db.Apply(ctx, index.Scan{
		Root: "/r", ScannedAt: time.Now(),
		Put: []media.File{{Path: "/r/a.jpg", Metadata: media.Metadata{Kind: media.KindPhoto}}, invalid},
	})
	require.ErrorContains(t, err, "record scan of /r: /r/c.bin")

	roots, err := db.Roots(ctx)
	require.NoError(t, err)
	assert.Empty(t, roots)
	files, err := db.Files(ctx, "/r")
	require.NoError(t, err)
	assert.Empty(t, files)
}

func TestDB_ForgetRoot(t *testing.T) {
	t.Parallel()
	db, path := newDB(t)
	ctx := t.Context()
	put := func(root string, paths ...string) {
		var files []media.File
		for _, p := range paths {
			files = append(files, media.File{Path: p, Metadata: media.Metadata{Kind: media.KindPhoto}})
		}
		require.NoError(t, db.Apply(ctx, index.Scan{Root: root, ScannedAt: time.Now(), Put: files}))
	}
	put("/a", "/a/1.jpg", "/a/2.jpg")
	put("/b", "/b/1.jpg")
	require.NoError(t, db.Close())

	fresh, err := index.Open(ctx, path)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, fresh.Close()) })
	n, err := fresh.ForgetRoot(ctx, "/a")
	require.NoError(t, err)
	assert.Equal(t, 2, n)
	assert.Equal(t, 1, rawQuery[int](t, path, `SELECT COUNT(*) FROM local_file`), "files of /a cascade away")

	roots, err := fresh.Roots(ctx)
	require.NoError(t, err)
	require.Len(t, roots, 1)
	assert.Equal(t, "/b", roots[0].Path)

	_, err = fresh.ForgetRoot(ctx, "/a")
	assert.ErrorIs(t, err, index.ErrUnknownRoot)
}
