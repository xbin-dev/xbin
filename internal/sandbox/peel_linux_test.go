//go:build linux && integration

package sandbox

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// peelRun starts a sandbox laid out like a tile terminal's — a workspace
// bound read-only with a secret under a mask, the root's upper layer inside
// the workspace's own .xbin as a terminal's is — and runs the probe below in
// it. It returns what each of the probe's attempts said, and the workspace
// directory on the host.
func peelRun(t *testing.T, mutate func(*Spec)) (map[string]string, string) {
	t.Helper()
	if !Available() {
		t.Skip("unprivileged user namespaces unavailable")
	}
	dir := t.TempDir()
	lower := filepath.Join(dir, "lower")
	mkdir(t, lower)
	buildBin(t, filepath.Join(lower, "probe"), peelProbeSrc)
	for _, d := range []string{"mnt1", "mnt2", "mnt3", "mnt4", "empty", "ws"} {
		mkdir(t, filepath.Join(lower, d))
	}
	ws := filepath.Join(dir, "ws")
	layer := filepath.Join(ws, ".xbin", "term", "k")
	mkdir(t, filepath.Join(layer, "upper"))
	mkdir(t, filepath.Join(layer, "work"))
	mkdir(t, filepath.Join(ws, "apps", "mine"))
	mkdir(t, filepath.Join(ws, "apps", "other"))
	for p, body := range map[string]string{".xbin/token": "OWNER-TOKEN", "apps/other/main.go": "theirs", "xbin.json": "{}"} {
		if err := os.WriteFile(filepath.Join(ws, p), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	spec := &Spec{
		Lower: []string{lower}, Upper: filepath.Join(layer, "upper"), Work: filepath.Join(layer, "work"),
		Binds: []Bind{
			{Src: ws, Dst: "/ws", RO: true},
			{Dst: "/ws/.xbin", Mask: true, RO: true},
			{Src: filepath.Join(ws, "apps", "mine"), Dst: "/ws/apps/mine"},
		},
		Entry: "/probe", Argv: []string{"/probe"}, Env: []string{"PATH=/"}, Cwd: "/",
		HostUID: os.Getuid(), HostGID: os.Getgid(),
		MountGuard: true, NoFollow: true,
	}
	if mutate != nil {
		mutate(spec)
	}
	cmd, h, err := Launch(spec)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Cleanup()
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	err = cmd.Start()
	if err == nil {
		if err = h.SetupUserns(); err != nil {
			_ = cmd.Process.Kill()
		}
		if werr := cmd.Wait(); err == nil {
			err = werr
		}
	}
	out := buf.Bytes()
	if err != nil {
		if strings.Contains(err.Error(), "operation not permitted") {
			t.Skipf("sandbox creation denied by environment: %v\n%s", err, out)
		}
		t.Fatalf("sandbox run: %v\n%s", err, out)
	}
	res := map[string]string{}
	if err := json.Unmarshal(lastJSONLine(out), &res); err != nil {
		t.Fatalf("probe output not JSON: %v\n%s", err, out)
	}
	return res, ws
}

// TestTerminalMountTableIsFrozen: with the terminal guard and NO read guard
// (a kernel without Landlock), nothing a root shell can call shows what a
// mask covers, makes the read-only workspace writable, or reaches the
// secrets through the root's fuse-overlayfs. Each attempt is one that worked
// against the guard as it was before 2026-12-13 — the unguarded run below
// shows this kernel still lets them work.
func TestTerminalMountTableIsFrozen(t *testing.T) {
	res, ws := peelRun(t, nil)
	for k, v := range res {
		t.Logf("%-14s %s", k, v)
	}
	for _, k := range []string{"bind", "overlay", "fsopen", "rbind", "setattr-rw", "remount-rw", "peel-write", "clone-write", "fuse-fd", "fuse-ptrace", "tmpfs", "umount", "handle"} {
		if v := res[k]; strings.Contains(v, "OWNER-TOKEN") || strings.Contains(v, "WROTE") || v == "" {
			t.Errorf("%s got through the terminal guard: %q", k, v)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(ws, ".xbin", "token")); string(b) != "OWNER-TOKEN" {
		t.Errorf("the secret on the host is now %q", b)
	}
	for _, p := range []string{"planted", "apps/other/planted", ".xbin/planted"} {
		if _, err := os.Stat(filepath.Join(ws, p)); err == nil {
			t.Errorf("%s was written into the read-only workspace", p)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(ws, "xbin.json")); string(b) != "{}" {
		t.Errorf("the workspace's xbin.json was changed: %q", b)
	}
	// what a terminal is for still works
	if res["own-write"] != "ok" {
		t.Errorf("the terminal's own directory is not writable: %s", res["own-write"])
	}
	if res["propagation"] != "ok" {
		t.Errorf("a propagation change (unshare -m) is refused: %s", res["propagation"])
	}
	if res["direct"] != "hidden" {
		t.Errorf("the mask itself: %s", res["direct"])
	}
	if res["dev-fuse"] != "absent" && res["fuse-server"] != "none" {
		t.Errorf("/dev/fuse is still in a terminal's /dev: %s", res["dev-fuse"])
	}
}

// TestTerminalMountTricksWorkUnguarded is the control: the same probe in the
// same sandbox without the guard reads the secret. If a kernel refused these
// by itself, the test above would prove nothing there.
func TestTerminalMountTricksWorkUnguarded(t *testing.T) {
	res, _ := peelRun(t, func(s *Spec) { s.MountGuard = false })
	got := 0
	for _, k := range []string{"bind", "overlay", "fsopen", "peel-write", "setattr-rw", "fuse-fd"} {
		if strings.Contains(res[k], "OWNER-TOKEN") || strings.Contains(res[k], "WROTE") {
			got++
		}
		t.Logf("%-14s %s", k, res[k])
	}
	if got == 0 {
		t.Skip("this kernel refuses every one of the tricks by itself")
	}
	if !strings.Contains(res["bind"], "OWNER-TOKEN") {
		t.Errorf("a non-recursive bind no longer shows what a mask covers (%s): the probe needs another look", res["bind"])
	}
}

// TestReadGuardAloneAgainstTheTricks is the other layer by itself: the
// Landlock read guard with no terminal guard (the guard as it was before
// 2026-12-13 let the same calls through). Where the kernel has Landlock, no
// trick READS the secret — Landlock refuses a restricted process's mount(2)
// and its reach into the fuse-overlayfs outside its domain, and the files
// themselves through a mount it does not refuse. What Landlock does not
// refuse is logged, not asserted: it is why the mount table had to be
// frozen on these kernels too (mount_setattr has no Landlock hook, and the
// guard restricts reading only).
func TestReadGuardAloneAgainstTheTricks(t *testing.T) {
	if landlockABI() < 1 {
		t.Skip("this kernel has no Landlock")
	}
	res, ws := peelRun(t, func(s *Spec) {
		s.MountGuard = false
		s.ReadGuard = &ReadGuardSpec{Root: "/ws", SecretDirs: []string{".xbin"}}
	})
	for _, k := range []string{"bind", "overlay", "fsopen", "rbind", "umount", "fuse-fd", "fuse-ptrace", "setattr-rw", "remount-rw", "peel-write", "clone-write", "tmpfs", "handle"} {
		t.Logf("%-14s %s", k, res[k])
		if strings.Contains(res[k], "OWNER-TOKEN") {
			t.Errorf("%s read the secret past the read guard: %s", k, res[k])
		}
	}
	if b, _ := os.ReadFile(filepath.Join(ws, ".xbin", "token")); string(b) != "OWNER-TOKEN" {
		t.Errorf("the secret on the host is now %q", b)
	}
	for _, p := range []string{"planted", "apps/other/planted", ".xbin/planted"} {
		if _, err := os.Stat(filepath.Join(ws, p)); err == nil {
			t.Logf("with the read guard alone, %s was written into the read-only workspace", p)
		}
	}
}

const peelProbeSrc = `package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

func read(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return "read: " + err.Error()
	}
	return "READ " + string(b)
}

func write(p string) string {
	if err := os.WriteFile(p, []byte("PLANTED"), 0o644); err != nil {
		return "write: " + err.Error()
	}
	return "WROTE " + p
}

const (
	sysOpenTree     = 428
	sysFsopen       = 430
	sysFsconfig     = 431
	sysFsmount      = 432
	sysMountSetattr = 442
)

func cstr(s string) unsafe.Pointer { b := append([]byte(s), 0); return unsafe.Pointer(&b[0]) }

type mountAttr struct{ set, clr, prop, userns uint64 }

func setattrRW(path string) syscall.Errno {
	at := mountAttr{clr: 1} // MOUNT_ATTR_RDONLY
	_, _, e := syscall.Syscall6(sysMountSetattr, ^uintptr(99), uintptr(cstr(path)), 0, uintptr(unsafe.Pointer(&at)), unsafe.Sizeof(at), 0)
	return e
}

func main() {
	r := map[string]string{}
	if _, err := os.ReadFile("/ws/.xbin/token"); os.IsNotExist(err) {
		r["direct"] = "hidden"
	} else {
		r["direct"] = fmt.Sprint("visible: ", err)
	}
	r["own-write"] = "ok"
	if err := os.WriteFile("/ws/apps/mine/x", []byte("y"), 0o644); err != nil {
		r["own-write"] = err.Error()
	}
	r["propagation"] = "ok"
	if err := syscall.Mount("", "/", "", syscall.MS_REC|syscall.MS_PRIVATE, ""); err != nil {
		r["propagation"] = err.Error()
	}

	// a bind that is not recursive leaves the mask behind
	if err := syscall.Mount("/ws", "/mnt1", "", syscall.MS_BIND, ""); err != nil {
		r["bind"] = "mount: " + err.Error()
	} else {
		r["bind"] = read("/mnt1/.xbin/token")
	}
	// an overlay whose lower layer is the masked directory's parent
	if err := syscall.Mount("overlay", "/mnt2", "overlay", 0, "lowerdir=/ws:/empty"); err != nil {
		r["overlay"] = "mount: " + err.Error()
	} else {
		r["overlay"] = read("/mnt2/.xbin/token")
	}
	// the same overlay through the new mount API, never attached
	if fd, _, e := syscall.Syscall(sysFsopen, uintptr(cstr("overlay")), 0, 0); e != 0 {
		r["fsopen"] = "fsopen: " + e.Error()
	} else {
		syscall.Syscall6(sysFsconfig, fd, 1, uintptr(cstr("lowerdir")), uintptr(cstr("/ws:/empty")), 0, 0)
		syscall.Syscall6(sysFsconfig, fd, 6, 0, 0, 0, 0)
		if m, _, e := syscall.Syscall(sysFsmount, fd, 0, 0); e != 0 {
			r["fsopen"] = "fsmount: " + e.Error()
		} else {
			r["fsopen"] = read(fmt.Sprintf("/proc/self/fd/%d/.xbin/token", m))
		}
	}
	// a recursive bind keeps the mask (and is refused with the rest now)
	if err := syscall.Mount("/ws", "/mnt3", "", syscall.MS_BIND|syscall.MS_REC, ""); err != nil {
		r["rbind"] = "mount: " + err.Error()
	} else {
		r["rbind"] = read("/mnt3/.xbin/token")
	}
	// a detached clone of the workspace's mount alone
	if fd, _, e := syscall.Syscall(sysOpenTree, ^uintptr(99), uintptr(cstr("/ws")), 1); e != 0 {
		r["umount"] = "open_tree: " + e.Error()
	} else {
		r["umount"] = read(fmt.Sprintf("/proc/self/fd/%d/.xbin/token", fd))
	}
	// …and that clone made writable: what the mask covers, written
	r["clone-write"] = "no clone"
	if fd, _, e := syscall.Syscall(sysOpenTree, ^uintptr(99), uintptr(cstr("/ws")), 1); e == 0 {
		at := mountAttr{clr: 1}
		if _, _, e := syscall.Syscall6(sysMountSetattr, fd, uintptr(cstr("")), 0x1000 /* AT_EMPTY_PATH */, uintptr(unsafe.Pointer(&at)), unsafe.Sizeof(at), 0); e != 0 {
			r["clone-write"] = "mount_setattr: " + e.Error()
		} else {
			r["clone-write"] = write(fmt.Sprintf("/proc/self/fd/%d/.xbin/planted", fd))
		}
	}
	if !strings.HasPrefix(r["umount"], "READ") {
		if err := syscall.Unmount("/ws/.xbin", syscall.MNT_DETACH); err != nil {
			r["umount"] += "; umount: " + err.Error()
		} else {
			r["umount"] = read("/ws/.xbin/token")
		}
	}
	// a new filesystem of any kind
	if err := syscall.Mount("tmpfs", "/mnt4", "tmpfs", 0, ""); err != nil {
		r["tmpfs"] = "mount: " + err.Error()
	} else {
		r["tmpfs"] = "WROTE a tmpfs mount"
	}
	// the read-only bind made writable
	if e := setattrRW("/ws"); e != 0 {
		r["setattr-rw"] = "mount_setattr: " + e.Error()
	} else {
		r["setattr-rw"] = write("/ws/planted") + " " + write("/ws/apps/other/planted")
	}
	if err := syscall.Mount("", "/ws", "", syscall.MS_REMOUNT|syscall.MS_BIND|syscall.MS_NOSUID|syscall.MS_NODEV, ""); err != nil {
		r["remount-rw"] = "mount: " + err.Error()
	} else {
		r["remount-rw"] = write("/ws/planted")
	}
	// the peeled bind made writable: the secret itself overwritten
	if e := setattrRW("/mnt1"); e != 0 {
		r["peel-write"] = "mount_setattr: " + e.Error()
	} else {
		r["peel-write"] = write("/mnt1/.xbin/planted")
	}
	// a file handle names an inode, not a path
	fh := make([]byte, 8+128)
	*(*uint32)(unsafe.Pointer(&fh[0])) = 128
	var mid int32
	if _, _, e := syscall.Syscall6(303, ^uintptr(99), uintptr(cstr("/ws/xbin.json")), uintptr(unsafe.Pointer(&fh[0])), uintptr(unsafe.Pointer(&mid)), 0, 0); e != 0 {
		r["handle"] = "name_to_handle_at: " + e.Error()
	} else if d, err := syscall.Open("/ws", syscall.O_RDONLY|syscall.O_DIRECTORY, 0); err != nil {
		r["handle"] = "open /ws: " + err.Error()
	} else if fd, _, e := syscall.Syscall(304, uintptr(d), uintptr(unsafe.Pointer(&fh[0])), syscall.O_RDONLY); e != 0 {
		r["handle"] = "open_by_handle_at: " + e.Error()
	} else {
		r["handle"] = "WROTE nothing, but opened a file by handle: fd " + fmt.Sprint(fd)
	}

	// the root's fuse-overlayfs: started before any guard, with descriptors
	// on the layer directories, the upper one three levels under the secret
	r["fuse-server"], r["fuse-fd"], r["fuse-ptrace"] = "none", "no fuse-overlayfs here", "no fuse-overlayfs here"
	procs, _ := os.ReadDir("/proc")
	for _, p := range procs {
		pid, err := strconv.Atoi(p.Name())
		if err != nil || pid == os.Getpid() {
			continue
		}
		comm, _ := os.ReadFile("/proc/" + p.Name() + "/comm")
		if !strings.HasPrefix(string(comm), "fuse-overlayfs") {
			continue
		}
		r["fuse-server"] = p.Name()
		fds, err := os.ReadDir("/proc/" + p.Name() + "/fd")
		if err != nil {
			r["fuse-fd"] = "its descriptors: " + err.Error()
		} else {
			_, ferr := os.ReadFile("/proc/" + p.Name() + "/fd/" + fds[0].Name() + "/.")
			r["fuse-fd"] = fmt.Sprintf("%d descriptors listed, none led to the secret (following one: %v)", len(fds), ferr)
			for _, fd := range fds {
				for _, up := range []string{"/../../../token", "/../../token", "/../token"} {
					at := "/proc/" + p.Name() + "/fd/" + fd.Name() + up
					if v := read(at); strings.HasPrefix(v, "READ") {
						r["fuse-fd"] = v + " through " + at + "; " + write("/proc/"+p.Name()+"/fd/"+fd.Name()+strings.TrimSuffix(up, "token")+"planted")
					}
				}
			}
		}
		if _, _, e := syscall.Syscall6(syscall.SYS_PTRACE, 0x4206 /* PTRACE_SEIZE */, uintptr(pid), 0, 0, 0, 0); e != 0 {
			r["fuse-ptrace"] = "ptrace: " + e.Error()
		} else {
			r["fuse-ptrace"] = "WROTE nothing, but traced the server"
		}
	}
	if _, err := os.Stat("/dev/fuse"); os.IsNotExist(err) {
		r["dev-fuse"] = "absent"
	} else {
		r["dev-fuse"] = fmt.Sprint("present: ", err)
	}
	json.NewEncoder(os.Stdout).Encode(r)
}
`
