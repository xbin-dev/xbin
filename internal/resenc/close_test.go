package resenc

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// After Close (xbind stopping) nothing mounts a view again: a late use is
// refused, and makes nothing on disk. (A delivery in flight at shutdown reached
// a tile through the proxy and mounted its volumes after Close, and that
// gocryptfs outlived xbind.) A seal (UnmountAll) is not a close:
// views are mounted again after it.
func TestNothingMountsAfterClose(t *testing.T) {
	root := t.TempDir()
	m := New(root, "/nonexistent/gocryptfs", func(string) ([]byte, error) { return make([]byte, 32), nil })
	m.UnmountAll()
	if _, err := had(m, "apps~x", "db"); errors.Is(err, ErrClosed) {
		t.Fatal("a seal refused mounts as a close does")
	}
	m.Close()
	if _, err := had(m, "apps~x", "db"); !errors.Is(err, ErrClosed) {
		t.Fatalf("a use after Close: %v", err)
	}
	for _, d := range []string{m.CipherDir("apps~y", "db"), m.MountDir("apps~y", "db")} {
		if _, err := os.Lstat(d); err == nil {
			t.Fatalf("%s was made", d)
		}
	}
	if _, err := had(m, "apps~y", "db"); !errors.Is(err, ErrClosed) {
		t.Fatalf("another one: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(root, ".xbin", "resenc", "apps~y")); err == nil {
		t.Fatal("a mount point was made after Close")
	}
}
