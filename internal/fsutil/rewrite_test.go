//go:build linux

package fsutil

import (
	"os"
	"path/filepath"
	"testing"
)

// RewriteFileInPlace writes only over what it is told the file holds, in the
// file itself, and waits for a program that is in the middle of writing it.
func TestRewriteFileInPlace(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f")
	put := func(text string) {
		t.Helper()
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rewrite := func(was, data string, wantChanged bool, want string) {
		t.Helper()
		changed, err := RewriteFileInPlace(p, []byte(was), []byte(data), 0o644)
		if err != nil || changed != wantChanged {
			t.Errorf("changed %v, %v; want changed %v", changed, err, wantChanged)
		}
		if b, _ := os.ReadFile(p); string(b) != want {
			t.Errorf("the file holds %q, want %q", b, want)
		}
	}
	rewrite("a", "b", true, "")
	put("a longer text")
	before, _ := os.Stat(p)
	rewrite("a longer tale", "b", true, "a longer text")
	rewrite("a longer text", "short", false, "short")
	if now, _ := os.Stat(p); !os.SameFile(before, now) {
		t.Error("it is another file now")
	}

	// a program has it open, and writes in it only then
	f, err := os.OpenFile(p, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	waits := 0
	rewriteWait = func() {
		if waits++; waits == 2 {
			_, _ = f.WriteString("theirs")
			_ = f.Close()
		}
	}
	t.Cleanup(func() { rewriteWait = nil })
	rewrite("short", "ours", true, "theirs")
	if waits != 2 {
		t.Errorf("it waited %d times, want 2", waits)
	}
	// one that keeps it open and doesn't write isn't waited for long, one that
	// reads it not at all
	for _, how := range []struct{ flag, waits int }{{os.O_WRONLY, rewriteWaits}, {os.O_RDONLY, 0}} {
		put("theirs")
		if f, err = os.OpenFile(p, how.flag, 0); err != nil {
			t.Fatal(err)
		}
		waits = 10
		rewrite("theirs", "ours", false, "ours")
		if waits -= 10; waits != how.waits {
			t.Errorf("it waited %d times, want %d", waits, how.waits)
		}
		f.Close()
	}
}
