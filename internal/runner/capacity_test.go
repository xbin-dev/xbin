package runner

import (
	"testing"

	"github.com/xbin-dev/xbin/internal/registry"
)

// The server's figures: every person's instance that runs is counted, the
// tile's global one isn't. The memory is all of theirs.
func TestCapacityOfTheRunner(t *testing.T) {
	w := newPartWorld(t, userGlobal, registry.Manifest{})
	check := func(when string, people int) {
		t.Helper()
		if n := w.r.PeopleRunning(); n != people {
			t.Errorf("%s: %d people's instances, want %d", when, n, people)
		}
	}
	w.r.room.held = func(*instance) int64 { return 3 << 20 }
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
	if n := w.r.BackendsHeld(); n != 9<<20 {
		t.Errorf("held %d MiB, want 9", n>>20)
	}
	w.f.advance(2 * partitionIdleReap)
	w.r.reapPartitions()
	w.settleParts()
	check("everybody quiet", 0)
}
