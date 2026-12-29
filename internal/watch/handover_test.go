package watch

import (
	"context"
	"os"
	"path/filepath"
	"slices"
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
	go func() { done <- w.HandOver(context.Background()) }()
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
	if err := w.HandOver(context.Background()); err != nil { // nothing to hand over
		t.Fatal(err)
	}
	// a consumer that doesn't answer keeps the caller for as long as it allows
	if err := os.WriteFile(filepath.Join(root, "c.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := w.HandOver(ctx); err != context.DeadlineExceeded {
		t.Fatalf("with a stuck consumer: %v", err)
	}
	<-got
}
