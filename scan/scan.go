// Package scan brings the index in line with the photos and videos under a
// root directory.
package scan

import (
	"context"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/car12o/gpaudit/index"
	"github.com/car12o/gpaudit/media"
)

// MetadataReader reads media metadata for a batch of absolute paths.
type MetadataReader interface {
	Read(ctx context.Context, paths []string) (media.Reading, error)
}

// Result counts what one scan of a root did.
type Result struct {
	New, Changed, Unchanged, Removed int
	Photos, Videos, Undated          int      // totals indexed under the root after the scan
	Other                            int      // files of a known type that is neither photo nor video
	Unidentified                     []string // paths never indexed because their type is unknown
	UnsupportedNames                 []string // paths skipped because they are not valid UTF-8 or the reader cannot be given them
}

// batchSize is the number of paths read between two progress updates.
const batchSize = 200

// Run brings the index in line with the media under root.
//
// It walks root without following symlinks, skipping hidden directories and
// Takeout exports, and reads metadata only for files whose size or
// modification time differ from the index. Any walk or read error leaves the
// index untouched, as does a root that holds no media while the index has
// files for it. Otherwise one transaction records the result. progress, which
// must not be nil, is told how many of the files to read are done.
func Run(ctx context.Context, db *index.DB, r MetadataReader, root Root, progress func(done, total int)) (Result, error) {
	res, err := run(ctx, db, r, root, progress)
	if err != nil {
		return Result{}, fmt.Errorf("scan %s: %w", root.path, err)
	}
	return res, nil
}

func run(ctx context.Context, db *index.DB, r MetadataReader, root Root, progress func(done, total int)) (Result, error) {
	indexed, err := db.Files(ctx, root.path)
	if err != nil {
		return Result{}, err
	}
	found, err := walk(ctx, root.path)
	if err != nil {
		return Result{}, err
	}
	stale, unchanged := diff(indexed, found.files)
	reading, err := read(ctx, r, stale, progress)
	if err != nil {
		return Result{}, err
	}
	change, res := reconcile(root.path, indexed, found, stale, reading)
	res.Unchanged = unchanged
	if res.Unchanged+len(change.Put) == 0 && len(indexed) > 0 {
		return Result{}, fmt.Errorf("found no photos or videos, but the index holds %d files for this root; "+
			"if its drive is not mounted, mount it and scan again; to drop the root, run: gpaudit db forget root %s",
			len(indexed), root.path)
	}
	change.ScannedAt = time.Now()
	if err := db.Apply(ctx, change); err != nil {
		return Result{}, err
	}
	totals, err := db.Root(ctx, root.path)
	if err != nil {
		return Result{}, err
	}
	res.Photos, res.Videos, res.Undated = totals.Photos, totals.Videos, totals.Undated
	return res, nil
}

// diff returns, in path order, the files that are new or whose size or
// modification time changed since they were indexed, and counts the rest.
func diff(indexed, found map[string]index.Stat) (stale []string, unchanged int) {
	for _, path := range slices.Sorted(maps.Keys(found)) {
		if old, ok := indexed[path]; ok && sameStat(old, found[path]) {
			unchanged++
			continue
		}
		stale = append(stale, path)
	}
	return stale, unchanged
}

func sameStat(a, b index.Stat) bool {
	return a.Size == b.Size && a.ModTime.Equal(b.ModTime)
}

// reconcile turns what the walk found and what the reads of the stale files
// returned into the change to record, and counts what that change does. A
// file is stored with the size and modification time the walk saw before it
// was read, so a file modified during the read is read again next time.
func reconcile(root string, indexed map[string]index.Stat, found walked, stale []string, reading media.Reading) (index.Scan, Result) {
	change := index.Scan{Root: root}
	unsupported := slices.Concat(found.invalidNames, reading.UnsupportedNames)
	slices.Sort(unsupported)
	res := Result{
		Other:            len(stale) - len(reading.Media) - len(reading.Unidentified) - len(reading.UnsupportedNames),
		Unidentified:     reading.Unidentified,
		UnsupportedNames: unsupported,
	}
	for path := range indexed {
		if _, ok := found.files[path]; !ok {
			change.Delete = append(change.Delete, path)
		}
	}
	for _, path := range stale {
		_, wasIndexed := indexed[path]
		m, isMedia := reading.Media[path]
		switch {
		case isMedia && wasIndexed:
			res.Changed++
		case isMedia:
			res.New++
		case wasIndexed:
			change.Delete = append(change.Delete, path)
		}
		if isMedia {
			st := found.files[path]
			change.Put = append(change.Put, media.File{Path: path, Size: st.Size, ModTime: st.ModTime, Metadata: m})
		}
	}
	res.Removed = len(change.Delete)
	return change, res
}

// walked is what a walk of a root found.
type walked struct {
	files        map[string]index.Stat // regular files with valid UTF-8 paths
	invalidNames []string
}

// walk lists the regular files under root. It does not follow symlinks and
// skips hidden directories and Takeout exports; any error aborts it.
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

// add records the regular file at path, or its name when it is not valid UTF-8.
func (w *walked) add(path string, d fs.DirEntry) error {
	if !d.Type().IsRegular() {
		return nil
	}
	if !utf8.ValidString(path) {
		w.invalidNames = append(w.invalidNames, path)
		return nil
	}
	info, err := d.Info()
	if err != nil {
		return err
	}
	w.files[path] = index.Stat{Size: info.Size(), ModTime: info.ModTime()}
	return nil
}

// read reads the metadata of paths in batches, reporting progress after each.
func read(ctx context.Context, r MetadataReader, paths []string, progress func(done, total int)) (media.Reading, error) {
	all := media.Reading{Media: make(map[string]media.Metadata, len(paths))}
	if len(paths) == 0 {
		return all, nil
	}
	done := 0
	progress(done, len(paths))
	for batch := range slices.Chunk(paths, batchSize) {
		if err := ctx.Err(); err != nil {
			return media.Reading{}, err
		}
		got, err := r.Read(ctx, batch)
		if err != nil {
			return media.Reading{}, fmt.Errorf("read metadata: %w", err)
		}
		maps.Copy(all.Media, got.Media)
		all.Unidentified = append(all.Unidentified, got.Unidentified...)
		all.UnsupportedNames = append(all.UnsupportedNames, got.UnsupportedNames...)
		done += len(batch)
		progress(done, len(paths))
	}
	return all, nil
}
