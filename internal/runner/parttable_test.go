package runner

import (
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/registry"
)

// lookedDuring is how many people's partitions' states the runner looked at
// while f ran.
func (w *partWorld) lookedDuring(f func()) int {
	at := func() int {
		w.r.mu.Lock()
		defer w.r.mu.Unlock()
		return w.r.parts.table.looked
	}
	before := at()
	f()
	return at() - before
}

// A request to a person's instance, and the question whether one runs, look
// at that person's and at nobody else's, however many people there are. (They
// looked at everybody's: 70 µs of each request with a thousand.)
func TestPartitionRequestLooksAtItsOwnOnly(t *testing.T) {
	w := newPartWorld(t, userOnly, registry.Manifest{})
	w.r.PartitionCapsFor = func(string) (int, int) { return 1000, 1000 }
	const people = 300
	for i := range people {
		if got := w.ensure(fmt.Sprintf("user:p%d", i)); got != "g1" {
			t.Fatalf("p%d: %s", i, got)
		}
	}
	other := &registry.Component{Path: "apps/y", Manifest: w.c.Manifest}
	setMode(w.r, "apps/y", userOnly)
	if got := answer(w.r.EnsurePartition(context.Background(), other, "main", "user:p7", StartInteractive)); got != "g1" {
		t.Fatalf("p7 on another tile: %s", got)
	}
	if n := w.lookedDuring(func() { w.ensure("user:p7") }); n > 1 {
		t.Errorf("a request of p7's looked at %d of %d people's states, want p7's alone", n, people)
	}
	if n := w.lookedDuring(func() { w.r.TrackPartition("apps/x", "main", "user:p7", false)() }); n > 1 {
		t.Errorf("tracking p7's request looked at %d states", n)
	}
	for scope, want := range map[string]bool{"apps/x": true, "apps/y": true, "apps/z": false} {
		if n := w.lookedDuring(func() {
			if got := w.r.PartitionRunning(scope, fakePkey("user:p7")); got != want {
				t.Errorf("PartitionRunning(%s) = %v, want %v", scope, got, want)
			}
		}); n > 2 {
			t.Errorf("asked whether p7 runs in %s, it looked at %d states: p7 has 2", scope, n)
		}
	}
	if n := w.lookedDuring(func() { w.r.partStates("apps/y") }); n > 1 {
		t.Errorf("apps/y's states: looked at %d, it has one", n)
	}
}

// Whatever is added and taken out in whatever order, each way into the table
// answers what a look at all of them would.
func TestPartTable(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2))
	var tb partTable
	naive := map[string]*state{}
	drains := map[*state]int{}
	var stopped []*state
	tiles, people := []string{"a", "a/b", "ab", "c"}, []string{"ann", "bob", "cid"}
	same := func(what string, got []*state, keep func(*state) bool) {
		t.Helper()
		var want []*state
		for _, s := range naive {
			if keep(s) {
				want = append(want, s)
			}
		}
		if len(got) != len(want) || slices.ContainsFunc(got, func(s *state) bool { return !slices.Contains(want, s) }) {
			t.Fatalf("%s: %d states, a look at all says %d", what, len(got), len(want))
		}
	}
	for step := range 20_000 {
		tile, dep := tiles[rnd.IntN(len(tiles))], []string{"main", "dev"}[rnd.IntN(2)]
		who, account := people[rnd.IntN(len(people))], rnd.IntN(2) // a person deleted and made again has another pkey
		part, pkey := "user:"+who, fmt.Sprintf("u-%s%d", who, account)
		key := partStateKey(tile, dep, pkey)
		switch s := naive[key]; {
		case s == nil && rnd.IntN(3) > 0:
			s = &state{comp: tile, dep: dep, pt: &partInfo{part: part, pkey: pkey}}
			tb.add(key, s)
			naive[key] = s
		case s != nil && rnd.IntN(2) == 0:
			tb.drop(key, s)
			tb.drop(key, s) // once more: it is gone
			delete(naive, key)
			tb.drains(s, 1)
			drains[s]++
			stopped = append(stopped, s)
		case len(stopped) > 0:
			i := rnd.IntN(len(stopped))
			tb.drains(stopped[i], -1)
			drains[stopped[i]]--
			stopped = slices.Delete(stopped, i, i+1)
		}
		if tb.get(key) != naive[key] {
			t.Fatalf("step %d: get", step)
		}
		same("of all", tb.of(""), func(*state) bool { return true })
		same("of "+tile, tb.of(tile), func(s *state) bool { return s.comp == tile })
		same("earlier", tb.earlier(tile, dep, part, pkey), func(s *state) bool {
			return s.comp == tile && s.dep == dep && s.pt.part == part && s.pt.pkey != pkey
		})
		want := false
		in := func(s *state) bool {
			return s.pt.pkey == pkey && (s.comp == tile || strings.HasPrefix(s.comp, tile+"/"))
		}
		for _, s := range naive {
			want = want || in(s)
		}
		for s, n := range drains {
			want = want || n > 0 && in(s)
		}
		if got := tb.personIn(tile, pkey); got != want {
			t.Fatalf("step %d: %s in %s: %v, want %v", step, pkey, tile, got, want)
		}
	}
	for key, s := range naive {
		tb.drop(key, s)
	}
	for _, s := range stopped {
		tb.drains(s, -1)
	}
	if n := len(tb.byKey) + len(tb.byTile) + len(tb.byPerson) + len(tb.byPlace) + len(tb.draining); n != 0 {
		t.Errorf("%d entries are left of nothing", n)
	}
}
