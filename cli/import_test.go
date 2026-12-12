package cli_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/car12o/gpaudit/audit"
	"github.com/car12o/gpaudit/index"
)

// sidecarTime is the capture time, in Unix seconds, of every sidecar takeoutTree writes.
const sidecarTime = 1622548800 // 2021-06-01T12:00:00Z

// takeoutTree creates an extracted export holding files below Takeout/Google
// Photos and returns the resolved path of the folder that holds Takeout. A
// file named X.json is the sidecar of X, unless its content is given after
// a "=" in its name.
func takeoutTree(t *testing.T, files ...string) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	for _, f := range files {
		name, content, given := strings.Cut(f, "=")
		path := filepath.Join(dir, "Takeout", "Google Photos", name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
		if !given {
			content = "x"
			if media, ok := strings.CutSuffix(filepath.Base(name), ".json"); ok {
				content = sidecarFrom(media, "mobileUpload")
			}
		}
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
	return dir
}

// sidecarFrom returns the sidecar of the item titled title that arrived in
// Google Photos by origin, a member name of googlePhotosOrigin.
func sidecarFrom(title, origin string) string {
	return fmt.Sprintf(`{"title": %q, "photoTakenTime": {"timestamp": "%d"}, "url": "https://photos.google.com/photo/%s",
		"googlePhotosOrigin": {%q: {}}}`, title, sidecarTime, title, origin)
}

// imports returns the recorded imports and their items.
func (g *gpaudit) imports() ([]index.ImportSummary, []audit.RemoteItem) {
	g.t.Helper()
	db, err := index.Open(g.t.Context(), g.path())
	require.NoError(g.t, err)
	defer func() { assert.NoError(g.t, db.Close()) }()
	imports, err := db.Imports(g.t.Context())
	require.NoError(g.t, err)
	items, err := db.RemoteItems(g.t.Context())
	require.NoError(g.t, err)
	return imports, items
}

func TestImport_output(t *testing.T) {
	t.Parallel()
	dir := takeoutTree(t,
		"gpaudit-2023-11/a.jpg", "gpaudit-2023-11/a.jpg.json",
		"gpaudit-2023-11/b.mp4", "gpaudit-2023-11/b.mp4.json",
		"gpaudit-2023-11/lost.mp4.json",
		"gpaudit-2023-11/alone.jpg",
		"gpaudit-2023-11/damaged.bad", "gpaudit-2023-11/damaged.bad.json",
		"gpaudit-2023-11/junk.json={",
		"gpaudit-2023-11/metadata.json={}",
	)
	g := newGpaudit(t)
	stdout, stderr, err := g.run("import", dir, "--covers", "2023-10", "--incomplete")
	require.NoError(t, err)
	golden(t, "import", strings.ReplaceAll(stdout, dir, "EXPORT"))
	golden(t, "import_warnings", strings.ReplaceAll(stderr, dir, "EXPORT"))
}

func TestImport_albumCoverage(t *testing.T) {
	t.Parallel()
	dir := takeoutTree(t, "gpaudit-2023-10..2023-12/a.jpg", "gpaudit-2023-10..2023-12/a.jpg.json")
	g := newGpaudit(t)
	stdout, stderr, err := g.run("import", dir)
	require.NoError(t, err)
	assert.Empty(t, stderr)
	assert.Contains(t, squeeze(stdout), "covers 2023-10..2023-12\n")
	assert.NotContains(t, stdout, "ignored")
	imports, items := g.imports()
	require.Len(t, imports, 1)
	assert.Equal(t, dir, imports[0].Source)
	assert.Equal(t, 1, imports[0].Items)
	require.Len(t, items, 1)
	assert.Equal(t, "a.jpg", items[0].Title)
	assert.Equal(t, "mobileUpload", items[0].Origin)
}

func TestImport_refusals(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		files   []string
		args    []string
		wantErr string
	}{
		{name: "no coverage", files: []string{"Trip/a.jpg", "Trip/a.jpg.json"},
			wantErr: "it has no album named gpaudit-<range>; name them with --covers"},
		{name: "an album that does not parse", files: []string{"gpaudit-2023-13/a.jpg", "gpaudit-2023-13/a.jpg.json"},
			wantErr: "album gpaudit-2023-13 does not name a range"},
		{name: "a --covers that does not parse", files: []string{"a.jpg", "a.jpg.json"}, args: []string{"--covers", "2023-10..2023-09"},
			wantErr: `--covers: "2023-10..2023-09" is not a range: it ends before it starts`},
		{name: "no export", files: nil, wantErr: "no Takeout/Google Photos folder found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := tree(t, "x.jpg")
			if tt.files != nil {
				dir = takeoutTree(t, tt.files...)
			}
			g := newGpaudit(t)
			_, _, err := g.run(append([]string{"import", dir}, tt.args...)...)
			require.ErrorContains(t, err, tt.wantErr)
			assert.NoFileExists(t, g.db, "a refused import leaves no database behind")
			assert.Empty(t, g.reader.read, "and reads no metadata")
		})
	}
}

func TestImport_incomplete(t *testing.T) {
	t.Parallel()
	dir := takeoutTree(t, "a.jpg", "a.jpg.json", "lost.mp4.json", "alone.jpg")
	g := newGpaudit(t)
	stdout, stderr, err := g.run("import", dir, "--covers", "2023-10")
	require.EqualError(t, err, "the export is incomplete: 1 sidecar has no media file, 1 media file has no sidecar; to import it anyway, pass --incomplete")
	assert.Empty(t, stdout)
	sidecar := filepath.Join(dir, "Takeout/Google Photos/lost.mp4.json")
	alone := filepath.Join(dir, "Takeout/Google Photos/alone.jpg")
	assert.Equal(t, "\nSidecars with no media file:\n  "+sidecar+"\n\nMedia files with no sidecar:\n  "+alone+"\n", stderr)
	assert.NoFileExists(t, g.db)
	assert.Empty(t, g.reader.read, "what the folders show refuses the export before any media file is read")

	stdout, stderr, err = g.run("import", dir, "--covers", "2023-10", "--incomplete")
	require.NoError(t, err)
	assert.Contains(t, stdout, "\n  "+sidecar+"\n")
	assert.Equal(t, "warning: the export is incomplete: 1 sidecar has no media file, 1 media file has no sidecar\n", stderr)
	imports, items := g.imports()
	require.Len(t, imports, 1)
	assert.Equal(t, index.Gaps{OrphanSidecars: 1, UnpairedMedia: 1}, imports[0].Gaps)
	assert.Equal(t, 2, imports[0].Items)
	assert.Len(t, items, 3)
}

// TestImport_unreadableRefused imports an export whose only gaps are files
// that reading shows unreadable, so it is read before it is refused.
func TestImport_unreadableRefused(t *testing.T) {
	t.Parallel()
	dir := takeoutTree(t, "a.jpg", "a.jpg.json", "damaged.bad", "damaged.bad.json", "name.odd", "name.odd.json")
	g := newGpaudit(t)
	_, stderr, err := g.run("import", dir, "--covers", "2023-10")
	require.EqualError(t, err, "the export is incomplete: 2 media files cannot be read; to import it anyway, pass --incomplete")
	gp := filepath.Join(dir, "Takeout/Google Photos")
	assert.Equal(t, "\nMedia files that cannot be read:\n  "+gp+"/damaged.bad\n  "+gp+"/name.odd\n", stderr)
	assert.Len(t, g.reader.read, 3)
	assert.NoFileExists(t, g.db)
}

// TestImport_empty imports an export that holds an album and no file to make an item of.
func TestImport_empty(t *testing.T) {
	t.Parallel()
	dir := takeoutTree(t, "gpaudit-2023-10/metadata.json={}")
	g := newGpaudit(t)
	_, _, err := g.run("import", dir)
	require.EqualError(t, err, "the export is incomplete: it holds no item; to import it anyway, pass --incomplete")
	assert.NoFileExists(t, g.db)

	_, stderr, err := g.run("import", dir, "--incomplete")
	require.NoError(t, err)
	assert.Equal(t, "warning: the export is incomplete: it holds no item\n", stderr)
	imports, items := g.imports()
	require.Len(t, imports, 1)
	assert.Empty(t, items)
}

func TestImport_unreadable(t *testing.T) {
	t.Parallel()
	dir := takeoutTree(t,
		"a.jpg", "a.jpg.json",
		"damaged.bad", "damaged.bad.json", "stray.bad",
		"name.odd", "name.odd.json", "other.odd",
	)
	g := newGpaudit(t)
	_, _, err := g.run("import", dir, "--covers", "2023-10")
	require.ErrorContains(t, err, "the export is incomplete: 2 media files have no sidecar;")
	assert.Empty(t, g.reader.read, "the files without a sidecar refuse it before any is read")

	stdout, _, err := g.run("import", dir, "--covers", "2023-10", "--incomplete")
	require.NoError(t, err)
	out := squeeze(stdout)
	assert.Contains(t, out, "items with media 3\n")
	assert.Contains(t, out, "unreadable 4\n")
	imports, items := g.imports()
	require.Len(t, imports, 1)
	assert.Equal(t, 4, imports[0].UnreadableMedia)
	var titles []string
	for _, it := range items {
		titles = append(titles, it.Title)
	}
	assert.Equal(t, []string{"a.jpg", "damaged.bad", "name.odd"}, titles, "an unreadable file is kept only when a sidecar names it")
	assert.Zero(t, items[1].Kind, "and has no media metadata")
}

func TestImport_reimport(t *testing.T) {
	dir := takeoutTree(t, "a.jpg", "a.jpg.json")
	require.NoError(t, os.Symlink(dir, filepath.Join(filepath.Dir(dir), filepath.Base(dir)+"-link")))
	t.Chdir(filepath.Dir(dir))
	g := newGpaudit(t)
	_, _, err := g.run("import", dir, "--covers", "2023-10")
	require.NoError(t, err)

	again := "is already imported, as import 1; move a different export to a folder of its own, " +
		"or, to import the same export again, first run: gpaudit db forget import 1"
	tests := []struct {
		arg     string
		wantErr string
	}{
		{arg: filepath.Base(dir), wantErr: dir + " " + again},
		{arg: dir + "/", wantErr: dir + " " + again},
		{arg: filepath.Base(dir) + "-link", wantErr: dir + " " + again},
		{arg: filepath.Join(dir, "Takeout"), wantErr: filepath.Join(dir, "Takeout") + " lies inside " + dir + ", imported as import 1"},
	}
	for _, tt := range tests {
		t.Run(tt.arg, func(t *testing.T) {
			_, _, err := g.run("import", tt.arg, "--covers", "2023-11")
			require.ErrorContains(t, err, tt.wantErr)
		})
	}

	outer := takeoutTree(t, "b.jpg", "b.jpg.json")
	inner := filepath.Join(outer, "older")
	require.NoError(t, os.MkdirAll(filepath.Join(inner, "Takeout", "Google Photos"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(inner, "Takeout", "Google Photos", "c.jpg"), []byte("x"), 0o600))
	_, _, err = g.run("import", inner, "--covers", "2023-11", "--incomplete")
	require.NoError(t, err)
	_, _, err = g.run("import", outer, "--covers", "2023-12", "--incomplete")
	require.ErrorContains(t, err, outer+" contains "+inner+", imported as import 2")

	imports, _ := g.imports()
	assert.Len(t, imports, 2)
}
