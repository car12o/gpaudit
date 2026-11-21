package render

import (
	"fmt"
	"io"
	"strings"

	"charm.land/lipgloss/v2"
)

// Progress rewrites one line of a terminal to show how far a task has come.
// It moves the cursor with a carriage return and blanks old text with spaces,
// so it needs no escape sequences.
type Progress struct {
	w     io.Writer // nil when the output is not a terminal
	label string
	width int // visible width of the line last written
}

// NewProgress returns a Progress labeled label that writes to w. When t is
// not a terminal, the Progress writes nothing.
func NewProgress(w io.Writer, t Terminal, label string) *Progress {
	p := &Progress{label: label}
	if t.IsTTY {
		p.w = w
	}
	return p
}

// Update shows that done of total items are finished.
func (p *Progress) Update(done, total int) {
	p.show(fmt.Sprintf("%s %s/%s", p.label, Number(done), Number(total)))
}

// Clear blanks the line and leaves the cursor at its start.
func (p *Progress) Clear() {
	if p.width == 0 {
		return
	}
	p.show("")
	p.write("\r")
}

func (p *Progress) show(line string) {
	width := lipgloss.Width(line)
	p.write("\r" + line + strings.Repeat(" ", max(p.width-width, 0)))
	p.width = width
}

func (p *Progress) write(s string) {
	if p.w == nil {
		return
	}
	_, _ = io.WriteString(p.w, s) // a lost progress update is not worth failing the command for
}
