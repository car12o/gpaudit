package cli

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/spf13/cobra"

	"github.com/car12o/gpaudit/audit"
	"github.com/car12o/gpaudit/period"
	"github.com/car12o/gpaudit/render"
)

func (a *app) planCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "plan",
		Short: "List the months that pending files wait for an export of, with their counts and sizes",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.plan(cmd.Context())
		},
	}
}

// waiting is what the pending files that wait for one month amount to.
type waiting struct {
	files int
	size  int64
}

func (a *app) plan(ctx context.Context) error {
	res, err := a.judgeAll(ctx)
	if err != nil {
		return err
	}
	if len(res.files) == 0 {
		a.out.Println("No photos or videos are indexed.")
		a.out.Println(render.Hint("gpaudit scan DIR"))
		return nil
	}
	byMonth := make(map[period.Month]waiting)
	undated := 0
	for _, f := range res.files {
		switch f.Verdict {
		case audit.VerdictPending:
			for _, m := range uncovered(f.File.Taken, res.covered) {
				w := byMonth[m]
				byMonth[m] = waiting{files: w.files + 1, size: w.size + f.File.Size}
			}
		case audit.VerdictUndated:
			undated++
		case audit.VerdictUnknown, audit.VerdictPresent, audit.VerdictShared, audit.VerdictMissing, audit.VerdictAmbiguous:
		}
	}
	a.printMonths(byMonth)
	if undated > 0 {
		a.out.Println()
		a.out.Println(render.Warn.Render(render.Number(undated)+" "+plural(undated, "file has", "files have")+" no capture time") +
			", so no export can cover " + plural(undated, "it", "them") + ".")
		a.out.Println(render.Hint("gpaudit list undated"))
	}
	if len(byMonth) > 0 {
		a.printExportSteps(slices.MinFunc(slices.Collect(maps.Keys(byMonth)), period.Month.Compare))
	}
	return nil
}

// uncovered returns the months that a file captured at taken may be shown
// in and that no import covers.
func uncovered(taken time.Time, covered []period.Range) []period.Month {
	return slices.DeleteFunc(audit.MonthsOf(taken), func(m period.Month) bool { return audit.Covers(covered, m) })
}

// printMonths prints one row per month with the pending files that wait for it.
func (a *app) printMonths(byMonth map[period.Month]waiting) {
	if len(byMonth) == 0 {
		a.out.Println("No file waits for an export.")
		return
	}
	months := slices.SortedFunc(maps.Keys(byMonth), period.Month.Compare)
	rows := make([][]string, len(months))
	for i, m := range months {
		w := byMonth[m]
		rows[i] = []string{m.String(), render.Number(w.files), render.Size(w.size)}
	}
	a.out.Println(render.Table([]render.Column{
		{Header: "MONTH"},
		{Header: "FILES", Align: render.Right},
		{Header: "SIZE", Align: render.Right},
	}, rows))
}

// printExportSteps tells how to make the export that covers a month, taking
// example as the month of the example.
func (a *app) printExportSteps(example period.Month) {
	a.out.Println()
	a.out.Println("To cover a month, create an album in Google Photos named gpaudit-<month>, such as gpaudit-" + example.String() + ",")
	a.out.Println("holding every item Google Photos shows for that month. Export the album with Google Takeout,")
	a.out.Println("extract every part of the export into one folder, and import that folder.")
	a.out.Println(render.Hint("gpaudit import FOLDER"))
}
