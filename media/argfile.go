package media

import "strings"

// cstrEscaper escapes a path for a "#[CSTR]" argument-file line, which
// exiftool reads as a C string.
var cstrEscaper = strings.NewReplacer(`\`, `\\`, "\n", `\n`, "\r", `\r`)

// argFile returns paths as an exiftool argument file, one path per line.
// Every path must be absolute and [passable].
func argFile(paths []string) string {
	var b strings.Builder
	for _, p := range paths {
		b.WriteString(argLine(p))
	}
	return b.String()
}

// argLine returns path as one argument-file line.
func argLine(path string) string {
	if plain(path) {
		return path + "\n"
	}
	return "#[CSTR]" + cstrEscaper.Replace(path) + "\n"
}

// plain reports whether path survives a plain argument-file line, which
// exiftool splits at line feeds and strips of trailing line breaks. The
// leading white space it also strips, and the "#" that starts a comment, never
// start an absolute path.
func plain(path string) bool {
	return !strings.Contains(path, "\n") && !strings.HasSuffix(path, "\r")
}

// passable reports whether exiftool can be given path in an argument file,
// either on a plain line or on a "#[CSTR]" line. A "#[CSTR]" line carries
// line breaks, but exiftool keeps a backslash before each "$" and "@" in it.
func passable(path string) bool {
	return plain(path) || !strings.ContainsAny(path, "$@")
}
