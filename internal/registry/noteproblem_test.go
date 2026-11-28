package registry

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// covers F1 (review of the 2026-11-27 sweep fixes) — a note on a tile's
// manifest error (NoteProblem: deps.Reconcile's, which a tile's writer can
// cause on every scan) never writes into a map a scan published: a
// partition-change subscriber's notify reads the published map without the
// registry's lock, and Rescans run beside the notes (the watcher's loop,
// broker handlers). Run with -race: it was a fatal concurrent map
// iteration and map write within a fraction of a second.
func TestNoteProblemNeverWritesAPublishedMap(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 300; i++ {
		p := filepath.Join(root, "apps", fmt.Sprintf("t%03d", i))
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "xbin.json"), []byte(`{"deps":["apps/t000"]}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	reg, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	reg.OnPartitionChange(func(*Component, PartitionMode, PartitionMode) {})
	var stop atomic.Bool
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for !stop.Load() {
			_ = reg.Rescan()
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; !stop.Load(); i++ {
			reg.NoteProblem(fmt.Sprintf("apps/t%03d", i%300), fmt.Sprintf("deps: problem %d", i%997))
		}
	}()
	time.Sleep(2 * time.Second)
	stop.Store(true)
	wg.Wait()
	// a note lands on the component it names, once, and a reader holding
	// the component from before never sees it change
	before, _ := reg.Component("apps/t003")
	was := before.ManifestErr
	reg.NoteProblem("apps/t003", "deps: the note")
	reg.NoteProblem("apps/t003", "deps: the note")
	after, _ := reg.Component("apps/t003")
	if before.ManifestErr != was || after.ManifestErr != joinErr(was, "deps: the note") {
		t.Fatalf("before %q (was %q), after %q", before.ManifestErr, was, after.ManifestErr)
	}
}

func joinErr(a, b string) string {
	if a == "" {
		return b
	}
	return a + "; " + b
}
