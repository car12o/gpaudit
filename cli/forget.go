package cli

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/car12o/gpaudit/index"
	"github.com/car12o/gpaudit/render"
	"github.com/car12o/gpaudit/scan"
)

func (a *app) forgetRootCommand() *cobra.Command {
	var yes approval
	cmd := &cobra.Command{
		Use:               "root DIR",
		Short:             "Remove a root and its files from the index; DIR need not exist",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: a.completeRootArg,
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.forgetRoot(cmd.Context(), args[0], yes)
		},
	}
	cmd.Flags().BoolVar(&yes.given, "yes", false, "do not ask for confirmation")
	return cmd
}

func (a *app) forgetRoot(ctx context.Context, dir string, yes approval) (err error) {
	spellings, err := rootSpellings(dir)
	if err != nil {
		return err
	}
	db, _, err := a.openIndex(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	root, err := findRoot(ctx, db, spellings)
	if errors.Is(err, index.ErrUnknownRoot) {
		return fmt.Errorf("%s is not a registered root; gpaudit db info lists them", spellings[0])
	}
	if err != nil {
		return err
	}
	question := fmt.Sprintf("Forget %s and its %s indexed files?", render.Path(root.Path), render.Number(root.Photos+root.Videos))
	if ok, err := a.approve(ctx, yes, question); !ok || err != nil {
		return err
	}
	n, err := db.ForgetRoot(ctx, root.Path)
	if err != nil {
		return err
	}
	a.out.Println(render.Good.Render("Forgot") + " " + render.Info.Render(render.Path(root.Path)) + " and its " + render.Number(n) + " files")
	return nil
}

// rootSpellings returns the paths under which the DIR argument of db forget
// root may be registered. The first is DIR made absolute, which is how a
// root is found whose directory is gone or was replaced by a symlink; the
// second, when it differs, is DIR with its symlinks resolved, which is how
// scan registered it.
func rootSpellings(dir string) ([]string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	spellings := []string{abs}
	if root, err := scan.ResolveRoot(dir); err == nil && root.Path() != abs {
		spellings = append(spellings, root.Path())
	}
	return spellings, nil
}

// findRoot returns the first root registered at one of paths. It fails with
// [index.ErrUnknownRoot] when none is.
func findRoot(ctx context.Context, db *index.DB, paths []string) (index.Root, error) {
	for _, path := range paths {
		root, err := db.Root(ctx, path)
		if !errors.Is(err, index.ErrUnknownRoot) {
			return root, err
		}
	}
	return index.Root{}, index.ErrUnknownRoot
}

func (a *app) forgetImportCommand() *cobra.Command {
	var yes approval
	cmd := &cobra.Command{
		Use:               "import ID",
		Short:             "Remove an import, its coverage and its items from the index; gpaudit db info lists the ids",
		Long:              "Remove an import, its coverage and its items from the index. An import cannot be rebuilt once its export is deleted.",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: a.completeImports,
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.forgetImport(cmd.Context(), args[0], yes)
		},
	}
	cmd.Flags().BoolVar(&yes.given, "yes", false, "do not ask for confirmation")
	return cmd
}

func (a *app) forgetImport(ctx context.Context, arg string, yes approval) (err error) {
	id, err := strconv.ParseInt(arg, 10, 64)
	if err != nil {
		return fmt.Errorf("%q is not an import id; gpaudit db info lists them", arg)
	}
	db, _, err := a.openIndex(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	imports, err := db.Imports(ctx)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(imports, func(imp index.ImportSummary) bool { return imp.ID == id })
	if i < 0 {
		return fmt.Errorf("import %d is not recorded; gpaudit db info lists them", id)
	}
	imp := imports[i]
	n := imp.Items + imp.OrphanSidecars
	question := fmt.Sprintf("Forget import %d of %s, covering %s, and its %s %s? It cannot be rebuilt once its export is deleted.",
		imp.ID, render.Path(imp.Source), ranges(imp.Covered), render.Number(n), plural(n, "item", "items"))
	if ok, err := a.approve(ctx, yes, question); !ok || err != nil {
		return err
	}
	if err := db.ForgetImport(ctx, id); err != nil {
		return err
	}
	a.out.Println(render.Good.Render("Forgot") + " import " + render.Number(int(id)) + " of " + render.Info.Render(render.Path(imp.Source)))
	a.out.Println(render.Hint("gpaudit status"))
	return nil
}
