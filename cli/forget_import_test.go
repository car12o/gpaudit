package cli_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/car12o/gpaudit/audit"
)

// forgetSetup scans local files and imports two exports:
//
//	import 1, covering 2021-06..2021-07: a.jpg, b.jpg, c.jpg, s.jpg, and u.mp4 known only from its sidecar
//	import 2, covering 2021-06: b.jpg, and friend.jpg, a copy of s.jpg that someone else added
//
// a.jpg and c.jpg are present through import 1 alone, b.jpg through both,
// s.jpg through its own item in import 1 beside the copy in import 2, and
// the undated u.mp4 is ambiguous because import 1 holds an item of its name.
type forgetSetup struct {
	local, first, second string
}

func newForgetSetup(t *testing.T) forgetSetup {
	t.Helper()
	return forgetSetup{
		local: datedTree(t, map[string]string{
			"a.jpg": "2021-06-10T12:00:00",
			"b.jpg": "2021-06-11T12:00:00",
			"c.jpg": "2021-07-10T12:00:00",
			"s.jpg": "2021-06-12T12:00:00 subsec=5",
			"u.mp4": "x",
		}),
		first: takeoutTree(t,
			"a.jpg=2021-06-10T12:00:00", "a.jpg.json",
			"b.jpg=2021-06-11T12:00:00", "b.jpg.json",
			"c.jpg=2021-07-10T12:00:00", "c.jpg.json",
			"s.jpg=2021-06-12T12:00:00 subsec=5", "s.jpg.json",
			"u.mp4.json",
		),
		second: takeoutTree(t,
			"b.jpg=2021-06-11T12:00:00", "b.jpg.json",
			"friend.jpg=2021-06-12T12:00:00 subsec=5", "friend.jpg.json="+sidecarFrom("friend.jpg", "fromSharedAlbum"),
		),
	}
}

// run scans the local files into a new database and imports the given exports.
func (s forgetSetup) run(t *testing.T, exports ...[]string) *gpaudit {
	t.Helper()
	g := newGpaudit(t)
	_, _, err := g.run("scan", s.local)
	require.NoError(t, err)
	for _, args := range exports {
		_, _, err := g.run(append([]string{"import"}, args...)...)
		require.NoError(t, err)
	}
	return g
}

// verdicts returns what list prints for each verdict.
func verdicts(t *testing.T, g *gpaudit) map[string]string {
	t.Helper()
	got := make(map[string]string)
	for _, v := range audit.Verdicts {
		stdout, _, err := g.run("list", v.String())
		require.NoError(t, err)
		got[v.String()] = stdout
	}
	return got
}

func TestDBForgetImport(t *testing.T) {
	t.Parallel()
	s := newForgetSetup(t)
	both := func(t *testing.T) *gpaudit {
		t.Helper()
		return s.run(t, []string{s.first, "--covers", "2021-06..2021-07", "--incomplete"}, []string{s.second, "--covers", "2021-06"})
	}
	t.Run("as if the import had never been made", func(t *testing.T) {
		t.Parallel()
		g := both(t)
		before := verdicts(t, g)
		assert.Equal(t, s.local+"/a.jpg\n"+s.local+"/b.jpg\n"+s.local+"/c.jpg\n"+s.local+"/s.jpg\n", before["present"])
		assert.Equal(t, s.local+"/u.mp4\n", before["ambiguous"])

		stdout, _, err := g.run("db", "forget", "import", "1", "--yes")
		require.NoError(t, err)
		assert.Equal(t, "Forgot import 1 of "+s.first+"\nnext: gpaudit status\n", stdout)
		after := verdicts(t, g)
		assert.Equal(t, map[string]string{
			"present":   s.local + "/b.jpg\n", // import 2 still holds it
			"shared":    s.local + "/s.jpg\n", // import 2 holds only someone else's copy
			"missing":   s.local + "/a.jpg\n", // import 2 covers June
			"pending":   s.local + "/c.jpg\n", // no import covers July
			"ambiguous": "",
			"undated":   s.local + "/u.mp4\n", // its only candidate is gone
		}, after)

		never := s.run(t, []string{s.second, "--covers", "2021-06"})
		assert.Equal(t, verdicts(t, never), after)
		imports, items := g.imports()
		require.Len(t, imports, 1)
		assert.Equal(t, int64(2), imports[0].ID)
		assert.Len(t, items, 2)
	})
	t.Run("refuses without a terminal or --yes", func(t *testing.T) {
		t.Parallel()
		g := both(t)
		_, _, err := g.run("db", "forget", "import", "1")
		require.ErrorContains(t, err, "Forget import 1 of "+s.first+", covering 2021-06..2021-07, and its 5 items? "+
			"It cannot be rebuilt once its export is deleted. there is no terminal to ask on, so pass --yes to confirm")
		imports, _ := g.imports()
		assert.Len(t, imports, 2)
	})
	t.Run("an interactive no changes nothing", func(t *testing.T) {
		t.Parallel()
		g := both(t)
		g.stdin, g.terminal = "n\n", true
		stdout, stderr, err := g.run("db", "forget", "import", "2")
		require.NoError(t, err)
		assert.Equal(t, "Forget import 2 of "+s.second+", covering 2021-06, and its 2 items? It cannot be rebuilt once its export is deleted. [y/N] ", stderr)
		assert.Equal(t, "Nothing changed.\n", stdout)
		imports, _ := g.imports()
		assert.Len(t, imports, 2)
	})
	t.Run("an unknown or malformed id", func(t *testing.T) {
		t.Parallel()
		g := both(t)
		_, _, err := g.run("db", "forget", "import", "3", "--yes")
		require.EqualError(t, err, "import 3 is not recorded; gpaudit db info lists them")
		_, _, err = g.run("db", "forget", "import", "one", "--yes")
		require.EqualError(t, err, `"one" is not an import id; gpaudit db info lists them`)
	})
}
