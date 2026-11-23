//go:build integration

package media_test

import (
	"encoding/binary"
	"errors"
	"image"
	"image/jpeg"
	"math"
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
	// The clip's creation time, in the seconds since 1904 that MP4 counts, and its length.
	const clipCreated, clipMillis = 3703311000, 5000
	video := filepath.Join(dir, "clip.mp4")
	writeMP4(t, video, clipCreated, clipMillis, 320, 240)

	direct := exec.CommandContext(t.Context(), "exiftool", photoName, emptyName)
	direct.Dir = dir
	exitErr, ok := errors.AsType[*exec.ExitError](direct.Run())
	require.True(t, ok, "exiftool must fail on the empty file")
	require.Equal(t, 1, exitErr.ExitCode())

	got, err := new(media.Exiftool).Read(t.Context(), slices.Concat([]string{photo, empty, unsupported, video}, odd))
	require.NoError(t, err)
	want := media.Reading{
		Media: map[string]media.Metadata{
			photo: {
				Kind:   media.KindPhoto,
				Taken:  time.Date(2021, 6, 1, 12, 0, 0, 0, time.UTC),
				SubSec: "059",
				Width:  8,
				Height: 6,
				Model:  "6300",
			},
			video: {
				Kind:     media.KindVideo,
				Taken:    time.Date(2021, 5, 8, 9, 30, 0, 0, time.UTC),
				Duration: clipMillis * time.Millisecond,
				Width:    320,
				Height:   240,
			},
		},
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

// writeMP4 writes the smallest MP4 that carries a creation time, in seconds
// since 1904-01-01, a duration in milliseconds, and the dimensions of one
// track: a file type box and a movie box holding a movie header and a track
// header, with no media data.
func writeMP4(t *testing.T, path string, created, millis, width, height uint32) {
	t.Helper()
	const timescale = 1000 // units per second in which the headers count time
	stamp, length := be32(created), be32(millis)
	identity := slices.Concat(be32(0x00010000), make([]byte, 12), be32(0x00010000), make([]byte, 12), be32(0x40000000))

	movieHeader := box("mvhd",
		make([]byte, 4), // version and flags
		stamp, stamp, be32(timescale), length,
		be32(0x00010000), // rate 1.0
		[]byte{1, 0},     // volume 1.0
		make([]byte, 10), // reserved
		identity,
		make([]byte, 24), // predefined
		be32(2),          // next track ID
	)
	trackHeader := box("tkhd",
		[]byte{0, 0, 0, 3}, // version, and the flags "enabled" and "in movie"
		stamp, stamp,
		be32(1),         // track ID
		make([]byte, 4), // reserved
		length,
		make([]byte, 8), // reserved
		make([]byte, 8), // layer, alternate group, volume, reserved
		identity,
		be32(width<<16), be32(height<<16), // 16.16 fixed point
	)
	file := slices.Concat(
		box("ftyp", []byte("isom"), be32(0x200), []byte("isommp42")),
		box("moov", movieHeader, box("trak", trackHeader)),
	)
	require.NoError(t, os.WriteFile(path, file, 0o600))
}

// box returns an MP4 box of the given type holding parts, which must be small
// enough for the box's 32-bit size.
func box(kind string, parts ...[]byte) []byte {
	body := slices.Concat(parts...)
	const header = 8 // the size and type that start every box
	size := header + len(body)
	if size < 0 || size > math.MaxUint32 {
		panic("box too large")
	}
	return slices.Concat(be32(uint32(size)), []byte(kind), body)
}

func be32(v uint32) []byte {
	return binary.BigEndian.AppendUint32(nil, v)
}
