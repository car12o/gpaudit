package scan_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/car12o/gpaudit/scan"
)

func TestAdmit(t *testing.T) {
	t.Parallel()
	dir := tree(t,
		"x/Photos/a.jpg", "x/Photos2/a.jpg", "x/Photos/sub/a.jpg",
		"takeout/Takeout/Google Photos/album/a.jpg", "Takeout (1)/Takeout/Google Photos/a.jpg",
		"localized/Takeout/Google Foto/a.jpg",
		"other language/Takeout/archive_browser.html", "other language/Takeout/Fotos/a.jpg",
		"mine/Takeout/a.jpg",
	)
	path := func(rel string) string { return filepath.Join(dir, rel) }
	registered := []string{path("x/Photos")}
	tests := []struct {
		name    string
		root    string
		wantErr string
	}{
		{name: "a registered root is a rescan", root: "x/Photos"},
		{name: "a sibling sharing a name prefix", root: "x/Photos2"},
		{name: "inside a registered root", root: "x/Photos/sub", wantErr: path("x/Photos/sub") + " is inside the root " + path("x/Photos")},
		{name: "containing a registered root", root: "x", wantErr: path("x") + " contains the root " + path("x/Photos")},
		{name: "a Takeout export", root: "takeout/Takeout", wantErr: path("takeout/Takeout") + " is a Takeout export"},
		{name: "inside a Takeout export", root: "takeout/Takeout/Google Photos/album", wantErr: "is inside the Takeout export " + path("takeout/Takeout")},
		{name: "a numbered Takeout export", root: "Takeout (1)/Takeout/Google Photos", wantErr: "is inside the Takeout export " + path("Takeout (1)/Takeout")},
		{name: "an export in another language", root: "localized/Takeout/Google Foto", wantErr: "is inside the Takeout export " + path("localized/Takeout")},
		{name: "an export known by its index page", root: "other language/Takeout/Fotos", wantErr: "is inside the Takeout export " + path("other language/Takeout")},
		{name: "the folder holding Takeout exports", root: "takeout"},
		{name: "a folder that is only named Takeout", root: "mine/Takeout"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			root, err := scan.ResolveRoot(path(tt.root))
			require.NoError(t, err)
			err = scan.Admit(root, registered)
			if tt.wantErr == "" {
				assert.NoError(t, err)
				return
			}
			assert.ErrorContains(t, err, tt.wantErr)
		})
	}
}
