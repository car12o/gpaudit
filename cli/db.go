package cli

import (
	"context"
	"errors"
	"os"

	"github.com/spf13/cobra"

	"github.com/car12o/gpaudit/render"
)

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
