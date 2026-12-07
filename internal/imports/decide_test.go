package imports

import (
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/gitsrc"
)

var t0 = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

const day = 24 * time.Hour

func id(name string) string {
	h := sha1.Sum([]byte(name))
	return hex.EncodeToString(h[:])
}

func ver(name string) gitsrc.Version { return gitsrc.Version{Commit: id(name), Subject: name} }

func tagged(tag, name string) gitsrc.Version {
	v := ver(name)
	v.Tag = tag
	return v
}

func branchRec(current string) deployments.ImportRecord {
	return deployments.ImportRecord{
		Source:  gitsrc.Source{Spec: "github.com/acme/tiles/calendar", URL: "https://github.com/acme/tiles", Folder: "calendar", Follow: gitsrc.Follow{Kind: gitsrc.FollowBranch, Name: "main"}},
		Current: deployments.ImportVersion{Version: ver(current)},
	}
}

func tagsRec(tag, current string) deployments.ImportRecord {
	r := branchRec(current)
	r.Follow = gitsrc.Follow{Kind: gitsrc.FollowTags}
	r.Current.Tag = tag
	return r
}

func auto(wait time.Duration) Policy {
	return Policy{Mode: deployments.ImportAuto, Wait: wait, Every: day}
}

// sim is one import under the policy, step by step: a check (Observe), the
// choice (Candidate, asking published of what the check doesn't settle),
// the decision, and an install that goes through at once unless failing
// says otherwise.
type sim struct {
	t       *testing.T
	rec     deployments.ImportRecord
	st      State
	pol     Policy
	branch  []gitsrc.Version // the branch, oldest first (a branch import)
	tags    map[string]gitsrc.Version
	asked   []string // what published was asked of, by subject
	failing map[string]string
	review  map[string]string
	install []string // what was installed, by subject
}

func (s *sim) heads() gitsrc.Heads {
	if s.rec.Follow.Kind == gitsrc.FollowTags {
		var vs []gitsrc.Version
		for _, v := range s.tags {
			vs = append(vs, v)
		}
		slices.SortFunc(vs, func(a, b gitsrc.Version) int {
			if gitsrc.TagLess(s.rec.Follow.Name, a.Tag, b.Tag) {
				return 1
			}
			return -1
		})
		return gitsrc.Heads{Versions: vs}
	}
	return gitsrc.Heads{Versions: []gitsrc.Version{s.branch[len(s.branch)-1]}}
}

func (s *sim) published(e Seen) (bool, error) {
	s.asked = append(s.asked, e.Subject)
	if s.rec.Follow.Kind == gitsrc.FollowTags {
		for _, v := range s.tags {
			if v.Commit == e.Commit {
				return true, nil
			}
		}
		return false, nil
	}
	for _, v := range s.branch {
		if v.Commit == e.Commit {
			return true, nil
		}
	}
	return false, nil
}

// step runs a check at now (check false: the end of a wait, no check) and
// what the policy does after it.
func (s *sim) step(now time.Time, check bool) Plan {
	var fresh *gitsrc.Heads
	if check {
		h := s.heads()
		fresh = &h
		s.st, _ = Observe(s.rec, s.st, h, now)
	}
	cand, st, err := Candidate(s.rec, s.st, s.pol, now, fresh, s.published)
	if err != nil {
		s.t.Fatal(err)
	}
	s.st = st
	pl := Decide(s.rec, s.st, s.pol, now, cand)
	if pl.Push {
		t := pl.Tell
		s.st.Told = &t
	} else if pl.Tell.What == "" {
		s.st.Told = nil
	}
	if pl.Install == "" {
		return pl
	}
	e := *cand
	switch {
	case s.review[e.Subject] != "":
		s.st.Review = &Review{Commit: e.Commit, Why: s.review[e.Subject]}
	case s.failing[e.Subject] != "":
		s.st.Failed = &Failed{Commit: e.Commit, Error: s.failing[e.Subject], At: now}
	default:
		s.install = append(s.install, e.Subject)
		s.rec.Current = deployments.ImportVersion{Version: gitsrc.Version{Commit: e.Commit, Tag: e.Tag, Subject: e.Subject}}
		s.st = Fit(s.rec, s.st)
	}
	return pl
}

func subjects(seen []Seen) []string {
	var out []string
	for _, e := range seen {
		out = append(out, e.Subject)
	}
	return out
}

// D289 — wait 0: a branch's new head installs at the check that sees it.
func TestDecideWaitZero(t *testing.T) {
	s := &sim{t: t, rec: branchRec("a"), pol: auto(0), branch: []gitsrc.Version{ver("a"), ver("b")}}
	if pl := s.step(t0, true); pl.Install != id("b") || len(s.asked) != 0 {
		t.Fatalf("plan %+v, asked %v", pl, s.asked)
	}
	if len(s.st.Seen) != 0 || s.rec.Current.Commit != id("b") {
		t.Fatalf("after the install: seen %v, current %s", subjects(s.st.Seen), s.rec.Current.Subject)
	}
	if pl := s.step(t0.Add(day), true); pl != (Plan{}) {
		t.Fatalf("nothing new: %+v", pl)
	}
}

// D289 — a one-day wait, a daily check, a branch that gets a commit every
// day: each day's check installs the version first seen the day before.
// The first-seen time is the check's, never the commit's own date.
func TestDecideDailyWait(t *testing.T) {
	s := &sim{t: t, rec: branchRec("d0"), pol: auto(day), branch: []gitsrc.Version{ver("d0")}}
	for d := 1; d <= 5; d++ {
		v := ver(fmt.Sprintf("d%d", d))
		v.Committed = t0.Add(-30 * day).Format(time.RFC3339) // an old date its author wrote: never trusted
		s.branch = append(s.branch, v)
		now := t0.Add(time.Duration(d) * day)
		pl := s.step(now, true)
		want := []string(nil)
		if d >= 2 {
			want = []string{fmt.Sprintf("d%d", d-1)}
		}
		if got := s.install[max(0, len(s.install)-len(want)):]; len(want) > 0 && !slices.Equal(got, want) || len(want) == 0 && len(s.install) > 0 {
			t.Fatalf("day %d: installed %v, want %v", d, s.install, want)
		}
		if d >= 2 && pl.Install != id(fmt.Sprintf("d%d", d-1)) {
			t.Fatalf("day %d: %+v", d, pl)
		}
		if got := subjects(s.st.Seen); !slices.Equal(got, []string{fmt.Sprintf("d%d", d)}) {
			t.Fatalf("day %d: seen %v", d, got)
		}
		if !s.st.Seen[0].Seen.Equal(now) {
			t.Fatalf("day %d: first seen %v, want the check's %v", d, s.st.Seen[0].Seen, now)
		}
	}
	if !slices.Equal(s.install, []string{"d1", "d2", "d3", "d4"}) {
		t.Fatalf("installed %v", s.install)
	}
	// yesterday's head was confirmed as an ancestor of today's: one call a day
	if !slices.Equal(s.asked, []string{"d1", "d2", "d3", "d4"}) {
		t.Fatalf("published asked of %v", s.asked)
	}
	// between checks the plan wakes when the newest version's wait ends
	if _, next := Pending(s.rec, s.st, s.pol, t0.Add(5*day+time.Hour)); !next.Equal(t0.Add(6 * day)) {
		t.Fatalf("next %v", next)
	}
}

// D289 — the newest version is retracted (the branch is reset past it):
// it is dropped when chosen, the older one is installed, and it is never
// installed later. Only the candidates are asked about, never every entry.
func TestDecideRetracted(t *testing.T) {
	s := &sim{t: t, rec: branchRec("a"), pol: auto(day), branch: []gitsrc.Version{ver("a"), ver("b")}}
	s.step(t0, true) // b seen
	s.branch = append(s.branch, ver("bad"))
	s.step(t0.Add(time.Hour), true) // bad seen
	s.branch = []gitsrc.Version{ver("a"), ver("b"), ver("c")}
	if pl := s.step(t0.Add(day+2*time.Hour), true); pl.Install != id("b") { // c seen; bad matured but gone
		t.Fatalf("plan %+v (seen %v)", pl, subjects(s.st.Seen))
	}
	if !slices.Equal(s.asked, []string{"bad", "b"}) || !slices.Equal(subjects(s.st.Seen), []string{"c"}) {
		t.Fatalf("asked %v, seen %v", s.asked, subjects(s.st.Seen))
	}
	for h := 3; h < 72; h++ {
		s.step(t0.Add(day+time.Duration(h)*time.Hour), h%24 == 2)
	}
	if !slices.Equal(s.install, []string{"b", "c"}) {
		t.Fatalf("installed %v", s.install)
	}
}

// D289 — version tags: a newer tag that appears before an older one's wait
// ended waits its own wait; when both have waited, the newest installs and
// the older goes with it. A tag that moved: the old commit is dropped by
// the check that sees it, the new one waits from then.
func TestDecideTags(t *testing.T) {
	s := &sim{t: t, rec: tagsRec("v1.0", "r1.0"), pol: auto(day), tags: map[string]gitsrc.Version{"v1.0": tagged("v1.0", "r1.0")}}
	s.tags["v1.1"] = tagged("v1.1", "r1.1")
	s.step(t0, true)
	s.tags["v1.2"] = tagged("v1.2", "r1.2")
	s.step(t0.Add(12*time.Hour), true)
	if got := subjects(s.st.Seen); !slices.Equal(got, []string{"r1.1", "r1.2"}) {
		t.Fatalf("seen %v", got)
	}
	if pl := s.step(t0.Add(day), false); pl.Install != id("r1.1") || len(s.asked) != 1 {
		t.Fatalf("v1.1's wait ended: %+v, asked %v", pl, s.asked)
	}
	if pl := s.step(t0.Add(day+12*time.Hour), false); pl.Install != id("r1.2") {
		t.Fatalf("v1.2's: %+v", pl)
	}
	// both waited before anything ran: the newest, the older dropped
	s.tags["v1.3"] = tagged("v1.3", "r1.3")
	s.step(t0.Add(2*day), true)
	s.tags["v1.4"] = tagged("v1.4", "r1.4")
	s.step(t0.Add(2*day+time.Hour), true)
	if pl := s.step(t0.Add(4*day), true); pl.Install != id("r1.4") || len(s.st.Seen) != 0 || s.rec.Current.Tag != "v1.4" {
		t.Fatalf("both waited: %+v, seen %v", pl, subjects(s.st.Seen))
	}
	// a tag that moved
	s.tags["v1.5"] = tagged("v1.5", "r1.5")
	s.step(t0.Add(5*day), true)
	s.tags["v1.5"] = tagged("v1.5", "r1.5-again")
	s.st, _ = Observe(s.rec, s.st, s.heads(), t0.Add(5*day+20*time.Hour))
	if got := subjects(s.st.Seen); !slices.Equal(got, []string{"r1.5-again"}) || !s.st.Seen[0].Seen.Equal(t0.Add(5*day+20*time.Hour)) {
		t.Fatalf("moved: %v", s.st.Seen)
	}
	if pl := s.step(t0.Add(6*day), true); pl.Install != "" {
		t.Fatalf("the moved tag's wait counts from when it moved: %+v", pl)
	}
	if pl := s.step(t0.Add(6*day+20*time.Hour), false); pl.Install != id("r1.5-again") {
		t.Fatalf("after its wait: %+v", pl)
	}
	if slices.Contains(s.install, "r1.5") {
		t.Fatalf("the moved tag's old commit was installed: %v", s.install)
	}
	// a tag below the one it runs is never seen; nor is one deleted
	s.tags["v1.4.1"] = tagged("v1.4.1", "r1.4.1")
	s.tags["v1.6"] = tagged("v1.6", "r1.6")
	s.step(t0.Add(7*day), true)
	delete(s.tags, "v1.6")
	if st, ob := Observe(s.rec, s.st, s.heads(), t0.Add(7*day+time.Hour)); len(st.Seen) != 0 || len(ob.Dropped) != 1 {
		t.Fatalf("deleted: %v %+v", subjects(st.Seen), ob)
	}
}

// D289 — held and pinned: nothing installs, nothing is told as an update,
// nothing wakes; a pin keeps the newer tags for people to read.
func TestDecideHeldPinned(t *testing.T) {
	s := &sim{t: t, rec: branchRec("a"), pol: auto(0), branch: []gitsrc.Version{ver("a"), ver("b")}}
	s.rec.Hold = &deployments.ImportHold{Commit: id("a"), Why: "rolled back"}
	if pl := s.step(t0, true); pl != (Plan{}) || len(s.st.Seen) != 1 {
		t.Fatalf("held: %+v %v", pl, subjects(s.st.Seen))
	}
	s.pol.Mode = deployments.ImportNotify
	if pl := s.step(t0.Add(day), true); pl != (Plan{}) {
		t.Fatalf("held, notify: %+v", pl)
	}
	if due, next := Pending(s.rec, s.st, auto(0), t0.Add(day)); due != nil || !next.IsZero() {
		t.Fatalf("held pending: %v %v", due, next)
	}
	s.rec.Hold = nil
	if pl := s.step(t0.Add(2*day), true); pl.Tell.What != TellUpdate || !pl.Push {
		t.Fatalf("resumed, notify: %+v", pl)
	}

	pin := tagsRec("v1.0", "r1.0")
	pin.Follow = gitsrc.Follow{Kind: gitsrc.FollowPin, Name: "v1.0"}
	h := gitsrc.Heads{Versions: []gitsrc.Version{tagged("v1.0", "r1.0")}, NewerTags: []string{"v1.2", "v1.1"}}
	st, ob := Observe(pin, State{}, h, t0)
	if len(st.Seen) != 0 || len(ob.Added) != 0 || !slices.Equal(st.Check.NewerTags, []string{"v1.2", "v1.1"}) {
		t.Fatalf("pin: %+v %+v", st, ob)
	}
	st.Seen = []Seen{{Commit: id("r1.2"), Tag: "v1.2", Seen: t0}}
	if c, _, _ := Candidate(pin, st, auto(0), t0.Add(day), &h, nil); c != nil {
		t.Fatalf("pin candidate %v", c)
	}
	if due, next := Pending(pin, st, auto(0), t0.Add(day)); due != nil || !next.IsZero() {
		t.Fatalf("pin pending: %v %v", due, next)
	}
}

// D289 — mode notify: nothing installs; the managers are told once per
// newest version, again for a newer one; the wait doesn't apply (a person
// installs it).
func TestDecideNotify(t *testing.T) {
	s := &sim{t: t, rec: branchRec("a"), pol: Policy{Mode: deployments.ImportNotify, Wait: 3 * day, Every: day}, branch: []gitsrc.Version{ver("a"), ver("b")}}
	pl := s.step(t0, true)
	if pl.Install != "" || pl.Tell != (Told{Commit: id("b"), What: TellUpdate}) || !pl.Push || !pl.Wake.IsZero() {
		t.Fatalf("first sight: %+v", pl)
	}
	if pl := s.step(t0.Add(day), true); pl.Push || pl.Tell.Commit != id("b") {
		t.Fatalf("told again: %+v", pl)
	}
	s.branch = append(s.branch, ver("c"))
	if pl := s.step(t0.Add(2*day), true); !pl.Push || pl.Tell.Commit != id("c") {
		t.Fatalf("a newer one: %+v", pl)
	}
	if len(s.install) != 0 || len(s.asked) != 0 {
		t.Fatalf("installed %v, asked %v", s.install, s.asked)
	}
	// a person installs it: nothing waits, told is cleared
	s.rec.Current = deployments.ImportVersion{Version: ver("c")}
	s.st = Fit(s.rec, s.st)
	if pl := s.step(t0.Add(3*day), true); pl.Tell.What != "" || s.st.Told != nil {
		t.Fatalf("after a person's install: %+v %+v", pl, s.st.Told)
	}
}

// D289 — an install that failed isn't retried for the same commit, is for
// a newer one; a review the same; each told once.
func TestDecideFailedReview(t *testing.T) {
	s := &sim{t: t, rec: branchRec("a"), pol: auto(0), branch: []gitsrc.Version{ver("a"), ver("b")},
		failing: map[string]string{"b": "the backend didn't build"}, review: map[string]string{"c": "asks for another partition mode"}}
	if pl := s.step(t0, true); pl.Install != id("b") || s.st.Failed == nil {
		t.Fatalf("b: %+v %+v", pl, s.st.Failed)
	}
	pl := s.step(t0.Add(day), true)
	if pl.Install != "" || pl.Tell != (Told{Commit: id("b"), What: TellFailed}) || !pl.Push {
		t.Fatalf("b again: %+v", pl)
	}
	if pl := s.step(t0.Add(2*day), true); pl.Install != "" || pl.Push {
		t.Fatalf("b a third time: %+v", pl)
	}
	s.branch = append(s.branch, ver("c"))
	if pl := s.step(t0.Add(3*day), true); pl.Install != id("c") || s.st.Review == nil {
		t.Fatalf("c: %+v", pl)
	}
	if pl := s.step(t0.Add(4*day), true); pl.Install != "" || pl.Tell.What != TellFailed {
		t.Fatalf("c waits for a review, b's failure is older: %+v", pl)
	}
	s.st.Failed = nil
	if pl := s.step(t0.Add(5*day), true); pl.Install != "" || pl.Tell != (Told{Commit: id("c"), What: TellReview}) || !pl.Push {
		t.Fatalf("the review told: %+v", pl)
	}
	s.branch = append(s.branch, ver("d"))
	if pl := s.step(t0.Add(6*day), true); pl.Install != id("d") || !slices.Equal(s.install, []string{"d"}) {
		t.Fatalf("d: %+v %v", pl, s.install)
	}
	if s.st.Review != nil && indexOf(s.st.Seen, s.st.Review.Commit) >= 0 {
		t.Fatalf("c still ahead after d: %v", subjects(s.st.Seen))
	}
	// in mode notify a newer version than the failed one is told as an update
	st := State{Seen: []Seen{{Commit: id("x"), Seen: t0}, {Commit: id("y"), Seen: t0}}, Failed: &Failed{Commit: id("x")}}
	notify := Policy{Mode: deployments.ImportNotify}
	if got := Situation(branchRec("a"), st, notify, &st.Seen[1]); got != (Told{Commit: id("y"), What: TellUpdate}) {
		t.Fatalf("notify past a failure: %+v", got)
	}
	if got := Situation(branchRec("a"), st, notify, &st.Seen[0]); got.What != TellFailed {
		t.Fatalf("notify, the failed one newest: %+v", got)
	}
	st.Check.Failures = 3
	st.Failed = nil
	if got := Situation(branchRec("a"), st, auto(0), nil); got != (Told{What: TellUnreachable}) {
		t.Fatalf("three failed checks: %+v", got)
	}
}

// D289 — the clock going back: first-seen times stay as written, a version
// waits from them (longer, never shorter), a new version seen at the
// earlier time keeps its place after the ones seen before it.
func TestDecideClockBack(t *testing.T) {
	s := &sim{t: t, rec: branchRec("a"), pol: auto(day), branch: []gitsrc.Version{ver("a"), ver("b")}}
	s.step(t0.Add(5*day), true)
	pl := s.step(t0.Add(3*day), true)
	if pl.Install != "" || !pl.Wake.Equal(t0.Add(6*day)) || !s.st.Seen[0].Seen.Equal(t0.Add(5*day)) {
		t.Fatalf("back two days: %+v %v", pl, s.st.Seen)
	}
	s.branch = append(s.branch, ver("c"))
	s.step(t0.Add(3*day+time.Hour), true)
	if got := subjects(s.st.Seen); !slices.Equal(got, []string{"b", "c"}) {
		t.Fatalf("seen %v", got)
	}
	if pl := s.step(t0.Add(4*day+time.Hour), false); pl.Install != id("c") {
		t.Fatalf("c waited a day from its own first sight: %+v", pl)
	}
	// a check time far ahead of a clock that went back is replaced
	st := State{Check: Check{Next: t0.Add(10 * day)}}
	if n, ok := saneNext(st, t0, day, "ws", "apps/a"); ok || !n.After(t0) || n.After(t0.Add(day)) {
		t.Fatalf("saneNext %v %v", n, ok)
	}
	st.Check.Next = t0.Add(time.Hour)
	if n, ok := saneNext(st, t0, day, "ws", "apps/a"); !ok || !n.Equal(t0.Add(time.Hour)) {
		t.Fatalf("a sane next: %v %v", n, ok)
	}
}

// D289 — what seen keeps: a first-seen time never moves; at most 32
// entries, the oldest dropped; after an install, the version and every
// older one go; a state of another source starts again.
func TestObserveSeen(t *testing.T) {
	rec := branchRec("a")
	st, ob := Observe(rec, State{}, gitsrc.Heads{Versions: []gitsrc.Version{ver("b")}}, t0)
	st2, ob2 := Observe(rec, st, gitsrc.Heads{Versions: []gitsrc.Version{ver("b")}}, t0.Add(day))
	if len(ob.Added) != 1 || len(ob2.Added) != 0 || !st2.Seen[0].Seen.Equal(t0) {
		t.Fatalf("seen twice: %+v %+v", st2.Seen, ob2)
	}
	if st, _ := Observe(rec, st, gitsrc.Heads{Versions: []gitsrc.Version{ver("a")}}, t0); len(st.Seen) != 1 {
		t.Fatalf("the head back at what it runs: %v", subjects(st.Seen))
	}
	tr := tagsRec("v1.0", "r1.0")
	var h gitsrc.Heads
	for i := 40; i >= 1; i-- {
		h.Versions = append(h.Versions, tagged(fmt.Sprintf("v1.%d", i), fmt.Sprintf("r1.%d", i)))
	}
	st, _ = Observe(tr, State{}, h, t0)
	if len(st.Seen) != maxSeen || st.Seen[0].Tag != "v1.9" || st.Seen[31].Tag != "v1.40" {
		t.Fatalf("40 tags: %d, %s…%s", len(st.Seen), st.Seen[0].Tag, st.Seen[len(st.Seen)-1].Tag)
	}
	tr.Current = deployments.ImportVersion{Version: tagged("v1.20", "r1.20")}
	if st := Fit(tr, st); len(st.Seen) != 20 || st.Seen[0].Tag != "v1.21" {
		t.Fatalf("after v1.20: %d %s", len(st.Seen), st.Seen[0].Tag)
	}
	// a folder's own tags order by their version (gitsrc's reading, of the follow's prefix)
	if !gitsrc.TagLess("calendar/", "calendar/v1.9", "calendar/v1.10") || gitsrc.TagLess("calendar/", "calendar/v2", "v1.10") {
		t.Fatal("folder tags")
	}
	// another source: what was seen goes, the check's time stays
	st = State{For: "old", Seen: []Seen{{Commit: id("x")}}, Failed: &Failed{Commit: id("x")}, Check: Check{Next: t0, Failures: 2, Error: "x"}}
	if st := Fit(rec, st); len(st.Seen) != 0 || st.Failed != nil || !st.Check.Next.Equal(t0) || st.Check.Failures != 0 || st.For != sourceKey(rec.Source) {
		t.Fatalf("another source: %+v", st)
	}
}

// Candidate stops at an error asking: nothing is chosen, what it learned
// before stays.
func TestCandidateError(t *testing.T) {
	rec := branchRec("a")
	st := State{For: sourceKey(rec.Source), Seen: []Seen{{Commit: id("b"), Subject: "b", Seen: t0}, {Commit: id("c"), Subject: "c", Seen: t0}}}
	calls := 0
	c, after, err := Candidate(rec, st, auto(0), t0, nil, func(e Seen) (bool, error) {
		calls++
		if e.Subject == "c" {
			return false, nil
		}
		return false, errors.New("couldn't reach github.com")
	})
	if c != nil || err == nil || calls != 2 || !slices.Equal(subjects(after.Seen), []string{"b"}) {
		t.Fatalf("%v %v %d %v", c, err, calls, subjects(after.Seen))
	}
}

// D289 — version tags of a prefix (spec §2.1, read as gitsrc reads them):
// a folder import following calendar-v* or tiles/calendar/v* orders its
// tags by their version, newest last; a tag of another prefix or another
// form (v2.0.0-rc1, a tile's sibling's) is no version of it.
func TestObservePrefixedTags(t *testing.T) {
	for _, prefix := range []string{"calendar-", "tiles/calendar/"} {
		rec := deployments.ImportRecord{Source: gitsrc.Source{Spec: "github.com/acme/tiles/calendar", URL: "https://github.com/acme/tiles", Folder: "tiles/calendar",
			Follow: gitsrc.Follow{Kind: gitsrc.FollowTags, Name: prefix}},
			Current: deployments.ImportVersion{Version: gitsrc.Version{Commit: id("a"), Tag: prefix + "v1.2.0"}}}
		h := gitsrc.Heads{Versions: []gitsrc.Version{
			{Commit: id("d"), Tag: prefix + "v1.10.0"}, {Commit: id("c"), Tag: prefix + "v1.3.0"}, {Commit: id("b"), Tag: prefix + "v1.2.1"},
			{Commit: id("a"), Tag: prefix + "v1.2.0"}, {Commit: id("z"), Tag: prefix + "v1.1.9"},
			{Commit: id("x"), Tag: "mail-v9.0.0"}, {Commit: id("y"), Tag: prefix + "v2.0.0-rc1"},
		}}
		st, ob := Observe(rec, State{}, h, t0)
		var got []string
		for _, e := range st.Seen {
			got = append(got, e.Tag)
		}
		want := []string{prefix + "v1.2.1", prefix + "v1.3.0", prefix + "v1.10.0"}
		if strings.Join(got, " ") != strings.Join(want, " ") || len(ob.Added) != 3 {
			t.Errorf("%s: seen %v (added %d), want %v", prefix, got, len(ob.Added), want)
		}
		if n := newest(st); n == nil || n.Tag != prefix+"v1.10.0" {
			t.Errorf("%s: newest %+v", prefix, n)
		}
		// after an install of v1.3.0, the older two go
		rec.Current = deployments.ImportVersion{Version: gitsrc.Version{Commit: id("c"), Tag: prefix + "v1.3.0"}}
		if st := Fit(rec, st); len(st.Seen) != 1 || st.Seen[0].Tag != prefix+"v1.10.0" {
			t.Errorf("%s: after v1.3.0: %+v", prefix, st.Seen)
		}
	}
}

// D289 — what a failed deploy's text reads as in the alert: a build's
// heading is said in words, any other first line kept, a dangling colon off.
func TestDeploySentence(t *testing.T) {
	for in, want := range map[string]string{
		"build failed:":                         "the backend didn't build",
		"build failed:\n./main.go:3:1: syntax":  "the backend didn't build",
		"health check failed: no answer in 30s": "health check failed: no answer in 30s",
		"interrupted: xbind restarted:":         "interrupted: xbind restarted",
	} {
		if got := deploySentence(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
