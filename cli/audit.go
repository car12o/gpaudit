package cli

import (
	"context"
	"errors"

	"github.com/car12o/gpaudit/audit"
	"github.com/car12o/gpaudit/media"
	"github.com/car12o/gpaudit/period"
)

// judged is the finding about an indexed file and the root it was scanned under.
type judged struct {
	audit.Finding

	root string
}

// audited is every indexed photo and video judged against the recorded
// imports, with what it was judged from.
type audited struct {
	files   []judged // in path order
	covered []period.Range
	remote  []audit.RemoteItem
	sources map[int64]string // import id → source
	roots   []string         // registered roots, in path order
}

// judgeAll opens the database and judges every indexed photo and video.
func (a *app) judgeAll(ctx context.Context) (_ audited, err error) {
	db, _, err := a.openIndex(ctx)
	if err != nil {
		return audited{}, err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	local, err := db.LocalMedia(ctx)
	if err != nil {
		return audited{}, err
	}
	remote, err := db.RemoteItems(ctx)
	if err != nil {
		return audited{}, err
	}
	covered, err := db.Coverage(ctx)
	if err != nil {
		return audited{}, err
	}
	imports, err := db.Imports(ctx)
	if err != nil {
		return audited{}, err
	}
	roots, err := db.RootPaths(ctx)
	if err != nil {
		return audited{}, err
	}
	files := make([]media.File, len(local))
	for i, l := range local {
		files[i] = l.File
	}
	findings := audit.Judge(files, remote, covered)
	res := audited{files: make([]judged, len(local)), covered: covered, remote: remote, sources: make(map[int64]string), roots: roots}
	for _, imp := range imports {
		res.sources[imp.ID] = imp.Source
	}
	for i, f := range findings {
		res.files[i] = judged{Finding: f, root: local[i].Root}
	}
	return res, nil
}

// tally counts files by verdict.
type tally map[audit.Verdict]int

// total returns how many files t counts.
func (t tally) total() int {
	n := 0
	for _, c := range t {
		n += c
	}
	return n
}
