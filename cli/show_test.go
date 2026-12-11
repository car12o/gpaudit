package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestShow_output(t *testing.T) {
	t.Parallel()
	a := newAudited(t)
	for _, name := range []string{"A/match.jpg", "A/friend.jpg", "B/twin2.jpg", "A/lost.jpg", "A/clip.mp4"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			stdout, stderr, err := a.g.run("show", filepath.Join(a.dir, name))
			require.NoError(t, err)
			assert.Empty(t, stderr)
			out := strings.NewReplacer(a.dir, "DIR", a.export, "EXPORT").Replace(stdout)
			golden(t, "show_"+strings.TrimSuffix(filepath.Base(name), filepath.Ext(name)), out)
		})
	}
}

// TestShow_nearMiss shows a photo that the match rule rejects: its imported
// copy has its capture time and name, but another camera model.
func TestShow_nearMiss(t *testing.T) {
	t.Parallel()
	dir := datedTree(t, map[string]string{"IMG_1.jpg": "2021-06-10T12:00:00 model=A"})
	export := takeoutTree(t, "IMG_1.jpg=2021-06-10T12:00:00 model=B", "IMG_1.jpg.json")
	g := newGpaudit(t)
	_, _, err := g.run("scan", dir)
	require.NoError(t, err)
	_, _, err = g.run("import", export, "--covers", "2021-06")
	require.NoError(t, err)

	stdout, _, err := g.run("show", filepath.Join(dir, "IMG_1.jpg"))
	require.NoError(t, err)
	assert.Contains(t, squeeze(stdout), "verdict missing\n")
	assert.Contains(t, stdout, "Imported items with its capture time or name:\n  IMG_1.jpg (import 1, "+export+", mobileUpload)\n")
	assert.Contains(t, stdout, "    failed: camera; passed: kind, capture time, title; skipped: sub-second, duration, aspect ratio\n")
}

// TestShow_sharedBesideOwn shows a present file that an item someone else
// added matches too: that item says so, and the user's own does not.
func TestShow_sharedBesideOwn(t *testing.T) {
	t.Parallel()
	dir := datedTree(t, map[string]string{"IMG_1.jpg": "2021-06-10T12:00:00"})
	export := takeoutTree(t,
		"IMG_1.jpg=2021-06-10T12:00:00", "IMG_1.jpg.json",
		"copy.jpg=2021-06-10T12:00:00", "copy.jpg.json="+sidecarFrom("copy.jpg", "fromSharedAlbum"),
	)
	g := newGpaudit(t)
	_, _, err := g.run("scan", dir)
	require.NoError(t, err)
	_, _, err = g.run("import", export, "--covers", "2021-06")
	require.NoError(t, err)

	stdout, _, err := g.run("show", filepath.Join(dir, "IMG_1.jpg"))
	require.NoError(t, err)
	assert.Contains(t, squeeze(stdout), "verdict present\n")
	assert.Contains(t, stdout, "  IMG_1.jpg (import 1, "+export+", mobileUpload)\n")
	assert.Contains(t, stdout, "  copy.jpg (import 1, "+export+", fromSharedAlbum, added by someone else)\n")
}

// TestShow_copy shows a copy whose own name is not the item's title: the
// title check passes through the name of its sibling, as it did for the verdict.
func TestShow_copy(t *testing.T) {
	t.Parallel()
	dir := tree(t)
	for _, name := range []string{"A/IMG_1.jpg", "B/IMG_1 (1).jpg"} {
		path := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
		require.NoError(t, os.WriteFile(path, []byte("2021-06-10T12:00:00"), 0o600))
	}
	export := takeoutTree(t, "IMG_1.jpg=2021-06-10T12:00:00", "IMG_1.jpg.json")
	g := newGpaudit(t)
	_, _, err := g.run("scan", filepath.Join(dir, "A"), filepath.Join(dir, "B"))
	require.NoError(t, err)
	_, _, err = g.run("import", export, "--covers", "2021-06")
	require.NoError(t, err)

	stdout, _, err := g.run("show", filepath.Join(dir, "B", "IMG_1 (1).jpg"))
	require.NoError(t, err)
	golden(t, "show_copy", strings.NewReplacer(dir, "DIR", export, "EXPORT").Replace(stdout))
}

// TestShow_nearMissByCopyName shows a file that nothing matched: an item
// titled with the name of its copy is listed as sharing its name.
func TestShow_nearMissByCopyName(t *testing.T) {
	t.Parallel()
	dir := tree(t)
	for _, name := range []string{"A/IMG_1.jpg", "B/renamed.jpg"} {
		path := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
		require.NoError(t, os.WriteFile(path, []byte("2021-06-10T12:00:00"), 0o600))
	}
	export := takeoutTree(t, "IMG_1.jpg=2021-06-11T09:00:00", "IMG_1.jpg.json")
	g := newGpaudit(t)
	_, _, err := g.run("scan", filepath.Join(dir, "A"), filepath.Join(dir, "B"))
	require.NoError(t, err)
	_, _, err = g.run("import", export, "--covers", "2021-06")
	require.NoError(t, err)

	stdout, _, err := g.run("show", filepath.Join(dir, "B", "renamed.jpg"))
	require.NoError(t, err)
	assert.Contains(t, squeeze(stdout), "verdict missing\n")
	assert.Contains(t, stdout, "Imported items with its capture time or name:\n  IMG_1.jpg (import 1, "+export+", mobileUpload)\n")
	assert.Contains(t, stdout, "    failed: capture time; passed: kind, title; skipped: sub-second, duration, camera, aspect ratio\n")
}

// TestShow_escapes shows, on a color terminal, a file whose camera model and
// an item whose title, link and origin hold control sequences and line feeds:
// each is printed as its escape, so none reaches the terminal.
func TestShow_escapes(t *testing.T) {
	t.Parallel()
	const retitle, cursorUp = "\x1b]0;x\a", "\x1b[2A"
	dir := datedTree(t, map[string]string{"IMG_1.jpg": "2021-06-10T12:00:00 model=" + retitle + cursorUp})
	sidecar := `{"title": "IMG_1.jpg\nverdict present", "url": "u\u001b[2Av", "photoTakenTime": {"timestamp": "1"},
		"googlePhotosOrigin": {"web\u001b]0;x\u0007": {}}}`
	export := takeoutTree(t, "IMG_1.jpg=2021-06-10T12:00:00", "IMG_1.jpg.json="+sidecar)
	g := newGpaudit(t)
	_, _, err := g.run("scan", dir)
	require.NoError(t, err)
	_, _, err = g.run("import", export, "--covers", "2021-06")
	require.NoError(t, err)

	g.stdoutTTY, g.environ = true, []string{"TERM=xterm-256color", "COLORTERM=truecolor"}
	stdout, _, err := g.run("show", filepath.Join(dir, "IMG_1.jpg"))
	require.NoError(t, err)
	require.Contains(t, stdout, "\x1b[", "the terminal shows colors, so escape sequences would pass")
	assert.NotContains(t, stdout, retitle)
	assert.NotContains(t, stdout, cursorUp)
	assert.NotContains(t, stdout, "\nverdict present")
	for _, escaped := range []string{`\x1b]0;x\a\x1b[2A`, `IMG_1.jpg\nverdict present`, `u\x1b[2Av`, `web\x1b]0;x\a`} {
		assert.Contains(t, stdout, escaped)
	}
}

func TestShow_spellings(t *testing.T) {
	t.Parallel()
	a := newAudited(t)
	link := filepath.Join(t.TempDir(), "link")
	require.NoError(t, os.Symlink(filepath.Join(a.dir, "A"), link))
	want, _, err := a.g.run("show", filepath.Join(a.dir, "A", "match.jpg"))
	require.NoError(t, err)
	got, _, err := a.g.run("show", filepath.Join(link, "match.jpg"))
	require.NoError(t, err)
	assert.Equal(t, want, got, "a file under a symlink to its root")
}

func TestShow_unindexed(t *testing.T) {
	t.Parallel()
	a := newAudited(t)
	for _, path := range []string{filepath.Join(a.dir, "A", "nope.jpg"), a.export} {
		_, _, err := a.g.run("show", path)
		require.ErrorContains(t, err, path+" is not an indexed photo or video")
	}
}
