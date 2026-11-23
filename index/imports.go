package index

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/car12o/gpaudit/audit"
	"github.com/car12o/gpaudit/media"
	"github.com/car12o/gpaudit/period"
)

// Gaps counts the files that would have made an export complete.
type Gaps struct {
	OrphanSidecars  int // sidecars with no media file
	UnpairedMedia   int // media files with no sidecar
	UnreadableMedia int // media files the metadata reader could not read
}

// Import is a Takeout export to record.
type Import struct {
	Gaps

	Source     string // resolved path of the export
	ImportedAt time.Time
	Covered    []period.Range
	Items      []audit.RemoteItem // ImportID is ignored
}

// ImportSummary is a recorded import with its coverage and counts.
type ImportSummary struct {
	Gaps

	ID         int64
	Source     string
	ImportedAt time.Time
	Covered    []period.Range
	Items      int // items that have a media file
}

// ErrUnknownImport reports an import id that is not recorded.
var ErrUnknownImport = errors.New("import is not recorded")

// OverlapError reports an export whose source equals, lies inside or contains
// the source of a recorded import.
type OverlapError struct {
	Source         string // the export's source
	ImportedSource string // the recorded import's source
	ImportID       int64  // the recorded import's id
}

func (e *OverlapError) Error() string {
	switch {
	case e.Source == e.ImportedSource:
		return fmt.Sprintf("%s is already imported, as import %d", e.Source, e.ImportID)
	case within(e.Source, e.ImportedSource):
		return fmt.Sprintf("%s lies inside %s, imported as import %d", e.Source, e.ImportedSource, e.ImportID)
	default:
		return fmt.Sprintf("%s contains %s, imported as import %d", e.Source, e.ImportedSource, e.ImportID)
	}
}

// within reports whether path lies strictly below dir, compared by path component.
func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != "." && filepath.IsLocal(rel)
}

// AddImport records imp, its coverage and its items in one transaction and
// returns its id. It fails with an [*OverlapError] when imp.Source equals,
// lies inside or contains the source of a recorded import. On error nothing
// is recorded.
func (db *DB) AddImport(ctx context.Context, imp Import) (int64, error) {
	id, err := db.addImport(ctx, imp)
	if err != nil {
		return 0, fmt.Errorf("record import of %s: %w", imp.Source, err)
	}
	return id, nil
}

func (db *DB) addImport(ctx context.Context, imp Import) (int64, error) {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	if err := refuseOverlap(ctx, tx, imp.Source); err != nil {
		return 0, err
	}
	var id int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO import (source, imported_at, orphan_sidecars, unpaired_media, unreadable_media)
		VALUES (?, ?, ?, ?, ?) RETURNING id`,
		imp.Source, imp.ImportedAt.UTC().Format(time.RFC3339), imp.OrphanSidecars, imp.UnpairedMedia, imp.UnreadableMedia,
	).Scan(&id)
	if err != nil {
		return 0, err
	}
	for _, r := range imp.Covered {
		_, err := tx.ExecContext(ctx, `INSERT INTO coverage (import_id, from_month, to_month) VALUES (?, ?, ?)`,
			id, r.From.String(), r.To.String())
		if err != nil {
			return 0, err
		}
	}
	if err := putItems(ctx, tx, id, imp.Items); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

// refuseOverlap fails with an [*OverlapError] when source equals, lies inside
// or contains the source of a recorded import.
func refuseOverlap(ctx context.Context, tx *sql.Tx, source string) error {
	rows, err := tx.QueryContext(ctx, `SELECT id, source FROM import ORDER BY id`)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			id       int64
			imported string
		)
		if err := rows.Scan(&id, &imported); err != nil {
			return err
		}
		if source == imported || within(source, imported) || within(imported, source) {
			return &OverlapError{Source: source, ImportedSource: imported, ImportID: id}
		}
	}
	return rows.Err()
}

func putItems(ctx context.Context, tx *sql.Tx, importID int64, items []audit.RemoteItem) error {
	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO remote_item (import_id, title, url, origin, taken_utc, size, kind, `+metadataColumns+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer func() { _ = stmt.Close() }()
	for _, it := range items {
		args := append([]any{
			importID, it.Title, nullable(it.URL), nullable(it.Origin), takenUTC(it.TakenUTC),
			sql.Null[int64]{V: it.Size, Valid: it.HasMedia}, remoteKind(it.Kind),
		}, metadataValues(it.Metadata)...)
		if _, err := stmt.ExecContext(ctx, args...); err != nil {
			return fmt.Errorf("item %s: %w", it.Title, err)
		}
	}
	return nil
}

// takenUTC is the column value of a sidecar capture time: Unix seconds, or NULL when absent.
func takenUTC(t time.Time) sql.Null[int64] {
	if t.IsZero() {
		return sql.Null[int64]{}
	}
	return sql.Null[int64]{V: t.Unix(), Valid: true}
}

// remoteKind is the column value of an item's kind: its text, or NULL when
// the item has no readable media.
func remoteKind(k media.Kind) sql.Null[string] {
	if k == media.KindUnknown {
		return sql.Null[string]{}
	}
	return sql.Null[string]{V: k.String(), Valid: true}
}

// Imports returns the recorded imports in id order, with their coverage and counts.
func (db *DB) Imports(ctx context.Context) ([]ImportSummary, error) {
	imports, err := db.imports(ctx)
	if err != nil {
		return nil, fmt.Errorf("list imports: %w", err)
	}
	return imports, nil
}

func (db *DB) imports(ctx context.Context) ([]ImportSummary, error) {
	rows, err := db.sql.QueryContext(ctx, `
		SELECT i.id, i.source, i.imported_at, i.orphan_sidecars, i.unpaired_media, i.unreadable_media,
			(SELECT COUNT(*) FROM remote_item r WHERE r.import_id = i.id AND r.size IS NOT NULL)
		FROM import i ORDER BY i.id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var imports []ImportSummary
	for rows.Next() {
		var (
			s          ImportSummary
			importedAt string
		)
		if err := rows.Scan(&s.ID, &s.Source, &importedAt, &s.OrphanSidecars, &s.UnpairedMedia, &s.UnreadableMedia, &s.Items); err != nil {
			return nil, err
		}
		if s.ImportedAt, err = time.Parse(time.RFC3339, importedAt); err != nil {
			return nil, fmt.Errorf("import time of %s: %w", s.Source, err)
		}
		imports = append(imports, s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	covered, err := db.coverage(ctx)
	if err != nil {
		return nil, err
	}
	for i := range imports {
		for _, c := range covered {
			if c.importID == imports[i].ID {
				imports[i].Covered = append(imports[i].Covered, c.months)
			}
		}
	}
	return imports, nil
}

// Coverage returns the ranges the recorded imports cover, in import order.
func (db *DB) Coverage(ctx context.Context) ([]period.Range, error) {
	covered, err := db.coverage(ctx)
	if err != nil {
		return nil, fmt.Errorf("list coverage: %w", err)
	}
	ranges := make([]period.Range, len(covered))
	for i, c := range covered {
		ranges[i] = c.months
	}
	return ranges, nil
}

// covered is one range of months an import covers.
type covered struct {
	importID int64
	months   period.Range
}

// coverage returns every covered range, in import order and, within an
// import, in the order they were recorded.
func (db *DB) coverage(ctx context.Context) ([]covered, error) {
	rows, err := db.sql.QueryContext(ctx, `SELECT import_id, from_month, to_month FROM coverage ORDER BY import_id, rowid`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var all []covered
	for rows.Next() {
		var (
			c        covered
			from, to string
		)
		if err := rows.Scan(&c.importID, &from, &to); err != nil {
			return nil, err
		}
		if c.months, err = monthRange(from, to); err != nil {
			return nil, fmt.Errorf("coverage of import %d: %w", c.importID, err)
		}
		all = append(all, c)
	}
	return all, rows.Err()
}

// monthRange reads a range stored as its first and last month.
func monthRange(from, to string) (period.Range, error) {
	f, err := period.ParseMonth(from)
	if err != nil {
		return period.Range{}, err
	}
	t, err := period.ParseMonth(to)
	if err != nil {
		return period.Range{}, err
	}
	return period.Range{From: f, To: t}, nil
}

// RemoteItems returns the items of every recorded import, in import order
// and, within an import, in the order they were recorded.
func (db *DB) RemoteItems(ctx context.Context) ([]audit.RemoteItem, error) {
	items, err := db.remoteItems(ctx)
	if err != nil {
		return nil, fmt.Errorf("list imported items: %w", err)
	}
	return items, nil
}

func (db *DB) remoteItems(ctx context.Context) ([]audit.RemoteItem, error) {
	rows, err := db.sql.QueryContext(ctx, `
		SELECT import_id, title, url, origin, taken_utc, size, kind, `+metadataColumns+`
		FROM remote_item ORDER BY import_id, id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var items []audit.RemoteItem
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, it)
	}
	return items, rows.Err()
}

// scanItem reads the remote_item row rows is at.
func scanItem(rows *sql.Rows) (audit.RemoteItem, error) {
	var (
		it          audit.RemoteItem
		url, origin sql.Null[string]
		takenUTC    sql.Null[int64]
		size        sql.Null[int64]
		kind        sql.Null[string]
		meta        metadataRow
	)
	err := rows.Scan(append([]any{&it.ImportID, &it.Title, &url, &origin, &takenUTC, &size, &kind}, meta.targets()...)...)
	if err != nil {
		return audit.RemoteItem{}, err
	}
	it.URL, it.Origin = url.V, origin.V
	it.HasMedia, it.Size = size.Valid, size.V
	if takenUTC.Valid {
		it.TakenUTC = time.Unix(takenUTC.V, 0).UTC()
	}
	if kind.Valid {
		if it.Metadata, err = loadMetadata(kind.V, &meta); err != nil {
			return audit.RemoteItem{}, fmt.Errorf("item %s: %w", it.Title, err)
		}
	}
	return it, nil
}

// ForgetImport removes the import with the given id, with its coverage and
// items. It fails with [ErrUnknownImport] when no import has that id.
func (db *DB) ForgetImport(ctx context.Context, id int64) error {
	res, err := db.sql.ExecContext(ctx, `DELETE FROM import WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("forget import %d: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("forget import %d: %w", id, err)
	}
	if n == 0 {
		return fmt.Errorf("forget import %d: %w", id, ErrUnknownImport)
	}
	return nil
}
