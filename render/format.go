package render

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Path formats a file path for a list: quoted, with escapes, when it holds a
// control character, a character that changes the direction of writing, or
// bytes that are not valid UTF-8, so that each path stays on one line and
// reads in the order it is stored; as is otherwise.
func Path(p string) string {
	if !utf8.ValidString(p) || strings.ContainsFunc(p, unsafe) {
		return strconv.Quote(p)
	}
	return p
}

// Message formats text that may hold file names, such as an error, for a
// terminal: every control character but the line feed, every character that
// changes the direction of writing and every byte that is not valid UTF-8 is
// replaced by its Go escape, so that no name can move the cursor, restyle the
// output or reorder the text.
func Message(s string) string {
	return escape(s, func(r rune) bool { return r != '\n' && unsafe(r) })
}

// Inline formats a value that must stay on one line of a terminal, such as a
// title or a camera model read from a file: every control character, the
// line feed included, every character that changes the direction of writing
// and every byte that is not valid UTF-8 is replaced by its Go escape.
func Inline(s string) string {
	return escape(s, unsafe)
}

// escape replaces by its Go escape every character of s that replace holds
// for, and every byte that is not valid UTF-8.
func escape(s string, replace func(rune) bool) string {
	if utf8.ValidString(s) && !strings.ContainsFunc(s, replace) {
		return s
	}
	var b strings.Builder
	for len(s) > 0 {
		r, size := utf8.DecodeRuneInString(s)
		chunk := s[:size]
		s = s[size:]
		invalid := r == utf8.RuneError && size == 1
		if !invalid && !replace(r) {
			b.WriteString(chunk)
			continue
		}
		quoted := strconv.Quote(chunk)
		b.WriteString(quoted[1 : len(quoted)-1])
	}
	return b.String()
}

// unsafe reports whether r can change how a terminal shows the text around
// it: a control character, or one that changes the direction of writing.
func unsafe(r rune) bool {
	return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)
}

// digitGroup is how many digits stand between two thousands separators.
const digitGroup = 3

// Number formats n with thousands separators: 2246 is "2,246".
func Number(n int) string {
	s := strconv.Itoa(n)
	sign := ""
	if n < 0 {
		sign, s = "-", s[1:]
	}
	for i := len(s) - digitGroup; i > 0; i -= digitGroup {
		s = s[:i] + "," + s[i:]
	}
	return sign + s
}

// sizeUnits are the binary units Size steps through.
var sizeUnits = []string{"KiB", "MiB", "GiB", "TiB", "PiB", "EiB"}

// sizeStep is how many of one binary unit make the next.
const sizeStep = 1024

// sizeDecimals is the factor that keeps one decimal of a size.
const sizeDecimals = 10

// Size formats a byte count in binary units with one decimal: 1536 is "1.5 KiB".
func Size(bytes int64) string {
	if bytes < sizeStep && bytes > -sizeStep {
		return fmt.Sprintf("%d B", bytes)
	}
	v := float64(bytes) / sizeStep
	unit := 0
	// The value is compared as it will print, so that what would show as
	// 1024.0 of one unit moves on to the next.
	for math.Abs(math.Round(v*sizeDecimals)/sizeDecimals) >= sizeStep && unit < len(sizeUnits)-1 {
		v /= sizeStep
		unit++
	}
	return fmt.Sprintf("%.1f %s", v, sizeUnits[unit])
}
