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
	assert.Equal(t, `"/a/\u202egpj.exe"`, render.Path("/a/\u202egpj.exe"), "a character that reverses the writing direction")
	family := "/a/\U0001F468\u200d\U0001F469\u200d\U0001F467.jpg"
	assert.Equal(t, family, render.Path(family), "an emoji joined from several stays as it is")
}

func TestMessage(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "plain text", in: "scan /a/b c/é.jpg: permission denied", want: "scan /a/b c/é.jpg: permission denied"},
		{name: "line feeds of joined errors stay", in: "first\nsecond", want: "first\nsecond"},
		{name: "escape sequence", in: "open /a/x\x1b[2Jy: permission denied", want: `open /a/x\x1b[2Jy: permission denied`},
		{name: "carriage return and tab", in: "a\rb\tc", want: `a\rb\tc`},
		{name: "direction override", in: "/a/\u202egpj.exe", want: `/a/\u202egpj.exe`},
		{name: "joined emoji stays", in: "/a/\U0001F468\u200d\U0001F469.jpg", want: "/a/\U0001F468\u200d\U0001F469.jpg"},
		{name: "invalid UTF-8", in: "/a/\xff.jpg: gone", want: `/a/\xff.jpg: gone`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, render.Message(tt.in))
		})
	}
}

func TestInline(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "plain text", in: "Google Pixel 7 é", want: "Google Pixel 7 é"},
		{name: "a line feed is escaped too", in: "IMG_1.jpg\nverdict present", want: `IMG_1.jpg\nverdict present`},
		{name: "escape sequences", in: "X\x1b]0;title\a\x1b[2A", want: `X\x1b]0;title\a\x1b[2A`},
		{name: "direction override", in: "\u202egpj.exe", want: `\u202egpj.exe`},
		{name: "joined emoji stays", in: "\U0001F468\u200d\U0001F469", want: "\U0001F468\u200d\U0001F469"},
		{name: "invalid UTF-8", in: "a\xffb", want: `a\xffb`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, render.Inline(tt.in))
		})
	}
}

func TestSize(t *testing.T) {
	t.Parallel()
	tests := []struct {
		bytes int64
		want  string
	}{
		{0, "0 B"}, {1023, "1023 B"}, {1024, "1.0 KiB"}, {1536, "1.5 KiB"},
		{5 << 20, "5.0 MiB"}, {28 << 30, "28.0 GiB"}, {254 << 30, "254.0 GiB"}, {3 << 40, "3.0 TiB"},
		{1<<20 - 53, "1023.9 KiB"}, {1<<20 - 1, "1.0 MiB"}, {1<<30 - 4096, "1.0 GiB"}, {-(1<<20 - 1), "-1.0 MiB"},
	}
	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, render.Size(tt.bytes))
		})
	}
}
