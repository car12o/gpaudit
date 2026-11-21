package render_test

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/car12o/gpaudit/render"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata")

// golden compares got with testdata/name.golden, rewriting the file under -update.
func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name+".golden")
	if *update {
		require.NoError(t, os.WriteFile(path, []byte(got), 0o600))
	}
	want, err := os.ReadFile(filepath.Clean(path))
	require.NoError(t, err)
	assert.Equal(t, string(want), got)
}

// plain renders s through a Printer for a writer that is not a terminal.
func plain(t *testing.T, s string) string {
	t.Helper()
	var b bytes.Buffer
	p := render.NewPrinter(&b, render.Terminal{})
	p.Println(s)
	require.NoError(t, p.Err())
	return b.String()
}

func TestPrinter_profile(t *testing.T) {
	t.Parallel()
	styled := render.Bad.Render("failed") + " " + render.Heading.Render("Usage:") + " " + render.Muted.Render("detail")
	tests := []struct {
		name       string
		terminal   render.Terminal
		wantStyled bool
	}{
		{name: "pipe", terminal: render.Terminal{Environ: []string{"TERM=xterm-256color"}}},
		{name: "pipe with NO_COLOR", terminal: render.Terminal{Environ: []string{"TERM=xterm-256color", "NO_COLOR=1"}}},
		{name: "terminal with NO_COLOR", terminal: render.Terminal{IsTTY: true, Environ: []string{"TERM=xterm-256color", "NO_COLOR=1"}}},
		{name: "terminal", terminal: render.Terminal{IsTTY: true, Environ: []string{"TERM=xterm-256color"}}, wantStyled: true},
		{name: "terminal with empty NO_COLOR", terminal: render.Terminal{IsTTY: true, Environ: []string{"TERM=xterm-256color", "NO_COLOR="}}, wantStyled: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var b bytes.Buffer
			p := render.NewPrinter(&b, tt.terminal)
			p.Println(styled)
			require.NoError(t, p.Err())
			assert.Equal(t, tt.wantStyled, bytes.ContainsRune(b.Bytes(), '\x1b'), "%q", b.String())
			if !tt.wantStyled {
				assert.Equal(t, "failed Usage: detail\n", b.String())
			}
		})
	}
}

func TestCounts(t *testing.T) {
	t.Parallel()
	got := render.Counts(
		[]render.Count{{Label: "new", N: 12, Role: render.Good}, {Label: "changed"}, {Label: "unchanged", N: 2647}},
		[]render.Count{{Label: "photos", N: 2246}, {Label: "videos", N: 413}},
		[]render.Count{{Label: "unidentified", N: 1, Role: render.Warn}},
	)
	golden(t, "counts", plain(t, got))
}

func TestTable(t *testing.T) {
	t.Parallel()
	got := render.Table(
		[]render.Column{{Header: "ROOT"}, {Header: "PHOTOS", Align: render.Right}, {Header: "SIZE", Align: render.Right}},
		[][]string{
			{render.Info.Render("/home/user/Photos"), render.Number(2246), render.Size(254 << 30)},
			{"/m", render.Number(0), render.Size(512)},
		},
	)
	golden(t, "table", plain(t, got))
}

func TestHint(t *testing.T) {
	t.Parallel()
	golden(t, "hint", plain(t, render.Hint("gpaudit db info")))
}

func TestUsageTemplate(t *testing.T) {
	t.Parallel()
	newRoot := func() *cobra.Command {
		root := &cobra.Command{Use: "app", Short: "An app", RunE: func(*cobra.Command, []string) error { return nil }}
		root.PersistentFlags().String("db", "", "database")
		root.AddCommand(&cobra.Command{Use: "scan", Short: "Scan", Run: func(*cobra.Command, []string) {}})
		return root
	}
	// usage writes the help of the root and of its scan command to one output.
	usage := func(root *cobra.Command, terminal render.Terminal) string {
		var b bytes.Buffer
		out := render.NewPrinter(&b, terminal)
		root.SetOut(out)
		scan, _, err := root.Find([]string{"scan"})
		require.NoError(t, err)
		require.NoError(t, root.Usage())
		require.NoError(t, scan.Usage())
		require.NoError(t, out.Err())
		return b.String()
	}

	want := usage(newRoot(), render.Terminal{})
	styledRoot := func() *cobra.Command {
		root := newRoot()
		root.SetUsageTemplate(render.UsageTemplate(root.UsageTemplate()))
		return root
	}
	assert.Equal(t, want, usage(styledRoot(), render.Terminal{}), "plain help is cobra's own")

	got := usage(styledRoot(), render.Terminal{IsTTY: true, Environ: []string{"TERM=xterm-256color"}})
	assert.Contains(t, got, render.Heading.Render("Usage:"))
	assert.Contains(t, got, render.Heading.Render("Available Commands:"))
	assert.Contains(t, got, render.Heading.Render("Global Flags:"))
	assert.NotContains(t, got, "Global "+render.Heading.Render("Flags:"))
}

func TestProgress(t *testing.T) {
	t.Parallel()
	var tty, pipe bytes.Buffer
	for _, p := range []*render.Progress{
		render.NewProgress(&tty, render.Terminal{IsTTY: true}, "reading"),
		render.NewProgress(&pipe, render.Terminal{}, "reading"),
	} {
		p.Update(5, 2659)
		p.Update(12, 13)
		p.Clear()
	}
	assert.Equal(t, "\rreading 5/2,659\rreading 12/13  \r             \r", tty.String())
	assert.Empty(t, pipe.String())
}
