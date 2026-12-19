//go:build linux

package runner

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/fsutil"
)

// sockHelperEnv makes the test binary one of TestBackendSockHelper's
// processes: "<mode>:<socket path>".
const sockHelperEnv = "XBIN_TEST_SOCKHELPER"

// TestBackendSockHelper is not a test: it is the processes the listener
// tests start in pid namespaces of their own (as a sandbox's are).
//
//   - listen: listen at the path, mark <path>.listening once it takes
//     connections, and answer every connection "hi";
//   - nested: run "listen" in a pid namespace nested in this one (one
//     that can't be made is said in <path>.nopidns);
//   - handoff: a child listens, passes the listener to a grandchild and
//     exits; the grandchild serves, and marks <path>.ready once its parent
//     is gone.
func TestBackendSockHelper(t *testing.T) {
	spec := os.Getenv(sockHelperEnv)
	if spec == "" {
		t.Skip("a helper process of the backend socket tests")
	}
	mode, path, _ := strings.Cut(spec, ":")
	self := func(mode string, flags uintptr, files ...*os.File) *exec.Cmd {
		c := exec.Command(os.Args[0], "-test.run=^TestBackendSockHelper$")
		c.Env = append(os.Environ(), sockHelperEnv+"="+mode+":"+path)
		c.SysProcAttr = &syscall.SysProcAttr{Cloneflags: flags}
		c.ExtraFiles = files
		c.Stdout, c.Stderr = os.Stderr, os.Stderr
		return c
	}
	serve := func(ln net.Listener) {
		for {
			c, err := ln.Accept()
			if err != nil {
				os.Exit(1)
			}
			io.WriteString(c, "hi")
			c.Close()
		}
	}
	switch mode {
	case "listen":
		ln, err := net.Listen("unix", path)
		if err != nil {
			os.Exit(2)
		}
		os.WriteFile(path+".listening", nil, 0o644)
		serve(ln)
	case "nested":
		c := self("listen", syscall.CLONE_NEWPID)
		if err := c.Start(); err != nil {
			// this user namespace's root may not make one (an LSM or a
			// seccomp filter keeps its capabilities from it)
			os.WriteFile(path+".nopidns", []byte(err.Error()), 0o644)
			os.Exit(3)
		}
		if err := c.Wait(); err != nil {
			os.Exit(3)
		}
	case "handoff":
		c := self("handoff-child", 0)
		if err := c.Run(); err != nil {
			os.Exit(4)
		}
		// Run has reaped the process that listened: it is ended for the
		// kernel too (its pidfd says so, its pid names nothing), and only
		// now is the socket "ready" for the dial that must be refused. Its
		// child can't tell that moment: a child is handed to pid 1 while its
		// parent's last thread is still on its way out, a step before the
		// process counts as ended — on a busy machine a dial got in between
		// and was served ("hi", want refused).
		os.WriteFile(path+".ready", nil, 0o644)
		select {} // pid 1 of the namespace stays
	case "handoff-child":
		ln, err := net.Listen("unix", path)
		if err != nil {
			os.Exit(5)
		}
		f, err := ln.(*net.UnixListener).File()
		if err != nil {
			os.Exit(6)
		}
		if err := self("handoff-serve", 0, f).Start(); err != nil {
			os.Exit(7)
		}
		os.Exit(0)
	case "handoff-serve":
		ln, err := net.FileListener(os.NewFile(3, "listener"))
		if err != nil {
			os.Exit(8)
		}
		serve(ln) // (pid 1 says when the process that listened is gone)
	}
	os.Exit(9)
}

// sandboxed starts a helper in a user and pid namespace of its own, as a
// sandbox's init is, and waits for its marker that the socket takes
// connections (for handoff, that the listening process is gone); it is
// killed — and with it its namespace — at the end.
func sandboxed(t *testing.T, mode, path string) *exec.Cmd {
	t.Helper()
	c := exec.Command(os.Args[0], "-test.run=^TestBackendSockHelper$")
	c.Env = append(os.Environ(), sockHelperEnv+"="+mode+":"+path)
	c.SysProcAttr = &syscall.SysProcAttr{
		Cloneflags:  syscall.CLONE_NEWUSER | syscall.CLONE_NEWPID,
		UidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getuid(), Size: 1}},
		GidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getgid(), Size: 1}},
		Pdeathsig:   syscall.SIGKILL,
	}
	c.Stdout, c.Stderr = os.Stderr, os.Stderr
	if err := c.Start(); err != nil {
		t.Skipf("no user and pid namespaces here: %v", err)
	}
	t.Cleanup(func() { c.Process.Kill(); c.Wait() })
	// not the socket's own file: bind(2) makes it, and until listen(2) a
	// dial of it is refused (ECONNREFUSED)
	want := path + ".listening"
	if mode == "handoff" {
		want = path + ".ready"
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if _, err := os.Lstat(want); err == nil {
			return c
		}
		if why, err := os.ReadFile(path + ".nopidns"); err == nil {
			t.Skipf("no pid namespace can be made inside a user namespace here: %s", why)
		}
		if time.Now().After(deadline) {
			t.Fatalf("helper %s never made %s", mode, want)
		}
	}
}

// reach dials s and reads the listener's answer.
func reach(s backendSock) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := s.dial(ctx)
	if err != nil {
		return "", err
	}
	defer c.Close()
	// a bridged connection (a VM's) may not pass the backend's close on at
	// once: what arrived within the deadline is the answer
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	b, err := io.ReadAll(c)
	if len(b) > 0 && errors.Is(err, os.ErrDeadlineExceeded) {
		err = nil
	}
	return string(b), err
}

// covers H1 (sweep 2026-11-27), the listener — a sandboxed generation's
// dial reaches its own listener and nothing else under its socket's name:
// a listener another sandbox made (an older generation of the same
// instance, a tile whose run directory collides), one xbind's own process
// made, or one whose listening process has ended is refused before
// anything is sent; a listener in a pid namespace nested in the
// generation's is the generation's. The check is uid-blind: the helpers run
// as the sandbox's root mapped to this uid (single-uid mode), and nothing
// in it reads a uid (range mode maps the same root).
func TestBackendDialChecksTheListenersPidNamespace(t *testing.T) {
	dir, err := os.MkdirTemp("", "bs") // short: a socket path holds 108 bytes
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "g1.sock")
	gen := sandboxed(t, "listen", sock)
	ns, err := pinPidNS(gen.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	defer ns.Close()
	s := backendSock{root: dir, rel: "g1.sock", pidns: ns}
	if got, err := reach(s); err != nil || got != "hi" {
		t.Fatalf("the generation's own listener: %q, %v", got, err)
	}
	refused := func(why string) {
		t.Helper()
		got, err := reach(s)
		var oe *net.OpError
		if !errors.Is(err, errNotThisGeneration) || !errors.As(err, &oe) || oe.Op != "dial" {
			t.Fatalf("%s: answered %q, %v; want a dial refused as not this generation's", why, got, err)
		}
	}

	// another sandbox's socket renamed over the generation's name
	other := filepath.Join(dir, "other.sock")
	sandboxed(t, "listen", other)
	if err := os.Rename(other, sock); err != nil {
		t.Fatal(err)
	}
	refused("another sandbox's listener")

	// a listener of xbind's own process
	if err := os.Remove(sock); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			io.WriteString(c, "xbind")
			c.Close()
		}
	}()
	refused("a listener outside every sandbox")
	ln.Close()

	// a pid namespace nested in the generation's: a part of its own, which
	// skips where the sandbox's root may not nest one (the rest needs none)
	t.Run("nested", func(t *testing.T) {
		nestedSock := filepath.Join(dir, "g2.sock")
		nested := sandboxed(t, "nested", nestedSock)
		nns, err := pinPidNS(nested.Process.Pid)
		if err != nil {
			t.Fatal(err)
		}
		defer nns.Close()
		if got, err := reach(backendSock{root: dir, rel: "g2.sock", pidns: nns}); err != nil || got != "hi" {
			t.Fatalf("a listener in a namespace nested in the generation's: %q, %v", got, err)
		}
	})

	// the process that listened has ended, its socket lives on in a child
	handSock := filepath.Join(dir, "g3.sock")
	hand := sandboxed(t, "handoff", handSock)
	hns, err := pinPidNS(hand.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	defer hns.Close()
	if got, err := reach(backendSock{root: dir, rel: "g3.sock", pidns: hns}); !errors.Is(err, errNotThisGeneration) {
		t.Fatalf("a listener whose listening process ended: %q, %v; want refused", got, err)
	}

	// the generation ended: its pin is closed (the listener here is still
	// its own — a dial of an ended generation is refused regardless)
	endSock := filepath.Join(dir, "g4.sock")
	end := sandboxed(t, "listen", endSock)
	ens, err := pinPidNS(end.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	es := backendSock{root: dir, rel: "g4.sock", pidns: ens}
	if got, err := reach(es); err != nil || got != "hi" {
		t.Fatalf("before it ended: %q, %v", got, err)
	}
	ens.Close()
	if got, err := reach(es); !errors.Is(err, errNotThisGeneration) {
		t.Fatalf("an ended generation: %q, %v; want refused", got, err)
	}
}

// covers H1 (sweep 2026-11-27), the health check — a starting generation's
// socket name holding a link (to a live listener of someone else's), a
// FIFO, a file or a directory is never healthy, each attempt fails at once,
// and the wait ends at its deadline saying what is there; a link to a live
// socket is never followed even when nothing else is wrong.
func TestWaitHealthyNeverTakesANonSocketOrALink(t *testing.T) {
	dir, err := os.MkdirTemp("", "hs")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	elsewhere := filepath.Join(dir, "elsewhere.sock")
	ln, err := net.Listen("unix", elsewhere)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	for _, tc := range []struct {
		name  string
		plant func(p string) error
		want  error
	}{
		{"a link to a live socket", func(p string) error { return os.Symlink(elsewhere, p) }, fsutil.ErrEscapes},
		{"a FIFO", func(p string) error { return syscall.Mkfifo(p, 0o644) }, fsutil.ErrNotSocket},
		{"a regular file", func(p string) error { return os.WriteFile(p, nil, 0o644) }, fsutil.ErrNotSocket},
		{"a directory", func(p string) error { return os.Mkdir(p, 0o755) }, fsutil.ErrNotSocket},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sock := filepath.Join(dir, "g1.sock")
			os.RemoveAll(sock)
			if err := tc.plant(sock); err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			err := waitHealthy(sockAt(sock), make(chan struct{}), 300*time.Millisecond, nil)
			if !errors.Is(err, errForeignSocket) || !strings.Contains(err.Error(), tc.want.Error()) {
				t.Fatalf("health: %v; want %v naming %v", err, errForeignSocket, tc.want)
			}
			if d := time.Since(start); d > 5*time.Second {
				t.Fatalf("the wait took %s: it ends at its deadline", d)
			}
		})
	}
}

// BenchmarkBackendDial is what a new connection to a backend costs (pooled
// ones cost nothing more): the dial by name xbind used to make, the name
// opened beneath the run directory (check 1), and that plus the listener's
// pid namespace (check 2, a sandboxed generation's).
func BenchmarkBackendDial(b *testing.B) {
	dir, err := os.MkdirTemp("", "bd")
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "g1.sock")
	c := exec.Command(os.Args[0], "-test.run=^TestBackendSockHelper$")
	c.Env = append(os.Environ(), sockHelperEnv+"=listen:"+sock)
	c.SysProcAttr = &syscall.SysProcAttr{
		Cloneflags:  syscall.CLONE_NEWUSER | syscall.CLONE_NEWPID,
		UidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getuid(), Size: 1}},
		GidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getgid(), Size: 1}},
		Pdeathsig:   syscall.SIGKILL,
	}
	if err := c.Start(); err != nil {
		b.Skipf("no user and pid namespaces here: %v", err)
	}
	b.Cleanup(func() { c.Process.Kill(); c.Wait() })
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if _, err := os.Lstat(sock); err == nil {
			break
		}
		if time.Now().After(deadline) {
			b.Fatal("the helper never listened")
		}
	}
	ns, err := pinPidNS(c.Process.Pid)
	if err != nil {
		b.Fatal(err)
	}
	defer ns.Close()
	ctx := context.Background()
	for _, bc := range []struct {
		name string
		dial func() (net.Conn, error)
	}{
		{"by-name", func() (net.Conn, error) { var d net.Dialer; return d.DialContext(ctx, "unix", sock) }},
		{"beneath", backendSock{root: dir, rel: "g1.sock"}.dialFunc(ctx)},
		{"beneath+listener", backendSock{root: dir, rel: "g1.sock", pidns: ns}.dialFunc(ctx)},
	} {
		b.Run(bc.name, func(b *testing.B) {
			for b.Loop() {
				conn, err := bc.dial()
				for errors.Is(err, syscall.EAGAIN) { // the helper's backlog, full for a moment
					conn, err = bc.dial()
				}
				if err != nil {
					b.Fatal(err)
				}
				conn.Close()
			}
		})
	}
}

func (s backendSock) dialFunc(ctx context.Context) func() (net.Conn, error) {
	return func() (net.Conn, error) { return s.dial(ctx) }
}

// covers F5 (review of the sweep fixes) — a generation says it has ended
// once its process's wait returned, whether xbind retired it or it
// crashed; before that, and for one the runner didn't start, it hasn't.
func TestGenEndedWithItsProcess(t *testing.T) {
	inst := &instance{waitCh: make(chan struct{})}
	g := Gen{inst}
	if g.Ended() || (Gen{}).Ended() || (Gen{&instance{}}).Ended() {
		t.Fatal("ended before its process did")
	}
	close(inst.waitCh)
	if !g.Ended() || g.Retired() {
		t.Fatalf("after its process's end: ended %v, retired %v (a crash is no retirement)", g.Ended(), g.Retired())
	}
}
