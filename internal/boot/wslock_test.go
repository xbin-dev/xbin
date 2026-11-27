//go:build unix

package boot

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// Review L6: a second xbind on a workspace another holds stops at boot.
func TestWorkspaceLockedByAnotherXbind(t *testing.T) {
	ws := t.TempDir()
	p := filepath.Join(ws, ".xbin", "xbind.lock")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	other, err := os.OpenFile(p, os.O_RDWR|os.O_CREATE, 0o600) // as another process holds it
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if err := syscall.Flock(int(other.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	if err := lockWorkspace(ws); err == nil || !strings.Contains(err.Error(), "another xbind is serving") {
		t.Fatalf("a held workspace: %v", err)
	}
	other.Close() // the other one ends
	if err := lockWorkspace(ws); err != nil {
		t.Fatal(err)
	}
	if err := lockWorkspace(ws); err != nil { // this process again: fine
		t.Fatal(err)
	}
}
