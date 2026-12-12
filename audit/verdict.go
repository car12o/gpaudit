package audit

import (
	"fmt"
	"strings"

	"github.com/car12o/gpaudit/media"
)

//go:generate go tool stringer -type=Verdict,Reason,Outcome -linecomment

// Verdict is the audit's conclusion about one local file. The zero value is invalid.
type Verdict int

// Verdicts; String returns the trailing comment's text.
const (
	VerdictUnknown   Verdict = iota // unknown
	VerdictPresent                  // present
	VerdictShared                   // shared
	VerdictMissing                  // missing
	VerdictPending                  // pending
	VerdictAmbiguous                // ambiguous
	VerdictUndated                  // undated
)

// Verdicts lists every valid verdict, in the order reports show them.
var Verdicts = []Verdict{VerdictPresent, VerdictShared, VerdictMissing, VerdictPending, VerdictAmbiguous, VerdictUndated}

// ParseVerdict returns the verdict whose String is s.
func ParseVerdict(s string) (Verdict, error) {
	for _, v := range Verdicts {
		if v.String() == s {
			return v, nil
		}
	}
	return VerdictUnknown, fmt.Errorf("%q is not a verdict: use %s", s, VerdictNames())
}

// VerdictNames returns the names of Verdicts as a phrase, in their order:
// "present, shared, missing, pending, ambiguous or undated".
func VerdictNames() string {
	names := make([]string, len(Verdicts))
	for i, v := range Verdicts {
		names[i] = v.String()
	}
	last := len(names) - 1
	return strings.Join(names[:last], ", ") + " or " + names[last]
}

// Reason names the rule that decided a verdict, one value per rule. The zero
// value is invalid.
type Reason int

// Reasons; String returns the trailing comment's text.
const (
	ReasonUnknown            Reason = iota // unknown
	ReasonMatched                          // an imported item matches it
	ReasonNamedInGroup                     // other files match the same imported items, and its name tells it apart
	ReasonAddedByOthers                    // someone else added every imported item that is a confirmed match for it
	ReasonNamedAddedByOthers               // other files match the same imported items, its name tells it apart, and someone else added every item that is a confirmed match for it
	ReasonUnconfirmed                      // an imported item matches it, but neither sub-seconds nor the item's title confirm the match
	ReasonUnnamedInGroup                   // other files match the same imported items, and its name does not tell it apart
	ReasonTitleCandidate                   // an imported item with its name has no capture time from media, and its sidecar time is within 14 hours of the file's
	ReasonUndatedTitle                     // it has no capture time, and an imported item has its name
	ReasonUndated                          // it has no capture time
	ReasonNotFound                         // no imported item matches it, and its month is covered
	ReasonMonthNotCovered                  // no import covers its month
	ReasonNeighborNotCovered               // it lies within 24 hours of a month boundary, and no import covers the month across it
)

// Finding is the verdict for one local file with the evidence behind it.
type Finding struct {
	File    media.File
	Verdict Verdict
	Reason  Reason
	Remote  []RemoteItem // matches for VerdictPresent and VerdictShared, candidates for VerdictAmbiguous

	names []string // case-folded file names of File and its copies, which Judge compared titles with
}
