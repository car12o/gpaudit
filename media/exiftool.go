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
	"strconv"
	"strings"
	"time"
)

// Exiftool reads metadata by running the exiftool binary found on PATH. The
// zero value is ready to use. It is not safe for concurrent use.
type Exiftool struct {
	checked bool // the binary on PATH was found recent enough
}

// batchSize is the number of paths one exiftool process reads.
const batchSize = 200

// batchTimeout is how long one exiftool process may run. It is far above what
// a batch needs, so only a process that would never finish reaches it.
const batchTimeout = 15 * time.Minute

// minVersion is the oldest ExifTool that Read runs. Earlier releases execute
// a file name that ends in "|" as a command (CVE-2022-23935).
const minVersion = 12.38

// exitPartial is the status exiftool exits with when it could not read some
// files of a batch; it still prints the others.
const exitPartial = 1

// Every command line starts with -config "", which exiftool honors only in
// first place: it keeps the user's .ExifTool_config, which can change the
// output and run code, from being loaded.
var (
	versionArgs = []string{"-config", "", "-ver"}

	// readArgs ends with "-@ -", which makes exiftool read the paths from
	// standard input, so that no path is part of the command it runs.
	readArgs = []string{
		"-config", "",
		"-json", "-n", "-api", "largefilesupport=1",
		"-MIMEType", "-DateTimeOriginal", "-CreateDate", "-SubSecTimeOriginal",
		"-Duration", "-ImageWidth", "-ImageHeight", "-Make", "-Model",
		"-@", "-",
	}
)

// Read classifies paths and returns the metadata of the photos and videos among them.
//
// Every path must be absolute, so that none can be read as an option. Read
// runs one exiftool process per 200 paths, given on its standard input; a
// process that exits with status 1 because some files could not be read still
// succeeds when its output parses, and one that runs for more than 15 minutes
// fails. A path whose name contains a line break together with "$" or "@"
// cannot be given to exiftool: Read returns it in [Reading.UnsupportedNames]
// without reading it.
//
// Before its first batch, Read checks that the exiftool on PATH is version
// 12.38 or later and fails when it is older.
func (e *Exiftool) Read(ctx context.Context, paths []string) (Reading, error) {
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
	if len(readable) == 0 {
		return r, nil
	}
	if err := e.requireVersion(ctx); err != nil {
		return Reading{}, err
	}
	for batch := range slices.Chunk(readable, batchSize) {
		out, err := readBatch(ctx, batch, batchTimeout)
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

// requireVersion checks that the exiftool on PATH is at least minVersion. A
// version that passes is not checked again.
func (e *Exiftool) requireVersion(ctx context.Context) error {
	if e.checked {
		return nil
	}
	out, err := output(ctx, exec.CommandContext(ctx, "exiftool", versionArgs...), "")
	if err != nil {
		return err
	}
	text := strings.TrimSpace(string(out))
	version, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return fmt.Errorf("exiftool -ver printed %q, which is not a version number", text)
	}
	if version < minVersion {
		return fmt.Errorf("exiftool %s is too old: gpaudit needs %.2f or later (https://exiftool.org)", text, minVersion)
	}
	e.checked = true
	return nil
}

// readBatch returns the standard output of one exiftool process over paths,
// which must be absolute and [passable]. The process may run for limit.
func readBatch(ctx context.Context, paths []string, limit time.Duration) ([]byte, error) {
	batch, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	out, err := output(batch, exec.CommandContext(batch, "exiftool", readArgs...), argFile(paths))
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok && exitErr.ExitCode() == exitPartial {
		return out, nil
	}
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		return nil, fmt.Errorf("exiftool did not finish the %d files from %s to %s within %s",
			len(paths), paths[0], paths[len(paths)-1], limit)
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

// output runs cmd, an exiftool command that ctx ends, with stdin as its
// standard input. It returns the command's standard output, also when the
// command exits with a non-zero status.
func output(ctx context.Context, cmd *exec.Cmd, stdin string) ([]byte, error) {
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case errors.Is(err, exec.ErrNotFound):
		return nil, fmt.Errorf("exiftool is not installed or not in PATH (https://exiftool.org): %w", err)
	case err != nil:
		return stdout.Bytes(), fmt.Errorf("exiftool: %w%s", err, firstLine(stderr.String()))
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
