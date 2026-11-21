package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/spf13/cobra"

	"github.com/car12o/gpaudit/index"
	"github.com/car12o/gpaudit/render"
	"github.com/car12o/gpaudit/scan"
)

func (a *app) scanCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "scan [DIR...]",
		Short: "Index the photos and videos under each DIR; with no DIR, rescan every registered root",
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.scan(cmd.Context(), args)
		},
	}
}

func (a *app) scan(ctx context.Context, dirs []string) (err error) {
	db, _, err := a.openIndex(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()

	registered, err := db.Roots(ctx)
	if err != nil {
		return err
	}
	targets, err := scanTargets(dirs, rootPaths(registered))
	if err != nil {
		return err
	}
	failed := 0
	for _, path := range targets {
		err := a.scanRoot(ctx, db, path)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			failed++
			a.errOut.Println(render.Bad.Render("error:"), err)
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d roots failed", failed, len(targets))
	}
	a.out.Println(render.Hint("gpaudit db info"))
	return nil
}

// scanTargets returns the paths of the roots to scan: the directories dirs
// names, resolved and admitted against the registered roots and each other,
// or every registered root when dirs is empty. A registered root is resolved
// again when it is scanned, so one that is missing fails on its own.
func scanTargets(dirs, registered []string) ([]string, error) {
	if len(dirs) == 0 {
		if len(registered) == 0 {
			return nil, errors.New("no roots are registered yet; run: gpaudit scan DIR")
		}
		return registered, nil
	}
	var roots []scan.Root
	for _, dir := range dirs {
		root, err := scan.ResolveRoot(dir)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(roots, root) {
			roots = append(roots, root)
		}
	}
	paths := make([]string, len(roots))
	for i, root := range roots {
		paths[i] = root.Path()
	}
	for i, root := range roots {
		if err := scan.Admit(root, slices.Concat(registered, paths[:i], paths[i+1:])); err != nil {
			return nil, err
		}
	}
	return paths, nil
}

func rootPaths(roots []index.Root) []string {
	paths := make([]string, len(roots))
	for i, r := range roots {
		paths[i] = r.Path
	}
	return paths
}

func (a *app) scanRoot(ctx context.Context, db *index.DB, path string) error {
	root, err := scan.ResolveRoot(path)
	if err != nil {
		return err
	}
	progress := render.NewProgress(a.env.Stderr, a.env.StderrTerm, "reading metadata")
	res, err := scan.Run(ctx, db, a.env.Reader, root, progress.Update)
	progress.Clear()
	if err != nil {
		return err
	}
	a.printScan(root.Path(), res)
	return nil
}

func (a *app) printScan(path string, res scan.Result) {
	a.out.Println(render.Heading.Render(render.Path(path)))
	a.out.Println(render.Counts(
		[]render.Count{
			{Label: "new", N: res.New, Role: render.Good},
			{Label: "changed", N: res.Changed, Role: render.Info},
			{Label: "unchanged", N: res.Unchanged},
			{Label: "removed", N: res.Removed, Role: render.Warn},
		},
		[]render.Count{
			{Label: "photos", N: res.Photos},
			{Label: "videos", N: res.Videos},
			{Label: "without capture time", N: res.Undated, Role: render.Warn},
		},
		[]render.Count{
			{Label: "other files", N: res.Other},
			{Label: "unidentified", N: len(res.Unidentified), Role: render.Warn},
			{Label: "unsupported names", N: len(res.UnsupportedNames), Role: render.Warn},
		},
	))
	a.printPaths("Unidentified files, not indexed:", res.Unidentified)
	a.printPaths("Files with unsupported names, not indexed:", res.UnsupportedNames)
	a.out.Println()
}

func (a *app) printPaths(title string, paths []string) {
	if len(paths) == 0 {
		return
	}
	a.out.Println()
	a.out.Println(render.Warn.Render(title))
	for _, p := range paths {
		a.out.Println("  " + render.Path(p))
	}
}
