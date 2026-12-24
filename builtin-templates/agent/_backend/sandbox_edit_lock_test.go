package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// Eight edits of one file at once, as a step of a model's has them (a real
// one had two of four refused): each is made.
func TestEditsOfOneFileAtOnce(t *testing.T) { forSides(t, testEditsOfOneFileAtOnce) }

func testEditsOfOneFileAtOnce(t *testing.T, side string) {
	ag := newTestAgent(t, newTestDB(t))
	r, cfg, box := sideRun(t, ag, side, "edits", "none")
	const n = 8
	var was, want strings.Builder
	for i := 0; i < n; i++ {
		fmt.Fprintf(&was, "place %d: old\n", i)
		fmt.Fprintf(&want, "place %d: new\n", i)
	}
	for round := 0; round < 5; round++ {
		put(t, box, "app.js", was.String())
		var wg sync.WaitGroup
		errs, start := make([]error, n), make(chan struct{})
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_, errs[i] = tool(t, ag, r, cfg, fmt.Sprint("e", round, i), "edit", map[string]any{"path": "app.js", "old_string": fmt.Sprintf("place %d: old", i), "new_string": fmt.Sprintf("place %d: new", i)})
			}()
		}
		close(start)
		wg.Wait()
		for i, err := range errs {
			if err != nil {
				t.Errorf("round %d, edit %d: %v", round, i, err)
			}
		}
		if got, _ := os.ReadFile(filepath.Join(box.Workdir, "app.js")); string(got) != want.String() {
			t.Fatalf("round %d: %s", round, got)
		}
	}
}

func TestPathLocks(t *testing.T) {
	var l pathLocks
	free, err := l.lock(context.Background(), "a")
	if err != nil {
		t.Fatal(err)
	}
	other, err := l.lock(context.Background(), "b") // another file's waits for nothing
	if err != nil {
		t.Fatal(err)
	}
	other()
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := l.lock(gone, "a"); err == nil {
		t.Fatal("a wait outlived its call")
	}
	free()
	again, err := l.lock(context.Background(), "a")
	if err != nil || len(l.held) != 1 {
		t.Fatalf("%v, %d held", err, len(l.held))
	}
	again()
	if len(l.held) != 0 {
		t.Fatalf("%d left", len(l.held))
	}
}
