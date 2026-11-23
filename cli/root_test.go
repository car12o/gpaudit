package cli_test

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/car12o/gpaudit/cli"
	"github.com/car12o/gpaudit/config"
	"github.com/car12o/gpaudit/render"
)

var terminal = render.Terminal{IsTTY: true, Environ: []string{"TERM=xterm-256color"}}

func TestRun(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		args   []string
		stdout render.Terminal
		want   string
	}{
		{name: "help", args: []string{"--help"}, want: "Usage:\n  gpaudit"},
		{name: "styled help", args: []string{"--help"}, stdout: terminal, want: render.Heading.Render("Usage:") + "\n  gpaudit"},
		{name: "no arguments", args: nil, want: "Usage:\n  gpaudit"},
		{name: "version", args: []string{"--version"}, want: "gpaudit version "},
		{name: "bash completion", args: []string{"completion", "bash"}, want: "# bash completion V2 for gpaudit"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			err := cli.Run(t.Context(), cli.Env{
				Args:       tt.args,
				Stdin:      strings.NewReader(""),
				Stdout:     &stdout,
				Stderr:     &stderr,
				StdoutTerm: tt.stdout,
			})
			require.NoError(t, err)
			assert.Contains(t, stdout.String(), tt.want)
			assert.Empty(t, stderr.String())
		})
	}
}

// TestRun_brokenConfig runs with a config file that cannot be read: only a
// command that needs the configured database location may fail on it.
func TestRun_brokenConfig(t *testing.T) {
	t.Parallel()
	broken := errors.New("config.json: unexpected end of input")
	db := filepath.Join(t.TempDir(), "gpaudit.db")
	tests := []struct {
		name    string
		args    []string
		wantErr error
	}{
		{name: "help", args: []string{"--help"}},
		{name: "version", args: []string{"--version"}},
		{name: "completion", args: []string{"completion", "bash"}},
		{name: "a command given --db", args: []string{"--db", db, "db", "info"}},
		{name: "a command that needs the configured database", args: []string{"db", "info"}, wantErr: broken},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			err := cli.Run(t.Context(), cli.Env{
				Args:       tt.args,
				Stdin:      strings.NewReader(""),
				Stdout:     &stdout,
				Stderr:     &stderr,
				LoadConfig: func() (config.Config, error) { return config.Config{}, broken },
			})
			require.ErrorIs(t, err, tt.wantErr)
		})
	}
}

func TestRun_unknownCommand(t *testing.T) {
	t.Parallel()
	var stdout bytes.Buffer
	err := cli.Run(t.Context(), cli.Env{Args: []string{"nope"}, Stdin: strings.NewReader(""), Stdout: &stdout, Stderr: &stdout})
	assert.ErrorContains(t, err, `unknown command "nope"`)
}
