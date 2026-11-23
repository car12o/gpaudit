package cli_test

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"io"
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
	"github.com/car12o/gpaudit/render"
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

// fakeReader classifies a path by its extension: .jpg is a photo, .mp4 a
// video, .bad unidentified, .odd a name it cannot be given and anything else
// a known type that is not media. A photo is captured at the time its file
// holds, written as 2006-01-02T15:04:05, or else at 2021-06-01 12:00; a video
// at the time its file holds, or never. It records every path it is asked to
// read.
type fakeReader struct {
	read []string
}

// fakeTakenLayout is how a file tells fakeReader its capture time.
const fakeTakenLayout = "2006-01-02T15:04:05"

func (f *fakeReader) Read(_ context.Context, paths []string) (media.Reading, error) {
	f.read = append(f.read, paths...)
	r := media.Reading{Media: make(map[string]media.Metadata)}
	for _, p := range paths {
		switch filepath.Ext(p) {
		case ".jpg":
			taken := heldTime(p)
			if taken.IsZero() {
				taken = time.Date(2021, 6, 1, 12, 0, 0, 0, time.UTC)
			}
			r.Media[p] = media.Metadata{Kind: media.KindPhoto, Taken: taken}
		case ".mp4":
			r.Media[p] = media.Metadata{Kind: media.KindVideo, Taken: heldTime(p)}
		case ".bad":
			r.Unidentified = append(r.Unidentified, p)
		case ".odd":
			r.UnsupportedNames = append(r.UnsupportedNames, p)
		}
	}
	return r, nil
}

// heldTime returns the capture time the file at path holds, or the zero time.
func heldTime(path string) time.Time {
	b, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return time.Time{}
	}
	t, err := time.Parse(fakeTakenLayout, strings.TrimSpace(string(b)))
	if err != nil {
		return time.Time{}
	}
	return t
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
	stdin      string    // what the user types
	input      io.Reader // standard input, when it is not stdin
	terminal   bool      // standard input and standard error are terminals
	configured bool
	configDir  string // directory of the config file; "" unless configured
	loads      int    // how many times a command read the config file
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
func (g *gpaudit) run(args ...string) (stdout, stderr string, err error) {
	g.t.Helper()
	return g.runContext(g.t.Context(), args...)
}

// runContext is run under ctx. A configured gpaudit reads the config file
// when a command asks for it, as each process does; one with --db fails the
// command that asks.
func (g *gpaudit) runContext(ctx context.Context, args ...string) (stdout, stderr string, err error) {
	g.t.Helper()
	if !g.configured {
		args = slices.Concat([]string{"--db", g.db}, args)
	}
	var stdin io.Reader = strings.NewReader(g.stdin)
	if g.input != nil {
		stdin = g.input
	}
	var out, errOut bytes.Buffer
	err = cli.Run(ctx, cli.Env{
		Args:       args,
		Stdin:      stdin,
		StdinTTY:   g.terminal,
		Stdout:     &out,
		Stderr:     &errOut,
		StderrTerm: render.Terminal{IsTTY: g.terminal},
		LoadConfig: g.loadConfig,
		Reader:     g.reader,
	})
	return out.String(), errOut.String(), err
}

func (g *gpaudit) loadConfig() (config.Config, error) {
	g.loads++
	if !g.configured {
		return config.Config{}, errors.New("the config file was read although --db names the database")
	}
	return config.Load()
}

// path returns the location of the database.
func (g *gpaudit) path() string {
	g.t.Helper()
	if !g.configured {
		return g.db
	}
	cfg, err := config.Load()
	require.NoError(g.t, err)
	return cfg.Location().Path
}

// skipAsRoot skips a test that needs a file mode to deny access.
func skipAsRoot(t *testing.T) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root is not held back by file modes")
	}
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
