package media

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// entry is one object of exiftool's JSON output. Each tag is kept as its raw
// JSON value, because exiftool prints any value that looks like a number or a
// boolean unquoted.
type entry struct {
	SourceFile         string         `json:"SourceFile"`
	MIMEType           jsontext.Value `json:"MIMEType"`
	DateTimeOriginal   jsontext.Value `json:"DateTimeOriginal"`
	CreateDate         jsontext.Value `json:"CreateDate"`
	SubSecTimeOriginal jsontext.Value `json:"SubSecTimeOriginal"`
	Duration           jsontext.Value `json:"Duration"`
	ImageWidth         jsontext.Value `json:"ImageWidth"`
	ImageHeight        jsontext.Value `json:"ImageHeight"`
	Make               jsontext.Value `json:"Make"`
	Model              jsontext.Value `json:"Model"`
}

// dateLayout is exiftool's date format without the fractional second and zone
// suffix it may carry.
const dateLayout = "2006:01:02 15:04:05"

// decode sorts exiftool's JSON output for paths into a Reading. Empty output
// means exiftool found none of the paths.
func decode(out []byte, paths []string) (Reading, error) {
	var entries []entry
	if len(bytes.TrimSpace(out)) > 0 {
		err := json.Unmarshal(out, &entries, jsontext.AllowInvalidUTF8(true), jsontext.AllowDuplicateNames(true))
		if err != nil {
			return Reading{}, fmt.Errorf("decode exiftool output: %w", err)
		}
	}
	byPath := make(map[string]entry, len(entries))
	for _, e := range entries {
		byPath[e.SourceFile] = e
	}
	r := Reading{Media: make(map[string]Metadata, len(entries))}
	for _, p := range paths {
		e := byPath[p] // a path missing from the output has no MIME type either
		mime := text(e.MIMEType)
		if mime == "" {
			r.Unidentified = append(r.Unidentified, p)
			continue
		}
		if kind := kindOf(mime); kind != KindUnknown {
			r.Media[p] = e.metadata(kind)
		}
	}
	return r, nil
}

// kindOf maps a MIME type to a Kind; any type that is neither image nor video
// is KindUnknown.
func kindOf(mime string) Kind {
	switch {
	case strings.HasPrefix(mime, "image/"):
		return KindPhoto
	case strings.HasPrefix(mime, "video/"):
		return KindVideo
	default:
		return KindUnknown
	}
}

func (e entry) metadata(kind Kind) Metadata {
	taken, fromOriginal := e.taken(kind)
	m := Metadata{
		Kind:   kind,
		Taken:  taken,
		Width:  integer(text(e.ImageWidth)),
		Height: integer(text(e.ImageHeight)),
		Make:   text(e.Make),
		Model:  text(e.Model),
	}
	if kind == KindVideo {
		m.Duration = duration(text(e.Duration))
	}
	if fromOriginal {
		m.SubSec = digits(text(e.SubSecTimeOriginal))
	}
	return m
}

// taken returns the capture time and whether it came from DateTimeOriginal.
// Photos prefer DateTimeOriginal and videos CreateDate, because CreateDate is
// the video tag that survives Google Photos' re-encoding.
func (e entry) taken(kind Kind) (time.Time, bool) {
	original := date(text(e.DateTimeOriginal))
	created := date(text(e.CreateDate))
	switch {
	case kind == KindVideo && !created.IsZero():
		return created, false
	case !original.IsZero():
		return original, true
	default:
		return created, false
	}
}

// text returns a raw JSON value as exiftool printed it: a string unquoted, a
// number or boolean as its literal, anything else as "".
func text(v jsontext.Value) string {
	switch v.Kind() {
	case jsontext.KindString:
		var s string
		if err := json.Unmarshal(v, &s, jsontext.AllowInvalidUTF8(true)); err != nil {
			return ""
		}
		return strings.TrimSpace(s)
	case jsontext.KindNumber, jsontext.KindTrue, jsontext.KindFalse:
		return strings.TrimSpace(string(v))
	case jsontext.KindInvalid, jsontext.KindNull,
		jsontext.KindBeginObject, jsontext.KindEndObject, jsontext.KindBeginArray, jsontext.KindEndArray:
		// An absent tag, null, an object or an array carries no value the audit reads.
	}
	return ""
}

// date parses the 19-character wall clock at the start of an exiftool date,
// dropping any fractional second or zone suffix. It returns the zero time for
// an absent, all-zero or malformed date.
func date(s string) time.Time {
	if len(s) < len(dateLayout) {
		return time.Time{}
	}
	t, err := time.ParseInLocation(dateLayout, s[:len(dateLayout)], time.UTC)
	if err != nil {
		return time.Time{}
	}
	return t
}

// maxSeconds is the longest duration, in seconds, that a time.Duration holds.
const maxSeconds = float64(math.MaxInt64 / int64(time.Second))

// duration parses a number of seconds. Anything else is zero, and so is a
// number that is negative, not finite, or too large for a time.Duration: a
// video whose header marks its duration as unknown carries one.
func duration(s string) time.Duration {
	sec, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(sec) || sec < 0 || sec > maxSeconds {
		return 0
	}
	return time.Duration(sec * float64(time.Second))
}

// integer parses a whole number; anything else is zero.
func integer(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// digits returns s when it is a non-empty run of decimal digits, else "".
func digits(s string) string {
	if s == "" || strings.ContainsFunc(s, func(r rune) bool { return r < '0' || r > '9' }) {
		return ""
	}
	return s
}
