//go:build linux

package resenc

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// stopFDManager is testManager on a gocryptfs that has -xbin-stop-fd
// (hack/gocryptfs-patches/0003): $XBIN_GOCRYPTFS, else the repo's
// bin/gocryptfs. It skips without one.
func stopFDManager(t *testing.T) (*Manager, string) {
	t.Helper()
	bin := os.Getenv("XBIN_GOCRYPTFS")
	if bin == "" {
		bin, _ = filepath.Abs(filepath.Join("..", "..", "bin", "gocryptfs"))
	}
	if !fileExists(bin) {
		t.Skip("no gocryptfs ($XBIN_GOCRYPTFS, or bin/gocryptfs: make build) — skipping FUSE test")
	}
	if !fileExists("/dev/fuse") {
		t.Skip("/dev/fuse absent — skipping FUSE test")
	}
	root := t.TempDir()
	m := New(root, bin, func(label string) ([]byte, error) {
		h := sha256.Sum256([]byte("testkey/" + label))
		return h[:], nil
	})
	if !m.supportsStopFD() {
		t.Skipf("%s lacks -xbin-stop-fd (hack/gocryptfs-patches/0003) — skipping", bin)
	}
	return m, root
}

// covers D274 — a view outlives the stop signal a service manager sends
// every process of xbind's unit at once, while a file of it is open in
// xbind's own mount namespace (a backup reading it): a sandbox's bind of
// the view, which a backend saving on its own stop signal writes through,
// still takes the write 300 ms later. A stock gocryptfs unmounted the view
// on the signal — lazily, the open file refusing a plain unmount — and
// exited: the write failed with ENOTCONN. Its gocryptfs ignores SIGTERM,
// and the view ends when xbind unmounts it.
func TestViewOutlivesTheStopSignal(t *testing.T) {
	m, root := stopFDManager(t)
	t.Cleanup(m.Close)
	mnt, cipher, pid := pinnedView(t, m)
	bind := filepath.Join(root, "sandbox-data")
	if err := os.Mkdir(bind, 0o700); err != nil {
		t.Fatal(err)
	}
	ask := sandboxNS(t, `mount --bind "$1" "$2" && echo ready && while read -r f; do if echo saved >> "$2/$f"; then echo ok; else echo failed; fi; done`, mnt, bind)
	held, err := os.Open(filepath.Join(mnt, "hello"))
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if !(daemon{pid: pid}).ignores(syscall.SIGTERM) {
		t.Errorf("the view's gocryptfs (pid %d) does not ignore SIGTERM", pid)
	}
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond) // a stock gocryptfs's unmount, lazy unmount and exit take ~200 ms
	if got := ask("saved-at-the-stop"); got != "ok" {
		t.Fatalf("the sandbox's write into the view after the stop signal: %s", got)
	}
	if !m.Mounted(pinnedKey, "db") {
		t.Error("the view was unmounted by the stop signal")
	}
	if pids := gocryptfsOn(t, cipher); len(pids) != 1 || pids[0] != pid {
		t.Errorf("after the stop signal %v serve the view, want %d", pids, pid)
	}
}

// covers D274 — what ends a view whose gocryptfs ignores the stop signal
// when xbind cannot: xbind gone. Its -xbin-stop-fd is the read end of a
// pipe whose write end xbind holds for its whole life; the write end's
// close (as xbind's death closes it) unmounts the view and ends the
// gocryptfs, as SIGTERM ended a stock one.
func TestViewEndsWithItsStarter(t *testing.T) {
	m, root := stopFDManager(t)
	cipher, mnt := filepath.Join(root, "cipher"), filepath.Join(root, "mnt")
	for _, d := range []string{cipher, mnt} {
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.run("pw", "-init", "-q", "-passfile", "/dev/stdin", "-scryptn", "10", cipher); err != nil {
		t.Fatal(err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	err = m.runWith("pw", []*os.File{r}, "-q", "-passfile", "/dev/stdin", "-xbin-stop-fd", "3", cipher, mnt)
	r.Close()
	if err != nil {
		t.Skipf("gocryptfs mount failed (no FUSE perms here?): %v", err)
	}
	t.Cleanup(func() {
		if isMounted(mnt) {
			_ = fusermountU(mnt, true)
		}
	})
	if err := os.WriteFile(filepath.Join(mnt, "f"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	pids := gocryptfsOn(t, cipher)
	if len(pids) != 1 {
		t.Fatalf("one mount runs %d gocryptfs: %v", len(pids), pids)
	}
	fd := pidfd(t, pids[0])
	_ = syscall.Kill(pids[0], syscall.SIGTERM) // ignored
	if exited(fd, 300*time.Millisecond) || !isMounted(mnt) {
		t.Fatal("the stop signal ended the view")
	}
	w.Close() // its starter gone
	if !exited(fd, 10*time.Second) {
		t.Fatalf("the gocryptfs (pid %d) still runs 10 s after the stop pipe closed", pids[0])
	}
	if isMounted(mnt) {
		t.Error("the view is still mounted after its gocryptfs exited")
	}
}
