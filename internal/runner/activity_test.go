package runner

import (
	"context"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
)

// Activity is busy while a build runs and while a rebuild a save asked for
// has not ended — from the Changed that started it, before its build has
// begun — and its count moves with each; idle again once it is done
// (internal/boot's settle).
func TestActivity(t *testing.T) {
	c := &registry.Component{Path: "apps/x", Manifest: registry.Manifest{Runtime: "go"}}
	r, f, _ := newSeamRunner(t, c)
	idle := func(what string) uint64 {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
			busy, seq := r.Activity()
			if !busy {
				return seq
			}
			if time.Now().After(deadline) {
				t.Fatalf("still busy: %s", what)
			}
		}
	}
	seq0 := idle("a new runner")
	if _, err := r.Ensure(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	seq1 := idle("the first build")
	if seq1 == seq0 {
		t.Fatal("a build moved no count")
	}
	// a save: its rebuild, parked mid-build
	f.holdNextBuild()
	r.Changed(c)
	if busy, _ := r.Activity(); !busy {
		t.Fatal("a rebuild a save asked for is not busy")
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		f.mu.Lock()
		parked := f.parked
		f.mu.Unlock()
		if parked != "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the rebuild never began")
		}
	}
	if busy, _ := r.Activity(); !busy {
		t.Fatal("a build under way is not busy")
	}
	f.releaseBuild()
	if seq2 := idle("the rebuild"); seq2 == seq1 {
		t.Error("the rebuild moved no count")
	}
}
