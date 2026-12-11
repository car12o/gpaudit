package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestListShow_endToEnd scans two photos and a video, imports an export
// covering their month that holds one photo and the video, re-encoded 48 ms
// shorter, and finds the other photo.
func TestListShow_endToEnd(t *testing.T) {
	t.Parallel()
	dir := datedTree(t, map[string]string{
		"a.jpg": "2021-06-01T12:00:00", "b.jpg": "2021-06-02T12:00:00", "clip.mp4": "2021-06-03T12:00:00 duration=22288ms",
	})
	export := takeoutTree(t,
		"a.jpg=2021-06-01T12:00:00", "a.jpg.json",
		"clip.mp4=2021-06-03T12:00:00 duration=22240ms", "clip.mp4.json",
	)
	g := newGpaudit(t)
	_, _, err := g.run("scan", dir)
	require.NoError(t, err)
	_, _, err = g.run("import", export, "--covers", "2021-06")
	require.NoError(t, err)

	stdout, stderr, err := g.run("list", "missing")
	require.NoError(t, err)
	assert.Empty(t, stderr)
	assert.Equal(t, filepath.Join(dir, "b.jpg")+"\n", stdout)

	stdout, _, err = g.run("show", filepath.Join(dir, "b.jpg"))
	require.NoError(t, err)
	assert.Contains(t, squeeze(stdout), "verdict missing\nrule no imported item matches it, and its month is covered\n")

	stdout, _, err = g.run("list", "present")
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(dir, "a.jpg")+"\n"+filepath.Join(dir, "clip.mp4")+"\n", stdout)

	stdout, _, err = g.run("show", filepath.Join(dir, "clip.mp4"))
	require.NoError(t, err)
	assert.Contains(t, squeeze(stdout), "verdict present\nrule an imported item matches it\n")
	assert.Contains(t, squeeze(stdout), "\nduration 22.288s\n")
	assert.Contains(t, stdout, "    passed: kind, capture time, duration, title; skipped: sub-second, camera, aspect ratio\n")
}

func TestList(t *testing.T) {
	t.Parallel()
	a := newAudited(t)
	path := func(rel string) string { return filepath.Join(a.dir, rel) }
	link := filepath.Join(t.TempDir(), "link")
	require.NoError(t, os.Symlink(path("A"), link))
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{name: "present", args: []string{"present"}, want: []string{path("A/match.jpg"), path("B/twin1.jpg")}},
		{name: "shared", args: []string{"shared"}, want: []string{path("A/friend.jpg")}},
		{name: "missing", args: []string{"missing"}, want: []string{path("A/lost.jpg")}},
		{name: "ambiguous", args: []string{"ambiguous"}, want: []string{path("B/twin2.jpg")}},
		{name: "undated", args: []string{"undated"}, want: []string{path("A/clip.mp4")}},
		{name: "by root", args: []string{"present", "--root", path("A")}, want: []string{path("A/match.jpg")}},
		{name: "by a symlink to the root", args: []string{"present", "--root", link}, want: []string{path("A/match.jpg")}},
		{name: "by a period", args: []string{"pending", "--period", "2021-07"}, want: []string{path("A/later.jpg")}},
		{name: "by a period that holds none", args: []string{"pending", "--period", "2021-06"}},
		{name: "undated files are in no period", args: []string{"undated", "--period", "2021"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			stdout, _, err := a.g.run(append([]string{"list"}, tt.args...)...)
			require.NoError(t, err)
			var want string
			for _, p := range tt.want {
				want += p + "\n"
			}
			assert.Equal(t, want, stdout)
		})
	}
}

func TestList_terminal(t *testing.T) {
	t.Parallel()
	a := newAudited(t)
	a.g.stdoutTTY = true
	stdout, _, err := a.g.run("list", "present")
	require.NoError(t, err)
	golden(t, "list_terminal", strings.ReplaceAll(stdout, a.dir, "DIR"))
}

func TestList_pipeQuotesControlCharacters(t *testing.T) {
	t.Parallel()
	dir := tree(t, "line\nbreak.jpg", "plain.jpg")
	g := newGpaudit(t)
	_, _, err := g.run("scan", dir)
	require.NoError(t, err)
	stdout, _, err := g.run("list", "pending")
	require.NoError(t, err)
	assert.Equal(t, `"`+dir+`/line\nbreak.jpg"`+"\n"+dir+"/plain.jpg\n", stdout)
}

func TestList_errors(t *testing.T) {
	t.Parallel()
	a := newAudited(t)
	tests := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{name: "an unknown verdict", args: []string{"lost"}, wantErr: `"lost" is not a verdict: use present, shared, missing, pending, ambiguous or undated`},
		{name: "a bad period", args: []string{"missing", "--period", "June"}, wantErr: `--period: "June" is not a range`},
		{name: "an unknown root", args: []string{"missing", "--root", a.export}, wantErr: a.export + " is not a registered root"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, _, err := a.g.run(append([]string{"list"}, tt.args...)...)
			require.ErrorContains(t, err, tt.wantErr)
		})
	}

	g := newGpaudit(t)
	_, _, err := g.run("list", "lost")
	require.Error(t, err)
	assert.NoFileExists(t, g.db, "a bad argument leaves no database behind")
}

func TestList_completion(t *testing.T) {
	t.Parallel()
	g := newGpaudit(t)
	stdout, _, err := g.run("__complete", "list", "")
	require.NoError(t, err)
	assert.Equal(t, "present\nshared\nmissing\npending\nambiguous\nundated\n:4\n", stdout)
	assert.NoFileExists(t, g.db, "completing a verdict opens no database")
}
