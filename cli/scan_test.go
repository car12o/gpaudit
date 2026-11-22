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
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := tree(t, tt.files...)
			stdout, stderr, err := newGpaudit(t).run("scan", dir)
			require.NoError(t, err)
			assert.Empty(t, stderr)
			golden(t, tt.name, strings.ReplaceAll(stdout, dir, "ROOT"))
		})
	}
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
	_, _, err := g.run("scan", path("x/Photos2"))
	require.NoError(t, err)
	assert.Equal(t, []string{path("x/Photos"), path("x/Photos2")}, rootPaths(g.roots()), "a name prefix is not nesting")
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
	_, _, err := g.run("scan")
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
