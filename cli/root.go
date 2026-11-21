// Package cli holds the gpaudit command tree. Each command parses its
// arguments, calls a feature package and hands the result to the renderer.
package cli

import (
	"context"
	"io"
	"runtime/debug"

	"github.com/spf13/cobra"

	"github.com/car12o/gpaudit/config"
)

// Env is what one run of the command line takes from its process.
type Env struct {
	Args   []string
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	Config config.Config
}

// Run executes the command line in env.Args.
func Run(ctx context.Context, env Env) error {
	root := newRoot(env)
	root.SetArgs(env.Args)
	return root.ExecuteContext(ctx)
}

// globalFlags holds the flags every command accepts.
type globalFlags struct {
	db string
}

func newRoot(env Env) *cobra.Command {
	var flags globalFlags
	root := &cobra.Command{
		Use:           "gpaudit",
		Short:         "Find local photos and videos that are not yet in Google Photos",
		Version:       version(),
		Args:          cobra.NoArgs,
		SilenceErrors: true,
		SilenceUsage:  true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	root.SetIn(env.Stdin)
	root.SetOut(env.Stdout)
	root.SetErr(env.Stderr)
	root.PersistentFlags().StringVar(&flags.db, "db", "", "database `FILE` to use instead of the configured one")
	return root
}

// version reports the module version the binary was built from.
func version() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	return info.Main.Version
}
