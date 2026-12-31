//go:build linux

package resenc

// real_linux_test.go: the protocol on the real gocryptfs, with real sandboxes.
// XBIN_STORM_SECS=90 go test -run TestRealStorm -v ./internal/resenc runs the
// storm for longer than the few seconds it takes here.

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

var realDB = Volume{Label: "x/db", ScopeKey: "apps~x", Name: "db"}

// everMounted is set once any real mount in this package's run worked: from
// then on a failure is a bug, not a machine without FUSE.
var everMounted bool

// realUse is Use. A test ends there, skipped, if nothing can be mounted here
// at all.
func realUse(t *testing.T, m *Manager, v Volume, who string) *Held {
	t.Helper()
	h, err := m.Use(v, who, 0, nil)
	if err == nil {
		everMounted = true
		return h
	}
	if everMounted {
		t.Fatal(err)
	}
	t.Skipf("gocryptfs mount failed (no userns/FUSE perms here?): %v", err)
	return nil
}

// A mount and an unmount look at a few processes, never at all of the machine:
// that took 68 ms at four thousand, twice for each volume.
func TestNoSearchThroughAllProcesses(t *testing.T) {
	m, _ := testManager(t)
	t.Cleanup(m.Close)
	realUse(t, m, realDB, "a start").Release()
	tables := TableReads()
	const n = 8
	for range n {
		if got := m.CloseIdle(time.Now().Add(time.Hour)); len(got) != 1 || m.Mounted("apps~x", "db") {
			t.Fatalf("closed %v", got)
		}
		before, last := searches.Load(), lastPid(t)
		h := realUse(t, m, realDB, "a start")
		// it is needed where so many processes began meanwhile, on the whole
		// machine, that the daemon isn't among the next ones, or where their
		// numbers began anew
		if began := lastPid(t) - last; searches.Load() != before && began >= 0 && began < daemonNear {
			t.Errorf("a mount went through all processes, though only %d began beside it", began)
		}
		if len(gocryptfsOn(t, m.CipherDir("apps~x", "db"))) != 1 || h.Err() != nil {
			t.Fatalf("mounted: %v", h.Err())
		}
		h.Release()
	}
	if got := TableReads() - tables; got != 0 {
		t.Errorf("%d mounts and unmounts read the table of mounts %d times", n, got)
	}
	if m.Lost() != 0 {
		t.Errorf("Lost() = %d", m.Lost())
	}
}

// lastPid is the number of the process that was started last.
func lastPid(t *testing.T) (pid int) {
	t.Helper()
	b, err := os.ReadFile("/proc/loadavg")
	if f := strings.Fields(string(b)); err == nil && len(f) == 5 {
		pid, err = strconv.Atoi(f[4])
	}
	if err != nil {
		t.Fatal(err)
	}
	return pid
}

// A view whose gocryptfs died is mounted anew at the next use, which today's
// question "is it mounted" can't see: it was handed out for ever.
func TestADiedGocryptfsIsReplaced(t *testing.T) {
	m, _ := testManager(t)
	t.Cleanup(m.Close)
	h := realUse(t, m, realDB, "a start")
	if err := os.WriteFile(filepath.Join(h.Dir, "f"), []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	pid := gocryptfsOn(t, m.CipherDir("apps~x", "db"))[0]
	fd := pidfd(t, pid)
	_ = syscall.Kill(pid, syscall.SIGKILL)
	if !exited(fd, 30*time.Second) || !m.Mounted("apps~x", "db") || h.Err() == nil {
		t.Fatalf("the dead view: mounted %v, its user hears %v", m.Mounted("apps~x", "db"), h.Err())
	}
	next := realUse(t, m, realDB, "a start")
	if b, err := os.ReadFile(filepath.Join(next.Dir, "f")); err != nil || string(b) != "kept" || next.Err() != nil {
		t.Errorf("through the next view: %q, %v, %v", b, err, next.Err())
	}
	h.Release()
	next.Release()
}

// Files that somebody wrote to a view's folder while it was down are moved
// aside, unencrypted as they are, and the volume mounts. gocryptfs refuses to,
// and the tile was held until somebody cleaned up by hand.
func TestPlainFilesGoAside(t *testing.T) {
	m, root := testManager(t)
	t.Cleanup(m.Close)
	h := realUse(t, m, realDB, "a start")
	if err := os.WriteFile(filepath.Join(h.Dir, "kept"), []byte("in the volume"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.Drop()
	if err := os.MkdirAll(filepath.Join(h.Dir, "logs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.Dir, "logs", "w.log"), []byte("in plain"), 0o600); err != nil {
		t.Fatal(err)
	}
	if root, err := h.m.kernel.Open(h.Dir); err == nil {
		root.Close()
		t.Error("the bare folder was opened as a view")
	}
	next := realUse(t, m, realDB, "a start")
	defer next.Release()
	if b, err := os.ReadFile(filepath.Join(next.Dir, "kept")); err != nil || string(b) != "in the volume" {
		t.Errorf("the volume afterwards: %q, %v", b, err)
	}
	aside, _ := filepath.Glob(filepath.Join(LeftPath(root, realDB.ScopeKey+"/"+realDB.Name), "*", "logs", "w.log"))
	if len(aside) != 1 {
		t.Fatalf("moved aside: %v", aside)
	}
	if b, err := os.ReadFile(aside[0]); err != nil || string(b) != "in plain" {
		t.Errorf("what was moved aside: %q, %v", b, err)
	}
	if fi, err := os.Stat(filepath.Join(root, ".xbin", "resenc-left")); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("its folder: %v, %v", fi, err)
	}
	// also for the longest name that a volume can have
	far := Volume{Label: "far", ScopeKey: ".partitions/apps~" + strings.Repeat("n", 200) + "/main/u-0123456789abcdef0123456789abcdef/fs", Name: "db"}
	if err := os.MkdirAll(filepath.Join(m.MountDir(far.ScopeKey, far.Name), "logs"), 0o755); err != nil {
		t.Fatal(err)
	}
	realUse(t, m, far, "a start").Release()
}

// A gocryptfs that doesn't answer is ended after mountLimit, with the daemon
// that it forked, and the volume says so.
func TestAGocryptfsThatHangsIsEnded(t *testing.T) {
	dir := t.TempDir()
	bin, pids := filepath.Join(dir, "gocryptfs"), filepath.Join(dir, "pids")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\ncase \" $* \" in *\" -hh \"*|*\" -init \"*) exit 0 ;; esac\nsleep 600 & echo $$ $! > "+pids+"\nwait\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	was := mountLimit
	mountLimit = 300 * time.Millisecond
	defer func() { mountLimit = was }()
	m := New(filepath.Join(dir, "ws"), bin, func(string) ([]byte, error) { return make([]byte, 32), nil })
	defer m.Close()
	for tries := 0; ; tries++ { // on a machine so busy that the script didn't come so far, again
		m.now = func() time.Time { return time.Now().Add(time.Duration(tries) * time.Minute) }
		if _, err := m.Use(realDB, "a start", 0, nil); !errors.Is(err, errTooLong) {
			t.Fatalf("%v, want %v", err, errTooLong)
		}
		b, err := os.ReadFile(pids)
		if err != nil && tries < 20 {
			mountLimit *= 2
			continue
		}
		for _, p := range strings.Fields(string(b)) {
			pid, _ := strconv.Atoi(p)
			fd := pidfdOrGone(t, pid)
			if fd >= 0 && !exited(fd, 30*time.Second) {
				t.Errorf("process %d still runs", pid)
			}
		}
		return
	}
}

// Where there is no logger, gocryptfs keeps the output it was started with for
// as long as it lives. The mount doesn't wait for that, and what it says later
// doesn't end it. (It hung for ever there.)
func TestWithoutALogger(t *testing.T) {
	m, _ := testManager(t)
	t.Cleanup(m.Close)
	realUse(t, m, realDB, "a start").Drop()
	dir := t.TempDir() // fusermount alone
	for _, p := range []string{"fusermount3", "fusermount"} {
		if real, err := exec.LookPath(p); err == nil {
			if err := os.Symlink(real, filepath.Join(dir, p)); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Setenv("PATH", dir)
	h := realUse(t, m, realDB, "a start")
	defer h.Release()
	d := h.view.server.(*daemon)
	to, err := os.Readlink(fmt.Sprintf("/proc/%d/fd/2", d.pid))
	if err != nil || strings.HasPrefix(to, "pipe:") {
		t.Fatalf("its output goes to %q, %v: want a file", to, err)
	}
	f, err := os.OpenFile(fmt.Sprintf("/proc/%d/fd/2", d.pid), os.O_WRONLY, 0) // as it writes itself
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString("a message\n"); err != nil || !d.Alive() || h.Err() != nil {
		t.Errorf("a later message: %v, it runs %v, the view %v", err, d.Alive(), h.Err())
	}
}

// pidfdOrGone is pidfd, or -1 for a process that is gone.
func pidfdOrGone(t *testing.T, pid int) int {
	t.Helper()
	if syscall.Kill(pid, 0) != nil {
		return -1
	}
	return pidfd(t, pid)
}

// What a killed xbind leaves is ended at the next boot: its gocryptfs unmount
// themselves, and serve on whoever has a copy of the view, with the volume's
// key in memory, also while the vault is sealed.
func TestTheBootEndsWhatAKilledXbindLeft(t *testing.T) {
	key := func(string) ([]byte, error) { return bytes.Repeat([]byte{7}, 32), nil }
	if root := os.Getenv("RESENC_TEST_KILLED"); root != "" { // the xbind that will be killed
		h, err := New(root, os.Getenv("XBIN_GOCRYPTFS"), key).Use(realDB, "a start", 0, nil)
		if err == nil {
			err = os.WriteFile(filepath.Join(h.Dir, "hello"), []byte("kept"), 0o600)
		}
		fmt.Println("up", err)
		time.Sleep(time.Hour) // (a select{} would end it: nothing else runs here)
	}
	old, root := testManager(t)
	m := New(root, old.kernel.(*gocryptfs).bin, key)
	t.Cleanup(m.Close)
	cmd := exec.Command("/proc/self/exe", "-test.run=^TestTheBootEndsWhatAKilledXbindLeft$")
	cmd.Env = append(os.Environ(), "RESENC_TEST_KILLED="+root, "XBIN_GOCRYPTFS="+old.kernel.(*gocryptfs).bin)
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if line, _ := bufio.NewReader(out).ReadString('\n'); strings.TrimSpace(line) != "up <nil>" {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Skipf("the xbind to be killed: %q (no FUSE here?)", line)
	}
	mnt, cipher := m.MountDir("apps~x", "db"), m.CipherDir("apps~x", "db")
	bind := filepath.Join(t.TempDir(), "data")
	if err := os.Mkdir(bind, 0o700); err != nil {
		t.Fatal(err)
	}
	ask := sandboxNS(t, `mount --bind "$1" "$2" && echo ready && while read -r f; do cat "$2/$f" 2>/dev/null || printf gone; echo; done`, mnt, bind)
	pid := gocryptfsOn(t, cipher)[0]
	fd := pidfd(t, pid)
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	if got := ask("hello"); got != "kept" || exited(fd, 0) {
		t.Fatalf("after the kill the sandbox reads %q: nothing serves it, so this tests nothing", got)
	}
	m.RecoverStale()
	if err := m.afterSweep(); err != nil {
		t.Fatal(err)
	}
	if !exited(fd, 0) || m.Mounted("apps~x", "db") {
		t.Errorf("after the boot: gocryptfs %d gone %v, mounted %v", pid, exited(fd, 0), m.Mounted("apps~x", "db"))
	}
	if _, err := os.Lstat(mnt); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the view's folder stays: %v", err)
	}
	h := realUse(t, m, realDB, "a start")
	defer h.Release()
	if b, err := os.ReadFile(filepath.Join(h.Dir, "hello")); err != nil || string(b) != "kept" {
		t.Errorf("the next mount reads %q, %v", b, err)
	}
}

// A gocryptfs that has to be ended under somebody ends through the kernel: it
// finishes the write it is at. The next mount of a volume that a sandbox has
// and nobody counted does it (as SIGKILL, one file in eight had a block
// afterwards that never decrypts again); and it is said who that was.
func TestEndedUnderAWriter(t *testing.T) {
	m, root := testManager(t)
	t.Cleanup(m.Close)
	h := realUse(t, m, realDB, "a start")
	d := h.view.server.(*daemon)
	if d.conn == 0 {
		t.Skip("the kernel's list of FUSE connections isn't there (" + fuseConnections + ")")
	}
	b, err := newBox(root, h, "f", `head -c 200000 /dev/zero > z; while head -c 200000 /dev/zero | dd of=z conv=notrunc bs=200000 2>/dev/null; do echo o; done; echo F ended`)
	if err != nil {
		t.Skip(err)
	}
	defer b.stop()
	h.Release() // and the sandbox writes on
	defer SetGraces(0, 0)()
	defer func(was time.Duration) { usersLook = was }(usersLook)
	usersLook = time.Minute
	if m.CloseIdle(time.Now().Add(time.Hour)); m.Lost() != 1 {
		t.Fatalf("Lost() = %d", m.Lost())
	}
	if users := strings.Join(d.Users(), ", "); !strings.Contains(users, "sh ("+strconv.Itoa(b.cmd.Process.Pid)+")") { // (and the head and dd it has just started)
		t.Errorf("who has the view: %s; want sh and its process %d", users, b.cmd.Process.Pid)
	}
	other := &daemon{pid: d.pid, fd: -1, dev: d.dev, conn: d.conn + 1} // the number is another connection's by now
	if other.abort() || !d.Alive() {
		t.Error("a connection that only has the number was ended")
	}
	if by := other.Users(); len(by) > 0 {
		t.Errorf("who has the mount that has the number now is named: %v", by)
	}
	next := realUse(t, m, realDB, "a start")
	defer next.Release()
	if f, err := os.ReadFile(filepath.Join(next.Dir, "z")); err != nil || len(f) != 200000 {
		t.Errorf("what it was writing: %d bytes, %v", len(f), err)
	}
	<-b.read // it ends at its first write that fails; stopped before that, it has nothing to tell
	if _, failed, _ := b.stop(); failed == 0 {
		t.Error("the sandbox writes on, beside the new gocryptfs")
	}
}

// A seal while a sandbox writes, and nobody stopped it: when it answers, the
// sandbox writes nothing more and the key is out of memory. What it was told
// as written is there afterwards, and the file can be read to its end.
func TestASealUnderAWriter(t *testing.T) {
	m, root := testManager(t)
	t.Cleanup(m.Close)
	h := realUse(t, m, realDB, "a start")
	b, err := newBox(root, h, "f", `while :; do if echo line >> "$3"; then echo o; else echo F; exit 0; fi; done`)
	if err != nil {
		t.Skip(err)
	}
	defer b.stop()
	restore := SetGraces(0, 0) // it won't stop by itself
	defer restore()
	if err := m.UnmountAll(); err != nil {
		t.Fatal(err)
	}
	if left := gocryptfsOn(t, m.CipherDir("apps~x", "db")); len(left) > 0 || m.Mounted("apps~x", "db") || h.Err() == nil {
		t.Errorf("after the seal: gocryptfs %v, mounted %v, its user hears %v", left, m.Mounted("apps~x", "db"), h.Err())
	}
	<-b.read // it ends at its first write that fails
	done, failed, _ := b.stop()
	h.Release()
	restore()
	next := realUse(t, m, realDB, "a start")
	defer next.Release()
	if f, err := os.ReadFile(filepath.Join(next.Dir, "f")); err != nil || failed != 1 || strings.Count(string(f), "line\n") < done {
		t.Errorf("%d lines were told as written, then %d failed; %d are there, %v", done, failed, strings.Count(string(f), "line\n"), err)
	}
}

// …and it ends by itself then, not by a signal. (A process of ours adopts the
// daemon here, to hear how it ended.)
func TestEndsByItself(t *testing.T) {
	if err := unix.Prctl(unix.PR_SET_CHILD_SUBREAPER, 1, 0, 0, 0); err != nil {
		t.Skip(err)
	}
	defer unix.Prctl(unix.PR_SET_CHILD_SUBREAPER, 0, 0, 0, 0)
	m, root := testManager(t)
	t.Cleanup(m.Close)
	h := realUse(t, m, realDB, "a start")
	defer h.Release()
	d := h.view.server.(*daemon)
	if d.conn == 0 {
		t.Skip("the kernel's list of FUSE connections isn't there (" + fuseConnections + ")")
	}
	b, err := newBox(root, h, "f", `while :; do echo line >> "$3" && echo o || echo F; done`)
	if err != nil {
		t.Skip(err)
	}
	defer b.stop()
	if err := d.End(); err != nil {
		t.Fatal(err)
	}
	var how syscall.WaitStatus
	if _, err := syscall.Wait4(d.pid, &how, 0, nil); err != nil || !how.Exited() {
		t.Errorf("the gocryptfs that was ended under a sandbox: %v, signal %v (%v)", how.ExitStatus(), how.Signal(), err)
	}
	if err := d.End(); err != nil { // again: it is gone
		t.Error(err)
	}
}

// A gocryptfs that hasn't ended when its volume is mounted again, though nobody
// has its view any more, finishes what it is at: it is waited for, not killed.
// (It stands still here, as it does behind a slow disk.)
func TestASlowEndIsWaitedFor(t *testing.T) {
	if err := unix.Prctl(unix.PR_SET_CHILD_SUBREAPER, 1, 0, 0, 0); err != nil {
		t.Skip(err)
	}
	defer unix.Prctl(unix.PR_SET_CHILD_SUBREAPER, 0, 0, 0, 0)
	m, _ := testManager(t)
	t.Cleanup(m.Close)
	h := realUse(t, m, realDB, "a start")
	d := h.view.server.(*daemon)
	if d.conn == 0 {
		t.Skip("the kernel's list of FUSE connections isn't there (" + fuseConnections + ")")
	}
	if err := syscall.Kill(d.pid, syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	h.Release()
	defer SetGraces(0, busyGrace)()
	if got := m.CloseIdle(time.Now().Add(time.Hour)); len(got) != 1 || m.Lost() != 0 || d.used() || d.Users() != nil {
		t.Errorf("closed %v, Lost() = %d, used %v by %v", got, m.Lost(), d.used(), d.Users())
	}
	next := make(chan error, 1)
	go func() {
		h, err := m.Use(realDB, "a start", 0, nil)
		if err == nil {
			h.Release()
		}
		next <- err
	}()
	if err := syscall.Kill(d.pid, syscall.SIGCONT); err != nil {
		t.Fatal(err)
	}
	var how syscall.WaitStatus
	if _, err := syscall.Wait4(d.pid, &how, 0, nil); err != nil || !how.Exited() {
		t.Errorf("how it ended: %v, signal %v (%v)", how.ExitStatus(), how.Signal(), err)
	}
	if err := <-next; err != nil {
		t.Error(err)
	}
}

// A view goes away in the middle of a walk: who asks afterwards hears it. The
// archivers' walk alone answered no error, with one of four files in it.
func TestAViewThatGoesInTheMiddle(t *testing.T) {
	m, _ := testManager(t)
	t.Cleanup(m.Close)
	h := realUse(t, m, realDB, "a backup")
	defer h.Release()
	for _, n := range []string{"a", "b", "c", "d"} {
		if err := os.WriteFile(filepath.Join(h.Dir, n), []byte(n), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	root, err := h.Root()
	if err != nil || h.Err() != nil {
		t.Fatal(err, h.Err())
	}
	defer root.Close()
	defer SetGraces(0, 0)()
	if err := m.UnmountAll(); err != nil {
		t.Fatal(err)
	}
	if err := h.Err(); !errors.Is(err, ErrMeanwhile) {
		t.Errorf("afterwards: %v", err)
	}
	if b, err := root.ReadFile("b"); err == nil {
		t.Errorf("a file read after the seal: %q", b)
	}
	if _, err := h.Root(); err == nil {
		t.Error("a view that is gone was opened")
	}
}

// A deleted tile's volume is read through a view of its own, which a seal ends
// as it ends all others, and which leaves nothing.
func TestAViewForOne(t *testing.T) {
	m, root := testManager(t)
	t.Cleanup(m.Close)
	h := realUse(t, m, realDB, "a start")
	if err := os.WriteFile(filepath.Join(h.Dir, "f"), []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.Drop()
	cipher, at := filepath.Join(root, "data", "deleted", "1", "v"), filepath.Join(root, "data", "deleted", "1", "views", "0")
	if err := os.MkdirAll(filepath.Dir(cipher), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(m.CipherDir("apps~x", "db"), cipher); err != nil {
		t.Fatal(err)
	}
	for _, sealed := range []bool{false, true} {
		h, err := m.MountView(realDB.Label, cipher, at)
		if err != nil {
			t.Fatal(err)
		}
		if b, err := os.ReadFile(filepath.Join(at, "f")); err != nil || string(b) != "kept" {
			t.Errorf("through the view: %q, %v", b, err)
		}
		if err := os.WriteFile(filepath.Join(at, "g"), nil, 0o600); err == nil {
			t.Error("the view can be written to")
		}
		if len(m.Mounts()) != 0 {
			t.Errorf("it is told as a tile's: %v", m.Mounts())
		}
		if sealed {
			if err := m.UnmountAll(); err != nil {
				t.Error(err)
			}
			if isMounted(at) || len(gocryptfsOn(t, cipher)) > 0 || h.Err() == nil {
				t.Errorf("the seal left it, or its reader hears nothing: %v", h.Err())
			}
		}
		if err := h.Unmount(); err != nil {
			t.Error(err)
		}
		if _, err := os.Lstat(at); err == nil || len(gocryptfsOn(t, cipher)) > 0 || len(m.volumes) != 1 {
			t.Errorf("afterwards: its folder %v, gocryptfs %v, %d records", err, gocryptfsOn(t, cipher), len(m.volumes))
		}
	}
	if err := m.Probe(); err != nil {
		t.Errorf("Probe on a server that mounts: %v", err)
	}
}

// box is a sandbox with namespaces of its own that has bound a view and works
// in it until it is stopped. For each thing done it says "o…", for each that
// failed "F…".
type box struct {
	cmd  *exec.Cmd
	once sync.Once
	read chan struct{}

	done, failed int
	said         string
}

// Its work begins once it is known that what it has bound is h's view and not
// the bare folder, which is there for a moment while a volume is mounted: what
// it wrote there would lie on the disk in plain.
func newBox(root string, h *Held, name, work string) (*box, error) {
	bind, err := os.MkdirTemp(root, "box-")
	if err != nil {
		return nil, err
	}
	b := &box{read: make(chan struct{}), cmd: exec.Command("sh", "-c", `mount --bind "$1" "$2" && cd "$2" && echo ready && read -r go || exit 9; `+work, "sh", h.Dir, bind, name)}
	b.cmd.SysProcAttr = &syscall.SysProcAttr{Cloneflags: syscall.CLONE_NEWUSER | syscall.CLONE_NEWNS | syscall.CLONE_NEWPID,
		UidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getuid(), Size: 1}},
		GidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getgid(), Size: 1}}}
	in, err := b.cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	defer in.Close()
	out, err := b.cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := b.cmd.Start(); err != nil {
		return nil, fmt.Errorf("no user namespaces here: %w", err)
	}
	r := bufio.NewReader(out)
	first, _ := r.ReadString('\n')
	go func() {
		defer close(b.read)
		for {
			switch l, err := r.ReadString('\n'); {
			case err != nil:
				return
			case strings.HasPrefix(l, "F"):
				b.failed, b.said = b.failed+1, strings.TrimSpace(l)
			default:
				b.done++
			}
		}
	}()
	if strings.TrimSpace(first) != "ready" {
		b.stop()
		return nil, errors.New("the sandbox couldn't bind the view")
	}
	if err := h.Err(); err != nil {
		b.stop()
		return nil, fmt.Errorf("the sandbox bound something else: %w", err)
	}
	_, err = io.WriteString(in, "go\n")
	return b, err
}

// stop ends the box, waits until its last process is gone, and says what it
// did.
func (b *box) stop() (done, failed int, said string) {
	b.once.Do(func() {
		_ = b.cmd.Process.Kill()
		<-b.read
		_ = b.cmd.Wait()
	})
	return b.done, b.failed, b.said
}

// The storm on the real program: versions of tiles that come and go beside
// each other, in either mode, downloads, resets, seals, and an idle pass whose
// time has always run out. No write that was told as done is lost, none fails
// but under a seal, one gocryptfs serves a volume at any moment, nothing plain
// lies on the disk, and nothing is left.
func TestRealStorm(t *testing.T) {
	m, root := stopFDManager(t)
	t.Cleanup(m.Close)
	h := realUse(t, m, realDB, "a start")
	b, err := newBox(root, h, "", "")
	if err != nil {
		t.Skip(err)
	}
	b.stop()
	h.Drop()
	single := realDB
	single.SingleTenant = true
	modes := true
	if h, err := m.Use(single, "a start", 0, nil); err != nil {
		t.Logf("without changes of mode: %v", err)
		modes = false
	} else {
		h.Drop()
	}
	// however long a machine takes that has other things to do
	defer SetSealWait(time.Minute)()
	defer SetGraces(time.Minute, busyGrace)()
	secs := 4
	if s := os.Getenv("XBIN_STORM_SECS"); s != "" {
		if secs, err = strconv.Atoi(s); err != nil {
			t.Fatal(err)
		}
	}
	volumes := []Volume{{Label: "a/db", ScopeKey: "apps~a", Name: "db"}, {Label: "a/files", ScopeKey: "apps~a", Name: "files"}, {Label: "b/db", ScopeKey: "apps~b", Name: "db"}}
	var (
		sealed                                                      atomic.Bool
		seals, boxes, lines, reads, idled, acts, refused, otherMode atomic.Int64
		mu                                                          sync.Mutex
		wrong                                                       = map[string]int{}
		wrote                                                       = map[string]int{} // file in a volume of a's → lines told as done
	)
	bad := func(format string, a ...any) { mu.Lock(); defer mu.Unlock(); wrong[fmt.Sprintf(format, a...)]++ }
	calm := func(since int64) bool { return since%2 == 0 && seals.Load() == since }
	admit := func() error {
		if sealed.Load() {
			return errors.New("sealed")
		}
		return nil
	}
	use := func(v Volume, who string, wait time.Duration) *Held {
		h, err := m.Use(v, who, wait, admit)
		if err == nil {
			return h
		}
		if refused.Add(1); errors.Is(err, ErrOtherMode) {
			otherMode.Add(1)
		} else if !errors.Is(err, ErrAct) && !errors.Is(err, ErrMeanwhile) && err.Error() != "sealed" {
			bad("a use answered %v", err)
		}
		time.Sleep(2 * time.Millisecond)
		return nil
	}
	end := time.Now().Add(time.Duration(secs) * time.Second)
	var wg sync.WaitGroup
	loop := func(pause time.Duration, f func()) {
		wg.Go(func() {
			for time.Now().Before(end) {
				f()
				time.Sleep(pause)
			}
		})
	}
	for range 5 {
		loop(0, func() {
			since := seals.Load()
			v := volumes[rand.IntN(len(volumes))]
			v.SingleTenant = modes && rand.IntN(5) == 0
			h := use(v, "a backend", time.Duration(rand.IntN(2))*300*time.Millisecond)
			if h == nil {
				return
			}
			defer h.Release()
			file := fmt.Sprint("f", boxes.Add(1))
			b, err := newBox(root, h, file, `while :; do if e=$( { echo line >> "$3"; } 2>&1 ); then echo o; else echo "F $e"; fi; done`)
			if err != nil {
				if calm(since) {
					bad("%v", err)
				}
				return
			}
			time.Sleep(time.Duration(20+rand.IntN(300)) * time.Millisecond)
			done, failed, said := b.stop()
			lines.Add(int64(done))
			if failed > 0 && calm(since) {
				bad("a backend's write: %s", said[strings.LastIndex(said, ":")+1:])
			}
			if v.ScopeKey == "apps~a" {
				mu.Lock()
				wrote[v.Name+"/"+file] = done
				mu.Unlock()
			}
		})
	}
	loop(0, func() { // a download, and an upload before it
		since := seals.Load()
		v := volumes[rand.IntN(len(volumes))]
		v.AsMounted = true
		h := use(v, "a download", 0)
		if h == nil {
			return
		}
		defer h.Release()
		root, err := h.Root()
		if err == nil {
			defer root.Close()
			if err = root.WriteFile("blob", []byte("content"), 0o600); err == nil {
				time.Sleep(time.Duration(rand.IntN(60)) * time.Millisecond)
				var got []byte
				if got, err = root.ReadFile("blob"); err == nil && string(got) != "content" {
					err = fmt.Errorf("it reads %q", got)
				}
			}
		}
		if reads.Add(1); err != nil && calm(since) {
			bad("a download: %v", err)
		}
	})
	loop(300*time.Millisecond, func() { // a reset of b
		done, err := m.Exclude([]string{"apps~b"}, "a reset", 2*time.Second)
		if err != nil {
			if !errors.Is(err, ErrInUse) {
				bad("a reset: %v", err)
			}
			return
		}
		defer done()
		cipher := m.CipherDir("apps~b", "db")
		if len(gocryptfsOn(t, cipher)) > 0 || m.Mounted("apps~b", "db") {
			bad("a reset has the ciphertext, and somebody serves it")
		}
		if err := os.RemoveAll(cipher); err != nil {
			bad("a reset: %v", err)
		}
		acts.Add(1)
	})
	loop(3*time.Millisecond, func() { idled.Add(int64(len(m.CloseIdle(time.Now().Add(time.Hour))))) })
	loop(time.Millisecond, func() {
		for _, v := range volumes {
			if n := len(gocryptfsOn(t, m.CipherDir(v.ScopeKey, v.Name))); n > 1 {
				bad("%d gocryptfs on one ciphertext", n)
			}
		}
	})
	loop(900*time.Millisecond, func() { // a seal, and the vault is opened again
		time.Sleep(300 * time.Millisecond)
		seals.Add(1)
		sealed.Store(true)
		if err := m.UnmountAll(); err != nil {
			bad("a seal: %v", err)
		}
		for _, v := range volumes {
			if m.Mounted(v.ScopeKey, v.Name) || len(gocryptfsOn(t, m.CipherDir(v.ScopeKey, v.Name))) > 0 {
				bad("mounted or served after a seal has answered")
			}
		}
		sealed.Store(false)
		seals.Add(1)
	})
	wg.Wait()

	for _, v := range volumes[:2] { // what was told as done is there, and every file can be read to its end
		h, err := m.Use(v, "the test", 0, nil)
		if err != nil {
			t.Fatal(err)
		}
		ents, err := os.ReadDir(h.Dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range ents {
			if b, err := os.ReadFile(filepath.Join(h.Dir, e.Name())); err != nil {
				bad("a file can't be read afterwards: %v", errors.Unwrap(err))
			} else if n := strings.Count(string(b), "line\n"); n < wrote[v.Name+"/"+e.Name()] {
				bad("%d lines of %d that were told as written are there", n, wrote[v.Name+"/"+e.Name()])
			}
			delete(wrote, v.Name+"/"+e.Name())
		}
		for f, n := range wrote {
			if n > 0 && strings.HasPrefix(f, v.Name+"/") {
				bad("a file with %d lines isn't there", n)
			}
		}
		h.Drop()
	}
	m.CloseIdle(time.Now().Add(time.Hour))
	if left := m.Holders(); len(left) > 0 {
		bad("still held: %v", left)
	}
	for _, v := range volumes {
		dir, cipher := m.MountDir(v.ScopeKey, v.Name), m.CipherDir(v.ScopeKey, v.Name)
		if m.Mounted(v.ScopeKey, v.Name) || len(gocryptfsOn(t, cipher)) > 0 {
			bad("mounted or served when nobody has it any more")
		}
		if ents, _ := os.ReadDir(dir); len(ents) > 0 {
			bad("plain files where a view was")
		}
	}
	if aside, _ := filepath.Glob(filepath.Join(root, ".xbin", "resenc-left", "*")); len(aside) > 0 {
		bad("plain files were moved aside: %d", len(aside))
	}
	if n := m.Lost(); n > 0 {
		bad("%d views were taken from somebody", n)
	}
	t.Logf("in %d s: %d sandboxes, %d lines written, %d downloads, %d idle take-downs, %d resets, %d seals, %d uses refused (%d for the mode)",
		secs, boxes.Load(), lines.Load(), reads.Load(), idled.Load(), acts.Load(), seals.Load()/2, refused.Load(), otherMode.Load())
	var all []string
	for w, n := range wrong {
		all = append(all, fmt.Sprintf("%s (%d times)", w, n))
	}
	slices.Sort(all)
	for _, w := range all {
		t.Error(w)
	}
}
