package scan

import (
	"fmt"
	"path/filepath"
)

// Admit checks that root may be scanned alongside others, the resolved
// paths of the roots already registered or being added with it. A root equal
// to one of them is a rescan. Admit refuses a root inside or containing
// another, compared by path component, so that no file is indexed twice, and
// a root that is a Takeout export or lies inside one, whose files are Google's
// copies rather than local media.
func Admit(root Root, others []string) error {
	for _, r := range others {
		switch {
		case within(root.path, r):
			return fmt.Errorf("%s is inside the root %s", root.path, r)
		case within(r, root.path):
			return fmt.Errorf("%s contains the root %s", root.path, r)
		}
	}
	if isTakeout(root.path) {
		return fmt.Errorf("%s is a Takeout export", root.path)
	}
	for dir := filepath.Dir(root.path); ; dir = filepath.Dir(dir) {
		if isTakeout(dir) {
			return fmt.Errorf("%s is inside the Takeout export %s", root.path, dir)
		}
		if dir == filepath.Dir(dir) {
			return nil
		}
	}
}

// within reports whether path lies strictly below dir.
func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != "." && filepath.IsLocal(rel)
}
