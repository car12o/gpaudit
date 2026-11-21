package index

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/car12o/gpaudit/media"
)

// takenLayout is the text form of local_file.taken.
const takenLayout = "2006-01-02T15:04:05"

// Stat is a file's size and modification time as last indexed.
type Stat struct {
	Size    int64
	ModTime time.Time
}

// Scan is the outcome of one scan of a root.
type Scan struct {
	Root      string       // absolute path of the root
	ScannedAt time.Time    // when the scan ran
	Put       []media.File // files to insert, or to update when already indexed
	Delete    []string     // paths of indexed files to remove
}

// Root is a registered scan root with its file counts.
type Root struct {
	Path      string
	ScannedAt time.Time
	Photos    int
	Videos    int
	Undated   int // photos and videos with no capture time
}

// ErrUnknownRoot reports a root that is not registered.
var ErrUnknownRoot = errors.New("root is not registered")

// Files returns the files indexed under the root at path, keyed by file path.
// It returns an empty map for a root that is not registered.
func (db *DB) Files(ctx context.Context, root string) (map[string]Stat, error) {
	rows, err := db.sql.QueryContext(ctx, `
		SELECT f.path, f.size, f.mtime_ns
		FROM local_file f JOIN root r ON r.id = f.root_id
		WHERE r.path = ?`, root)
	if err != nil {
		return nil, fmt.Errorf("list files of %s: %w", root, err)
	}
	defer func() { _ = rows.Close() }()
	files := make(map[string]Stat)
	for rows.Next() {
		var (
			path    string
			s       Stat
			mtimeNS int64
		)
		if err := rows.Scan(&path, &s.Size, &mtimeNS); err != nil {
			return nil, fmt.Errorf("list files of %s: %w", root, err)
		}
		s.ModTime = time.Unix(0, mtimeNS)
		files[path] = s
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list files of %s: %w", root, err)
	}
	return files, nil
}

// Apply records s in one transaction: it registers the root if it is new,
// inserts or updates the files in s.Put, deletes those in s.Delete and sets
// the root's scan time. On error nothing is recorded.
func (db *DB) Apply(ctx context.Context, s Scan) error {
	if err := db.apply(ctx, s); err != nil {
		return fmt.Errorf("record scan of %s: %w", s.Root, err)
	}
	return nil
}

func (db *DB) apply(ctx context.Context, s Scan) error {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var rootID int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO root (path, scanned_at) VALUES (?, ?)
		ON CONFLICT (path) DO UPDATE SET scanned_at = excluded.scanned_at
		RETURNING id`, s.Root, s.ScannedAt.UTC().Format(time.RFC3339)).Scan(&rootID)
	if err != nil {
		return err
	}
	if err := putFiles(ctx, tx, rootID, s.Put); err != nil {
		return err
	}
	if err := deleteFiles(ctx, tx, s.Delete); err != nil {
		return err
	}
	return tx.Commit()
}

func putFiles(ctx context.Context, tx *sql.Tx, rootID int64, files []media.File) error {
	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO local_file (root_id, path, size, mtime_ns, kind, taken, subsec, duration_ms, width, height, make, model)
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
	for _, f := range files {
		_, err := stmt.ExecContext(ctx,
			rootID, f.Path, f.Size, f.ModTime.UnixNano(), f.Kind.String(),
			takenText(f.Taken), nullable(f.SubSec), nullable(f.Duration.Milliseconds()),
			nullable(f.Width), nullable(f.Height), nullable(f.Make), nullable(f.Model))
		if err != nil {
			return fmt.Errorf("%s: %w", f.Path, err)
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

// takenText is the column value of a capture time: its text form, or NULL when absent.
func takenText(t time.Time) sql.Null[string] {
	if t.IsZero() {
		return sql.Null[string]{}
	}
	return sql.Null[string]{V: t.Format(takenLayout), Valid: true}
}

// nullable stores a zero value as NULL, which the schema uses for an absent tag.
func nullable[T comparable](v T) sql.Null[T] {
	var zero T
	return sql.Null[T]{V: v, Valid: v != zero}
}

// selectRoots selects each root with its counts; a query appends its
// WHERE, GROUP BY and ORDER BY clauses.
const selectRoots = `
	SELECT r.path, r.scanned_at,
		COALESCE(SUM(f.kind = 'photo'), 0),
		COALESCE(SUM(f.kind = 'video'), 0),
		COALESCE(SUM(f.id IS NOT NULL AND f.taken IS NULL), 0)
	FROM root r LEFT JOIN local_file f ON f.root_id = r.id`

// Roots returns the registered roots in path order, with their file counts.
func (db *DB) Roots(ctx context.Context) ([]Root, error) {
	roots, err := db.queryRoots(ctx, selectRoots+` GROUP BY r.id ORDER BY r.path`)
	if err != nil {
		return nil, fmt.Errorf("list roots: %w", err)
	}
	return roots, nil
}

// Root returns the root registered at path with its file counts. It fails
// with [ErrUnknownRoot] when no root is registered there.
func (db *DB) Root(ctx context.Context, path string) (Root, error) {
	roots, err := db.queryRoots(ctx, selectRoots+` WHERE r.path = ? GROUP BY r.id`, path)
	if err != nil {
		return Root{}, fmt.Errorf("root %s: %w", path, err)
	}
	if len(roots) == 0 {
		return Root{}, fmt.Errorf("root %s: %w", path, ErrUnknownRoot)
	}
	return roots[0], nil
}

func (db *DB) queryRoots(ctx context.Context, query string, args ...any) ([]Root, error) {
	rows, err := db.sql.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var roots []Root
	for rows.Next() {
		var (
			r         Root
			scannedAt string
		)
		if err := rows.Scan(&r.Path, &scannedAt, &r.Photos, &r.Videos, &r.Undated); err != nil {
			return nil, err
		}
		if r.ScannedAt, err = time.Parse(time.RFC3339, scannedAt); err != nil {
			return nil, fmt.Errorf("scan time of %s: %w", r.Path, err)
		}
		roots = append(roots, r)
	}
	return roots, rows.Err()
}

// ForgetRoot removes the root at path and every file indexed under it, and
// returns how many files it removed. It fails with [ErrUnknownRoot] when no
// root is registered at path.
func (db *DB) ForgetRoot(ctx context.Context, path string) (int, error) {
	files, err := db.forgetRoot(ctx, path)
	if err != nil {
		return 0, fmt.Errorf("forget %s: %w", path, err)
	}
	return files, nil
}

func (db *DB) forgetRoot(ctx context.Context, path string) (int, error) {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	var files int
	err = tx.QueryRowContext(ctx, `
		SELECT COUNT(f.id) FROM root r LEFT JOIN local_file f ON f.root_id = r.id
		WHERE r.path = ? GROUP BY r.id`, path).Scan(&files)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrUnknownRoot
	}
	if err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM root WHERE path = ?`, path); err != nil {
		return 0, err
	}
	return files, tx.Commit()
}
