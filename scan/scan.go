// Package scan brings the index in line with the photos and videos under a
// root directory.
package scan

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/car12o/gpaudit/index"
	"github.com/car12o/gpaudit/media"
)

// MetadataReader reads media metadata for a batch of absolute paths.
type MetadataReader interface {
	Read(ctx context.Context, paths []string) (media.Reading, error)
}

// Result counts what one scan of a root did.
type Result struct {
	New, Changed, Unchanged, Removed int      // photos and videos, against what the index held before the scan
	Photos, Videos, Undated          int      // totals indexed under the root after the scan
	Other                            int      // files under the root of a known type that is neither photo nor video
	Unidentified                     []string // paths under the root whose type is unknown
	UnsupportedNames                 []string // paths skipped because they are not valid UTF-8 or the reader cannot be given them
}

// batchSize is the number of paths read between two progress updates.
const batchSize = 200

// Run brings the index in line with the files under root.
//
// It walks root without following symlinks, skipping hidden directories and
// Takeout exports, and reads metadata only for files whose size or
// modification time differ from the index, whatever their type. Any walk or
// read error leaves the index untouched, and so do a file that was read but
// cannot be opened, a root whose directory was replaced while files went
// missing, and a root that holds no media while the index has some for it.
// Otherwise one transaction records the result. progress, which must not be
// nil, is told how many of the files to read are done.
func Run(ctx context.Context, db *index.DB, r MetadataReader, root Root, progress func(done, total int)) (Result, error) {
	res, err := run(ctx, db, r, root, progress)
	if err != nil {
		return Result{}, fmt.Errorf("scan %s: %w", root.path, err)
	}
	return res, nil
}

func run(ctx context.Context, db *index.DB, r MetadataReader, root Root, progress func(done, total int)) (Result, error) {
	started, err := os.Stat(root.path)
	if err != nil {
		return Result{}, err
	}
	indexed, err := db.Files(ctx, root.path)
	if err != nil {
		return Result{}, err
	}
	found, err := walk(ctx, root.path)
	if err != nil {
		return Result{}, err
	}
	stale := diff(indexed, found.files)
	reading, err := read(ctx, r, stale, progress)
	if err != nil {
		return Result{}, err
	}
	gone, err := confirm(reading.Unidentified)
	if err != nil {
		return Result{}, err
	}
	if err := sameDir(root.path, started, gone); err != nil {
		return Result{}, err
	}
	stale = found.forget(stale, gone)

	change, res := reconcile(root.path, indexed, found, stale, reading)
	if had := mediaCount(indexed); had > 0 && res.Unchanged+len(change.Put) == 0 {
		return Result{}, fmt.Errorf("found no photos or videos, but the index holds %d for this root; "+
			"if its drive is not mounted, mount it and scan again; to drop the root, run: gpaudit db forget root %s",
			had, root.path)
	}
	change.ScannedAt = time.Now()
	rec, err := db.Apply(ctx, change)
	if err != nil {
		return Result{}, err
	}
	res.Photos, res.Videos, res.Undated, res.Other = rec.Photos, rec.Videos, rec.Undated, rec.Other
	res.Unidentified = rec.Unidentified
	return res, nil
}

// diff returns, in path order, the files that are new or whose size or
// modification time changed since they were indexed.
func diff(indexed map[string]index.Indexed, found map[string]index.Stat) []string {
	var stale []string
	for path, st := range found {
		if old, ok := indexed[path]; !ok || !old.Same(st) {
			stale = append(stale, path)
		}
	}
	slices.Sort(stale)
	return stale
}

// mediaCount returns how many of the indexed files are photos or videos.
func mediaCount(indexed map[string]index.Indexed) int {
	n := 0
	for _, f := range indexed {
		if f.Media {
			n++
		}
	}
	return n
}

// confirm tells apart the files the reader could not identify. One that is
// no longer there is gone, and is returned; one that is there must be
// readable, because a file that cannot be opened was never seen by the reader
// either: confirm fails for it.
func confirm(unidentified []string) (gone []string, err error) {
	for _, path := range unidentified {
		err := readable(path)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			gone = append(gone, path)
		case err != nil:
			return nil, fmt.Errorf("unreadable file: %w", err)
		}
	}
	return gone, nil
}

// readable fails when the first byte of the file at path cannot be read.
func readable(path string) error {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return err
	}
	var first [1]byte
	_, err = f.Read(first[:])
	if errors.Is(err, io.EOF) {
		err = nil
	}
	return errors.Join(err, f.Close())
}

// sameDir fails when files are gone and root is no longer the directory
// started describes: then the files did not vanish one by one, the drive that
// held them went away.
func sameDir(root string, started fs.FileInfo, gone []string) error {
	if len(gone) == 0 {
		return nil
	}
	now, err := os.Stat(root)
	if err != nil || !os.SameFile(started, now) {
		return fmt.Errorf("%d files disappeared during the scan, and the root is no longer the directory the scan started in; "+
			"if its drive went away, mount it and scan again", len(gone))
	}
	return nil
}

// reconcile turns what the walk found and what the reads of the stale files
// returned into the change to record, and counts what that change does to the
// photos and videos. A file is stored with the size and modification time the
// walk saw before it was read, so a file modified during the read is read
// again next time.
func reconcile(root string, indexed map[string]index.Indexed, found walked, stale []string, reading media.Reading) (index.Scan, Result) {
	change := index.Scan{Root: root}
	res := Result{UnsupportedNames: slices.Clone(found.invalidNames)}
	for path, old := range indexed {
		st, ok := found.files[path]
		switch {
		case !ok:
			change.Delete = append(change.Delete, path)
		case old.Media && old.Same(st):
			res.Unchanged++
		}
	}
	for _, path := range stale {
		st := found.files[path]
		m, isMedia := reading.Media[path]
		switch {
		case isMedia:
			change.Put = append(change.Put, media.File{Path: path, Size: st.Size, ModTime: st.ModTime, Metadata: m})
			if indexed[path].Media {
				res.Changed++
			}
		case slices.Contains(reading.UnsupportedNames, path):
			res.UnsupportedNames = append(res.UnsupportedNames, path)
			if _, ok := indexed[path]; ok {
				change.Delete = append(change.Delete, path)
			}
		case slices.Contains(reading.Unidentified, path):
			change.Unidentified = append(change.Unidentified, index.Entry{Path: path, Stat: st})
		default:
			change.Other = append(change.Other, index.Entry{Path: path, Stat: st})
		}
	}
	slices.Sort(change.Delete)
	slices.Sort(res.UnsupportedNames)
	// Every photo or video the index held is unchanged, changed, or no longer one.
	res.New = len(change.Put) - res.Changed
	res.Removed = mediaCount(indexed) - res.Unchanged - res.Changed
	return change, res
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
