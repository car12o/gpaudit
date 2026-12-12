package scan_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/car12o/gpaudit/index"
	"github.com/car12o/gpaudit/media"
	"github.com/car12o/gpaudit/scan"
)

var taken = time.Date(2021, 6, 1, 12, 0, 0, 0, time.UTC)

// fakeReader classifies a path by its extension, unless kinds overrides it:
// .jpg is a dated photo, .mp4 an undated video, .bad unidentified and
// anything else a known type that is not media.
type fakeReader struct {
	kinds  map[string]string // path → "photo", "video", "other", "unidentified" or "unsupported"
	err    error
	onRead func(paths []string)
	calls  [][]string
}

func (f *fakeReader) Read(_ context.Context, paths []string) (media.Reading, error) {
	f.calls = append(f.calls, slices.Clone(paths))
	if f.onRead != nil {
		f.onRead(paths)
	}
	if f.err != nil {
		return media.Reading{}, f.err
	}
	r := media.Reading{Media: make(map[string]media.Metadata)}
	for _, p := range paths {
		switch f.kind(p) {
		case "photo":
			r.Media[p] = media.Metadata{Kind: media.KindPhoto, Taken: taken}
		case "video":
			r.Media[p] = media.Metadata{Kind: media.KindVideo}
		case "unidentified":
			r.Unidentified = append(r.Unidentified, p)
		case "unsupported":
			r.UnsupportedNames = append(r.UnsupportedNames, p)
		}
	}
	return r, nil
}

func (f *fakeReader) kind(path string) string {
	if k, ok := f.kinds[path]; ok {
		return k
	}
	switch filepath.Ext(path) {
	case ".jpg":
		return "photo"
	case ".mp4":
		return "video"
	case ".bad":
		return "unidentified"
	default:
		return "other"
	}
}

// read returns every path the reader was asked for.
func (f *fakeReader) read() []string {
	return slices.Concat(f.calls...)
}

func newDB(t *testing.T) *index.DB {
	t.Helper()
	db, err := index.Create(t.Context(), filepath.Join(t.TempDir(), "gpaudit.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	return db
}

// tree creates files, given relative to a new directory, and returns its resolved path.
func tree(t *testing.T, files ...string) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	for _, f := range files {
		write(t, filepath.Join(dir, f), "x")
	}
	return dir
}

func write(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

func run(t *testing.T, db *index.DB, r scan.MetadataReader, dir string) (scan.Result, error) {
	t.Helper()
	root, err := scan.ResolveRoot(dir)
	require.NoError(t, err)
	return scan.Run(t.Context(), db, r, root, func(int, int) {})
}

// media returns, sorted, the indexed paths under dir that are photos or
// videos, and those that are not.
func indexed(t *testing.T, db *index.DB, dir string) (photosAndVideos, others []string) {
	t.Helper()
	files, err := db.Files(t.Context(), dir)
	require.NoError(t, err)
	for _, path := range slices.Sorted(maps.Keys(files)) {
		if files[path].Media {
			photosAndVideos = append(photosAndVideos, path)
		} else {
			others = append(others, path)
		}
	}
	return photosAndVideos, others
}

// skipAsRoot skips a test that needs a file mode to deny access.
func skipAsRoot(t *testing.T) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root is not held back by file modes")
	}
}

func TestRun_firstScan(t *testing.T) {
	t.Parallel()
	dir := tree(t, "a.jpg", "b.mp4", "notes.txt", "weird.bad", "sub/c.jpg")
	path := func(rel string) string { return filepath.Join(dir, rel) }
	db := newDB(t)
	var updates [][2]int
	root, err := scan.ResolveRoot(dir)
	require.NoError(t, err)
	got, err := scan.Run(t.Context(), db, &fakeReader{}, root, func(done, total int) { updates = append(updates, [2]int{done, total}) })
	require.NoError(t, err)

	assert.Equal(t, scan.Result{
		New: 3, Photos: 2, Videos: 1, Undated: 1, Other: 1,
		Unidentified: []string{path("weird.bad")},
	}, got)
	assert.Equal(t, [][2]int{{0, 5}, {5, 5}}, updates)
	photosAndVideos, others := indexed(t, db, dir)
	assert.Equal(t, []string{path("a.jpg"), path("b.mp4"), path("sub/c.jpg")}, photosAndVideos)
	assert.Equal(t, []string{path("notes.txt"), path("weird.bad")}, others, "kept so that they are not read again")
}

func TestRun_rescan(t *testing.T) {
	t.Parallel()
	t.Run("unchanged files of any type are not read again", func(t *testing.T) {
		t.Parallel()
		dir := tree(t, "a.jpg", "b.mp4", "notes.txt", "weird.bad")
		db := newDB(t)
		_, err := run(t, db, &fakeReader{}, dir)
		require.NoError(t, err)

		r := &fakeReader{}
		got, err := run(t, db, r, dir)
		require.NoError(t, err)
		assert.Equal(t, scan.Result{
			Unchanged: 2, Photos: 1, Videos: 1, Undated: 1, Other: 1,
			Unidentified: []string{filepath.Join(dir, "weird.bad")},
		}, got)
		assert.Empty(t, r.read())
	})
	t.Run("a changed file of another type is read again", func(t *testing.T) {
		t.Parallel()
		dir := tree(t, "a.jpg", "notes.txt", "weird.bad")
		notes, weird := filepath.Join(dir, "notes.txt"), filepath.Join(dir, "weird.bad")
		db := newDB(t)
		_, err := run(t, db, &fakeReader{}, dir)
		require.NoError(t, err)
		write(t, notes, "longer")
		write(t, weird, "longer")

		r := &fakeReader{kinds: map[string]string{weird: "photo"}}
		got, err := run(t, db, r, dir)
		require.NoError(t, err)
		assert.Equal(t, scan.Result{New: 1, Unchanged: 1, Photos: 2, Other: 1}, got, "the file that turned out to be a photo is new")
		assert.Equal(t, []string{notes, weird}, r.read())
	})
	t.Run("changed and vanished files", func(t *testing.T) {
		t.Parallel()
		dir := tree(t, "a.jpg", "b.mp4", "c.jpg", "gone.txt")
		db := newDB(t)
		_, err := run(t, db, &fakeReader{}, dir)
		require.NoError(t, err)
		write(t, filepath.Join(dir, "a.jpg"), "longer")
		require.NoError(t, os.Remove(filepath.Join(dir, "b.mp4")))
		require.NoError(t, os.Remove(filepath.Join(dir, "gone.txt")))
		write(t, filepath.Join(dir, "d.mp4"), "x")

		r := &fakeReader{}
		got, err := run(t, db, r, dir)
		require.NoError(t, err)
		assert.Equal(t, scan.Result{New: 1, Changed: 1, Unchanged: 1, Removed: 1, Photos: 2, Videos: 1, Undated: 1}, got)
		assert.Equal(t, []string{filepath.Join(dir, "a.jpg"), filepath.Join(dir, "d.mp4")}, r.read())
		files, err := db.Files(t.Context(), dir)
		require.NoError(t, err)
		assert.Equal(t, int64(len("longer")), files[filepath.Join(dir, "a.jpg")].Size)
		assert.NotContains(t, files, filepath.Join(dir, "gone.txt"))
	})
	t.Run("a changed modification time alone", func(t *testing.T) {
		t.Parallel()
		dir := tree(t, "a.jpg", "b.jpg")
		a := filepath.Join(dir, "a.jpg")
		db := newDB(t)
		_, err := run(t, db, &fakeReader{}, dir)
		require.NoError(t, err)
		info, err := os.Stat(a)
		require.NoError(t, err)
		later := info.ModTime().Add(time.Hour)
		require.NoError(t, os.Chtimes(a, later, later))

		r := &fakeReader{}
		got, err := run(t, db, r, dir)
		require.NoError(t, err)
		assert.Equal(t, scan.Result{Changed: 1, Unchanged: 1, Photos: 2}, got)
		assert.Equal(t, []string{a}, r.read())
	})
	t.Run("file modified during the read is read again", func(t *testing.T) {
		t.Parallel()
		dir := tree(t, "a.jpg")
		a := filepath.Join(dir, "a.jpg")
		db := newDB(t)
		_, err := run(t, db, &fakeReader{onRead: func([]string) { write(t, a, "edited while read") }}, dir)
		require.NoError(t, err)

		r := &fakeReader{}
		got, err := run(t, db, r, dir)
		require.NoError(t, err)
		assert.Equal(t, 1, got.Changed)
		assert.Equal(t, []string{a}, r.read())
	})
	t.Run("indexed files that stop being media are kept as what they became", func(t *testing.T) {
		t.Parallel()
		dir := tree(t, "a.jpg", "b.jpg", "c.jpg")
		a, b, c := filepath.Join(dir, "a.jpg"), filepath.Join(dir, "b.jpg"), filepath.Join(dir, "c.jpg")
		db := newDB(t)
		_, err := run(t, db, &fakeReader{}, dir)
		require.NoError(t, err)
		write(t, a, "damaged")
		write(t, b, "now a document")

		kinds := map[string]string{a: "unidentified", b: "other"}
		want := scan.Result{Unchanged: 1, Removed: 2, Photos: 1, Other: 1, Unidentified: []string{a}}
		got, err := run(t, db, &fakeReader{kinds: kinds}, dir)
		require.NoError(t, err)
		assert.Equal(t, want, got)
		photosAndVideos, others := indexed(t, db, dir)
		assert.Equal(t, []string{c}, photosAndVideos)
		assert.Equal(t, []string{a, b}, others)

		r := &fakeReader{kinds: kinds}
		got, err = run(t, db, r, dir)
		require.NoError(t, err)
		want.Removed = 0
		assert.Equal(t, want, got)
		assert.Empty(t, r.read())
	})
}

func TestRun_skips(t *testing.T) {
	t.Parallel()
	dir := tree(t,
		"a.jpg",
		".dtrash/deleted.jpg",
		"Takeout/Google Photos/album/exported.jpg",
		"Takeout/archive_browser.jpg",
		"Takeout (1)/Takeout/Google Photos/exported.jpg",
		"localized/Takeout/Google Fotos/exported.jpg",
		"other language/Takeout/archive_browser.html",
		"other language/Takeout/Fotos/exported.jpg",
		"notes/Takeout/kept.jpg",
	)
	outside := tree(t, "outside.jpg", "dir/inside.jpg")
	require.NoError(t, os.Symlink(filepath.Join(outside, "outside.jpg"), filepath.Join(dir, "link.jpg")))
	require.NoError(t, os.Symlink(filepath.Join(outside, "dir"), filepath.Join(dir, "linkdir")))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "\xff.jpg"), []byte("x"), 0o600))

	r := &fakeReader{}
	got, err := run(t, newDB(t), r, dir)
	require.NoError(t, err)
	assert.Equal(t, []string{filepath.Join(dir, "a.jpg"), filepath.Join(dir, "notes/Takeout/kept.jpg")}, r.read())
	assert.Equal(t, []string{filepath.Join(dir, "\xff.jpg")}, got.UnsupportedNames)
	assert.Equal(t, 2, got.New)
}

func TestRun_unsupportedNames(t *testing.T) {
	t.Parallel()
	dir := tree(t, "a.jpg", "b.jpg", "c.jpg", "notes.txt")
	a, b, c := filepath.Join(dir, "a.jpg"), filepath.Join(dir, "b.jpg"), filepath.Join(dir, "c.jpg")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "\xff.jpg"), []byte("x"), 0o600))
	db := newDB(t)
	_, err := run(t, db, &fakeReader{}, dir)
	require.NoError(t, err)
	write(t, c, "changed")

	got, err := run(t, db, &fakeReader{kinds: map[string]string{c: "unsupported"}}, dir)
	require.NoError(t, err)
	assert.Equal(t, scan.Result{
		Unchanged: 2, Removed: 1, Photos: 2, Other: 1,
		UnsupportedNames: []string{c, filepath.Join(dir, "\xff.jpg")},
	}, got, "an unsupported name is listed with the invalid ones, is not counted as other, and loses its row")
	photosAndVideos, others := indexed(t, db, dir)
	assert.Equal(t, []string{a, b}, photosAndVideos)
	assert.Equal(t, []string{filepath.Join(dir, "notes.txt")}, others)
}

// TestRun_filesGoneBeforeTheRead deletes files between the walk and their
// read, as a sync tool that is done with a temporary file does.
func TestRun_filesGoneBeforeTheRead(t *testing.T) {
	t.Parallel()
	dir := tree(t, "a.jpg", "b.jpg")
	a, b := filepath.Join(dir, "a.jpg"), filepath.Join(dir, "b.jpg")
	db := newDB(t)
	_, err := run(t, db, &fakeReader{}, dir)
	require.NoError(t, err)
	write(t, a, "changed")
	fresh, temp := filepath.Join(dir, "new.jpg"), filepath.Join(dir, "sync.tmp")
	write(t, fresh, "x")
	write(t, temp, "x")

	// A reader reports a file it cannot find as one it could not identify.
	missing := map[string]string{a: "unidentified", fresh: "unidentified", temp: "unidentified"}
	r := &fakeReader{kinds: missing, onRead: func([]string) {
		assert.NoError(t, os.Remove(a))
		assert.NoError(t, os.Remove(fresh))
		assert.NoError(t, os.Remove(temp))
	}}
	got, err := run(t, db, r, dir)
	require.NoError(t, err)
	assert.Equal(t, scan.Result{Unchanged: 1, Removed: 1, Photos: 1}, got)
	photosAndVideos, others := indexed(t, db, dir)
	assert.Equal(t, []string{b}, photosAndVideos, "what is gone is neither added nor kept")
	assert.Empty(t, others)
}

func TestRun_failuresLeaveTheIndexUntouched(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		prepare func(t *testing.T, dir string) (context.Context, *fakeReader)
		wantErr string
	}{
		{
			name: "unreadable subdirectory",
			prepare: func(t *testing.T, dir string) (context.Context, *fakeReader) {
				t.Helper()
				skipAsRoot(t)
				sub := filepath.Join(dir, "sub")
				write(t, filepath.Join(sub, "new.jpg"), "x")
				const unreadable, readable = 0o000, 0o700
				require.NoError(t, os.Chmod(sub, unreadable))
				t.Cleanup(func() { assert.NoError(t, os.Chmod(sub, readable)) }) //nolint:gosec // G302: a directory needs its execute bit
				return t.Context(), &fakeReader{}
			},
			wantErr: "permission denied",
		},
		{
			name: "unreadable file",
			prepare: func(t *testing.T, dir string) (context.Context, *fakeReader) {
				t.Helper()
				skipAsRoot(t)
				locked := filepath.Join(dir, "a.jpg")
				write(t, locked, "changed, and locked")
				const unreadable = 0o000
				require.NoError(t, os.Chmod(locked, unreadable))
				// A reader that cannot open a file reports it as one it could not identify.
				return t.Context(), &fakeReader{kinds: map[string]string{locked: "unidentified"}}
			},
			wantErr: "unreadable file: open ",
		},
		{
			name: "failing reader",
			prepare: func(t *testing.T, dir string) (context.Context, *fakeReader) {
				t.Helper()
				write(t, filepath.Join(dir, "new.jpg"), "x")
				return t.Context(), &fakeReader{err: errors.New("exiftool broke")}
			},
			wantErr: "exiftool broke",
		},
		{
			name: "cancellation mid-scan",
			prepare: func(t *testing.T, dir string) (context.Context, *fakeReader) {
				t.Helper()
				for i := range 250 {
					write(t, filepath.Join(dir, fmt.Sprintf("new%03d.jpg", i)), "x")
				}
				ctx, cancel := context.WithCancel(t.Context())
				return ctx, &fakeReader{onRead: func([]string) { cancel() }}
			},
			wantErr: context.Canceled.Error(),
		},
		{
			name: "drive that goes away during the read",
			prepare: func(t *testing.T, dir string) (context.Context, *fakeReader) {
				t.Helper()
				changed, fresh := filepath.Join(dir, "a.jpg"), filepath.Join(dir, "new.jpg")
				write(t, changed, "changed")
				write(t, fresh, "x")
				// An unmounted drive leaves its empty mount point where the root
				// was, and the reader finds none of the files.
				missing := map[string]string{changed: "unidentified", fresh: "unidentified"}
				return t.Context(), &fakeReader{kinds: missing, onRead: func([]string) {
					assert.NoError(t, os.Rename(dir, dir+".unmounted"))
					assert.NoError(t, os.Mkdir(dir, 0o700))
				}}
			},
			wantErr: "2 files disappeared during the scan, and the root is no longer the directory the scan started in",
		},
		{
			name: "root without media",
			prepare: func(t *testing.T, dir string) (context.Context, *fakeReader) {
				t.Helper()
				require.NoError(t, os.Remove(filepath.Join(dir, "a.jpg")))
				require.NoError(t, os.Remove(filepath.Join(dir, "b.mp4")))
				return t.Context(), &fakeReader{}
			},
			wantErr: "found no photos or videos, but the index holds 2 for this root; " +
				"if its drive is not mounted, mount it and scan again; to drop the root, run: gpaudit db forget root ",
		},
		{
			name: "root that vanished",
			prepare: func(t *testing.T, dir string) (context.Context, *fakeReader) {
				t.Helper()
				require.NoError(t, os.RemoveAll(dir))
				return t.Context(), &fakeReader{}
			},
			wantErr: "no such file or directory",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := tree(t, "a.jpg", "b.mp4", "notes.txt")
			db := newDB(t)
			root, err := scan.ResolveRoot(dir)
			require.NoError(t, err)
			_, err = scan.Run(t.Context(), db, &fakeReader{}, root, func(int, int) {})
			require.NoError(t, err)
			wantFiles, err := db.Files(t.Context(), dir)
			require.NoError(t, err)
			wantRoot, err := db.Root(t.Context(), dir)
			require.NoError(t, err)

			ctx, r := tt.prepare(t, dir)
			_, err = scan.Run(ctx, db, r, root, func(int, int) {})
			require.ErrorContains(t, err, tt.wantErr)
			assert.True(t, strings.HasPrefix(err.Error(), "scan "+dir+": "), err.Error())

			files, err := db.Files(t.Context(), dir)
			require.NoError(t, err)
			assert.Equal(t, wantFiles, files)
			gotRoot, err := db.Root(t.Context(), dir)
			require.NoError(t, err)
			assert.Equal(t, wantRoot, gotRoot)
		})
	}
}

func TestResolveRoot(t *testing.T) {
	dir := tree(t, "Photos/a.jpg", "file.jpg")
	photos := filepath.Join(dir, "Photos")
	require.NoError(t, os.Symlink(photos, filepath.Join(dir, "link")))
	t.Chdir(dir)

	want, err := scan.ResolveRoot(photos)
	require.NoError(t, err)
	assert.Equal(t, photos, want.Path())
	for _, spelling := range []string{"Photos", "Photos/", "./Photos/../Photos", "link", filepath.Join(dir, "link") + "/"} {
		t.Run(spelling, func(t *testing.T) {
			got, err := scan.ResolveRoot(spelling)
			require.NoError(t, err)
			assert.Equal(t, want, got)
		})
	}
	_, err = scan.ResolveRoot("file.jpg")
	require.ErrorContains(t, err, "file.jpg is not a directory")
	_, err = scan.ResolveRoot("missing")
	assert.ErrorContains(t, err, "no such file or directory")
}
