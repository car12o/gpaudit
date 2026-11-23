package index

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Root is a registered scan root with its file counts.
type Root struct {
	Path      string
	ScannedAt time.Time
	Photos    int
	Videos    int
	Undated   int // photos and videos with no capture time
	Other     int // files of a known type that is neither photo nor video
}

// ErrUnknownRoot reports a root that is not registered.
var ErrUnknownRoot = errors.New("root is not registered")

// queryer is the part of [*sql.DB] and [*sql.Tx] that runs a query.
type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// selectRoots selects each root with its counts; a query appends its
// WHERE, GROUP BY and ORDER BY clauses.
const selectRoots = `
	SELECT r.path, r.scanned_at,
		COALESCE(SUM(f.kind = 'photo'), 0),
		COALESCE(SUM(f.kind = 'video'), 0),
		COALESCE(SUM(f.kind IN ('photo', 'video') AND f.taken IS NULL), 0),
		COALESCE(SUM(f.kind = 'other'), 0)
	FROM root r LEFT JOIN local_file f ON f.root_id = r.id`

// Roots returns the registered roots in path order, with their file counts.
func (db *DB) Roots(ctx context.Context) ([]Root, error) {
	roots, err := queryRoots(ctx, db.sql, selectRoots+` GROUP BY r.id ORDER BY r.path`)
	if err != nil {
		return nil, fmt.Errorf("list roots: %w", err)
	}
	return roots, nil
}

// RootPaths returns the paths of the registered roots, in path order.
func (db *DB) RootPaths(ctx context.Context) ([]string, error) {
	rows, err := db.sql.QueryContext(ctx, `SELECT path FROM root ORDER BY path`)
	if err != nil {
		return nil, fmt.Errorf("list roots: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var paths []string
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return nil, fmt.Errorf("list roots: %w", err)
		}
		paths = append(paths, path)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list roots: %w", err)
	}
	return paths, nil
}

// Root returns the root registered at path with its file counts. It fails
// with [ErrUnknownRoot] when no root is registered there.
func (db *DB) Root(ctx context.Context, path string) (Root, error) {
	roots, err := queryRoots(ctx, db.sql, selectRoots+` WHERE r.path = ? GROUP BY r.id`, path)
	if err != nil {
		return Root{}, fmt.Errorf("root %s: %w", path, err)
	}
	if len(roots) == 0 {
		return Root{}, fmt.Errorf("root %s: %w", path, ErrUnknownRoot)
	}
	return roots[0], nil
}

func queryRoots(ctx context.Context, q queryer, query string, args ...any) ([]Root, error) {
	rows, err := q.QueryContext(ctx, query, args...)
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
		if err := rows.Scan(&r.Path, &scannedAt, &r.Photos, &r.Videos, &r.Undated, &r.Other); err != nil {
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
// returns how many photos and videos it removed. It fails with
// [ErrUnknownRoot] when no root is registered at path.
func (db *DB) ForgetRoot(ctx context.Context, path string) (int, error) {
	removed, err := db.forgetRoot(ctx, path)
	if err != nil {
		return 0, fmt.Errorf("forget %s: %w", path, err)
	}
	return removed, nil
}

func (db *DB) forgetRoot(ctx context.Context, path string) (int, error) {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	var removed int
	err = tx.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(f.kind IN ('photo', 'video')), 0)
		FROM root r LEFT JOIN local_file f ON f.root_id = r.id
		WHERE r.path = ? GROUP BY r.id`, path).Scan(&removed)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrUnknownRoot
	}
	if err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM root WHERE path = ?`, path); err != nil {
		return 0, err
	}
	return removed, tx.Commit()
}
