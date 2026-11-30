//go:build linux && integration

package sandbox

import (
	"bufio"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// covers the fuse-overlayfs root wedge (fuseroot_linux.go) — a regular file
// created directly in `/` of a fuse-overlayfs root used to wedge the server
// for good: rooted in its own mount, it walked that mount for
// /proc/self/fd/… while serving the write, and waited on itself. Under the
// daemonizing mount (terminals, backends) and the watched one with NoFollow
// (tile sandboxes): the entry writes /x and reads it back, the write lands in
// the upper, a child still gets a user namespace of its own (the sandbox's
// root is the top of its mount namespace, not a chroot, which the kernel
// would refuse it), and fuse-overlayfs's root is a tmpfs holding only /proc:
// neither the FUSE mount it serves nor the host's tree.
func TestFuseRootCreateInRoot(t *testing.T) {
	if !Available() {
		t.Skip("unprivileged user namespaces unavailable")
	}
	fuse := os.Getenv("XBIN_FUSE_OVERLAYFS")
	if !isExecutable(fuse) {
		fuse, _ = filepath.Abs("../../bin/fuse-overlayfs")
	}
	if !isExecutable(fuse) {
		fuse, _ = exec.LookPath("fuse-overlayfs")
	}
	if !isExecutable(fuse) {
		t.Skip("no fuse-overlayfs (make fuse-overlayfs, XBIN_FUSE_OVERLAYFS or PATH)")
	}
	t.Setenv("XBIN_FUSE_OVERLAYFS", fuse)
	for _, v := range []struct {
		name            string
		watch, noFollow bool
	}{{"daemonized", false, false}, {"watched", true, true}} {
		t.Run(v.name, func(t *testing.T) {
			_, lower, upper, work := probeRoot(t)
			fac, child, err := NewFactory()
			if err != nil {
				t.Fatal(err)
			}
			defer fac.Close()
			spec := probeSpec(lower, upper, work, "write:/x", "read:/x", "userns")
			spec.Agent, spec.FuseWatch, spec.NoFollow = child, v.watch, v.noFollow
			cmd, _, buf := startSpec(t, spec)
			// A wedged root holds a thread of PID 1 in a request fuse-overlayfs
			// took: only killing the server frees it.
			fuse := 0
			defer func() {
				if fuse != 0 {
					_ = unix.Kill(fuse, unix.SIGKILL)
				}
				_ = cmd.Process.Kill()
				_ = cmd.Wait()
			}()
			for deadline := time.Now().Add(10 * time.Second); fuse == 0 && time.Now().Before(deadline); {
				if fuse = childNamed(t, cmd.Process.Pid, "fuse-overlayfs"); fuse == 0 {
					time.Sleep(10 * time.Millisecond)
				}
			}
			if fuse == 0 {
				t.Fatalf("no fuse-overlayfs under the init (pid %d)\n%s", cmd.Process.Pid, buf.Bytes())
			}

			c, err := fac.Dial()
			if err != nil {
				t.Fatalf("dial: %v\n%s", err, buf.Bytes())
			}
			defer c.Close()
			_ = c.SetDeadline(time.Now().Add(20 * time.Second))
			var r agentReport
			if err := json.NewDecoder(bufio.NewReader(c)).Decode(&r); err != nil {
				t.Fatalf("no report (a file created in / wedged fuse-overlayfs?): %v\n%s", err, buf.Bytes())
			}
			for op, want := range map[string]string{"write:/x": "ok", "read:/x": "w", "userns": "ok"} {
				if got := r.Ops[op]; got != want {
					t.Errorf("%s: %q, want %q", op, got, want)
				}
			}
			if b, err := os.ReadFile(filepath.Join(upper, "x")); err != nil || string(b) != "w" {
				t.Errorf("the upper's x: %q %v", b, err)
			}
			// Daemonized, the fuse-overlayfs found above may have been the
			// foreground one, which exits once the mount is up (the init waits
			// for it before the agent runs): the server is the one left now.
			if f := childNamed(t, cmd.Process.Pid, "fuse-overlayfs"); f != 0 {
				fuse = f
			}

			var st unix.Statfs_t
			proc := func(pid int, p string) string { return filepath.Join("/proc", strconv.Itoa(pid), p) }
			if err := unix.Statfs(proc(cmd.Process.Pid, "root")+"/", &st); err != nil || st.Type != fuseMagic {
				t.Errorf("the sandbox's root: statfs type %#x %v, want FUSE", st.Type, err)
			}
			if err := unix.Statfs(proc(fuse, "root")+"/", &st); err != nil || st.Type != unix.TMPFS_MAGIC {
				t.Errorf("fuse-overlayfs's root: statfs type %#x %v, want a tmpfs", st.Type, err)
			}
			ents, err := os.ReadDir(proc(fuse, "root"))
			if err != nil || len(ents) != 1 || ents[0].Name() != "proc" {
				t.Errorf("fuse-overlayfs's root holds %v (%v), want only proc", ents, err)
			}
			if err := unix.Statfs(proc(fuse, "root/proc")+"/", &st); err != nil || st.Type != unix.PROC_SUPER_MAGIC {
				t.Errorf("fuse-overlayfs's /proc: statfs type %#x %v, want proc", st.Type, err)
			}
			var root, cwd unix.Stat_t
			if unix.Stat(proc(fuse, "root")+"/", &root) != nil || unix.Stat(proc(fuse, "cwd")+"/", &cwd) != nil ||
				root.Dev != cwd.Dev || root.Ino != cwd.Ino {
				t.Errorf("fuse-overlayfs's cwd (%d:%d) isn't its root (%d:%d)", cwd.Dev, cwd.Ino, root.Dev, root.Ino)
			}
		})
	}
}

// covers D274 — the root's FUSE server outlives a service manager's stop
// signal (systemd's KillMode=control-group sends SIGTERM to every process
// of xbind's unit at once): fuse-overlayfs starts with SIGTERM ignored
// (startStopProof) and keeps it so, under the daemonizing mount (terminals,
// backends) and the watched one (tile sandboxes); the entry's signals are
// as they always were. SIGTERM to the server, and the sandbox
// still writes and reads its root. Through v0.3.88 fuse-overlayfs exited on
// it: everything the sandbox did with its root from then on failed with
// "transport endpoint is not connected" while xbind was still stopping it.
func TestFuseRootOutlivesAStopSignal(t *testing.T) {
	if !Available() {
		t.Skip("unprivileged user namespaces unavailable")
	}
	fuse := os.Getenv("XBIN_FUSE_OVERLAYFS")
	if !isExecutable(fuse) {
		fuse, _ = filepath.Abs("../../bin/fuse-overlayfs")
	}
	if !isExecutable(fuse) {
		fuse, _ = exec.LookPath("fuse-overlayfs")
	}
	if !isExecutable(fuse) {
		t.Skip("no fuse-overlayfs (make fuse-overlayfs, XBIN_FUSE_OVERLAYFS or PATH)")
	}
	t.Setenv("XBIN_FUSE_OVERLAYFS", fuse)
	ignores := func(pid int, sig unix.Signal) bool {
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
		t.Fatalf("no SigIgn for pid %d", pid)
		return false
	}
	for _, v := range []struct {
		name            string
		watch, noFollow bool
	}{{"daemonized", false, false}, {"watched", true, true}} {
		t.Run(v.name, func(t *testing.T) {
			_, lower, upper, work := probeRoot(t)
			fac, child, err := NewFactory()
			if err != nil {
				t.Fatal(err)
			}
			defer fac.Close()
			spec := probeSpec(lower, upper, work, "write:/x", "read:/x", "again")
			spec.Agent, spec.FuseWatch, spec.NoFollow = child, v.watch, v.noFollow
			cmd, _, buf := startSpec(t, spec)
			defer func() {
				_ = cmd.Process.Kill()
				_ = cmd.Wait()
			}()
			report := func() agentReport {
				t.Helper()
				c, err := fac.Dial()
				if err != nil {
					t.Fatalf("dial: %v\n%s", err, buf.Bytes())
				}
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(20 * time.Second))
				var r agentReport
				if err := json.NewDecoder(bufio.NewReader(c)).Decode(&r); err != nil {
					t.Fatalf("no report: %v\n%s", err, buf.Bytes())
				}
				return r
			}
			if r := report(); r.Ops["write:/x"] != "ok" || r.Ops["read:/x"] != "w" {
				t.Fatalf("before the signal: %v\n%s", r.Ops, buf.Bytes())
			}
			// the server: the one left once the mount is up (daemonized, the
			// foreground one has exited by now)
			server := childNamed(t, cmd.Process.Pid, "fuse-overlayfs")
			if server == 0 {
				t.Fatalf("no fuse-overlayfs under the init (pid %d)", cmd.Process.Pid)
			}
			if !ignores(server, unix.SIGTERM) {
				t.Errorf("fuse-overlayfs (pid %d) does not ignore SIGTERM", server)
			}
			// (a Go entry installs its own SIGTERM handler whatever it
			// inherits: TestStartStopProof checks that one with a shell)
			if ignores(cmd.Process.Pid, unix.SIGHUP) || ignores(cmd.Process.Pid, unix.SIGINT) {
				t.Errorf("the entry (pid %d) starts with SIGHUP or SIGINT ignored", cmd.Process.Pid)
			}
			if err := unix.Kill(server, unix.SIGTERM); err != nil {
				t.Fatal(err)
			}
			time.Sleep(200 * time.Millisecond) // what an exit on it would take
			if r := report(); r.Ops["write:/x"] != "ok" || r.Ops["read:/x"] != "w" {
				t.Errorf("after SIGTERM to fuse-overlayfs the root answers %v, want write ok and read w", r.Ops)
			}
		})
	}
}
