package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/car12o/gpaudit/index"
	"github.com/car12o/gpaudit/period"
	"github.com/car12o/gpaudit/render"
	"github.com/car12o/gpaudit/scan"
	"github.com/car12o/gpaudit/takeout"
)

// importFlags are the flags of the import command.
type importFlags struct {
	covers     string // RANGE; "" when not given
	incomplete bool   // import an export that lacks files
}

func (a *app) importCommand() *cobra.Command {
	var flags importFlags
	cmd := &cobra.Command{
		Use:   "import DIR",
		Short: "Index an extracted Takeout export of Google Photos and record the months it covers",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.importExport(cmd.Context(), args[0], flags)
		},
	}
	cmd.Flags().StringVar(&flags.covers, "covers", "",
		"the months the export holds every item of, as YYYY, YYYY-MM or YYYY-MM..YYYY-MM; replaces the ranges of gpaudit-`RANGE` albums")
	cmd.Flags().BoolVar(&flags.incomplete, "incomplete", false,
		"import an export that has sidecars without media, media without sidecars, unreadable media or no item at all")
	return cmd
}

// importExport reads the export at dir and records it. Everything that can
// refuse the export, except that its source is already imported, is checked
// before the database is opened, so that a refused import leaves no new,
// empty database behind. What the folders alone show to be missing refuses
// it before any media file is read.
func (a *app) importExport(ctx context.Context, dir string, flags importFlags) (err error) {
	covers, err := parseCovers(flags.covers)
	if err != nil {
		return err
	}
	source, err := scan.ResolveRoot(dir)
	if err != nil {
		return err
	}
	export, err := takeout.Open(source.Path())
	if err != nil {
		return err
	}
	covered, ignored, err := export.Coverage(covers)
	if err != nil {
		return err
	}
	if err := a.refuseGaps(export.Incomplete(), flags, export, nil); err != nil {
		return err
	}
	progress := render.NewProgress(a.env.Stderr, a.env.StderrTerm, "reading metadata")
	batch, err := takeout.Read(ctx, a.env.Reader, export, progress.Update)
	progress.Clear()
	if err != nil {
		return err
	}
	incomplete := batch.Incomplete()
	if err := a.refuseGaps(incomplete, flags, batch.Export, batch.Unreadable); err != nil {
		return err
	}
	db, _, err := a.openIndex(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	res, err := takeout.Record(ctx, db, batch, covered)
	if overlap, ok := errors.AsType[*index.OverlapError](err); ok {
		return fmt.Errorf("%w; move a different export to a folder of its own, or, to import the same export again, first run: gpaudit db forget import %d",
			err, overlap.ImportID)
	}
	if err != nil {
		return err
	}
	a.printImport(batch, res, covered, ignored)
	a.warnGaps(batch, incomplete)
	return nil
}

// refuseGaps returns the error that refuses an export for what incomplete
// reports, after listing on standard error the files behind it. It returns
// nil when incomplete is nil, and when --incomplete accepts the export.
func (a *app) refuseGaps(incomplete error, flags importFlags, e takeout.Export, unreadable []string) error {
	if incomplete == nil || flags.incomplete {
		return nil
	}
	printGaps(a.errOut, e, unreadable)
	return fmt.Errorf("%w; to import it anyway, pass --incomplete", incomplete)
}

// parseCovers reads the --covers flag; it returns nil when the flag was not given.
func parseCovers(flag string) ([]period.Range, error) {
	if flag == "" {
		return nil, nil
	}
	r, err := period.Parse(flag)
	if err != nil {
		return nil, fmt.Errorf("--covers: %w", err)
	}
	return []period.Range{r}, nil
}

func (a *app) printImport(b takeout.Batch, res takeout.Result, covered, ignored []period.Range) {
	a.out.Println(render.Good.Render("Imported") + " " + render.Info.Render(render.Path(b.Source)) + " as import " + render.Number(int(res.ImportID)))
	a.out.Println(render.Counts(
		[]render.Count{
			{Label: "items with media", N: res.WithMedia},
			{Label: "sidecar-only", N: res.SidecarOnly, Role: render.Warn},
		},
		[]render.Count{
			{Label: "unpaired media", N: len(b.UnpairedMedia()), Role: render.Warn},
			{Label: "unreadable", N: len(b.Unreadable), Role: render.Warn},
			{Label: "undecodable sidecars", N: len(b.Undecodable), Role: render.Warn},
		},
	))
	a.out.Println()
	rows := [][]string{{"covers", ranges(covered)}}
	if len(ignored) > 0 {
		rows = append(rows, []string{"album ranges ignored", render.Warn.Render(ranges(ignored))})
	}
	a.out.Println(render.Table([]render.Column{{}, {}}, rows))
	printGaps(a.out, b.Export, b.Unreadable)
	a.out.Println()
	a.out.Println(render.Hint("gpaudit db info"))
}

// printGaps lists to p the files that make the export e incomplete, with
// unreadable as those of its media files that cannot be read, and the
// sidecars that do not decode.
func printGaps(p *render.Printer, e takeout.Export, unreadable []string) {
	listPaths(p, "Sidecars with no media file:", e.OrphanSidecars())
	listPaths(p, "Media files with no sidecar:", e.UnpairedMedia())
	listPaths(p, "Media files that cannot be read:", unreadable)
	listPaths(p, "Sidecars that do not decode, ignored:", e.Undecodable)
}

// warnGaps warns that an imported batch lacked files, when it did.
func (a *app) warnGaps(b takeout.Batch, incomplete error) {
	if incomplete != nil {
		a.errOut.Println(render.Warn.Render("warning:"), render.Message(incomplete.Error()))
	}
	if n := len(b.Undecodable); n > 0 {
		a.errOut.Println(render.Warn.Render("warning:"), render.Number(n), plural(n, "sidecar does", "sidecars do"), "not decode and", plural(n, "was", "were"), "ignored")
	}
}

// plural returns one when n is 1, and many otherwise.
func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// ranges formats ranges as a comma-separated list.
func ranges(rs []period.Range) string {
	s := make([]string, len(rs))
	for i, r := range rs {
		s[i] = r.String()
	}
	return strings.Join(s, ", ")
}
