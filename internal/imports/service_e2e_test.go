package imports_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/imports"
	"github.com/xbin-dev/xbin/internal/imports/importstest"
	"github.com/xbin-dev/xbin/internal/wssettings"
)

var start = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

const day = 24 * time.Hour

// rig is a Service on fakes, a fake clock and a workspace directory.
type rig struct {
	t      *testing.T
	root   string
	clk    *importstest.Clock
	remote *importstest.Remote
	plane  *importstest.Plane
	note   *importstest.Notifier
	set    *importstest.Settings
	svc    *imports.Service
	trace  []string
	// before, when set, runs between New and Start (test hooks)
	before func(*imports.Service)
	// config, when set, changes the service's Config before New
	config func(*imports.Config)
}

func newRig(t *testing.T) *rig {
	clk := importstest.NewClock(start)
	return &rig{t: t, root: t.TempDir(), clk: clk, remote: importstest.NewRemote(clk), plane: importstest.NewPlane(clk),
		note: importstest.NewNotifier(), set: importstest.NewSettings(wssettings.DefaultImports())}
}

func (r *rig) start() {
	r.t.Helper()
	cfg := imports.Config{Root: r.root, WorkspaceID: "ws-e2e", Plane: r.plane, Remote: r.remote,
		Notifier: r.note, Settings: r.set, Clock: r.clk}
	if r.config != nil {
		r.config(&cfg)
	}
	svc, err := imports.New(cfg)
	if err != nil {
		r.t.Fatal(err)
	}
	r.svc = svc
	if r.before != nil {
		r.before(svc)
	}
	svc.Start()
	r.t.Cleanup(svc.Close)
	r.settle()
}

func (r *rig) stop() {
	r.settle()
	r.svc.Close()
}

func (r *rig) settle() {
	r.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := r.svc.Settle(ctx); err != nil {
		r.t.Fatalf("the service didn't settle at %v: %v", r.clk.Now(), err)
	}
}

// runUntil moves the clock to end, timer by timer, letting the service
// do what each one asks.
func (r *rig) runUntil(end time.Time) {
	r.t.Helper()
	for {
		r.settle()
		next, ok := r.clk.Next()
		if r.svc != nil {
			it, _ := r.svc.Item("apps/cal")
			r.trace = append(r.trace, fmt.Sprintf("now %v next timer %v (%v) cal.next %v", r.clk.Now().Format("01-02 15:04:05"), next.Format("01-02 15:04:05"), ok, it.State.Check.Next.Format("01-02 15:04:05")))
		}
		if !ok || next.After(end) {
			r.clk.Set(end)
			r.settle()
			return
		}
		r.clk.Set(next)
	}
}

func source(url string, f gitsrc.Follow) gitsrc.Source {
	return gitsrc.Source{Spec: url[len("https://"):], URL: url, Follow: f}
}

const (
	calURL   = "https://example.com/acme/cal"
	notesURL = "https://example.com/acme/notes"
	pinURL   = "https://example.com/acme/pin"
)

// D289, end to end: three imports over nine days of simulated time, with
// xbind down for a day and a half in the middle.
//
//   - apps/cal follows a branch that gets a commit every day at noon, with
//     a one-day wait: each version installs a day after it was first seen.
//   - apps/notes follows version tags with a two-day wait: v1.1 installs;
//     v1.2 is deleted before its wait ends and never installs; v1.3,
//     published while xbind is down, fails to deploy — told once, never
//     retried; v1.4 installs and the failure's alert goes.
//   - apps/pin is pinned: nothing is ever asked of its repository.
//
// Each check runs at its import's own instant of the day, except the ones
// the restart catches up on; the state is read back from disk after it.
func TestServiceWeek(t *testing.T) {
	r := newRig(t)

	c0 := r.remote.Commit(calURL, "main", "c0")
	n0 := r.remote.Commit(notesURL, "main", "n1.0")
	r.remote.Tag(notesURL, "v1.0", n0.Commit)
	p0 := r.remote.Commit(pinURL, "main", "p1.0")
	r.remote.Tag(pinURL, "v1.0", p0.Commit)
	r.plane.Add("apps/cal", deployments.ImportRecord{Source: source(calURL, gitsrc.Follow{Kind: gitsrc.FollowBranch, Name: "main"}),
		Policy: deployments.ImportPolicy{Wait: "24h"}, Current: deployments.ImportVersion{Version: c0}})
	n0.Tag = "v1.0"
	r.plane.Add("apps/notes", deployments.ImportRecord{Source: source(notesURL, gitsrc.Follow{Kind: gitsrc.FollowTags}),
		Policy: deployments.ImportPolicy{Wait: "48h"}, Current: deployments.ImportVersion{Version: n0}})
	p0.Tag = "v1.0"
	r.plane.Add("apps/pin", deployments.ImportRecord{Source: source(pinURL, gitsrc.Follow{Kind: gitsrc.FollowPin, Name: "v1.0"}),
		Current: deployments.ImportVersion{Version: p0}})
	r.plane.Fail = func(tile string, v gitsrc.Version) string {
		if v.Tag == "v1.3" {
			return "the backend didn't build"
		}
		return ""
	}

	published := map[string]time.Time{} // commit → when the repository got it
	commit := func(i int) {
		v := r.remote.Commit(calURL, "main", fmt.Sprintf("c%d", i))
		published[v.Commit] = r.clk.Now()
	}
	tag := func(name string) {
		v := r.remote.Commit(notesURL, "main", "n"+name[1:])
		r.remote.Tag(notesURL, name, v.Commit)
		published[v.Commit] = r.clk.Now()
	}
	type event struct {
		at time.Time
		do func()
	}
	var events []event
	for d := range 9 {
		events = append(events, event{start.Add(time.Duration(d)*day + 12*time.Hour), func() { commit(d + 1) }})
	}
	events = append(events,
		event{start.Add(12 * time.Hour), func() { tag("v1.1") }},
		event{start.Add(day + 12*time.Hour), func() { tag("v1.2") }},
		event{start.Add(2*day + 18*time.Hour), func() { r.remote.Untag(notesURL, "v1.2") }},
		event{start.Add(4*day + 12*time.Hour), func() { tag("v1.3") }},
		event{start.Add(5*day + 12*time.Hour), func() { tag("v1.4") }},
		event{start.Add(time.Duration(1.2 * float64(day))), func() { r.remote.Tag(pinURL, "v1.1", r.remote.Commit(pinURL, "main", "p1.1").Commit) }},
	)
	slices.SortStableFunc(events, func(a, b event) int { return a.at.Compare(b.at) })

	stopAt, restartAt, end := start.Add(3*day+6*time.Hour), start.Add(4*day+18*time.Hour), start.Add(9*day)
	r.start()
	phase := 0 // 0 running, 1 down, 2 running again
	var before imports.State
	for _, ev := range events {
		if phase == 0 && !ev.at.Before(stopAt) {
			r.runUntil(stopAt)
			before, _ = imports.NewStore(r.root).Load("apps/cal")
			r.stop()
			phase = 1
		}
		if phase == 1 && !ev.at.Before(restartAt) {
			r.clk.Set(restartAt)
			r.start() // the first pass runs what fell due while it was down
			phase = 2
		}
		if phase == 1 {
			r.clk.Set(ev.at)
		} else {
			r.runUntil(ev.at)
		}
		ev.do()
	}
	r.runUntil(end)
	defer func() {
		if !t.Failed() {
			return
		}
		for _, c := range r.remote.Calls("") {
			t.Logf("call %s %s %s %v", c.Op, c.URL, c.Commit[:min(7, len(c.Commit))], c.At)
		}
		for _, in := range r.plane.Installs("") {
			t.Logf("install %s %s %v ok=%v", in.Tile, in.Version.Subject, in.At, in.OK)
		}
		for _, l := range r.trace {
			t.Log(l)
		}
	}()

	// every check at its import's own instant, but for the restart's catch-up
	for _, tile := range []struct{ name, url string }{{"apps/cal", calURL}, {"apps/notes", notesURL}} {
		off := imports.Offset("ws-e2e", tile.name, day)
		var atRestart, regular int
		for _, c := range r.remote.Calls("heads") {
			if c.URL != tile.url {
				continue
			}
			switch {
			case c.At.Equal(restartAt):
				atRestart++
			case c.At.Sub(start.Add(off))%day == 0:
				regular++
			default:
				t.Errorf("%s checked at %v, not its instant (offset %v)", tile.name, c.At, off)
			}
			if c.At.After(stopAt) && c.At.Before(restartAt) {
				t.Errorf("%s checked while xbind was down, at %v", tile.name, c.At)
			}
		}
		if atRestart != 1 || regular < 7 || regular > 9 {
			t.Errorf("%s: %d checks at the restart, %d at its instant", tile.name, atRestart, regular)
		}
	}

	// apps/cal: each version a day after it was first seen, in order
	cal := r.plane.Installs("apps/cal")
	if len(cal) < 6 {
		t.Fatalf("apps/cal installed %d versions", len(cal))
	}
	for i, in := range cal {
		if !in.OK || in.Opts.By != imports.By || in.Opts.Reviewed {
			t.Errorf("apps/cal install %d: %+v", i, in)
		}
		if age := in.At.Sub(published[in.Version.Commit]); age < day {
			t.Errorf("apps/cal installed %s %v after it was published", in.Version.Subject, age)
		}
		if in.At.After(stopAt) && in.At.Before(restartAt) {
			t.Errorf("apps/cal installed while xbind was down")
		}
		if i > 0 && in.Version.Subject <= cal[i-1].Version.Subject {
			t.Errorf("apps/cal went from %s to %s", cal[i-1].Version.Subject, in.Version.Subject)
		}
	}
	// the restart read the state back: first-seen times kept
	item, _ := r.svc.Item("apps/cal")
	if len(before.Seen) == 0 {
		t.Fatal("apps/cal had nothing waiting at the stop")
	}
	for _, e := range before.Seen {
		for _, in := range cal {
			if in.Version.Commit == e.Commit && in.At.Sub(e.Seen) < day {
				t.Errorf("apps/cal installed %s %v after its first sight before the restart", in.Version.Subject, in.At.Sub(e.Seen))
			}
		}
	}
	if rec, _ := r.plane.Record("apps/cal"); item.Import.Current.Commit != rec.Current.Commit || len(item.State.Seen) > 2 {
		t.Errorf("apps/cal at the end: %+v", item)
	}

	// apps/notes: v1.1, v1.3 failed once, v1.4; never v1.2
	var got []string
	for _, in := range r.plane.Installs("apps/notes") {
		got = append(got, fmt.Sprintf("%s:%t", in.Version.Tag, in.OK))
	}
	if !slices.Equal(got, []string{"v1.1:true", "v1.3:false", "v1.4:true"}) {
		t.Errorf("apps/notes installs: %v", got)
	}
	pushes := r.note.Pushes("apps/notes")
	if len(pushes) != 1 || pushes[0].Kind != "tile."+imports.AlertFailed {
		t.Errorf("apps/notes pushes: %+v", pushes)
	}
	if a, ok := r.note.AlertOf("apps/notes"); ok {
		t.Errorf("apps/notes still alerts: %+v", a)
	}
	notes, _ := r.svc.Item("apps/notes")
	if notes.Import.Current.Tag != "v1.4" || notes.State.Failed != nil || notes.State.Told != nil {
		t.Errorf("apps/notes at the end: %+v", notes)
	}
	var ops []string
	for _, e := range r.plane.Events("apps/notes") {
		if e.Op != imports.OpChecked {
			ops = append(ops, e.Op+":"+fmt.Sprint(e.Data["tag"]))
		}
	}
	if !slices.Contains(ops, "failed:v1.3") || !slices.Contains(ops, "updated:v1.4") || !slices.Contains(ops, "available:v1.2") || slices.Contains(ops, "installing:v1.2") {
		t.Errorf("apps/notes events: %v", ops)
	}

	// apps/pin: nothing asked, nothing installed, nothing told
	for _, c := range r.remote.Calls("") {
		if c.URL == pinURL {
			t.Errorf("the pinned import's repository was asked: %+v", c)
		}
	}
	if n := len(r.plane.Installs("apps/pin")); n != 0 || len(r.note.Pushes("apps/pin")) != 0 {
		t.Errorf("the pinned import: %d installs", n)
	}
	if pin, _ := r.svc.Item("apps/pin"); !pin.State.Check.Next.IsZero() || pin.Next != nil {
		t.Errorf("the pinned import is scheduled: %+v", pin.State.Check)
	}
}

// covers D294 — a fresh workspace's defaults wait a day: an import that
// sets no policy of its own sees a new version at its daily check, says it
// installs a day after that sighting, installs nothing before, and installs
// it then — on the fake clock, through the loop's own timers.
func TestServiceDefaultWaitsADay(t *testing.T) {
	r := newRig(t) // the workspace's settings: wssettings.DefaultImports()
	c0 := r.remote.Commit(calURL, "main", "c0")
	r.plane.Add("apps/cal", deployments.ImportRecord{Source: source(calURL, gitsrc.Follow{Kind: gitsrc.FollowBranch, Name: "main"}),
		Current: deployments.ImportVersion{Version: c0}})
	r.start()
	if d := r.svc.Defaults(); d != (imports.PolicyWire{Mode: "auto", Wait: "24h", Every: "24h"}) {
		t.Fatalf("a fresh workspace's defaults: %+v", d)
	}
	c1 := r.remote.Commit(calURL, "main", "c1")
	slot := imports.NextCheck(start, day, "ws-e2e", "apps/cal")
	r.runUntil(slot)
	it, _ := r.svc.Item("apps/cal")
	if it.Effective.Wait != "24h" || it.Next == nil || it.Next.Commit != c1.Commit || !it.Next.Seen.Equal(slot) || !it.Next.InstallsAt.Equal(slot.Add(day)) {
		t.Fatalf("after the check that saw c1 at %v: effective %+v, next %+v", slot, it.Effective, it.Next)
	}
	r.runUntil(slot.Add(day - time.Second))
	if in := r.plane.Installs("apps/cal"); len(in) != 0 {
		t.Fatalf("installed before its day was over: %+v", in)
	}
	r.runUntil(slot.Add(day))
	in := r.plane.Installs("apps/cal")
	if len(in) != 1 || in[0].Version.Commit != c1.Commit || !in[0].At.Equal(slot.Add(day)) || !in[0].OK || in[0].Opts.By != imports.By {
		t.Fatalf("a day after it was first seen: %+v", in)
	}
	if rec, _ := r.plane.Record("apps/cal"); rec.Current.Commit != c1.Commit {
		t.Fatalf("main runs %+v", rec.Current)
	}
}
