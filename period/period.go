// Package period names calendar months and inclusive ranges of them, the
// unit in which Takeout exports are made and the audit tracks coverage.
package period

import (
	"cmp"
	"fmt"
	"regexp"
	"strconv"
	"time"
)

// Month is a calendar month.
type Month struct {
	Year  int
	Month time.Month
}

// MonthOf returns the calendar month of t's wall clock.
func MonthOf(t time.Time) Month {
	return Month{Year: t.Year(), Month: t.Month()}
}

// ParseMonth reads a month written as "2023-10".
func ParseMonth(s string) (Month, error) {
	m := monthForm.FindStringSubmatch(s)
	if m == nil {
		return Month{}, fmt.Errorf("%q is not a month: use YYYY-MM", s)
	}
	return month(s, m[1], m[2])
}

// String returns the month as "2023-10".
func (m Month) String() string {
	return fmt.Sprintf("%04d-%02d", m.Year, int(m.Month))
}

// Compare returns -1, 0 or +1 as m is before, equal to or after o.
func (m Month) Compare(o Month) int {
	return cmp.Or(cmp.Compare(m.Year, o.Year), cmp.Compare(m.Month, o.Month))
}

// Range is an inclusive span of calendar months.
type Range struct{ From, To Month }

var (
	yearForm  = regexp.MustCompile(`^(\d{4})$`)
	monthForm = regexp.MustCompile(`^(\d{4})-(\d{2})$`)
	spanForm  = regexp.MustCompile(`^(\d{4})-(\d{2})\.\.(\d{4})-(\d{2})$`)
)

// Parse reads "2023", "2023-10" or "2023-10..2023-12". A span must not end
// before it starts.
func Parse(s string) (Range, error) {
	if m := yearForm.FindStringSubmatch(s); m != nil {
		year, err := strconv.Atoi(m[1])
		if err != nil {
			return Range{}, fmt.Errorf("%q is not a range: %w", s, err)
		}
		return Range{From: Month{Year: year, Month: time.January}, To: Month{Year: year, Month: time.December}}, nil
	}
	if m := monthForm.FindStringSubmatch(s); m != nil {
		only, err := month(s, m[1], m[2])
		if err != nil {
			return Range{}, err
		}
		return Range{From: only, To: only}, nil
	}
	m := spanForm.FindStringSubmatch(s)
	if m == nil {
		return Range{}, fmt.Errorf("%q is not a range: use YYYY, YYYY-MM or YYYY-MM..YYYY-MM", s)
	}
	from, err := month(s, m[1], m[2])
	if err != nil {
		return Range{}, err
	}
	to, err := month(s, m[3], m[4])
	if err != nil {
		return Range{}, err
	}
	if to.Compare(from) < 0 {
		return Range{}, fmt.Errorf("%q is not a range: it ends before it starts", s)
	}
	return Range{From: from, To: to}, nil
}

// month builds the month of the digit strings year and mon, read from s.
func month(s, year, mon string) (Month, error) {
	y, err := strconv.Atoi(year)
	if err != nil {
		return Month{}, fmt.Errorf("%q: %w", s, err)
	}
	m, err := strconv.Atoi(mon)
	if err != nil {
		return Month{}, fmt.Errorf("%q: %w", s, err)
	}
	if m < int(time.January) || m > int(time.December) {
		return Month{}, fmt.Errorf("%q: month %s is not between 01 and 12", s, mon)
	}
	return Month{Year: y, Month: time.Month(m)}, nil
}

// String returns the shortest form that Parse reads back as r.
func (r Range) String() string {
	switch {
	case r.From == r.To:
		return r.From.String()
	case r.From.Year == r.To.Year && r.From.Month == time.January && r.To.Month == time.December:
		return fmt.Sprintf("%04d", r.From.Year)
	default:
		return r.From.String() + ".." + r.To.String()
	}
}

// Contains reports whether m lies within r.
func (r Range) Contains(m Month) bool {
	return r.From.Compare(m) <= 0 && m.Compare(r.To) <= 0
}
