// Package audit decides, for each indexed local photo and video, whether
// Google Photos holds it, from the items seen in Takeout imports and the
// months those imports cover.
package audit

import (
	"time"

	"github.com/car12o/gpaudit/media"
)

// RemoteItem is one Google Photos item seen in an import.
type RemoteItem struct {
	media.Metadata // zero when the item has no readable media file

	ImportID int64
	Title    string
	URL      string    // the item's Google Photos link; "" without a sidecar
	Origin   string    // member name of googlePhotosOrigin, such as "webUpload"; "" without a sidecar
	HasMedia bool      // the export holds a media file for the item, readable or not
	TakenUTC time.Time // from the sidecar; zero when there is none
	Size     int64     // of the media file; zero without one
}

// sharedOrigins are the members of googlePhotosOrigin that mark an item
// someone else added.
var sharedOrigins = map[string]bool{"fromSharedAlbum": true, "fromPartnerSharing": true}

// Shared reports whether someone else added the item: it came from a shared
// album or from partner sharing. An item of any other origin, or of none, is
// not shared.
func (r RemoteItem) Shared() bool {
	return sharedOrigins[r.Origin]
}
