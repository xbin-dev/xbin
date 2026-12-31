//go:build linux

package resenc

import (
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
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
	if g := m.kernel.(*gocryptfs); !supportsStopFD(g) {
		t.Skipf("%s lacks -xbin-stop-fd (hack/gocryptfs-patches/0003) — skipping", bin)
	}
	return m, root
}

func supportsStopFD(g *gocryptfs) bool { g.probe(); return g.stopFD }

// ignores reports whether process pid ignores sig (its SigIgn in /proc).
func ignores(t *testing.T, pid int, sig syscall.Signal) bool {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "status"))
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(l, "SigIgn:"); ok {
			mask, err := strconv.ParseUint(strings.TrimSpace(v), 16, 64)
			return err == nil && mask&(1<<(uint(sig)-1)) != 0
		}
	}
	return false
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
	if !ignores(t, pid, syscall.SIGTERM) {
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
// close (as xbind's death closes it) unmounts the view, and the gocryptfs
// ends once the kernel lets go of the view, as SIGTERM ended a stock one.
//
// The kernel lets go when no namespace holds the view: every user+mount
// namespace made on the machine while it was mounted — any sandbox, any
// other test's — keeps a copy of its mount, which its gocryptfs serves
// until that namespace ends or the mountpoint is removed (the next boot of
// xbind does that: RecoverStale).
// On a busy machine there often is one (the exit alone, waited for 10 s,
// failed in the pre-push runs B2 and P2, and does beside namespaces being
// made), so the test makes one itself: the order is then the same on an
// idle machine and a busy one.
func TestViewEndsWithItsStarter(t *testing.T) {
	m, root := stopFDManager(t)
	cipher, mnt := filepath.Join(root, "cipher"), filepath.Join(root, "mnt")
	for _, d := range []string{cipher, mnt} {
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	g := m.kernel.(*gocryptfs)
	if _, err := g.run(time.Now().Add(mountLimit), "pw", nil, "-init", "-q", "-passfile", "/dev/stdin", "-scryptn", "10", cipher); err != nil {
		t.Fatal(err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	_, err = g.run(time.Now().Add(mountLimit), "pw", []*os.File{r}, "-q", "-passfile", "/dev/stdin", "-xbin-stop-fd", "3", cipher, mnt)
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
	if !ignores(t, pids[0], syscall.SIGTERM) {
		t.Fatalf("the view's gocryptfs (pid %d) does not ignore SIGTERM", pids[0])
	}
	_ = syscall.Kill(pids[0], syscall.SIGTERM) // ignored: the kernel drops it as it is sent
	if exited(fd, 0) || !isMounted(mnt) {
		t.Fatal("the stop signal ended the view")
	}
	// a namespace made now, as any sandbox started on the machine is: its
	// copy of the view reads f through the gocryptfs
	ask := sandboxNS(t, `echo ready; while read -r f; do cat "$1/$f" 2>/dev/null || printf gone; echo; done`, mnt)
	if got := ask("f"); got != "x" {
		t.Fatalf("the namespace's copy of the view reads %q", got)
	}
	mounts, err := os.Open("/proc/self/mountinfo") // before the change it waits for
	if err != nil {
		t.Fatal(err)
	}
	defer mounts.Close()

	w.Close() // its starter gone
	if !unmountedWithin(mounts, mnt, 10*time.Second) {
		t.Fatalf("the view is still mounted 10 s after the stop pipe closed (gocryptfs pid %d)", pids[0])
	}
	if got := ask("f"); got != "x" || exited(fd, 0) {
		t.Fatalf("after its unmount the namespace's copy reads %q: the gocryptfs left it", got)
	}
	// what frees every namespace's copy (and xbind's next boot does)
	if err := os.Remove(mnt); err != nil {
		t.Fatal(err)
	}
	if !exited(fd, 10*time.Second) {
		t.Fatalf("the gocryptfs (pid %d) still runs 10 s after the last copy of its view went", pids[0])
	}
	if got := ask("f"); got != "gone" {
		t.Errorf("the namespace's copy still reads %q after the gocryptfs exited", got)
	}
}

// unmountedWithin reports whether dir is no mount point here, waiting at
// most within for it: poll on mounts — this namespace's mountinfo, opened
// before the change — wakes at each change of the mount table, so within
// only bounds a failure.
func unmountedWithin(mounts *os.File, dir string, within time.Duration) bool {
	deadline := time.Now().Add(within)
	for isMounted(dir) {
		ms := int(time.Until(deadline) / time.Millisecond)
		if ms <= 0 {
			return false
		}
		if _, err := unix.Poll([]unix.PollFd{{Fd: int32(mounts.Fd()), Events: unix.POLLPRI}}, ms); err != nil && !errors.Is(err, unix.EINTR) {
			return false
		}
	}
	return true
}

// covers D274 — a seal (UnmountAll) while a file of a view stays open
// through it in xbind's own namespace (a backup still reading, a terminal
// in the view): the plain unmount is refused, so the view is detached,
// and its gocryptfs — which would go on serving that file, decrypted, the
// volume key in its memory, until it closed — is ended once a holder had
// the grace to let go. UnmountAll answers nil with nothing mounted,
// nothing serving the ciphertext, and the open file reading nothing more.
// It used to forget the refused view, still mounted, and say nothing.
func TestSealEndsAViewStillOpen(t *testing.T) {
	m, _ := stopFDManager(t)
	t.Cleanup(m.Close)
	mnt, _, pid := pinnedView(t, m)
	fd := pidfd(t, pid)
	held, err := os.Open(filepath.Join(mnt, "hello")) // nothing read: no page of it cached
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	defer SetGraces(0, 0)() // it stays open
	if err := m.UnmountAll(); err != nil {
		t.Fatalf("the seal: %v", err)
	}
	if isMounted(mnt) || m.Mounted(pinnedKey, "db") || len(m.Mounts()) != 0 {
		t.Errorf("after the seal %s is mounted: %v, the manager holds %v", mnt, isMounted(mnt), m.Mounts())
	}
	if !exited(fd, 0) {
		t.Errorf("the view's gocryptfs (pid %d) still runs after the seal", pid)
	}
	if n, err := held.ReadAt(make([]byte, 4), 0); err == nil {
		t.Errorf("the file open through the seal still reads %d bytes of the decrypted view", n)
	}
}
