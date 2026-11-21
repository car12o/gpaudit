package cli_test

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/car12o/gpaudit/cli"
	"github.com/car12o/gpaudit/config"
	"github.com/car12o/gpaudit/index"
	"github.com/car12o/gpaudit/media"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata")

// golden compares got with testdata/name.golden, rewriting the file under -update.
func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name+".golden")
	if *update {
		require.NoError(t, os.MkdirAll("testdata", 0o700))
		require.NoError(t, os.WriteFile(path, []byte(got), 0o600))
	}
	want, err := os.ReadFile(filepath.Clean(path))
	require.NoError(t, err)
	assert.Equal(t, string(want), got)
}

// fakeReader classifies a path by its extension: .jpg is a dated photo, .mp4
// an undated video, .bad unidentified and anything else a known type that is
// not media. It records every path it is asked to read.
type fakeReader struct {
	read []string
}

func (f *fakeReader) Read(_ context.Context, paths []string) (media.Reading, error) {
	f.read = append(f.read, paths...)
	r := media.Reading{Media: make(map[string]media.Metadata)}
	for _, p := range paths {
		switch filepath.Ext(p) {
		case ".jpg":
			r.Media[p] = media.Metadata{Kind: media.KindPhoto, Taken: time.Date(2021, 6, 1, 12, 0, 0, 0, time.UTC)}
		case ".mp4":
			r.Media[p] = media.Metadata{Kind: media.KindVideo}
		case ".bad":
			r.Unidentified = append(r.Unidentified, p)
		}
	}
	return r, nil
}

// tree creates files, given relative to a new directory, and returns its resolved path.
func tree(t *testing.T, files ...string) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	for _, f := range files {
		path := filepath.Join(dir, f)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
		require.NoError(t, os.WriteFile(path, []byte("x"), 0o600))
	}
	return dir
}

// gpaudit runs command lines against one database: the --db file, or, when
// configured, the location the config file or the default names.
type gpaudit struct {
	t          *testing.T
	db         string // --db file; "" when configured
	reader     *fakeReader
	stdin      string
	stdinTTY   bool
	configured bool
	configDir  string // directory of the config file; "" unless configured
}

// newGpaudit runs every command line with --db and a temporary database.
func newGpaudit(t *testing.T) *gpaudit {
	t.Helper()
	return &gpaudit{t: t, db: filepath.Join(t.TempDir(), "gpaudit.db"), reader: &fakeReader{}}
}

// newConfigured runs every command line without --db, with the XDG
// directories in a temporary home. Its tests cannot run in parallel.
func newConfigured(t *testing.T) *gpaudit {
	t.Helper()
	home := t.TempDir()
	configHome := filepath.Join(home, "config")
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", configHome)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	return &gpaudit{t: t, reader: &fakeReader{}, configured: true, configDir: filepath.Join(configHome, "gpaudit")}
}

// configFile returns the contents of the config file, or "" when there is none.
func (g *gpaudit) configFile() string {
	g.t.Helper()
	b, err := os.ReadFile(filepath.Join(g.configDir, "config.json"))
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	require.NoError(g.t, err)
	return string(b)
}

// run executes args and returns standard output, standard error and the error.
// A configured gpaudit loads the config file afresh, as each process does.
func (g *gpaudit) run(args ...string) (stdout, stderr string, err error) {
	g.t.Helper()
	var cfg config.Config
	if g.configured {
		cfg, err = config.Load()
		require.NoError(g.t, err)
	} else {
		args = slices.Concat([]string{"--db", g.db}, args)
	}
	var out, errOut bytes.Buffer
	err = cli.Run(g.t.Context(), cli.Env{
		Args:     args,
		Stdin:    strings.NewReader(g.stdin),
		StdinTTY: g.stdinTTY,
		Stdout:   &out,
		Stderr:   &errOut,
		Config:   cfg,
		Reader:   g.reader,
	})
	return out.String(), errOut.String(), err
}

// path returns the location of the database.
func (g *gpaudit) path() string {
	g.t.Helper()
	if !g.configured {
		return g.db
	}
	cfg, err := config.Load()
	require.NoError(g.t, err)
	loc, err := cfg.Location("")
	require.NoError(g.t, err)
	return loc.Path
}

// roots returns the registered roots of the database.
func (g *gpaudit) roots() []index.Root {
	g.t.Helper()
	db, err := index.Open(g.t.Context(), g.path())
	require.NoError(g.t, err)
	defer func() { assert.NoError(g.t, db.Close()) }()
	roots, err := db.Roots(g.t.Context())
	require.NoError(g.t, err)
	return roots
}

var spaces = regexp.MustCompile(` +`)

// squeeze collapses each run of spaces into one, so a test need not know column widths.
func squeeze(s string) string {
	return spaces.ReplaceAllString(s, " ")
}

func rootPaths(roots []index.Root) []string {
	var paths []string
	for _, r := range roots {
		paths = append(paths, r.Path)
	}
	return paths
}
