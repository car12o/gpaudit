package media_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/car12o/gpaudit/media"
)

// These tests put a fake exiftool first on PATH with t.Setenv, so none of
// them runs in parallel.

// currentVersion is a version the fake exiftool reports that Read accepts.
const currentVersion = "13.55"

// fakeExiftool puts first on PATH an exiftool script that answers -ver with
// currentVersion and otherwise prints out and exits with status code. See
// [fakeExiftoolVersion] for the files it returns.
func fakeExiftool(t *testing.T, out string, code int) (calls, stdin string) {
	t.Helper()
	return fakeExiftoolVersion(t, currentVersion, out, code)
}

// fakeExiftoolVersion puts first on PATH an exiftool script. Asked for -ver,
// it appends "ver" to the returned calls file and prints version. Otherwise
// it appends "run" to the calls file and its standard input to the returned
// stdin file, prints out, and exits with status code.
func fakeExiftoolVersion(t *testing.T, version, out string, code int) (calls, stdin string) {
	t.Helper()
	dir := t.TempDir()
	calls = filepath.Join(dir, "calls")
	stdin = filepath.Join(dir, "stdin")
	script := fmt.Sprintf(`#!/bin/sh
for arg in "$@"; do
	if [ "$arg" = "-ver" ]; then
		echo ver >> '%[1]s'
		echo '%[2]s'
		exit 0
	fi
done
echo run >> '%[1]s'
cat >> '%[3]s'
printf '%%s' '%[4]s'
echo 'Error: oops' >&2
exit %[5]d
`, calls, version, stdin, out, code)
	const executable = 0o700
	require.NoError(t, os.WriteFile(filepath.Join(dir, "exiftool"), []byte(script), executable)) //nolint:gosec // G306: the fake exiftool must be executable
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return calls, stdin
}

// count returns how many times the fake exiftool logged call to the calls file.
func count(t *testing.T, calls, call string) int {
	t.Helper()
	b, err := os.ReadFile(filepath.Clean(calls))
	require.NoError(t, err)
	return strings.Count(string(b), call+"\n")
}

func TestExiftool_Read(t *testing.T) {
	const photo = `[{"SourceFile":"/x/a.jpg","MIMEType":"image/jpeg"}]`
	tests := []struct {
		name    string
		out     string
		code    int
		want    media.Reading
		wantErr string
	}{
		{name: "exit 0", out: photo, code: 0, want: media.Reading{Media: map[string]media.Metadata{"/x/a.jpg": {Kind: media.KindPhoto}}}},
		{name: "exit 1 with output", out: photo, code: 1, want: media.Reading{Media: map[string]media.Metadata{"/x/a.jpg": {Kind: media.KindPhoto}}}},
		{name: "exit 1 without output", out: "", code: 1, want: media.Reading{Media: map[string]media.Metadata{}, Unidentified: []string{"/x/a.jpg"}}},
		{name: "exit 2", out: photo, code: 2, wantErr: "exit status 2: Error: oops"},
		{name: "unparseable output", out: "[{", code: 0, wantErr: "decode exiftool output"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fakeExiftool(t, tt.out, tt.code)
			got, err := new(media.Exiftool).Read(t.Context(), []string{"/x/a.jpg"})
			if tt.wantErr != "" {
				assert.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestExiftool_Read_batches(t *testing.T) {
	calls, _ := fakeExiftool(t, "[]", 0)
	paths := make([]string, 450)
	for i := range paths {
		paths[i] = fmt.Sprintf("/x/%03d.jpg", i)
	}
	got, err := new(media.Exiftool).Read(t.Context(), paths)
	require.NoError(t, err)
	assert.Equal(t, 3, count(t, calls, "run"))
	assert.Equal(t, paths, got.Unidentified)
}

func TestExiftool_Read_version(t *testing.T) {
	t.Run("checked once", func(t *testing.T) {
		calls, _ := fakeExiftool(t, "[]", 0)
		reader := new(media.Exiftool)
		for range 2 {
			_, err := reader.Read(t.Context(), []string{"/x/a.jpg"})
			require.NoError(t, err)
		}
		assert.Equal(t, 1, count(t, calls, "ver"))
		assert.Equal(t, 2, count(t, calls, "run"))
	})
	refused := []struct {
		name    string
		version string
		wantErr string
	}{
		{name: "older than the minimum", version: "12.37", wantErr: "exiftool 12.37 is too old: gpaudit needs 12.38 or later"},
		{name: "not a number", version: "unknown", wantErr: `exiftool -ver printed "unknown", which is not a version number`},
	}
	for _, tt := range refused {
		t.Run(tt.name, func(t *testing.T) {
			calls, _ := fakeExiftoolVersion(t, tt.version, "[]", 0)
			reader := new(media.Exiftool)
			for range 2 {
				_, err := reader.Read(t.Context(), []string{"/x/a.jpg"})
				require.ErrorContains(t, err, tt.wantErr)
			}
			assert.Equal(t, 2, count(t, calls, "ver"), "a refused version is checked again")
			assert.Zero(t, count(t, calls, "run"))
		})
	}
	t.Run("the minimum is accepted", func(t *testing.T) {
		fakeExiftoolVersion(t, "12.38", "[]", 0)
		_, err := new(media.Exiftool).Read(t.Context(), []string{"/x/a.jpg"})
		assert.NoError(t, err)
	})
}

func TestExiftool_Read_passesPathsOnStdin(t *testing.T) {
	_, stdin := fakeExiftool(t, "[]", 0)
	plain, broken, unsupported := "/x/a $@.jpg", "/x/line\nbreak.jpg", "/x/line\nbreak@2x.jpg"

	got, err := new(media.Exiftool).Read(t.Context(), []string{plain, broken, unsupported})
	require.NoError(t, err)
	b, err := os.ReadFile(filepath.Clean(stdin))
	require.NoError(t, err)
	assert.Equal(t, "/x/a $@.jpg\n#[CSTR]/x/line\\nbreak.jpg\n", string(b))
	assert.Equal(t, media.Reading{
		Media:            map[string]media.Metadata{},
		Unidentified:     []string{plain, broken},
		UnsupportedNames: []string{unsupported},
	}, got)
}

func TestExiftool_Read_onlyUnsupportedNamesRunsNothing(t *testing.T) {
	calls, _ := fakeExiftool(t, "[]", 0)
	paths := []string{"/x/a$\n.jpg", "/x/b@\r"}

	got, err := new(media.Exiftool).Read(t.Context(), paths)
	require.NoError(t, err)
	assert.Equal(t, media.Reading{Media: map[string]media.Metadata{}, UnsupportedNames: paths}, got)
	assert.NoFileExists(t, calls)
}

func TestExiftool_Read_refusals(t *testing.T) {
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	tests := []struct {
		name     string
		ctx      context.Context
		noBinary bool
		paths    []string
		wantErr  string
	}{
		{name: "relative path", ctx: t.Context(), paths: []string{"/x/a.jpg", "-b.jpg"}, wantErr: `path "-b.jpg" is not absolute`},
		{name: "missing binary", ctx: t.Context(), noBinary: true, paths: []string{"/x/a.jpg"}, wantErr: "exiftool is not installed"},
		{name: "canceled", ctx: canceled, paths: []string{"/x/a.jpg"}, wantErr: context.Canceled.Error()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls, _ := fakeExiftool(t, "[]", 0)
			if tt.noBinary {
				t.Setenv("PATH", t.TempDir())
			}
			_, err := new(media.Exiftool).Read(tt.ctx, tt.paths)
			require.ErrorContains(t, err, tt.wantErr)
			assert.NoFileExists(t, calls)
		})
	}
}
