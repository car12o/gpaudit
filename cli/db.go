package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/car12o/gpaudit/index"
	"github.com/car12o/gpaudit/render"
)

// defaultDBName is the file name db move gives the database when PATH is a directory.
const defaultDBName = "gpaudit.db"

func (a *app) dbCommand() *cobra.Command {
	forget := group("forget", "Remove part of the index", a.forgetRootCommand())
	return group("db", "Show, move or reset the database", a.infoCommand(), a.moveCommand(), forget, a.resetCommand())
}

// group returns a command that only holds subcommands. Run alone it prints
// its help; cobra would accept an unknown subcommand as an argument and print
// help as well, so arguments are refused instead.
func group(use, short string, subcommands ...*cobra.Command) *cobra.Command {
	cmd := &cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(subcommands...)
	return cmd
}

func (a *app) infoCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "info",
		Short: "Show the database location, its size and the registered roots",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.info(cmd.Context())
		},
	}
}

func (a *app) info(ctx context.Context) (err error) {
	db, loc, err := a.openIndex(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	roots, err := db.Roots(ctx)
	if err != nil {
		return err
	}
	st, err := os.Stat(loc.Path)
	if err != nil {
		return err
	}
	a.out.Println(render.Table([]render.Column{{}, {}}, [][]string{
		{"database", render.Info.Render(render.Path(loc.Path)) + " " + render.Muted.Render("("+loc.Source.String()+")")},
		{"size", render.Size(st.Size())},
	}))
	a.out.Println()
	if len(roots) == 0 {
		a.out.Println("No roots are registered.")
		a.out.Println(render.Hint("gpaudit scan DIR"))
		return nil
	}
	rows := make([][]string, len(roots))
	for i, r := range roots {
		undated := render.Number(r.Undated)
		if r.Undated > 0 {
			undated = render.Warn.Render(undated)
		}
		rows[i] = []string{
			render.Path(r.Path), render.Number(r.Photos), render.Number(r.Videos), undated,
			r.ScannedAt.Local().Format("2006-01-02 15:04"),
		}
	}
	a.out.Println(render.Table([]render.Column{
		{Header: "ROOT"},
		{Header: "PHOTOS", Align: render.Right},
		{Header: "VIDEOS", Align: render.Right},
		{Header: "UNDATED", Align: render.Right},
		{Header: "SCANNED"},
	}, rows))
	return nil
}

func (a *app) moveCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "move PATH",
		Short: "Move the database to PATH, or into PATH when it is a directory, and use it there from now on",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.move(cmd.Context(), args[0])
		},
	}
}

// move copies the database to target, saves target as its location and only
// then removes the old file, so a failure before that leaves the database
// and the config file as they were.
func (a *app) move(ctx context.Context, target string) error {
	loc, err := a.env.Config.Location(a.flags.db)
	if err != nil {
		return err
	}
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
	if err := a.env.Config.SaveDB(to); err != nil {
		return errors.Join(err, index.Remove(to))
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
	if info, err := os.Stat(filepath.Dir(to)); err != nil || !info.IsDir() {
		return "", fmt.Errorf("directory %s does not exist", filepath.Dir(to))
	}
	return to, nil
}

func (a *app) forgetRootCommand() *cobra.Command {
	var yes approval
	cmd := &cobra.Command{
		Use:   "root DIR",
		Short: "Remove a root and its files from the index; DIR need not exist",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.forgetRoot(cmd.Context(), args[0], yes)
		},
	}
	cmd.Flags().BoolVar(&yes.given, "yes", false, "do not ask for confirmation")
	return cmd
}

func (a *app) forgetRoot(ctx context.Context, dir string, yes approval) (err error) {
	path, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	db, _, err := a.openIndex(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	root, err := db.Root(ctx, path)
	if errors.Is(err, index.ErrUnknownRoot) {
		return fmt.Errorf("%s is not a registered root; gpaudit db info lists them", path)
	}
	if err != nil {
		return err
	}
	question := fmt.Sprintf("Forget %s and its %s indexed files?", render.Path(path), render.Number(root.Photos+root.Videos))
	if ok, err := a.approve(yes, question); !ok || err != nil {
		return err
	}
	n, err := db.ForgetRoot(ctx, path)
	if err != nil {
		return err
	}
	a.out.Println(render.Good.Render("Forgot") + " " + render.Info.Render(render.Path(path)) + " and its " + render.Number(n) + " files")
	return nil
}

func (a *app) resetCommand() *cobra.Command {
	var yes approval
	cmd := &cobra.Command{
		Use:   "reset",
		Short: "Replace the database with an empty one",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.reset(cmd.Context(), yes)
		},
	}
	cmd.Flags().BoolVar(&yes.given, "yes", false, "do not ask for confirmation")
	return cmd
}

// reset removes the database file and its journal without opening them, so it
// also works on a database newer than this binary, then creates an empty one.
func (a *app) reset(ctx context.Context, yes approval) error {
	loc, err := a.env.Config.Location(a.flags.db)
	if err != nil {
		return err
	}
	if _, err := loc.Prepare(); err != nil {
		return err
	}
	question := fmt.Sprintf("Replace the database at %s with an empty one?", render.Path(loc.Path))
	if ok, err := a.approve(yes, question); !ok || err != nil {
		return err
	}
	if err := index.Remove(loc.Path); err != nil {
		return err
	}
	db, err := index.Create(ctx, loc.Path)
	if err != nil {
		return err
	}
	if err := db.Close(); err != nil {
		return err
	}
	a.out.Println(render.Good.Render("Reset") + " the database at " + render.Info.Render(render.Path(loc.Path)))
	a.out.Println(render.Hint("gpaudit scan DIR..."))
	return nil
}
