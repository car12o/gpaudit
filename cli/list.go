package cli

import (
	"context"
	"fmt"
	"slices"

	"github.com/spf13/cobra"

	"github.com/car12o/gpaudit/audit"
	"github.com/car12o/gpaudit/period"
	"github.com/car12o/gpaudit/render"
)

// listFlags are the flags of the list command.
type listFlags struct {
	period string // RANGE; "" when not given
	root   string // DIR; "" when not given
}

func (a *app) listCommand() *cobra.Command {
	var flags listFlags
	cmd := &cobra.Command{
		Use:   "list VERDICT",
		Short: "List the indexed photos and videos with a verdict: present, missing, pending, ambiguous or undated",
		Long: "List the indexed photos and videos with a verdict: present, missing, pending, ambiguous or undated.\n\n" +
			"On a pipe, list prints one absolute path per line and nothing else; a path holding a control character is quoted.",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeVerdicts,
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.list(cmd.Context(), args[0], flags)
		},
	}
	cmd.Flags().StringVar(&flags.period, "period", "", "only files captured in `RANGE`: YYYY, YYYY-MM or YYYY-MM..YYYY-MM")
	cmd.Flags().StringVar(&flags.root, "root", "", "only files under the registered root `DIR`")
	_ = cmd.RegisterFlagCompletionFunc("root", a.completeRoots) // fails only for a flag that does not exist
	return cmd
}

// completeVerdicts completes the VERDICT argument.
func completeVerdicts(_ *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	names := make([]cobra.Completion, len(audit.Verdicts))
	for i, v := range audit.Verdicts {
		names[i] = v.String()
	}
	return names, cobra.ShellCompDirectiveNoFileComp
}

// fileFilter keeps the files list prints.
type fileFilter struct {
	verdict audit.Verdict
	months  *period.Range // nil for every capture time
	roots   []string      // spellings of the root; nil for every root
}

func (f fileFilter) keep(j judged) bool {
	switch {
	case j.Verdict != f.verdict:
		return false
	case f.roots != nil && !slices.Contains(f.roots, j.root):
		return false
	case f.months != nil:
		return !j.File.Taken.IsZero() && f.months.Contains(period.MonthOf(j.File.Taken))
	default:
		return true
	}
}

func (a *app) list(ctx context.Context, verdict string, flags listFlags) error {
	filter, err := newFileFilter(verdict, flags)
	if err != nil {
		return err
	}
	res, err := a.judgeAll(ctx)
	if err != nil {
		return err
	}
	if filter.roots != nil && !slices.ContainsFunc(filter.roots, func(r string) bool { return slices.Contains(res.roots, r) }) {
		return fmt.Errorf("%s is not a registered root; gpaudit db info lists them", filter.roots[0])
	}
	n := 0
	for _, f := range res.files {
		if filter.keep(f) {
			a.out.Println(render.VerdictRole(f.Verdict).Render(render.Path(f.File.Path)))
			n++
		}
	}
	if a.env.StdoutTerm.IsTTY {
		a.out.Println(render.Muted.Render(render.Number(n) + " " + filter.verdict.String() + " " + plural(n, "file", "files")))
	}
	return nil
}

// newFileFilter parses the arguments of list.
func newFileFilter(verdict string, flags listFlags) (fileFilter, error) {
	v, err := audit.ParseVerdict(verdict)
	if err != nil {
		return fileFilter{}, err
	}
	f := fileFilter{verdict: v}
	if flags.period != "" {
		r, err := period.Parse(flags.period)
		if err != nil {
			return fileFilter{}, fmt.Errorf("--period: %w", err)
		}
		f.months = &r
	}
	if flags.root != "" {
		if f.roots, err = rootSpellings(flags.root); err != nil {
			return fileFilter{}, err
		}
	}
	return f, nil
}
