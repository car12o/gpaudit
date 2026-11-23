package scan

import (
	"errors"
	"io/fs"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/car12o/gpaudit/index"
)

// listed is a directory entry of a regular file whose Info fails with err, as
// the entry of a file does once the file is no longer what the listing saw.
type listed struct {
	fs.DirEntry

	err error
}

func (listed) Type() fs.FileMode            { return 0 }
func (l listed) Info() (fs.FileInfo, error) { return nil, l.err }

func TestWalked_add(t *testing.T) {
	t.Parallel()
	t.Run("a file deleted since its directory was listed is skipped", func(t *testing.T) {
		t.Parallel()
		w := walked{files: make(map[string]index.Stat)}
		gone := &fs.PathError{Op: "lstat", Path: "/r/gone.jpg", Err: fs.ErrNotExist}
		require.NoError(t, w.add("/r/gone.jpg", listed{err: gone}))
		assert.Empty(t, w.files)
	})
	t.Run("any other failure aborts the walk", func(t *testing.T) {
		t.Parallel()
		w := walked{files: make(map[string]index.Stat)}
		broken := errors.New("input/output error")
		assert.ErrorIs(t, w.add("/r/a.jpg", listed{err: broken}), broken)
	})
}
