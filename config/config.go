// Package config resolves where the gpaudit database lives and remembers a
// location chosen by the user in the config file.
package config

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

//go:generate go tool stringer -type=Source -linecomment

// Source says where a database location came from. The zero value is invalid.
type Source int

// Sources of a database location; String returns the trailing comment's text.
const (
	SourceUnknown Source = iota // unknown
	SourceFlag                  // --db flag
	SourceConfig                // config file
	SourceDefault               // default
)

// dirPerm keeps the directories gpaudit creates private to their owner.
const dirPerm = 0o700

// Config is the loaded config file and the default database location.
type Config struct {
	file      string // path of config.json
	db        string // database location saved in file; "" when none
	defaultDB string
}

// contents is the JSON form of the config file.
type contents struct {
	DB string `json:"db,omitzero"`
}

// Load reads the config file, $XDG_CONFIG_HOME/gpaudit/config.json with the
// usual ~/.config fallback, and finds the default database location,
// $XDG_DATA_HOME/gpaudit/gpaudit.db with the ~/.local/share fallback. A
// missing config file is an empty configuration.
func Load() (Config, error) {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return Config{}, fmt.Errorf("locate config file: %w", err)
	}
	dataDir, err := userDataDir()
	if err != nil {
		return Config{}, fmt.Errorf("locate default database: %w", err)
	}
	c := Config{
		file:      filepath.Join(configDir, "gpaudit", "config.json"),
		defaultDB: filepath.Join(dataDir, "gpaudit", "gpaudit.db"),
	}
	b, err := os.ReadFile(c.file)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return Config{}, fmt.Errorf("read config: %w", err)
	}
	var in contents
	if err := json.Unmarshal(b, &in); err != nil {
		return Config{}, fmt.Errorf("config %s: %w", c.file, err)
	}
	if in.DB != "" && !filepath.IsAbs(in.DB) {
		return Config{}, fmt.Errorf("config %s: db %q is not an absolute path", c.file, in.DB)
	}
	c.db = in.DB
	return c, nil
}

// userDataDir returns $XDG_DATA_HOME, or ~/.local/share when it is unset.
func userDataDir() (string, error) {
	if dir := os.Getenv("XDG_DATA_HOME"); dir != "" {
		if !filepath.IsAbs(dir) {
			return "", errors.New("path in $XDG_DATA_HOME is relative")
		}
		return dir, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share"), nil
}

// File returns the path of the config file.
func (c Config) File() string {
	return c.file
}

// Location returns where the database lives: flag when it is not empty, made
// absolute; else the location saved in the config file; else the default.
func (c Config) Location(flag string) (Location, error) {
	switch {
	case flag != "":
		path, err := filepath.Abs(flag)
		if err != nil {
			return Location{}, fmt.Errorf("--db %s: %w", flag, err)
		}
		return Location{Path: path, Source: SourceFlag, file: c.file}, nil
	case c.db != "":
		return Location{Path: c.db, Source: SourceConfig, file: c.file}, nil
	default:
		return Location{Path: c.defaultDB, Source: SourceDefault, file: c.file}, nil
	}
}

// SaveDB saves path, which must be absolute, as the database location. It
// writes a temporary file and renames it over the config file, so a failure
// leaves the previous config file as it was.
func (c Config) SaveDB(path string) error {
	if !filepath.IsAbs(path) {
		return fmt.Errorf("save database location: %q is not an absolute path", path)
	}
	b, err := json.Marshal(contents{DB: path})
	if err != nil {
		return fmt.Errorf("save database location: %w", err)
	}
	if err := writeFileAtomic(c.file, append(b, '\n')); err != nil {
		return fmt.Errorf("save database location to %s: %w", c.file, err)
	}
	return nil
}

// writeFileAtomic replaces path with data through a synced temporary file in
// the same directory.
func writeFileAtomic(path string, data []byte) (err error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, dirPerm); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".config-*.json")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.Remove(tmp.Name()))
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		return errors.Join(err, tmp.Close())
	}
	if err := tmp.Sync(); err != nil {
		return errors.Join(err, tmp.Close())
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Location is where the database lives and where that choice came from.
type Location struct {
	Path   string
	Source Source
	file   string // config file, named when a configured database is missing
}

// MayCreate reports whether a missing database may be created at l. Only the
// default location and a --db location may hold a new database: a configured
// location whose file is missing is more likely a drive that is not mounted
// than a request for an empty database.
func (l Location) MayCreate() bool {
	return l.Source == SourceFlag || l.Source == SourceDefault
}

// Prepare readies l for opening and reports whether a database file exists
// there. When none does and l may hold a new database, Prepare creates its
// parent directory; when l came from the config file, it fails with an error
// naming the location and the config file.
func (l Location) Prepare() (exists bool, err error) {
	_, err = os.Stat(l.Path)
	switch {
	case err == nil:
		return true, nil
	case !errors.Is(err, fs.ErrNotExist):
		return false, fmt.Errorf("database: %w", err)
	case !l.MayCreate():
		return false, fmt.Errorf("database %s, set in %s, does not exist; mount the drive that holds it, or pass --db", l.Path, l.file)
	}
	if err := os.MkdirAll(filepath.Dir(l.Path), dirPerm); err != nil {
		return false, fmt.Errorf("database directory: %w", err)
	}
	return false, nil
}
