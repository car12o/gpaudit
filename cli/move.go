package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/car12o/gpaudit/index"
	"github.com/car12o/gpaudit/render"
)

// defaultDBName is the file name db move gives the database when PATH is a directory.
const defaultDBName = "gpaudit.db"

func (a *app) moveCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "move PATH",
		Short: "Move the configured database to PATH, or into PATH when it is a directory, and use it there from now on",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.move(cmd.Context(), args[0])
		},
	}
}

// move copies the database to target, saves target as its location and only
// then removes the old file, so a failure before that leaves the database
// and the config file as they were. It moves the database the config file or
// the default names: saving the new place of a database that --db named
// would silently replace the configured one.
func (a *app) move(ctx context.Context, target string) error {
	if a.flags.db != "" {
		return errors.New("db move moves the configured database, so it cannot be combined with --db; move that file with mv instead")
	}
	cfg, err := a.env.LoadConfig()
	if err != nil {
		return err
	}
	loc := cfg.Location()
	to, err := moveTarget(target)
	if err != nil {
		return err
	}
	if to == loc.Path {
		return fmt.Errorf("the database is already at %s", to)
	}
	if err := index.Copy(ctx, loc.Path, to); err != nil {
		return err
	}
	if err := cfg.SaveDB(to); err != nil {
		return errors.Join(err, os.Remove(to))
	}
	if err := index.Remove(loc.Path); err != nil {
		return fmt.Errorf("the database now lives at %s, but the old file could not be removed: %w", to, err)
	}
	a.out.Println(render.Good.Render("Moved") + " the database to " + render.Info.Render(render.Path(to)))
	a.out.Println(render.Hint("gpaudit db info"))
	return nil
}

// moveTarget resolves the PATH argument of db move to an absolute file path
// whose directory exists.
func moveTarget(target string) (string, error) {
	to, err := filepath.Abs(target)
	if err != nil {
		return "", err
	}
	if info, err := os.Stat(to); err == nil && info.IsDir() {
		to = filepath.Join(to, defaultDBName)
	}
	dir := filepath.Dir(to)
	info, err := os.Stat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", fmt.Errorf("directory %s does not exist", dir)
	case err != nil:
		return "", err
	case !info.IsDir():
		return "", fmt.Errorf("%s is not a directory", dir)
	}
	return to, nil
}
