package imports_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/imports"
	"github.com/xbin-dev/xbin/internal/imports/importstest"
	"github.com/xbin-dev/xbin/internal/util"
	"github.com/xbin-dev/xbin/internal/wssettings"
)

// atOnce is a tile's own policy that installs a version as soon as it is
// seen: what the tests about installing set, since the default waits a day
// (D294).
var atOnce = deployments.ImportPolicy{Wait: "0s"}

// addBranch makes tile an import of url's main at its first commit c0;
// more commits c1… are added on top.
func (r *rig) addBranch(tile, url string, policy deployments.ImportPolicy, more int) []gitsrc.Version {
	vs := []gitsrc.Version{r.remote.Commit(url, "main", "c0")}
	for i := 1; i <= more; i++ {
		vs = append(vs, r.remote.Commit(url, "main", fmt.Sprintf("c%d", i)))
	}
	r.plane.Add(tile, deployments.ImportRecord{Source: source(url, gitsrc.Follow{Kind: gitsrc.FollowBranch, Name: "main"}),
		Policy: policy, Current: deployments.ImportVersion{Version: vs[0]}})
	return vs
}

// dueAt writes tile's state with its next check at at (before Start: the
// first pass finds it due).
func (r *rig) dueAt(tile string, at time.Time) {
	r.t.Helper()
	if err := imports.NewStore(r.root).Save(tile, imports.State{Check: imports.Check{Next: at}}); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) ctx() context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	r.t.Cleanup(cancel)
	return ctx
}

// The acts as a test takes them: the loop settled first, so what it does on
// the last act's kick or a move of the clock is over before the next act
// (in xbind both run at once; the tests that force that are below).
func (r *rig) check(tile string, install bool) (imports.Item, int64, error) {
	r.settle()
	return r.svc.Check(r.ctx(), tile, install)
}

func (r *rig) update(tile string, q imports.UpdateRequest) (int64, imports.Item, error) {
	r.settle()
	return r.svc.Update(r.ctx(), tile, q)
}

func (r *rig) settings(tile string, p *deployments.ImportPolicy, f *gitsrc.Follow) (imports.Item, int64, error) {
	r.settle()
	return r.svc.Settings(r.ctx(), tile, "user:ana", p, f)
}

func (r *rig) resume(tile string) (imports.Item, error) {
	r.settle()
	return r.svc.Resume(r.ctx(), tile, "user:ana")
}

func (r *rig) fetch(tile, v string) (string, error) {
	r.settle()
	return r.svc.Fetch(r.ctx(), tile, v)
}

func (r *rig) detach(tile string) error {
	r.settle()
	return r.svc.Detach(r.ctx(), tile, "user:ana")
}

// advance moves the clock and lets the loop do what it asks.
func (r *rig) advance(d time.Duration) {
	r.clk.Advance(d)
	r.settle()
}

func refusal(err error) string {
	var ae *imports.ActError
	if errors.As(err, &ae) {
		return ae.Refusal
	}
	return fmt.Sprint(err)
}

// D289 — one check per tile at a time: a request while one runs, or
// within 30 s of its end, gets its answer; a look's answer doesn't serve
// a request that would install. A look changes nothing.
func TestServiceCheckShares(t *testing.T) {
	r := newRig(t)
	vs := r.addBranch("apps/a", calURL, deployments.ImportPolicy{Mode: "notify"}, 1)
	if off := imports.Offset("ws-e2e", "apps/a", day); off < time.Hour {
		t.Fatalf("pick a tile whose instant isn't in the test's first hour (%v)", off)
	}
	r.start()
	heads := func() int { return len(r.remote.Calls("heads")) }

	look, _, err := r.check("apps/a", false)
	if err != nil || heads() != 1 || look.Next == nil || look.Next.Commit != vs[1].Commit {
		t.Fatalf("a look: %+v %v (%d calls)", look.Next, err, heads())
	}
	if it, _ := r.svc.Item("apps/a"); len(it.State.Seen) != 0 || !it.State.Check.Last.IsZero() {
		t.Fatalf("a look changed the state: %+v", it.State)
	}
	if _, _, _ = r.check("apps/a", true); heads() != 2 {
		t.Fatalf("an install check served by a look: %d calls", heads())
	}
	for range 3 {
		if _, _, _ = r.check("apps/a", true); heads() != 2 {
			t.Fatalf("a check within 30 s asked again: %d calls", heads())
		}
		if _, _, _ = r.check("apps/a", false); heads() != 2 {
			t.Fatalf("a look within 30 s asked again: %d calls", heads())
		}
	}
	r.advance(31 * time.Second)
	if _, _, _ = r.check("apps/a", true); heads() != 3 {
		t.Fatalf("31 s later: %d calls", heads())
	}

	// concurrent: the second request waits for the first's answer
	r.advance(31 * time.Second)
	entered, release := make(chan struct{}, 8), make(chan struct{})
	r.remote.Gate = func(op string, src gitsrc.Source) {
		entered <- struct{}{}
		<-release
	}
	var wg sync.WaitGroup
	items := make([]imports.Item, 2)
	for i := range 2 {
		wg.Go(func() { items[i], _, _ = r.svc.Check(r.ctx(), "apps/a", true) })
		if i == 0 {
			<-entered
		}
	}
	time.Sleep(10 * time.Millisecond) // the second request is under way; it must not reach the remote
	close(release)
	wg.Wait()
	r.remote.Gate = nil
	if heads() != 4 || !items[0].State.Check.Last.Equal(items[1].State.Check.Last) || len(entered) != 0 {
		t.Fatalf("two at once: %d calls, %v %v", heads(), items[0].State.Check.Last, items[1].State.Check.Last)
	}
	r.settle()
}

// D289 — remote calls run at most four at a time, however many imports
// are due (here ten, all missed while xbind was down); a deploy's build
// holds up nothing else: another tile is checked, updated and looked at
// while it runs.
func TestServiceBounds(t *testing.T) {
	r := newRig(t)
	for i := range 10 {
		tile := fmt.Sprintf("apps/t%d", i)
		r.addBranch(tile, fmt.Sprintf("https://example.com/acme/t%d", i), atOnce, 1)
		r.dueAt(tile, start.Add(-time.Hour))
	}
	var mu sync.Mutex
	in, most := 0, 0
	release := make(chan struct{})
	r.remote.Gate = func(op string, src gitsrc.Source) {
		mu.Lock()
		in++
		most = max(most, in)
		mu.Unlock()
		<-release
		mu.Lock()
		in--
		mu.Unlock()
	}
	built := make(chan struct{})
	build := sync.OnceFunc(func() { close(built) })
	// held: apps/t0's install reached the plane's wait — its deploy is recorded
	// by then (check.go sets run.Deploy before WaitImport). Nine others done is
	// not that: with four fetches at a time apps/t0 can still be fetching, its
	// Installing without a deploy (1 run in ~900 under load, make check).
	heldCh := make(chan struct{})
	held := sync.OnceFunc(func() { close(heldCh) })
	r.plane.Hold = func(tile string, deploy int64) {
		if tile == "apps/t0" {
			held()
			<-built
		}
	}
	svc, err := imports.New(imports.Config{Root: r.root, WorkspaceID: "ws-e2e", Plane: r.plane, Remote: r.remote, Notifier: r.note, Settings: r.set, Clock: r.clk})
	if err != nil {
		t.Fatal(err)
	}
	r.svc = svc
	svc.Start()
	t.Cleanup(svc.Close)
	t.Cleanup(build) // runs first: a failing test still lets Close end
	waitFor(t, "four remote calls under way", func() bool { mu.Lock(); defer mu.Unlock(); return in == 4 })
	close(release)
	// apps/t0's build waits; every other tile finishes
	waitFor(t, "nine updates", func() bool { return len(installed(r.plane, true)) == 9 })
	waitFor(t, "apps/t0's build waiting", func() bool {
		select {
		case <-heldCh:
			return true
		default:
			return false
		}
	})
	if it, _ := svc.Item("apps/t0"); it.Installing == nil || it.Installing.Deploy == 0 {
		t.Fatalf("apps/t0 while its build runs: %+v", it.Installing)
	}
	if _, _, err := svc.Check(r.ctx(), "apps/t1", true); err != nil {
		t.Fatalf("a check while another tile builds: %v", err)
	}
	// update now of the version being built joins that install
	t0 := r.plane.Installs("apps/t0")
	if deploy, _, err := svc.Update(r.ctx(), "apps/t0", imports.UpdateRequest{By: "user:ana"}); err != nil || len(t0) != 1 || deploy != t0[0].Deploy {
		t.Fatalf("update now of apps/t0 while it builds: %d %v (installs %+v)", deploy, err, t0)
	}
	build()
	r.settle()
	mu.Lock()
	defer mu.Unlock()
	if most != 4 || len(installed(r.plane, true)) != 10 {
		t.Fatalf("at most %d remote calls at once; %d updates", most, len(installed(r.plane, true)))
	}
	for _, c := range r.remote.Calls("heads") {
		if !c.At.Equal(start) {
			t.Fatalf("a missed check didn't run at the start: %+v", c)
		}
	}
}

func installed(p *importstest.Plane, ok bool) []importstest.Install {
	var out []importstest.Install
	for _, in := range p.Installs("") {
		if in.Ended && in.OK == ok {
			out = append(out, in)
		}
	}
	return out
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("waited 10 s for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

// D289 — a person's acts: update now, a roll back that holds, resume, a
// review that waits for a person and goes through once reviewed, what an
// act refuses and why.
func TestServiceUpdateRollBack(t *testing.T) {
	r := newRig(t)
	vs := r.addBranch("apps/a", calURL, deployments.ImportPolicy{Mode: "notify"}, 1)
	r.start()
	if _, _, err := r.check("apps/a", true); err != nil {
		t.Fatal(err)
	}
	if a, ok := r.note.AlertOf("apps/a"); !ok || a.Kind != imports.AlertUpdate || len(r.note.Pushes("apps/a")) != 1 {
		t.Fatalf("notify: %+v %v", a, r.note.Pushes("apps/a"))
	}
	if _, _, err := r.update("apps/a", imports.UpdateRequest{Expect: vs[1].Commit, By: "user:ana"}); refusal(err) != "moved" {
		t.Fatalf("expect another version: %v", err)
	}
	if _, _, err := r.update("apps/a", imports.UpdateRequest{To: "v9", By: "user:ana"}); refusal(err) != "unknown-version" ||
		!strings.Contains(err.Error(), `publishes no version "v9"`) {
		t.Fatalf("an unknown version: %v", err)
	}
	deploy, item, err := r.update("apps/a", imports.UpdateRequest{Expect: vs[0].Commit[:7], By: "user:ana"})
	if err != nil || deploy == 0 {
		t.Fatalf("update now: %d %v", deploy, err)
	}
	r.settle()
	rec, _ := r.plane.Record("apps/a")
	if rec.Current.Commit != vs[1].Commit || rec.Current.By != "user:ana" {
		t.Fatalf("after update now: %+v (item %+v)", rec.Current, item.Installing)
	}
	if _, ok := r.note.AlertOf("apps/a"); ok {
		t.Fatal("the update alert stayed")
	}
	if _, _, err := r.update("apps/a", imports.UpdateRequest{By: "user:ana"}); refusal(err) != "up-to-date" {
		t.Fatalf("nothing newer: %v", err)
	}
	// roll back to c0 by its full id: installed and held there
	if _, _, err := r.update("apps/a", imports.UpdateRequest{To: vs[0].Commit, By: "user:ana"}); err != nil {
		t.Fatal(err)
	}
	r.settle()
	rec, _ = r.plane.Record("apps/a")
	if rec.Current.Commit != vs[0].Commit || rec.Hold == nil || rec.Hold.Why != "rolled back" || rec.Hold.Commit != vs[0].Commit {
		t.Fatalf("after the roll back: %+v %+v", rec.Current, rec.Hold)
	}
	// held: a check sees c1 again and installs nothing, tells nothing
	r.advance(time.Minute)
	if _, deploy, _ := r.check("apps/a", true); deploy != 0 {
		t.Fatal("a held import installed")
	}
	if _, ok := r.note.AlertOf("apps/a"); ok {
		t.Fatal("a held import alerts")
	}
	// resume in mode auto, no wait: c1 installs at once
	if _, _, err := r.settings("apps/a", &deployments.ImportPolicy{Mode: "auto", Wait: "0s"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := r.resume("apps/a"); err != nil {
		t.Fatal(err)
	}
	r.settle()
	if rec, _ = r.plane.Record("apps/a"); rec.Current.Commit != vs[1].Commit || rec.Hold != nil || rec.Current.By != imports.By {
		t.Fatalf("after resume: %+v %+v", rec.Current, rec.Hold)
	}
	// a version only a person may install
	c2 := r.remote.Commit(calURL, "main", "c2")
	r.plane.Review = func(tile string, v gitsrc.Version) string {
		if v.Commit == c2.Commit {
			return "asks for another partition mode"
		}
		return ""
	}
	r.advance(time.Minute)
	if _, _, err := r.check("apps/a", true); err != nil {
		t.Fatalf("a check that meets a review: %v", err)
	}
	it, _ := r.svc.Item("apps/a")
	if it.State.Review == nil || it.State.Review.Commit != c2.Commit || it.Next == nil || !it.Next.InstallsAt.IsZero() {
		t.Fatalf("review: %+v %+v", it.State.Review, it.Next)
	}
	if a, _ := r.note.AlertOf("apps/a"); a.Kind != imports.AlertReview || !strings.Contains(a.Message, "asks for another partition mode") {
		t.Fatalf("review alert: %+v", a)
	}
	r.advance(time.Minute)
	if _, deploy, _ := r.check("apps/a", true); deploy != 0 || len(r.note.Pushes("apps/a")) != 2 {
		t.Fatalf("a review retried or told twice: %d %v", deploy, r.note.Pushes("apps/a"))
	}
	var rv *deployments.ImportReview
	if _, _, err := r.update("apps/a", imports.UpdateRequest{By: "user:ana"}); !errors.As(err, &rv) {
		t.Fatalf("update now without a review: %v", err)
	}
	if _, _, err := r.update("apps/a", imports.UpdateRequest{By: "user:ana", Reviewed: true}); err != nil {
		t.Fatal(err)
	}
	r.settle()
	if rec, _ = r.plane.Record("apps/a"); rec.Current.Commit != c2.Commit {
		t.Fatalf("reviewed: %+v", rec.Current)
	}
	if it, _ := r.svc.Item("apps/a"); it.State.Review != nil || it.State.Told != nil {
		t.Fatalf("after the reviewed update: %+v", it.State)
	}
	if _, ok := r.note.AlertOf("apps/a"); ok {
		t.Fatal("the review alert stayed")
	}
	var ops []string
	for _, e := range r.plane.Events("apps/a") {
		ops = append(ops, e.Op)
	}
	for _, want := range []string{imports.OpAvailable, imports.OpInstalling, imports.OpUpdated, imports.OpReview, imports.OpResumed, imports.OpSettings} {
		if !strings.Contains(strings.Join(ops, " "), want) {
			t.Errorf("no %s event in %v", want, ops)
		}
	}
}

// D289 — a deploy that fails: main keeps its version, the managers are
// told once, the same version isn't tried again by itself, a person's try
// again is; a newer one goes through and the alert goes.
func TestServiceFailed(t *testing.T) {
	r := newRig(t)
	vs := r.addBranch("apps/a", calURL, atOnce, 1)
	r.plane.Fail = func(tile string, v gitsrc.Version) string {
		if v.Commit == vs[1].Commit {
			return "the backend didn't build\nmain.go:3: undefined: x"
		}
		return ""
	}
	r.start()
	if _, deploy, _ := r.check("apps/a", true); deploy == 0 {
		t.Fatal("no install")
	}
	r.settle()
	it, _ := r.svc.Item("apps/a")
	if it.State.Failed == nil || it.State.Failed.Error != "the backend didn't build" || it.State.Failed.Deploy == 0 || it.Import.Current.Commit != vs[0].Commit {
		t.Fatalf("failed: %+v", it.State.Failed)
	}
	if a, _ := r.note.AlertOf("apps/a"); a.Kind != imports.AlertFailed || !strings.Contains(a.Message, "main keeps running "+vs[0].Commit[:7]) {
		t.Fatalf("alert: %+v", a)
	}
	r.advance(time.Minute)
	if _, deploy, _ := r.check("apps/a", true); deploy != 0 || len(r.plane.Installs("apps/a")) != 1 || len(r.note.Pushes("apps/a")) != 1 {
		t.Fatalf("retried by itself or told again: %d installs, %d pushes", len(r.plane.Installs("apps/a")), len(r.note.Pushes("apps/a")))
	}
	if _, _, err := r.update("apps/a", imports.UpdateRequest{By: "user:ana"}); err != nil {
		t.Fatalf("a person's try again: %v", err)
	}
	r.settle()
	if n := len(r.plane.Installs("apps/a")); n != 2 || len(r.note.Pushes("apps/a")) != 2 {
		t.Fatalf("try again: %d installs, %v", n, r.note.Pushes("apps/a"))
	}
	r.remote.Commit(calURL, "main", "c2")
	r.advance(time.Minute)
	r.check("apps/a", true)
	r.settle()
	if it, _ := r.svc.Item("apps/a"); it.State.Failed != nil || it.Import.Current.Subject != "c2" {
		t.Fatalf("a newer version: %+v %+v", it.State.Failed, it.Import.Current)
	}
	if _, ok := r.note.AlertOf("apps/a"); ok {
		t.Fatal("the failure's alert stayed")
	}
}

// D289 — a source that can't be reached: tried again after 1 h, then
// 4 h, then at the import's own instant; the third failure in a row is
// told once; the next answer clears it. check.error is a sentence.
func TestServiceUnreachable(t *testing.T) {
	r := newRig(t)
	r.addBranch("apps/a", calURL, deployments.ImportPolicy{}, 0)
	r.remote.Fail(calURL, fmt.Errorf("fatal: unable to access 'https://example.com/acme/cal/': Could not resolve host\nmore: %w", gitsrc.ErrUnreachable))
	r.start()
	slot := imports.NextCheck(start, day, "ws-e2e", "apps/a")
	r.runUntil(slot.Add(30 * time.Hour))
	var at []time.Duration
	for _, c := range r.remote.Calls("heads") {
		at = append(at, c.At.Sub(slot))
	}
	if fmt.Sprint(at) != "[0s 1h0m0s 5h0m0s 24h0m0s]" {
		t.Fatalf("checks at %v after the slot", at)
	}
	it, _ := r.svc.Item("apps/a")
	if it.State.Check.Failures != 4 || it.State.Check.Error != "couldn't reach example.com: fatal: unable to access 'https://example.com/acme/cal/': Could not resolve host" {
		t.Fatalf("check: %+v", it.State.Check)
	}
	if a, _ := r.note.AlertOf("apps/a"); a.Kind != imports.AlertUnreachable || len(r.note.Pushes("apps/a")) != 1 {
		t.Fatalf("told: %+v %v", a, r.note.Pushes("apps/a"))
	}
	r.remote.Fail(calURL, nil)
	r.runUntil(slot.Add(50 * time.Hour))
	if it, _ := r.svc.Item("apps/a"); it.State.Check.Failures != 0 || it.State.Check.Error != "" || it.State.Told != nil {
		t.Fatalf("after an answer: %+v", it.State.Check)
	}
	if _, ok := r.note.AlertOf("apps/a"); ok {
		t.Fatal("the alert stayed")
	}
	// a shorter period moves the next check within it
	r.set.Set(wssettings.ImportDefaults{Every: "6h"})
	r.svc.Kick()
	r.settle()
	if it, _ := r.svc.Item("apps/a"); it.State.Check.Next.Sub(r.clk.Now()) > 6*time.Hour || it.Effective.Every != "6h" {
		t.Fatalf("every 6h: next %v at %v", it.State.Check.Next, r.clk.Now())
	}
}

// D289 — settings, fetch for a diff, detach, a pin, a state file that
// can't be read.
func TestServiceSettingsFetchDetach(t *testing.T) {
	r := newRig(t)
	vs := r.addBranch("apps/a", calURL, deployments.ImportPolicy{Mode: "notify"}, 1)
	next := r.remote.Commit(calURL, "next", "n1")
	if err := os.MkdirAll(imports.NewStore(r.root).Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(imports.NewStore(r.root).Path("apps/a"), []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.start()
	if it, _ := r.svc.Item("apps/a"); !strings.HasPrefix(it.State.Check.Error, "The update checker's record of apps/a couldn't be read") {
		t.Fatalf("a corrupt state: %+v", it.State.Check)
	}
	r.check("apps/a", true)
	if it, _ := r.svc.Item("apps/a"); it.State.Check.Error != "" || len(it.State.Seen) != 1 {
		t.Fatalf("after a check: %+v", it.State)
	}
	// fetch a seen version for the diff: a checkpoint, no deploy
	if cp, err := r.fetch("apps/a", vs[1].Commit[:8]); err != nil || !strings.HasPrefix(cp, "c:") || len(r.plane.Installs("")) != 0 {
		t.Fatalf("fetch: %q %v", cp, err)
	}
	if _, err := r.fetch("apps/a", "deadbeef"); refusal(err) != "unknown-version" {
		t.Fatalf("fetch an unseen version: %v", err)
	}
	// a follow nothing publishes changes nothing
	if _, _, err := r.settings("apps/a", nil, &gitsrc.Follow{Kind: "branch", Name: "gone"}); refusal(err) != "unknown-version" {
		t.Fatalf("follow a missing branch: %v", err)
	}
	if _, _, err := r.settings("apps/a", &deployments.ImportPolicy{Wait: "1d"}, nil); refusal(err) != "invalid" || !strings.HasPrefix(err.Error(), "Wait must be") {
		t.Fatalf("a bad wait: %v", err)
	}
	if rec, _ := r.plane.Record("apps/a"); rec.Follow.Name != "main" || rec.Policy.Wait != "" {
		t.Fatalf("a refused change changed: %+v", rec)
	}
	// following another branch: checked at once, what was seen forgotten,
	// its head installed at once
	it, deploy, err := r.settings("apps/a", nil, &gitsrc.Follow{Kind: "branch", Name: "next"})
	if err != nil || deploy == 0 {
		t.Fatalf("follow next: %d %v", deploy, err)
	}
	r.settle()
	it, _ = r.svc.Item("apps/a")
	if it.Import.Current.Commit != next.Commit || len(it.State.Seen) != 0 || it.Import.Follow.Name != "next" || it.Import.Current.By != "user:ana" {
		t.Fatalf("after follow next: %+v %+v", it.Import, it.State)
	}
	// a pin: no update but to its own version
	if _, _, err := r.settings("apps/a", nil, &gitsrc.Follow{Kind: "pin", Name: vs[0].Commit}); err != nil {
		t.Fatal(err)
	}
	r.settle()
	if it, _ := r.svc.Item("apps/a"); it.Import.Current.Commit != vs[0].Commit || !it.State.Check.Next.IsZero() {
		t.Fatalf("pinned: %+v %+v", it.Import.Current, it.State.Check)
	}
	if _, _, err := r.update("apps/a", imports.UpdateRequest{To: vs[1].Commit, By: "user:ana"}); refusal(err) != "pinned" {
		t.Fatalf("update a pin: %v", err)
	}
	// detach: the state, the stage and the alert go
	key := util.TileKey("apps/a")
	if err := r.detach("apps/a"); err != nil {
		t.Fatal(err)
	}
	if imports.NewStore(r.root).Exists("apps/a") || strings.Contains(strings.Join(r.remote.Stages(), " "), key) {
		t.Fatalf("detach left the state or the stage: %v", r.remote.Stages())
	}
	if _, ok := r.svc.Item("apps/a"); ok {
		t.Fatal("still an item")
	}
	if ev := r.plane.Events("apps/a"); ev[len(ev)-1].Op != imports.OpDetached {
		t.Fatalf("last event %+v", ev[len(ev)-1])
	}
	r.settle()
}

// D289 — an act on an import drops what its last check answered: a check
// soon after a hold, a roll back or a resume asks the repository again
// instead of answering from before the act. And a resume looks at the
// repository at once, so a tile rolled back a moment ago is brought to what
// its source publishes without anyone checking by hand.
func TestServiceActsDropTheSharedCheck(t *testing.T) {
	r := newRig(t)
	vs := r.addBranch("apps/a", calURL, deployments.ImportPolicy{Mode: "auto", Wait: "0s"}, 1)
	if off := imports.Offset("ws-e2e", "apps/a", day); off < time.Hour {
		t.Fatalf("pick a tile whose instant isn't in the test's first hour (%v)", off)
	}
	r.start()
	heads := func() int { return len(r.remote.Calls("heads")) }

	if _, deploy, err := r.check("apps/a", true); err != nil || deploy == 0 {
		t.Fatalf("the first check installs c1: %d %v", deploy, err)
	}
	r.settle()
	if rec, _ := r.plane.Record("apps/a"); rec.Current.Commit != vs[1].Commit {
		t.Fatalf("after the first check: %+v", rec.Current)
	}
	n := heads()
	if _, _, _ = r.check("apps/a", true); heads() != n {
		t.Fatalf("premise: a check within 30 s is served by the last one (%d calls, was %d)", heads(), n)
	}

	// hold: the next check is its own, within the 30 s
	r.settle()
	if _, err := r.svc.Hold(r.ctx(), "apps/a", "user:ana", ""); err != nil {
		t.Fatal(err)
	}
	if _, _, _ = r.check("apps/a", true); heads() != n+1 {
		t.Fatalf("a check after a hold was answered from before it: %d calls, want %d", heads(), n+1)
	}
	if _, err := r.resume("apps/a"); err != nil {
		t.Fatal(err)
	}
	r.settle()

	// roll back to c0, then resume, with no time in between: the resume's own
	// look finds c1 again and installs it, by xbind
	if _, _, err := r.update("apps/a", imports.UpdateRequest{To: vs[0].Commit, By: "user:ana"}); err != nil {
		t.Fatal(err)
	}
	r.settle()
	if rec, _ := r.plane.Record("apps/a"); rec.Current.Commit != vs[0].Commit || rec.Hold == nil {
		t.Fatalf("after the roll back: %+v %+v", rec.Current, rec.Hold)
	}
	n = heads()
	if _, err := r.resume("apps/a"); err != nil {
		t.Fatal(err)
	}
	r.settle()
	rec, _ := r.plane.Record("apps/a")
	if rec.Current.Commit != vs[1].Commit || rec.Hold != nil || rec.Current.By != imports.By {
		t.Fatalf("after the resume: %+v %+v (%d calls since)", rec.Current, rec.Hold, heads()-n)
	}
	if heads() != n+1 {
		t.Fatalf("the resume looked %d times, want once", heads()-n)
	}
	// and a person's check right after is served by that look
	if _, _, _ = r.check("apps/a", true); heads() != n+1 {
		t.Fatalf("a check right after the resume's own look asked again: %d calls", heads()-n)
	}

	// a pinned import is never checked by the timer: a resume doesn't either
	p0 := r.remote.Commit(calURL, "rel", "p0")
	r.plane.Add("apps/pin", deployments.ImportRecord{Source: source(calURL, gitsrc.Follow{Kind: gitsrc.FollowPin, Name: p0.Commit}),
		Current: deployments.ImportVersion{Version: p0}})
	r.settle()
	if _, err := r.svc.Hold(r.ctx(), "apps/pin", "user:ana", ""); err != nil {
		t.Fatal(err)
	}
	n = heads()
	if _, err := r.resume("apps/pin"); err != nil {
		t.Fatal(err)
	}
	r.settle()
	if it, _ := r.svc.Item("apps/pin"); heads() != n || !it.State.Check.Next.IsZero() {
		t.Fatalf("a pinned import's resume looked (%d calls) or scheduled a check (%v)", heads()-n, it.State.Check.Next)
	}
}
