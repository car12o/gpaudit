package takeout

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Sidecar is what a JSON sidecar says about its item.
type Sidecar struct {
	Path     string    // absolute path of the sidecar file
	Title    string    // the item's original file name
	URL      string    // the item's Google Photos link
	TakenUTC time.Time // photoTakenTime; zero when absent
	Origin   string    // the name of the one member of googlePhotosOrigin, such as "webUpload"; "" otherwise
}

// sidecarJSON is the part of a sidecar that gpaudit reads.
type sidecarJSON struct {
	Title          string `json:"title"`
	URL            string `json:"url"`
	PhotoTakenTime struct {
		Timestamp string `json:"timestamp"`
	} `json:"photoTakenTime"`
	GooglePhotosOrigin map[string]jsontext.Value `json:"googlePhotosOrigin"`
}

// maxSidecar is the largest file read as a sidecar; real ones hold about 1 KiB.
const maxSidecar = 1 << 20

// errUndecodable reports a file that was read but is not a sidecar.
var errUndecodable = errors.New("not a sidecar")

// readSidecar decodes the sidecar at path. It fails with errUndecodable for
// a file that is not a JSON object with a title, or whose capture time is not
// a number of seconds, and with another error when the file cannot be read.
func readSidecar(path string) (Sidecar, error) {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return Sidecar{}, err
	}
	b, err := io.ReadAll(io.LimitReader(f, maxSidecar+1))
	if err := errors.Join(err, f.Close()); err != nil {
		return Sidecar{}, err
	}
	if len(b) > maxSidecar {
		return Sidecar{}, fmt.Errorf("%w: larger than %d bytes", errUndecodable, maxSidecar)
	}
	var in sidecarJSON
	if err := json.Unmarshal(b, &in); err != nil {
		return Sidecar{}, fmt.Errorf("%w: %w", errUndecodable, err)
	}
	if in.Title == "" {
		return Sidecar{}, fmt.Errorf("%w: no title", errUndecodable)
	}
	s := Sidecar{Path: path, Title: in.Title, URL: in.URL}
	if ts := in.PhotoTakenTime.Timestamp; ts != "" {
		sec, err := strconv.ParseInt(ts, 10, 64)
		if err != nil {
			return Sidecar{}, fmt.Errorf("%w: photoTakenTime: %w", errUndecodable, err)
		}
		s.TakenUTC = time.Unix(sec, 0).UTC()
	}
	if len(in.GooglePhotosOrigin) == 1 {
		for name := range in.GooglePhotosOrigin {
			s.Origin = name
		}
	}
	return s, nil
}

// numberedSidecar matches X.ext.supplemental-metadata(N).json, the sidecar of X(N).ext.
var numberedSidecar = regexp.MustCompile(`^(.*)\.supplemental-metadata\((\d+)\)\.json$`)

// mediaName returns the name of the media file that the sidecar named name describes.
func mediaName(name string) string {
	if m := numberedSidecar.FindStringSubmatch(name); m != nil {
		ext := filepath.Ext(m[1])
		return strings.TrimSuffix(m[1], ext) + "(" + m[2] + ")" + ext
	}
	if media, ok := strings.CutSuffix(name, ".supplemental-metadata.json"); ok {
		return media
	}
	return strings.TrimSuffix(name, ".json")
}
