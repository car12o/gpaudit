package render

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Path formats a file path for a list: quoted, with escapes, when it holds
// a control character or is not valid UTF-8, so that each path stays on one
// line; as is otherwise.
func Path(p string) string {
	if !utf8.ValidString(p) || strings.ContainsFunc(p, unicode.IsControl) {
		return strconv.Quote(p)
	}
	return p
}

// Number formats n with thousands separators: 2246 is "2,246".
func Number(n int) string {
	s := strconv.Itoa(n)
	sign := ""
	if n < 0 {
		sign, s = "-", s[1:]
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return sign + s
}

// sizeUnits are the binary units Size steps through.
var sizeUnits = []string{"KiB", "MiB", "GiB", "TiB", "PiB", "EiB"}

// Size formats a byte count in binary units with one decimal: 1536 is "1.5 KiB".
func Size(bytes int64) string {
	if bytes < 1024 && bytes > -1024 {
		return fmt.Sprintf("%d B", bytes)
	}
	v := float64(bytes) / 1024
	unit := 0
	for (v >= 1024 || v <= -1024) && unit < len(sizeUnits)-1 {
		v /= 1024
		unit++
	}
	return fmt.Sprintf("%.1f %s", v, sizeUnits[unit])
}
