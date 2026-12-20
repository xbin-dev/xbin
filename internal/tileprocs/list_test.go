package tileprocs

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/sbx"
)

var t0 = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

// fixture is one tile with a sandbox of every kind:
//
//	backend:apps~x:g3            main's backend, a leaf, namespace (1000 → 1001 → 1002)
//	backend@p-bob:apps~x:g1      bob's partition's backend (1100)
//	backend+dev:apps~x:g2        dev's backend in a VM (the shim 1600, its VMM 1601)
//	t-alice                      alice's shell, no leaf, no isolation (1200 → 1201)
//	t-carol                      carol's personal session on the partitioned tile, a leaf (1300)
//	a-dave                       dave's agent session (1400)
//	tile:apps~x:build            a tile sandbox (1500)
type fixture struct {
	fake   *fakeProc
	leaves map[string][]int
	src    Sources
	l      *Lister
	now    time.Time
}

func newFixture(t *testing.T) *fixture {
	fx := &fixture{fake: newFakeProc(t), now: t0}
	f := fx.fake
	f.add(fp{pid: 1000, ppid: 900, nspid: []int{1000, 1}, name: "backend", start: 5000, cmd: "/app/backend -listen sock", fds: 7, rss: 100})
	f.add(fp{pid: 1001, ppid: 1000, nspid: []int{1001, 2}, name: "worker", start: 5100, cmd: "worker --token s3cret", fds: -1, cpu: 100})
	f.add(fp{pid: 1002, ppid: 1001, nspid: []int{1002, 3}, name: "sh", start: 5200, cmd: "sh -c true", fds: 3})
	f.add(fp{pid: 1100, ppid: 900, nspid: []int{1100, 1}, name: "backend", start: 6000, cmd: "/app/backend bob", fds: 5})
	f.add(fp{pid: 1600, ppid: 900, nspid: []int{1600, 1}, name: "bx", start: 6500, cmd: "bx __vm-host", fds: 9})
	f.add(fp{pid: 1601, ppid: 1600, nspid: []int{1601, 2}, name: "firecracker", start: 6501, cmd: "firecracker --api-sock x", fds: 12})
	f.add(fp{pid: 1200, ppid: 900, name: "bash", start: 7000, cmd: "bash -l", fds: 4})
	f.add(fp{pid: 1201, ppid: 1200, name: "sleep", start: 7100, cmd: "sleep 600 secret-arg", fds: 3})
	f.add(fp{pid: 1300, ppid: 900, nspid: []int{1300, 1}, name: "zsh", start: 8000, cmd: "zsh carols-arg", fds: 4})
	f.add(fp{pid: 1400, ppid: 900, nspid: []int{1400, 1}, name: "agent-host", start: 9000, cmd: "agent-host daves-arg", fds: 6})
	f.add(fp{pid: 1500, ppid: 900, nspid: []int{1500, 1}, name: "sbx-agent", start: 9500, cmd: "sbx-agent build", fds: 6})
	f.add(fp{pid: 900, ppid: 1, name: "xbind", start: 100, cmd: "xbind", fds: 40})
	fx.leaves = map[string][]int{
		"apps~x":                    {1000, 1001, 1002},
		"tile-apps~x/d-main/u-bob":  {1100},
		"tile-apps~x/d-dev/backend": {1600, 1601},
		"term-t-carol":              {1300},
		"sbx-apps~x.build":          {1500},
	}
	at := func(sec int) time.Time { return t0.Add(time.Duration(sec) * time.Second) }
	entries := []sbx.Entry{
		{ID: "backend:apps~x:g3", Kind: sbx.Backend, Tile: "apps/x", Mode: sbx.Namespace, PID: 1000, Gen: 3, Leaf: "apps~x", Started: at(-100)},
		{ID: "backend@p-bob:apps~x:g1", Kind: sbx.Backend, Tile: "apps/x", Partition: "user:bob", Mode: sbx.Namespace, PID: 1100, Gen: 1, Leaf: "tile-apps~x/d-main/u-bob", Started: at(-90)},
		{ID: "backend+dev:apps~x:g2", Kind: sbx.Backend, Tile: "apps/x", Deployment: "dev", Mode: sbx.VM, PID: 1600, Gen: 2, Leaf: "tile-apps~x/d-dev/backend", Started: at(-80)},
		{ID: "t-alice", Kind: sbx.Terminal, Tile: "apps/x", User: "alice", Mode: sbx.Host, PID: 1200, Started: at(-70)},
		{ID: "t-carol", Kind: sbx.Terminal, Tile: "apps/x", User: "carol", Mode: sbx.Namespace, PID: 1300, Leaf: "term-t-carol", Restricted: true, Started: at(-60)},
		{ID: "a-dave", Kind: sbx.Agent, Tile: "apps/x", User: "dave", Mode: sbx.Namespace, PID: 1400, Started: at(-50)},
		{ID: "tile:apps~x:build", Kind: sbx.Tile, Tile: "apps/x", Name: "build", Mode: sbx.Namespace, PID: 1500, Leaf: "sbx-apps~x.build", Started: at(-40)},
	}
	sessions := map[string]Session{
		"t-alice": {Name: "alice's shell"},
		"t-carol": {Name: "carol's notes", Personal: true},
		"a-dave":  {Name: "fix the bug", Status: "running"},
	}
	fx.src = Sources{
		Entries: entries,
		LeafPids: func(e sbx.Entry) ([]int, bool) {
			p, ok := fx.leaves[e.Leaf]
			return p, ok
		},
		Session: func(id string) (Session, bool) { s, ok := sessions[id]; return s, ok },
		Usage: func(e sbx.Entry) Usage {
			if e.ID != "backend:apps~x:g3" {
				return Usage{}
			}
			cpu, mem, pids := 12.5, int64(1<<20), int64(3)
			return Usage{CPU: &cpu, Mem: &mem, Pids: &pids}
		},
	}
	fx.l = &Lister{Proc: f.proc, Now: func() time.Time { return fx.now }}
	return fx
}

var (
	alice = Caller{Reader: "alice", Home: "alice", Partition: "user:alice"}
	bob   = Caller{Reader: "bob", Home: "bob", Partition: "user:bob"}
	ada   = Caller{Reader: "ada", Admin: true, Home: "ada", Partition: "user:ada"}
)

func ids(a Answer) string {
	var out []string
	for _, s := range a.Sandboxes {
		out = append(out, s.ID)
	}
	return strings.Join(out, " ")
}

func sandboxOf(t *testing.T, a Answer, id string) Sandbox {
	t.Helper()
	for _, s := range a.Sandboxes {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("no sandbox %s in %s", id, ids(a))
	return Sandbox{}
}

// The tree of each kind: a leaf's members as the sandbox numbers them
// (NSpid), the host's pid beside, the parent in the same numbering, tree
// order; a sandbox without a leaf its first process's descendants; a VM's
// host side with its note; null for what can't be read.
func TestListShapes(t *testing.T) {
	fx := newFixture(t)
	a := fx.l.List("apps/x", ada, fx.src)
	if a.Tile != "apps/x" || a.At != t0.Unix() || !a.CanKill || a.Others.Sandboxes != 0 {
		t.Fatalf("head: %+v", a)
	}
	if got := ids(a); got != "backend:apps~x:g3 backend@p-bob:apps~x:g1 backend+dev:apps~x:g2 t-alice t-carol a-dave tile:apps~x:build" {
		t.Fatalf("sandboxes: %s", got)
	}
	main := sandboxOf(t, a, "backend:apps~x:g3")
	type row struct{ pid, host, ppid int }
	var got []row
	for _, p := range main.Procs {
		got = append(got, row{p.PID, p.HostPID, p.PPid})
	}
	if want := []row{{1, 1000, 0}, {2, 1001, 1}, {3, 1002, 2}}; !equalRows(got, want) {
		t.Fatalf("main's tree: %+v, want %+v", got, want)
	}
	p0 := main.Procs[0]
	if p0.Name != "backend" || p0.Start != 5000 || p0.State != "S" || p0.Threads != 1 || p0.RSS != 100*4096 ||
		p0.FDs == nil || *p0.FDs != 7 || p0.Uptime != 950 || p0.CPU != nil || p0.Cmd == nil || *p0.Cmd != "/app/backend -listen sock" {
		t.Fatalf("main's first process: %+v", p0)
	}
	if !p0.First || main.Procs[1].First || main.Procs[2].First {
		t.Errorf("first: %v %v %v, want it on the sandbox's first process alone", p0.First, main.Procs[1].First, main.Procs[2].First)
	}
	if main.Procs[1].FDs != nil {
		t.Errorf("an fd count xbind can't read: %v, want null", *main.Procs[1].FDs)
	}
	if main.Usage.CPU == nil || *main.Usage.CPU != 12.5 || main.Status != "running" || main.Started != t0.Add(-100*time.Second).Unix() {
		t.Errorf("main's row: %+v", main)
	}
	b, _ := json.Marshal(sandboxOf(t, a, "t-carol"))
	if !strings.Contains(string(b), `"usage":{"cpu":null,"mem":null,"pids":null}`) || !strings.Contains(string(b), `"limit":{}`) {
		t.Errorf("a sandbox without a sample: %s", b)
	}

	term := sandboxOf(t, a, "t-alice") // no leaf: the first process and its descendants
	if len(term.Procs) != 2 || term.Procs[0].PID != 1200 || term.Procs[0].HostPID != 0 || term.Procs[1].PID != 1201 || term.Procs[1].PPid != 1200 {
		t.Fatalf("the shell's tree: %+v", term.Procs)
	}
	if term.Name != "alice's shell" || term.Owner != "alice" || term.Mine {
		t.Errorf("alice's shell as the admin sees it: %+v", term)
	}
	vm := sandboxOf(t, a, "backend+dev:apps~x:g2")
	if vm.ProcsNote != NoteVM || len(vm.Procs) != 2 || vm.Deployment != "dev" || vm.Mode != sbx.VM {
		t.Errorf("the VM's row: %+v", vm)
	}
	if ag := sandboxOf(t, a, "a-dave"); ag.Status != "running" || ag.Name != "fix the bug" || len(ag.Procs) != 1 {
		t.Errorf("the agent's row: %+v", ag)
	}
	if ts := sandboxOf(t, a, "tile:apps~x:build"); ts.Name != "build" || ts.Owner != "" || len(ts.Procs) != 1 {
		t.Errorf("the tile sandbox's row: %+v", ts)
	}
}

func equalRows[T comparable](a, b []T) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Who sees what: a person with terminal level the shared backends and
// what they drive, the rest counted; an admin everything, another
// person's personal session without its name; cmd for the shared backends
// and the caller's own sandboxes alone, for admins too.
func TestListVisibility(t *testing.T) {
	fx := newFixture(t)
	cmds := func(a Answer) map[string]bool {
		out := map[string]bool{}
		for _, s := range a.Sandboxes {
			for _, p := range s.Procs {
				if p.Cmd != nil {
					out[s.ID] = true
				}
			}
		}
		return out
	}
	for _, c := range []struct {
		who    Caller
		ids    string
		others int
		cmd    string // the sandboxes whose processes carry cmd
		mine   string
	}{
		{alice, "backend:apps~x:g3 backend+dev:apps~x:g2 t-alice", 4, "backend+dev:apps~x:g2 backend:apps~x:g3 t-alice", "t-alice"},
		{bob, "backend:apps~x:g3 backend@p-bob:apps~x:g1 backend+dev:apps~x:g2", 4, "backend+dev:apps~x:g2 backend:apps~x:g3 backend@p-bob:apps~x:g1", "backend@p-bob:apps~x:g1"},
		{ada, "backend:apps~x:g3 backend@p-bob:apps~x:g1 backend+dev:apps~x:g2 t-alice t-carol a-dave tile:apps~x:build", 0, "backend+dev:apps~x:g2 backend:apps~x:g3", ""},
		{Caller{Reader: "carol", Admin: true, Home: "carol", Partition: "user:carol"}, "backend:apps~x:g3 backend@p-bob:apps~x:g1 backend+dev:apps~x:g2 t-alice t-carol a-dave tile:apps~x:build", 0, "backend+dev:apps~x:g2 backend:apps~x:g3 t-carol", "t-carol"},
	} {
		a := fx.l.List("apps/x", c.who, fx.src)
		if got := ids(a); got != c.ids || a.Others.Sandboxes != c.others || a.CanKill != c.who.Admin {
			t.Errorf("%s sees %q, others %d, canKill %v", c.who.Reader, got, a.Others.Sandboxes, a.CanKill)
		}
		var cm, mine []string
		got := cmds(a)
		for _, s := range a.Sandboxes {
			if s.Mine {
				mine = append(mine, s.ID)
			}
		}
		for _, id := range strings.Fields(c.cmd) {
			if !got[id] {
				t.Errorf("%s: no cmd in %s", c.who.Reader, id)
			}
			delete(got, id)
		}
		for id := range got {
			cm = append(cm, id)
		}
		if len(cm) > 0 {
			t.Errorf("%s gets the command lines of %v", c.who.Reader, cm)
		}
		if strings.Join(mine, " ") != c.mine {
			t.Errorf("%s's own: %v, want %q", c.who.Reader, mine, c.mine)
		}
		if strings.Contains(mustJSON(t, a), "s3cret") != (c.cmd != "") {
			t.Errorf("%s: the shared backend's command line", c.who.Reader)
		}
		for _, leak := range []string{"carols-arg", "daves-arg", "sbx-agent build"} {
			if strings.Contains(mustJSON(t, a), leak) && !(leak == "carols-arg" && c.who.Home == "carol") {
				t.Errorf("%s reads %q", c.who.Reader, leak)
			}
		}
	}
	// PD-09: carol's personal session keeps its owner and loses its name
	// for anyone but carol; alice's shell, on no partition, keeps its name.
	a := fx.l.List("apps/x", ada, fx.src)
	if s := sandboxOf(t, a, "t-carol"); s.Name != "" || s.Owner != "carol" {
		t.Errorf("carol's session as an admin sees it: %+v", s)
	}
	if s := sandboxOf(t, a, "backend@p-bob:apps~x:g1"); s.Owner != "bob" || s.Partition != "user:bob" || s.Name != "" {
		t.Errorf("bob's partition as an admin sees it: %+v", s)
	}
	carol := fx.l.List("apps/x", Caller{Reader: "carol", Admin: true, Home: "carol"}, fx.src)
	if s := sandboxOf(t, carol, "t-carol"); s.Name != "carol's notes" {
		t.Errorf("carol's own session: %+v", s)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// CPU is the change since the same reader's last listing of the tile,
// kept 30 s: a first listing (and another reader's) is null, the second
// the rate, one after the reading expired null again.
func TestListCPU(t *testing.T) {
	fx := newFixture(t)
	worker := fp{pid: 1001, ppid: 1000, nspid: []int{1001, 2}, name: "worker", start: 5100, cmd: "worker --token s3cret", fds: -1}
	cpuOf := func(a Answer) *float64 { return sandboxOf(t, a, "backend:apps~x:g3").Procs[1].CPU }
	fx.fake.setCPU(worker, 100)
	if c := cpuOf(fx.l.List("apps/x", ada, fx.src)); c != nil {
		t.Fatalf("a first reading: %v, want null", *c)
	}
	fx.now = t0.Add(10 * time.Second)
	fx.fake.setCPU(worker, 600) // 5 s of CPU in 10 s
	if c := cpuOf(fx.l.List("apps/x", ada, fx.src)); c == nil || *c != 0.5 {
		t.Fatalf("the second reading: %v, want 0.5 cores", c)
	}
	if c := cpuOf(fx.l.List("apps/x", bob, fx.src)); c != nil {
		t.Errorf("another reader's first: %v, want null", *c)
	}
	fx.now = t0.Add(10*time.Second + 500*time.Millisecond) // a second tab, half a second later
	fx.fake.setCPU(worker, 650)                            // half a second of CPU in half a second
	if c := cpuOf(fx.l.List("apps/x", ada, fx.src)); c == nil || *c != 1 {
		t.Errorf("a reading half a second later: %v, want 1 core", c)
	}
	fx.now = t0.Add(12 * time.Second) // …which didn't replace the reading of 10 s: 150 ticks in 2 s
	fx.fake.setCPU(worker, 900)
	if c := cpuOf(fx.l.List("apps/x", ada, fx.src)); c == nil || *c != 1.5 {
		t.Errorf("against the kept reading: %v, want 1.5 cores", c)
	}
	fx.now = t0.Add(43 * time.Second) // the reading of 12 s is 31 s old: gone
	if c := cpuOf(fx.l.List("apps/x", ada, fx.src)); c != nil {
		t.Errorf("after the reading expired: %v, want null", *c)
	}
}

// At most MaxProcs a sandbox, oldest first, the note saying so.
func TestListCap(t *testing.T) {
	fx := newFixture(t)
	members := []int{1000}
	for i := 0; i < 600; i++ {
		pid := 3000 + i
		fx.fake.add(fp{pid: pid, ppid: 1000, nspid: []int{pid, 10 + i}, name: "w", start: int64(6000 + i), fds: 1})
		members = append(members, pid)
	}
	fx.leaves["apps~x"] = members
	s := sandboxOf(t, fx.l.List("apps/x", ada, fx.src), "backend:apps~x:g3")
	if len(s.Procs) != MaxProcs || s.ProcsNote != NoteCut || s.Procs[0].HostPID != 1000 || s.Procs[MaxProcs-1].HostPID != 3000+MaxProcs-2 {
		t.Fatalf("%d procs, note %q, first %d, last %d", len(s.Procs), s.ProcsNote, s.Procs[0].HostPID, s.Procs[len(s.Procs)-1].HostPID)
	}
}

// Generations of one deployment share a leaf (blue/green): each lists the
// members that descend from its first process; one that descends from
// neither goes to the newest.
func TestListSharedLeaf(t *testing.T) {
	f := newFakeProc(t)
	for _, p := range []fp{
		{pid: 2000, ppid: 900, nspid: []int{2000, 1}, name: "old", start: 10},
		{pid: 2001, ppid: 2000, nspid: []int{2001, 2}, name: "old-child", start: 11},
		{pid: 2100, ppid: 900, nspid: []int{2100, 1}, name: "new", start: 20},
		{pid: 2101, ppid: 2100, nspid: []int{2101, 2}, name: "new-child", start: 21},
		{pid: 2200, ppid: 1, nspid: []int{2200}, name: "stray", start: 30},
	} {
		f.add(p)
	}
	src := Sources{
		Entries: []sbx.Entry{
			{ID: "backend:apps~y:g1", Kind: sbx.Backend, Tile: "apps/y", PID: 2000, Gen: 1, Leaf: "apps~y", Mode: sbx.Namespace, Started: t0},
			{ID: "backend:apps~y:g2", Kind: sbx.Backend, Tile: "apps/y", PID: 2100, Gen: 2, Leaf: "apps~y", Mode: sbx.Namespace, Started: t0.Add(time.Second)},
		},
		LeafPids: func(sbx.Entry) ([]int, bool) { return []int{2000, 2001, 2100, 2101, 2200}, true },
	}
	a := (&Lister{Proc: f.proc, Now: func() time.Time { return t0 }}).List("apps/y", ada, src)
	names := func(s Sandbox) string {
		var out []string
		for _, p := range s.Procs {
			out = append(out, p.Name)
		}
		return strings.Join(out, " ")
	}
	if got := names(sandboxOf(t, a, "backend:apps~y:g1")); got != "old old-child" {
		t.Errorf("g1: %s", got)
	}
	if got := names(sandboxOf(t, a, "backend:apps~y:g2")); got != "new new-child stray" {
		t.Errorf("g2: %s", got)
	}
}
