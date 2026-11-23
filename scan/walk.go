package scan

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/car12o/gpaudit/index"
)

// walked is what a walk of a root found.
type walked struct {
	files        map[string]index.Stat // regular files with valid UTF-8 paths
	invalidNames []string
}

// forget drops the paths in gone from w, as if the walk had not seen them,
// and returns stale without them.
func (w *walked) forget(stale, gone []string) []string {
	for _, path := range gone {
		delete(w.files, path)
	}
	return slices.DeleteFunc(stale, func(path string) bool { return slices.Contains(gone, path) })
}

// walk lists the regular files under root. It does not follow symlinks and
// skips hidden directories and Takeout exports; any error aborts it, except a
// file that disappears while it is listed.
func walk(ctx context.Context, root string) (walked, error) {
	w := walked{files: make(map[string]index.Stat)}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.IsDir() {
			return enter(root, path, d)
		}
		return w.add(path, d)
	})
	if err != nil {
		return walked{}, fmt.Errorf("walk: %w", err)
	}
	return w, nil
}

// enter returns [filepath.SkipDir] for a hidden directory or a Takeout export below root.
func enter(root, path string, d fs.DirEntry) error {
	if path != root && (strings.HasPrefix(d.Name(), ".") || isTakeout(path)) {
		return filepath.SkipDir
	}
	return nil
}

// add records the regular file at path, or its name when it is not valid
// UTF-8. A file that was deleted since its directory was listed is not there
// to record.
func (w *walked) add(path string, d fs.DirEntry) error {
	if !d.Type().IsRegular() {
		return nil
	}
	if !utf8.ValidString(path) {
		w.invalidNames = append(w.invalidNames, path)
		return nil
	}
	info, err := d.Info()
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	w.files[path] = index.Stat{Size: info.Size(), ModTime: info.ModTime()}
	return nil
}
