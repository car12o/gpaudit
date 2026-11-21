package render_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/car12o/gpaudit/render"
)

func TestNumber(t *testing.T) {
	t.Parallel()
	tests := []struct {
		n    int
		want string
	}{
		{0, "0"}, {7, "7"}, {999, "999"}, {1000, "1,000"}, {2246, "2,246"},
		{100000, "100,000"}, {1234567, "1,234,567"}, {-1234, "-1,234"},
	}
	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, render.Number(tt.n))
		})
	}
}

func TestPath(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "/a/b c/é.jpg", render.Path("/a/b c/é.jpg"))
	assert.Equal(t, `"/a/line\nbreak.jpg"`, render.Path("/a/line\nbreak.jpg"))
	assert.Equal(t, `"/a/\xff.jpg"`, render.Path("/a/\xff.jpg"))
}

func TestSize(t *testing.T) {
	t.Parallel()
	tests := []struct {
		bytes int64
		want  string
	}{
		{0, "0 B"}, {1023, "1023 B"}, {1024, "1.0 KiB"}, {1536, "1.5 KiB"},
		{5 << 20, "5.0 MiB"}, {28 << 30, "28.0 GiB"}, {254 << 30, "254.0 GiB"}, {3 << 40, "3.0 TiB"},
	}
	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, render.Size(tt.bytes))
		})
	}
}
