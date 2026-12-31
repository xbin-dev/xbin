//go:build linux

package resenc

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// eventManager is stopFDManager on a gocryptfs that has -xbin-event-fd too
// (hack/gocryptfs-patches/0008), and what the views' gocryptfs say.
func eventManager(t *testing.T) (*Manager, chan Event) {
	t.Helper()
	m, _ := stopFDManager(t)
	if g := real(m); !g.events {
		t.Skipf("%s lacks -xbin-event-fd (hack/gocryptfs-patches/0008) — skipping", g.bin)
	}
	heard := make(chan Event, 100)
	m.OnEvent = func(e Event) { heard <- e }
	t.Cleanup(m.Close)
	return m, heard
}

func next(t *testing.T, heard chan Event) Event {
	t.Helper()
	select {
	case e := <-heard:
		return e
	case <-time.After(20 * time.Second):
		t.Fatal("nothing was heard for 20 s")
		return Event{}
	}
}

// A file with a block that can't be read: the program that reads it gets an
// I/O error, and xbind is told which file and which block.
func TestUnreadableBlockIsTold(t *testing.T) {
	m, heard := eventManager(t)
	mount := func() (string, string) {
		t.Helper()
		mnt, err := m.Ensure("res", "apps~x", "db", false)
		if err != nil {
			t.Skipf("gocryptfs mount failed (no FUSE perms here?): %v", err)
		}
		cipher := absPath(m.CipherDir("apps~x", "db"))
		pids := gocryptfsOn(t, cipher)
		if e := next(t, heard); e.Kind != "up" || len(pids) != 1 || e.Pid != pids[0] || e.ScopeKey != "apps~x" || e.Name != "db" {
			t.Fatalf("the first event is %+v, and %v serve the view", e, pids)
		}
		return mnt, cipher
	}
	mnt, cipher := mount()
	if err := os.Mkdir(filepath.Join(mnt, "data"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mnt, "data", "notes.db"), make([]byte, 5*4096), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := m.Unmount("apps~x", "db"); err != nil {
		t.Fatal(err)
	}
	// half of its fourth block is old: a power cut in the middle of a write
	var file string
	if err := filepath.WalkDir(cipher, func(p string, d os.DirEntry, err error) error {
		if fi, err := d.Info(); err == nil && fi.Mode().IsRegular() && fi.Size() > 4096 {
			file = p
		}
		return err
	}); err != nil || file == "" {
		t.Fatalf("the file's ciphertext: %q, %v", file, err)
	}
	f, err := os.OpenFile(file, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt([]byte("old"), 18+3*4128+2000); err != nil {
		t.Fatal(err)
	}
	f.Close()

	mnt, _ = mount()
	if _, err := os.ReadFile(filepath.Join(mnt, "data", "notes.db")); !errors.Is(err, syscall.EIO) {
		t.Errorf("reading it: %v, want an I/O error", err)
	}
	if got, want := next(t, heard), (Event{ScopeKey: "apps~x", Name: "db", Kind: Unreadable, Path: "data/notes.db", Block: 3}); got != want {
		t.Errorf("told %+v, want %+v", got, want)
	}
}

// A volume's gocryptfs holds no pages of 2 MB, whatever the system gives
// everybody, and starts with sixteen processors at most.
func TestVolumeHoldsLittle(t *testing.T) {
	m, _ := eventManager(t)
	mnt, err := m.Ensure("res", "apps~x", "db", false)
	if err != nil {
		t.Skipf("gocryptfs mount failed (no FUSE perms here?): %v", err)
	}
	if err := os.WriteFile(filepath.Join(mnt, "big"), make([]byte, 16<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	pids := gocryptfsOn(t, absPath(m.CipherDir("apps~x", "db")))
	if len(pids) != 1 {
		t.Fatalf("%v serve the view", pids)
	}
	proc := func(name string) string {
		b, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pids[0]), name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for _, l := range strings.Split(proc("smaps_rollup"), "\n") {
		if kb, ok := strings.CutPrefix(l, "AnonHugePages:"); ok && strings.TrimSpace(kb) != "0 kB" {
			t.Errorf("it holds %s of huge pages", strings.TrimSpace(kb))
		}
	}
	if runtime.GOMAXPROCS(0) > 16 && !strings.Contains("\x00"+proc("environ"), "\x00GOMAXPROCS=16\x00") {
		t.Error("GOMAXPROCS=16 isn't in its environment")
	}
}

// ownView is a volume that a gocryptfs of ours serves, not a Manager's, so that
// how it exits can be seen: ended says it. The starter holds the write end.
func ownView(t *testing.T, m *Manager, root string) (cipher, mnt string, starter, mounts *os.File, ended chan error) {
	t.Helper()
	g := real(m)
	if !g.events {
		t.Skipf("%s is older than the clean end (hack/gocryptfs-patches/0009) — skipping", g.bin)
	}
	cipher, mnt = filepath.Join(root, "cipher"), filepath.Join(root, "mnt")
	for _, d := range []string{cipher, mnt} {
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := g.run(soon(), "pw", nil, "-init", "-q", "-passfile", "/dev/stdin", "-scryptn", "10", cipher); err != nil {
		t.Fatal(err)
	}
	r, starter, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	mounts, err = os.Open("/proc/self/mountinfo") // before the changes it waits for
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(g.bin, "-fg", "-nosyslog", "-q", "-passfile", "/dev/stdin", "-xbin-stop-fd", "3", cipher, mnt)
	cmd.Stdin, cmd.ExtraFiles = strings.NewReader("pw"), []*os.File{r}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	r.Close()
	ended = make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	t.Cleanup(func() {
		starter.Close()
		mounts.Close()
		_ = cmd.Process.Kill()
		if isMounted(mnt) {
			_ = fusermountU(mnt, true)
		}
	})
	for deadline := time.Now().Add(20 * time.Second); !isMounted(mnt); {
		select {
		case err := <-ended:
			t.Skipf("gocryptfs mount failed (no FUSE perms here?): %v", err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("no view after 20 s")
		}
		_, _ = unix.Poll([]unix.PollFd{{Fd: int32(mounts.Fd()), Events: unix.POLLPRI}}, 100)
	}
	return cipher, mnt, starter, mounts, ended
}

// A gocryptfs whose starter is gone unmounts and then does what comes after an
// unmount, before it exits: its status says so.
func TestViewEndsCleanly(t *testing.T) {
	m, root := stopFDManager(t)
	_, mnt, starter, mounts, ended := ownView(t, m, root)
	if err := os.Mkdir(filepath.Join(mnt, "new"), 0o700); err != nil { // something to do at the end
		t.Fatal(err)
	}
	starter.Close()
	if !unmountedWithin(mounts, mnt, 20*time.Second) {
		t.Fatal("the view is still mounted 20 s after the stop pipe closed")
	}
	_ = os.Remove(mnt) // frees the copies that other namespaces have of the view (TestViewEndsWithItsStarter)
	select {
	case err := <-ended:
		if err != nil {
			t.Errorf("it exited before all was done: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Error("it still runs 20 s after its view went")
	}
}
