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

// fakeExiftool puts first on PATH an exiftool script that appends one line to
// the returned calls file per run and its standard input to the returned
// stdin file, prints out, and exits with status code.
func fakeExiftool(t *testing.T, out string, code int) (calls, stdin string) {
	t.Helper()
	dir := t.TempDir()
	calls = filepath.Join(dir, "calls")
	stdin = filepath.Join(dir, "stdin")
	script := fmt.Sprintf("#!/bin/sh\necho run >> '%s'\ncat >> '%s'\nprintf '%%s' '%s'\necho 'Error: oops' >&2\nexit %d\n", calls, stdin, out, code)
	const executable = 0o700
	require.NoError(t, os.WriteFile(filepath.Join(dir, "exiftool"), []byte(script), executable))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return calls, stdin
}

func runs(t *testing.T, calls string) int {
	t.Helper()
	b, err := os.ReadFile(filepath.Clean(calls))
	require.NoError(t, err)
	return strings.Count(string(b), "run\n")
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
			got, err := media.Exiftool{}.Read(t.Context(), []string{"/x/a.jpg"})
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
	got, err := media.Exiftool{}.Read(t.Context(), paths)
	require.NoError(t, err)
	assert.Equal(t, 3, runs(t, calls))
	assert.Equal(t, paths, got.Unidentified)
}

func TestExiftool_Read_passesPathsOnStdin(t *testing.T) {
	_, stdin := fakeExiftool(t, "[]", 0)
	plain, broken, unsupported := "/x/a $@.jpg", "/x/line\nbreak.jpg", "/x/line\nbreak@2x.jpg"

	got, err := media.Exiftool{}.Read(t.Context(), []string{plain, broken, unsupported})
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

	got, err := media.Exiftool{}.Read(t.Context(), paths)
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
			_, err := media.Exiftool{}.Read(tt.ctx, tt.paths)
			require.ErrorContains(t, err, tt.wantErr)
			assert.NoFileExists(t, calls)
		})
	}
}
