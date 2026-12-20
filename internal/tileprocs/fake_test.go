package tileprocs

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// fakeProc is a /proc tree on disk: each process a directory with stat,
// status and cmdline, and the size its fd directory would report.
type fakeProc struct {
	t    *testing.T
	root string
	fds  map[int]int // -1: unreadable
	proc *Proc
}

func newFakeProc(t *testing.T) *fakeProc {
	f := &fakeProc{t: t, root: t.TempDir(), fds: map[int]int{}}
	f.proc = &Proc{Root: f.root, SizeCounts: true, FDSize: func(pid int) (int64, error) {
		n, ok := f.fds[pid]
		if !ok || n < 0 {
			return 0, os.ErrPermission
		}
		return int64(n), nil
	}}
	if err := os.WriteFile(filepath.Join(f.root, "uptime"), []byte("1000.50 4000.00\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return f
}

// fp is one fake process.
type fp struct {
	pid, ppid int
	nspid     []int // nil: [pid]
	name      string
	state     string
	cpu       int64 // utime, ticks
	start     int64 // ticks after boot
	threads   int
	rss       int64 // pages of 4 KiB (VmRSS)
	cmd       string
	fds       int // -1: unreadable
}

func (f *fakeProc) add(p fp) {
	f.t.Helper()
	dir := filepath.Join(f.root, strconv.Itoa(p.pid))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		f.t.Fatal(err)
	}
	if p.state == "" {
		p.state = "S"
	}
	if p.threads == 0 {
		p.threads = 1
	}
	if p.nspid == nil {
		p.nspid = []int{p.pid}
	}
	stat := fmt.Sprintf("%d (%s) %s %d 0 0 0 0 0 0 0 0 0 %d 0 0 0 20 0 %d 0 %d 0 %d 0 0\n",
		p.pid, p.name, p.state, p.ppid, p.cpu, p.threads, p.start, 0) // stat's rss: the kernel's approximation, not read
	var ns []string
	for _, n := range p.nspid {
		ns = append(ns, strconv.Itoa(n))
	}
	status := fmt.Sprintf("Name:\t%s\nPPid:\t%d\nNSpid:\t%s\nVmRSS:\t    %d kB\n", p.name, p.ppid, strings.Join(ns, "\t"), p.rss*4)
	for name, body := range map[string]string{"stat": stat, "status": status, "cmdline": strings.ReplaceAll(p.cmd, " ", "\x00") + "\x00"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			f.t.Fatal(err)
		}
	}
	f.fds[p.pid] = p.fds
}

// setCPU rewrites a process's utime.
func (f *fakeProc) setCPU(p fp, cpu int64) {
	p.cpu = cpu
	f.add(p)
}

func (f *fakeProc) remove(pid int) {
	if err := os.RemoveAll(filepath.Join(f.root, strconv.Itoa(pid))); err != nil {
		f.t.Fatal(err)
	}
}

// fakePidfds stands for the kernel: which pid each open pidfd holds, what
// was sent.
type fakePidfds struct {
	held   map[int]int // fd → pid
	reaped map[int]bool
	sent   []string // "pid:signal"
	opened []int
	closed int
	next   int
}

func newFakePidfds() *fakePidfds {
	return &fakePidfds{held: map[int]int{}, reaped: map[int]bool{}, next: 100}
}

func (k *fakePidfds) Open(pid int) (int, error) {
	k.opened = append(k.opened, pid)
	if k.reaped[pid] {
		return 0, syscall.ESRCH
	}
	k.next++
	k.held[k.next] = pid
	return k.next, nil
}

func (k *fakePidfds) Names(fd int) (int, bool) {
	pid, ok := k.held[fd]
	if !ok || k.reaped[pid] {
		return 0, false
	}
	return pid, true
}

func (k *fakePidfds) Send(fd int, sig syscall.Signal) error {
	pid, ok := k.held[fd]
	if !ok {
		return errors.New("bad fd")
	}
	if k.reaped[pid] {
		return syscall.ESRCH
	}
	k.sent = append(k.sent, fmt.Sprintf("%d:%s", pid, sig))
	return nil
}

func (k *fakePidfds) Close(fd int) {
	delete(k.held, fd)
	k.closed++
}
