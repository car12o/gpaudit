package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// audited holds a scanned and imported database with one file of each verdict.
type audited struct {
	g      *gpaudit
	dir    string // holds the roots A and B
	export string
}

// newAudited scans two roots and imports an export covering June 2021 that
// holds match.jpg, twin1.jpg and, from a shared album, friend.jpg. The files
// judge as:
//
//	A/match.jpg   present: the export holds it
//	A/friend.jpg  shared: the export holds it, and someone else added it
//	A/lost.jpg    missing: June is covered and the export lacks it
//	A/later.jpg   pending: July is not covered
//	A/clip.mp4    undated
//	B/twin1.jpg   present: its twin shares its match, and its name tells it apart
//	B/twin2.jpg   ambiguous: it shares twin1's match
func newAudited(t *testing.T) audited {
	t.Helper()
	dir := tree(t)
	for name, content := range map[string]string{
		"A/match.jpg":  "2021-06-01T12:00:00",
		"A/friend.jpg": "2021-06-04T12:00:00",
		"A/lost.jpg":   "2021-06-02T12:00:00",
		"A/later.jpg":  "2021-07-15T12:00:00",
		"A/clip.mp4":   "x",
		"B/twin1.jpg":  "2021-06-03T12:00:00",
		"B/twin2.jpg":  "2021-06-03T12:00:00 ",
	} {
		path := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
	export := takeoutTree(t,
		"match.jpg=2021-06-01T12:00:00", "match.jpg.json",
		"twin1.jpg=2021-06-03T12:00:00", "twin1.jpg.json",
		"friend.jpg=2021-06-04T12:00:00", "friend.jpg.json="+sidecarFrom("friend.jpg", "fromSharedAlbum"),
	)
	g := newGpaudit(t)
	_, _, err := g.run("scan", filepath.Join(dir, "A"), filepath.Join(dir, "B"))
	require.NoError(t, err)
	_, _, err = g.run("import", export, "--covers", "2021-06")
	require.NoError(t, err)
	return audited{g: g, dir: dir, export: export}
}

func TestStatus_output(t *testing.T) {
	t.Parallel()
	a := newAudited(t)
	tests := []struct {
		name string
		args []string
	}{
		{name: "status", args: []string{"status"}},
		{name: "status_by_period", args: []string{"status", "--by", "period"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			stdout, stderr, err := a.g.run(tt.args...)
			require.NoError(t, err)
			assert.Empty(t, stderr)
			golden(t, tt.name, stdout)
		})
	}
}

func TestStatus_byRoot(t *testing.T) {
	t.Parallel()
	a := newAudited(t)
	stdout, _, err := a.g.run("status", "--by", "root")
	require.NoError(t, err)
	// Root paths vary in length, so the golden file holds the table with its columns squeezed.
	golden(t, "status_by_root", squeeze(strings.ReplaceAll(stdout, a.dir, "DIR")))
}

func TestStatus_empty(t *testing.T) {
	t.Parallel()
	g := newGpaudit(t)
	for _, by := range []string{"", "period", "root"} {
		stdout, _, err := g.run("status", "--by", by)
		require.NoError(t, err)
		golden(t, "status_empty", stdout)
	}
}

func TestStatus_badView(t *testing.T) {
	t.Parallel()
	g := newGpaudit(t)
	_, _, err := g.run("status", "--by", "album")
	require.EqualError(t, err, `--by "album": use period or root`)
	assert.NoFileExists(t, g.db)
}

func TestStatus_hint(t *testing.T) {
	t.Parallel()
	g := newGpaudit(t)
	_, _, err := g.run("scan", tree(t, "a.jpg"))
	require.NoError(t, err)
	stdout, _, err := g.run("status")
	require.NoError(t, err)
	assert.Contains(t, stdout, "next: gpaudit plan\n", "pending files need an export")

	export := takeoutTree(t, "a.jpg", "a.jpg.json="+sidecarFrom("a.jpg", "fromPartnerSharing"))
	_, _, err = g.run("import", export, "--covers", "2021-06")
	require.NoError(t, err)
	stdout, _, err = g.run("status")
	require.NoError(t, err)
	assert.Contains(t, stdout, "next: gpaudit list shared\n", "shared files are what is left to look at")

	_, _, err = g.run("scan", datedTree(t, map[string]string{"later.jpg": "2021-07-15T12:00:00"}))
	require.NoError(t, err)
	stdout, _, err = g.run("status")
	require.NoError(t, err)
	assert.Contains(t, stdout, "next: gpaudit plan\n", "a pending file comes before shared ones")
}
