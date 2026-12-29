package boot

import (
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/runner"
	"github.com/xbin-dev/xbin/internal/turnhold"
	"github.com/xbin-dev/xbin/internal/watch"
)

// covers D344 — the save router with the turn hold: a held tile's batch is
// remembered, not driven (its nested tile and every other tile are driven as
// today); a paused tile is untouched (its notice, nothing held); the last
// holder letting go drives the batch once, through routeBatch, with the
// last save's time; the setting off drives everything at once.
func TestHeldBatchRouting(t *testing.T) {
	ws := testWS(t)
	lrWriteFiles(t, ws, map[string]string{
		"apps/x/xbin.json":         `{"runtime":"go"}`,
		"apps/x/backend/main.go":   `package main`,
		"apps/x/sub/xbin.json":     `{"runtime":"static"}`,
		"apps/x/sub/index.html":    `<p>sub</p>`,
		"apps/y/xbin.json":         `{"runtime":"static"}`,
		"apps/y/index.html":        `<p>y</p>`,
		"apps/paused/xbin.json":    `{"runtime":"go"}`,
		"apps/paused/backend/a.go": `package main`,
	})
	reg, err := registry.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	gate := &lrGate{lr: map[string]string{"apps/paused": ""}}
	hub := events.NewHub()
	ch, cancel := hub.Subscribe(nil)
	defer cancel()
	on := true
	var changed []string
	var savedAt []time.Time
	note := func(c *registry.Component, dep string, saved time.Time) {
		changed = append(changed, c.Path+"@"+dep)
		savedAt = append(savedAt, saved)
	}
	tr := &turnhold.Tracker{Enabled: func() bool { return on }}
	tr.Release = func(tile string, w turnhold.Withheld) { releaseHeld(reg, gate, hub, note, tile, w) }
	batch := func(saved time.Time, paths ...string) lrOut {
		t.Helper()
		changed, savedAt = nil, nil
		reload, restart := changedComponents(reg, paths)
		each := tileSaved(reg, reload, watch.Event{Paths: paths, Last: saved}) // one time for all: a batch without At
		routeBatch(reload, restart, gate, hub, func(c *registry.Component, dep string) { note(c, dep, each[c.Path]) }, heldBatch(tr, reg, paths, each))
		out := lrOut{events: lrDrain(t, ch), changed: slices.Clone(changed), moved: slices.Sorted(slices.Values(gate.moved))}
		sort.Strings(out.changed)
		gate.moved = nil
		return out
	}
	t1, t2 := time.Unix(1000, 0), time.Unix(2000, 0)
	// a save made now: after any release before it (one seen before a
	// release is what that release already read, and is not driven again)
	now := func() time.Time {
		for was := time.Now(); ; {
			if n := time.Now(); n.After(was) {
				return n
			}
		}
	}

	// nobody holds anything: the batch is today's, and the setting (a file)
	// is never read on the save path (D119d)
	asked := 0
	tr.Enabled = func() bool { asked++; return on }
	if got := batch(t1, "apps/x/backend/main.go", "apps/y/index.html"); len(got.events) != 2 || asked != 0 {
		t.Fatalf("a batch with nothing held drove %+v and read the setting %d times", got, asked)
	}

	tr.Hold("apps/x", "s1", "r1", true)
	tr.Hold("apps/paused", "s2", "r2", true)
	got := batch(t1, "apps/x/backend/main.go", "apps/x/sub/index.html", "apps/y/index.html", "apps/paused/backend/a.go")
	want := lrOut{events: []string{lrReloadEv("apps/x/sub"), lrReloadEv("apps/y")}, changed: []string{"apps/x/sub@main", "apps/y@main"}, moved: []string{"apps/paused"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("a batch with apps/x held drove\n  %+v\nwant\n  %+v", got, want)
	}
	if st := tr.StatusOf("apps/x"); !st.Held || st.Changed != 1 || !reflect.DeepEqual(st.Paths, []string{"backend/main.go"}) {
		t.Fatalf("apps/x's hold: %+v", st)
	}
	if st := tr.StatusOf("apps/paused"); st.Changed != 0 {
		t.Fatalf("a paused tile's save was withheld: %+v", st)
	}
	// a second save: still nothing driven for apps/x
	if got := batch(t2, "apps/x/xbin.json"); len(got.events) != 0 || len(got.changed) != 0 {
		t.Fatalf("a second save of a held tile drove %+v", got)
	}
	// the turn ends: one reload, one rebuild, the last save's time
	changed, savedAt = nil, nil
	tr.Hold("apps/x", "s1", "r1", false)
	if evs := lrDrain(t, ch); !reflect.DeepEqual(evs, []string{lrReloadEv("apps/x")}) {
		t.Fatalf("the release published %q", evs)
	}
	if !reflect.DeepEqual(changed, []string{"apps/x@main"}) || !savedAt[0].Equal(t2) {
		t.Fatalf("the release rebuilt %q at %v", changed, savedAt)
	}
	// the paused tile's session ends: nothing to drive
	tr.Hold("apps/paused", "s2", "r2", false)
	if evs := lrDrain(t, ch); len(evs) != 0 {
		t.Fatalf("a paused tile's let-go published %q", evs)
	}
	// the setting off: a held tile's batch is driven at once
	on = false
	tr.Hold("apps/x", "s1", "r1", true)
	// a save seen before the release above was read by it: not driven again
	if got := batch(t1, "apps/x/backend/main.go"); len(got.events) != 0 || len(got.changed) != 0 {
		t.Fatalf("a batch saved before the release drove %+v", got)
	}
	if got := batch(now(), "apps/x/backend/main.go"); !reflect.DeepEqual(got.events, []string{lrReloadEv("apps/x")}) || !reflect.DeepEqual(got.changed, []string{"apps/x@main"}) {
		t.Fatalf("with the setting off a held tile's batch drove %+v", got)
	}
	tr.Hold("apps/x", "s1", "r1", false)
	if evs := lrDrain(t, ch); len(evs) != 0 {
		t.Fatalf("a let-go with the setting off published %q", evs)
	}
	// a native-only change held and released: a reload, no rebuild
	on = true
	lrWriteFiles(t, ws, map[string]string{"apps/x/xbin.json": `{"runtime":"go","native":{"entry":"native.js"}}`, "apps/x/native.js": `export {}`})
	if err := reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	tr.Hold("apps/x", "s1", "r1", true)
	batch(now(), "apps/x/native.js")
	changed = nil
	tr.Hold("apps/x", "s1", "r1", false)
	if evs := lrDrain(t, ch); !reflect.DeepEqual(evs, []string{lrReloadEv("apps/x")}) || len(changed) != 0 {
		t.Fatalf("a held native-only change released %q, rebuilt %q", evs, changed)
	}
}

// One-line header values: whitespace runs collapse, nothing unprintable,
// bounded.
func TestOneLine(t *testing.T) {
	for in, want := range map[string]string{
		"main.go:3:1: syntax error\n\tunexpected }": "main.go:3:1: syntax error unexpected }",
		"  é\x00x  ": "??x",
		"":           "",
	} {
		if got := oneLine(in, 300); got != want {
			t.Errorf("oneLine(%q) = %q, want %q", in, got, want)
		}
	}
	if got := oneLine("aaaaaaaaaa", 4); got != "aaaa" {
		t.Errorf("bounded: %q", got)
	}
}

// covers D344 — a batch is judged per tile: a save of apps/x that the
// release already read is covered even when its batch also holds a save of
// apps/y made after the release (one debounce gathers both); apps/y is
// driven as any save. Judged by the batch's Last, apps/x would reload and
// rebuild a second time.
func TestBatchJudgedPerTile(t *testing.T) {
	ws := testWS(t)
	lrWriteFiles(t, ws, map[string]string{
		"apps/x/xbin.json":       `{"runtime":"go"}`,
		"apps/x/backend/main.go": `package main`,
		"apps/y/xbin.json":       `{"runtime":"static"}`,
		"apps/y/index.html":      `<p>y</p>`,
	})
	reg, err := registry.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	gate := &lrGate{lr: map[string]string{}}
	hub := events.NewHub()
	ch, cancel := hub.Subscribe(nil)
	defer cancel()
	var changed []string
	note := func(c *registry.Component, dep string, _ time.Time) { changed = append(changed, c.Path+"@"+dep) }
	tr := &turnhold.Tracker{}
	tr.Release = func(tile string, w turnhold.Withheld) { releaseHeld(reg, gate, hub, note, tile, w) }
	route := func(ev watch.Event) lrOut {
		t.Helper()
		changed = nil
		reload, restart := changedComponents(reg, ev.Paths)
		each := tileSaved(reg, reload, ev)
		routeBatch(reload, restart, gate, hub, func(c *registry.Component, dep string) { note(c, dep, each[c.Path]) }, heldBatch(tr, reg, ev.Paths, each))
		out := lrOut{events: lrDrain(t, ch), changed: slices.Clone(changed)}
		sort.Strings(out.changed)
		return out
	}
	tick := func() time.Time { // a time after every earlier one
		for was := time.Now(); ; {
			if n := time.Now(); n.After(was) {
				return n
			}
		}
	}
	tr.Hold("apps/x", "s1", "r1", true)
	route(watch.Event{Paths: []string{"apps/x/backend/main.go"}, Last: tick()}) // held
	late := tick()                                                              // x's last save, taken in before the turn ends
	tr.Hold("apps/x", "s1", "r1", false)                                        // the release: one reload, one rebuild
	if evs := lrDrain(t, ch); !reflect.DeepEqual(evs, []string{lrReloadEv("apps/x")}) || !reflect.DeepEqual(changed, []string{"apps/x@main"}) {
		t.Fatalf("the release: %q %q", evs, changed)
	}
	after := tick() // y's save, after the release
	got := route(watch.Event{
		Paths: []string{"apps/x/backend/main.go", "apps/y/index.html"},
		Last:  after,
		At:    map[string]time.Time{"apps/x/backend/main.go": late, "apps/y/index.html": after},
	})
	want := lrOut{events: []string{lrReloadEv("apps/y")}, changed: []string{"apps/y@main"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("a batch with x's covered save and y's later one drove\n  %+v\nwant\n  %+v", got, want)
	}
}

// TestHeadline: what GET /tile-build says of a build that failed is the line
// that says why, never the headings above it (xbind's own, the go tool's).
func TestHeadline(t *testing.T) {
	for _, c := range []struct{ err, want string }{
		{(&runner.BuildError{Output: "# counter/backend\nbackend/main.go:17:2: undefined: thing\nbackend/main.go:19:2: more\n"}).Error(), "backend/main.go:17:2: undefined: thing"},
		{(&runner.BuildError{Output: "go: downloading github.com/x/y v1.2.3\nbackend/main.go:8:2: no required module provides package github.com/x/z"}).Error(), "backend/main.go:8:2: no required module provides package github.com/x/z"},
		{(&runner.BuildError{Output: `entry backend/main.go not found (set "entry" in xbin.json)`}).Error(), `entry backend/main.go not found (set "entry" in xbin.json)`},
		{(&runner.BuildError{}).Error(), "build failed:"},
		{"\n  exit status 2\nmore", "exit status 2"},
		{"", ""},
		{strings.Repeat("ä", 300), strings.Repeat("ä", 200)},
	} {
		if got := headline(c.err); got != c.want {
			t.Errorf("headline(%q) = %q, want %q", c.err, got, c.want)
		}
	}
}
