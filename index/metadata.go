package index

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/car12o/gpaudit/media"
)

// mediaKinds maps the stored text of a photo or video kind back to its [media.Kind].
var mediaKinds = map[string]media.Kind{
	media.KindPhoto.String(): media.KindPhoto,
	media.KindVideo.String(): media.KindVideo,
}

// takenLayout is the text form of local_file.taken and remote_item.taken.
const takenLayout = "2006-01-02T15:04:05"

// metadataColumns lists the columns local_file and remote_item both hold for
// a file's metadata, in the order of [metadataValues] and [metadataRow.targets].
const metadataColumns = `taken, subsec, duration_ms, width, height, make, model`

// metadataValues returns the column values of m, in the order of
// metadataColumns; an absent value is NULL.
func metadataValues(m media.Metadata) []any {
	return []any{
		takenText(m.Taken), nullable(m.SubSec), nullable(m.Duration.Milliseconds()),
		nullable(m.Width), nullable(m.Height), nullable(m.Make), nullable(m.Model),
	}
}

// metadataRow receives the columns of metadataColumns.
type metadataRow struct {
	taken      sql.Null[string]
	subsec     sql.Null[string]
	durationMS sql.Null[int64]
	width      sql.Null[int]
	height     sql.Null[int]
	make       sql.Null[string]
	model      sql.Null[string]
}

// targets returns the scan destinations of r, in the order of metadataColumns.
func (r *metadataRow) targets() []any {
	return []any{&r.taken, &r.subsec, &r.durationMS, &r.width, &r.height, &r.make, &r.model}
}

// metadata returns the metadata of a file of the given kind whose columns r holds.
func (r *metadataRow) metadata(kind media.Kind) (media.Metadata, error) {
	taken, err := parseTaken(r.taken)
	if err != nil {
		return media.Metadata{}, err
	}
	return media.Metadata{
		Kind:     kind,
		Taken:    taken,
		SubSec:   r.subsec.V,
		Duration: time.Duration(r.durationMS.V) * time.Millisecond,
		Width:    r.width.V,
		Height:   r.height.V,
		Make:     r.make.V,
		Model:    r.model.V,
	}, nil
}

// mediaKind returns the [media.Kind] whose text is stored in a kind column.
func mediaKind(stored string) (media.Kind, error) {
	kind, ok := mediaKinds[stored]
	if !ok {
		return media.KindUnknown, fmt.Errorf("kind %q is not a photo or video", stored)
	}
	return kind, nil
}

// takenText is the column value of a capture time: its text form, or NULL when absent.
func takenText(t time.Time) sql.Null[string] {
	if t.IsZero() {
		return sql.Null[string]{}
	}
	return sql.Null[string]{V: t.Format(takenLayout), Valid: true}
}

// parseTaken reads a capture time stored by takenText.
func parseTaken(s sql.Null[string]) (time.Time, error) {
	if !s.Valid {
		return time.Time{}, nil
	}
	t, err := time.Parse(takenLayout, s.V)
	if err != nil {
		return time.Time{}, fmt.Errorf("capture time: %w", err)
	}
	return t, nil
}

// nullable stores a zero value as NULL, which the schema uses for an absent tag.
func nullable[T comparable](v T) sql.Null[T] {
	var zero T
	return sql.Null[T]{V: v, Valid: v != zero}
}
