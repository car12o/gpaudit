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

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite" // registers the "sqlite" driver
)

//go:embed migrations/*.sql
var embedded embed.FS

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

// Create creates a database at path and migrates it to the current schema.
// It fails when a file already exists at path; its directory must exist.
func Create(ctx context.Context, path string) (*DB, error) {
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("create database %s: %w", path, fs.ErrExist)
	}
	return open(ctx, path, "rwc")
}

// Open opens the database at path and migrates it to the current schema. It
// fails with an error matching [fs.ErrNotExist] when no file exists at path,
// and with a [*SchemaError] when the database is newer than this binary.
func Open(ctx context.Context, path string) (*DB, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	return open(ctx, path, "rw")
}

// open connects to path with SQLite's open mode ("rw" or "rwc") and migrates it.
func open(ctx context.Context, path, mode string) (*DB, error) {
	sqlDB, err := sql.Open("sqlite", dsn(path, mode))
	if err != nil {
		return nil, fmt.Errorf("open database %s: %w", path, err)
	}
	if err := sqlDB.PingContext(ctx); err != nil {
		return nil, errors.Join(fmt.Errorf("open database %s: %w", path, err), sqlDB.Close())
	}
	if err := migrate(ctx, sqlDB); err != nil {
		return nil, errors.Join(fmt.Errorf("migrate database %s: %w", path, err), sqlDB.Close())
	}
	return &DB{sql: sqlDB}, nil
}

// dsn builds a "file:" URI for path, so that SQLite honors mode and no
// character of path is read as part of the query. The pragmas are set in the
// URI because each pooled connection applies them when it opens.
func dsn(path, mode string) string {
	q := url.Values{}
	q.Set("mode", mode)
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "busy_timeout(5000)")
	q.Set("_txlock", "immediate")
	return (&url.URL{Scheme: "file", Path: path, RawQuery: q.Encode()}).String()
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
