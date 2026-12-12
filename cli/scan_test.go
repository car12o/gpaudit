package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestScan_output(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		files []string
	}{
		{name: "scan", files: []string{"a.jpg", "b.jpg", "c.mp4"}},
		{name: "scan_unidentified", files: []string{"a.jpg", "notes.txt", "weird.bad", "line\nbreak.bad"}},
		{name: "scan_unsupported", files: []string{"a.jpg", "\xff.jpg", "sub/\xfe.mp4"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := tree(t, tt.files...)
			g := newGpaudit(t)
			stdout, stderr, err := g.run("scan", dir)
			require.NoError(t, err)
			assert.Empty(t, stderr)
			golden(t, tt.name, strings.ReplaceAll(stdout, dir, "ROOT"))

			g.reader.read = nil
			again, _, err := g.run("scan", dir)
			require.NoError(t, err)
			assert.Empty(t, g.reader.read, "a rescan reads no file that did not change")
			assert.Equal(t, afterCounts(stdout), afterCounts(again), "and still lists what it skipped")
		})
	}
}

// afterCounts returns what a scan prints below its first group of counts,
// which is the one that differs between a first scan and a rescan.
func afterCounts(stdout string) string {
	_, rest, _ := strings.Cut(stdout, "\n\n")
	return rest
}

func TestScan_guards(t *testing.T) {
	t.Parallel()
	dir := tree(t,
		"x/Photos/a.jpg", "x/Photos/sub/b.jpg", "x/Photos2/c.jpg", "y/z/d.jpg",
		"takeout/Takeout/Google Photos/e.jpg",
	)
	path := func(rel string) string { return filepath.Join(dir, rel) }
	scanned := func(t *testing.T) *gpaudit {
		t.Helper()
		g := newGpaudit(t)
		_, _, err := g.run("scan", path("x/Photos"))
		require.NoError(t, err)
		return g
	}

	tests := []struct {
		name    string
		dirs    []string
		wantErr string
	}{
		{name: "inside a registered root", dirs: []string{path("x/Photos/sub")}, wantErr: "is inside the root " + path("x/Photos")},
		{name: "containing a registered root", dirs: []string{path("x")}, wantErr: "contains the root " + path("x/Photos")},
		{name: "a Takeout export", dirs: []string{path("takeout/Takeout")}, wantErr: path("takeout/Takeout") + " is a Takeout export"},
		{name: "inside a Takeout export", dirs: []string{path("takeout/Takeout/Google Photos")}, wantErr: "is inside the Takeout export"},
		{name: "nested arguments", dirs: []string{path("y"), path("y/z")}, wantErr: "contains the root " + path("y/z")},
		{name: "a refused argument stops the others", dirs: []string{path("x/Photos2"), path("x")}, wantErr: path("x/Photos2") + " is inside the root " + path("x")},
		{name: "missing directory", dirs: []string{path("nope")}, wantErr: "no such file or directory"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			g := scanned(t)
			_, _, err := g.run(append([]string{"scan"}, tt.dirs...)...)
			require.ErrorContains(t, err, tt.wantErr)
			assert.Equal(t, []string{path("x/Photos")}, rootPaths(g.roots()), "nothing is scanned")
		})
	}

	g := scanned(t)
	_, _, err := g.run("scan", path("x/Photos2"), path("x/Photos2")+"/")
	require.NoError(t, err)
	assert.Equal(t, []string{path("x/Photos"), path("x/Photos2")}, rootPaths(g.roots()), "a name prefix is not nesting, and a directory given twice is one root")
}

func TestScan_rescanSpellings(t *testing.T) {
	dir := tree(t, "Photos/a.jpg")
	require.NoError(t, os.Symlink(filepath.Join(dir, "Photos"), filepath.Join(dir, "link")))
	t.Chdir(dir)
	g := newGpaudit(t)
	_, _, err := g.run("scan", filepath.Join(dir, "Photos"))
	require.NoError(t, err)

	for _, spelling := range []string{"Photos", "Photos/", filepath.Join(dir, "Photos") + "/", "link"} {
		t.Run(spelling, func(t *testing.T) {
			stdout, _, err := g.run("scan", spelling)
			require.NoError(t, err)
			assert.Contains(t, squeeze(stdout), "unchanged 1\n")
			assert.Equal(t, []string{filepath.Join(dir, "Photos")}, rootPaths(g.roots()))
		})
	}
}

func TestScan_noArguments(t *testing.T) {
	t.Parallel()
	a, b := tree(t, "a.jpg"), tree(t, "b.mp4", "c.jpg")
	g := newGpaudit(t)
	_, _, err := g.run("scan", filepath.Join(a, "missing"))
	require.ErrorContains(t, err, "no such file or directory")
	assert.NoFileExists(t, g.db, "a mistyped DIR leaves no database behind")

	_, _, err = g.run("scan")
	require.ErrorContains(t, err, "no roots are registered yet; run: gpaudit scan DIR")

	_, _, err = g.run("scan", a, b)
	require.NoError(t, err)
	g.reader.read = nil
	stdout, stderr, err := g.run("scan")
	require.NoError(t, err)
	assert.Empty(t, stderr)
	assert.Empty(t, g.reader.read, "no metadata is read for unchanged files")
	assert.Contains(t, stdout, a+"\n")
	assert.Contains(t, stdout, b+"\n")
	assert.Equal(t, 2, strings.Count(squeeze(stdout), "new 0\n"))
}

func TestScan_missingRoot(t *testing.T) {
	t.Parallel()
	gone, kept := tree(t, "a.jpg"), tree(t, "b.jpg")
	g := newGpaudit(t)
	_, _, err := g.run("scan", gone, kept)
	require.NoError(t, err)
	before := g.roots()
	require.NoError(t, os.RemoveAll(gone))
	require.NoError(t, os.WriteFile(filepath.Join(kept, "c.jpg"), []byte("x"), 0o600))

	stdout, stderr, err := g.run("scan")
	require.EqualError(t, err, "1 of 2 roots failed")
	assert.Contains(t, stderr, "error: resolve "+gone)
	assert.Contains(t, stdout, kept+"\n")
	assert.Contains(t, squeeze(stdout), "new 1\n")
	after := g.roots()
	assert.Equal(t, before[0], after[0], "the missing root is untouched")
	assert.Equal(t, 2, after[1].Photos)
}

// TestScan_movedRoot moves a registered root elsewhere and leaves a symlink
// in its place, as one does to free a disk.
func TestScan_movedRoot(t *testing.T) {
	t.Parallel()
	old := filepath.Join(tree(t, "Phone/a.jpg"), "Phone")
	moved := filepath.Join(tree(t), "Phone")
	other := tree(t, "b.jpg")
	g := newGpaudit(t)
	_, _, err := g.run("scan", old, other)
	require.NoError(t, err)
	registered := g.roots()
	require.NoError(t, os.Rename(old, moved))
	require.NoError(t, os.Symlink(moved, old))
	advice := "the root " + old + " now resolves to " + moved + "; to index it there, run: gpaudit db forget root " + old + ", then: gpaudit scan " + moved

	_, stderr, err := g.run("scan")
	require.EqualError(t, err, "1 of 2 roots failed", "the other root is still scanned")
	assert.Contains(t, stderr, "error: "+advice)
	for _, spelling := range []string{old, moved} {
		_, _, err = g.run("scan", spelling)
		require.EqualError(t, err, advice)
	}
	g.reader.read = nil
	_, _, err = g.run("scan", other)
	require.NoError(t, err, "a root that did not move is unaffected")
	assert.Empty(t, g.reader.read)
	assert.Equal(t, rootPaths(registered), rootPaths(g.roots()), "no second root appeared")

	_, _, err = g.run("db", "forget", "root", old, "--yes")
	require.NoError(t, err)
	_, _, err = g.run("scan", old)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{moved, other}, rootPaths(g.roots()))
}

func TestScan_printsErrorsSafely(t *testing.T) {
	t.Parallel()
	skipAsRoot(t)
	dir := tree(t, "a.jpg")
	hidden := filepath.Join(dir, "x\x1b[2Jy")
	const unreadable, readable = 0o000, 0o700
	require.NoError(t, os.Mkdir(hidden, unreadable))
	t.Cleanup(func() { assert.NoError(t, os.Chmod(hidden, readable)) }) //nolint:gosec // G302: a directory needs its execute bit

	g := newGpaudit(t)
	g.terminal = true
	_, stderr, err := g.run("scan", dir)
	require.EqualError(t, err, "1 of 1 roots failed")
	assert.Contains(t, stderr, `x\x1b[2Jy: permission denied`)
	assert.NotContains(t, stderr, "\x1b[2J", "a file name cannot send the terminal a command")
}
