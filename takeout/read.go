package takeout

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/car12o/gpaudit/audit"
	"github.com/car12o/gpaudit/index"
	"github.com/car12o/gpaudit/media"
	"github.com/car12o/gpaudit/period"
)

// MetadataReader reads media metadata for a batch of absolute paths.
type MetadataReader interface {
	Read(ctx context.Context, paths []string) (media.Reading, error)
}

// batchSize is the number of paths read between two progress updates.
const batchSize = 200

// Batch is an export with its media metadata read: the items to record as one import.
type Batch struct {
	Export

	Items      []audit.RemoteItem // in the order of the export's entries
	Unreadable []string           // paths of media files the reader could not read, in path order
}

// Read reads the metadata of the export's media files and returns its items.
//
// A media file the reader cannot identify, cannot be given, or reports as
// neither photo nor video is unreadable: it becomes an item without media
// metadata when a sidecar names it, and is left out otherwise. An item takes
// its title from its sidecar, or from its file name when it has none.
// progress, which must not be nil, is told how many media files are read.
func Read(ctx context.Context, r MetadataReader, e Export, progress func(done, total int)) (Batch, error) {
	b, err := read(ctx, r, e, progress)
	if err != nil {
		return Batch{}, fmt.Errorf("read export %s: %w", e.Source, err)
	}
	return b, nil
}

func read(ctx context.Context, r MetadataReader, e Export, progress func(done, total int)) (Batch, error) {
	var paths []string
	for _, en := range e.Entries {
		if en.Media != "" {
			paths = append(paths, en.Media)
		}
	}
	readable, err := readMetadata(ctx, r, paths, progress)
	if err != nil {
		return Batch{}, err
	}
	b := Batch{Export: e}
	for _, en := range e.Entries {
		it, keep, err := item(en, readable)
		if err != nil {
			return Batch{}, err
		}
		if en.Media != "" && it.Kind == media.KindUnknown {
			b.Unreadable = append(b.Unreadable, en.Media)
		}
		if keep {
			b.Items = append(b.Items, it)
		}
	}
	return b, nil
}

// item returns the item of en, given the metadata of the readable media
// files, and whether to keep it: an unreadable media file with no sidecar
// is left out.
func item(en Entry, readable map[string]media.Metadata) (audit.RemoteItem, bool, error) {
	var it audit.RemoteItem
	if s := en.Sidecar; s != nil {
		it.Title, it.URL, it.Origin, it.TakenUTC = s.Title, s.URL, s.Origin, s.TakenUTC
	}
	if en.Media == "" {
		return it, true, nil
	}
	info, err := os.Stat(en.Media)
	if err != nil {
		return audit.RemoteItem{}, false, err
	}
	it.HasMedia, it.Size = true, info.Size()
	if it.Title == "" {
		it.Title = filepath.Base(en.Media)
	}
	m, ok := readable[en.Media]
	if ok {
		it.Metadata = m
	}
	return it, ok || en.Sidecar != nil, nil
}

// readMetadata reads paths in batches, reporting progress after each, and
// returns the metadata of the photos and videos among them.
func readMetadata(ctx context.Context, r MetadataReader, paths []string, progress func(done, total int)) (map[string]media.Metadata, error) {
	all := make(map[string]media.Metadata, len(paths))
	done := 0
	progress(done, len(paths))
	for batch := range slices.Chunk(paths, batchSize) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		got, err := r.Read(ctx, batch)
		if err != nil {
			return nil, fmt.Errorf("read metadata: %w", err)
		}
		maps.Copy(all, got.Media)
		done += len(batch)
		progress(done, len(paths))
	}
	return all, nil
}

// IncompleteError reports an export that lacks files: some of its items may
// be missing from it.
type IncompleteError struct {
	OrphanSidecars []string // sidecars whose media file the export lacks
	UnpairedMedia  []string // media files with no sidecar
	Unreadable     []string // media files the reader could not read
	Empty          bool     // the export holds no item at all
}

func (e *IncompleteError) Error() string {
	var parts []string
	for _, p := range []struct {
		n         int
		one, many string
	}{
		{len(e.OrphanSidecars), "sidecar has no media file", "sidecars have no media file"},
		{len(e.UnpairedMedia), "media file has no sidecar", "media files have no sidecar"},
		{len(e.Unreadable), "media file cannot be read", "media files cannot be read"},
	} {
		switch p.n {
		case 0:
		case 1:
			parts = append(parts, "1 "+p.one)
		default:
			parts = append(parts, fmt.Sprintf("%d %s", p.n, p.many))
		}
	}
	if e.Empty {
		parts = append(parts, "it holds no item")
	}
	return "the export is incomplete: " + strings.Join(parts, ", ")
}

// Incomplete returns an [*IncompleteError] naming the export's sidecars
// without media and its media without sidecars, and saying whether it holds
// no file to make an item of; it returns nil when none of these holds. It
// reads no media metadata.
func (e Export) Incomplete() error {
	return incomplete(&IncompleteError{
		OrphanSidecars: e.OrphanSidecars(), UnpairedMedia: e.UnpairedMedia(), Empty: len(e.Entries) == 0,
	})
}

// Incomplete returns an [*IncompleteError] naming the batch's sidecars without
// media, media without sidecars and unreadable files, and saying whether it
// holds no item; it returns nil when none of these holds.
func (b Batch) Incomplete() error {
	return incomplete(&IncompleteError{
		OrphanSidecars: b.OrphanSidecars(), UnpairedMedia: b.UnpairedMedia(), Unreadable: b.Unreadable, Empty: len(b.Items) == 0,
	})
}

// incomplete returns e when it reports anything, and nil otherwise.
func incomplete(e *IncompleteError) error {
	if !e.Empty && len(e.OrphanSidecars)+len(e.UnpairedMedia)+len(e.Unreadable) == 0 {
		return nil
	}
	return e
}

// Result is what recording a batch stored.
type Result struct {
	ImportID    int64
	WithMedia   int // items that have a media file
	SidecarOnly int // items known only from their sidecar
}

// Record stores the batch as one import covering covered, in one transaction.
// It fails with an error wrapping an [*index.OverlapError] when the batch's
// source equals, lies inside or contains an imported source.
func Record(ctx context.Context, db *index.DB, b Batch, covered []period.Range) (Result, error) {
	id, err := db.AddImport(ctx, index.Import{
		Source:     b.Source,
		ImportedAt: time.Now(),
		Covered:    covered,
		Items:      b.Items,

		OrphanSidecars:  len(b.OrphanSidecars()),
		UnpairedMedia:   len(b.UnpairedMedia()),
		UnreadableMedia: len(b.Unreadable),
	})
	if err != nil {
		return Result{}, err
	}
	res := Result{ImportID: id}
	for _, it := range b.Items {
		if it.HasMedia {
			res.WithMedia++
		} else {
			res.SidecarOnly++
		}
	}
	return res, nil
}
