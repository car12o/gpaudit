// Package render owns how gpaudit's output looks: color roles, tables,
// number and size formatting, the progress line, next-step hints and help.
//
// Every string this package styles carries full escape sequences; a [Printer]
// decides what reaches its writer.
package render

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
)

// Terminal describes the writer output goes to.
type Terminal struct {
	IsTTY   bool     // the writer is a terminal
	Environ []string // process environment: NO_COLOR, TERM, COLORTERM
}

// noColor reports whether NO_COLOR is set to a non-empty value, as
// https://no-color.org defines it.
func (t Terminal) noColor() bool {
	return slices.ContainsFunc(t.Environ, func(kv string) bool {
		v, ok := strings.CutPrefix(kv, "NO_COLOR=")
		return ok && v != ""
	})
}

// profile returns the color profile output to t gets. Unless t is a terminal
// and NO_COLOR is unset, it is NoTTY, which strips every escape sequence;
// colorprofile's own detection would keep bold and faint under NO_COLOR.
func profile(t Terminal) colorprofile.Profile {
	if !t.IsTTY || t.noColor() {
		return colorprofile.NoTTY
	}
	return colorprofile.Env(t.Environ)
}

// Printer writes to one output, keeping, downsampling or stripping escape
// sequences as that output allows. Its first write error is sticky: later
// writes do nothing and [Printer.Err] returns it.
type Printer struct {
	w   *colorprofile.Writer
	err error
}

// NewPrinter returns a Printer writing to w, which is described by t.
func NewPrinter(w io.Writer, t Terminal) *Printer {
	return &Printer{w: &colorprofile.Writer{Forward: w, Profile: profile(t)}}
}

// Write writes b, so that a Printer can be handed to code that takes an io.Writer.
func (p *Printer) Write(b []byte) (int, error) {
	if p.err != nil {
		return 0, p.err
	}
	n, err := p.w.Write(b)
	p.err = err
	return n, err
}

// Println writes its operands separated by spaces and ends the line.
func (p *Printer) Println(a ...any) {
	_, _ = fmt.Fprintln(p, a...) // the error is kept for Err
}

// Printf writes a formatted string.
func (p *Printer) Printf(format string, a ...any) {
	_, _ = fmt.Fprintf(p, format, a...) // the error is kept for Err
}

// Err returns the first write error, or nil.
func (p *Printer) Err() error {
	return p.err
}

// Role is what a piece of text means, which decides how it looks.
type Role int

// Roles of styled text.
const (
	Plain   Role = iota // no styling
	Good                // done, nothing left to do
	Bad                 // a failure
	Warn                // needs attention
	Info                // names and paths
	Note                // worth knowing, nothing to do
	Muted               // secondary detail
	Heading             // a section title
)

var roleStyles = map[Role]lipgloss.Style{
	Plain:   lipgloss.NewStyle(),
	Good:    lipgloss.NewStyle().Foreground(lipgloss.Green),
	Bad:     lipgloss.NewStyle().Foreground(lipgloss.Red).Bold(true),
	Warn:    lipgloss.NewStyle().Foreground(lipgloss.Yellow),
	Info:    lipgloss.NewStyle().Foreground(lipgloss.Cyan),
	Note:    lipgloss.NewStyle().Foreground(lipgloss.Magenta),
	Muted:   lipgloss.NewStyle().Faint(true),
	Heading: lipgloss.NewStyle().Bold(true),
}

// Render styles s for role r.
func (r Role) Render(s string) string {
	return roleStyles[r].Render(s)
}

// Hint renders a suggested next command.
func Hint(command string) string {
	return Muted.Render("next: " + command)
}
