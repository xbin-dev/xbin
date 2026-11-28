package resenc

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// After Close (xbind stopping) nothing mounts a view again: a late Ensure
// — a delivery in flight at shutdown reached a tile through the proxy and
// mounted its volumes after Close, and that gocryptfs outlived xbind — is
// refused, and makes nothing on disk. A seal (UnmountAll) is not a close:
// views are mounted again after it.
func TestNothingMountsAfterClose(t *testing.T) {
	root := t.TempDir()
	m := New(root, "/nonexistent/gocryptfs", func(string) ([]byte, error) { return make([]byte, 32), nil })
	m.UnmountAll()
	if _, err := m.Ensure("res:apps/x/db", "apps~x", "db", false); errors.Is(err, ErrClosed) {
		t.Fatal("a seal refused mounts as a close does")
	}
	m.Close()
	if _, err := m.Ensure("res:apps/x/db", "apps~x", "db", false); !errors.Is(err, ErrClosed) {
		t.Fatalf("an Ensure after Close: %v", err)
	}
	for _, d := range []string{m.CipherDir("apps~y", "db"), m.MountDir("apps~y", "db")} {
		if _, err := os.Lstat(d); err == nil {
			t.Fatalf("%s was made", d)
		}
	}
	if _, err := m.Ensure("res:apps/y/db", "apps~y", "db", false); !errors.Is(err, ErrClosed) {
		t.Fatalf("another one: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(root, ".xbin", "resenc", "apps~y")); err == nil {
		t.Fatal("a mount point was made after Close")
	}
}
