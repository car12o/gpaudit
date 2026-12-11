package render_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/car12o/gpaudit/audit"
	"github.com/car12o/gpaudit/render"
)

func TestBar(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		n, total int
		want     int
	}{
		{name: "the whole", n: 2720, total: 2720, want: 30},
		{name: "a half", n: 1, total: 2, want: 15},
		{name: "a sliver gets one cell", n: 1, total: 2720, want: 1},
		{name: "nothing", n: 0, total: 2720, want: 0},
		{name: "no total", n: 0, total: 0, want: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			bar := plain(t, render.Bar(tt.n, tt.total, render.Good))
			assert.Equal(t, strings.Repeat("█", tt.want)+"\n", bar)
		})
	}
}

func TestPercent(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "2.2%", render.Percent(61, 2720))
	assert.Equal(t, "100.0%", render.Percent(2720, 2720))
	assert.Equal(t, "0.0%", render.Percent(0, 0))
}

func TestVerdictRole(t *testing.T) {
	t.Parallel()
	looks := make(map[string]audit.Verdict)
	for _, v := range audit.Verdicts {
		look := render.VerdictRole(v).Render("x")
		other, taken := looks[look]
		assert.False(t, taken, "%s looks like %s", v, other)
		looks[look] = v
	}
}

func TestVerdictCount(t *testing.T) {
	t.Parallel()
	for _, v := range audit.Verdicts {
		assert.NotEqual(t, render.Plain, render.VerdictRole(v), v.String())
		assert.Equal(t, render.VerdictRole(v).Render("1,234"), render.VerdictCount(v, 1234))
		assert.Equal(t, "0", render.VerdictCount(v, 0), "zero is not styled")
	}
}
