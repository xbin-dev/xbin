package runner

import (
	"testing"

	"github.com/xbin-dev/xbin/internal/cgroup"
	"github.com/xbin-dev/xbin/internal/registry"
)

// The server's figures: every person's instance that runs is counted, the
// tile's global one isn't. The memory is that of the tiles with a backend that
// runs: of a tile's own cgroup and of everything beneath its per-tile node,
// where its people's instances are.
func TestCapacityOfTheRunner(t *testing.T) {
	w := newPartWorld(t, userGlobal, registry.Manifest{})
	check := func(when string, people int) {
		t.Helper()
		if n := w.r.PeopleRunning(); n != people {
			t.Errorf("%s: %d people's instances, want %d", when, n, people)
		}
	}
	cg := newFakeCgroup(cgroup.Limits{})
	cg.usage[ckX] = cgroup.Usage{MemCurrent: 5 << 20}
	cg.usage[nodeX] = cgroup.Usage{MemCurrent: 9 << 20}
	cg.usage["t-1"] = cgroup.Usage{MemCurrent: 700 << 20} // a terminal's

	check("before any", 0)
	if n := w.r.BackendsHeld(); n != 0 {
		t.Errorf("nothing runs and holds %d bytes", n)
	}
	for _, part := range []string{"global", "user:alice", "user:bob"} {
		if got := w.ensure(part); got != "g1" {
			t.Fatalf("%s: %s", part, got)
		}
	}
	check("the global instance and two people's", 2)
	w.r.cgOps = cg
	if n := w.r.BackendsHeld(); n != 14<<20 {
		t.Errorf("held %d MiB, want 14: the tile's own leaf and its node, each once", n>>20)
	}
	w.r.cgOps = nil
	w.f.advance(2 * partitionIdleReap)
	w.r.reapPartitions()
	w.settleParts()
	check("everybody quiet", 0)
}
