package cli_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// datedTree creates files holding the capture times fakeReader reads, and
// returns the resolved path of their directory.
func datedTree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := tree(t)
	for name, content := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600))
	}
	return dir
}

func TestPlan_output(t *testing.T) {
	t.Parallel()
	local := map[string]string{
		"a.jpg":     "2021-06-15T12:00:00",
		"b.jpg":     "2021-06-16T12:00:00 ",
		"end.jpg":   "2021-06-30T23:00:00",  // within 24 hours of July
		"start.jpg": "2021-07-01T02:00:00",  // within 24 hours of June
		"late.jpg":  "2021-09-10T08:00:00 ", // far from any boundary
		"clip.mp4":  "x",                    // undated
	}
	tests := []struct {
		name   string
		covers string // "" for no import
	}{
		{name: "plan_no_imports"},
		{name: "plan_partial", covers: "2021-06"},
		{name: "plan_nothing_pending", covers: "2021-06..2021-09"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			g := newGpaudit(t)
			_, _, err := g.run("scan", datedTree(t, local))
			require.NoError(t, err)
			if tt.covers != "" {
				_, _, err = g.run("import", takeoutTree(t, "other.jpg=2020-01-01T00:00:00", "other.jpg.json"), "--covers", tt.covers)
				require.NoError(t, err)
			}
			stdout, stderr, err := g.run("plan")
			require.NoError(t, err)
			assert.Empty(t, stderr)
			golden(t, tt.name, stdout)
		})
	}
}

func TestPlan_empty(t *testing.T) {
	t.Parallel()
	g := newGpaudit(t)
	stdout, _, err := g.run("plan")
	require.NoError(t, err)
	assert.Equal(t, "No photos or videos are indexed.\nnext: gpaudit scan DIR\n", stdout)
}
