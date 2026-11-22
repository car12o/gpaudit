// Package media defines what the audit knows about a photo or video file and
// reads it from the file's embedded metadata with exiftool.
package media

import "time"

//go:generate go tool stringer -type=Kind -linecomment

// Kind says whether a file is a photo or a video. The zero value is invalid.
type Kind int

// Kinds of media file; String returns the trailing comment's text.
const (
	KindUnknown Kind = iota // unknown
	KindPhoto               // photo
	KindVideo               // video
)

// Metadata is what the audit compares between a local file and a Google Photos item.
type Metadata struct {
	Kind     Kind
	Taken    time.Time     // wall clock as read, in time.UTC with no zone meaning; zero when the file carries no capture time
	SubSec   string        // digits after the second, "" when absent
	Duration time.Duration // videos only
	Width    int
	Height   int
	Make     string
	Model    string
}

// File is a media file on disk with its metadata.
type File struct {
	Metadata

	Path    string
	Size    int64
	ModTime time.Time
}

// Reading is what a batch of paths turned out to be. A path in none of its
// fields is a file of a known type that is neither photo nor video.
type Reading struct {
	Media            map[string]Metadata // photos and videos, keyed by the path given
	Unidentified     []string            // paths with no MIME type, or missing from the output
	UnsupportedNames []string            // paths never read because the reader cannot be given their names
}
