package watch

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Sync returns only once every change made before it was taken in: the
// files written just before it are in the pending batch when it returns
// (the debounce, an hour, has not handed them over), and Activity says so.
// Its marker never reaches a batch, and is gone afterwards.
func TestSyncTakesInWhatCameBefore(t *testing.T) {
	root := t.TempDir()
	w, err := New(root, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if busy, _ := w.Activity(); busy {
		t.Fatal("a new watcher is busy")
	}
	_, seq0 := w.Activity()
	for i := range 50 {
		if err := os.WriteFile(filepath.Join(root, "f"+strings.Repeat("x", i%7)+".txt"), []byte("1"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	w.mu.Lock()
	n := len(w.pending)
	_, marker := w.pending[syncPrefix+"1.tmp"]
	w.mu.Unlock()
	if n != 7 || marker {
		t.Fatalf("pending after Sync: %d paths (marker %v), want the 7 files", n, marker)
	}
	busy, seq1 := w.Activity()
	if !busy || seq1 == seq0 {
		t.Fatalf("Activity after changes: busy %v, seq %d → %d", busy, seq0, seq1)
	}
	if ents, _ := filepath.Glob(filepath.Join(root, syncPrefix+"*")); len(ents) != 0 {
		t.Errorf("markers left: %v", ents)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := w.Sync(ctx); err != context.Canceled {
		t.Errorf("Sync with a done context: %v", err)
	}
	w.Close()
	if err := w.Sync(context.Background()); err != ErrClosed {
		t.Errorf("Sync after Close: %v", err)
	}
}

// A batch is busy until its consumer says Handled; each step moves the
// count. Hold keeps a batch whose debounce ran out until it is let go.
func TestActivityAndHold(t *testing.T) {
	root := t.TempDir()
	w, err := New(root, 20*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	letGo := w.Hold()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := w.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	ranOut := func() bool { w.mu.Lock(); defer w.mu.Unlock(); return w.heldFlush }
	for deadline := time.Now().Add(10 * time.Second); !ranOut(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the debounce never ran out")
		}
	}
	select { // the debounce ran out: a batch it handed over would be here
	case ev := <-w.C:
		t.Fatalf("a batch while held: %v", ev.Paths)
	default:
	}
	if busy, _ := w.Activity(); !busy {
		t.Fatal("not busy with a batch kept back")
	}
	letGo()
	letGo() // once
	var ev Event
	select {
	case ev = <-w.C:
	case <-time.After(10 * time.Second):
		t.Fatal("no batch once let go")
	}
	if len(ev.Paths) != 1 || ev.Paths[0] != "a.txt" {
		t.Fatalf("batch %v", ev.Paths)
	}
	busy, seq := w.Activity()
	if !busy {
		t.Fatal("a batch its consumer has not handled is not busy")
	}
	w.Handled()
	busy, seq2 := w.Activity()
	if busy || seq2 == seq {
		t.Fatalf("after Handled: busy %v, seq %d → %d", busy, seq, seq2)
	}
}

// A batch says when each of its paths last changed (At), and Last is the
// latest of them: a save taken in before another stays earlier in the same
// batch — what a tile's own time is read from (LastOf).
func TestBatchTimesPerPath(t *testing.T) {
	root := t.TempDir()
	w, err := New(root, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	letGo := w.Hold() // one batch for both
	write := func(name string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte("1"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := w.Sync(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	write("a.txt")
	between := time.Now()
	write("b.txt")
	letGo()
	var ev Event
	select {
	case ev = <-w.C:
	case <-time.After(10 * time.Second):
		t.Fatal("no batch")
	}
	if len(ev.Paths) != 2 {
		t.Fatalf("one batch for both: %v", ev.Paths)
	}
	a, b := ev.At["a.txt"], ev.At["b.txt"]
	if a.IsZero() || a.After(between) || b.Before(between) || !a.Before(b) || !ev.Last.Equal(b) {
		t.Fatalf("a %v, b %v, between %v, Last %v", a, b, between, ev.Last)
	}
	if got := ev.LastOf("a.txt"); !got.Equal(a) {
		t.Errorf("LastOf(a) %v, want %v", got, a)
	}
	if got := ev.LastOf("a.txt", "b.txt"); !got.Equal(b) {
		t.Errorf("LastOf(a, b) %v, want %v", got, b)
	}
	if got := (Event{Paths: []string{"x"}, Last: b}).LastOf("x"); !got.Equal(b) {
		t.Errorf("a batch without At: %v", got)
	}
}
