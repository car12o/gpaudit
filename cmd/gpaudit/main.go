// Command gpaudit finds local photos and videos that are not yet in Google Photos.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"golang.org/x/term"

	"github.com/car12o/gpaudit/cli"
	"github.com/car12o/gpaudit/config"
	"github.com/car12o/gpaudit/media"
	"github.com/car12o/gpaudit/render"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	environ := os.Environ()
	stderr := render.Terminal{IsTTY: isTerminal(os.Stderr), Environ: environ}
	err := run(ctx, environ, stderr)
	stop()
	if err != nil {
		render.NewPrinter(os.Stderr, stderr).Println(render.Bad.Render("gpaudit:"), err)
		os.Exit(1)
	}
}

func run(ctx context.Context, environ []string, stderr render.Terminal) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	return cli.Run(ctx, cli.Env{
		Args:       os.Args[1:],
		Stdin:      os.Stdin,
		StdinTTY:   isTerminal(os.Stdin),
		Stdout:     os.Stdout,
		Stderr:     os.Stderr,
		StdoutTerm: render.Terminal{IsTTY: isTerminal(os.Stdout), Environ: environ},
		StderrTerm: stderr,
		Config:     cfg,
		Reader:     media.Exiftool{},
	})
}

func isTerminal(f *os.File) bool {
	return term.IsTerminal(int(f.Fd()))
}
