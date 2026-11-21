package render

import (
	"strings"

	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"
)

// Align is how a table column lines up its cells.
type Align int

// Alignments of a table column.
const (
	Left Align = iota
	Right
)

var alignPositions = map[Align]lipgloss.Position{
	Left:  lipgloss.Left,
	Right: lipgloss.Right,
}

// Column is one column of a table.
type Column struct {
	Header string // "" in every column renders no header row
	Align  Align
}

// columnGap is the space between two columns.
const columnGap = 2

// Table renders rows under bold headers, without borders. Cells may be
// styled: widths count only what is visible.
func Table(cols []Column, rows [][]string) string {
	t := table.New().
		BorderTop(false).BorderBottom(false).BorderLeft(false).BorderRight(false).
		BorderHeader(false).BorderColumn(false).BorderRow(false).
		Rows(rows...).
		StyleFunc(func(row, col int) lipgloss.Style {
			s := lipgloss.NewStyle().Align(alignPositions[cols[col].Align])
			if col < len(cols)-1 {
				s = s.PaddingRight(columnGap)
			}
			if row == table.HeaderRow {
				s = s.Bold(true)
			}
			return s
		})
	headers := make([]string, len(cols))
	for i, c := range cols {
		headers[i] = c.Header
	}
	if strings.Join(headers, "") != "" {
		t = t.Headers(headers...)
	}
	return trimLines(t.Render())
}

// Count is one labeled number of a counts table.
type Count struct {
	Label string
	N     int
	Role  Role // how the number looks when it is not zero
}

// Counts renders groups of counts as one table, labels on the left and
// numbers right-aligned with thousands separators, with a blank line between
// groups.
func Counts(groups ...[]Count) string {
	var rows [][]string
	for i, g := range groups {
		if i > 0 {
			rows = append(rows, []string{"", ""})
		}
		for _, c := range g {
			n := Number(c.N)
			if c.N != 0 {
				n = c.Role.Render(n)
			}
			rows = append(rows, []string{c.Label, n})
		}
	}
	return Table([]Column{{Align: Left}, {Align: Right}}, rows)
}

// trimLines removes the trailing spaces the table pads its last column and
// blank rows with.
func trimLines(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	return strings.Join(lines, "\n")
}
