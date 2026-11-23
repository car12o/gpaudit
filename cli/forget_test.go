package cli_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDBForgetRoot(t *testing.T) {
	t.Parallel()
	setup := func(t *testing.T) (*gpaudit, string, string) {
		t.Helper()
		g := newGpaudit(t)
		gone, kept := tree(t, "a.jpg", "b.jpg", "notes.txt"), tree(t, "c.jpg")
		_, _, err := g.run("scan", gone, kept)
		require.NoError(t, err)
		return g, gone, kept
	}
	t.Run("refuses without a terminal or --yes", func(t *testing.T) {
		t.Parallel()
		g, gone, _ := setup(t)
		_, _, err := g.run("db", "forget", "root", gone)
		require.ErrorContains(t, err, "Forget "+gone+" and its 2 indexed files? there is no terminal to ask on, so pass --yes to confirm")
		assert.Len(t, g.roots(), 2)
	})
	t.Run("an interactive no changes nothing", func(t *testing.T) {
		t.Parallel()
		g, gone, _ := setup(t)
		g.stdin, g.terminal = "n\n", true
		stdout, stderr, err := g.run("db", "forget", "root", gone)
		require.NoError(t, err)
		assert.Equal(t, "Forget "+gone+" and its 2 indexed files? [y/N] ", stderr)
		assert.Equal(t, "Nothing changed.\n", stdout)
		assert.Len(t, g.roots(), 2)
	})
	t.Run("an interactive yes forgets", func(t *testing.T) {
		t.Parallel()
		g, gone, kept := setup(t)
		g.stdin, g.terminal = "yes\n", true
		stdout, _, err := g.run("db", "forget", "root", gone)
		require.NoError(t, err)
		assert.Equal(t, "Forgot "+gone+" and its 2 files\n", stdout)
		assert.Equal(t, []string{kept}, rootPaths(g.roots()))
	})
	t.Run("--yes forgets a root whose directory is gone", func(t *testing.T) {
		t.Parallel()
		g, gone, kept := setup(t)
		require.NoError(t, os.RemoveAll(gone))
		_, _, err := g.run("db", "forget", "root", gone+"/", "--yes")
		require.NoError(t, err)
		assert.Equal(t, []string{kept}, rootPaths(g.roots()))
	})
	t.Run("by a symlink to the root", func(t *testing.T) {
		t.Parallel()
		g, gone, kept := setup(t)
		link := filepath.Join(t.TempDir(), "link")
		require.NoError(t, os.Symlink(gone, link))
		_, _, err := g.run("db", "forget", "root", link, "--yes")
		require.NoError(t, err)
		assert.Equal(t, []string{kept}, rootPaths(g.roots()))
	})
	t.Run("an unknown root", func(t *testing.T) {
		t.Parallel()
		g, gone, _ := setup(t)
		_, _, err := g.run("db", "forget", "root", filepath.Join(gone, "sub"), "--yes")
		require.ErrorContains(t, err, "is not a registered root")
	})
}
