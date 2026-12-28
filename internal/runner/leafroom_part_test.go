package runner

import (
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/cgroup"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/sbx"
)

// covers D440 PD-26 — a person stops their partition while its instance still
// answers, and their page asks for it again: two versions live in the leaf
// until the old one is gone, then the limit is the tile's own, a raise
// reaches the one that serves, and its next version has its room. The two
// never share a number, so the old one's end takes from the new one neither
// its socket, nor its row in Runtime, nor its VM's reservation.
func TestLeafRoomPartitionAskedForAgain(t *testing.T) {
	w := newPartWorld(t, registry.PartitionSpec{User: true}, registry.Manifest{})
	cg := newFakeCgroup(tileCaps)
	limit := int64(1024 * mib)
	w.r.cgOps, w.r.Sandboxes = cg, sbx.New()
	w.r.LimitsFor = func(tile, dep string) cgroup.Limits { return cgroup.Limits{MemMax: limit, PidsMax: 512} }
	type started struct {
		inst   *instance
		pid    int
		unlist func()
	}
	var gens []*started
	w.r.engine.start = func(c *registry.Component, bin string, gen int) (*instance, error) {
		inst, err := w.f.start(c, bin, gen)
		inst.leaf = w.r.leafOf(c, "main")
		s := &started{inst: inst, pid: fakePid + len(gens)}
		s.unlist = w.r.sbxAddLeaf(c, gen, inst.sock, s.pid, inst.leaf)
		inst.seat = w.r.joinLeaf(c.Path, "main", inst.leaf, inst.sock, s.pid)
		gens = append(gens, s)
		return inst, err
	}
	hold := make(chan struct{})
	w.r.engine.stop = func(inst *instance, d time.Duration) {
		<-hold
		for _, s := range gens {
			if s.inst == inst {
				cg.exit(inst.leaf, s.pid)
				s.unlist()
				w.r.noteExit(w.c, "main", inst, io.Discard)
			}
		}
		w.f.stop(inst, d)
	}
	leaf := partitionLeaf("apps/x", "main", fakePkey("user:alice"))
	wrote := func(what string, want ...string) {
		t.Helper()
		var got []string
		waitUntil(t, what, func() bool {
			got = append(got, leafWrites(t, cg.takeLog(), leaf)...)
			return len(got) >= len(want)
		})
		if !slices.Equal(got, want) {
			t.Errorf("%s: the leaf was asked for %q, want %q", what, got, want)
		}
	}
	listed := func() string {
		var ids []string
		for _, e := range w.r.Sandboxes.List(sbx.Filter{}) {
			ids = append(ids, e.ID[strings.LastIndexByte(e.ID, ':')+1:])
		}
		slices.Sort(ids)
		return strings.Join(ids, " ")
	}

	if a := w.ensure("user:alice"); a != "g1" {
		t.Fatalf("alice's first request: %s", a)
	}
	stopped := make(chan struct{})
	go func() { w.r.StopPartition("apps/x", "main", "user:alice"); close(stopped) }()
	waitUntil(t, "the stop under way", func() bool { return w.state("user:alice") == nil })
	if a := w.ensure("user:alice"); a != "g2" {
		t.Errorf("alice's next request while g1 ends: %s, want g2", a)
	}
	if l := listed(); gens[0].inst.sock == gens[1].inst.sock || l != "g1 g2" {
		t.Errorf("both live: at %q and %q, listed as %q", gens[0].inst.sock, gens[1].inst.sock, l)
	}
	close(hold)
	<-stopped
	wrote("asked for again, the old one gone", "join 1024", "join 2048", "set 1024")
	if l := listed(); l != "g2" {
		t.Errorf("the old one gone: %q listed", l)
	}
	limit = 4096 * mib
	w.r.ApplyLimits("apps/x", false)
	wrote("raised", "set 4096")
	if u, _ := cg.Usage(leaf); w.r.ownMem(leaf, gens[1].inst.seat, 0, u.MemMax) != limit {
		t.Error("the limit people are told isn't the raised one")
	}
	w.r.Changed(w.c)
	wrote("the next save", "join 8192", "set 4096")
}
