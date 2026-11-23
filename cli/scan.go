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

// errNoRoots reports a rescan of every root when none is registered.
var errNoRoots = errors.New("no roots are registered yet; run: gpaudit scan DIR")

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
	// The arguments are checked before the database is opened, so that a
	// mistyped DIR does not leave a new, empty database behind.
	given, err := resolveDirs(dirs)
	if err != nil {
		return err
	}
	db, _, err := a.openIndex(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()

	registered, err := db.RootPaths(ctx)
	if err != nil {
		return err
	}
	targets, err := scanTargets(given, registrations(registered))
	if err != nil {
		return err
	}
	failed := 0
	for _, t := range targets {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := a.scanTarget(ctx, db, t)
		if err != nil && ctx.Err() != nil {
			return ctx.Err() // the root did not fail, the run was canceled
		}
		if err != nil {
			failed++
			a.errOut.Println(render.Bad.Render("error:"), render.Message(err.Error()))
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d roots failed", failed, len(targets))
	}
	a.out.Println(render.Hint("gpaudit db info"))
	return nil
}

// resolveDirs resolves the DIR arguments to roots, each once.
func resolveDirs(dirs []string) ([]scan.Root, error) {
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
	return roots, nil
}

// registration is a registered root as it resolves now.
type registration struct {
	stored string    // its path in the index
	root   scan.Root // what stored resolves to; unset when err is
	err    error     // why stored does not resolve to a directory
}

// registrations resolves the stored paths of the registered roots.
func registrations(stored []string) []registration {
	regs := make([]registration, len(stored))
	for i, path := range stored {
		root, err := scan.ResolveRoot(path)
		regs[i] = registration{stored: path, root: root, err: err}
	}
	return regs
}

// moved reports whether the root was registered under a path that now leads
// to another directory, as it does once the directory was moved and a symlink
// left in its place.
func (r registration) moved() bool {
	return r.err == nil && r.root.Path() != r.stored
}

// problem returns why the root cannot be scanned: its directory is missing,
// or it was moved, and scanning it where it is now would index every file a
// second time, under a second root.
func (r registration) problem() error {
	if r.err != nil {
		return r.err
	}
	if r.moved() {
		return fmt.Errorf("the root %s now resolves to %s; to index it there, run: gpaudit db forget root %s, then: gpaudit scan %s",
			r.stored, r.root.Path(), r.stored, r.root.Path())
	}
	return nil
}

// places returns the paths a new root must not overlap: where the root is
// stored, and where it is now when that differs.
func (r registration) places() []string {
	if r.moved() {
		return []string{r.stored, r.root.Path()}
	}
	return []string{r.stored}
}

// target is a root to scan, or the reason one of the registered roots cannot be scanned.
type target struct {
	root scan.Root
	err  error
}

// scanTargets returns what to scan: the given roots, or every registered root
// when none is given.
func scanTargets(given []scan.Root, registered []registration) ([]target, error) {
	if len(given) > 0 {
		return admit(given, registered)
	}
	if len(registered) == 0 {
		return nil, errNoRoots
	}
	// A registered root that is missing or was moved fails on its own, so
	// that the others are still scanned.
	targets := make([]target, len(registered))
	for i, reg := range registered {
		targets[i] = target{root: reg.root, err: reg.problem()}
	}
	return targets, nil
}

// admit checks the given roots against the registered roots and each other.
// One that cannot be admitted fails the whole command.
func admit(given []scan.Root, registered []registration) ([]target, error) {
	var known []string
	for _, reg := range registered {
		if reg.moved() && slices.Contains(given, reg.root) {
			return nil, reg.problem()
		}
		known = append(known, reg.places()...)
	}
	targets := make([]target, len(given))
	for i, root := range given {
		others := slices.Clone(known)
		for _, other := range slices.Concat(given[:i], given[i+1:]) {
			others = append(others, other.Path())
		}
		if err := scan.Admit(root, others); err != nil {
			return nil, err
		}
		targets[i] = target{root: root}
	}
	return targets, nil
}

func (a *app) scanTarget(ctx context.Context, db *index.DB, t target) error {
	if t.err != nil {
		return t.err
	}
	progress := render.NewProgress(a.env.Stderr, a.env.StderrTerm, "reading metadata")
	res, err := scan.Run(ctx, db, a.env.Reader, t.root, progress.Update)
	progress.Clear()
	if err != nil {
		return err
	}
	a.printScan(t.root.Path(), res)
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
	listPaths(a.out, "Unidentified files, not indexed:", res.Unidentified)
	listPaths(a.out, "Files with unsupported names, not indexed:", res.UnsupportedNames)
	a.out.Println()
}

// listPaths prints to p, after a blank line, title and then each path on a
// line of its own; it prints nothing when there is no path.
func listPaths(p *render.Printer, title string, paths []string) {
	if len(paths) == 0 {
		return
	}
	p.Println()
	p.Println(render.Warn.Render(title))
	for _, path := range paths {
		p.Println("  " + render.Path(path))
	}
}
