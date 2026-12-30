package runner

import (
	"testing"

	"github.com/xbin-dev/xbin/internal/cgroup"
	"github.com/xbin-dev/xbin/internal/registry"
)

// The server's figures: every backend that runs is counted once, a person's
// instance among them, by a question and by the slow tick alike, and one that
// stopped no more. The memory is that of the tiles with one running: of a
// tile's own cgroup and of everything beneath its per-tile node, where its
// people's instances are.
func TestCapacityOfTheRunner(t *testing.T) {
	w := newPartWorld(t, userGlobal, registry.Manifest{})
	check := func(when string, backends, people int) {
		t.Helper()
		if b, p := w.r.Running(); b != backends || p != people {
			t.Errorf("%s: %d backends, %d of people, want %d and %d", when, b, p, backends, people)
		}
		if s := w.r.histSnapshot(); s.Backends != backends || s.People != people {
			t.Errorf("%s: the tick has %d backends, %d of people, want %d and %d", when, s.Backends, s.People, backends, people)
		}
	}
	cg := newFakeCgroup(cgroup.Limits{})
	cg.usage[ckX] = cgroup.Usage{MemCurrent: 5 << 20}
	cg.usage[nodeX] = cgroup.Usage{MemCurrent: 9 << 20}
	cg.usage["t-1"] = cgroup.Usage{MemCurrent: 700 << 20} // a terminal's

	check("before any", 0, 0)
	if n := w.r.BackendsHeld(); n != 0 {
		t.Errorf("nothing runs and holds %d bytes", n)
	}
	for _, part := range []string{"global", "user:alice", "user:bob"} {
		if got := w.ensure(part); got != "g1" {
			t.Fatalf("%s: %s", part, got)
		}
	}
	check("the global instance and two people's", 3, 2)
	w.r.cgOps = cg
	if n := w.r.BackendsHeld(); n != 14<<20 {
		t.Errorf("held %d MiB, want 14: the tile's own leaf and its node, each once", n>>20)
	}
	w.r.cgOps = nil
	w.r.Stop("apps/x")
	w.settleParts()
	b, p := w.r.Running()
	check("the tile stopped", b, p)
	if b != p || p > 2 {
		t.Errorf("the global instance is still counted: %d backends, %d of people", b, p)
	}
	w.f.advance(2 * partitionIdleReap)
	w.r.reapPartitions()
	w.settleParts()
	check("everybody quiet", 0, 0)
}
