package runner

import (
	"fmt"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
)

// warmAll asks for parts and waits until every start asked for ended, one
// way or the other.
func (w *partWorld) warmAll(parts ...string) {
	w.t.Helper()
	for _, p := range parts {
		w.r.WarmPartition(w.c, p)
	}
	waitFor(w.t, "the warm starts", func() bool {
		w.r.warm.mu.Lock()
		defer w.r.warm.mu.Unlock()
		return len(w.r.warm.set) == 0
	})
}

func (w *partWorld) runningOf(parts ...string) (n int) {
	for _, p := range parts {
		if w.running(p) {
			n++
		}
	}
	return n
}

// TestWarmPartition: a person's instance started ahead serves their first
// request as it is, counts as nobody's use, and stops when they don't come.
func TestWarmPartition(t *testing.T) {
	w := newPartWorld(t, userOnly, registry.Manifest{})
	w.warmAll("user:alice", "user:alice")
	if !w.running("user:alice") {
		t.Fatal("alice's instance was not started")
	}
	if got := w.ensure("user:alice"); got != "g1" {
		t.Fatalf("her first request: %s, want the one started ahead (g1)", got)
	}

	// one that runs is left alone: asking again is no use of it
	w.f.advance(9 * time.Minute)
	w.warmAll("user:alice")
	w.f.advance(2 * time.Minute)
	w.r.reapOnce()
	w.settleParts()
	if w.running("user:alice") {
		t.Error("asking ahead for an instance that runs kept it past its idle time")
	}
	// …and one that was stopped for being idle starts again
	w.warmAll("user:alice")
	if !w.running("user:alice") {
		t.Error("after the idle stop: not started ahead")
	}

	// who may not have one gets none, and no state of one either
	w.mu.Lock()
	w.denied["user:mallory"] = true
	w.mu.Unlock()
	w.warmAll("user:mallory", "global", "user:")
	if w.state("user:mallory") != nil || w.running("user:mallory") {
		t.Error("an instance was started ahead for a person who may not run it")
	}
}

// TestWarmPartitionTakesNoOnesPlace: starts ahead stop at half of what the
// caps allow, whoever asks and however many, and evict nobody — while a
// person's own request still gets a place, theirs if need be.
func TestWarmPartitionTakesNoOnesPlace(t *testing.T) {
	w := newPartWorld(t, userOnly, registry.Manifest{})
	w.r.PartitionCapsFor = func(string) (int, int) { return 4, 128 }
	w.ensure("user:old") // idle since, the first to go when a place is needed
	w.f.advance(5 * time.Minute)

	var crowd []string
	for i := range 50 {
		crowd = append(crowd, fmt.Sprintf("user:p%d", i))
	}
	w.warmAll(crowd...)
	if n := w.runningOf(crowd...); n != 1 {
		t.Errorf("%d started ahead beside one that runs, want 1 (half of a cap of 4)", n)
	}
	if !w.running("user:old") {
		t.Error("a start ahead evicted somebody's instance")
	}
	if hits := w.r.PartitionCapHits(); len(hits) != 0 {
		t.Errorf("starts ahead count as the caps met: %v", hits)
	}
	for _, p := range []string{"user:a", "user:b", "user:c"} {
		if got := w.ensure(p); got == "" || got[0] != 'g' {
			t.Errorf("%s's own request: %s", p, got)
		}
	}

	// the workspace's cap counts as the tile's does
	w = newPartWorld(t, userOnly, registry.Manifest{})
	w.r.PartitionCapsFor = func(string) (int, int) { return 32, 2 }
	w.warmAll(crowd...)
	if n := w.runningOf(crowd...); n != 1 {
		t.Errorf("%d started ahead, want 1 (half of a workspace's 2)", n)
	}
}
