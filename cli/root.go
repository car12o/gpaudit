// Package cli holds the gpaudit command tree. Each command parses its
// arguments, calls a feature package and hands the result to the renderer.
package cli

import (
	"context"
	"io"
	"runtime/debug"

	"github.com/spf13/cobra"

	"github.com/car12o/gpaudit/config"
	"github.com/car12o/gpaudit/render"
	"github.com/car12o/gpaudit/scan"
)

// Env is what one run of the command line takes from its process.
type Env struct {
	Args       []string // the command line; nil is an empty one
	Stdin      io.Reader
	StdinTTY   bool // standard input is a terminal, so a question can be answered
	Stdout     io.Writer
	Stderr     io.Writer
	StdoutTerm render.Terminal // what standard output is
	StderrTerm render.Terminal // what standard error is
	// LoadConfig reads the config file. A command calls it at most once, and
	// only when it needs the configured database location: not for help, and
	// not when --db names the database.
	LoadConfig func() (config.Config, error)
	Reader     scan.MetadataReader
}

// Run executes the command line in env.Args.
func Run(ctx context.Context, env Env) error {
	a := &app{
		env:    env,
		out:    render.NewPrinter(env.Stdout, env.StdoutTerm),
		errOut: render.NewPrinter(env.Stderr, env.StderrTerm),
	}
	root := a.rootCommand()
	// cobra reads the process's own arguments when it is given nil.
	root.SetArgs(append([]string{}, env.Args...))
	if err := root.ExecuteContext(ctx); err != nil {
		return err
	}
	return a.out.Err()
}

// app is one run of the command line.
type app struct {
	env    Env
	out    *render.Printer // standard output
	errOut *render.Printer // standard error
	flags  globalFlags
}

// globalFlags holds the flags every command accepts.
type globalFlags struct {
	db string
}

func (a *app) rootCommand() *cobra.Command {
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
	root.SetIn(a.env.Stdin)
	root.SetOut(a.out)
	root.SetErr(a.errOut)
	root.SetUsageTemplate(render.UsageTemplate(root.UsageTemplate()))
	root.PersistentFlags().StringVar(&a.flags.db, "db", "", "database `FILE` to use instead of the configured one")
	root.AddCommand(a.scanCommand(), a.importCommand(), a.statusCommand(), a.planCommand(), a.listCommand(), a.showCommand(), a.dbCommand())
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
