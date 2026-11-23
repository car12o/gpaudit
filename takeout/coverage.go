package takeout

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/car12o/gpaudit/period"
)

// coveragePrefix starts the name of an album whose export covers the range
// that follows it, such as gpaudit-2023-10.
const coveragePrefix = "gpaudit-"

// errNoCoverage reports an export whose covered months are not known.
var errNoCoverage = errors.New("the export names no months it covers: it has no album named " +
	coveragePrefix + "<range>; name them with --covers")

// Coverage returns the months the export covers: covers when it is not
// empty, with the ranges of the export's gpaudit-<range> albums that it
// ignores, which are those no range of covers contains, and otherwise the
// ranges of those albums. It fails when neither yields a range, and when an
// album's name does not parse while covers is empty.
func (e Export) Coverage(covers []period.Range) (covered, ignored []period.Range, err error) {
	albums, err := e.albumRanges()
	if len(covers) > 0 {
		return covers, outside(albums, covers), nil
	}
	if err != nil {
		return nil, nil, err
	}
	if len(albums) == 0 {
		return nil, nil, errNoCoverage
	}
	return albums, nil, nil
}

// outside returns the ranges that no range of covers contains.
func outside(ranges, covers []period.Range) []period.Range {
	var out []period.Range
	for _, r := range ranges {
		contained := slices.ContainsFunc(covers, func(c period.Range) bool { return c.Contains(r.From) && c.Contains(r.To) })
		if !contained {
			out = append(out, r)
		}
	}
	return out
}

// albumRanges returns the distinct ranges that the export's gpaudit-<range>
// albums name, in order. It also returns an error for each album whose name
// does not parse.
func (e Export) albumRanges() ([]period.Range, error) {
	var (
		ranges []period.Range
		errs   []error
	)
	for _, album := range e.Albums {
		spec, ok := strings.CutPrefix(album, coveragePrefix)
		if !ok {
			continue
		}
		r, err := period.Parse(spec)
		if err != nil {
			errs = append(errs, fmt.Errorf("album %s does not name a range: %w; rename it, or name the months with --covers", album, err))
			continue
		}
		ranges = append(ranges, r)
	}
	slices.SortFunc(ranges, func(a, b period.Range) int {
		return cmp.Or(a.From.Compare(b.From), a.To.Compare(b.To))
	})
	return slices.Compact(ranges), errors.Join(errs...)
}
