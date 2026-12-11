package audit_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/car12o/gpaudit/audit"
	"github.com/car12o/gpaudit/media"
	"github.com/car12o/gpaudit/period"
)

// at is the capture time of every file the helpers below build.
var at = time.Date(2023, 10, 6, 14, 49, 23, 0, time.UTC)

func photo(path string) media.File {
	return media.File{
		Path: path, Size: 100,
		Kind: media.KindPhoto, Taken: at, SubSec: "059", Width: 4032, Height: 3024, Make: "DJI", Model: "FC3582",
	}
}

func video(path string) media.File {
	return media.File{
		Path: path, Size: 100,
		Kind: media.KindVideo, Taken: at, Duration: 22288 * time.Millisecond, Width: 2720, Height: 1530,
	}
}

// stored returns the imported item titled title whose media file carries m.
func stored(title string, m media.Metadata) audit.RemoteItem {
	return audit.RemoteItem{
		Metadata: m, ImportID: 1, Title: title, URL: "https://photos.google.com/photo/" + title,
		Origin: "webUpload", HasMedia: true, TakenUTC: m.Taken.Add(-4 * time.Hour), Size: 50,
	}
}

// sidecarOnly returns an imported item titled title known only from a
// sidecar that dates it at takenUTC.
func sidecarOnly(title string, takenUTC time.Time) audit.RemoteItem {
	return audit.RemoteItem{ImportID: 1, Title: title, URL: "https://photos.google.com/photo/" + title, TakenUTC: takenUTC}
}

// with returns v changed by change.
func with[T any](v T, change func(*T)) T {
	change(&v)
	return v
}

func covered(t *testing.T, specs ...string) []period.Range {
	t.Helper()
	var rs []period.Range
	for _, s := range specs {
		r, err := period.Parse(s)
		require.NoError(t, err)
		rs = append(rs, r)
	}
	return rs
}

// judged is the verdict and reason of a finding.
type judged struct {
	verdict audit.Verdict
	reason  audit.Reason
}

var (
	present     = judged{audit.VerdictPresent, audit.ReasonMatched}
	named       = judged{audit.VerdictPresent, audit.ReasonNamedInGroup}
	shared      = judged{audit.VerdictShared, audit.ReasonAddedByOthers}
	namedShared = judged{audit.VerdictShared, audit.ReasonNamedAddedByOthers}
	unconfirmed = judged{audit.VerdictAmbiguous, audit.ReasonUnconfirmed}
	unnamed     = judged{audit.VerdictAmbiguous, audit.ReasonUnnamedInGroup}
	candidate   = judged{audit.VerdictAmbiguous, audit.ReasonTitleCandidate}
	undatedName = judged{audit.VerdictAmbiguous, audit.ReasonUndatedTitle}
	undated     = judged{audit.VerdictUndated, audit.ReasonUndated}
	missing     = judged{audit.VerdictMissing, audit.ReasonNotFound}
	pending     = judged{audit.VerdictPending, audit.ReasonMonthNotCovered}
	neighbor    = judged{audit.VerdictPending, audit.ReasonNeighborNotCovered}
)

func TestJudge(t *testing.T) {
	t.Parallel()
	clip := video("/r/DJI_0499.MP4")
	shot := photo("/r/DJI_0500.JPG")
	noSubSec := func(f *media.File) { f.SubSec = "" }
	noSubSecItem := func(r *audit.RemoteItem) { r.SubSec = "" }
	from := func(origin string) func(*audit.RemoteItem) {
		return func(r *audit.RemoteItem) { r.Origin = origin }
	}
	tests := []struct {
		name    string
		local   []media.File
		remote  []audit.RemoteItem
		covered []string
		want    []judged
	}{
		// Key matches.
		{name: "a lone video match", local: []media.File{clip},
			remote: []audit.RemoteItem{stored("renamed.mp4", with(clip.Metadata, func(m *media.Metadata) { m.Duration -= 48 * time.Millisecond }))},
			want:   []judged{present}},
		{name: "a duration 100 ms longer", local: []media.File{clip},
			remote: []audit.RemoteItem{stored("x.mp4", with(clip.Metadata, func(m *media.Metadata) { m.Duration += 100 * time.Millisecond }))},
			want:   []judged{present}},
		{name: "a duration 100 ms shorter", local: []media.File{clip},
			remote: []audit.RemoteItem{stored("x.mp4", with(clip.Metadata, func(m *media.Metadata) { m.Duration -= 100 * time.Millisecond }))},
			want:   []judged{present}},
		{name: "a duration 101 ms longer", local: []media.File{clip}, covered: []string{"2023-10"},
			remote: []audit.RemoteItem{stored("x.mp4", with(clip.Metadata, func(m *media.Metadata) { m.Duration += 101 * time.Millisecond }))},
			want:   []judged{missing}},
		{name: "a duration missing on one side", local: []media.File{clip}, covered: []string{"2023-10"},
			remote: []audit.RemoteItem{stored("x.mp4", with(clip.Metadata, func(m *media.Metadata) { m.Duration = 0 }))},
			want:   []judged{missing}},
		{name: "another capture time", local: []media.File{clip}, covered: []string{"2023-10"},
			remote: []audit.RemoteItem{stored("x.mp4", with(clip.Metadata, func(m *media.Metadata) { m.Taken = m.Taken.Add(time.Second) }))},
			want:   []judged{missing}},
		{name: "another kind", local: []media.File{clip}, covered: []string{"2023-10"},
			remote: []audit.RemoteItem{stored("x.jpg", with(clip.Metadata, func(m *media.Metadata) { m.Kind = media.KindPhoto }))},
			want:   []judged{missing}},
		{name: "photos without a capture time never match",
			local:  []media.File{with(shot, func(f *media.File) { f.Taken = time.Time{} })},
			remote: []audit.RemoteItem{stored("other.jpg", with(shot.Metadata, func(m *media.Metadata) { m.Taken = time.Time{} }))},
			want:   []judged{undated}},

		// Photo checks.
		{name: "sub-seconds on both sides confirm a photo", local: []media.File{shot},
			remote: []audit.RemoteItem{stored("renamed.jpg", shot.Metadata)}, want: []judged{present}},
		{name: "a sub-second on one side only, confirmed by the title", local: []media.File{shot},
			remote: []audit.RemoteItem{with(stored("dji_0500.jpg", shot.Metadata), noSubSecItem)}, want: []judged{present}},
		{name: "a sub-second on one side only, unconfirmed", local: []media.File{shot},
			remote: []audit.RemoteItem{with(stored("renamed.jpg", shot.Metadata), noSubSecItem)}, want: []judged{unconfirmed}},
		{name: "no sub-second on either side, unconfirmed", local: []media.File{with(shot, noSubSec)},
			remote: []audit.RemoteItem{with(stored("renamed.jpg", shot.Metadata), noSubSecItem)}, want: []judged{unconfirmed}},
		{name: "different sub-seconds", local: []media.File{shot}, covered: []string{"2023-10"},
			remote: []audit.RemoteItem{stored("DJI_0500.JPG", with(shot.Metadata, func(m *media.Metadata) { m.SubSec = "060" }))},
			want:   []judged{missing}},
		{name: "a make mismatch", local: []media.File{shot}, covered: []string{"2023-10"},
			remote: []audit.RemoteItem{stored("DJI_0500.JPG", with(shot.Metadata, func(m *media.Metadata) { m.Make = "Canon" }))},
			want:   []judged{missing}},
		{name: "a model mismatch", local: []media.File{shot}, covered: []string{"2023-10"},
			remote: []audit.RemoteItem{stored("DJI_0500.JPG", with(shot.Metadata, func(m *media.Metadata) { m.Model = "FC7303" }))},
			want:   []judged{missing}},
		{name: "a camera missing on one side", local: []media.File{shot},
			remote: []audit.RemoteItem{stored("x.jpg", with(shot.Metadata, func(m *media.Metadata) { m.Make, m.Model = "", "" }))},
			want:   []judged{present}},
		{name: "a 16 MP resize keeps the aspect ratio", local: []media.File{with(shot, func(f *media.File) { f.Width, f.Height = 3024, 4032 })},
			remote: []audit.RemoteItem{stored("x.jpg", with(shot.Metadata, func(m *media.Metadata) { m.Width, m.Height = 3464, 4618 }))},
			want:   []judged{present}},
		{name: "a rotation keeps the aspect ratio", local: []media.File{shot},
			remote: []audit.RemoteItem{stored("x.jpg", with(shot.Metadata, func(m *media.Metadata) { m.Width, m.Height = 3024, 4032 }))},
			want:   []judged{present}},
		{name: "another aspect ratio", local: []media.File{shot}, covered: []string{"2023-10"},
			remote: []audit.RemoteItem{stored("DJI_0500.JPG", with(shot.Metadata, func(m *media.Metadata) { m.Width, m.Height = 3000, 3000 }))},
			want:   []judged{missing}},
		{name: "dimensions missing on one side", local: []media.File{shot},
			remote: []audit.RemoteItem{stored("x.jpg", with(shot.Metadata, func(m *media.Metadata) { m.Width, m.Height = 0, 0 }))},
			want:   []judged{present}},

		// Copies and groups.
		{name: "copies of equal size in two roots", local: []media.File{photo("/r/a.jpg"), photo("/s/b.jpg")},
			remote: []audit.RemoteItem{stored("x.jpg", shot.Metadata)}, want: []judged{present, present}},
		{name: "copies without a sub-second, confirmed by the name of one of them",
			local:  []media.File{with(photo("/r/a.jpg"), noSubSec), with(photo("/s/b.jpg"), noSubSec)},
			remote: []audit.RemoteItem{with(stored("B.JPG", shot.Metadata), noSubSecItem)}, want: []judged{present, present}},
		{name: "undated files of equal size are not copies",
			local: []media.File{
				with(photo("/r/a.jpg"), func(f *media.File) { f.Taken = time.Time{} }),
				with(photo("/s/b.jpg"), func(f *media.File) { f.Taken = time.Time{} }),
			},
			remote: []audit.RemoteItem{stored("a.jpg", shot.Metadata)}, want: []judged{undatedName, undated}},
		{name: "two files sharing one match, the first named after it",
			local:  []media.File{with(photo("/r/a.jpg"), noSubSec), with(photo("/r/b.jpg"), func(f *media.File) { f.SubSec, f.Size = "", 200 })},
			remote: []audit.RemoteItem{with(stored("A.JPG", shot.Metadata), noSubSecItem)}, want: []judged{named, unnamed}},
		{name: "two files sharing one match, the second named after it",
			local:  []media.File{with(photo("/r/b.jpg"), func(f *media.File) { f.SubSec, f.Size = "", 200 }), with(photo("/r/a.jpg"), noSubSec)},
			remote: []audit.RemoteItem{with(stored("a.jpg", shot.Metadata), noSubSecItem)}, want: []judged{unnamed, named}},
		{name: "a group paired by name",
			local: []media.File{with(photo("/r/DJI_0715.JPG"), noSubSec), with(photo("/r/DJI_0716.JPG"), func(f *media.File) { f.SubSec, f.Size = "", 200 })},
			remote: []audit.RemoteItem{
				with(stored("DJI_0716.JPG", shot.Metadata), noSubSecItem), with(stored("DJI_0715.JPG", shot.Metadata), noSubSecItem),
			},
			want: []judged{named, named}},
		{name: "two group members with the same name",
			local:  []media.File{photo("/r/x/DJI_0001.JPG"), with(photo("/s/y/DJI_0001.JPG"), func(f *media.File) { f.Size = 200 })},
			remote: []audit.RemoteItem{stored("DJI_0001.JPG", shot.Metadata)}, want: []judged{unnamed, unnamed}},
		// The first and the last file share no item, and are grouped through the
		// middle one, which matches an item of each: the name they share then
		// tells neither apart.
		{name: "a group joined through a file between two others",
			local: []media.File{
				photo("/r/x/a.jpg"),
				with(photo("/r/b.jpg"), func(f *media.File) { f.SubSec, f.Size = "", 200 }),
				with(photo("/s/y/a.jpg"), func(f *media.File) { f.SubSec, f.Size = "060", 300 }),
			},
			remote: []audit.RemoteItem{
				stored("a.jpg", shot.Metadata),
				stored("b.jpg", with(shot.Metadata, func(m *media.Metadata) { m.SubSec = "060" })),
			},
			want: []judged{unnamed, named, unnamed}},
		{name: "files told apart by sub-second are not grouped",
			local:  []media.File{photo("/r/a.jpg"), with(photo("/r/b.jpg"), func(f *media.File) { f.SubSec, f.Size = "060", 200 })},
			remote: []audit.RemoteItem{stored("x.jpg", shot.Metadata)}, covered: []string{"2023-10"}, want: []judged{present, missing}},
		{name: "one video stored twice", local: []media.File{clip},
			remote: []audit.RemoteItem{stored("a.mp4", clip.Metadata), stored("b.mp4", clip.Metadata)}, want: []judged{present}},

		// Items that someone else added.
		{name: "a match from a shared album", local: []media.File{clip},
			remote: []audit.RemoteItem{with(stored("a.mp4", clip.Metadata), from("fromSharedAlbum"))}, want: []judged{shared}},
		{name: "a match from partner sharing", local: []media.File{clip},
			remote: []audit.RemoteItem{with(stored("a.mp4", clip.Metadata), from("fromPartnerSharing"))}, want: []judged{shared}},
		{name: "two matches that someone else added", local: []media.File{clip},
			remote: []audit.RemoteItem{
				with(stored("a.mp4", clip.Metadata), from("fromSharedAlbum")), with(stored("b.mp4", clip.Metadata), from("fromPartnerSharing")),
			},
			want: []judged{shared}},
		{name: "a match that someone else added beside the user's own", local: []media.File{clip},
			remote: []audit.RemoteItem{with(stored("a.mp4", clip.Metadata), from("fromSharedAlbum")), stored("b.mp4", clip.Metadata)},
			want:   []judged{present}},
		{name: "a match of unknown origin", local: []media.File{clip},
			remote: []audit.RemoteItem{with(stored("a.mp4", clip.Metadata), from(""))}, want: []judged{present}},
		{name: "a match that someone else added, unconfirmed", local: []media.File{shot},
			remote: []audit.RemoteItem{with(with(stored("renamed.jpg", shot.Metadata), noSubSecItem), from("fromSharedAlbum"))},
			want:   []judged{unconfirmed}},
		{name: "two files sharing one match that someone else added, the first named after it",
			local:  []media.File{with(photo("/r/a.jpg"), noSubSec), with(photo("/r/b.jpg"), func(f *media.File) { f.SubSec, f.Size = "", 200 })},
			remote: []audit.RemoteItem{with(with(stored("A.JPG", shot.Metadata), noSubSecItem), from("fromSharedAlbum"))},
			want:   []judged{namedShared, unnamed}},
		{name: "a group paired by name, one item someone else's",
			local: []media.File{with(photo("/r/DJI_0715.JPG"), noSubSec), with(photo("/r/DJI_0716.JPG"), func(f *media.File) { f.SubSec, f.Size = "", 200 })},
			remote: []audit.RemoteItem{
				with(stored("DJI_0715.JPG", shot.Metadata), noSubSecItem),
				with(with(stored("DJI_0716.JPG", shot.Metadata), noSubSecItem), from("fromSharedAlbum")),
			},
			want: []judged{named, namedShared}},
		{name: "a confirmed match that someone else added beside an unconfirmed one of the user's own", local: []media.File{with(shot, noSubSec)},
			remote: []audit.RemoteItem{
				with(with(stored("DJI_0500.JPG", shot.Metadata), noSubSecItem), from("fromSharedAlbum")),
				with(stored("renamed.jpg", shot.Metadata), noSubSecItem),
			},
			want: []judged{shared}},
		{name: "two matches confirmed by sub-second, one of them the user's own", local: []media.File{shot},
			remote: []audit.RemoteItem{with(stored("DJI_0500.JPG", shot.Metadata), from("fromSharedAlbum")), stored("renamed.jpg", shot.Metadata)},
			want:   []judged{present}},
		// The first file is told apart by the title of an item that only the
		// second matches, for its camera model: none of its own matches is
		// confirmed, so all of them decide.
		{name: "a file named after an item it does not match, its one match someone else's",
			local: []media.File{
				with(photo("/r/a.jpg"), noSubSec),
				with(photo("/r/b.jpg"), func(f *media.File) { f.SubSec, f.Size, f.Make, f.Model = "", 200, "", "" }),
			},
			remote: []audit.RemoteItem{
				with(stored("x.jpg", with(shot.Metadata, func(m *media.Metadata) { m.SubSec, m.Make, m.Model = "", "", "" })), from("fromSharedAlbum")),
				stored("a.jpg", with(shot.Metadata, func(m *media.Metadata) { m.SubSec, m.Model = "", "FC0000" })),
			},
			want: []judged{namedShared, unnamed}},

		// Candidates.
		{name: "a sidecar-only item 13 hours away", local: []media.File{shot}, covered: []string{"2023-10"},
			remote: []audit.RemoteItem{sidecarOnly("DJI_0500.JPG", at.Add(-13*time.Hour))}, want: []judged{candidate}},
		{name: "a sidecar-only item 15 hours away", local: []media.File{shot}, covered: []string{"2023-10"},
			remote: []audit.RemoteItem{sidecarOnly("DJI_0500.JPG", at.Add(15*time.Hour))}, want: []judged{missing}},
		{name: "an unreadable item with its name", local: []media.File{clip}, covered: []string{"2023-10"},
			remote: []audit.RemoteItem{with(sidecarOnly("dji_0499.mp4", at), func(r *audit.RemoteItem) { r.HasMedia, r.Size = true, 9 })},
			want:   []judged{candidate}},
		{name: "the same title with another capture time", local: []media.File{shot}, covered: []string{"2023-10"},
			remote: []audit.RemoteItem{stored("DJI_0500.JPG", with(shot.Metadata, func(m *media.Metadata) { m.Taken = m.Taken.AddDate(-1, 0, 0) }))},
			want:   []judged{missing}},
		{name: "an undated file with a title match", local: []media.File{with(shot, func(f *media.File) { f.Taken = time.Time{} })},
			remote: []audit.RemoteItem{stored("DJI_0500.JPG", shot.Metadata)}, want: []judged{undatedName}},
		{name: "an undated file without one", local: []media.File{with(shot, func(f *media.File) { f.Taken = time.Time{} })},
			remote: []audit.RemoteItem{stored("x.jpg", shot.Metadata)}, covered: []string{"2023-10"}, want: []judged{undated}},

		// Coverage.
		{name: "a covered month", local: []media.File{shot}, covered: []string{"2023-10"}, want: []judged{missing}},
		{name: "an uncovered month", local: []media.File{shot}, covered: []string{"2023-11"}, want: []judged{pending}},
		{name: "no import", local: []media.File{shot}, want: []judged{pending}},
		{name: "23 hours from a boundary with the neighbor uncovered", covered: []string{"2023-10"},
			local: []media.File{with(shot, func(f *media.File) { f.Taken = time.Date(2023, 10, 31, 1, 0, 0, 0, time.UTC) })},
			want:  []judged{neighbor}},
		{name: "23 hours from a boundary with both months covered", covered: []string{"2023-10..2023-11"},
			local: []media.File{with(shot, func(f *media.File) { f.Taken = time.Date(2023, 11, 1, 22, 59, 59, 0, time.UTC) })},
			want:  []judged{missing}},
		{name: "25 hours from a boundary", covered: []string{"2023-10"},
			local: []media.File{with(shot, func(f *media.File) { f.Taken = time.Date(2023, 10, 30, 23, 0, 0, 0, time.UTC) })},
			want:  []judged{missing}},

		// Imported items seen twice.
		{name: "one link in two imports, media first", local: []media.File{clip},
			remote: []audit.RemoteItem{stored("a.mp4", clip.Metadata), sidecarOnly("a.mp4", at)}, want: []judged{present}},
		{name: "one link in two imports, media last", local: []media.File{clip},
			remote: []audit.RemoteItem{sidecarOnly("a.mp4", at), stored("a.mp4", clip.Metadata)}, want: []judged{present}},
		{name: "one link in two imports, the origin in the first", local: []media.File{clip},
			remote: []audit.RemoteItem{with(stored("a.mp4", clip.Metadata), from("fromSharedAlbum")), with(stored("a.mp4", clip.Metadata), from(""))},
			want:   []judged{shared}},
		{name: "one link in two imports, the origin in the second", local: []media.File{clip},
			remote: []audit.RemoteItem{with(stored("a.mp4", clip.Metadata), from("")), with(stored("a.mp4", clip.Metadata), from("fromSharedAlbum"))},
			want:   []judged{shared}},
		{name: "one link in two imports, the user's own origin in the first", local: []media.File{clip},
			remote: []audit.RemoteItem{stored("a.mp4", clip.Metadata), with(stored("a.mp4", clip.Metadata), from("fromSharedAlbum"))},
			want:   []judged{present}},
		{name: "one link in two imports, the user's own origin in the second", local: []media.File{clip},
			remote: []audit.RemoteItem{with(stored("a.mp4", clip.Metadata), from("fromSharedAlbum")), stored("a.mp4", clip.Metadata)},
			want:   []judged{present}},
		{name: "one link in two imports, the origin with the sidecar alone", local: []media.File{clip},
			remote: []audit.RemoteItem{with(sidecarOnly("a.mp4", at), from("fromSharedAlbum")), with(stored("a.mp4", clip.Metadata), from(""))},
			want:   []judged{shared}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			findings := audit.Judge(tt.local, tt.remote, covered(t, tt.covered...))
			require.Len(t, findings, len(tt.local))
			var got []judged
			for i, f := range findings {
				assert.Equal(t, tt.local[i], f.File, "findings follow the order of the local files")
				assert.NotZero(t, f.Verdict)
				assert.NotZero(t, f.Reason)
				got = append(got, judged{f.Verdict, f.Reason})
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestJudge_evidence(t *testing.T) {
	t.Parallel()
	clip := video("/r/a.mp4")
	first := stored("a.mp4", clip.Metadata)
	second := stored("b.mp4", clip.Metadata)
	withMedia := with(first, func(r *audit.RemoteItem) { r.ImportID = 2 })
	findings := audit.Judge([]media.File{clip}, []audit.RemoteItem{sidecarOnly("a.mp4", at), second, withMedia}, nil)
	require.Len(t, findings, 1)
	assert.Equal(t, []audit.RemoteItem{withMedia, second}, findings[0].Remote,
		"each item once, the observation with media in the place of the first")

	undated := with(photo("/r/c.jpg"), func(f *media.File) { f.Taken = time.Time{} })
	other := stored("c.jpg", photo("/x").Metadata)
	findings = audit.Judge([]media.File{undated}, []audit.RemoteItem{stored("d.jpg", other.Metadata), other}, nil)
	assert.Equal(t, []audit.RemoteItem{other}, findings[0].Remote, "candidates are the items with its name")

	findings = audit.Judge([]media.File{photo("/r/e.jpg")}, nil, nil)
	assert.Empty(t, findings[0].Remote)

	unlinked := with(stored("a.mp4", clip.Metadata), func(r *audit.RemoteItem) { r.URL = "" })
	again := with(unlinked, func(r *audit.RemoteItem) { r.ImportID = 2 })
	larger := with(unlinked, func(r *audit.RemoteItem) { r.Size++ })
	findings = audit.Judge([]media.File{clip}, []audit.RemoteItem{unlinked, again, larger}, nil)
	assert.Equal(t, []audit.RemoteItem{unlinked, larger}, findings[0].Remote,
		"items without a link are one when title, capture times and size are equal")
}

func TestRemoteItem_Shared(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		origin string
		want   bool
	}{
		{name: "a shared album", origin: "fromSharedAlbum", want: true},
		{name: "partner sharing", origin: "fromPartnerSharing", want: true},
		{name: "a mobile upload", origin: "mobileUpload"},
		{name: "a web upload", origin: "webUpload"},
		{name: "a composition", origin: "composition"},
		{name: "no origin", origin: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, audit.RemoteItem{Origin: tt.origin}.Shared())
		})
	}
}

func TestMonthsOf(t *testing.T) {
	t.Parallel()
	month := func(y int, m time.Month) period.Month { return period.Month{Year: y, Month: m} }
	tests := []struct {
		at   time.Time
		want []period.Month
	}{
		{at: time.Date(2023, 10, 15, 12, 0, 0, 0, time.UTC), want: []period.Month{month(2023, time.October)}},
		{at: time.Date(2023, 10, 31, 0, 0, 1, 0, time.UTC), want: []period.Month{month(2023, time.October), month(2023, time.November)}},
		{at: time.Date(2023, 10, 31, 0, 0, 0, 0, time.UTC), want: []period.Month{month(2023, time.October)}},
		{at: time.Date(2024, 1, 1, 23, 59, 59, 0, time.UTC), want: []period.Month{month(2024, time.January), month(2023, time.December)}},
		{at: time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC), want: []period.Month{month(2024, time.January)}},
	}
	for _, tt := range tests {
		t.Run(tt.at.Format(time.DateTime), func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, audit.MonthsOf(tt.at))
		})
	}
}

func TestFinding_Compare(t *testing.T) {
	t.Parallel()
	shot, clip := photo("/r/IMG_1.JPG"), video("/r/clip.mp4")
	tests := []struct {
		name   string
		local  media.File
		remote audit.RemoteItem
		want   audit.Comparison
	}{
		{name: "a photo passing every check", local: shot, remote: stored("img_1.jpg", shot.Metadata),
			want: audit.Comparison{Kind: audit.Passed, Taken: audit.Passed, SubSec: audit.Passed, Duration: audit.Skipped,
				Camera: audit.Passed, Aspect: audit.Passed, Title: audit.Passed}},
		{name: "a photo failing every check", local: shot,
			remote: stored("other.jpg", media.Metadata{Kind: media.KindPhoto, Taken: at.Add(time.Hour), SubSec: "1", Width: 10, Height: 10, Make: "Canon"}),
			want: audit.Comparison{Kind: audit.Passed, Taken: audit.Failed, SubSec: audit.Failed, Duration: audit.Skipped,
				Camera: audit.Failed, Aspect: audit.Failed, Title: audit.Failed}},
		{name: "a photo with values missing", local: shot, remote: stored("other.jpg", media.Metadata{Kind: media.KindPhoto}),
			want: audit.Comparison{Kind: audit.Passed, Taken: audit.Skipped, SubSec: audit.Skipped, Duration: audit.Skipped,
				Camera: audit.Skipped, Aspect: audit.Skipped, Title: audit.Failed}},
		{name: "a video passing", local: clip, remote: stored("clip.mp4", clip.Metadata),
			want: audit.Comparison{Kind: audit.Passed, Taken: audit.Passed, SubSec: audit.Skipped, Duration: audit.Passed,
				Camera: audit.Skipped, Aspect: audit.Skipped, Title: audit.Passed}},
		{name: "a video too long", local: clip, remote: stored("x.mp4", with(clip.Metadata, func(m *media.Metadata) { m.Duration *= 2 })),
			want: audit.Comparison{Kind: audit.Passed, Taken: audit.Passed, SubSec: audit.Skipped, Duration: audit.Failed,
				Camera: audit.Skipped, Aspect: audit.Skipped, Title: audit.Failed}},
		{name: "another kind", local: clip, remote: stored("x.jpg", shot.Metadata),
			want: audit.Comparison{Kind: audit.Failed, Taken: audit.Passed, SubSec: audit.Skipped, Duration: audit.Skipped,
				Camera: audit.Skipped, Aspect: audit.Skipped, Title: audit.Failed}},
		{name: "an item without media", local: shot, remote: sidecarOnly("IMG_1.JPG", at),
			want: audit.Comparison{Kind: audit.Skipped, Taken: audit.Skipped, SubSec: audit.Skipped, Duration: audit.Skipped,
				Camera: audit.Skipped, Aspect: audit.Skipped, Title: audit.Passed}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			findings := audit.Judge([]media.File{tt.local}, nil, nil)
			require.Len(t, findings, 1)
			assert.Equal(t, tt.want, findings[0].Compare(tt.remote))
		})
	}
}

// TestFinding_Compare_copies checks a copy against the item that only its
// sibling's name confirms: the title check passes for both, as it did in Judge.
func TestFinding_Compare_copies(t *testing.T) {
	t.Parallel()
	bare := func(f *media.File) { f.SubSec = "" }
	local := []media.File{with(photo("/r/IMG_1.jpg"), bare), with(photo("/s/IMG_1 (1).jpg"), bare)}
	item := with(stored("IMG_1.jpg", local[0].Metadata), func(r *audit.RemoteItem) { r.SubSec = "" })
	findings := audit.Judge(local, []audit.RemoteItem{item}, nil)
	require.Len(t, findings, 2)
	for _, f := range findings {
		assert.Equal(t, audit.VerdictPresent, f.Verdict, f.File.Path)
		c := f.Compare(item)
		assert.Equal(t, audit.Passed, c.Title, f.File.Path)
		assert.Equal(t, audit.Skipped, c.SubSec, f.File.Path)
	}
	assert.Equal(t, audit.Failed, findings[1].Compare(stored("other.jpg", local[0].Metadata)).Title)
}

func TestParseVerdict(t *testing.T) {
	t.Parallel()
	for _, v := range audit.Verdicts {
		got, err := audit.ParseVerdict(v.String())
		require.NoError(t, err)
		assert.Equal(t, v, got)
	}
	_, err := audit.ParseVerdict("unknown")
	require.EqualError(t, err, `"unknown" is not a verdict: use present, shared, missing, pending, ambiguous or undated`)
}
