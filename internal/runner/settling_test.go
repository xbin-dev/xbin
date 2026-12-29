package runner

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
)

// covers D441 — a tile whose save asks for a build says so from the save on:
// before the build has begun, while it runs, and no longer once it has ended,
// well or not.
func TestSettling(t *testing.T) {
	c := &registry.Component{Path: "apps/x", Manifest: registry.Manifest{Runtime: "go"}}
	r, f, _ := newSeamRunner(t, c)
	over := func(what string) {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); r.Settling("apps/x", "main"); time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("still settling: %s", what)
			}
		}
	}
	if r.Settling("apps/x", "main") {
		t.Fatal("a tile that never ran settles")
	}
	if _, err := r.Ensure(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	over("its first build")
	// the rebuild waits before it takes its build: only what the save asked for says it
	var asks atomic.Int32
	began, gate := make(chan struct{}), make(chan struct{})
	r.ShouldRun = func(string) bool { // asked by the save, then by its rebuild
		if asks.Add(1) == 2 {
			close(began)
			<-gate
		}
		return true
	}
	r.Changed(c)
	<-began
	if !r.Settling("apps/x", "main") {
		t.Fatal("a rebuild a save asked for isn't said")
	}
	close(gate)
	over("the rebuild")
	f.holdNextBuild()
	r.Changed(c)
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
	if !r.Settling("apps/x", "main") {
		t.Fatal("a build under way isn't said")
	}
	f.releaseBuild()
	over("the build")
}
