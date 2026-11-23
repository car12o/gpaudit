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

// schemaVersion is the version of the last embedded migration.
const schemaVersion = 2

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

// foreignDB creates another program's SQLite database and returns its path.
func foreignDB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "other-app.db")
	conn, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, execErr := conn.ExecContext(t.Context(), `CREATE TABLE notes (id INTEGER PRIMARY KEY, body TEXT)`)
	require.NoError(t, errors.Join(execErr, conn.Close()))
	return path
}

// apply records s and returns what the root then holds.
func apply(t *testing.T, db *index.DB, s index.Scan) index.Recorded {
	t.Helper()
	rec, err := db.Apply(t.Context(), s)
	require.NoError(t, err)
	return rec
}

func TestCreate(t *testing.T) {
	t.Parallel()
	_, path := newDB(t)
	assert.Equal(t, int64(schemaVersion), rawQuery[int64](t, path, `SELECT MAX(version_id) FROM goose_db_version`))
	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, fs.FileMode(0o600), info.Mode().Perm(), "the index is private to its owner")

	_, err = index.Create(t.Context(), path)
	require.ErrorIs(t, err, fs.ErrExist)

	_, err = index.Create(t.Context(), "relative.db")
	require.ErrorContains(t, err, `"relative.db" is not an absolute path`)
	assert.NoFileExists(t, "relative.db")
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
		assert.Equal(t, int64(1+schemaVersion), rawQuery[int64](t, path, `SELECT COUNT(*) FROM goose_db_version`), "version 0 and each migration")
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
		assert.Equal(t, index.SchemaError{Found: 7, Supported: schemaVersion}, *schemaErr)
		assert.ErrorContains(t, err, "database schema version 7 is newer than the highest this gpaudit supports (2)")
	})
	t.Run("another program's database is left alone", func(t *testing.T) {
		t.Parallel()
		path := foreignDB(t)
		_, err := index.Open(t.Context(), path)
		require.ErrorContains(t, err, "not a gpaudit database")
		assert.Equal(t, 1, rawQuery[int](t, path, `SELECT COUNT(*) FROM sqlite_master`), "no table was added")
	})
	t.Run("an empty file becomes a database", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "gpaudit.db")
		require.NoError(t, os.WriteFile(path, nil, 0o600))
		db, err := index.Open(t.Context(), path)
		require.NoError(t, err)
		require.NoError(t, db.Close())
		assert.Equal(t, int64(schemaVersion), rawQuery[int64](t, path, `SELECT MAX(version_id) FROM goose_db_version`))
	})
}

func TestDB_Apply(t *testing.T) {
	t.Parallel()
	db, path := newDB(t)
	ctx := t.Context()
	mtime := time.Date(2024, 3, 1, 10, 0, 0, 123456789, time.UTC)
	stat := func(size int64) index.Stat { return index.Stat{Size: size, ModTime: time.Unix(0, mtime.UnixNano())} }
	photo := media.File{
		Path: "/r/a.jpg", Size: 10, ModTime: mtime,
		Kind: media.KindPhoto, Taken: time.Date(2021, 6, 1, 12, 0, 0, 0, time.UTC), SubSec: "059",
		Width: 4000, Height: 3000, Make: "Canon", Model: "6300",
	}
	video := media.File{
		Path: "/r/b.mp4", Size: 20, ModTime: mtime,
		Kind: media.KindVideo, Duration: 22288 * time.Millisecond,
	}
	notes := index.Entry{Path: "/r/notes.txt", Stat: stat(30)}
	damaged := index.Entry{Path: "/r/damaged.jpg", Stat: stat(40)}
	scanned := time.Date(2026, 11, 21, 20, 0, 0, 0, time.UTC)

	rec := apply(t, db, index.Scan{
		Root: "/r", ScannedAt: scanned,
		Put: []media.File{photo, video}, Other: []index.Entry{notes}, Unidentified: []index.Entry{damaged},
	})
	assert.Equal(t, index.Recorded{
		Path: "/r", ScannedAt: scanned, Photos: 1, Videos: 1, Undated: 1, Other: 1,
		Unidentified: []string{"/r/damaged.jpg"},
	}, rec)

	files, err := db.Files(ctx, "/r")
	require.NoError(t, err)
	assert.Equal(t, map[string]index.Indexed{
		"/r/a.jpg":       {Stat: stat(10), Media: true},
		"/r/b.mp4":       {Stat: stat(20), Media: true},
		"/r/notes.txt":   {Stat: stat(30)},
		"/r/damaged.jpg": {Stat: stat(40)},
	}, files)
	assert.Equal(t, "2021-06-01T12:00:00", rawQuery[string](t, path, `SELECT taken FROM local_file WHERE path = '/r/a.jpg'`))
	assert.Equal(t, int64(22288), rawQuery[int64](t, path, `SELECT duration_ms FROM local_file WHERE path = '/r/b.mp4'`))
	assert.Equal(t, 1, rawQuery[int](t, path, `SELECT COUNT(*) FROM local_file WHERE path = '/r/b.mp4' AND taken IS NULL AND make IS NULL`))

	// An update and two deletions.
	photo.Size = 11
	rescanned := scanned.Add(time.Hour)
	rec = apply(t, db, index.Scan{Root: "/r", ScannedAt: rescanned, Put: []media.File{photo}, Delete: []string{"/r/b.mp4", "/r/damaged.jpg"}})
	assert.Equal(t, index.Recorded{Path: "/r", ScannedAt: rescanned, Photos: 1, Other: 1}, rec)
	files, err = db.Files(ctx, "/r")
	require.NoError(t, err)
	assert.Equal(t, map[string]index.Indexed{"/r/a.jpg": {Stat: stat(11), Media: true}, "/r/notes.txt": {Stat: stat(30)}}, files)

	roots, err := db.Roots(ctx)
	require.NoError(t, err)
	assert.Equal(t, []index.Root{rec.Root}, roots)
	root, err := db.Root(ctx, "/r")
	require.NoError(t, err)
	assert.Equal(t, rec.Root, root)

	// A photo that stops being one keeps no metadata.
	rec = apply(t, db, index.Scan{Root: "/r", ScannedAt: rescanned, Other: []index.Entry{{Path: "/r/a.jpg", Stat: stat(12)}}})
	assert.Equal(t, index.Recorded{Path: "/r", ScannedAt: rescanned, Other: 2}, rec)
	assert.Equal(t, 1, rawQuery[int](t, path,
		`SELECT COUNT(*) FROM local_file WHERE path = '/r/a.jpg' AND kind = 'other' AND taken IS NULL AND model IS NULL AND width IS NULL`))

	_, err = db.Root(ctx, "/other")
	require.ErrorIs(t, err, index.ErrUnknownRoot)
	unknown, err := db.Files(ctx, "/other")
	require.NoError(t, err)
	assert.Empty(t, unknown)
}

func TestDB_Apply_rollback(t *testing.T) {
	t.Parallel()
	db, _ := newDB(t)
	ctx := t.Context()
	invalid := media.File{Path: "/r/c.bin", Size: 1, ModTime: time.Now()} // KindUnknown fails the kind CHECK
	_, err := db.Apply(ctx, index.Scan{
		Root: "/r", ScannedAt: time.Now(),
		Put: []media.File{{Path: "/r/a.jpg", Kind: media.KindPhoto}, invalid},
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
			files = append(files, media.File{Path: p, Kind: media.KindPhoto})
		}
		apply(t, db, index.Scan{Root: root, ScannedAt: time.Now(), Put: files, Other: []index.Entry{{Path: root + "/notes.txt"}}})
	}
	put("/a", "/a/1.jpg", "/a/2.jpg")
	put("/b", "/b/1.jpg")
	require.NoError(t, db.Close())

	fresh, err := index.Open(ctx, path)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, fresh.Close()) })
	paths, err := fresh.RootPaths(ctx)
	require.NoError(t, err)
	assert.Equal(t, []string{"/a", "/b"}, paths)

	n, err := fresh.ForgetRoot(ctx, "/a")
	require.NoError(t, err)
	assert.Equal(t, 2, n, "photos and videos only")
	assert.Equal(t, 2, rawQuery[int](t, path, `SELECT COUNT(*) FROM local_file`), "every file of /a cascades away")

	paths, err = fresh.RootPaths(ctx)
	require.NoError(t, err)
	assert.Equal(t, []string{"/b"}, paths)

	_, err = fresh.ForgetRoot(ctx, "/a")
	assert.ErrorIs(t, err, index.ErrUnknownRoot)
}

func TestStat_Same(t *testing.T) {
	t.Parallel()
	at := time.Date(2024, 3, 1, 10, 0, 0, 0, time.UTC)
	// What the index gives back for a time it stored.
	stored := func(t time.Time) time.Time { return time.Unix(0, t.UnixNano()) }
	tests := []struct {
		name string
		a, b index.Stat
		want bool
	}{
		{name: "equal", a: index.Stat{Size: 1, ModTime: at}, b: index.Stat{Size: 1, ModTime: stored(at)}, want: true},
		{name: "another size", a: index.Stat{Size: 1, ModTime: at}, b: index.Stat{Size: 2, ModTime: at}},
		{name: "another time", a: index.Stat{Size: 1, ModTime: at}, b: index.Stat{Size: 1, ModTime: at.Add(time.Nanosecond)}},
	}
	// Neither year fits the nanosecond count the index stores: 1601 is what
	// NTFS gives a file with no timestamp.
	for _, year := range []int{1601, 2300} {
		outside := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)
		require.False(t, outside.Equal(stored(outside)), "year %d must not survive being stored", year)
		tests = append(tests, struct {
			name string
			a, b index.Stat
			want bool
		}{name: outside.Format("a time in 2006"), a: index.Stat{ModTime: outside}, b: index.Stat{ModTime: stored(outside)}, want: true})
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, tt.a.Same(tt.b))
		})
	}
}
