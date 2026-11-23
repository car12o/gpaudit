package audit

import (
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/car12o/gpaudit/media"
)

// The tolerances of the match rule.
const (
	// DurationTolerance is how far apart the durations of two copies of a
	// video may be: Google's re-encoding changes a duration by up to 0.07 s.
	DurationTolerance = 100 * time.Millisecond
	// AspectTolerance is how far apart, as a fraction, the aspect ratios of
	// two copies of a photo may be once a resize has rounded their sides.
	AspectTolerance = 0.01
	// CandidateWindow is how far a sidecar's UTC capture time may lie from a
	// local wall-clock capture time for its item to be a candidate: it spans
	// every UTC offset.
	CandidateWindow = 14 * time.Hour
	// BoundaryWindow is how close to a month boundary a capture time lies
	// when Google Photos may show the item in the neighboring month.
	BoundaryWindow = 24 * time.Hour
)

// Outcome is the result of one check of the match rule. The zero value is invalid.
type Outcome int

// Outcomes; String returns the trailing comment's text.
const (
	OutcomeUnknown Outcome = iota // unknown
	Passed                        // passed
	Failed                        // failed
	Skipped                       // skipped
)

// Comparison holds the outcome of each check of the match rule for one pair.
// A check is skipped when a side lacks the value it compares, or when it does
// not apply to the pair's kind.
type Comparison struct {
	Kind     Outcome // same kind; skipped when the imported item has no readable media
	Taken    Outcome // equal capture times
	SubSec   Outcome // equal sub-seconds
	Duration Outcome // video durations at most DurationTolerance apart
	Camera   Outcome // equal photo make and model
	Aspect   Outcome // photo aspect ratios at most AspectTolerance apart, orientation-free
	Title    Outcome // the item's title equals a local file name, case-insensitively
}

// Compare checks remote against the file of f with the rule Judge used: the
// title check passes when the item is titled with the name of the file or of
// one of its copies. f must be a finding that [Judge] returned.
func (f Finding) Compare(remote RemoteItem) Comparison {
	return compare(f.File.Metadata, f.names, remote)
}

// compare checks remote against a local item with the metadata m whose
// copies have the case-folded file names names.
func compare(m media.Metadata, names []string, remote RemoteItem) Comparison {
	c := Comparison{
		Kind:     Skipped,
		Taken:    both(!m.Taken.IsZero(), !remote.Taken.IsZero(), m.Taken.Equal(remote.Taken)),
		SubSec:   both(m.SubSec != "", remote.SubSec != "", m.SubSec == remote.SubSec),
		Duration: Skipped,
		Camera:   Skipped,
		Aspect:   Skipped,
		Title:    outcome(slices.Contains(names, strings.ToLower(remote.Title))),
	}
	if remote.Kind == media.KindUnknown {
		return c
	}
	c.Kind = outcome(m.Kind == remote.Kind)
	switch {
	case m.Kind != remote.Kind:
	case m.Kind == media.KindVideo:
		c.Duration = both(m.Duration > 0, remote.Duration > 0, (m.Duration-remote.Duration).Abs() <= DurationTolerance)
	case m.Kind == media.KindPhoto:
		c.Camera = camera(m, remote.Metadata)
		c.Aspect = both(m.Width > 0 && m.Height > 0, remote.Width > 0 && remote.Height > 0, sameAspect(m, remote.Metadata))
	}
	return c
}

// keyMatch reports whether the pair is a key match: same kind, equal capture
// times, sub-seconds equal when both have one, and the checks of its kind
// passed, or skipped where a photo side lacks the value.
func (c Comparison) keyMatch(kind media.Kind) bool {
	if c.Kind != Passed || c.Taken != Passed || c.SubSec == Failed {
		return false
	}
	if kind == media.KindVideo {
		return c.Duration == Passed
	}
	return c.Camera != Failed && c.Aspect != Failed
}

// confirmed reports whether a key match is confirmed: a video, a photo with
// a sub-second on both sides, or an item titled with a local file name.
func (c Comparison) confirmed(kind media.Kind) bool {
	return kind == media.KindVideo || c.SubSec == Passed || c.Title == Passed
}

// camera compares make and model, each only when both sides have it.
func camera(a, b media.Metadata) Outcome {
	makes := both(a.Make != "", b.Make != "", a.Make == b.Make)
	models := both(a.Model != "", b.Model != "", a.Model == b.Model)
	switch {
	case makes == Failed || models == Failed:
		return Failed
	case makes == Passed || models == Passed:
		return Passed
	default:
		return Skipped
	}
}

// sameAspect reports whether the aspect ratios of a and b, longer side over
// shorter, are at most AspectTolerance apart. Both must have dimensions.
func sameAspect(a, b media.Metadata) bool {
	ra, rb := aspect(a), aspect(b)
	return max(ra, rb)-min(ra, rb) <= AspectTolerance*max(ra, rb)
}

func aspect(m media.Metadata) float64 {
	long, short := max(m.Width, m.Height), min(m.Width, m.Height)
	return float64(long) / float64(short)
}

// both returns Skipped unless a and b both hold, and otherwise whether equal holds.
func both(a, b, equal bool) Outcome {
	if !a || !b {
		return Skipped
	}
	return outcome(equal)
}

func outcome(passed bool) Outcome {
	if passed {
		return Passed
	}
	return Failed
}

// foldName returns the case-folded file name of path, as titles are compared.
func foldName(path string) string {
	return strings.ToLower(filepath.Base(path))
}
