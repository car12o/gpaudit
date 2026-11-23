// Package takeout reads extracted Google Takeout exports of Google Photos:
// it merges an export's parts, pairs each media file with its JSON sidecar,
// reads the media metadata and records the result as an import.
package takeout

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"
)

// Folder names of the export layout: every part of an export holds
// Takeout/Google Photos, and each album is a folder below it.
const (
	takeoutDir = "Takeout"
	photosDir  = "Google Photos"
)

// albumMetadata is the name of the file in which Takeout describes an album.
const albumMetadata = "metadata.json"

// editedSuffix marks the copy Google Photos keeps of an item edited in it.
const editedSuffix = "-edited"

// Export is an extracted Takeout export of Google Photos, its parts merged
// and each media file paired with its sidecar. Its media metadata is not read.
type Export struct {
	Source      string   // the directory the export was opened from
	Albums      []string // names of its album folders, in name order
	Entries     []Entry  // in path order
	Undecodable []string // paths of sidecars that do not decode, in path order
}

// Entry is one item of an export: a media file with its sidecar, a media
// file alone, or a sidecar alone.
type Entry struct {
	Media   string   // absolute path of the media file; "" when the export holds only the sidecar
	Sidecar *Sidecar // nil when the media file has none
}

// OrphanSidecars returns the paths of the sidecars whose media file the
// export lacks, in path order.
func (e Export) OrphanSidecars() []string {
	var paths []string
	for _, en := range e.Entries {
		if en.Media == "" {
			paths = append(paths, en.Sidecar.Path)
		}
	}
	return paths
}

// UnpairedMedia returns the paths of the media files that have no sidecar,
// in path order.
func (e Export) UnpairedMedia() []string {
	var paths []string
	for _, en := range e.Entries {
		if en.Sidecar == nil {
			paths = append(paths, en.Media)
		}
	}
	return paths
}

// Open finds every Google Photos directory whose parent is named Takeout, at
// or under dir, which must be resolved, merges them by the path below Google
// Photos and pairs sidecars with media files. It reads no media metadata.
//
// A sidecar X.ext.supplemental-metadata.json or X.ext.json pairs with X.ext,
// and X.ext.supplemental-metadata(N).json with X(N).ext, in the same folder.
// Album metadata files are skipped, and so is a media file X-edited.ext that
// has no sidecar of its own while X.ext lies beside it: it is the edited copy
// of X.ext. Open fails when dir holds no Google Photos directory, and when
// one path below Google Photos is in two parts.
func Open(dir string) (Export, error) {
	e, err := open(dir)
	if err != nil {
		return Export{}, fmt.Errorf("open export %s: %w", dir, err)
	}
	return e, nil
}

func open(dir string) (Export, error) {
	if !filepath.IsAbs(dir) {
		return Export{}, fmt.Errorf("%q is not an absolute path", dir)
	}
	parts, err := findParts(dir)
	if err != nil {
		return Export{}, err
	}
	if len(parts) == 0 {
		return Export{}, errors.New("no Takeout/Google Photos folder found; extract every part of the export into this folder")
	}
	tree := newTree()
	for _, part := range parts {
		if err := tree.add(part); err != nil {
			return Export{}, err
		}
	}
	e, err := tree.pair()
	if err != nil {
		return Export{}, err
	}
	e.Source = dir
	return e, nil
}

// findParts returns every Google Photos directory whose parent is named
// Takeout, at or under dir, in path order. It does not look inside one, nor
// inside hidden directories.
func findParts(dir string) ([]string, error) {
	var parts []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case !d.IsDir():
			return nil
		case isPart(path):
			parts = append(parts, path)
			return filepath.SkipDir
		case path != dir && strings.HasPrefix(d.Name(), "."):
			return filepath.SkipDir
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("find Google Photos folders: %w", err)
	}
	return parts, nil
}

// isPart reports whether path is a Google Photos directory inside a Takeout folder.
func isPart(path string) bool {
	return filepath.Base(path) == photosDir && filepath.Base(filepath.Dir(path)) == takeoutDir
}

// tree is the merged content of an export's parts.
type tree struct {
	files  map[string]string // path below Google Photos → absolute path
	albums map[string]bool
}

func newTree() *tree {
	return &tree{files: make(map[string]string), albums: make(map[string]bool)}
}

// add merges the regular files under the Google Photos directory part,
// skipping album metadata files and hidden directories. It fails when a file
// is already in another part.
func (t *tree) add(part string) error {
	return filepath.WalkDir(part, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(part, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			return t.enter(rel, d)
		}
		if !d.Type().IsRegular() || d.Name() == albumMetadata {
			return nil
		}
		if other, ok := t.files[rel]; ok {
			return fmt.Errorf("%s is in two parts of the export: %s and %s", rel, other, path)
		}
		t.files[rel] = path
		return nil
	})
}

// enter records an album folder and skips a hidden directory below Google Photos.
func (t *tree) enter(rel string, d fs.DirEntry) error {
	switch {
	case rel == ".":
		return nil
	case strings.HasPrefix(d.Name(), "."):
		return filepath.SkipDir
	case filepath.Dir(rel) == ".":
		t.albums[rel] = true
	}
	return nil
}

// pair sorts the merged files into entries. It fails when a sidecar cannot be read.
func (t *tree) pair() (Export, error) {
	e := Export{Albums: slices.Sorted(maps.Keys(t.albums))}
	media := make(map[string]string) // path below Google Photos → absolute path, for files that are not sidecars
	var sidecars []string
	for _, rel := range slices.Sorted(maps.Keys(t.files)) {
		if strings.HasSuffix(rel, ".json") {
			sidecars = append(sidecars, rel)
		} else {
			media[rel] = t.files[rel]
		}
	}
	paired := make(map[string]bool)
	for _, rel := range sidecars {
		en, err := t.pairSidecar(rel, media, paired)
		switch {
		case errors.Is(err, errUndecodable):
			e.Undecodable = append(e.Undecodable, t.files[rel])
		case err != nil:
			return Export{}, err
		default:
			e.Entries = append(e.Entries, en)
		}
	}
	for rel, path := range media {
		if !paired[rel] && !isEditedCopy(rel, media) {
			e.Entries = append(e.Entries, Entry{Media: path})
		}
	}
	slices.SortFunc(e.Entries, func(a, b Entry) int { return strings.Compare(a.path(), b.path()) })
	return e, nil
}

// pairSidecar reads the sidecar at rel and returns its entry: with the media
// file it names when media holds that file and paired does not, which it
// then marks, and alone otherwise.
func (t *tree) pairSidecar(rel string, media map[string]string, paired map[string]bool) (Entry, error) {
	s, err := readSidecar(t.files[rel])
	if err != nil {
		return Entry{}, err
	}
	target := filepath.Join(filepath.Dir(rel), mediaName(filepath.Base(rel)))
	if path, ok := media[target]; ok && !paired[target] {
		paired[target] = true
		return Entry{Media: path, Sidecar: &s}, nil
	}
	return Entry{Sidecar: &s}, nil
}

// path returns the path that orders the entry: its media file's, or its sidecar's.
func (en Entry) path() string {
	if en.Media != "" {
		return en.Media
	}
	return en.Sidecar.Path
}

// isEditedCopy reports whether the media file at rel is named X-edited.ext
// while X.ext is among media, in the same folder.
func isEditedCopy(rel string, media map[string]string) bool {
	ext := filepath.Ext(rel)
	stem, ok := strings.CutSuffix(strings.TrimSuffix(rel, ext), editedSuffix)
	if !ok {
		return false
	}
	_, original := media[stem+ext]
	return original
}
