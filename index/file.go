package index

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// journalSuffix names the rollback journal SQLite leaves beside a database
// when a write transaction is interrupted.
const journalSuffix = "-journal"

// Copy writes a compacted copy of the database at from to the new file to,
// private to its owner, and syncs it to disk. Both paths must be absolute. It
// opens from without migrating it, so it copies a database of any schema
// version, and SQLite first recovers any journal a killed run left behind.
// Copy fails with an error matching [fs.ErrExist] when to exists and
// [fs.ErrNotExist] when from does not. A failed copy leaves no file at to.
func Copy(ctx context.Context, from, to string) error {
	if err := copyDB(ctx, from, to); err != nil {
		return fmt.Errorf("copy database %s to %s: %w", from, to, err)
	}
	return nil
}

func copyDB(ctx context.Context, from, to string) (err error) {
	if !filepath.IsAbs(from) {
		return errRelative(from)
	}
	if _, err := os.Stat(from); err != nil {
		return err
	}
	if err := reserve(to); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, removeIfExists(to)) // reserve created to, so it is this copy's to remove
		}
	}()
	src, err := sql.Open("sqlite", dsn(from, "rw"))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, src.Close()) }()
	if _, err := src.ExecContext(ctx, `VACUUM INTO ?`, to); err != nil {
		return err
	}
	return syncFile(to)
}

// syncFile flushes path and the directory entry that names it to disk.
func syncFile(path string) error {
	if err := flush(path); err != nil {
		return err
	}
	return flush(filepath.Dir(path))
}

// flush writes the file or directory at path through to disk.
func flush(path string) error {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

// Remove deletes the database file at path and any journal beside it,
// without opening them, so it works on a database of any schema version.
// Files that do not exist are not an error.
func Remove(path string) error {
	for _, p := range []string{path, path + journalSuffix} {
		if err := removeIfExists(p); err != nil {
			return fmt.Errorf("remove database: %w", err)
		}
	}
	return nil
}

func removeIfExists(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Reset replaces the database at path, which must be absolute, with an empty
// one at the current schema, or creates one when there is none. It builds
// the new database under a temporary name in the same directory and renames
// it over path, so a failure leaves the old database as it was. Reset does
// not open the old database, so it replaces one of any schema version.
func Reset(ctx context.Context, path string) error {
	if err := reset(ctx, path); err != nil {
		return fmt.Errorf("reset database %s: %w", path, err)
	}
	return nil
}

func reset(ctx context.Context, path string) (err error) {
	if !filepath.IsAbs(path) {
		return errRelative(path)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".gpaudit-*.db")
	if err != nil {
		return err
	}
	fresh := tmp.Name()
	defer func() {
		if err != nil {
			err = errors.Join(err, Remove(fresh))
		}
	}()
	if err := tmp.Close(); err != nil {
		return err
	}
	db, err := open(ctx, fresh)
	if err != nil {
		return err
	}
	if err := db.Close(); err != nil {
		return err
	}
	// The old journal goes first: SQLite would replay one left beside the new
	// file into the new database.
	if err := removeIfExists(path + journalSuffix); err != nil {
		return err
	}
	if err := os.Rename(fresh, path); err != nil {
		return err
	}
	return flush(filepath.Dir(path))
}
