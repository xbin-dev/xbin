//go:build linux && integration

// Run with: go test -tags=integration -run '^TestHold' ./internal/sandbox/
// Needs user namespaces and an unpacked rootfs (XBIN_TEST_ROOTFS, or the
// repo's .rootfs); skips otherwise. The fuse flavour needs fuse-overlayfs
// (XBIN_FUSE_OVERLAYFS, bin/, PATH).
package sandbox

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func holdRootfs(t *testing.T) string {
	t.Helper()
	fs := os.Getenv("XBIN_TEST_ROOTFS")
	if fs == "" {
		fs, _ = filepath.Abs("../../.rootfs")
	}
	if _, err := os.Stat(filepath.Join(fs, "bin/sh")); err != nil || !Available() {
		// (where the prerequisites are REQUIRED — make homes-check, CI's
		// homes job — a machine that cannot run the test fails it)
		const why = "no rootfs with sh (XBIN_TEST_ROOTFS), or no user namespaces"
		if os.Getenv("XBIN_E2E_REQUIRE") == "1" {
			t.Fatalf("XBIN_E2E_REQUIRE=1 and this machine can't run the test: %s", why)
		}
		t.Skip(why)
	}
	return fs
}

// holdFlavours are the flavours this host can mount: the kernel's always,
// fuse-overlayfs where there is one.
func holdFlavours() map[string]string {
	fl := map[string]string{HoldKernel: ""}
	if p := fuseOverlayfsPath(); p != "" {
		fl[HoldFuse] = p
	}
	return fl
}

// holdDirs makes a lower with two files and a directory, and an empty layer.
func holdDirs(t *testing.T) (lower, upper, work string) {
	t.Helper()
	dir := t.TempDir()
	lower, upper, work = filepath.Join(dir, "lower"), filepath.Join(dir, "layer", "upper"), filepath.Join(dir, "layer", "work")
	for _, d := range []string{filepath.Join(lower, "d"), upper, work} {
		mkdir(t, d)
	}
	for name, body := range map[string]string{"a": "real-a\n", "d/f": "real-f\n"} {
		if err := os.WriteFile(filepath.Join(lower, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(work, "work"), 0o700) }) // the kernel overlay's own, mode 000
	return
}

// holdRun runs script in a sandbox over rootfs with a clone of hd's overlay
// at /home/h, and returns what it printed.
func holdRun(t *testing.T, rootfs string, hd *Hold, lower, script string) string {
	t.Helper()
	f, err := hd.Mount()
	if err != nil {
		t.Fatalf("clone: %v", err)
	}
	spec := &Spec{
		Lower: []string{rootfs},
		Binds: []Bind{{Src: lower, Dst: "/home/h", Mount: f}},
		Entry: "/bin/sh", Argv: []string{"sh", "-c", script},
		Env:     []string{"PATH=" + RootfsPATH, "HOME=/home/h"},
		HostUID: os.Getuid(), HostGID: os.Getgid(),
		NoFollow: true, FollowBase: true, MountGuard: true,
	}
	cmd, h, err := Launch(spec)
	if err != nil {
		f.Close()
		t.Fatalf("launch: %v", err)
	}
	defer h.Cleanup()
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		f.Close()
		t.Fatalf("start: %v", err)
	}
	f.Close() // the init holds its own
	if err := h.SetupUserns(); err != nil {
		t.Fatalf("userns: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(60 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("the sandbox did not end:\n%s", out.String())
	}
	return out.String()
}

// One overlay, two sandboxes: each sees the lower's files and the other's
// writes; the lower is never written; the upper holds the writes; a
// directory of the lower renames (fuse) or moves by copy (kernel).
func TestHoldClones(t *testing.T) {
	rootfs := holdRootfs(t)
	for name, fuse := range holdFlavours() {
		t.Run(name, func(t *testing.T) {
			lower, upper, work := holdDirs(t)
			hd, err := StartHold(HoldSpec{Lower: lower, Upper: upper, Work: work, Fuse: fuse}, os.Getuid(), os.Getgid())
			if err != nil {
				t.Fatalf("start the hold: %v", err)
			}
			defer hd.Close()
			if hd.Flavour() != name {
				t.Fatalf("flavour %q, want %q", hd.Flavour(), name)
			}
			one := holdRun(t, rootfs, hd, lower, `cd ~ && cat a d/f && echo new > b && echo more >> a && mkdir -p .claude && echo hook > .claude/settings.json && mv d d2 && ls -a && stat -c '%u %a' . b`)
			for _, want := range []string{"real-a", "real-f", "d2", ".claude", "0 644"} {
				if !strings.Contains(one, want) {
					t.Fatalf("first sandbox: no %q in\n%s", want, one)
				}
			}
			two := holdRun(t, rootfs, hd, lower, `cd ~ && cat a b .claude/settings.json d2/f; test -e d || echo d-''gone; echo x > /home/h/c`)
			for _, want := range []string{"real-a", "more", "new", "hook", "real-f", "d-gone"} {
				if !strings.Contains(two, want) {
					t.Fatalf("second sandbox: no %q in\n%s", want, two)
				}
			}
			// the lower is as it was
			if b, _ := os.ReadFile(filepath.Join(lower, "a")); string(b) != "real-a\n" {
				t.Fatalf("the lower's file changed: %q", b)
			}
			ents, _ := os.ReadDir(lower)
			if len(ents) != 2 {
				t.Fatalf("the lower's entries changed: %v", ents)
			}
			// the upper holds the writes, owned by this user (root in the sandbox)
			for _, f := range []string{"a", "b", "c", ".claude/settings.json"} {
				fi, err := os.Stat(filepath.Join(upper, f))
				if err != nil {
					t.Fatalf("the upper lacks %s: %v", f, err)
				}
				if uid := fi.Sys().(*syscall.Stat_t).Uid; int(uid) != os.Getuid() {
					t.Errorf("%s in the upper is uid %d, want %d", f, uid, os.Getuid())
				}
			}
			pid := hd.cmd.Process.Pid
			hd.Close()
			select {
			case <-hd.Done():
			default:
				t.Fatal("Close returned before the hold was gone")
			}
			if err := syscall.Kill(pid, 0); err == nil {
				t.Fatalf("the hold's process %d is still there", pid)
			}
			if _, err := hd.Mount(); err == nil {
				t.Fatal("a clone from a closed hold")
			}
			holdNoMounts(t, filepath.Dir(lower))
		})
	}
}

// holdNoMounts fails when this mount namespace holds a mount under dir:
// a hold mounts nothing where the host sees it.
func holdNoMounts(t *testing.T, dir string) {
	t.Helper()
	b, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.Contains(line, dir) {
			t.Fatalf("a mount under %s is visible on the host: %s", dir, line)
		}
	}
}

// A hold that cannot mount says why, and leaves nothing running; a Mount
// bind without its mount, or outside a NoFollow root, never becomes a bind
// of its source.
func TestHoldFailsClosed(t *testing.T) {
	rootfs := holdRootfs(t)
	lower, upper, work := holdDirs(t)
	for _, c := range []struct{ name, fuse, want string }{
		{"fuse-overlayfs missing", "/nonexistent/fuse-overlayfs", "start fuse-overlayfs"},
		{"fuse-overlayfs dies", "/bin/false", "it exited before serving the overlay"},
	} {
		t.Run(c.name, func(t *testing.T) {
			start := time.Now()
			hd, err := StartHold(HoldSpec{Lower: lower, Upper: upper, Work: work, Fuse: c.fuse}, os.Getuid(), os.Getgid())
			if err == nil {
				hd.Close()
				t.Fatal("the hold started")
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Fatalf("error %q, want %q in it", err, c.want)
			}
			if d := time.Since(start); d > 20*time.Second {
				t.Fatalf("the refusal took %v", d)
			}
		})
	}
	t.Run("no lower", func(t *testing.T) {
		if hd, err := StartHold(HoldSpec{Lower: filepath.Join(lower, "nope"), Upper: upper, Work: work}, os.Getuid(), os.Getgid()); err == nil {
			hd.Close()
			t.Fatal("the hold started over a lower that isn't there")
		} else if !strings.Contains(err.Error(), "bind the lower layer") {
			t.Fatalf("error %q", err)
		}
	})
	t.Run("a mount bind needs NoFollow", func(t *testing.T) {
		hd, err := StartHold(HoldSpec{Lower: lower, Upper: upper, Work: work}, os.Getuid(), os.Getgid())
		if err != nil {
			t.Fatal(err)
		}
		defer hd.Close()
		f, err := hd.Mount()
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		_, _, err = Launch(&Spec{Lower: []string{rootfs}, Binds: []Bind{{Src: lower, Dst: "/home/h", Mount: f}}, Entry: "/bin/sh",
			HostUID: os.Getuid(), HostGID: os.Getgid()})
		if err == nil || !strings.Contains(err.Error(), "NoFollow") {
			t.Fatalf("launch without NoFollow: %v", err)
		}
	})
	t.Run("a dead hold's clone is refused, not replaced by the source", func(t *testing.T) {
		hd, err := StartHold(HoldSpec{Lower: lower, Upper: upper, Work: work}, os.Getuid(), os.Getgid())
		if err != nil {
			t.Fatal(err)
		}
		f, err := hd.Mount()
		if err != nil {
			t.Fatal(err)
		}
		f.Close() // the sandbox gets a closed file: the init must fail, never bind Src
		spec := &Spec{Lower: []string{rootfs}, Binds: []Bind{{Src: lower, Dst: "/home/h", Mount: f}},
			Entry: "/bin/sh", Argv: []string{"sh", "-c", "echo RAN-''IT > /home/h/planted"},
			HostUID: os.Getuid(), HostGID: os.Getgid(), NoFollow: true, FollowBase: true}
		hd.Close()
		cmd, h, err := Launch(spec)
		if err == nil {
			defer h.Cleanup()
			var out bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &out
			if err = cmd.Start(); err == nil {
				_ = h.SetupUserns()
				err = cmd.Wait()
			}
			if err == nil {
				t.Fatalf("the sandbox ran without its mount:\n%s", out.String())
			}
		}
		if _, serr := os.Stat(filepath.Join(lower, "planted")); serr == nil {
			t.Fatal("the source was bound in the mount's place: the lower was written")
		}
	})
}

// Fifty holds started and ended leave no process and no mount, and each
// start finds the layer the last one left.
func TestHoldCycles(t *testing.T) {
	rootfs := holdRootfs(t)
	for name, fuse := range holdFlavours() {
		t.Run(name, func(t *testing.T) {
			lower, upper, work := holdDirs(t)
			n := 50
			if testing.Short() {
				n = 5
			}
			var pids []int
			for i := 0; i < n; i++ {
				hd, err := StartHold(HoldSpec{Lower: lower, Upper: upper, Work: work, Fuse: fuse}, os.Getuid(), os.Getgid())
				if err != nil {
					t.Fatalf("cycle %d: %v", i, err)
				}
				pids = append(pids, hd.cmd.Process.Pid)
				if i%10 == 0 { // a sandbox on it now and then: the layer carries over
					out := holdRun(t, rootfs, hd, lower, fmt.Sprintf("cat ~/n 2>/dev/null; echo %d > ~/n", i))
					if want := fmt.Sprint(i - 10); i > 0 && !strings.Contains(out, want) {
						t.Fatalf("cycle %d: the layer lost the last write (want %s):\n%s", i, want, out)
					}
				}
				hd.Close()
			}
			for _, pid := range pids {
				if err := syscall.Kill(pid, 0); err == nil {
					t.Fatalf("hold %d is still running", pid)
				}
			}
			holdNoMounts(t, filepath.Dir(lower))
		})
	}
}

// A request that fails ENDS the hold, and an answer is only ever taken for
// the request it names: a late answer can never be handed out as the
// answer to a later request.
func TestHoldRequestThatFailsEndsTheHold(t *testing.T) {
	holdRootfs(t)
	start := func(t *testing.T) *Hold {
		lower, upper, work := holdDirs(t)
		hd, err := StartHold(HoldSpec{Lower: lower, Upper: upper, Work: work}, os.Getuid(), os.Getgid())
		if err != nil {
			t.Fatalf("start the hold: %v", err)
		}
		t.Cleanup(hd.Close)
		return hd
	}
	ended := func(t *testing.T, hd *Hold) {
		t.Helper()
		select {
		case <-hd.Done():
		case <-time.After(10 * time.Second):
			t.Fatal("the hold was not ended")
		}
		if f, err := hd.Mount(); err == nil {
			f.Close()
			t.Fatal("a clone from a hold whose request failed")
		} else if !strings.Contains(err.Error(), "the hold was ended") {
			t.Fatalf("the later request's error: %v", err)
		}
	}
	fds := func() int {
		ents, err := os.ReadDir("/proc/self/fd")
		if err != nil {
			t.Fatal(err)
		}
		return len(ents)
	}
	short := func(t *testing.T, d time.Duration) {
		old := holdWait
		holdWait = d
		t.Cleanup(func() { holdWait = old })
	}
	// A clone that is not answered in time is given up — the hold, and the
	// sessions on it, go on — and its answer, when it comes after all, is
	// nobody's: the next request gets ITS OWN answer, and the late clone is
	// closed, not kept and not handed out.
	t.Run("a clone that is answered late", func(t *testing.T) {
		hd := start(t)
		f, err := hd.Mount()
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
		before := fds()
		short(t, 300*time.Millisecond)
		pid := hd.cmd.Process.Pid
		if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil { // it answers nothing, for now
			t.Fatal(err)
		}
		defer syscall.Kill(pid, syscall.SIGCONT)
		began := time.Now()
		f, err = hd.Mount()
		if err == nil {
			f.Close()
			t.Fatal("a clone from a hold that did not answer")
		}
		if !errors.Is(err, ErrHoldSlow) || strings.Contains(err.Error(), "the hold was ended") {
			t.Fatalf("the timed-out clone's error: %v", err)
		}
		if took := time.Since(began); took > 5*time.Second {
			t.Fatalf("the request took %s to give up (its bound is %s)", took, holdWait)
		}
		select {
		case <-hd.Done():
			t.Fatal("a slow clone ended the hold — and with it every session on it")
		default:
		}
		// the hold wakes up and answers the request nobody waits for
		holdWait = 30 * time.Second
		if err := syscall.Kill(pid, syscall.SIGCONT); err != nil {
			t.Fatal(err)
		}
		time.Sleep(200 * time.Millisecond) // (so the late answer is on the socket before the next request is)
		f, err = hd.Mount()
		if err != nil {
			t.Fatalf("the request after a late answer: %v", err)
		}
		if err := hd.checkClone(int(f.Fd()), rootMain); err != nil {
			t.Fatalf("the clone after a late answer: %v", err)
		}
		f.Close()
		hd.mu.Lock()
		left := len(hd.abandoned)
		hd.mu.Unlock()
		if left != 0 {
			t.Fatalf("%d abandoned requests are still waited for", left)
		}
		if now := fds(); now != before {
			t.Fatalf("%d descriptors open, %d before: the late answer's clone was kept", now, before)
		}
		select {
		case <-hd.Done():
			t.Fatal("the hold was ended")
		default:
		}
	})
	// A request that CHANGES the hold's state and is not answered in time
	// ends the hold: nobody knows what state it is in.
	t.Run("a state change that is not answered in time", func(t *testing.T) {
		hd := start(t)
		short(t, 300*time.Millisecond)
		pid := hd.cmd.Process.Pid
		if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
			t.Fatal(err)
		}
		defer syscall.Kill(pid, syscall.SIGCONT)
		hd.mu.Lock()
		_, fd, err := hd.request("m", true, holdChanges)
		hd.mu.Unlock()
		if err == nil || fd >= 0 || !strings.Contains(err.Error(), "the hold was ended") {
			t.Fatalf("a state change that timed out: fd %d, %v", fd, err)
		}
		// it is ended by the failure itself — not by the next request
		// finding a stale answer
		holdWait = 30 * time.Second
		ended(t, hd)
		if err := syscall.Kill(pid, 0); err == nil {
			t.Fatalf("the hold's process %d is still there", pid)
		}
	})
	// A hold that leaves clone after clone unanswered is not slow but
	// stuck: after a handful it is ended.
	t.Run("clones that are never answered", func(t *testing.T) {
		hd := start(t)
		short(t, 100*time.Millisecond)
		pid := hd.cmd.Process.Pid
		if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
			t.Fatal(err)
		}
		defer syscall.Kill(pid, syscall.SIGCONT)
		for i := 0; i < holdAbandonMax; i++ {
			if _, err := hd.Mount(); !errors.Is(err, ErrHoldSlow) || strings.Contains(err.Error(), "the hold was ended") {
				t.Fatalf("slow clone %d: %v", i+1, err)
			}
		}
		if _, err := hd.Mount(); err == nil || !strings.Contains(err.Error(), "the hold was ended") {
			t.Fatalf("slow clone %d: %v — the hold is kept however many requests it leaves unanswered", holdAbandonMax+1, err)
		}
		holdWait = 30 * time.Second
		ended(t, hd)
	})
	t.Run("an answer to another request", func(t *testing.T) {
		hd := start(t)
		// a request the hold answers that Mount never made: its answer is
		// waiting on the socket when Mount sends its own
		if _, err := hd.sock.Write([]byte("77 m")); err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
		f, err := hd.Mount()
		if err == nil {
			f.Close()
			t.Fatal("Mount took the answer to another request for its own")
		}
		if !strings.Contains(err.Error(), `answered request 1 with "77 ok"`) {
			t.Fatalf("the error: %v", err)
		}
		ended(t, hd)
	})
	t.Run("a request the hold refuses is no failure", func(t *testing.T) {
		hd := start(t)
		for _, req := range []string{"x", "m own", "raw", "o {}"} { // (a stack's requests are not a hold of one overlay's)
			hd.mu.Lock()
			_, fd, err := hd.request(req, false, holdChanges)
			hd.mu.Unlock()
			if err == nil || fd >= 0 || !strings.Contains(err.Error(), "unknown request") {
				t.Fatalf("request %q: fd %d, %v", req, fd, err)
			}
		}
		f, err := hd.Mount()
		if err != nil {
			t.Fatalf("the hold after a refusal: %v", err)
		}
		f.Close()
	})
	t.Run("a mount that is not this hold's overlay", func(t *testing.T) {
		a, b := start(t), start(t)
		fa, err := a.Mount()
		if err != nil {
			t.Fatal(err)
		}
		defer fa.Close()
		fb, err := b.Mount()
		if err != nil {
			t.Fatal(err)
		}
		defer fb.Close()
		if err := a.checkClone(int(fa.Fd()), rootMain); err != nil {
			t.Fatalf("its own clone: %v", err)
		}
		if err := a.checkClone(int(fb.Fd()), rootMain); err == nil || !strings.Contains(err.Error(), "another mount than was asked for") {
			t.Fatalf("another hold's overlay: %v", err)
		}
		if err := a.checkClone(int(fa.Fd()), rootOverlay("own")); err == nil || !strings.Contains(err.Error(), "never said it has") {
			t.Fatalf("a mount the hold never named: %v", err)
		}
		dir, err := os.Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		defer dir.Close()
		if err := a.checkClone(int(dir.Fd()), rootMain); err == nil || !strings.Contains(err.Error(), "another mount than was asked for") {
			t.Fatalf("a directory that is no overlay: %v", err)
		}
	})
}

// descendants are the processes below pid whose command name is comm.
func descendants(t *testing.T, pid int, comm string) []int {
	t.Helper()
	parent := map[int]int{}
	name := map[int]string{}
	stats, _ := filepath.Glob("/proc/[0-9]*/stat")
	for _, st := range stats {
		b, err := os.ReadFile(st)
		if err != nil {
			continue
		}
		// "pid (comm) state ppid …" — comm may hold spaces and brackets
		open, shut := bytes.IndexByte(b, '('), bytes.LastIndexByte(b, ')')
		if open < 0 || shut < open {
			continue
		}
		var p, pp int
		var state string
		if _, err := fmt.Sscan(string(b[:open]), &p); err != nil {
			continue
		}
		if _, err := fmt.Sscan(string(b[shut+1:]), &state, &pp); err != nil {
			continue
		}
		parent[p], name[p] = pp, string(b[open+1:shut])
	}
	var out []int
	for p := range parent {
		if name[p] != comm {
			continue
		}
		for q := parent[p]; q > 1; q = parent[q] {
			if q == pid {
				out = append(out, p)
				break
			}
		}
	}
	return out
}

// xbind's own process is never held by a server that has stopped
// answering (the review's M-1). With fuse-overlayfs stopped, a clone is
// still handed out — the init clones a mount, the kernel names its root,
// and neither asks the server anything — and Mount returns at once; it
// used to ask the clone fstatfs and fstat, which a stopped fuse-overlayfs
// never answers: Mount, and whatever lock its caller held, hung until the
// server was killed. With the hold's own init stopped, Mount gives up
// within its bound and the hold is kept.
func TestHoldServerThatHasStopped(t *testing.T) {
	holdRootfs(t)
	// bounded runs fn and fails if it does not return: the very thing the
	// test is about, so a hang here is the bug, unstuck by release
	bounded := func(t *testing.T, what string, within time.Duration, release func(), fn func() error) (error, time.Duration) {
		t.Helper()
		done := make(chan error, 1)
		began := time.Now()
		go func() { done <- fn() }()
		select {
		case err := <-done:
			return err, time.Since(began)
		case <-time.After(within):
			release()
			<-done
			t.Fatalf("%s did not return within %s: xbind was held by a server that does not answer", what, within)
			return nil, 0
		}
	}
	for name, fuse := range holdFlavours() {
		t.Run(name, func(t *testing.T) {
			lower, upper, work := holdDirs(t)
			hd, err := StartHold(HoldSpec{Lower: lower, Upper: upper, Work: work, Fuse: fuse}, os.Getuid(), os.Getgid())
			if err != nil {
				t.Fatalf("start the hold: %v", err)
			}
			t.Cleanup(hd.Close)
			f, err := hd.Mount()
			if err != nil {
				t.Fatal(err)
			}
			f.Close()
			old := holdWait
			holdWait = 2 * time.Second
			defer func() { holdWait = old }()

			if fuse != "" {
				servers := descendants(t, hd.cmd.Process.Pid, "fuse-overlayfs")
				if len(servers) != 1 {
					t.Fatalf("the hold's fuse-overlayfs: %v", servers)
				}
				srv := servers[0]
				if err := syscall.Kill(srv, syscall.SIGSTOP); err != nil {
					t.Fatal(err)
				}
				cont := func() { _ = syscall.Kill(srv, syscall.SIGCONT) }
				defer cont()
				var got *os.File
				err, took := bounded(t, "Mount with fuse-overlayfs stopped", 20*time.Second, cont, func() error {
					var err error
					got, err = hd.Mount()
					return err
				})
				if err != nil {
					t.Fatalf("a clone with fuse-overlayfs stopped: %v (after %s)", err, took)
				}
				// the check itself, again and by itself: answered by the kernel
				err, took = bounded(t, "checkClone with fuse-overlayfs stopped", 20*time.Second, cont, func() error {
					return hd.checkClone(int(got.Fd()), rootMain)
				})
				if err != nil {
					t.Fatalf("checkClone with fuse-overlayfs stopped: %v", err)
				}
				t.Logf("fuse-overlayfs stopped: Mount and its check returned (the check in %s)", took)
				got.Close()
				cont()
			}

			// the hold's own init stopped: no answer at all
			pid := hd.cmd.Process.Pid
			if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
				t.Fatal(err)
			}
			cont := func() { _ = syscall.Kill(pid, syscall.SIGCONT) }
			defer cont()
			err, took := bounded(t, "Mount with the hold stopped", 20*time.Second, cont, func() error {
				f, err := hd.Mount()
				if err == nil {
					f.Close()
				}
				return err
			})
			if !errors.Is(err, ErrHoldSlow) || took > 10*time.Second {
				t.Fatalf("Mount with the hold stopped: %v after %s (its bound is %s)", err, took, holdWait)
			}
			cont()
			holdWait = old
			f, err = hd.Mount()
			if err != nil {
				t.Fatalf("the hold once it answers again: %v", err)
			}
			f.Close()
		})
	}
}

// The private tmpfs an init builds its root in is mounted on a directory
// of its own making, with a name nobody knows beforehand, and that
// directory is gone again once the init has left the host's tree: a file
// someone else put at the old fixed names stops nothing, and nothing is
// left in the temp directory — by a hold, by a sandbox, or by a start that
// fails.
func TestBaseDirectoryIsPrivate(t *testing.T) {
	rootfs := holdRootfs(t)
	lower, upper, work := holdDirs(t)
	tmp := filepath.Join(t.TempDir(), "tmp")
	mkdir(t, tmp)
	for _, name := range []string{"bxhold.1", "bxroot.1"} { // every init is pid 1 of its namespace
		if err := os.WriteFile(filepath.Join(tmp, name), []byte("someone else's\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TMPDIR", tmp)
	left := func(when string) {
		t.Helper()
		ents, err := os.ReadDir(tmp)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, e := range ents {
			names = append(names, e.Name())
		}
		if strings.Join(names, " ") != "bxhold.1 bxroot.1" {
			t.Fatalf("%s: the temp directory holds %v", when, names)
		}
		for _, name := range names {
			if b, _ := os.ReadFile(filepath.Join(tmp, name)); string(b) != "someone else's\n" {
				t.Fatalf("%s: %s was changed: %q", when, name, b)
			}
		}
	}
	for name, fuse := range holdFlavours() {
		hd, err := StartHold(HoldSpec{Lower: lower, Upper: upper, Work: work, Fuse: fuse}, os.Getuid(), os.Getgid())
		if err != nil {
			t.Fatalf("%s: a hold beside a file at the old name: %v", name, err)
		}
		left(name + ": with the hold up")
		out := holdRun(t, rootfs, hd, lower, `cat ~/a && echo SANDBOX-''RAN`)
		if !strings.Contains(out, "SANDBOX-RAN") || !strings.Contains(out, "real-a") {
			t.Fatalf("%s: a sandbox beside a file at the old name:\n%s", name, out)
		}
		left(name + ": after a sandbox")
		hd.Close()
		left(name + ": after the hold")
	}
	// starts that fail leave nothing either
	if hd, err := StartHold(HoldSpec{Lower: filepath.Join(lower, "nope"), Upper: upper, Work: work}, os.Getuid(), os.Getgid()); err == nil {
		hd.Close()
		t.Fatal("a hold over a lower that is not there")
	}
	left("after a hold that failed to start")
	spec := &Spec{Lower: []string{rootfs}, Binds: []Bind{{Src: filepath.Join(lower, "nope"), Dst: "/mnt/x"}},
		Entry: "/bin/sh", Argv: []string{"sh", "-c", "true"}, HostUID: os.Getuid(), HostGID: os.Getgid()}
	cmd, h, err := Launch(spec)
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_ = h.SetupUserns()
	if err := cmd.Wait(); err == nil {
		t.Fatal("a sandbox with a bind of nothing started")
	}
	h.Cleanup()
	left("after a sandbox that failed to start")
}

// initChildren are this process's children that are a sandbox's init.
func initChildren(t *testing.T) []int {
	t.Helper()
	var out []int
	tasks, _ := filepath.Glob(fmt.Sprintf("/proc/%d/task/*/children", os.Getpid()))
	for _, task := range tasks {
		b, _ := os.ReadFile(task)
		for _, f := range strings.Fields(string(b)) {
			var pid int
			if _, err := fmt.Sscan(f, &pid); err != nil {
				continue
			}
			if cmd, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid)); bytes.Contains(cmd, []byte(InitArg)) {
				out = append(out, pid)
			}
		}
	}
	return out
}

// With a base directory set, what a launch makes on the host — the spec
// file, the init's mount point — is made THERE, in a directory only this
// user can write, never in the temp directory; nothing of it stays. An
// init killed between making its mount point and leaving the host's tree
// leaves one EMPTY directory, which the next start's sweep removes. A
// base directory that is gone does not stop a launch.
func TestLaunchUsesTheBaseDirectory(t *testing.T) {
	rootfs := holdRootfs(t)
	lower, upper, work := holdDirs(t)
	tmp := filepath.Join(t.TempDir(), "tmp")
	mkdir(t, tmp)
	t.Setenv("TMPDIR", tmp)
	base := filepath.Join(t.TempDir(), "xbin-0a1b2c3d", "sbx")
	useBaseDir(t, base)
	fuseWas, fuseSet := os.LookupEnv("XBIN_FUSE_OVERLAYFS")

	for name, fuse := range holdFlavours() {
		hd, err := StartHold(HoldSpec{Lower: lower, Upper: upper, Work: work, Fuse: fuse}, os.Getuid(), os.Getgid())
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		// up: its init has pivoted, and its mount point is gone again
		if got := names(t, base); got != "" {
			t.Fatalf("%s: with the hold up the base directory holds %q", name, got)
		}
		out := holdRun(t, rootfs, hd, lower, `cat ~/a && echo SANDBOX-''RAN`)
		if !strings.Contains(out, "SANDBOX-RAN") {
			t.Fatalf("%s: a sandbox with a base directory:\n%s", name, out)
		}
		hd.Close()
		if got := names(t, base); got != "" {
			t.Fatalf("%s: the base directory holds %q after the hold and a sandbox", name, got)
		}
	}
	if got := names(t, tmp); got != "" {
		t.Fatalf("the temp directory was used though a base directory is set: %q", got)
	}

	// The spec file: made in the base directory, for this user alone, and
	// gone with the launch.
	spec := &Spec{Lower: []string{rootfs}, Entry: "/bin/sh", Argv: []string{"sh", "-c", "true"}, HostUID: os.Getuid(), HostGID: os.Getgid()}
	_, h, err := Launch(spec)
	if err != nil {
		t.Fatal(err)
	}
	made := names(t, base)
	if !baseSpecName.MatchString(made) {
		t.Fatalf("a launch's spec file: the base directory holds %q", made)
	}
	if fi, err := os.Lstat(filepath.Join(base, made)); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("the spec file: %v %v", fi, err)
	}
	if got := names(t, tmp); got != "" {
		t.Fatalf("a launch made %q in the temp directory though a base directory is set", got)
	}
	h.Cleanup()
	if got := names(t, base); got != "" {
		t.Fatalf("a launch that was never started left %q", got)
	}

	// An init killed in the window. fuse-overlayfs's stand-in never serves,
	// so the init waits — its mount point made, the host's tree not left —
	// until it is killed. Once for a hold, once for a sandbox's own root.
	stall := filepath.Join(t.TempDir(), "fuse-overlayfs")
	if err := os.WriteFile(stall, []byte("#!/bin/sh\nexec sleep 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		kind, prefix string
		start        func() error // starts it and returns once it has ended
	}{
		{"a hold", "bxhold.", func() error {
			hd, err := StartHold(HoldSpec{Lower: lower, Upper: upper, Work: work, Fuse: stall}, os.Getuid(), os.Getgid())
			if err == nil {
				hd.Close()
			}
			return err
		}},
		{"a sandbox", "bxroot.", func() error {
			cmd, h, err := Launch(&Spec{Lower: []string{rootfs}, Entry: "/bin/sh", Argv: []string{"sh", "-c", "true"}, HostUID: os.Getuid(), HostGID: os.Getgid()})
			if err != nil {
				return err
			}
			defer h.Cleanup()
			if err := cmd.Start(); err != nil {
				return err
			}
			if err := h.SetupUserns(); err != nil {
				_ = cmd.Process.Kill()
			}
			return cmd.Wait()
		}},
	} {
		before := map[int]bool{}
		for _, pid := range initChildren(t) {
			before[pid] = true
		}
		if c.prefix == "bxroot." {
			os.Setenv("XBIN_FUSE_OVERLAYFS", stall) // its root is then fuse-overlayfs's to mount (put back below)
		}
		ended := make(chan error, 1)
		go func() { ended <- c.start() }()
		deadline := time.Now().Add(20 * time.Second)
		var left string
		for {
			left = names(t, base)
			if strings.HasPrefix(left, c.prefix) && !strings.Contains(left, " ") {
				break // the mount point is made, and the spec file consumed
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s never made its mount point (the base directory holds %q)", c.kind, left)
			}
			time.Sleep(5 * time.Millisecond)
		}
		if !baseMountName.MatchString(left) {
			t.Fatalf("%s's mount point is named %q: the sweep would not take it", c.kind, left)
		}
		if got := names(t, tmp); got != "" {
			t.Fatalf("%s made %q in the temp directory though a base directory is set", c.kind, got)
		}
		killed := 0
		for _, pid := range initChildren(t) {
			if !before[pid] {
				if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
					t.Fatal(err)
				}
				killed++
			}
		}
		if killed != 1 {
			t.Fatalf("killed %d inits, want the one of %s", killed, c.kind)
		}
		select {
		case err := <-ended:
			if err == nil {
				t.Fatalf("%s whose init was killed started", c.kind)
			}
		case <-time.After(40 * time.Second):
			t.Fatalf("%s did not end after its init was killed", c.kind)
		}
		// what the crash left: that one directory, empty, a mount of nothing here
		if got := names(t, base); got != left {
			t.Fatalf("%s: after the kill the base directory holds %q, want %q", c.kind, got, left)
		}
		if got := names(t, filepath.Join(base, left)); got != "" {
			t.Fatalf("%s: the crashed init's mount point is not empty on the host: %q", c.kind, got)
		}
		holdNoMounts(t, base)
		// the next start: the sweep takes it
		if err := SetBaseDir(base); err != nil {
			t.Fatal(err)
		}
		if got := names(t, base); got != "" {
			t.Fatalf("%s: the sweep left %q", c.kind, got)
		}
	}
	if fuseSet {
		os.Setenv("XBIN_FUSE_OVERLAYFS", fuseWas)
	} else {
		os.Unsetenv("XBIN_FUSE_OVERLAYFS")
	}

	// The base directory gone while xbind runs: launches go on, in the
	// temp directory, and leave nothing there either.
	if err := os.Remove(base); err != nil { // (the test's own, empty)
		t.Fatal(err)
	}
	hd, err := StartHold(HoldSpec{Lower: lower, Upper: upper, Work: work}, os.Getuid(), os.Getgid())
	if err != nil {
		t.Fatalf("a hold after the base directory went: %v", err)
	}
	out := holdRun(t, rootfs, hd, lower, `echo SANDBOX-''RAN`)
	hd.Close()
	if !strings.Contains(out, "SANDBOX-RAN") {
		t.Fatalf("a sandbox after the base directory went:\n%s", out)
	}
	if launchBaseDir() != "" {
		t.Fatalf("launches still name the lost base directory %q", launchBaseDir())
	}
	if got := names(t, tmp); got != "" {
		t.Fatalf("the temp directory holds %q", got)
	}
}
