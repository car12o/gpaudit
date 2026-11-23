package media

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestArgFile(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "/a.jpg\n#[CSTR]/b\\n.jpg\n", argFile([]string{"/a.jpg", "/b\n.jpg"}))
	assert.Empty(t, argFile(nil))
}

func TestArgLine(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		path string
		want string
	}{
		{name: "plain", path: "/a/b.jpg", want: "/a/b.jpg\n"},
		{name: "characters a plain line keeps", path: "/a/$@\"\\#\t x.jpg ", want: "/a/$@\"\\#\t x.jpg \n"},
		{name: "carriage return inside", path: "/a/c\rd.jpg", want: "/a/c\rd.jpg\n"},
		{name: "line feed", path: "/a/line\nbreak.jpg", want: `#[CSTR]/a/line\nbreak.jpg` + "\n"},
		{name: "trailing carriage return", path: "/a/cr\r", want: `#[CSTR]/a/cr\r` + "\n"},
		{name: "backslash on a C-string line", path: "/a/b\\n\n", want: `#[CSTR]/a/b\\n\n` + "\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, argLine(tt.path))
		})
	}
}

func TestPassable(t *testing.T) {
	t.Parallel()
	tests := []struct {
		path string
		want bool
	}{
		{path: "/a/$@.jpg", want: true},
		{path: "/a/line\nbreak.jpg", want: true},
		{path: "/a/cr\r", want: true},
		{path: "/a/line\n$.jpg", want: false},
		{path: "/a/at@\r", want: false},
		{path: "/a/c\rd@.jpg", want: true},
	}
	for _, tt := range tests {
		t.Run(strconv.Quote(tt.path), func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, passable(tt.path))
		})
	}
}
