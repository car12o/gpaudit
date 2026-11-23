package takeout_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/car12o/gpaudit/period"
	"github.com/car12o/gpaudit/takeout"
)

// takenAt is the capture time every sidecar written by sidecarFor carries.
var takenAt = time.Date(2023, 10, 6, 10, 49, 23, 0, time.UTC)

// sidecarFor returns the JSON of a sidecar for the item titled title.
func sidecarFor(title string) string {
	return fmt.Sprintf(`{"title": %q, "description": "", "photoTakenTime": {"timestamp": "%d", "formatted": "6 Oct 2023"},
		"url": "https://photos.google.com/photo/%s", "googlePhotosOrigin": {"webUpload": {"computerUpload": {}}}}`,
		title, takenAt.Unix(), title)
}

// exportDir creates files under a new directory and returns its resolved
// path. Each file maps its path, relative to the directory, to its content;
// a .json file given no content gets a sidecar for the media file it names.
func exportDir(t *testing.T, files map[string]string) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	for rel, content := range files {
		path := filepath.Join(dir, rel)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
		if content == "" && filepath.Ext(rel) == ".json" {
			content = sidecarFor(filepath.Base(rel))
		}
		if content == "" {
			content = "media"
		}
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
	return dir
}

// paired describes an entry as the paths of its media file and its sidecar, "" for either that is absent.
type paired struct{ media, sidecar string }

// entries describes the entries of e by their paths relative to dir.
func entries(t *testing.T, dir string, e takeout.Export) []paired {
	t.Helper()
	rel := func(path string) string {
		if path == "" {
			return ""
		}
		r, err := filepath.Rel(dir, path)
		require.NoError(t, err)
		return r
	}
	var got []paired
	for _, en := range e.Entries {
		p := paired{media: rel(en.Media)}
		if en.Sidecar != nil {
			p.sidecar = rel(en.Sidecar.Path)
		}
		got = append(got, p)
	}
	return got
}

func open(t *testing.T, dir string) takeout.Export {
	t.Helper()
	e, err := takeout.Open(dir)
	require.NoError(t, err)
	assert.Equal(t, dir, e.Source)
	return e
}

func TestOpen_layouts(t *testing.T) {
	t.Parallel()
	t.Run("parts in one folder, with media and sidecar apart", func(t *testing.T) {
		t.Parallel()
		dir := exportDir(t, map[string]string{
			"Takeout/Google Photos/Trip/a.jpg":                                               "",
			"Takeout (1)/Takeout/Google Photos/Trip/a.jpg.supplemental-metadata.json":        "",
			"Takeout (1)/Takeout/Google Photos/Trip/b.mp4":                                   "",
			"Takeout (8)/Takeout/Google Photos/Trip/b.mp4.supplemental-metadata.json":        "",
			"Takeout (8)/Takeout/Google Photos/Other album/c.jpg":                            "",
			"Takeout (8)/Takeout/Google Photos/Other album/c.jpg.supplemental-metadata.json": "",
			"Takeout (8)/Takeout/archive_browser.html":                                       "<html>",
			"Takeout (8)/Takeout/Google Fit/x.json":                                          "{}",
		})
		e := open(t, dir)
		assert.Equal(t, []paired{
			{media: "Takeout (1)/Takeout/Google Photos/Trip/b.mp4", sidecar: "Takeout (8)/Takeout/Google Photos/Trip/b.mp4.supplemental-metadata.json"},
			{media: "Takeout (8)/Takeout/Google Photos/Other album/c.jpg", sidecar: "Takeout (8)/Takeout/Google Photos/Other album/c.jpg.supplemental-metadata.json"},
			{media: "Takeout/Google Photos/Trip/a.jpg", sidecar: "Takeout (1)/Takeout/Google Photos/Trip/a.jpg.supplemental-metadata.json"},
		}, entries(t, dir, e))
		assert.Equal(t, []string{"Other album", "Trip"}, e.Albums)
		assert.Empty(t, e.OrphanSidecars())
		assert.Empty(t, e.UnpairedMedia())
		assert.Empty(t, e.Undecodable)
	})
	t.Run("the Takeout folder itself, with media outside any album", func(t *testing.T) {
		t.Parallel()
		top := exportDir(t, map[string]string{
			"Takeout/Google Photos/a.jpg":                            "",
			"Takeout/Google Photos/a.jpg.supplemental-metadata.json": "",
			"Takeout/Google Photos/metadata.json":                    `{"title": "Trip"}`,
		})
		dir := filepath.Join(top, "Takeout")
		e := open(t, dir)
		assert.Equal(t, []paired{{media: "Google Photos/a.jpg", sidecar: "Google Photos/a.jpg.supplemental-metadata.json"}}, entries(t, dir, e))
		assert.Empty(t, e.Albums)
	})
	t.Run("the Google Photos folder itself", func(t *testing.T) {
		t.Parallel()
		top := exportDir(t, map[string]string{"Takeout/Google Photos/a.jpg": ""})
		dir := filepath.Join(top, "Takeout", "Google Photos")
		assert.Equal(t, []paired{{media: "a.jpg"}}, entries(t, dir, open(t, dir)))
	})
	t.Run("hidden folders are skipped", func(t *testing.T) {
		t.Parallel()
		dir := exportDir(t, map[string]string{
			"Takeout/Google Photos/a.jpg":             "",
			"Takeout/Google Photos/.thumbnails/a.jpg": "",
			".trash/Takeout/Google Photos/b.jpg":      "",
		})
		assert.Equal(t, []paired{{media: "Takeout/Google Photos/a.jpg"}}, entries(t, dir, open(t, dir)))
	})
}

func TestOpen_refusals(t *testing.T) {
	t.Parallel()
	t.Run("a path in two parts", func(t *testing.T) {
		t.Parallel()
		dir := exportDir(t, map[string]string{
			"Takeout/Google Photos/Trip/a.jpg":                     "",
			"Takeout (1)/Takeout/Google Photos/Trip/a.jpg":         "",
			"Takeout/Google Photos/Trip/metadata.json":             `{"title": "Trip"}`,
			"Takeout (1)/Takeout/Google Photos/Trip/metadata.json": `{"title": "Trip"}`,
		})
		_, err := takeout.Open(dir)
		require.ErrorContains(t, err, "Trip/a.jpg is in two parts of the export: "+
			filepath.Join(dir, "Takeout/Google Photos/Trip/a.jpg")+" and "+filepath.Join(dir, "Takeout (1)/Takeout/Google Photos/Trip/a.jpg"))
	})
	t.Run("no Takeout layout", func(t *testing.T) {
		t.Parallel()
		dir := exportDir(t, map[string]string{"Google Photos/a.jpg": "", "Takeout/Fotos/b.jpg": ""})
		_, err := takeout.Open(dir)
		require.ErrorContains(t, err, "no Takeout/Google Photos folder found")
	})
	t.Run("a relative path", func(t *testing.T) {
		t.Parallel()
		_, err := takeout.Open("Takeout")
		require.ErrorContains(t, err, `"Takeout" is not an absolute path`)
	})
}

func TestOpen_sidecars(t *testing.T) {
	t.Parallel()
	dir := exportDir(t, map[string]string{
		"Takeout/Google Photos/Trip/a.jpg":                                   "",
		"Takeout/Google Photos/Trip/a(1).jpg":                                "",
		"Takeout/Google Photos/Trip/a.jpg.supplemental-metadata.json":        "",
		"Takeout/Google Photos/Trip/a.jpg.supplemental-metadata(1).json":     "",
		"Takeout/Google Photos/Trip/legacy.mp4":                              "",
		"Takeout/Google Photos/Trip/legacy.mp4.json":                         "",
		"Takeout/Google Photos/Trip/broken.jpg":                              "",
		"Takeout/Google Photos/Trip/broken.jpg.supplemental-metadata.json":   `{"title": `,
		"Takeout/Google Photos/Trip/untitled.jpg.supplemental-metadata.json": `{"url": "x"}`,
		"Takeout/Google Photos/Trip/lost.mp4.supplemental-metadata.json":     "",
		"Takeout/Google Photos/Trip/alone.jpg":                               "",
		"Takeout/Google Photos/Trip/metadata.json":                           `{"title": "Trip", "description": ""}`,
	})
	e := open(t, dir)
	gp := "Takeout/Google Photos/Trip/"
	assert.Equal(t, []paired{
		{media: gp + "a(1).jpg", sidecar: gp + "a.jpg.supplemental-metadata(1).json"},
		{media: gp + "a.jpg", sidecar: gp + "a.jpg.supplemental-metadata.json"},
		{media: gp + "alone.jpg"},
		{media: gp + "broken.jpg"},
		{media: gp + "legacy.mp4", sidecar: gp + "legacy.mp4.json"},
		{sidecar: gp + "lost.mp4.supplemental-metadata.json"},
	}, entries(t, dir, e))
	assert.Equal(t, []string{filepath.Join(dir, gp, "lost.mp4.supplemental-metadata.json")}, e.OrphanSidecars())
	assert.Equal(t, []string{filepath.Join(dir, gp, "alone.jpg"), filepath.Join(dir, gp, "broken.jpg")}, e.UnpairedMedia())
	assert.Equal(t, []string{
		filepath.Join(dir, gp, "broken.jpg.supplemental-metadata.json"),
		filepath.Join(dir, gp, "untitled.jpg.supplemental-metadata.json"),
	}, e.Undecodable)

	assert.Equal(t, &takeout.Sidecar{
		Path:     filepath.Join(dir, gp, "a.jpg.supplemental-metadata.json"),
		Title:    "a.jpg.supplemental-metadata.json",
		URL:      "https://photos.google.com/photo/a.jpg.supplemental-metadata.json",
		TakenUTC: takenAt,
		Origin:   "webUpload",
	}, e.Entries[1].Sidecar)
}

func TestOpen_sidecarFields(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		json    string
		want    takeout.Sidecar
		wantBad bool
	}{
		{name: "shared album", json: `{"title": "a.jpg", "photoTakenTime": {"timestamp": "1696565433"}, "googlePhotosOrigin": {"fromSharedAlbum": {}}}`,
			want: takeout.Sidecar{Title: "a.jpg", TakenUTC: time.Unix(1696565433, 0).UTC(), Origin: "fromSharedAlbum"}},
		{name: "no capture time and no origin", json: `{"title": "a.jpg", "url": "u"}`, want: takeout.Sidecar{Title: "a.jpg", URL: "u"}},
		{name: "two origins name none", json: `{"title": "a.jpg", "googlePhotosOrigin": {"mobileUpload": {}, "webUpload": {}}}`, want: takeout.Sidecar{Title: "a.jpg"}},
		{name: "a capture time that is not a number", json: `{"title": "a.jpg", "photoTakenTime": {"timestamp": "yesterday"}}`, wantBad: true},
		{name: "not an object", json: `["a.jpg"]`, wantBad: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := exportDir(t, map[string]string{"Takeout/Google Photos/a.jpg": "", "Takeout/Google Photos/a.jpg.json": tt.json})
			e := open(t, dir)
			if tt.wantBad {
				assert.Len(t, e.Undecodable, 1)
				assert.Equal(t, []paired{{media: "Takeout/Google Photos/a.jpg"}}, entries(t, dir, e))
				return
			}
			require.Len(t, e.Entries, 1)
			tt.want.Path = filepath.Join(dir, "Takeout/Google Photos/a.jpg.json")
			assert.Equal(t, &tt.want, e.Entries[0].Sidecar)
		})
	}
}

func TestOpen_editedCopies(t *testing.T) {
	t.Parallel()
	gp, gp1 := "Takeout/Google Photos/Trip/", "Takeout (1)/Takeout/Google Photos/Trip/"
	dir := exportDir(t, map[string]string{
		gp + "a.jpg":                                   "",
		gp + "a.jpg.supplemental-metadata.json":        "",
		gp + "a-edited.jpg":                            "",
		gp + "b.jpg":                                   "",
		gp + "b.jpg.supplemental-metadata.json":        "",
		gp1 + "b-edited.jpg":                           "",
		gp + "orphan-edited.jpg":                       "",
		gp + "c.jpg":                                   "",
		gp + "c-edited.jpg":                            "",
		gp + "c-edited.jpg.supplemental-metadata.json": "",
		"Takeout/Google Photos/Other/d-edited.jpg":     "",
		gp + "d.jpg":                                   "",
	})
	assert.Equal(t, []paired{
		{media: "Takeout/Google Photos/Other/d-edited.jpg"},
		{media: gp + "a.jpg", sidecar: gp + "a.jpg.supplemental-metadata.json"},
		{media: gp + "b.jpg", sidecar: gp + "b.jpg.supplemental-metadata.json"},
		{media: gp + "c-edited.jpg", sidecar: gp + "c-edited.jpg.supplemental-metadata.json"},
		{media: gp + "c.jpg"},
		{media: gp + "d.jpg"},
		{media: gp + "orphan-edited.jpg"},
	}, entries(t, dir, open(t, dir)), "an edited copy beside its original, in the same part or another, is skipped")
}

func ranges(t *testing.T, specs ...string) []period.Range {
	t.Helper()
	var rs []period.Range
	for _, s := range specs {
		r, err := period.Parse(s)
		require.NoError(t, err)
		rs = append(rs, r)
	}
	return rs
}

func TestExport_Coverage(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		albums      []string
		covers      []string
		wantCovered []string
		wantIgnored []string
		wantErr     string
	}{
		{name: "one album", albums: []string{"gpaudit-2023-10", "Trip"}, wantCovered: []string{"2023-10"}},
		{name: "two albums", albums: []string{"gpaudit-2024", "gpaudit-2023-10..2023-12"},
			wantCovered: []string{"2023-10..2023-12", "2024"}},
		{name: "--covers ignores the albums", albums: []string{"gpaudit-2024", "gpaudit-2023-10", "gpaudit-bogus"}, covers: []string{"2023-11"},
			wantCovered: []string{"2023-11"}, wantIgnored: []string{"2023-10", "2024"}},
		{name: "--covers alone", albums: []string{"Trip"}, covers: []string{"2023-10", "2019-06"}, wantCovered: []string{"2023-10", "2019-06"}},
		{name: "--covers ignores no album it contains", albums: []string{"gpaudit-2023-10", "gpaudit-2023-11..2023-12", "gpaudit-2024-01"},
			covers: []string{"2023-10", "2023-11..2024-01"}, wantCovered: []string{"2023-10", "2023-11..2024-01"}},
		{name: "--covers ignores an album it holds a part of", albums: []string{"gpaudit-2023"}, covers: []string{"2023-10"},
			wantCovered: []string{"2023-10"}, wantIgnored: []string{"2023"}},
		{name: "an album that does not parse", albums: []string{"gpaudit-2023-10", "gpaudit-2023-13"},
			wantErr: "album gpaudit-2023-13 does not name a range: \"2023-13\": month 13 is not between 01 and 12; rename it, or name the months with --covers"},
		{name: "neither", albums: []string{"Trip"}, wantErr: "it has no album named gpaudit-<range>; name them with --covers"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			files := map[string]string{}
			for _, a := range tt.albums {
				files["Takeout/Google Photos/"+a+"/metadata.json"] = "{}"
			}
			e := open(t, exportDir(t, files))
			covered, ignored, err := e.Coverage(ranges(t, tt.covers...))
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, ranges(t, tt.wantCovered...), covered)
			assert.Equal(t, ranges(t, tt.wantIgnored...), ignored)
		})
	}
}
