//go:build integration

package media_test

import (
	"errors"
	"image"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/car12o/gpaudit/media"
)

func TestExiftool_Read_integration(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the exiftool binary")
	}
	const photoName, emptyName = "line\nbreak.jpg", "empty.jpg"
	dir := t.TempDir()
	photo, empty := filepath.Join(dir, photoName), filepath.Join(dir, emptyName)
	writeJPEG(t, photo, 8, 6)
	tag := exec.CommandContext(t.Context(), "exiftool", "-q", "-overwrite_original",
		"-DateTimeOriginal=2021:06:01 12:00:00", "-SubSecTimeOriginal=059", "-Model=6300", photoName)
	tag.Dir = dir
	out, err := tag.CombinedOutput()
	require.NoError(t, err, string(out))
	require.NoError(t, os.WriteFile(empty, nil, 0o600))
	// Names that must reach exiftool unchanged, on plain and on C-string argument-file lines.
	odd := []string{
		filepath.Join(dir, `a $@"\#.jpg `),
		filepath.Join(dir, "cr\r"),
		filepath.Join(dir, `back\slash`+"\n.jpg"),
	}
	unsupported := filepath.Join(dir, "line\nbreak@2x.jpg")
	for _, p := range append(odd, unsupported) {
		writeJPEG(t, p, 4, 2)
	}

	direct := exec.CommandContext(t.Context(), "exiftool", photoName, emptyName)
	direct.Dir = dir
	exitErr, ok := errors.AsType[*exec.ExitError](direct.Run())
	require.True(t, ok, "exiftool must fail on the empty file")
	require.Equal(t, 1, exitErr.ExitCode())

	got, err := media.Exiftool{}.Read(t.Context(), slices.Concat([]string{photo, empty, unsupported}, odd))
	require.NoError(t, err)
	want := media.Reading{
		Media: map[string]media.Metadata{photo: {
			Kind:   media.KindPhoto,
			Taken:  time.Date(2021, 6, 1, 12, 0, 0, 0, time.UTC),
			SubSec: "059",
			Width:  8,
			Height: 6,
			Model:  "6300",
		}},
		Unidentified:     []string{empty},
		UnsupportedNames: []string{unsupported},
	}
	for _, p := range odd {
		want.Media[p] = media.Metadata{Kind: media.KindPhoto, Width: 4, Height: 2}
	}
	assert.Equal(t, want, got)
}

func writeJPEG(t *testing.T, path string, width, height int) {
	t.Helper()
	f, err := os.Create(filepath.Clean(path))
	require.NoError(t, err)
	require.NoError(t, jpeg.Encode(f, image.NewGray(image.Rect(0, 0, width, height)), nil))
	require.NoError(t, f.Close())
}
