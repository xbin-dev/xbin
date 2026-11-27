package storeowner

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestUse(t *testing.T) {
	dir := t.TempDir()
	rec := filepath.Join(dir, "layer", "owner")
	// no store, no record: nothing to check; record=true writes one
	if err := Use(rec, "apps/a/x", false, false); err != nil {
		t.Fatal(err)
	}
	if _, present, _ := Read(rec); present {
		t.Fatal("a read-only use recorded")
	}
	if err := Use(rec, "apps/a/x", false, true); err != nil {
		t.Fatal(err)
	}
	if err := Use(rec, "apps/a/x", true, true); err != nil {
		t.Fatal(err)
	}
	if err := Use(rec, "apps/b/y", true, true); !errors.Is(err, ErrOther) {
		t.Fatalf("another path: %v", err)
	}
	// a store from before records: the first user adopts it
	legacy := filepath.Join(dir, "old", "owner")
	if err := os.MkdirAll(filepath.Dir(legacy), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Use(legacy, "apps/a/\xff", true, false); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := Read(legacy); got != "apps/a/\xff" {
		t.Fatalf("adopted by %q", got)
	}
	if err := Use(legacy, "apps/b", true, false); !errors.Is(err, ErrOther) {
		t.Fatal("a second path used an adopted store")
	}
	// two racing users of a new store: one wins, the other is refused
	for i := range 50 {
		rec := filepath.Join(dir, "race", string(rune('a'+i%26))+string(rune('a'+i/26)), "owner")
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for j, who := range []string{"apps/p", "apps/q"} {
			wg.Add(1)
			go func() { defer wg.Done(); errs[j] = Use(rec, who, false, true) }()
		}
		wg.Wait()
		if (errs[0] == nil) == (errs[1] == nil) {
			t.Fatalf("race %d: %v %v", i, errs[0], errs[1])
		}
	}
}
