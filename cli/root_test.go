package cli_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/car12o/gpaudit/cli"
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

func TestRun_unknownCommand(t *testing.T) {
	t.Parallel()
	var stdout bytes.Buffer
	err := cli.Run(t.Context(), cli.Env{Args: []string{"nope"}, Stdin: strings.NewReader(""), Stdout: &stdout, Stderr: &stdout})
	assert.ErrorContains(t, err, `unknown command "nope"`)
}
