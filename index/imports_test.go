package index_test

import (
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/car12o/gpaudit/audit"
	"github.com/car12o/gpaudit/index"
	"github.com/car12o/gpaudit/media"
	"github.com/car12o/gpaudit/period"
)

func months(t *testing.T, ranges ...string) []period.Range {
	t.Helper()
	parsed := make([]period.Range, len(ranges))
	for i, s := range ranges {
		r, err := period.Parse(s)
		require.NoError(t, err)
		parsed[i] = r
	}
	return parsed
}

// addImport records imp and returns its id.
func addImport(t *testing.T, db *index.DB, imp index.Import) int64 {
	t.Helper()
	id, err := db.AddImport(t.Context(), imp)
	require.NoError(t, err)
	return id
}

// fullPhoto is metadata with every field set.
var fullPhoto = media.Metadata{
	Kind: media.KindPhoto, Taken: time.Date(2023, 10, 6, 14, 49, 23, 0, time.UTC), SubSec: "059",
	Width: 3464, Height: 4618, Make: "DJI", Model: "FC3582",
}

var fullVideo = media.Metadata{
	Kind: media.KindVideo, Taken: time.Date(2023, 10, 6, 4, 10, 33, 0, time.UTC),
	Duration: 22288 * time.Millisecond, Width: 1920, Height: 1080,
}

func TestDB_AddImport(t *testing.T) {
	t.Parallel()
	db, _ := newDB(t)
	ctx := t.Context()
	imported := time.Date(2026, 11, 23, 18, 0, 0, 0, time.UTC)
	items := []audit.RemoteItem{
		{
			Metadata: fullPhoto, Title: "DJI_0499.JPG", URL: "https://photos.google.com/photo/AF1Qip1",
			Origin: "webUpload", HasMedia: true, TakenUTC: time.Date(2023, 10, 6, 10, 49, 23, 0, time.UTC), Size: 5_000_000,
		},
		{
			Metadata: fullVideo, Title: "DJI_0500.MP4", URL: "https://photos.google.com/photo/AF1Qip2",
			Origin: "fromSharedAlbum", HasMedia: true, TakenUTC: time.Date(2023, 10, 6, 4, 10, 33, 0, time.UTC), Size: 80_000_000,
		},
		{Title: "DJI_0501.MP4", URL: "https://photos.google.com/photo/AF1Qip3", Origin: "mobileUpload", TakenUTC: time.Date(2023, 10, 7, 9, 0, 0, 0, time.UTC)},
		{Title: "IMG_0001.JPG", HasMedia: true, Size: 1},
	}
	id := addImport(t, db, index.Import{
		Source: "/ext/Takeout", ImportedAt: imported, Covered: months(t, "2023-10", "2024-01..2024-03"), Items: items,
		OrphanSidecars: 1, UnpairedMedia: 1, UnreadableMedia: 2,
	})

	got, err := db.RemoteItems(ctx)
	require.NoError(t, err)
	want := make([]audit.RemoteItem, len(items))
	for i, it := range items {
		it.ImportID = id
		want[i] = it
	}
	assert.Equal(t, want, got)

	imports, err := db.Imports(ctx)
	require.NoError(t, err)
	assert.Equal(t, []index.ImportSummary{{
		ID: id, Source: "/ext/Takeout", ImportedAt: imported, Covered: months(t, "2023-10", "2024-01..2024-03"), Items: 3,
		OrphanSidecars: 1, UnpairedMedia: 1, UnreadableMedia: 2,
	}}, imports)

	covered, err := db.Coverage(ctx)
	require.NoError(t, err)
	assert.Equal(t, months(t, "2023-10", "2024-01..2024-03"), covered)
}

func TestDB_AddImport_captureTimesMatchLocalFiles(t *testing.T) {
	t.Parallel()
	db, _ := newDB(t)
	ctx := t.Context()
	apply(t, db, index.Scan{
		Root: "/r", ScannedAt: time.Now(),
		Put: []media.File{{Path: "/r/a.jpg", Metadata: fullPhoto}, {Path: "/r/b.mp4", Metadata: fullVideo}},
	})
	addImport(t, db, index.Import{
		Source: "/ext/Takeout", ImportedAt: time.Now(), Covered: months(t, "2023-10"),
		Items: []audit.RemoteItem{{Metadata: fullPhoto, Title: "a.jpg", HasMedia: true}, {Metadata: fullVideo, Title: "b.mp4", HasMedia: true}},
	})

	local, err := db.LocalMedia(ctx)
	require.NoError(t, err)
	remote, err := db.RemoteItems(ctx)
	require.NoError(t, err)
	require.Len(t, local, 2)
	require.Len(t, remote, 2)
	for i := range local {
		assert.Equal(t, local[i].Metadata, remote[i].Metadata)
	}
}

func TestDB_AddImport_failureRecordsNothing(t *testing.T) {
	t.Parallel()
	db, path := newDB(t)
	invalid := audit.RemoteItem{Title: "x.bin", HasMedia: true, Kind: media.Kind(7)} // fails the kind CHECK
	_, err := db.AddImport(t.Context(), index.Import{
		Source: "/ext/Takeout", ImportedAt: time.Now(), Covered: months(t, "2023-10"),
		Items: []audit.RemoteItem{{Title: "a.jpg", HasMedia: true}, invalid},
	})
	require.ErrorContains(t, err, "record import of /ext/Takeout: item x.bin")
	for _, table := range []string{"import", "coverage", "remote_item"} {
		assert.Zero(t, rawQuery[int](t, path, `SELECT COUNT(*) FROM `+table), table)
	}
}

func TestDB_AddImport_overlap(t *testing.T) {
	t.Parallel()
	tests := []struct {
		source  string
		wantErr string
	}{
		{source: "/ext/a/Takeout", wantErr: "/ext/a/Takeout is already imported, as import 1"},
		{source: "/ext/a/Takeout/Takeout (1)", wantErr: "/ext/a/Takeout/Takeout (1) lies inside /ext/a/Takeout, imported as import 1"},
		{source: "/ext/a", wantErr: "/ext/a contains /ext/a/Takeout, imported as import 1"},
	}
	for _, tt := range tests {
		t.Run(tt.source, func(t *testing.T) {
			t.Parallel()
			db, path := newDB(t)
			first := index.Import{Source: "/ext/a/Takeout", ImportedAt: time.Now(), Covered: months(t, "2023-10")}
			require.Equal(t, int64(1), addImport(t, db, first))
			_, err := db.AddImport(t.Context(), index.Import{Source: tt.source, ImportedAt: time.Now(), Covered: months(t, "2023-11")})
			overlap, ok := errors.AsType[*index.OverlapError](err)
			require.True(t, ok, "got %v", err)
			assert.Equal(t, index.OverlapError{Source: tt.source, ImportedSource: "/ext/a/Takeout", ImportID: 1}, *overlap)
			require.ErrorContains(t, err, tt.wantErr)
			assert.Equal(t, 1, rawQuery[int](t, path, `SELECT COUNT(*) FROM import`))
		})
	}

	// A name prefix is not nesting.
	db, _ := newDB(t)
	addImport(t, db, index.Import{Source: "/ext/a/Takeout", ImportedAt: time.Now(), Covered: months(t, "2023-10")})
	addImport(t, db, index.Import{Source: "/ext/a/Takeout2", ImportedAt: time.Now(), Covered: months(t, "2023-11")})
}

func TestDB_ForgetImport(t *testing.T) {
	t.Parallel()
	db, path := newDB(t)
	ctx := t.Context()
	item := audit.RemoteItem{Metadata: fullPhoto, Title: "a.jpg", HasMedia: true}
	gone := addImport(t, db, index.Import{Source: "/ext/a", ImportedAt: time.Now(), Covered: months(t, "2023-10", "2023-12"), Items: []audit.RemoteItem{item, item}})
	kept := addImport(t, db, index.Import{Source: "/ext/b", ImportedAt: time.Now(), Covered: months(t, "2023-11"), Items: []audit.RemoteItem{item}})

	require.NoError(t, db.ForgetImport(ctx, gone))
	assert.Equal(t, 1, rawQuery[int](t, path, `SELECT COUNT(*) FROM coverage`), "its coverage cascades away")
	items, err := db.RemoteItems(ctx)
	require.NoError(t, err)
	require.Len(t, items, 1, "and so do its items")
	assert.Equal(t, kept, items[0].ImportID)
	covered, err := db.Coverage(ctx)
	require.NoError(t, err)
	assert.Equal(t, months(t, "2023-11"), covered)

	require.ErrorIs(t, db.ForgetImport(ctx, gone), index.ErrUnknownImport)
}

// TestDB_AddImport_idNeverReused forgets the newest import and records
// another: an id that named a forgotten import must not come to name a new one.
func TestDB_AddImport_idNeverReused(t *testing.T) {
	t.Parallel()
	db, _ := newDB(t)
	first := addImport(t, db, index.Import{Source: "/ext/a", ImportedAt: time.Now(), Covered: months(t, "2023-10")})
	require.NoError(t, db.ForgetImport(t.Context(), first))
	second := addImport(t, db, index.Import{Source: "/ext/a", ImportedAt: time.Now(), Covered: months(t, "2023-10")})
	assert.Equal(t, first+1, second)
}

func TestDB_LocalMedia(t *testing.T) {
	t.Parallel()
	db, _ := newDB(t)
	mtime := time.Date(2024, 3, 1, 10, 0, 0, 123456789, time.UTC)
	photo := media.File{Path: "/r/a.jpg", Size: 10, ModTime: mtime, Metadata: fullPhoto}
	video := media.File{Path: "/s/b.mp4", Size: 20, ModTime: mtime, Metadata: fullVideo}
	undated := media.File{Path: "/r/c.jpg", Size: 30, ModTime: mtime, Kind: media.KindPhoto}
	apply(t, db, index.Scan{
		Root: "/r", ScannedAt: time.Now(), Put: []media.File{photo, undated},
		Other: []index.Entry{{Path: "/r/notes.txt"}}, Unidentified: []index.Entry{{Path: "/r/damaged.jpg"}},
	})
	apply(t, db, index.Scan{Root: "/s", ScannedAt: time.Now(), Put: []media.File{video}})

	got, err := db.LocalMedia(t.Context())
	require.NoError(t, err)
	stored := func(f media.File) media.File {
		f.ModTime = time.Unix(0, f.ModTime.UnixNano())
		return f
	}
	assert.Equal(t, []index.Local{
		{File: stored(photo), Root: "/r"},
		{File: stored(undated), Root: "/r"},
		{File: stored(video), Root: "/s"},
	}, got)
}

// schema1DB creates a database that only the first migration built, as the
// previous release left it, holding one root with one photo, and returns its path.
func schema1DB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gpaudit.db")
	first, err := os.ReadFile(filepath.Join("migrations", "0001_schema.sql"))
	require.NoError(t, err)
	conn, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	p, err := goose.NewProvider(goose.DialectSQLite3, conn, fstest.MapFS{"0001_schema.sql": {Data: first}}, goose.WithDisableGlobalRegistry(true))
	require.NoError(t, err)
	_, err = p.Up(t.Context())
	require.NoError(t, err)
	_, err = conn.ExecContext(t.Context(), `
		INSERT INTO root (id, path, scanned_at) VALUES (1, '/r', '2026-11-21T20:00:00Z');
		INSERT INTO local_file (root_id, path, size, mtime_ns, kind, taken) VALUES (1, '/r/a.jpg', 10, 1, 'photo', '2021-06-01T12:00:00')`)
	require.NoError(t, errors.Join(err, conn.Close()))
	require.Equal(t, int64(1), rawQuery[int64](t, path, `SELECT MAX(version_id) FROM goose_db_version`))
	return path
}

// TestOpen_upgradesSchema1 opens a database at the previous release's schema.
func TestOpen_upgradesSchema1(t *testing.T) {
	t.Parallel()
	path := schema1DB(t)

	db, err := index.Open(t.Context(), path)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	assert.Equal(t, int64(schemaVersion), rawQuery[int64](t, path, `SELECT MAX(version_id) FROM goose_db_version`))
	local, err := db.LocalMedia(t.Context())
	require.NoError(t, err)
	require.Len(t, local, 1, "the indexed files are kept")
	assert.Equal(t, time.Date(2021, 6, 1, 12, 0, 0, 0, time.UTC), local[0].Taken)
	addImport(t, db, index.Import{Source: "/ext/Takeout", ImportedAt: time.Now(), Covered: months(t, "2023-10")})
	imports, err := db.Imports(t.Context())
	require.NoError(t, err)
	assert.Len(t, imports, 1)
}

func TestOpenReadOnly(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	t.Run("a current database", func(t *testing.T) {
		t.Parallel()
		path := populated(t)
		db, err := index.OpenReadOnly(ctx, path)
		require.NoError(t, err)
		t.Cleanup(func() { assert.NoError(t, db.Close()) })
		paths, err := db.RootPaths(ctx)
		require.NoError(t, err)
		assert.Equal(t, []string{"/r"}, paths)
		_, err = db.AddImport(ctx, index.Import{Source: "/ext", ImportedAt: time.Now(), Covered: months(t, "2023-10")})
		require.ErrorContains(t, err, "readonly", "nothing can be written")
	})
	t.Run("a missing file is not created", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "gpaudit.db")
		_, err := index.OpenReadOnly(ctx, path)
		require.ErrorIs(t, err, fs.ErrNotExist)
		assert.NoFileExists(t, path)
	})
	t.Run("an older schema is not migrated", func(t *testing.T) {
		t.Parallel()
		path := schema1DB(t)
		_, err := index.OpenReadOnly(ctx, path)
		require.ErrorContains(t, err, "database schema version 1 is not this gpaudit's (2)")
		assert.Equal(t, int64(1), rawQuery[int64](t, path, `SELECT MAX(version_id) FROM goose_db_version`))
	})
	t.Run("a newer schema", func(t *testing.T) {
		t.Parallel()
		path := populated(t)
		_ = rawQuery[int64](t, path, `INSERT INTO goose_db_version (version_id, is_applied) VALUES (7, 1) RETURNING version_id`)
		_, err := index.OpenReadOnly(ctx, path)
		require.ErrorContains(t, err, "database schema version 7 is not this gpaudit's")
	})
	t.Run("another program's database", func(t *testing.T) {
		t.Parallel()
		path := foreignDB(t)
		_, err := index.OpenReadOnly(ctx, path)
		require.ErrorContains(t, err, "not a gpaudit database")
		assert.Equal(t, 1, rawQuery[int](t, path, `SELECT COUNT(*) FROM sqlite_master`))
	})
	t.Run("an empty file", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "gpaudit.db")
		require.NoError(t, os.WriteFile(path, nil, 0o600))
		_, err := index.OpenReadOnly(ctx, path)
		require.ErrorContains(t, err, "not a gpaudit database")
		info, err := os.Stat(path)
		require.NoError(t, err)
		assert.Zero(t, info.Size(), "it stays empty")
	})
}
