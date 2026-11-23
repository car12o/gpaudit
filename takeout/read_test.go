package takeout_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/car12o/gpaudit/audit"
	"github.com/car12o/gpaudit/media"
	"github.com/car12o/gpaudit/takeout"
)

// photoAt is the metadata fakeReader gives every .jpg file.
var photoAt = media.Metadata{Kind: media.KindPhoto, Taken: time.Date(2023, 10, 6, 14, 49, 23, 0, time.UTC), SubSec: "059"}

// fakeReader classifies a path by its extension: .jpg is a photo, .bad
// unidentified, .odd a name it cannot be given, and anything else a known
// type that is neither photo nor video. It counts its calls.
type fakeReader struct {
	calls int
}

func (f *fakeReader) Read(_ context.Context, paths []string) (media.Reading, error) {
	f.calls++
	r := media.Reading{Media: make(map[string]media.Metadata)}
	for _, p := range paths {
		switch filepath.Ext(p) {
		case ".jpg":
			r.Media[p] = photoAt
		case ".bad":
			r.Unidentified = append(r.Unidentified, p)
		case ".odd":
			r.UnsupportedNames = append(r.UnsupportedNames, p)
		}
	}
	return r, nil
}

func TestRead(t *testing.T) {
	t.Parallel()
	gp := "Takeout/Google Photos/"
	dir := exportDir(t, map[string]string{
		gp + "a.jpg":                                  "",
		gp + "a.jpg.supplemental-metadata.json":       "",
		gp + "alone.jpg":                              "",
		gp + "lost.mp4.supplemental-metadata.json":    "",
		gp + "damaged.bad":                            "",
		gp + "damaged.bad.supplemental-metadata.json": "",
		gp + "stray.bad":                              "",
		gp + "name.odd":                               "",
		gp + "name.odd.supplemental-metadata.json":    "",
		gp + "notes.txt":                              "",
	})
	e := open(t, dir)
	var reports [][2]int
	b, err := takeout.Read(t.Context(), &fakeReader{}, e, func(done, total int) { reports = append(reports, [2]int{done, total}) })
	require.NoError(t, err)
	assert.Equal(t, [][2]int{{0, 6}, {6, 6}}, reports)

	path := func(name string) string { return filepath.Join(dir, gp, name) }
	sidecar := func(media string) (title, url string) {
		return media + ".supplemental-metadata.json", "https://photos.google.com/photo/" + media + ".supplemental-metadata.json"
	}
	aTitle, aURL := sidecar("a.jpg")
	dTitle, dURL := sidecar("damaged.bad")
	lTitle, lURL := sidecar("lost.mp4")
	nTitle, nURL := sidecar("name.odd")
	assert.Equal(t, []audit.RemoteItem{
		{Metadata: photoAt, Title: aTitle, URL: aURL, Origin: "webUpload", HasMedia: true, TakenUTC: takenAt, Size: 5},
		{Metadata: photoAt, Title: "alone.jpg", HasMedia: true, Size: 5},
		{Title: dTitle, URL: dURL, Origin: "webUpload", HasMedia: true, TakenUTC: takenAt, Size: 5},
		{Title: lTitle, URL: lURL, Origin: "webUpload", TakenUTC: takenAt},
		{Title: nTitle, URL: nURL, Origin: "webUpload", HasMedia: true, TakenUTC: takenAt, Size: 5},
	}, b.Items, "an unreadable file with no sidecar is left out")
	assert.Equal(t, []string{path("damaged.bad"), path("name.odd"), path("notes.txt"), path("stray.bad")}, b.Unreadable)

	err = b.Incomplete()
	incomplete, ok := errors.AsType[*takeout.IncompleteError](err)
	require.True(t, ok, "got %v", err)
	assert.Equal(t, takeout.IncompleteError{
		OrphanSidecars: []string{path("lost.mp4.supplemental-metadata.json")},
		UnpairedMedia:  []string{path("alone.jpg"), path("notes.txt"), path("stray.bad")},
		Unreadable:     []string{path("damaged.bad"), path("name.odd"), path("notes.txt"), path("stray.bad")},
	}, *incomplete)
	require.EqualError(t, err, "the export is incomplete: 1 sidecar has no media file, 3 media files have no sidecar, 4 media files cannot be read")
}

func TestRead_complete(t *testing.T) {
	t.Parallel()
	files := map[string]string{}
	for _, name := range []string{"a", "b", "c"} {
		files["Takeout/Google Photos/"+name+".jpg"] = ""
		files["Takeout/Google Photos/"+name+".jpg.json"] = ""
	}
	reader := &fakeReader{}
	b, err := takeout.Read(t.Context(), reader, open(t, exportDir(t, files)), func(int, int) {})
	require.NoError(t, err)
	assert.Len(t, b.Items, 3)
	assert.Empty(t, b.Unreadable)
	require.NoError(t, b.Incomplete())
	assert.Equal(t, 1, reader.calls)
}

func TestExport_Incomplete(t *testing.T) {
	t.Parallel()
	gp := "Takeout/Google Photos/"
	t.Run("a complete export", func(t *testing.T) {
		t.Parallel()
		e := open(t, exportDir(t, map[string]string{gp + "a.jpg": "", gp + "a.jpg.json": ""}))
		require.NoError(t, e.Incomplete())
	})
	t.Run("gaps the folders show", func(t *testing.T) {
		t.Parallel()
		dir := exportDir(t, map[string]string{gp + "a.jpg": "", gp + "a.jpg.json": "", gp + "lost.mp4.json": "", gp + "alone.jpg": ""})
		err := open(t, dir).Incomplete()
		incomplete, ok := errors.AsType[*takeout.IncompleteError](err)
		require.True(t, ok, "got %v", err)
		assert.Equal(t, takeout.IncompleteError{
			OrphanSidecars: []string{filepath.Join(dir, gp, "lost.mp4.json")},
			UnpairedMedia:  []string{filepath.Join(dir, gp, "alone.jpg")},
		}, *incomplete)
	})
	t.Run("an export without a file", func(t *testing.T) {
		t.Parallel()
		e := open(t, exportDir(t, map[string]string{gp + "gpaudit-2023-10/metadata.json": "{}"}))
		require.EqualError(t, e.Incomplete(), "the export is incomplete: it holds no item")
	})
}

// TestRead_noItem reads an export whose only file is left out of its items.
func TestRead_noItem(t *testing.T) {
	t.Parallel()
	dir := exportDir(t, map[string]string{"Takeout/Google Photos/stray.bad": ""})
	b, err := takeout.Read(t.Context(), &fakeReader{}, open(t, dir), func(int, int) {})
	require.NoError(t, err)
	assert.Empty(t, b.Items)
	require.EqualError(t, b.Incomplete(), "the export is incomplete: 1 media file has no sidecar, 1 media file cannot be read, it holds no item")
}

func TestRead_canceled(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	dir := exportDir(t, map[string]string{"Takeout/Google Photos/a.jpg": ""})
	_, err := takeout.Read(ctx, &fakeReader{}, open(t, dir), func(int, int) {})
	require.ErrorIs(t, err, context.Canceled)
	assert.True(t, strings.HasPrefix(err.Error(), "read export "+dir))
}
