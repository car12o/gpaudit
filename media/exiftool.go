package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// Exiftool reads metadata by running the exiftool binary found on PATH.
type Exiftool struct{}

// batchSize is the number of paths one exiftool process reads.
const batchSize = 200

// exitPartial is the status exiftool exits with when it could not read some
// files of a batch; it still prints the others.
const exitPartial = 1

// exiftoolArgs ends with "-@ -", which makes exiftool read the paths from
// standard input, so that no path is part of the command it runs.
var exiftoolArgs = []string{
	"-json", "-n", "-api", "largefilesupport=1",
	"-MIMEType", "-DateTimeOriginal", "-CreateDate", "-SubSecTimeOriginal",
	"-Duration", "-ImageWidth", "-ImageHeight", "-Make", "-Model",
	"-@", "-",
}

// Read classifies paths and returns the metadata of the photos and videos among them.
//
// Every path must be absolute, so that none can be read as an option. Read
// runs one exiftool process per 200 paths, given on its standard input; a
// process that exits with status 1 because some files could not be read still
// succeeds when its output parses. A path whose name contains a line break
// together with "$" or "@" cannot be given to exiftool: Read returns it in
// [Reading.UnsupportedNames] without reading it.
func (Exiftool) Read(ctx context.Context, paths []string) (Reading, error) {
	if i := slices.IndexFunc(paths, func(p string) bool { return !filepath.IsAbs(p) }); i >= 0 {
		return Reading{}, fmt.Errorf("exiftool: path %q is not absolute", paths[i])
	}
	r := Reading{Media: make(map[string]Metadata, len(paths))}
	var readable []string
	for _, p := range paths {
		if passable(p) {
			readable = append(readable, p)
		} else {
			r.UnsupportedNames = append(r.UnsupportedNames, p)
		}
	}
	for batch := range slices.Chunk(readable, batchSize) {
		out, err := run(ctx, batch)
		if err != nil {
			return Reading{}, err
		}
		part, err := decode(out, batch)
		if err != nil {
			return Reading{}, err
		}
		maps.Copy(r.Media, part.Media)
		r.Unidentified = append(r.Unidentified, part.Unidentified...)
	}
	return r, nil
}

// run returns the standard output of one exiftool process over paths, which
// must be absolute and [passable].
func run(ctx context.Context, paths []string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "exiftool", exiftoolArgs...)
	cmd.Stdin = strings.NewReader(argFile(paths))
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok && exitErr.ExitCode() == exitPartial {
		err = nil
	}
	switch {
	case errors.Is(err, exec.ErrNotFound):
		return nil, fmt.Errorf("exiftool is not installed or not in PATH (https://exiftool.org): %w", err)
	case err != nil:
		return nil, fmt.Errorf("exiftool: %w%s", err, firstLine(stderr.String()))
	}
	return stdout.Bytes(), nil
}

// firstLine returns ": " and the first non-empty line of s, or "" when there is none.
func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	if line == "" {
		return ""
	}
	return ": " + line
}
