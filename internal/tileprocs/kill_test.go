package tileprocs

import (
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/sbx"
	"github.com/xbin-dev/xbin/internal/users"
)

var (
	adminUser = &users.User{ID: "ada", Role: users.RoleAdmin}
	adaP      = auth.Principal{UserID: "ada", User: adminUser, Via: "session"}
)

// killRig is the fixture's tile with a kill's deps: what was stopped and
// recorded, what the kernel was asked.
type killRig struct {
	fx      *fixture
	k       *fakePidfds
	stopped []string
	events  []Event
	d       KillDeps
}

func newKillRig(t *testing.T) *killRig {
	r := &killRig{fx: newFixture(t), k: newFakePidfds()}
	byID := map[string]sbx.Entry{}
	for _, e := range r.fx.src.Entries {
		byID[e.ID] = e
	}
	r.d = KillDeps{
		Entry:    func(id string) (sbx.Entry, bool) { e, ok := byID[id]; return e, ok },
		Entries:  func(string) []sbx.Entry { return r.fx.src.Entries },
		LeafPids: r.fx.src.LeafPids,
		Proc:     r.fx.fake.proc,
		Pidfds:   r.k,
		Stop:     func(e sbx.Entry) error { r.stopped = append(r.stopped, e.ID); return nil },
		Record:   func(_ sbx.Entry, ev Event) { r.events = append(r.events, ev) },
	}
	return r
}

// worker is main's backend's second process: in its leaf, not its first.
var worker = KillRequest{Tile: "apps/x", Sandbox: "backend:apps~x:g3", PID: 1001, Start: 5100, Signal: "TERM"}

func (r *killRig) nothingDone(t *testing.T, what string) {
	t.Helper()
	if len(r.k.sent) > 0 || len(r.stopped) > 0 || len(r.events) > 0 {
		t.Errorf("%s: sent %v, stopped %v, recorded %v", what, r.k.sent, r.stopped, r.events)
	}
}

func wantRefusal(t *testing.T, what string, ref *Refusal, status int, code, words string) {
	t.Helper()
	if ref == nil {
		t.Fatalf("%s: done, want %d %s", what, status, code)
	}
	if ref.Status != status || ref.Code != code || !strings.Contains(ref.Message, words) {
		t.Errorf("%s: %d %s %q, want %d %s %q", what, ref.Status, ref.Code, ref.Message, status, code, words)
	}
}

// The signal goes through the pidfd that holds the process the listing
// gave, and the act is recorded with who, what and which signal.
func TestKillSignals(t *testing.T) {
	r := newKillRig(t)
	for _, sig := range []string{"TERM", "KILL"} {
		req := worker
		req.Signal = sig
		done, ref := Kill(adaP, req, r.d)
		if ref != nil {
			t.Fatalf("%s: %+v", sig, ref)
		}
		if done.Action != "signal" || done.PID != 1001 || done.Name != "worker" || done.Signal != sig {
			t.Errorf("%s: %+v", sig, done)
		}
	}
	if want := []string{"1001:terminated", "1001:killed"}; !slices.Equal(r.k.sent, want) {
		t.Errorf("sent %v, want %v", r.k.sent, want)
	}
	if len(r.events) != 2 || r.events[0] != (Event{Who: "ada", Action: "signal", PID: 1001, Name: "worker", Signal: "TERM"}) {
		t.Errorf("recorded %+v", r.events)
	}
	if r.k.closed != 2 || len(r.k.held) != 0 {
		t.Errorf("pidfds left open: %d closed, %v held", r.k.closed, r.k.held)
	}
	if len(r.stopped) != 0 {
		t.Errorf("a process kill stopped %v", r.stopped)
	}
}

// Who: a workspace admin in their own session. A person who isn't one, a
// tile's credential (one holding xbin:admin, an admin's frame or terminal),
// a delegate and view-as are refused before anything is looked at.
func TestKillWho(t *testing.T) {
	for name, p := range map[string]auth.Principal{
		"a person who isn't an admin":        {UserID: "bob", User: &users.User{ID: "bob", Role: users.RoleUser, Tiles: map[string]string{"apps/x": users.LevelTerminal}}, Via: "session"},
		"a tile token holding xbin:admin":    {Component: "tiles/admin", Via: "instance"},
		"the admin tile's frame of an admin": {Component: "tiles/admin", Via: "frame", UserID: "ada", User: adminUser, Gen: "s.x"},
		"an admin's terminal on the tile":    {Component: "apps/x", Via: "terminal", UserID: "ada", User: adminUser},
		// (a terminal's token carries no User today; were it ever given its person's, it still isn't a person's own session)
		"an admin's shell with no tile":      {Via: "terminal", UserID: "ada", User: adminUser, TermRef: "ref"},
		"a token that only names a terminal": {UserID: "ada", User: adminUser, Via: "session", TermRef: "ref"},
		"an admin's workspace agent":         {UserID: "ada", User: adminUser, Via: "delegate", Agent: "system/agent"},
		"an admin viewing as bob":            {UserID: "bob", User: adminUser, Via: "session", Impersonator: "ada"},
		"nobody":                             {},
	} {
		r := newKillRig(t)
		_, ref := Kill(p, worker, r.d)
		wantRefusal(t, name, ref, http.StatusForbidden, "admin", "workspace admin's")
		if len(r.k.opened) > 0 {
			t.Errorf("%s: a pidfd was opened", name)
		}
		r.nothingDone(t, name)
	}
	if _, ref := Kill(auth.Principal{Owner: true, Via: "bearer"}, worker, newKillRig(t).d); ref != nil {
		t.Errorf("the root token: %+v", ref)
	}
}

// Each guard forced, nothing signalled.
func TestKillRefusals(t *testing.T) {
	type tc struct {
		name   string
		req    func(*KillRequest)
		setup  func(*killRig)
		status int
		code   string
		words  string
		stop   bool // the refusal offers the sandbox's stop
	}
	for _, c := range []tc{
		{name: "a signal but TERM or KILL", req: func(q *KillRequest) { q.Signal = "HUP" }, status: 400, code: "signal", words: `"TERM" or "KILL"`},
		{name: "a lower-case signal", req: func(q *KillRequest) { q.Signal = "term" }, status: 400, code: "signal"},
		{name: "no start", req: func(q *KillRequest) { q.Start = 0 }, status: 400, code: "request"},
		{name: "a system component", req: func(q *KillRequest) { q.Tile = "xbin/agent" }, status: 400, code: "sealed"},
		{name: "a sandbox of another tile", req: func(q *KillRequest) { q.Tile = "apps/other" }, status: 404, code: "sandbox", words: "not running on apps/other"},
		{name: "a sandbox that ended", req: func(q *KillRequest) { q.Sandbox = "backend:apps~x:g2" }, status: 404, code: "sandbox"},
		{name: "a pid not in the leaf", req: func(q *KillRequest) { q.PID, q.Start = 1201, 7100 }, status: 409, code: "moved", words: "not in this sandbox any more"},
		{name: "a pid of another tile", req: func(q *KillRequest) { q.PID, q.Start = 900, 100 }, status: 409, code: "moved"},
		{name: "xbind itself", req: func(q *KillRequest) { q.PID = os.Getpid() }, status: 409, code: "moved"},
		{name: "init", req: func(q *KillRequest) { q.PID = 1 }, status: 409, code: "moved"},
		{name: "the right pid, a recycled one (another start time)", req: func(q *KillRequest) { q.Start = 5101 }, status: 409, code: "ended", words: "another process has its number now"},
		{name: "a process that ended", setup: func(r *killRig) { r.fx.fake.remove(1001) }, status: 409, code: "ended", words: "ended already"},
		{name: "a leaf that can't be read", setup: func(r *killRig) { delete(r.fx.leaves, "apps~x") }, status: 409, code: "moved"},
		{name: "a sandbox without a leaf", req: func(q *KillRequest) { q.Sandbox, q.PID, q.Start = "t-alice", 1201, 7100 }, status: 409, code: "no-leaf", words: "end the sandbox instead", stop: true},
		{name: "a VM's host process", req: func(q *KillRequest) { q.Sandbox, q.PID, q.Start = "backend+dev:apps~x:g2", 1601, 6501 }, status: 409, code: "vm", stop: true},
		{name: "another sandbox's first process", req: func(q *KillRequest) { q.PID, q.Start = 1300, 8000 },
			setup: func(r *killRig) { r.fx.leaves["apps~x"] = append(r.fx.leaves["apps~x"], 1300) }, status: 409, code: "first", words: "t-carol"},
		{name: "the pidfd's process reaped before the open", setup: func(r *killRig) { r.k.reaped[1001] = true }, status: 409, code: "ended"},
		{name: "it leaves the leaf between the first check and the pidfd's",
			setup: func(r *killRig) {
				r.d.Opened = func() { r.fx.leaves["apps~x"] = []int{1000, 1002} }
			}, status: 409, code: "moved", words: "not in this sandbox any more"},
		{name: "its number goes to another process between the checks",
			setup: func(r *killRig) {
				r.d.Opened = func() {
					r.fx.fake.add(fp{pid: 1001, ppid: 1000, nspid: []int{1001, 9}, name: "newcomer", start: 9999, fds: 1})
				}
			}, status: 409, code: "ended", words: "another process has its number now"},
		{name: "the pidfd names no process any more (reaped after the checks)",
			setup: func(r *killRig) { r.d.Opened = func() { r.k.reaped[1001] = true } }, status: 409, code: "ended"},
	} {
		r := newKillRig(t)
		if c.setup != nil {
			c.setup(r)
		}
		req := worker
		if c.req != nil {
			c.req(&req)
		}
		_, ref := Kill(adaP, req, r.d)
		wantRefusal(t, c.name, ref, c.status, c.code, c.words)
		if ref != nil && (ref.Stop != nil) != c.stop {
			t.Errorf("%s: stop offered %+v, want %v", c.name, ref.Stop, c.stop)
		}
		r.nothingDone(t, c.name)
		if len(r.k.held) != 0 {
			t.Errorf("%s: a pidfd left open", c.name)
		}
	}
}

// The first process is the sandbox's stop: no signal, the stop its own
// code makes, recorded as a stop — for a sandbox with a leaf, one without
// and a VM alike. The offer a refusal makes is that request.
func TestKillFirstProcessIsTheStop(t *testing.T) {
	for _, req := range []KillRequest{
		{Tile: "apps/x", Sandbox: "backend:apps~x:g3", PID: 1000, Start: 5000, Signal: "KILL"},
		{Tile: "apps/x", Sandbox: "t-alice", PID: 1200, Start: 7000, Signal: "TERM"},
		{Tile: "apps/x", Sandbox: "backend+dev:apps~x:g2", PID: 1600, Start: 6500, Signal: "TERM"},
		{Tile: "apps/x", Sandbox: "tile:apps~x:build", PID: 1500, Start: 9500, Signal: "TERM"},
	} {
		r := newKillRig(t)
		done, ref := Kill(adaP, req, r.d)
		if ref != nil {
			t.Fatalf("%s: %+v", req.Sandbox, ref)
		}
		if done.Action != "stop" || !slices.Equal(r.stopped, []string{req.Sandbox}) || len(r.k.sent) != 0 || len(r.k.opened) != 0 {
			t.Errorf("%s: %+v, stopped %v, sent %v", req.Sandbox, done, r.stopped, r.k.sent)
		}
		if len(r.events) != 1 || r.events[0].Action != "stop" || r.events[0].Who != "ada" {
			t.Errorf("%s: recorded %+v", req.Sandbox, r.events)
		}
	}
	// a stale listing's first process (the sandbox restarted under its pid
	// with another start) stops nothing
	r := newKillRig(t)
	_, ref := Kill(adaP, KillRequest{Tile: "apps/x", Sandbox: "backend:apps~x:g3", PID: 1000, Start: 4999, Signal: "TERM"}, r.d)
	wantRefusal(t, "a stale first process", ref, 409, "ended", "ended already")
	r.nothingDone(t, "a stale first process")
	// the offer is the first process, as the listing gives it
	r = newKillRig(t)
	_, ref = Kill(adaP, KillRequest{Tile: "apps/x", Sandbox: "t-alice", PID: 1201, Start: 7100, Signal: "TERM"}, r.d)
	if ref == nil || ref.Stop == nil || *ref.Stop != (StopOffer{Sandbox: "t-alice", PID: 1200, Start: 7000}) {
		t.Fatalf("the offer: %+v", ref)
	}
}
