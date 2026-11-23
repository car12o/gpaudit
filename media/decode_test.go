package media

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecode(t *testing.T) {
	t.Parallel()
	june := time.Date(2021, 6, 1, 12, 0, 0, 0, time.UTC)
	may := time.Date(2021, 5, 8, 9, 30, 0, 0, time.UTC)
	tests := []struct {
		name  string
		out   string
		paths []string
		want  Reading
	}{
		{
			name:  "numeric sub-second",
			out:   `[{"SourceFile":"/a.jpg","MIMEType":"image/jpeg","DateTimeOriginal":"2021:06:01 12:00:00","SubSecTimeOriginal":327}]`,
			paths: []string{"/a.jpg"},
			want:  Reading{Media: map[string]Metadata{"/a.jpg": {Kind: KindPhoto, Taken: june, SubSec: "327"}}},
		},
		{
			name:  "string sub-second keeps leading zeros",
			out:   `[{"SourceFile":"/a.jpg","MIMEType":"image/jpeg","DateTimeOriginal":"2021:06:01 12:00:00","SubSecTimeOriginal":"059"}]`,
			paths: []string{"/a.jpg"},
			want:  Reading{Media: map[string]Metadata{"/a.jpg": {Kind: KindPhoto, Taken: june, SubSec: "059"}}},
		},
		{
			name:  "numeric-looking model and boolean-looking make",
			out:   `[{"SourceFile":"/a.jpg","MIMEType":"image/jpeg","Make":true,"Model":6300}]`,
			paths: []string{"/a.jpg"},
			want:  Reading{Media: map[string]Metadata{"/a.jpg": {Kind: KindPhoto, Make: "true", Model: "6300"}}},
		},
		{
			name:  "all-zero original date falls back to create date",
			out:   `[{"SourceFile":"/a.jpg","MIMEType":"image/jpeg","DateTimeOriginal":"0000:00:00 00:00:00","CreateDate":"2021:05:08 09:30:00","SubSecTimeOriginal":"12"}]`,
			paths: []string{"/a.jpg"},
			want:  Reading{Media: map[string]Metadata{"/a.jpg": {Kind: KindPhoto, Taken: may}}},
		},
		{
			name:  "all-zero dates leave the file undated",
			out:   `[{"SourceFile":"/a.mp4","MIMEType":"video/mp4","DateTimeOriginal":"0000:00:00 00:00:00","CreateDate":"0000:00:00 00:00:00"}]`,
			paths: []string{"/a.mp4"},
			want:  Reading{Media: map[string]Metadata{"/a.mp4": {Kind: KindVideo}}},
		},
		{
			name:  "fractional second and zone suffix dropped",
			out:   `[{"SourceFile":"/a.jpg","MIMEType":"image/jpeg","DateTimeOriginal":"2021:06:01 12:00:00.123+01:00"}]`,
			paths: []string{"/a.jpg"},
			want:  Reading{Media: map[string]Metadata{"/a.jpg": {Kind: KindPhoto, Taken: june}}},
		},
		{
			name:  "malformed date leaves the file undated",
			out:   `[{"SourceFile":"/a.jpg","MIMEType":"image/jpeg","DateTimeOriginal":"2021:06"}]`,
			paths: []string{"/a.jpg"},
			want:  Reading{Media: map[string]Metadata{"/a.jpg": {Kind: KindPhoto}}},
		},
		{
			name:  "photo prefers the original date",
			out:   `[{"SourceFile":"/a.jpg","MIMEType":"image/jpeg","DateTimeOriginal":"2021:06:01 12:00:00","CreateDate":"2021:05:08 09:30:00","SubSecTimeOriginal":"5"}]`,
			paths: []string{"/a.jpg"},
			want:  Reading{Media: map[string]Metadata{"/a.jpg": {Kind: KindPhoto, Taken: june, SubSec: "5"}}},
		},
		{
			name:  "video prefers the create date",
			out:   `[{"SourceFile":"/a.mov","MIMEType":"video/quicktime","DateTimeOriginal":"2021:06:01 12:00:00","CreateDate":"2021:05:08 09:30:00","SubSecTimeOriginal":"5"}]`,
			paths: []string{"/a.mov"},
			want:  Reading{Media: map[string]Metadata{"/a.mov": {Kind: KindVideo, Taken: may}}},
		},
		{
			name:  "video without create date uses the original date",
			out:   `[{"SourceFile":"/a.mov","MIMEType":"video/quicktime","DateTimeOriginal":"2021:06:01 12:00:00","SubSecTimeOriginal":"5"}]`,
			paths: []string{"/a.mov"},
			want:  Reading{Media: map[string]Metadata{"/a.mov": {Kind: KindVideo, Taken: june, SubSec: "5"}}},
		},
		{
			name:  "sub-second dropped with the create date",
			out:   `[{"SourceFile":"/a.jpg","MIMEType":"image/jpeg","CreateDate":"2021:05:08 09:30:00","SubSecTimeOriginal":"059"}]`,
			paths: []string{"/a.jpg"},
			want:  Reading{Media: map[string]Metadata{"/a.jpg": {Kind: KindPhoto, Taken: may}}},
		},
		{
			name: "video dimensions, duration, make and model",
			out: `[{"SourceFile":"/clip.MP4","MIMEType":"video/mp4","CreateDate":"2021:05:08 09:30:00","Duration":22.2889333333333,
				"ImageWidth":2720,"ImageHeight":1530,"Make":"DJI","Model":"DJI Osmo Action"}]`,
			paths: []string{"/clip.MP4"},
			want: Reading{Media: map[string]Metadata{"/clip.MP4": {
				Kind: KindVideo, Taken: may, Duration: 22288933333, Width: 2720, Height: 1530, Make: "DJI", Model: "DJI Osmo Action",
			}}},
		},
		{
			name:  "duration is kept for videos only",
			out:   `[{"SourceFile":"/a.gif","MIMEType":"image/gif","Duration":1.5}]`,
			paths: []string{"/a.gif"},
			want:  Reading{Media: map[string]Metadata{"/a.gif": {Kind: KindPhoto}}},
		},
		{
			name:  "duration too large for a time.Duration",
			out:   `[{"SourceFile":"/a.mp4","MIMEType":"video/mp4","Duration":1.8446744073709552e16}]`,
			paths: []string{"/a.mp4"},
			want:  Reading{Media: map[string]Metadata{"/a.mp4": {Kind: KindVideo}}},
		},
		{
			name:  "duration that is not finite",
			out:   `[{"SourceFile":"/a.mp4","MIMEType":"video/mp4","Duration":"Inf"},{"SourceFile":"/b.mp4","MIMEType":"video/mp4","Duration":"NaN"}]`,
			paths: []string{"/a.mp4", "/b.mp4"},
			want:  Reading{Media: map[string]Metadata{"/a.mp4": {Kind: KindVideo}, "/b.mp4": {Kind: KindVideo}}},
		},
		{
			name:  "negative duration",
			out:   `[{"SourceFile":"/a.mp4","MIMEType":"video/mp4","Duration":-3}]`,
			paths: []string{"/a.mp4"},
			want:  Reading{Media: map[string]Metadata{"/a.mp4": {Kind: KindVideo}}},
		},
		{
			name:  "invalid UTF-8 in a tag is replaced, not dropped",
			out:   "[{\"SourceFile\":\"/a.jpg\",\"MIMEType\":\"image/jpeg\",\"Model\":\"Cam\xffra\"}]",
			paths: []string{"/a.jpg"},
			want:  Reading{Media: map[string]Metadata{"/a.jpg": {Kind: KindPhoto, Model: "Cam�ra"}}},
		},
		{
			name:  "missing optional fields and a non-digit sub-second",
			out:   `[{"SourceFile":"/a.png","MIMEType":"image/png","SubSecTimeOriginal":"x1","ImageWidth":"wide"}]`,
			paths: []string{"/a.png"},
			want:  Reading{Media: map[string]Metadata{"/a.png": {Kind: KindPhoto}}},
		},
		{
			name:  "known non-media type is neither media nor unidentified",
			out:   `[{"SourceFile":"/notes.txt","MIMEType":"text/plain"}]`,
			paths: []string{"/notes.txt"},
			want:  Reading{Media: map[string]Metadata{}},
		},
		{
			name:  "entry with no MIME type is unidentified",
			out:   `[{"SourceFile":"/empty.jpg"},{"SourceFile":"/b.jpg","MIMEType":"image/jpeg"}]`,
			paths: []string{"/empty.jpg", "/b.jpg"},
			want:  Reading{Media: map[string]Metadata{"/b.jpg": {Kind: KindPhoto}}, Unidentified: []string{"/empty.jpg"}},
		},
		{
			name:  "path the output omits is unidentified",
			out:   `[{"SourceFile":"/b.jpg","MIMEType":"image/jpeg"}]`,
			paths: []string{"/gone.jpg", "/b.jpg"},
			want:  Reading{Media: map[string]Metadata{"/b.jpg": {Kind: KindPhoto}}, Unidentified: []string{"/gone.jpg"}},
		},
		{
			name:  "empty output leaves every path unidentified",
			out:   "",
			paths: []string{"/gone.jpg", "/gone.mp4"},
			want:  Reading{Media: map[string]Metadata{}, Unidentified: []string{"/gone.jpg", "/gone.mp4"}},
		},
		{
			name:  "path with a line break",
			out:   `[{"SourceFile":"/a\nb.jpg","MIMEType":"image/jpeg"}]`,
			paths: []string{"/a\nb.jpg"},
			want:  Reading{Media: map[string]Metadata{"/a\nb.jpg": {Kind: KindPhoto}}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := decode([]byte(tt.out), tt.paths)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestDecode_malformed(t *testing.T) {
	t.Parallel()
	_, err := decode([]byte(`[{"SourceFile":`), []string{"/a.jpg"})
	assert.ErrorContains(t, err, "decode exiftool output")
}

func TestKind_String(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "photo", KindPhoto.String())
	assert.Equal(t, "video", KindVideo.String())
	assert.Equal(t, "unknown", KindUnknown.String())
}
