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

// OpenReadOnly opens the database at path, which must be absolute, for
// reading only, without creating, migrating or otherwise writing it. It fails
// with an error matching [fs.ErrNotExist] when no file exists at path, and
// with another error when the file is not a gpaudit database at the current
// schema.
func OpenReadOnly(ctx context.Context, path string) (*DB, error) {
	db, err := openReadOnly(ctx, path)
	if err != nil {
		return nil, fmt.Errorf("open database %s: %w", path, err)
	}
	return db, nil
}

func openReadOnly(ctx context.Context, path string) (*DB, error) {
	if !filepath.IsAbs(path) {
		return nil, errRelative(path)
	}
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	sqlDB, err := sql.Open("sqlite", dsn(path, "ro"))
	if err != nil {
		return nil, err
	}
	if err := requireCurrent(ctx, sqlDB); err != nil {
		return nil, errors.Join(err, sqlDB.Close())
	}
	return &DB{sql: sqlDB}, nil
}

// requireCurrent fails unless the database is at the schema version of the
// last embedded migration.
func requireCurrent(ctx context.Context, sqlDB *sql.DB) error {
	// Asked for the version of a database without its version table, goose
	// tries to create the table, and retries for seconds when it cannot.
	_, versioned, err := countTables(ctx, sqlDB)
	if err != nil {
		return err
	}
	if !versioned {
		return errForeign
	}
	p, err := provider(sqlDB)
	if err != nil {
		return err
	}
	found, err := p.GetDBVersion(ctx)
	if err != nil {
		return fmt.Errorf("not a gpaudit database: %w", err)
	}
	if supported := latest(p); found != supported {
		return fmt.Errorf("database schema version %d is not this gpaudit's (%d)", found, supported)
	}
	return nil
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
	sqlDB, err := sql.Open("sqlite", dsn(path, "rw"))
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

// dsn builds a "file:" URI for the absolute path, opened in mode "rw" or
// "ro", so that no character of path is read as part of the query. The
// pragmas are set in the URI because each pooled connection applies them when
// it opens.
func dsn(path, mode string) string {
	q := url.Values{}
	q.Set("mode", mode)
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "busy_timeout(5000)")
	q.Set("_txlock", "immediate")
	return (&url.URL{Scheme: "file", Path: path, RawQuery: q.Encode()}).String()
}

// refuseForeign fails for a database that holds tables but not the one in
// which goose records the schema version: it is another program's, and
// migrating it would add gpaudit's tables to it.
func refuseForeign(ctx context.Context, sqlDB *sql.DB) error {
	tables, versioned, err := countTables(ctx, sqlDB)
	if err != nil {
		return err
	}
	if tables > 0 && !versioned {
		return errForeign
	}
	return nil
}

// errForeign reports a database that is not gpaudit's.
var errForeign = errors.New("not a gpaudit database")

// countTables returns how many tables the database holds, and whether the
// one in which goose records the schema version is among them.
func countTables(ctx context.Context, sqlDB *sql.DB) (tables int, versioned bool, err error) {
	err = sqlDB.QueryRowContext(ctx, `
		SELECT COUNT(name), COALESCE(SUM(name = 'goose_db_version'), 0) > 0
		FROM sqlite_master WHERE type = 'table'`).Scan(&tables, &versioned)
	return tables, versioned, err
}

// migrate applies the embedded migrations, refusing a database whose schema
// is newer than they are.
func migrate(ctx context.Context, sqlDB *sql.DB) error {
	p, err := provider(sqlDB)
	if err != nil {
		return err
	}
	found, err := p.GetDBVersion(ctx)
	if err != nil {
		return err
	}
	if supported := latest(p); found > supported {
		return &SchemaError{Found: found, Supported: supported}
	}
	_, err = p.Up(ctx)
	return err
}

// provider returns the goose provider of the embedded migrations over sqlDB.
func provider(sqlDB *sql.DB) (*goose.Provider, error) {
	migrations, err := fs.Sub(embedded, "migrations")
	if err != nil {
		return nil, err
	}
	return goose.NewProvider(goose.DialectSQLite3, sqlDB, migrations, goose.WithDisableGlobalRegistry(true))
}

// latest returns the version of the last embedded migration.
func latest(p *goose.Provider) int64 {
	sources := p.ListSources()
	return sources[len(sources)-1].Version
}

// Close closes the database.
func (db *DB) Close() error {
	return db.sql.Close()
}
