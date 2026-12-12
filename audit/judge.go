package audit

import (
	"slices"
	"strings"
	"time"

	"github.com/car12o/gpaudit/media"
	"github.com/car12o/gpaudit/period"
)

// Judge returns one Finding per local file, in the order of local.
//
// Local files that share kind, capture time, sub-second and size are copies,
// judged as one item that carries every copy's name; a file without a capture
// time is a copy of no other. Imported items with the same link are one item,
// and so are items without a link that share title, capture times and size;
// of these, the one with media metadata is kept, with the first origin that
// marks it as the user's own if any of them carries one, else with the first
// origin that any carries.
//
// A local item is present when an imported item is a confirmed key match for
// it and no other local item shares one of its key matches. Local items that
// share key matches form a group, in which a member is present only when one
// of its names belongs to no other member and is the title of one of the
// group's imported items; every other member is ambiguous, and so is a lone
// item whose key matches are all unconfirmed. An item that these rules make
// present is shared instead when someone else added, as [RemoteItem.Shared]
// reports, every one of its confirmed key matches, or every one of its key
// matches when none is confirmed. An item with no key match is
// ambiguous when an imported item without a capture time from media has one
// of its names and a sidecar time within CandidateWindow of its own, or when
// it has no capture time and an imported item has one of its names; otherwise
// it is undated without a capture time, missing when every month it may be
// shown in is covered, and pending otherwise.
func Judge(local []media.File, remote []RemoteItem, covered []period.Range) []Finding {
	j := judgment{remote: distinct(remote), covered: covered}
	j.byTitle = titled(j.remote)
	j.items = copies(local)
	j.match()
	findings := make([]Finding, len(local))
	for _, group := range j.groups() {
		for _, it := range group {
			verdict, reason, evidence := j.decide(it, group)
			for _, f := range j.items[it].files {
				findings[f] = Finding{File: local[f], Verdict: verdict, Reason: reason, Remote: evidence, names: j.items[it].names}
			}
		}
	}
	return findings
}

// localItem is one local file and its copies.
type localItem struct {
	meta       media.Metadata
	names      []string // case-folded file names of the copies, each once
	files      []int    // indices of the copies in the local files
	matches    []int    // indices of its key matches in the imported items
	confirming []int    // those of its key matches that are confirmed
}

// deciding returns the key matches that say who added the item: the confirmed
// ones, or all of them when none is confirmed.
func (it localItem) deciding() []int {
	if len(it.confirming) > 0 {
		return it.confirming
	}
	return it.matches
}

// judgment is the state of one run of Judge.
type judgment struct {
	items   []localItem
	remote  []RemoteItem
	byTitle map[string][]int // case-folded title → indices of the imported items that bear it, in order
	covered []period.Range
}

// copyKey identifies the copies of a local file.
type copyKey struct {
	kind   media.Kind
	taken  int64 // Unix seconds of the wall clock
	subsec string
	size   int64
}

// copies groups local files into items, in the order of their first copy.
// Only files with a capture time can be copies of one another.
func copies(local []media.File) []localItem {
	var items []localItem
	byKey := make(map[copyKey]int)
	for i, f := range local {
		name := foldName(f.Path)
		k := copyKey{kind: f.Kind, taken: f.Taken.Unix(), subsec: f.SubSec, size: f.Size}
		if at, ok := byKey[k]; ok {
			items[at].files = append(items[at].files, i)
			if !slices.Contains(items[at].names, name) {
				items[at].names = append(items[at].names, name)
			}
			continue
		}
		if !f.Taken.IsZero() {
			byKey[k] = len(items)
		}
		items = append(items, localItem{meta: f.Metadata, files: []int{i}, names: []string{name}})
	}
	return items
}

// remoteKey identifies an imported item seen in several imports.
type remoteKey struct {
	url, title      string
	taken, takenUTC int64 // Unix seconds
	size            int64
}

// distinct returns the imported items with each item once: by link, or by
// title, capture times and size when it has no link. The observation kept is
// the first that carries media metadata, else the first; its origin is the
// first that marks the item as the user's own if an observation carries one,
// else the first that any carries.
func distinct(items []RemoteItem) []RemoteItem {
	var kept []RemoteItem
	at := make(map[remoteKey]int)
	for _, it := range items {
		k := remoteKey{url: it.URL}
		if it.URL == "" {
			k = remoteKey{title: it.Title, taken: it.Taken.Unix(), takenUTC: it.TakenUTC.Unix(), size: it.Size}
		}
		i, seen := at[k]
		if !seen {
			at[k] = len(kept)
			kept = append(kept, it)
			continue
		}
		origin := kept[i].Origin
		if outranks(it.Origin, origin) {
			origin = it.Origin
		}
		if kept[i].Kind == media.KindUnknown && it.Kind != media.KindUnknown {
			kept[i] = it
		}
		kept[i].Origin = origin
	}
	return kept
}

// outranks reports whether next, not kept, is the origin of an item seen
// with both: any origin outranks none, and one that marks the item as the
// user's own outranks one that marks it as someone else's, so that the order
// of the two does not decide whose the item is.
func outranks(next, kept string) bool {
	return next != "" && (kept == "" || sharedOrigins[kept] && !sharedOrigins[next])
}

// titled indexes the imported items by their case-folded title.
func titled(items []RemoteItem) map[string][]int {
	byTitle := make(map[string][]int)
	for i, it := range items {
		title := strings.ToLower(it.Title)
		byTitle[title] = append(byTitle[title], i)
	}
	return byTitle
}

// takenKey indexes imported items by kind and capture time, which every key
// match shares.
type takenKey struct {
	kind  media.Kind
	taken int64 // Unix seconds of the wall clock
}

// match finds the key matches of every dated local item.
func (j *judgment) match() {
	byTaken := make(map[takenKey][]int)
	for i, r := range j.remote {
		if r.Kind != media.KindUnknown && !r.Taken.IsZero() {
			k := takenKey{kind: r.Kind, taken: r.Taken.Unix()}
			byTaken[k] = append(byTaken[k], i)
		}
	}
	for i := range j.items {
		it := &j.items[i]
		if it.meta.Taken.IsZero() {
			continue
		}
		for _, r := range byTaken[takenKey{kind: it.meta.Kind, taken: it.meta.Taken.Unix()}] {
			c := compare(it.meta, it.names, j.remote[r])
			if !c.keyMatch(it.meta.Kind) {
				continue
			}
			it.matches = append(it.matches, r)
			if c.confirmed(it.meta.Kind) {
				it.confirming = append(it.confirming, r)
			}
		}
	}
}

// groups returns the local items as groups of indices: items that share a
// key match, directly or through other items, are in one group.
func (j *judgment) groups() [][]int {
	parent := make([]int, len(j.items))
	for i := range parent {
		parent[i] = i
	}
	find := func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	owner := make(map[int]int) // imported item → first local item that matches it
	for i, it := range j.items {
		for _, r := range it.matches {
			if o, ok := owner[r]; ok {
				parent[find(i)] = find(o)
			} else {
				owner[r] = i
			}
		}
	}
	members := make(map[int][]int)
	var roots []int
	for i := range j.items {
		root := find(i)
		if _, ok := members[root]; !ok {
			roots = append(roots, root)
		}
		members[root] = append(members[root], i)
	}
	groups := make([][]int, len(roots))
	for i, root := range roots {
		groups[i] = members[root]
	}
	return groups
}

// decide returns the verdict of the local item it, a member of group, with
// the rule that decided it and its evidence.
func (j *judgment) decide(it int, group []int) (Verdict, Reason, []RemoteItem) {
	item := j.items[it]
	switch {
	case len(item.matches) == 0:
		return j.unmatched(item)
	case len(group) > 1 && j.toldApart(it, group):
		return j.presentOrShared(ReasonNamedInGroup, item)
	case len(group) > 1:
		return VerdictAmbiguous, ReasonUnnamedInGroup, j.pick(item.matches)
	case len(item.confirming) > 0:
		return j.presentOrShared(ReasonMatched, item)
	default:
		return VerdictAmbiguous, ReasonUnconfirmed, j.pick(item.matches)
	}
}

// sharedReasons gives, for each rule that makes an item present, the rule by
// which it is shared instead.
var sharedReasons = map[Reason]Reason{
	ReasonMatched:      ReasonAddedByOthers,
	ReasonNamedInGroup: ReasonNamedAddedByOthers,
}

// presentOrShared returns the verdict of an item that the rule present makes
// present, with its key matches as evidence: shared, by the rule that
// sharedReasons gives for present, when someone else added every match that
// [localItem.deciding] returns, and present otherwise. item must have a key
// match.
func (j *judgment) presentOrShared(present Reason, item localItem) (Verdict, Reason, []RemoteItem) {
	matches := j.pick(item.matches)
	if slices.ContainsFunc(item.deciding(), func(r int) bool { return !j.remote[r].Shared() }) {
		return VerdictPresent, present, matches
	}
	return VerdictShared, sharedReasons[present], matches
}

// toldApart reports whether one of the names of the item it belongs to no
// other member of group and is the title of an imported item that matches a
// member of group.
func (j *judgment) toldApart(it int, group []int) bool {
	others := make(map[string]bool)
	titles := make(map[string]bool)
	for _, m := range group {
		for _, r := range j.items[m].matches {
			titles[strings.ToLower(j.remote[r].Title)] = true
		}
		if m == it {
			continue
		}
		for _, name := range j.items[m].names {
			others[name] = true
		}
	}
	return slices.ContainsFunc(j.items[it].names, func(name string) bool { return !others[name] && titles[name] })
}

// unmatched returns the verdict of an item with no key match.
func (j *judgment) unmatched(item localItem) (Verdict, Reason, []RemoteItem) {
	taken := item.meta.Taken
	if taken.IsZero() {
		if named := j.named(item.names, func(RemoteItem) bool { return true }); len(named) > 0 {
			return VerdictAmbiguous, ReasonUndatedTitle, named
		}
		return VerdictUndated, ReasonUndated, nil
	}
	candidates := j.named(item.names, func(r RemoteItem) bool {
		return r.Taken.IsZero() && !r.TakenUTC.IsZero() && within(taken, r.TakenUTC, CandidateWindow)
	})
	if len(candidates) > 0 {
		return VerdictAmbiguous, ReasonTitleCandidate, candidates
	}
	return byCoverage(taken, j.covered)
}

// named returns the imported items titled with one of names, case-folded,
// for which keep holds, in the order of the imported items.
func (j *judgment) named(names []string, keep func(RemoteItem) bool) []RemoteItem {
	var at []int
	for _, name := range names {
		at = append(at, j.byTitle[name]...)
	}
	slices.Sort(at)
	var found []RemoteItem
	for _, i := range at {
		if r := j.remote[i]; keep(r) {
			found = append(found, r)
		}
	}
	return found
}

// pick returns the imported items at the given indices.
func (j *judgment) pick(indices []int) []RemoteItem {
	picked := make([]RemoteItem, len(indices))
	for i, r := range indices {
		picked[i] = j.remote[r]
	}
	return picked
}

// byCoverage returns the verdict of a file captured at taken that no
// imported item accounts for: missing when every month it may be shown in is
// covered, and pending otherwise.
func byCoverage(taken time.Time, covered []period.Range) (Verdict, Reason, []RemoteItem) {
	months := MonthsOf(taken)
	if !Covers(covered, months[0]) {
		return VerdictPending, ReasonMonthNotCovered, nil
	}
	for _, m := range months[1:] {
		if !Covers(covered, m) {
			return VerdictPending, ReasonNeighborNotCovered, nil
		}
	}
	return VerdictMissing, ReasonNotFound, nil
}

// MonthsOf returns the months in which Google Photos may show an item
// captured at the wall-clock time taken: its own month first, and the
// neighboring month when taken lies less than BoundaryWindow from the
// boundary between them.
func MonthsOf(taken time.Time) []period.Month {
	own := period.MonthOf(taken)
	months := []period.Month{own}
	reach := BoundaryWindow - time.Nanosecond
	for _, t := range []time.Time{taken.Add(-reach), taken.Add(reach)} {
		if m := period.MonthOf(t); m != own {
			months = append(months, m)
		}
	}
	return months
}

// Covers reports whether one of covered contains m.
func Covers(covered []period.Range, m period.Month) bool {
	return slices.ContainsFunc(covered, func(r period.Range) bool { return r.Contains(m) })
}

// within reports whether a and b lie at most d apart.
func within(a, b time.Time, d time.Duration) bool {
	return a.Sub(b).Abs() <= d
}
