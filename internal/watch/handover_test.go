package watch

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// HandOver hands over what was saved before it, whatever is left of the
// debounce (an hour here), and returns once the consumer handled it.
func TestHandOver(t *testing.T) {
	root := t.TempDir()
	w, err := New(root, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	got := make(chan []string)
	go func() {
		for ev := range w.C {
			got <- slices.Sorted(slices.Values(ev.Paths))
			w.Handled()
		}
	}()
	for _, n := range []string{"b.txt", "a.txt"} {
		if err := os.WriteFile(filepath.Join(root, n), []byte("1"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	done := make(chan error, 1)
	go func() { done <- w.HandOver(context.Background(), nil) }()
	select {
	case <-done:
		t.Fatal("HandOver returned before the batch was handled")
	case paths := <-got:
		if !slices.Equal(paths, []string{"a.txt", "b.txt"}) {
			t.Fatalf("handed over %q", paths)
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := w.HandOver(context.Background(), nil); err != nil { // nothing to hand over
		t.Fatal(err)
	}
	// a consumer that doesn't answer keeps the caller for as long as it allows
	if err := os.WriteFile(filepath.Join(root, "c.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := w.HandOver(ctx, nil); err != context.DeadlineExceeded {
		t.Fatalf("with a stuck consumer: %v", err)
	}
	<-got
}

// Only what is asked for is handed over; the rest of what was saved keeps
// its debounce, and comes as one batch with what is saved after it.
func TestHandOverOfAFew(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"a", "z"} {
		if err := os.Mkdir(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	w, err := New(root, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	got := make(chan Event, 4)
	go func() {
		for ev := range w.C {
			got <- ev
			w.Handled()
		}
	}()
	save := func(rel string) {
		if err := os.WriteFile(filepath.Join(root, rel), []byte("1"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ofA := func(p string) bool { return strings.HasPrefix(p, "a/") }
	save("a/1.txt")
	save("z/1.txt")
	if err := w.HandOver(context.Background(), ofA); err != nil {
		t.Fatal(err)
	}
	if ev := <-got; !slices.Equal(ev.Paths, []string{"a/1.txt"}) || !ev.Last.Equal(ev.At["a/1.txt"]) || len(ev.At) != 1 {
		t.Fatalf("handed over %+v", ev)
	}
	w.mu.Lock()
	waits, timed := len(w.pending), w.timer != nil
	w.mu.Unlock()
	if waits != 1 || !timed {
		t.Fatalf("the other save: %d wait, its debounce runs: %v", waits, timed)
	}
	if err := w.HandOver(context.Background(), ofA); err != nil { // nothing of it is left
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("handed over %+v", <-got)
	}
	save("z/2.txt")
	if err := w.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	w.flush() // the debounce runs out
	if ev := <-got; !slices.Equal(slices.Sorted(slices.Values(ev.Paths)), []string{"z/1.txt", "z/2.txt"}) || !ev.Last.Equal(ev.At["z/2.txt"]) {
		t.Fatalf("the rest came as %+v", ev)
	}
}
