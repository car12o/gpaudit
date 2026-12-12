package render

import (
	"fmt"
	"math"
	"strings"

	"github.com/car12o/gpaudit/audit"
)

// verdictRoles is how each verdict looks.
var verdictRoles = map[audit.Verdict]Role{
	audit.VerdictPresent:   Good,
	audit.VerdictShared:    Note,
	audit.VerdictMissing:   Bad,
	audit.VerdictPending:   Info,
	audit.VerdictAmbiguous: Warn,
	audit.VerdictUndated:   Muted,
}

// VerdictRole returns how text about verdict v looks: present good, shared
// note, missing bad, ambiguous warn, pending info and undated muted.
func VerdictRole(v audit.Verdict) Role {
	return verdictRoles[v]
}

// VerdictCount formats n files of verdict v: styled for v when it is not zero.
func VerdictCount(v audit.Verdict, n int) string {
	if n == 0 {
		return Number(n)
	}
	return VerdictRole(v).Render(Number(n))
}

// barWidth is the length of the bar that stands for every item.
const barWidth = 30

// barCell is one cell of a share bar.
const barCell = "█"

// Bar renders the share n of total as a bar styled for role, barWidth cells
// long for the whole; a share that is not zero gets at least one cell.
func Bar(n, total int, role Role) string {
	if n <= 0 || total <= 0 {
		return ""
	}
	cells := max(1, int(math.Round(barWidth*float64(n)/float64(total))))
	return role.Render(strings.Repeat(barCell, cells))
}

// percent is the whole in a percentage.
const percent = 100

// Percent formats the share n of total as a percentage with one decimal: 61
// of 2720 is "2.2%".
func Percent(n, total int) string {
	if total <= 0 {
		return "0.0%"
	}
	return fmt.Sprintf("%.1f%%", percent*float64(n)/float64(total))
}
