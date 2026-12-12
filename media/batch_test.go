package media

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stuckExiftool puts first on PATH an exiftool that never answers. The test
// that calls it cannot run in parallel.
func stuckExiftool(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	const executable = 0o700
	require.NoError(t, os.WriteFile(filepath.Join(dir, "exiftool"), []byte("#!/bin/sh\nexec sleep 60\n"), executable)) //nolint:gosec // G306: the fake exiftool must be executable
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestReadBatch_limit(t *testing.T) {
	stuckExiftool(t)
	paths := []string{"/x/a.jpg", "/x/b.jpg", "/x/c.jpg"}
	const limit = 50 * time.Millisecond

	t.Run("a batch that outlives its limit fails", func(t *testing.T) {
		_, err := readBatch(t.Context(), paths, limit)
		require.EqualError(t, err, "exiftool did not finish the 3 files from /x/a.jpg to /x/c.jpg within 50ms")
	})
	t.Run("a canceled run reports the cancellation", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err := readBatch(ctx, paths, limit)
		assert.ErrorIs(t, err, context.Canceled)
	})
}
