package imports_test

import (
	"sync"
	"testing"

	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/imports"
)

// passes records the loop's passes: how many times the plane's records had
// been listed when each pass ended (a pass lists them first).
type passes struct {
	mu   sync.Mutex
	ends []int
	tick chan struct{}
}

func newPasses() *passes { return &passes{tick: make(chan struct{}, 1)} }

func (p *passes) done(lists int) {
	p.mu.Lock()
	p.ends = append(p.ends, lists)
	p.mu.Unlock()
	select {
	case p.tick <- struct{}{}:
	default:
	}
}

// after waits for a pass that began after the plane had been listed n
// times to end.
func (p *passes) after(t *testing.T, n int) {
	t.Helper()
	for {
		p.mu.Lock()
		ok := len(p.ends) > 0 && p.ends[len(p.ends)-1] > n
		p.mu.Unlock()
		if ok {
			return
		}
		<-p.tick
	}
}

// D289 — the interleaving TestServiceUpdateRollBack once met under load,
// forced: a person's reviewed "Update now" has just cleared the review, and
// a loop pass runs right then. The slot is the person's before anything is
// cleared, so the pass leaves the tile alone: no install of xbind's own
// (unreviewed, which would meet the review again), no "being installed"
// refusal for the person.
func TestServiceUpdateClaimsFirst(t *testing.T) {
	r := newRig(t)
	vs := r.addBranch("apps/a", calURL, deployments.ImportPolicy{}, 1)
	r.dueAt("apps/a", start.Add(-1))
	r.plane.Review = func(tile string, v gitsrc.Version) string {
		if v.Commit == vs[1].Commit {
			return "asks for another partition mode"
		}
		return ""
	}
	ps := newPasses()
	var inHook imports.Item
	var hookRan bool
	r.before = func(svc *imports.Service) {
		imports.SetTestHooks(svc, func(tile string) {
			n := r.plane.Lists()
			svc.Kick()
			ps.after(t, n) // a whole pass ran after the review was cleared
			inHook, _ = svc.Item(tile)
			hookRan = true
		}, func() { ps.done(r.plane.Lists()) }, nil)
	}
	r.start() // the missed check meets the review
	if it, _ := r.svc.Item("apps/a"); it.State.Review == nil || len(r.remote.Calls("fetch")) != 1 {
		t.Fatalf("the first attempt: %+v", it.State.Review)
	}
	deploy, _, err := r.update("apps/a", imports.UpdateRequest{By: "user:ana", Reviewed: true})
	if err != nil || deploy == 0 || !hookRan {
		t.Fatalf("reviewed update now: %d %v (hook %v)", deploy, err, hookRan)
	}
	if inHook.Installing == nil || inHook.Installing.By != "user:ana" || inHook.State.Review != nil {
		t.Fatalf("while the review was cleared the slot wasn't the person's: %+v %+v", inHook.Installing, inHook.State.Review)
	}
	r.settle()
	rec, _ := r.plane.Record("apps/a")
	ins := r.plane.Installs("apps/a")
	if rec.Current.Commit != vs[1].Commit || rec.Current.By != "user:ana" || len(ins) != 1 || !ins[0].Opts.Reviewed || len(r.remote.Calls("fetch")) != 2 {
		t.Fatalf("after: %+v, installs %+v, %d fetches", rec.Current, ins, len(r.remote.Calls("fetch")))
	}
	if it, _ := r.svc.Item("apps/a"); it.State.Review != nil || len(r.note.Pushes("apps/a")) != 1 {
		t.Fatalf("state %+v, pushes %v", it.State.Review, r.note.Pushes("apps/a"))
	}
}

// D289 — the other order, forced: xbind's own install of a version is
// under way when a person presses "Update now" for that same version. The
// person's act joins it and answers its deploy — at once when it is queued,
// after waiting when it is still being fetched — and installs it itself
// only when xbind's attempt ended without a deploy (here: it met a review
// the person had answered). Another version under way is refused.
func TestServiceUpdateJoins(t *testing.T) {
	t.Run("queued", func(t *testing.T) {
		r := newRig(t)
		vs := r.addBranch("apps/a", calURL, deployments.ImportPolicy{}, 1)
		r.dueAt("apps/a", start.Add(-1))
		built := make(chan struct{})
		build := sync.OnceFunc(func() { close(built) })
		r.plane.Hold = func(string, int64) { <-built }
		r.start2(build)
		waitFor(t, "xbind's install queued", func() bool { return len(r.plane.Installs("apps/a")) == 1 })
		ins := r.plane.Installs("apps/a")[0]
		deploy, _, err := r.svc.Update(r.ctx(), "apps/a", imports.UpdateRequest{By: "user:ana"})
		if err != nil || deploy != ins.Deploy {
			t.Fatalf("joined: %d %v, want %d", deploy, err, ins.Deploy)
		}
		c2 := r.remote.Commit(calURL, "main", "c2")
		if _, _, err := r.svc.Update(r.ctx(), "apps/a", imports.UpdateRequest{To: c2.Commit[:7], By: "user:ana"}); refusal(err) != "busy" {
			t.Fatalf("another version while one installs: %v", err)
		}
		build()
		r.settle()
		// c1 went in once; c2, which the refused act's look brought into
		// seen, then installs by itself (mode auto, no wait)
		all := r.plane.Installs("")
		if rec, _ := r.plane.Record("apps/a"); rec.Current.Commit != c2.Commit || len(all) != 2 || all[0].Version.Commit != vs[1].Commit ||
			!all[0].OK || all[0].Opts.By != imports.By || all[1].Version.Commit != c2.Commit {
			t.Fatalf("after: %+v %+v", rec.Current, all)
		}
	})
	for _, review := range []bool{false, true} {
		name := map[bool]string{false: "fetching", true: "fetching-then-review"}[review]
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			vs := r.addBranch("apps/a", calURL, deployments.ImportPolicy{}, 1)
			r.dueAt("apps/a", start.Add(-1))
			if review {
				r.plane.Review = func(tile string, v gitsrc.Version) string { return "asks for another partition mode" }
			}
			fetching, release := make(chan struct{}, 4), make(chan struct{})
			free := sync.OnceFunc(func() { close(release) })
			r.remote.Gate = func(op string, src gitsrc.Source) {
				if op == "fetch" {
					fetching <- struct{}{}
					<-release
				}
			}
			joining := make(chan struct{}, 1)
			r.before = func(svc *imports.Service) {
				imports.SetTestHooks(svc, nil, nil, func(string) { joining <- struct{}{} })
			}
			r.start2(free)
			<-fetching // xbind's install is fetching v1
			type answer struct {
				deploy int64
				err    error
			}
			got := make(chan answer, 1)
			go func() {
				d, _, err := r.svc.Update(r.ctx(), "apps/a", imports.UpdateRequest{By: "user:ana", Reviewed: true})
				got <- answer{d, err}
			}()
			<-joining // the person's act waits for it
			free()
			a := <-got
			r.settle()
			ins := r.plane.Installs("apps/a")
			rec, _ := r.plane.Record("apps/a")
			if a.err != nil || len(ins) != 1 || a.deploy != ins[0].Deploy || rec.Current.Commit != vs[1].Commit {
				t.Fatalf("%+v, installs %+v, current %+v", a, ins, rec.Current)
			}
			wantBy, fetches := imports.By, 1
			if review { // xbind's attempt met the review; the person's reviewed install went in
				wantBy, fetches = "user:ana", 2
			}
			if rec.Current.By != wantBy || ins[0].Opts.Reviewed != review || len(r.remote.Calls("fetch")) != fetches {
				t.Fatalf("by %s, reviewed %v, %d fetches", rec.Current.By, ins[0].Opts.Reviewed, len(r.remote.Calls("fetch")))
			}
			if it, _ := r.svc.Item("apps/a"); it.State.Review != nil || it.Installing != nil {
				t.Fatalf("after: %+v %+v", it.State.Review, it.Installing)
			}
		})
	}
}

// start2 is start without waiting for the loop to settle (an install it
// begins is held by the test), with unblock run first at cleanup.
func (r *rig) start2(unblock func()) {
	r.t.Helper()
	svc, err := imports.New(imports.Config{Root: r.root, WorkspaceID: "ws-e2e", Plane: r.plane, Remote: r.remote,
		Notifier: r.note, Settings: r.set, Clock: r.clk})
	if err != nil {
		r.t.Fatal(err)
	}
	r.svc = svc
	if r.before != nil {
		r.before(svc)
	}
	svc.Start()
	r.t.Cleanup(svc.Close)
	r.t.Cleanup(unblock)
}
