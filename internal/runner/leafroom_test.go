package runner

// covers D440 — the memory a leaf may hold while a tile's versions overlap
// (leafroom.go): over the runner's own Ensure, Changed and StopAll with the
// fake engine, whose generations join and leave the model cgroup
// (fakeCgroup) as startDeployment's do. A test holds a generation's drain
// open (hold) and ends it (release), so every order is given, never waited
// for by the clock.

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/cgroup"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/sbx"
)

type roomRig struct {
	t    *testing.T
	r    *Runner
	f    *fakeEngine
	cg   *fakeCgroup
	c    *registry.Component
	oom  oomTape
	log  bytes.Buffer // the backend log's lines of ended generations
	mu   sync.Mutex
	mem  int64  // the tile's memory limit, bytes (LimitsFor's)
	asks func() // run once inside the next LimitsFor, after it has its answer
	held map[int]chan struct{}
	pids map[int]int
}

const mib = 1 << 20

func newRoomRig(t *testing.T, memMiB int64) *roomRig {
	t.Helper()
	g := &roomRig{t: t, c: &registry.Component{Path: "apps/x", Manifest: registry.Manifest{Runtime: "go"}},
		cg: newFakeCgroup(tileCaps), mem: memMiB * mib, held: map[int]chan struct{}{}, pids: map[int]int{}}
	g.r, g.f, _ = newSeamRunner(t, g.c)
	g.r.cgOps, g.r.OnOOM, g.r.Sandboxes = g.cg, g.oom.on, sbx.New()
	g.r.LimitsFor = func(tile, dep string) cgroup.Limits {
		g.mu.Lock()
		l, f := cgroup.Limits{MemMax: g.mem, PidsMax: 512}, g.asks
		g.asks = nil
		g.mu.Unlock()
		if f != nil {
			f()
		}
		return l
	}
	unlist := map[*instance]func(){}
	g.r.engine.start = func(c *registry.Component, bin string, gen int) (*instance, error) {
		inst, err := g.f.start(c, bin, gen)
		inst.leaf = g.r.leafOf(c, "main")
		pid := fakePid + gen
		g.mu.Lock()
		g.pids[gen] = pid
		unlist[inst] = g.r.sbxAddLeaf(c, gen, inst.sock, pid, inst.leaf)
		g.mu.Unlock()
		inst.seat = g.r.joinLeaf(c.Path, "main", inst.leaf, inst.sock, pid)
		return inst, err
	}
	g.r.engine.stop = func(inst *instance, d time.Duration) {
		g.mu.Lock()
		held := g.held[inst.gen]
		g.mu.Unlock()
		if held != nil {
			<-held
		}
		g.end(inst)
		g.mu.Lock()
		unlist[inst]()
		g.mu.Unlock()
		g.f.stop(inst, d)
	}
	return g
}

// end is a generation's process gone, as startDeployment's wait sees it.
func (g *roomRig) end(inst *instance) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if pid := g.pids[inst.gen]; pid != 0 {
		delete(g.pids, inst.gen)
		g.cg.exit(inst.leaf, pid)
		g.r.noteExit(g.c, "main", inst, &g.log)
	}
}

// hold keeps generation gen's drain open until release.
func (g *roomRig) hold(gen int) {
	g.mu.Lock()
	g.held[gen] = make(chan struct{})
	g.mu.Unlock()
}

func (g *roomRig) release(gen int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	close(g.held[gen])
}

// full has the tile's leaf read as holding memMiB, on a host that can't swap.
func (g *roomRig) full(memMiB int64) {
	g.cg.mu.Lock()
	defer g.cg.mu.Unlock()
	u := g.cg.usage[ckX]
	u.MemCurrent, g.cg.noSwap = memMiB*mib, true
	g.cg.usage[ckX] = u
}

func (g *roomRig) limit(memMiB int64) {
	g.mu.Lock()
	g.mem = memMiB * mib
	g.mu.Unlock()
}

// save restarts the tile's backend and waits for the generation want ("g2").
func (g *roomRig) save(want string) {
	g.t.Helper()
	g.r.Changed(g.c)
	waitUntil(g.t, want+" healthy", func() bool { return statusOf(g.r, "apps/x") == "healthy "+want })
}

// wrote waits until the runner has asked for exactly want of the tile's
// leaf since the last call: "join 2048" (the cap a generation joined
// under, MiB), "set 1024", "remove".
func (g *roomRig) wrote(what string, want ...string) {
	g.t.Helper()
	var got []string
	deadline := time.Now().Add(5 * time.Second)
	for {
		got = append(got, leafWrites(g.t, g.cg.takeLog(), ckX)...)
		if len(got) >= len(want) || time.Now().After(deadline) {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if !slices.Equal(got, want) {
		g.t.Errorf("%s: the leaf was asked for %q, want %q", what, got, want)
	}
}

func leafWrites(t *testing.T, log []string, leaf string) []string {
	t.Helper()
	var out []string
	for _, e := range log {
		op, rest, _ := strings.Cut(e, " ")
		name, rest, _ := strings.Cut(rest, " ")
		if name != leaf {
			continue
		}
		var n int64
		switch op {
		case "add", "resize":
			_, _ = fmt.Sscanf(rest, "mem=%d", &n)
		case "addmem":
			_, _ = fmt.Sscanf(rest, "max=%d", &n)
		case "remove":
			out = append(out, "remove")
			continue
		}
		out = append(out, fmt.Sprintf("%s %d", map[bool]string{true: "set", false: "join"}[op == "resize"], n/mib))
	}
	return out
}

// told checks that everybody who asks for the tile's memory limit hears
// memMiB: the runtime rows, each generation's own row, the alerts' poll and
// the row of what waits for a restart.
func (g *roomRig) told(what string, memMiB int64) {
	g.t.Helper()
	if rows := g.r.Inspect(); len(rows) != 1 || rows[0].Cgroup == nil || rows[0].Cgroup.MemMax != memMiB*mib {
		g.t.Errorf("%s: the runtime row says %+v, want %d MiB", what, rows[0].Cgroup, memMiB)
	}
	for _, e := range g.r.Sandboxes.List(sbx.Filter{}) {
		for _, u := range g.r.GenUsage([]sbx.Entry{e}, func(sbx.Entry) string { return "" }) {
			if u.MemMax != memMiB*mib {
				g.t.Errorf("%s: %s's usage says a limit of %d MiB, want %d", what, e.ID, u.MemMax/mib, memMiB)
			}
		}
		if c, ok := g.r.LeafCaps(e); !ok || c.MemMax != memMiB*mib {
			g.t.Errorf("%s: %s's caps say %d MiB, want %d", what, e.ID, c.MemMax/mib, memMiB)
		}
	}
	for _, h := range g.r.AtLimitTile("apps/x") {
		if h.LimitMiB != memMiB {
			g.t.Errorf("%s: the alerts' poll says %d MiB, want %d", what, h.LimitMiB, memMiB)
		}
	}
}

// covers D440 — a save, a grant change, a restart: the leaf has room for two
// from the new version's join until the old one is gone, and then the
// tile's own limit again; who asks for the tile's limit hears one number
// all along; an OOM kill in between is told once, with that number.
func TestLeafRoomForTwo(t *testing.T) {
	g := newRoomRig(t, 1024)
	if a := answer(g.r.Ensure(t.Context(), g.c)); a != "g1" {
		t.Fatalf("ensure: %s", a)
	}
	g.wrote("alone", "join 1024")
	g.told("alone", 1024)

	g.hold(1)
	g.save("g2")
	g.wrote("g2 beside g1", "join 2048")
	g.told("both", 1024)
	if a := g.r.AppliedMem("apps/x"); a != 0 {
		t.Errorf("both: %d MiB wait for a restart, want none", a)
	}
	g.cg.mu.Lock()
	g.cg.kills[ckX] = 1
	g.cg.mu.Unlock()
	g.release(1)
	g.wrote("g1 gone", "set 1024")
	g.told("g1 gone", 1024)
	if evs, want := g.oom.take(), []OOMEvent{{Tile: "apps/x", Deployment: "main", Gen: 1, Kills: 1, LimitMiB: 1024}}; !reflect.DeepEqual(evs, want) {
		t.Errorf("the kill was told as %+v, want %+v", evs, want)
	}

	g.r.Stop("apps/x")
	g.wrote("stopped", "remove")
	if evs := g.oom.take(); len(evs) != 0 {
		t.Errorf("the kill was told again: %+v", evs)
	}
}

// covers D440 — every way a second version goes: the new one never listens;
// the serving one crashes while the older drains; both are stopped with
// xbind. Whoever is left has the tile's own limit.
func TestLeafRoomHoweverOneGoes(t *testing.T) {
	g := newRoomRig(t, 1024)
	g.r.Ensure(t.Context(), g.c)
	g.wrote("alone", "join 1024")

	g.f.failNext("health", "apps/x", "main", 1)
	g.r.Changed(g.c)
	g.wrote("g2 never listened", "join 2048", "set 1024")
	if s := statusOf(g.r, "apps/x"); !strings.HasPrefix(s, "healthy g2") && curOf(t, g.r, "apps/x", "main").gen != 1 {
		t.Errorf("after a failed start: %s", s)
	}

	g.hold(1)
	g.save("g3")
	g.wrote("g3 beside g1", "join 2048")
	g3 := curOf(t, g.r, "apps/x", "main")
	g.end(g3)
	g.f.crash("apps/x", "main")
	g.wrote("g3 crashed, g1 drains", "set 1024")
	waitUntil(t, "the crash seen", func() bool {
		s := g.r.existingState("apps/x")
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.cur == nil
	})
	if a := answer(g.r.Ensure(t.Context(), g.c)); a != "g4" {
		t.Fatalf("after the crash: %s", a)
	}
	g.wrote("g4 beside g1", "join 2048")

	g.r.StopAll() // g4; g1 is another stop's to end
	g.release(1)
	g.wrote("xbind stops", "remove") // no cap is lowered under what is being stopped
}

// covers D440 — two starts in a row before the first old version is gone:
// each version that lives has its room, whichever goes first; from the
// fourth on they share three.
func TestLeafRoomForThreeAtOnce(t *testing.T) {
	g := newRoomRig(t, 1024)
	g.r.Ensure(t.Context(), g.c)
	g.hold(1)
	g.hold(2)
	g.save("g2")
	g.save("g3")
	g.wrote("three at once", "join 1024", "join 2048", "join 3072")
	g.told("three at once", 1024)
	g.release(2)
	g.wrote("the newer old one goes first", "set 2048")
	g.told("two left", 1024)
	g.hold(3)
	g.save("g4")
	g.hold(4)
	g.save("g5")
	g.wrote("four at once", "join 3072", "join 3072")
	g.release(3)
	g.release(1)
	g.wrote("two left", "set 2048")
	g.release(4)
	g.wrote("one left", "set 1024")
}

// covers D440 — a tile without a memory limit: its leaf has none with one
// version and with two, and nothing is written when one goes. One whose limit
// is taken away while a version lives: the leaf's is lifted before the next
// joins, and is not back when the old one goes.
func TestLeafRoomWithoutALimit(t *testing.T) {
	g := newRoomRig(t, 0)
	g.r.Ensure(t.Context(), g.c)
	g.hold(1)
	g.save("g2")
	g.release(1)
	waitUntil(t, "g1 gone", func() bool { pids, _ := g.cg.Procs(ckX); return len(pids) == 1 })
	g.r.Stop("apps/x")
	g.wrote("no limit", "join 0", "join 0", "remove")

	g.limit(1024)
	g.r.Ensure(t.Context(), g.c)
	g.hold(3)
	g.limit(0)
	g.save("g4")
	g.release(3)
	waitUntil(t, "g3 gone", func() bool { pids, _ := g.cg.Procs(ckX); return len(pids) == 1 })
	g.r.Stop("apps/x")
	g.wrote("the limit taken away", "join 1024", "set 0", "join 0", "remove")
}

// covers D440 D203 — a limit changed while two live. A raise is both's at
// once; a lower one is the next version's, the old one keeping what it runs
// with, also when that next version fails; a raise that lands between a
// start's reading of the limit and its join isn't lost.
func TestLeafRoomLimitChangedMeanwhile(t *testing.T) {
	g := newRoomRig(t, 1024)
	g.r.Ensure(t.Context(), g.c)
	g.hold(1)
	g.save("g2")
	g.wrote("two", "join 1024", "join 2048")
	g.limit(1536)
	g.r.ApplyLimits("apps/x", false)
	g.wrote("raised", "set 3072")
	g.told("raised", 1536)
	g.r.ApplyLimits("apps/x", false)
	g.release(1)
	g.wrote("raised, one left", "set 1536")

	g.limit(512)
	g.r.ApplyLimits("apps/x", false)
	if a := g.r.AppliedMem("apps/x"); a != 1536 {
		t.Errorf("a lower limit waits: applied %d MiB, want 1536", a)
	}
	g.f.failNext("health", "apps/x", "main", 1)
	g.r.Changed(g.c)
	g.wrote("a lower limit's start fails", "join 2048", "set 1536")
	if a := g.r.AppliedMem("apps/x"); a != 1536 {
		t.Errorf("after the failed start: applied %d MiB, want 1536", a)
	}
	g.told("after the failed start", 1536)
	g.hold(2)
	g.save("g4")
	g.wrote("the lower limit's version beside the old", "join 2048")
	if a := g.r.AppliedMem("apps/x"); a != 0 {
		t.Errorf("the version that serves has the new limit: applied %d MiB, want none", a)
	}
	if u := g.r.Inspect()[0].Cgroup; u.MemMax != 512*mib {
		t.Errorf("the serving version's row: %d MiB, want 512", u.MemMax/mib)
	}
	g.release(2)
	g.wrote("the lower limit alone", "set 512")

	g.hold(4)
	g.mu.Lock()
	g.asks = func() { g.limit(2048); g.r.ApplyLimits("apps/x", false) }
	g.mu.Unlock()
	g.save("g5")
	g.wrote("raised inside a start", "set 2048", "join 2560", "set 4096")
	g.release(4)
	g.wrote("raised inside a start, one left", "set 2048")
}

// covers D440 — people's partitions: each person's instance has a leaf of
// its own, so one person's restart makes room in theirs alone, and a raise
// reaches every leaf at the room it has.
func TestLeafRoomPerPartition(t *testing.T) {
	g := newRoomRig(t, 1024)
	leafOf := func(who string) string { return partitionLeaf("apps/x", "main", "u-"+strings.Repeat(who, 32)) }
	join := func(who string, gen int) *instance {
		inst := &instance{gen: gen, leaf: leafOf(who), sock: fmt.Sprintf("%s/g%d.sock", who, gen), cmd: nil}
		inst.seat = g.r.joinLeaf("apps/x", "main", inst.leaf, inst.sock, fakePid+gen)
		return inst
	}
	writes := func(who string) []string {
		var out []string
		waitUntil(t, who+"'s leaf's writes", func() bool {
			g.cg.mu.Lock()
			defer g.cg.mu.Unlock()
			out = leafWrites(t, g.cg.log, leafOf(who))
			return len(out) > 0
		})
		return out
	}
	a1 := join("a", 1)
	join("b", 2)
	join("a", 3)
	if got, want := writes("a"), []string{"join 1024", "join 2048"}; !slices.Equal(got, want) {
		t.Errorf("a's leaf: %q, want %q", got, want)
	}
	if got, want := writes("b"), []string{"join 1024"}; !slices.Equal(got, want) {
		t.Errorf("b's leaf: %q, want %q", got, want)
	}
	g.cg.takeLog()
	g.limit(2048)
	g.r.ApplyLimits("apps/x", false)
	if a, b := writes("a"), writes("b"); !slices.Equal(a, []string{"set 4096"}) || !slices.Equal(b, []string{"set 2048"}) {
		t.Errorf("raised: a %q, b %q, want 4096 and 2048", a, b)
	}
	g.cg.takeLog()
	g.cg.exit(a1.leaf, fakePid+1)
	g.r.noteExit(partitionView(g.c, "user:a", "u-a"), "main", a1, &g.log)
	if got := writes("a"); !slices.Equal(got, []string{"set 2048"}) {
		t.Errorf("a's old one gone: %q", got)
	}
}

// covers D440 D89 — a VM's leaf keeps room for two guests also while it is
// alone, and has each one's while there are more; a tile that turns into a
// VM, or back, has what each version of it needs.
func TestLeafRoomWithVMs(t *testing.T) {
	g := newRoomRig(t, 1024)
	g.r.vms.res = map[string]vmRes{}
	for _, s := range []string{"v1", "v2", "v3"} {
		g.r.vms.res[s] = vmRes{release: func() {}, leafMiB: 704, memMiB: 512}
	}
	insts := map[string]*instance{}
	join := func(sock string) {
		insts[sock] = &instance{gen: len(insts) + 1, leaf: ckX, sock: sock}
		insts[sock].seat = g.r.joinLeaf("apps/x", "main", ckX, sock, fakePid+len(insts))
	}
	exit := func(sock string) {
		g.cg.exit(ckX, fakePid+insts[sock].gen)
		g.r.noteExit(g.c, "main", insts[sock], &g.log)
	}
	join("v1")
	join("v2")
	join("v3")
	g.wrote("VMs", "join 1408", "join 1408", "join 2112")
	exit("v1")
	exit("v2")
	g.wrote("one VM left", "set 1408")
	join("p1")
	g.wrote("no VM any more, the VM still there", "join 1728")
	g.r.ApplyLimits("apps/x", false)
	exit("v3")
	g.wrote("the VM gone", "set 1024")
	g.r.vms.res["v4"] = vmRes{release: func() {}, leafMiB: 256, memMiB: 128}
	join("v4")
	g.wrote("a small VM beside it", "join 1280")
	exit("p1")
	g.wrote("the small VM alone", "set 512")
}

// covers D440 — a new version that holds more than the tile's limit before it
// serves is refused while the old one goes on, and the approvers are told of
// it; not where it is alone, where the kernel can swap, where the two are
// under the limit together, or where what it holds could be reclaimed.
func TestLeafRoomTooBigToTakeOver(t *testing.T) {
	g := newRoomRig(t, 1024)
	held := map[int]int64{1: 1500, 2: 1500, 3: 1500, 4: 900, 5: 1500}
	g.r.room.held = func(inst *instance) int64 { return held[inst.gen] * mib }
	use := func(noSwap bool, memMiB int64) {
		g.cg.mu.Lock()
		defer g.cg.mu.Unlock()
		u := g.cg.usage[ckX]
		u.MemCurrent, g.cg.noSwap = memMiB*mib, noSwap
		g.cg.usage[ckX] = u
	}
	use(true, 1500)
	if a := answer(g.r.Ensure(t.Context(), g.c)); a != "g1" {
		t.Fatalf("alone: %s", a) // the kernel's to judge
	}
	g.wrote("alone", "join 1024")
	g.r.Changed(g.c)
	g.wrote("g2 refused", "join 2048", "set 1024")
	const want = "backend did not become healthy: it needs more memory than the tile may have: 1.5 GiB before it answers anybody, and the tile's memory limit is 1 GiB" +
		" — raise it (the tile's ⚙ → Limits, /xbin/limits, `bx limits raise apps/x memory`)"
	waitUntil(t, "the refusal", func() bool { return strings.Contains(statusOf(g.r, "apps/x"), " · ") })
	if s := statusOf(g.r, "apps/x"); s != "healthy g2 · "+want {
		t.Errorf("the refusal: %s", s)
	}
	if evs, want := g.oom.take(), []OOMEvent{{Tile: "apps/x", Deployment: "main", Gen: 2, LimitMiB: 1024, HeldMiB: 1500}}; !reflect.DeepEqual(evs, want) {
		t.Errorf("the approvers hear of %+v, want %+v", evs, want)
	}
	if a := answer(g.r.Ensure(t.Context(), g.c)); a != "g1" {
		t.Errorf("who serves: %s, want g1", a)
	}
	s := g.r.existingState("apps/x")
	s.mu.Lock()
	if !s.retry.due.IsZero() {
		t.Error("the refused start is tried again by itself: only a person can mend it")
	}
	s.mu.Unlock()
	use(false, 1500)
	g.save("g3") // it would live, slowly
	use(true, 1500)
	g.save("g4")
	use(true, 1000)
	g.save("g5")
}

// covers D440 — a version refused for its size starts by itself once the
// limit is above the one it was refused at; a decision that leaves the limit,
// or lowers it, restarts nothing.
func TestLeafRoomRaiseStartsTheRefused(t *testing.T) {
	g := newRoomRig(t, 1024)
	g.r.room.held = func(inst *instance) int64 { return map[int]int64{2: 1500, 4: 1500}[inst.gen] * mib }
	g.r.Ensure(t.Context(), g.c)
	g.full(1500)
	refused := func(gen int) {
		t.Helper()
		g.r.Changed(g.c)
		waitUntil(t, fmt.Sprintf("g%d refused", gen), func() bool {
			evs := g.oom.take()
			return len(evs) == 1 && evs[0].Gen == gen && evs[0].HeldMiB == 1500
		})
		waitUntil(t, "its start over", func() bool { busy, _ := g.r.Activity(); return !busy })
	}
	refused(2)
	_, before := g.r.Activity()
	g.r.ApplyLimits("apps/x", false)
	g.limit(512)
	g.r.ApplyLimits("apps/x", false)
	if _, now := g.r.Activity(); now != before {
		t.Error("a decision that leaves the limit, or lowers it, restarted the tile")
	}
	g.limit(2048)
	g.r.ApplyLimits("apps/x", false)
	waitUntil(t, "the new version serves", func() bool { return statusOf(g.r, "apps/x") == "healthy g3" })

	g.limit(1024)
	refused(4)
	g.limit(0)
	g.r.ApplyLimits("apps/x", false)
	waitUntil(t, "the new version serves without a limit", func() bool { return statusOf(g.r, "apps/x") == "healthy g5" })
}

// covers D440 — the approvers are told before the refused version has ended,
// and it can take a while to: a raise that comes at once starts it too.
func TestLeafRoomRaisedAsItIsRefused(t *testing.T) {
	g := newRoomRig(t, 1024)
	g.r.room.held = func(inst *instance) int64 { return map[int]int64{2: 1500}[inst.gen] * mib }
	g.r.OnOOM = func(OOMEvent) {
		g.limit(2048)
		g.r.ApplyLimits("apps/x", false)
	}
	g.r.Ensure(t.Context(), g.c)
	g.full(1500)
	g.r.Changed(g.c)
	waitUntil(t, "the new version serves", func() bool { return statusOf(g.r, "apps/x") == "healthy g3" })
}

// covers D440 — with nobody serving, a new version isn't refused for its
// size: the old one beside it only ends. A refusal would keep the tile down.
func TestLeafRoomNobodyServesNobodyRefused(t *testing.T) {
	g := newRoomRig(t, 1024)
	g.r.room.held = func(inst *instance) int64 { return 1500 * mib }
	g.r.Ensure(t.Context(), g.c)
	g.hold(1)
	g.save("g2") // the two are under the limit together
	g.full(1700)
	g.end(curOf(t, g.r, "apps/x", "main"))
	g.f.crash("apps/x", "main")
	waitUntil(t, "the crash seen", func() bool {
		s := g.r.existingState("apps/x")
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.cur == nil
	})
	if a := answer(g.r.Ensure(t.Context(), g.c)); a != "g3" {
		t.Errorf("a request while only g1 drains: %s, want g3", a)
	}
	g.release(1)
	if evs := g.oom.take(); len(evs) != 0 {
		t.Errorf("told of %+v", evs)
	}
}

// covers D440 — whom a new version too large for the limit is refused for:
// the one that serves beside it, and nobody else.
func TestLeafRoomRefusedForWhom(t *testing.T) {
	g := newRoomRig(t, 1024)
	g.r.room.held = func(inst *instance) int64 { return 1024*mib + 1 }
	join := func(leaf string, gen int) *instance {
		inst := &instance{gen: gen, leaf: leaf, waitCh: make(chan struct{})}
		inst.seat = g.r.joinLeaf("apps/x", "main", leaf, "", fakePid+gen)
		return inst
	}
	serves, retired, ended, elsewhere := join(ckX, 1), join(ckX, 2), join(ckX, 3), join(leafXmn, 4)
	retired.retired.Store(true)
	close(ended.waitCh)
	inst := join(ckX, 5)
	g.full(1500)
	for what, old := range map[string]*instance{"nobody": nil, "one being stopped": retired, "one that ended": ended, "one in a leaf of its own": elsewhere} {
		if err := g.r.tooBig(g.c, inst, old); err != nil {
			t.Errorf("beside %s: %v", what, err)
		}
	}
	var e *tooBigError
	if err := g.r.tooBig(g.c, inst, serves); !errors.As(err, &e) || e.heldMiB() != 1025 {
		t.Errorf("beside the one that serves: %v, want a refusal that names more than the limit", err)
	}
}

// covers D440 — a version's place in its leaf is its own, whatever its
// socket is called: of two with one name, the older one's end leaves the newer
// one its room and its limit.
func TestLeafRoomTwoOfOneName(t *testing.T) {
	g := newRoomRig(t, 1024)
	a := &instance{gen: 1, leaf: ckX, sock: "g1.sock"}
	b := &instance{gen: 1, leaf: ckX, sock: "g1.sock"}
	a.seat = g.r.joinLeaf("apps/x", "main", ckX, a.sock, fakePid+1)
	b.seat = g.r.joinLeaf("apps/x", "main", ckX, b.sock, fakePid+2)
	g.cg.exit(ckX, fakePid+1)
	g.r.noteExit(g.c, "main", a, &g.log)
	g.wrote("the older one gone", "join 1024", "join 2048", "set 1024")
	g.limit(2048)
	g.r.ApplyLimits("apps/x", false)
	g.wrote("raised", "set 2048")
	g.cg.exit(ckX, fakePid+2)
	g.r.noteExit(g.c, "main", b, &g.log)
	g.wrote("both gone", "remove")
}

// covers D440 D306 — a soft ceiling follows the same rule as the hard one,
// where every version has one; none otherwise, and none for a VM.
func TestSumRoomSoftCeiling(t *testing.T) {
	v := func(mem, high int64, vm bool) *leafVersion { return &leafVersion{mem: mem, high: high, vm: vm} }
	for _, c := range []struct {
		name      string
		vs        []*leafVersion
		mem, high int64
	}{
		{"one", []*leafVersion{v(8, 7, false)}, 8, 7},
		{"two", []*leafVersion{v(8, 7, false), v(4, 3, false)}, 12, 10},
		{"one of two has none", []*leafVersion{v(8, 7, false), v(4, 0, false)}, 12, 0},
		{"four: the three largest", []*leafVersion{v(1, 1, false), v(8, 7, false), v(4, 3, false), v(2, 2, false)}, 14, 12},
		{"no limit on one", []*leafVersion{v(8, 7, false), v(0, 0, false)}, 0, 0},
		{"a VM", []*leafVersion{v(8, -1, true)}, 16, 0},
		{"nobody", nil, 0, 0},
	} {
		if got := sumRoom(c.vs); got.MemMax != c.mem || got.MemHigh != c.high {
			t.Errorf("%s: %d/%d, want %d/%d", c.name, got.MemMax, got.MemHigh, c.mem, c.high)
		}
	}
}
