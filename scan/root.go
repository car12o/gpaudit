package scan

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// Root is a scan root: the absolute, cleaned, symlink-free path of a directory.
type Root struct{ path string }

// ResolveRoot makes a Root from a DIR argument. It fails when dir does not name an existing directory.
func ResolveRoot(dir string) (Root, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return Root{}, fmt.Errorf("resolve %s: %w", dir, err)
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return Root{}, fmt.Errorf("resolve %s: %w", dir, err)
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return Root{}, fmt.Errorf("resolve %s: %w", dir, err)
	}
	if !info.IsDir() {
		return Root{}, fmt.Errorf("%s is not a directory", dir)
	}
	return Root{path: filepath.Clean(resolved)}, nil
}

// Path returns the root's path.
func (r Root) Path() string {
	return r.path
}

// takeoutIndex is the page Takeout puts at the top of an export.
const takeoutIndex = "archive_browser.html"

// takeoutPhotos are names Takeout gives the Google Photos folder of an
// export. The name follows the language of the account, so the list is not
// complete; takeoutIndex recognizes the exports it misses.
var takeoutPhotos = []string{"Google Photos", "Google Fotos", "Google Foto", "Fotky Google"}

// isTakeout reports whether dir is the top of an extracted Google Takeout
// export: a directory named Takeout that holds Takeout's index page or a
// Google Photos directory.
func isTakeout(dir string) bool {
	if filepath.Base(dir) != "Takeout" {
		return false
	}
	if info, err := os.Stat(filepath.Join(dir, takeoutIndex)); err == nil && info.Mode().IsRegular() {
		return true
	}
	return slices.ContainsFunc(takeoutPhotos, func(name string) bool {
		info, err := os.Stat(filepath.Join(dir, name))
		return err == nil && info.IsDir()
	})
}
