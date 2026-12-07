package imports

// decide.go — which version an import installs, and when (spec §4.2–4.3),
// as functions of the import record, its state, what a check saw, the time
// and the effective policy. The service around them makes the calls.
//
// A version's age counts from when this workspace first saw it (Seen.Seen),
// never from the commit's own date: that date is whoever made the commit's
// word, and a wait meant to give people time to notice a bad release must
// count from when the release could first have been noticed. First-seen
// times never move once written. A version the source stopped publishing (a
// branch reset past it, a tag deleted or moved) is dropped when that is
// found and is never installed; the next newest is tried instead.

import (
	"slices"
	"time"

	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/gitsrc"
)

// sourceKey names what an import's observations are of.
func sourceKey(src gitsrc.Source) string {
	return src.URL + "//" + src.Folder + "@" + src.Follow.Kind + ":" + src.Follow.Name
}

// Fit is st made to fit rec: reset when it observed another source (what
// it follows changed, or another import took the path; when the check's
// time is kept), and without the versions that aren't newer than the one
// rec runs — after an install, the one installed and every older one.
func Fit(rec deployments.ImportRecord, st State) State {
	st = st.clone()
	if st.Moved != nil && st.Moved.From != rec.URL {
		st.Moved = nil // found for another address: the record followed it, or changed
	}
	if k := sourceKey(rec.Source); st.For != k {
		check := Check{Last: st.Check.Last, Next: st.Check.Next}
		if st.For == "" { // nothing observed yet: a corrupt file's reason stays
			check = st.Check
		}
		// a move is the address's, whatever it follows: it stays
		st = State{For: k, Check: check, Moved: st.Moved, extra: st.extra}
	}
	st.Seen = newer(rec, st.Seen)
	return st
}

// newer is the entries of seen newer than the version rec runs.
func newer(rec deployments.ImportRecord, seen []Seen) []Seen {
	cur := rec.Current
	var out []Seen
	if rec.Follow.Kind == gitsrc.FollowTags && cur.Tag != "" {
		for _, e := range seen {
			if e.Commit != cur.Commit && e.Tag != "" && gitsrc.TagLess(rec.Follow.Name, cur.Tag, e.Tag) {
				out = append(out, e)
			}
		}
		return out
	}
	// a branch: what was first seen after the version it runs
	start := 0
	for i, e := range seen {
		if e.Commit == cur.Commit {
			start = i + 1
		}
	}
	for _, e := range seen[start:] {
		if e.Commit != cur.Commit {
			out = append(out, e)
		}
	}
	return out
}

// Observation is what a check changed in seen.
type Observation struct {
	Added   []Seen // seen for the first time
	Dropped []Seen // no longer published, by the check's own answer (version tags)
}

// Observe merges what a check saw (h) into st (spec §4.1–4.2). A branch:
// its head, unless the tile runs it or it was seen before. Version tags:
// every version tag newer than the one the tile runs; an entry whose commit
// no version tag names any more is dropped. A pin: nothing to install; its
// newer tags are kept for people to read. First-seen times are now for a
// version new to seen and never change for one in it; at most maxSeen
// entries, the oldest dropped.
//
// While the import's address moved (State.Moved) nothing is observed: an
// answer at the old address now — a check that went through without a
// redirect — says the old address answers by itself again (Moved.Again),
// and stays held.
func Observe(rec deployments.ImportRecord, st State, h gitsrc.Heads, now time.Time) (State, Observation) {
	st = Fit(rec, st)
	now = stamp(now)
	if st.Moved != nil {
		st.Moved.Again = true
		return st, Observation{}
	}
	var ob Observation
	switch rec.Follow.Kind {
	case gitsrc.FollowPin:
		st.Check.NewerTags = append([]string(nil), h.NewerTags...)
	case gitsrc.FollowBranch:
		if len(h.Versions) == 0 || h.Versions[0].Commit == "" || h.Versions[0].Commit == rec.Current.Commit {
			break
		}
		v := h.Versions[0]
		if i := indexOf(st.Seen, v.Commit); i >= 0 {
			if st.Seen[i].Subject == "" {
				st.Seen[i].Subject = v.Subject
			}
			break
		}
		e := Seen{Commit: v.Commit, Seen: now, Subject: v.Subject}
		st.Seen = append(st.Seen, e)
		ob.Added = append(ob.Added, e)
	case gitsrc.FollowTags:
		// tags are read as gitsrc reads them, of the follow's prefix
		// ("calendar-v1.2.0", "tiles/calendar/v1.3.0"; "" the repository's own)
		prefix := rec.Follow.Name
		tagLess := func(a, b string) bool { return gitsrc.TagLess(prefix, a, b) }
		best := map[string]gitsrc.Version{} // commit → the highest version tag naming it
		for _, v := range h.Versions {
			if b, ok := best[v.Commit]; v.Commit != "" && (!ok || tagLess(b.Tag, v.Tag)) {
				best[v.Commit] = v
			}
		}
		kept := st.Seen[:0:0]
		for _, e := range st.Seen {
			v, ok := best[e.Commit]
			if !ok {
				ob.Dropped = append(ob.Dropped, e)
				continue
			}
			e.Tag = v.Tag
			if e.Subject == "" {
				e.Subject = v.Subject
			}
			kept = append(kept, e)
		}
		st.Seen = kept
		for _, v := range h.Versions {
			if v = best[v.Commit]; v.Commit == "" || !tagNewer(prefix, rec.Current, v) || indexOf(st.Seen, v.Commit) >= 0 {
				continue
			}
			e := Seen{Commit: v.Commit, Tag: v.Tag, Seen: now, Subject: v.Subject}
			st.Seen = append(st.Seen, e)
			ob.Added = append(ob.Added, e)
		}
		slices.SortStableFunc(st.Seen, func(a, b Seen) int {
			switch {
			case tagLess(a.Tag, b.Tag):
				return -1
			case tagLess(b.Tag, a.Tag):
				return 1
			}
			return a.Seen.Compare(b.Seen)
		})
	}
	st.bound()
	return st, ob
}

// tagNewer: v is a version tag of prefix above the one the tile runs (any
// other commit when the tile runs no tag).
func tagNewer(prefix string, cur deployments.ImportVersion, v gitsrc.Version) bool {
	if v.Commit == cur.Commit || v.Tag == "" {
		return false
	}
	return cur.Tag == "" || gitsrc.TagLess(prefix, cur.Tag, v.Tag)
}

func indexOf(seen []Seen, commit string) int {
	for i, e := range seen {
		if e.Commit == commit {
			return i
		}
	}
	return -1
}

// waitOf is how long a version waits under p: notify tells at once (a
// person installs it), auto waits p.Wait.
func waitOf(p Policy) time.Duration {
	if p.Mode == deployments.ImportNotify {
		return 0
	}
	return p.Wait
}

// Candidate is the version the policy acts on now (spec §4.3), nil when
// none: the import isn't held or pinned; the newest entry of seen whose
// wait is over (none in mode notify) and that the source still publishes.
// Whether it does is settled by fresh (a check's own answer: a branch's
// head, every version tag) when it can be, else by asking published — only
// of the entry about to be chosen, never of every entry. One that isn't
// published leaves seen (in the State returned) and the next newest is
// tried. published's error stops the choice: nothing is chosen.
func Candidate(rec deployments.ImportRecord, st State, p Policy, now time.Time, fresh *gitsrc.Heads, published func(Seen) (bool, error)) (*Seen, State, error) {
	st = Fit(rec, st)
	if rec.Follow.Kind == gitsrc.FollowPin || rec.Hold != nil || st.Moved != nil {
		return nil, st, nil
	}
	wait := waitOf(p)
	for i := len(st.Seen) - 1; i >= 0; i-- {
		e := st.Seen[i]
		if e.Seen.Add(wait).After(now) {
			continue
		}
		ok, known := publishedBy(rec.Follow, e, fresh)
		if !known {
			var err error
			if ok, err = published(e); err != nil {
				return nil, st, err
			}
		}
		if ok {
			return &e, st, nil
		}
		st.Seen = slices.Delete(slices.Clone(st.Seen), i, i+1)
	}
	return nil, st, nil
}

// publishedBy is what a check's answer says of e: known when it settles
// it. A branch's answer settles its head only (an older commit may be an
// ancestor); version tags' answer settles every commit.
func publishedBy(f gitsrc.Follow, e Seen, fresh *gitsrc.Heads) (ok, known bool) {
	if fresh == nil {
		return false, false
	}
	switch f.Kind {
	case gitsrc.FollowBranch:
		if len(fresh.Versions) > 0 && fresh.Versions[0].Commit == e.Commit {
			return true, true
		}
	case gitsrc.FollowTags:
		for _, v := range fresh.Versions {
			if v.Commit == e.Commit {
				return true, true
			}
		}
		return false, true
	}
	return false, false
}

// blocked: a version that failed or waits for a review is not installed by
// the policy again; a person may.
func blocked(st State, commit string) bool {
	return st.Failed != nil && st.Failed.Commit == commit || st.Review != nil && st.Review.Commit == commit
}

// Plan is what the policy wants done now.
type Plan struct {
	Install string    // the commit to install now ("": none); its outcome decides what to tell
	Tell    Told      // what waits for the tile's managers now (What "": nothing)
	Push    bool      // Tell isn't what they were told last: push it
	Wake    time.Time // when the next version's wait ends and it would install; zero: nothing before the next check
}

// Decide is what to do with an import now, given the candidate Candidate
// chose (nil: none): install it (mode auto, not held, pinned or blocked),
// else tell the managers what waits for them, once per state and version,
// and wake when the next version's wait ends.
func Decide(rec deployments.ImportRecord, st State, p Policy, now time.Time, cand *Seen) Plan {
	var pl Plan
	pinned, held := rec.Follow.Kind == gitsrc.FollowPin, rec.Hold != nil || st.Moved != nil
	if cand != nil && p.Mode == deployments.ImportAuto && !pinned && !held && cand.Commit != rec.Current.Commit && !blocked(st, cand.Commit) {
		pl.Install = cand.Commit
		return pl
	}
	_, pl.Wake = Pending(rec, st, p, now)
	pl.Tell = Situation(rec, st, p, cand)
	pl.Push = pl.Tell.What != "" && (st.Told == nil || *st.Told != pl.Tell)
	return pl
}

// Pending is what the loop schedules for an import without asking anyone:
// due, the newest version whose wait is over when the policy would install
// it now (pending confirmation that it is still published); next, when the
// wait of a version newer than that ends (zero: none). Only mode auto,
// neither held nor pinned, has either; a version that failed or waits for
// a review has neither.
func Pending(rec deployments.ImportRecord, st State, p Policy, now time.Time) (due *Seen, next time.Time) {
	if p.Mode != deployments.ImportAuto || rec.Follow.Kind == gitsrc.FollowPin || rec.Hold != nil || st.Moved != nil {
		return nil, time.Time{}
	}
	idx := -1
	for i := len(st.Seen) - 1; i >= 0; i-- {
		if !st.Seen[i].Seen.Add(p.Wait).After(now) {
			idx = i
			break
		}
	}
	if idx >= 0 && !blocked(st, st.Seen[idx].Commit) && st.Seen[idx].Commit != rec.Current.Commit {
		e := st.Seen[idx]
		due = &e
	}
	for _, e := range st.Seen[idx+1:] {
		if blocked(st, e.Commit) {
			continue
		}
		if at := e.Seen.Add(p.Wait); next.IsZero() || at.Before(next) {
			next = at
		}
	}
	return due, next
}

// Situation is what waits for the tile's managers (spec §4.6), given the
// candidate (in mode notify: the newest version seen): an update that
// failed, one that needs a review, one waiting for them (mode notify), the
// last three checks failed — in that order; a version newer than the one
// that failed or waits for a review is told as an update instead (mode
// notify). Nothing for an automatic update: the deploy log has it.
func Situation(rec deployments.ImportRecord, st State, p Policy, cand *Seen) Told {
	waiting := p.Mode == deployments.ImportNotify && rec.Follow.Kind != gitsrc.FollowPin && rec.Hold == nil && st.Moved == nil &&
		cand != nil && cand.Commit != rec.Current.Commit
	switch {
	case st.Moved != nil && st.Moved.Again: // first: nothing installs, and the name may be someone else's
		return Told{What: TellMovedBack}
	case st.Moved != nil:
		return Told{What: TellMoved}
	case st.Failed != nil && !(waiting && cand.Commit != st.Failed.Commit):
		return Told{Commit: st.Failed.Commit, What: TellFailed}
	case st.Review != nil && !(waiting && cand.Commit != st.Review.Commit):
		return Told{Commit: st.Review.Commit, What: TellReview}
	case waiting:
		return Told{Commit: cand.Commit, What: TellUpdate}
	case st.Check.Failures >= unreachableAfter:
		return Told{What: TellUnreachable}
	}
	return Told{}
}

// unreachableAfter is how many failed checks in a row the managers are
// told of.
const unreachableAfter = 3

// newest is the newest entry of seen, nil when none.
func newest(st State) *Seen {
	if len(st.Seen) == 0 {
		return nil
	}
	e := st.Seen[len(st.Seen)-1]
	return &e
}
