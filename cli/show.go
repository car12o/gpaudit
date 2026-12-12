package cli

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/car12o/gpaudit/audit"
	"github.com/car12o/gpaudit/render"
)

func (a *app) showCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "show FILE",
		Short: "Show an indexed file's metadata, its verdict and the imported items behind it",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.show(cmd.Context(), args[0])
		},
	}
}

func (a *app) show(ctx context.Context, file string) error {
	spellings, err := fileSpellings(file)
	if err != nil {
		return err
	}
	res, err := a.judgeAll(ctx)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(res.files, func(f judged) bool { return slices.Contains(spellings, f.File.Path) })
	if i < 0 {
		return fmt.Errorf("%s is not an indexed photo or video; gpaudit scan indexes the files under a directory", spellings[0])
	}
	f := res.files[i]
	a.printFile(f)
	switch {
	case len(f.Remote) == 0:
		a.printNearMisses(f.Finding, res)
	case f.Verdict == audit.VerdictAmbiguous:
		a.printItems("Candidates:", f.Finding, f.Remote, res.sources)
	default:
		a.printItems("Matched by:", f.Finding, f.Remote, res.sources)
	}
	return nil
}

// fileSpellings returns the paths under which the FILE argument may be
// indexed: FILE made absolute and, when it differs, FILE with its symlinks
// resolved, which is how scan records a file under a symlinked directory.
func fileSpellings(file string) ([]string, error) {
	abs, err := filepath.Abs(file)
	if err != nil {
		return nil, err
	}
	spellings := []string{abs}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil && resolved != abs {
		spellings = append(spellings, resolved)
	}
	return spellings, nil
}

// printFile prints the file's verdict, the rule that decided it and its metadata.
func (a *app) printFile(f judged) {
	role := render.VerdictRole(f.Verdict)
	m := f.File.Metadata
	rows := [][]string{
		{"verdict", role.Render(f.Verdict.String())},
		{"rule", f.Reason.String()},
		{"root", render.Path(f.root)},
		{"kind", m.Kind.String()},
		{"taken", takenText(m.Taken)},
	}
	optional := [][2]string{
		{"sub-second", m.SubSec},
		{"duration", durationText(m.Duration)},
		{"dimensions", dimensionsText(m.Width, m.Height)},
		{"camera", render.Inline(strings.TrimSpace(m.Make + " " + m.Model))},
	}
	for _, o := range optional {
		if o[1] != "" {
			rows = append(rows, []string{o[0], o[1]})
		}
	}
	rows = append(rows, []string{"size", render.Size(f.File.Size)})
	a.out.Println(render.Heading.Render(render.Path(f.File.Path)))
	a.out.Println(render.Table([]render.Column{{}, {}}, rows))
}

// printNearMisses prints the imported items that share the file's capture
// time or the name of the file or of one of its copies, none of which matched it.
func (a *app) printNearMisses(f audit.Finding, res audited) {
	var near []audit.RemoteItem
	for _, r := range res.remote {
		if c := f.Compare(r); c.Taken == audit.Passed || c.Title == audit.Passed {
			near = append(near, r)
		}
	}
	if len(near) == 0 {
		a.out.Println()
		a.out.Println(render.Muted.Render("No imported item has its capture time or name."))
		return
	}
	a.printItems("Imported items with its capture time or name:", f, near, res.sources)
}

// printItems prints title and then, for each item, where it was imported
// from, its link and the outcome of each check of the match rule against the
// file of f.
func (a *app) printItems(title string, f audit.Finding, items []audit.RemoteItem, sources map[int64]string) {
	a.out.Println()
	a.out.Println(render.Heading.Render(title))
	for _, r := range items {
		a.out.Println("  " + render.Info.Render(render.Inline(r.Title)) + " " +
			render.Muted.Render(fmt.Sprintf("(import %d, %s, %s)", r.ImportID, render.Path(sources[r.ImportID]), originText(r))))
		if r.URL != "" {
			a.out.Println("    " + render.Inline(r.URL))
		}
		a.out.Println("    " + checksText(f.Compare(r)))
	}
}

// originText says how an item arrived in Google Photos, and that someone else
// added it when that is so, or why its origin is not known.
func originText(r audit.RemoteItem) string {
	switch {
	case r.Shared():
		return render.Inline(r.Origin) + ", added by someone else"
	case r.Origin != "":
		return render.Inline(r.Origin)
	case r.URL != "" || !r.TakenUTC.IsZero():
		return "origin unknown"
	default:
		return "no sidecar"
	}
}

// checks names the checks of a Comparison in the order checksText lists them.
var checks = []struct {
	name    string
	outcome func(audit.Comparison) audit.Outcome
}{
	{"kind", func(c audit.Comparison) audit.Outcome { return c.Kind }},
	{"capture time", func(c audit.Comparison) audit.Outcome { return c.Taken }},
	{"sub-second", func(c audit.Comparison) audit.Outcome { return c.SubSec }},
	{"duration", func(c audit.Comparison) audit.Outcome { return c.Duration }},
	{"camera", func(c audit.Comparison) audit.Outcome { return c.Camera }},
	{"aspect ratio", func(c audit.Comparison) audit.Outcome { return c.Aspect }},
	{"title", func(c audit.Comparison) audit.Outcome { return c.Title }},
}

// outcomeRoles is how each outcome of a check looks.
var outcomeRoles = map[audit.Outcome]render.Role{audit.Failed: render.Bad, audit.Passed: render.Good, audit.Skipped: render.Muted}

// checksText lists the checks of c by outcome: failed, passed, then skipped.
func checksText(c audit.Comparison) string {
	var parts []string
	for _, o := range []audit.Outcome{audit.Failed, audit.Passed, audit.Skipped} {
		var names []string
		for _, ch := range checks {
			if ch.outcome(c) == o {
				names = append(names, ch.name)
			}
		}
		if len(names) > 0 {
			parts = append(parts, outcomeRoles[o].Render(o.String()+": "+strings.Join(names, ", ")))
		}
	}
	return strings.Join(parts, "; ")
}

func takenText(t time.Time) string {
	if t.IsZero() {
		return "none"
	}
	return t.Format(time.DateTime)
}

func durationText(d time.Duration) string {
	if d == 0 {
		return ""
	}
	return d.Round(time.Millisecond).String()
}

func dimensionsText(w, h int) string {
	if w == 0 || h == 0 {
		return ""
	}
	return fmt.Sprintf("%d × %d", w, h)
}
