// Package index stores the local media index in a SQLite database whose
// schema is migrated by embedded goose migrations.
package index

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite" // registers the "sqlite" driver
)

//go:embed migrations/*.sql
var embedded embed.FS

// filePerm keeps the database files gpaudit creates private to their owner.
const filePerm = 0o600

// DB is the local media index.
type DB struct {
	sql *sql.DB
}

// SchemaError reports a database whose schema is newer than this binary knows.
type SchemaError struct {
	Found     int64 // schema version recorded in the database
	Supported int64 // highest schema version this binary knows
}

func (e *SchemaError) Error() string {
	return fmt.Sprintf("database schema version %d is newer than the highest this gpaudit supports (%d); install a newer gpaudit", e.Found, e.Supported)
}

// Create creates a database at path, which must be absolute, and migrates it
// to the current schema. The file is private to its owner; its directory must
// exist. Create fails with an error matching [fs.ErrExist] when a file
// already exists at path.
func Create(ctx context.Context, path string) (*DB, error) {
	if err := reserve(path); err != nil {
		return nil, fmt.Errorf("create database %s: %w", path, err)
	}
	return open(ctx, path)
}

// Open opens the database at path, which must be absolute, and migrates it to
// the current schema. It fails with an error matching [fs.ErrNotExist] when no
// file exists at path, with a [*SchemaError] when the database is newer than
// this binary, and when the file is another program's database, which it
// leaves as it is.
func Open(ctx context.Context, path string) (*DB, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	return open(ctx, path)
}

// reserve creates an empty file at path, which must be absolute, private to
// its owner. It fails with [fs.ErrExist] when a file exists there, so the
// caller knows the file is its own.
func reserve(path string) error {
	if !filepath.IsAbs(path) {
		return errRelative(path)
	}
	f, err := os.OpenFile(filepath.Clean(path), os.O_WRONLY|os.O_CREATE|os.O_EXCL, filePerm)
	if errors.Is(err, fs.ErrExist) {
		return fs.ErrExist
	}
	if err != nil {
		return err
	}
	return f.Close()
}

func errRelative(path string) error {
	return fmt.Errorf("%q is not an absolute path", path)
}

// open connects to the existing file at path and migrates it.
func open(ctx context.Context, path string) (*DB, error) {
	if !filepath.IsAbs(path) {
		return nil, fmt.Errorf("open database: %w", errRelative(path))
	}
	sqlDB, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		return nil, fmt.Errorf("open database %s: %w", path, err)
	}
	if err := sqlDB.PingContext(ctx); err != nil {
		return nil, errors.Join(fmt.Errorf("open database %s: %w", path, err), sqlDB.Close())
	}
	if err := refuseForeign(ctx, sqlDB); err != nil {
		return nil, errors.Join(fmt.Errorf("open database %s: %w", path, err), sqlDB.Close())
	}
	if err := migrate(ctx, sqlDB); err != nil {
		return nil, errors.Join(fmt.Errorf("migrate database %s: %w", path, err), sqlDB.Close())
	}
	return &DB{sql: sqlDB}, nil
}

// dsn builds a "file:" URI for the absolute path, so that no character of
// path is read as part of the query. The pragmas are set in the URI because
// each pooled connection applies them when it opens.
func dsn(path string) string {
	q := url.Values{}
	q.Set("mode", "rw")
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "busy_timeout(5000)")
	q.Set("_txlock", "immediate")
	return (&url.URL{Scheme: "file", Path: path, RawQuery: q.Encode()}).String()
}

// refuseForeign fails for a database that holds tables but not the one in
// which goose records the schema version: it is another program's, and
// migrating it would add gpaudit's tables to it.
func refuseForeign(ctx context.Context, sqlDB *sql.DB) error {
	var tables, versioned int
	err := sqlDB.QueryRowContext(ctx, `
		SELECT COUNT(name), COALESCE(SUM(name = 'goose_db_version'), 0)
		FROM sqlite_master WHERE type = 'table'`).Scan(&tables, &versioned)
	if err != nil {
		return err
	}
	if tables > 0 && versioned == 0 {
		return errors.New("not a gpaudit database")
	}
	return nil
}

// migrate applies the embedded migrations, refusing a database whose schema
// is newer than they are.
func migrate(ctx context.Context, sqlDB *sql.DB) error {
	migrations, err := fs.Sub(embedded, "migrations")
	if err != nil {
		return err
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, sqlDB, migrations, goose.WithDisableGlobalRegistry(true))
	if err != nil {
		return err
	}
	found, err := p.GetDBVersion(ctx)
	if err != nil {
		return err
	}
	sources := p.ListSources()
	if supported := sources[len(sources)-1].Version; found > supported {
		return &SchemaError{Found: found, Supported: supported}
	}
	_, err = p.Up(ctx)
	return err
}

// Close closes the database.
func (db *DB) Close() error {
	return db.sql.Close()
}
