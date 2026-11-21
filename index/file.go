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

// Copy writes a compacted copy of the database at from to the new file to and
// syncs it to disk. It opens from without migrating it, so it copies a
// database of any schema version, and SQLite first recovers any journal a
// killed run left behind. Copy fails when to exists or from does not.
func Copy(ctx context.Context, from, to string) error {
	if err := copyDB(ctx, from, to); err != nil {
		return fmt.Errorf("copy database %s to %s: %w", from, to, err)
	}
	return nil
}

func copyDB(ctx context.Context, from, to string) (err error) {
	if _, err := os.Stat(from); err != nil {
		return err
	}
	if _, err := os.Lstat(to); !errors.Is(err, fs.ErrNotExist) {
		return fs.ErrExist
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, Remove(to)) // to did not exist, so whatever is there is a partial copy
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
	for _, p := range []string{path, filepath.Dir(path)} {
		f, err := os.Open(filepath.Clean(p))
		if err != nil {
			return err
		}
		if err := errors.Join(f.Sync(), f.Close()); err != nil {
			return err
		}
	}
	return nil
}

// Remove deletes the database file at path and any journal beside it,
// without opening them, so it works on a database of any schema version.
// Files that do not exist are not an error.
func Remove(path string) error {
	for _, p := range []string{path, path + journalSuffix} {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove database: %w", err)
		}
	}
	return nil
}
