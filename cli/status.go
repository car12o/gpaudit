package cli

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/car12o/gpaudit/audit"
	"github.com/car12o/gpaudit/period"
	"github.com/car12o/gpaudit/render"
)

// undatedRow labels the row of status --by period that counts files without a capture time.
const undatedRow = "no capture time"

// breakdown is a view of status --by: a table with one row per label.
type breakdown struct {
	header string
	label  func(judged) string // the label of the row a file counts in
}

// breakdowns are the views status --by accepts, by name.
var breakdowns = map[string]breakdown{
	"period": {header: "MONTH", label: func(f judged) string {
		if f.File.Taken.IsZero() {
			return undatedRow
		}
		return period.MonthOf(f.File.Taken).String()
	}},
	"root": {header: "ROOT", label: func(f judged) string { return render.Path(f.root) }},
}

func (a *app) statusCommand() *cobra.Command {
	var by string
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Count the indexed photos and videos by verdict",
		Long: "Count the indexed photos and videos by verdict: present in Google Photos, shared (there only as " +
			"items someone else added), missing from it, pending an import that covers their month, ambiguous, or undated.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.status(cmd.Context(), by)
		},
	}
	cmd.Flags().StringVar(&by, "by", "", "break the counts down by capture month or by root: `period|root`")
	return cmd
}

func (a *app) status(ctx context.Context, by string) error {
	view, ok := breakdowns[by]
	if by != "" && !ok {
		return fmt.Errorf("--by %q: use period or root", by)
	}
	res, err := a.judgeAll(ctx)
	if err != nil {
		return err
	}
	switch {
	case len(res.files) == 0:
		a.out.Println("No photos or videos are indexed.")
		a.out.Println(render.Hint("gpaudit scan DIR"))
	case by == "":
		a.printTotals(res.files)
	default:
		a.printBreakdown(view, res.files)
	}
	return nil
}

// printTotals prints the count of each verdict with its share of all files.
func (a *app) printTotals(files []judged) {
	counts := tally{}
	for _, f := range files {
		counts[f.Verdict]++
	}
	total := len(files)
	rows := make([][]string, 0, len(audit.Verdicts)+1)
	for _, v := range audit.Verdicts {
		n, role := counts[v], render.VerdictRole(v)
		rows = append(rows, []string{role.Render(v.String()), render.VerdictCount(v, n), render.Bar(n, total, role), render.Percent(n, total)})
	}
	rows = append(rows, []string{"total", render.Number(total), "", ""})
	a.out.Println(render.Table([]render.Column{{}, {Align: render.Right}, {}, {Align: render.Right}}, rows))
	if hint := nextDrilldown(counts); hint != "" {
		a.out.Println()
		a.out.Println(render.Hint(hint))
	}
}

// nextDrilldown returns the command that shows what most needs attention, or
// "" when every file is present. Shared files come last: nothing is wrong with them.
func nextDrilldown(counts tally) string {
	switch {
	case counts[audit.VerdictMissing] > 0:
		return "gpaudit list missing"
	case counts[audit.VerdictPending] > 0:
		return "gpaudit plan"
	case counts[audit.VerdictAmbiguous] > 0:
		return "gpaudit list ambiguous"
	case counts[audit.VerdictUndated] > 0:
		return "gpaudit list undated"
	case counts[audit.VerdictShared] > 0:
		return "gpaudit list shared"
	default:
		return ""
	}
}

// printBreakdown prints a table with one row per label of view and one
// column per verdict.
func (a *app) printBreakdown(view breakdown, files []judged) {
	byLabel := make(map[string]tally)
	for _, f := range files {
		label := view.label(f)
		if byLabel[label] == nil {
			byLabel[label] = tally{}
		}
		byLabel[label][f.Verdict]++
	}
	labels := sortedLabels(byLabel)
	cols := []render.Column{{Header: view.header}}
	for _, v := range audit.Verdicts {
		cols = append(cols, render.Column{Header: strings.ToUpper(v.String()), Align: render.Right})
	}
	cols = append(cols, render.Column{Header: "TOTAL", Align: render.Right})
	rows := make([][]string, len(labels))
	for i, label := range labels {
		counts := byLabel[label]
		row := []string{label}
		for _, v := range audit.Verdicts {
			row = append(row, render.VerdictCount(v, counts[v]))
		}
		rows[i] = append(row, render.Number(counts.total()))
	}
	a.out.Println(render.Table(cols, rows))
}

// sortedLabels returns the labels of byLabel in order, with the row of files
// without a capture time last.
func sortedLabels(byLabel map[string]tally) []string {
	labels := make([]string, 0, len(byLabel))
	for label := range byLabel {
		if label != undatedRow {
			labels = append(labels, label)
		}
	}
	slices.Sort(labels)
	if _, ok := byLabel[undatedRow]; ok {
		labels = append(labels, undatedRow)
	}
	return labels
}
