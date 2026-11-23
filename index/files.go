package index

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/car12o/gpaudit/media"
)

// The values of local_file.kind for a file that is neither photo nor video.
// Photos and videos are stored under the text of their [media.Kind].
const (
	kindOther        = "other"
	kindUnidentified = "unidentified"
)

// Stat is a file's size and modification time as last indexed.
type Stat struct {
	Size    int64
	ModTime time.Time
}

// Same reports whether s and t hold the same size and modification time.
// Times are compared as the nanosecond counts the index stores, so that a
// time outside the range of [time.Time.UnixNano], which does not survive
// being stored, still equals what was stored for it.
func (s Stat) Same(t Stat) bool {
	return s.Size == t.Size && s.ModTime.UnixNano() == t.ModTime.UnixNano()
}

// Indexed is what the index holds about one file of a root.
type Indexed struct {
	Stat

	Media bool // the file is recorded as a photo or video
}

// Entry is a file the index records without metadata, so that it is read
// again only when its size or modification time changes.
type Entry struct {
	Stat

	Path string
}

// Scan is the outcome of one scan of a root.
type Scan struct {
	Root         string       // absolute path of the root
	ScannedAt    time.Time    // when the scan ran
	Put          []media.File // photos and videos to insert, or to update when already indexed
	Other        []Entry      // files of another known type, to insert or update
	Unidentified []Entry      // files of no known type, to insert or update
	Delete       []string     // paths of indexed files to remove
}

// Recorded is what the index holds for a root once a scan of it is recorded.
type Recorded struct {
	Root

	Unidentified []string // paths of its files of no known type, in path order
}

// Files returns the files indexed under the root at path, keyed by file path.
// It returns an empty map for a root that is not registered.
func (db *DB) Files(ctx context.Context, root string) (map[string]Indexed, error) {
	rows, err := db.sql.QueryContext(ctx, `
		SELECT f.path, f.size, f.mtime_ns, f.kind IN ('photo', 'video')
		FROM local_file f JOIN root r ON r.id = f.root_id
		WHERE r.path = ?`, root)
	if err != nil {
		return nil, fmt.Errorf("list files of %s: %w", root, err)
	}
	defer func() { _ = rows.Close() }()
	files := make(map[string]Indexed)
	for rows.Next() {
		var (
			path    string
			f       Indexed
			mtimeNS int64
		)
		if err := rows.Scan(&path, &f.Size, &mtimeNS, &f.Media); err != nil {
			return nil, fmt.Errorf("list files of %s: %w", root, err)
		}
		f.ModTime = time.Unix(0, mtimeNS)
		files[path] = f
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list files of %s: %w", root, err)
	}
	return files, nil
}

// Apply records s in one transaction: it registers the root if it is new,
// inserts or updates the files s names, deletes those in s.Delete and sets
// the root's scan time. It returns what the root holds afterwards, as that
// transaction saw it. On error nothing is recorded.
func (db *DB) Apply(ctx context.Context, s Scan) (Recorded, error) {
	rec, err := db.apply(ctx, s)
	if err != nil {
		return Recorded{}, fmt.Errorf("record scan of %s: %w", s.Root, err)
	}
	return rec, nil
}

func (db *DB) apply(ctx context.Context, s Scan) (Recorded, error) {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return Recorded{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var rootID int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO root (path, scanned_at) VALUES (?, ?)
		ON CONFLICT (path) DO UPDATE SET scanned_at = excluded.scanned_at
		RETURNING id`, s.Root, s.ScannedAt.UTC().Format(time.RFC3339)).Scan(&rootID)
	if err != nil {
		return Recorded{}, err
	}
	if err := putFiles(ctx, tx, rootID, s.rows()); err != nil {
		return Recorded{}, err
	}
	if err := deleteFiles(ctx, tx, s.Delete); err != nil {
		return Recorded{}, err
	}
	rec, err := recorded(ctx, tx, rootID)
	if err != nil {
		return Recorded{}, err
	}
	return rec, tx.Commit()
}

// row is one local_file row to write.
type row struct {
	path string
	stat Stat
	kind string
	meta media.Metadata // zero for a file that is neither photo nor video
}

// rows returns the rows that s inserts or updates.
func (s Scan) rows() []row {
	rows := make([]row, 0, len(s.Put)+len(s.Other)+len(s.Unidentified))
	for _, f := range s.Put {
		rows = append(rows, row{path: f.Path, stat: Stat{Size: f.Size, ModTime: f.ModTime}, kind: f.Kind.String(), meta: f.Metadata})
	}
	for _, e := range s.Other {
		rows = append(rows, row{path: e.Path, stat: e.Stat, kind: kindOther})
	}
	for _, e := range s.Unidentified {
		rows = append(rows, row{path: e.Path, stat: e.Stat, kind: kindUnidentified})
	}
	return rows
}

func putFiles(ctx context.Context, tx *sql.Tx, rootID int64, rows []row) error {
	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO local_file (root_id, path, size, mtime_ns, kind, `+metadataColumns+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (path) DO UPDATE SET
			root_id = excluded.root_id, size = excluded.size, mtime_ns = excluded.mtime_ns,
			kind = excluded.kind, taken = excluded.taken, subsec = excluded.subsec,
			duration_ms = excluded.duration_ms, width = excluded.width, height = excluded.height,
			make = excluded.make, model = excluded.model`)
	if err != nil {
		return err
	}
	defer func() { _ = stmt.Close() }()
	for _, r := range rows {
		args := append([]any{rootID, r.path, r.stat.Size, r.stat.ModTime.UnixNano(), r.kind}, metadataValues(r.meta)...)
		if _, err := stmt.ExecContext(ctx, args...); err != nil {
			return fmt.Errorf("%s: %w", r.path, err)
		}
	}
	return nil
}

func deleteFiles(ctx context.Context, tx *sql.Tx, paths []string) error {
	stmt, err := tx.PrepareContext(ctx, `DELETE FROM local_file WHERE path = ?`)
	if err != nil {
		return err
	}
	defer func() { _ = stmt.Close() }()
	for _, p := range paths {
		if _, err := stmt.ExecContext(ctx, p); err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
	}
	return nil
}

// recorded reads what the root with the given id holds.
func recorded(ctx context.Context, tx *sql.Tx, rootID int64) (Recorded, error) {
	roots, err := queryRoots(ctx, tx, selectRoots+` WHERE r.id = ? GROUP BY r.id`, rootID)
	if err != nil {
		return Recorded{}, err
	}
	if len(roots) == 0 {
		return Recorded{}, ErrUnknownRoot
	}
	rec := Recorded{Root: roots[0]}
	rows, err := tx.QueryContext(ctx, `SELECT path FROM local_file WHERE root_id = ? AND kind = ? ORDER BY path`, rootID, kindUnidentified)
	if err != nil {
		return Recorded{}, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return Recorded{}, err
		}
		rec.Unidentified = append(rec.Unidentified, path)
	}
	return rec, rows.Err()
}

// Local is an indexed photo or video and the root it was scanned under.
type Local struct {
	media.File

	Root string
}

// LocalMedia returns every indexed photo and video with its metadata, in
// path order. Files that are neither are left out.
func (db *DB) LocalMedia(ctx context.Context) ([]Local, error) {
	files, err := db.localMedia(ctx)
	if err != nil {
		return nil, fmt.Errorf("list indexed media: %w", err)
	}
	return files, nil
}

func (db *DB) localMedia(ctx context.Context) ([]Local, error) {
	rows, err := db.sql.QueryContext(ctx, `
		SELECT r.path, f.path, f.size, f.mtime_ns, f.kind, `+metadataColumns+`
		FROM local_file f JOIN root r ON r.id = f.root_id
		WHERE f.kind IN ('photo', 'video')
		ORDER BY f.path`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var files []Local
	for rows.Next() {
		var (
			f       Local
			mtimeNS int64
			kind    string
			meta    metadataRow
		)
		if err := rows.Scan(append([]any{&f.Root, &f.Path, &f.Size, &mtimeNS, &kind}, meta.targets()...)...); err != nil {
			return nil, err
		}
		f.ModTime = time.Unix(0, mtimeNS)
		if f.Metadata, err = loadMetadata(kind, &meta); err != nil {
			return nil, fmt.Errorf("%s: %w", f.Path, err)
		}
		files = append(files, f)
	}
	return files, rows.Err()
}

// loadMetadata returns the metadata of a photo or video stored with the kind
// text kind and the metadata columns meta.
func loadMetadata(kind string, meta *metadataRow) (media.Metadata, error) {
	k, err := mediaKind(kind)
	if err != nil {
		return media.Metadata{}, err
	}
	return meta.metadata(k)
}
