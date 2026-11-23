package cli

import (
	"context"
	"errors"
	"os"

	"github.com/spf13/cobra"

	"github.com/car12o/gpaudit/index"
	"github.com/car12o/gpaudit/render"
)

func (a *app) dbCommand() *cobra.Command {
	forget := group("forget", "Remove part of the index", a.forgetRootCommand(), a.forgetImportCommand())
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
		Short: "Show the database location, its size, the registered roots and the imports",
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
	imports, err := db.Imports(ctx)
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
	a.printRoots(roots)
	a.out.Println()
	a.printImports(imports)
	return nil
}

func (a *app) printRoots(roots []index.Root) {
	if len(roots) == 0 {
		a.out.Println("No roots are registered.")
		a.out.Println(render.Hint("gpaudit scan DIR"))
		return
	}
	rows := make([][]string, len(roots))
	for i, r := range roots {
		rows[i] = []string{
			render.Path(r.Path), render.Number(r.Photos), render.Number(r.Videos), warnCount(r.Undated),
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
}

func (a *app) printImports(imports []index.ImportSummary) {
	if len(imports) == 0 {
		a.out.Println("No exports are imported.")
		a.out.Println(render.Hint("gpaudit import DIR"))
		return
	}
	rows := make([][]string, len(imports))
	for i, imp := range imports {
		rows[i] = []string{
			render.Number(int(imp.ID)), render.Path(imp.Source), ranges(imp.Covered), render.Number(imp.Items),
			warnCount(imp.OrphanSidecars), warnCount(imp.UnpairedMedia), warnCount(imp.UnreadableMedia),
			imp.ImportedAt.Local().Format("2006-01-02 15:04"),
		}
	}
	a.out.Println(render.Table([]render.Column{
		{Header: "IMPORT", Align: render.Right},
		{Header: "SOURCE"},
		{Header: "COVERS"},
		{Header: "ITEMS", Align: render.Right},
		{Header: "SIDECAR-ONLY", Align: render.Right},
		{Header: "UNPAIRED", Align: render.Right},
		{Header: "UNREADABLE", Align: render.Right},
		{Header: "IMPORTED"},
	}, rows))
}

// warnCount formats n, styled as a warning when it is not zero.
func warnCount(n int) string {
	if n == 0 {
		return render.Number(n)
	}
	return render.Warn.Render(render.Number(n))
}
