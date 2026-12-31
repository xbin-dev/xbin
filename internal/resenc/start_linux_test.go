//go:build linux

package resenc

import (
	"bytes"
	"encoding/binary"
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
	if !m.eventFlag {
		t.Skipf("%s lacks -xbin-event-fd (hack/gocryptfs-patches/0008) — skipping", m.bin)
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

// A gocryptfs that is killed leaves its undo log for SQLite's files. The next
// mount of the volume puts back a block that was being written then, and xbind is
// told; a proper unmount leaves no such log. With XBIN_VOLUME_UNDO=off none is
// kept, and one that is there is still used.
func TestKilledVolumeIsMended(t *testing.T) {
	m, heard := eventManager(t)
	if !m.undoFlag {
		t.Skipf("%s keeps no undo log (hack/gocryptfs-patches/0010) — skipping", m.bin)
	}
	cipher := absPath(m.CipherDir("apps~x", "db"))
	undo := filepath.Join(cipher, undoFile)
	mount := func() (mnt string, pid int) {
		t.Helper()
		mnt, err := m.Ensure("res", "apps~x", "db", false)
		if err != nil {
			t.Skipf("gocryptfs mount failed (no FUSE perms here?): %v", err)
		}
		e := next(t, heard)
		if e.Kind != "up" {
			t.Fatalf("the first event is %+v", e)
		}
		return mnt, e.Pid
	}
	// a log of SQLite's with two commits, as far as anybody looks
	log := append(binary.BigEndian.AppendUint32(nil, 0x377f0682), make([]byte, 28)...)
	binary.BigEndian.PutUint32(log[8:], 4096)
	for range 2 {
		head := make([]byte, 24)
		head[7] = 2 // it ends a commit
		log = append(append(log, head...), bytes.Repeat([]byte("p"), 4096)...)
	}
	last := int64(len(log)) / 4096 // the block it goes on in
	use := func(mnt string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(mnt, "x.db"), []byte("a database"), 0o600); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(filepath.Join(mnt, "x.db-wal"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		for _, p := range [][2]int{{0, 32}, {32, 56}, {56, 32 + 4120}, {32 + 4120, 56 + 4120}, {56 + 4120, len(log)}} {
			if _, err := f.WriteAt(log[p[0]:p[1]], int64(p[0])); err != nil {
				t.Fatal(err)
			}
		}
		if err := f.Sync(); err != nil {
			t.Fatal(err)
		}
	}
	// killAndTear is a kill in the middle of a write to that block
	killAndTear := func(pid int) {
		t.Helper()
		if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
			t.Fatal(err)
		}
		if err := m.Unmount("apps~x", "db"); err != nil {
			t.Fatal(err)
		}
		files, err := os.ReadDir(cipher)
		if err != nil {
			t.Fatal(err)
		}
		torn := 0
		for _, e := range files {
			fi, err := e.Info()
			if err != nil {
				t.Fatal(err)
			}
			if OwnFile(e.Name()) || fi.Size() < 18+last*4128 {
				continue
			}
			f, err := os.OpenFile(filepath.Join(cipher, e.Name()), os.O_WRONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.WriteAt([]byte("new"), 18+last*4128+5); err != nil {
				t.Fatal(err)
			}
			f.Close()
			torn++
		}
		if torn != 1 {
			t.Fatalf("%d files were hurt, want the log", torn)
		}
	}
	there := func() bool { _, err := os.Lstat(undo); return err == nil }

	mnt, pid := mount()
	for _, off := range []string{"", "off"} {
		use(mnt)
		if !there() {
			t.Fatal("no undo log while a database is used")
		}
		killAndTear(pid)
		t.Setenv("XBIN_VOLUME_UNDO", off)
		mnt, pid = mount()
		if got, want := next(t, heard), (Event{ScopeKey: "apps~x", Name: "db", Kind: "mended", Path: "x.db-wal", Block: last}); got != want {
			t.Errorf("%q: told %+v, want %+v", off, got, want)
		}
		if got, err := os.ReadFile(filepath.Join(mnt, "x.db-wal")); err != nil || !bytes.Equal(got, log) {
			t.Errorf("%q: the log has %d bytes now, %v; %d were synced", off, len(got), err, len(log))
		}
	}
	use(mnt)
	if there() {
		t.Error("switched off, and there is an undo log")
	}
	if err := m.Unmount("apps~x", "db"); err != nil {
		t.Fatal(err)
	}

	t.Setenv("XBIN_VOLUME_UNDO", "")
	mnt, _ = mount()
	use(mnt)
	if err := m.Unmount("apps~x", "db"); err != nil {
		t.Fatal(err)
	}
	if there() {
		t.Error("an undo log is there after a proper unmount")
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

// A gocryptfs whose starter is gone unmounts and then does what comes after an
// unmount, before it exits: its status says so.
func TestViewEndsCleanly(t *testing.T) {
	m, root := stopFDManager(t)
	if !m.eventFlag {
		t.Skipf("%s is older than the clean end (hack/gocryptfs-patches/0009) — skipping", m.bin)
	}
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
	mounts, err := os.Open("/proc/self/mountinfo") // before the changes it waits for
	if err != nil {
		t.Fatal(err)
	}
	defer mounts.Close()
	cmd := exec.Command(m.bin, "-fg", "-nosyslog", "-q", "-passfile", "/dev/stdin", "-xbin-stop-fd", "3", cipher, mnt)
	cmd.Stdin, cmd.ExtraFiles = strings.NewReader("pw"), []*os.File{r}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	r.Close()
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	t.Cleanup(func() {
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
	if err := os.Mkdir(filepath.Join(mnt, "new"), 0o700); err != nil { // something to do at the end
		t.Fatal(err)
	}
	w.Close() // its starter gone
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
