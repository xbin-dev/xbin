//go:build linux

package deps

import (
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/internal/registry"
)

// covers F6 (review of the sweep fixes) — the deps/ Reconcile makes links in
// is the one in the directory it looked at: a parent tile's writer flipping
// the nested tile's directory with another directory of theirs
// (RENAME_EXCHANGE, while Reconcile runs, again and again) never gets a
// deps/ made in one and the link in the other.
func TestReconcileLinksInTheDirectoryItLookedAt(t *testing.T) {
	root := t.TempDir()
	mk := func(p, content string) {
		t.Helper()
		full := filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mk("xbin.json", `{"schema":1}`)
	mk("lib/ui/xbin.json", `{}`)
	mk("apps/w/xbin.json", `{}`)
	mk("apps/w/n/xbin.json", `{"deps":["lib/ui"]}`)
	mk("apps/w/decoy/deps/.keep", "")
	reg, err := registry.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	n, err := os.OpenRoot(filepath.Join(root, "apps", "w", "n"))
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	decoy, err := os.OpenRoot(filepath.Join(root, "apps", "w", "decoy"))
	if err != nil {
		t.Fatal(err)
	}
	defer decoy.Close()
	var stop atomic.Bool
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		a, b := filepath.Join(root, "apps", "w", "n"), filepath.Join(root, "apps", "w", "decoy")
		for !stop.Load() {
			_ = unix.Renameat2(unix.AT_FDCWD, a, unix.AT_FDCWD, b, unix.RENAME_EXCHANGE)
		}
	}()
	defer func() { stop.Store(true); wg.Wait() }()
	for i := 0; i < 2000; i++ {
		_ = n.RemoveAll("deps")
		_ = decoy.Remove("deps/ui")
		Reconcile(reg)
		_, made := n.Lstat("deps")
		_, linked := n.Lstat("deps/ui")
		_, elsewhere := decoy.Lstat("deps/ui")
		if made == nil && linked != nil && elsewhere == nil {
			t.Fatalf("attempt %d: deps/ was made in the tile's directory and its link in another", i)
		}
	}
}
