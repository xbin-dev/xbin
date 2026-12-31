//go:build linux

package sandbox

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/internal/sandbox/vm/proto"
)

// covers WP-3b — FuseWatch needs an Agent: no other entry would hear its
// fuse-overlayfs die, so Launch refuses the spec before it makes anything.
func TestFuseWatchNeedsAgent(t *testing.T) {
	if _, _, err := Launch(&Spec{Entry: "/e", FuseWatch: true}); err == nil || !strings.Contains(err.Error(), "FuseWatch needs an Agent") {
		t.Errorf("Launch(FuseWatch, no Agent): %v", err)
	}
}

func TestEntryArgv(t *testing.T) {
	for _, c := range []struct {
		s    Spec
		fuse int
		want []string
	}{
		{Spec{Entry: "/e"}, 0, []string{"/e"}},
		{Spec{Entry: "/e", Argv: []string{"bx", "__sbx-agent"}}, 0, []string{"bx", "__sbx-agent"}},
		{Spec{Argv: []string{"bx", "__sbx-agent"}, AgentFD: 5, LockFD: 6}, 0, []string{"bx", "__sbx-agent", "--fd", "5", "--lock", "6"}},
		{Spec{Argv: []string{"bx"}, AgentFD: 3}, 0, []string{"bx", "--fd", "3"}},
		{Spec{Argv: []string{"bx"}, LockFD: 4}, 0, []string{"bx"}},                                                             // a lock alone: nothing to tell
		{Spec{Argv: []string{"bx", "__vm-host", "s"}, AgentFD: 3, VM: &proto.HostSpec{}}, 0, []string{"bx", "__vm-host", "s"}}, // the shim reads its HostSpec
		{Spec{Argv: []string{"bx"}, AgentFD: 4, LockFD: 5}, 2, []string{"bx", "--fd", "4", "--lock", "5", "--fuse-pid", "2"}},  // FuseWatch
		{Spec{Argv: []string{"bx"}, AgentFD: 4}, 7, []string{"bx", "--fd", "4", "--fuse-pid", "7"}},
		{Spec{Argv: []string{"sh"}}, 2, []string{"sh"}}, // no agent: nobody to tell
	} {
		argv := slices.Clone(c.s.Argv)
		if got := entryArgv(&c.s, c.fuse); !slices.Equal(got, c.want) {
			t.Errorf("entryArgv(%+v) = %q, want %q", c.s, got, c.want)
		}
		if !slices.Equal(c.s.Argv, argv) {
			t.Errorf("entryArgv changed the spec's argv: %q", c.s.Argv)
		}
	}
}

// Bind.Sub resolves beneath its root and refuses a symlink anywhere in the
// sub-path, a ".." and an absolute path, without touching what they point at.
func TestOpenSubRefusesSymlinks(t *testing.T) {
	dir := t.TempDir()
	root, outside := filepath.Join(dir, "res"), filepath.Join(dir, "outside")
	for _, d := range []string{filepath.Join(root, "a", "b"), outside} {
		tMkdir(t, d)
	}
	tWrite(t, filepath.Join(root, "a", "b", "f"), "inside")
	tWrite(t, filepath.Join(outside, "f"), "outside")
	for link, target := range map[string]string{"abs": outside, "rel": "../outside", "a/up": "../../outside", "a/b/lf": "f"} {
		if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	fd, err := openSub(root, "a/b/f", false)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(fdPath(fd)); err != nil || string(b) != "inside" {
		t.Errorf("a/b/f through the fd: %q %v", b, err)
	}
	unix.Close(fd)
	for _, sub := range []string{"abs", "abs/f", "rel/f", "a/up/f", "a/b/lf"} {
		if fd, err := openSub(root, sub, false); err == nil {
			unix.Close(fd)
			t.Errorf("sub %q through a symlink was opened", sub)
		} else if !strings.Contains(err.Error(), "a symlink is in the way") {
			t.Errorf("sub %q: %v (want a symlink refusal)", sub, err)
		}
	}
	for _, sub := range []string{"../outside", "a/../../outside", "/etc", "a//b", "a/b/"} {
		if fd, err := openSub(root, sub, false); err == nil {
			unix.Close(fd)
			t.Errorf("sub %q was opened", sub)
		}
	}
}

// A bind's source is opened once (bindSource, D257), and what was opened is
// what is mounted and what SubMode reports. Without Sub: a directory only
// when the name itself is one; a last component that is a link is bound
// when it leads to a file and refused when it leads to a directory; a link
// earlier on the path is the host's and is followed. With Sub: no link at
// all. The opened file stays the one opened when the path is changed under
// it.
func TestBindSourceOpen(t *testing.T) {
	dir := t.TempDir()
	host := filepath.Join(dir, "host")
	tMkdir(t, filepath.Join(host, "real", "d"))
	tMkdir(t, filepath.Join(dir, "elsewhere"))
	tWrite(t, filepath.Join(host, "real", "d", "f"), "mine")
	tWrite(t, filepath.Join(host, "real", "lib.so.550"), "lib")
	tWrite(t, filepath.Join(dir, "elsewhere", "f"), "theirs")
	for link, target := range map[string]string{"via": "real", "real/lib.so.1": "lib.so.550", "real/dl": "d", "real/gone": "nowhere"} {
		if err := os.Symlink(target, filepath.Join(host, link)); err != nil {
			t.Fatal(err)
		}
	}
	fi, err := os.Stat(host)
	if err != nil {
		t.Fatal(err)
	}
	dev := fi.Sys().(*syscall.Stat_t).Dev
	for _, c := range []struct {
		b     Bind
		isDir bool
		read  string // through the opened file: "<path under it>=<content>"
		fail  string
	}{
		{b: Bind{Src: host, Sub: "real/d", Dev: dev}, isDir: true, read: "f=mine"},
		{b: Bind{Src: host, Sub: "real/d", Dev: dev + 1}, fail: "the volume that was mounted there is gone"}, // the bare folder under a view (Bind.Dev)
		{b: Bind{Src: filepath.Join(host, "real", "d"), Dev: dev + 1}, fail: "the volume that was mounted there is gone"},
		{b: Bind{Src: filepath.Join(host, "real", "d")}, isDir: true, read: "f=mine"},
		{b: Bind{Src: filepath.Join(host, "via", "d")}, isDir: true, read: "f=mine"}, // a link on the way: the host's
		{b: Bind{Src: filepath.Join(host, "real", "lib.so.1")}, read: "=lib"},        // a last link to a file
		{b: Bind{Src: filepath.Join(host, "real", "dl")}, fail: "a symlink to a directory is not bound"},
		{b: Bind{Src: filepath.Join(host, "via")}, fail: "a symlink to a directory is not bound"},
		{b: Bind{Src: filepath.Join(host, "real", "gone")}, fail: "no such file or directory"},
		{b: Bind{Src: filepath.Join(host, "real", "none")}, fail: "no such file or directory"},
		{b: Bind{Src: host, Sub: "real/d"}, isDir: true, read: "f=mine"},
		{b: Bind{Src: filepath.Join(host, "via"), Sub: "d"}, isDir: true, read: "f=mine"}, // the root is opened as it is named
		{b: Bind{Src: host, Sub: "via/d"}, fail: "bind sub " + filepath.Join(host, "via") + ": a symlink is in the way"},
		{b: Bind{Src: host, Sub: "real/lib.so.1"}, fail: "bind sub " + filepath.Join(host, "real", "lib.so.1") + ": a symlink is in the way"},
		{b: Bind{Src: host, Sub: "real/dl"}, fail: "a symlink is in the way"},
		{b: Bind{Src: host, Sub: "../elsewhere"}, fail: "not a clean relative path inside it"},
	} {
		name := filepath.Join(c.b.Src, c.b.Sub)
		src, isDir, release, err := bindSource(c.b)
		mode, merr := SubMode(c.b)
		if c.fail != "" {
			if err == nil || !strings.Contains(err.Error(), c.fail) {
				t.Errorf("%s: %v, want %q", name, err, c.fail)
			}
			if merr == nil {
				t.Errorf("%s: SubMode answered %v for a source the init refuses", name, mode)
			}
			if err == nil {
				release()
			}
			continue
		}
		if err != nil || merr != nil {
			t.Errorf("%s: %v / SubMode %v", name, err, merr)
			continue
		}
		if isDir != c.isDir || mode.IsDir() != c.isDir {
			t.Errorf("%s: isDir %v, SubMode %v, want %v", name, isDir, mode, c.isDir)
		}
		rel, want, _ := strings.Cut(c.read, "=")
		if b, err := os.ReadFile(filepath.Join(src, rel)); err != nil || string(b) != want {
			t.Errorf("%s: %q through the opened file = %q %v, want %q", name, rel, b, err, want)
		}
		release()
	}

	// the opened directory is the one bound, whatever its path leads to later
	d := filepath.Join(host, "real", "d")
	src, _, release, err := bindSource(Bind{Src: d})
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if err := os.Rename(d, d+".was"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "elsewhere"), d); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(src, "f")); err != nil || string(b) != "mine" {
		t.Errorf("after the path was replaced by a link: %q %v, want the directory that was opened", b, err)
	}
}

// A Sub whose last component is a mount point is opened ON the mount, and
// one on the way is crossed: a resource's decrypted view is a mount on
// .xbin/resenc/<scope>/<name>, and a backend's bind names it from its parent
// directory (runner/binds.go). Run in a user and mount namespace of its
// own, where the test may mount.
func TestOpenSubCrossesAMount(t *testing.T) {
	if os.Getenv("XBIN_TEST_OPENSUB_NS") == "" {
		if !Available() {
			t.Skip("unprivileged user namespaces unavailable")
		}
		cmd := exec.Command(os.Args[0], "-test.run=^TestOpenSubCrossesAMount$", "-test.v")
		cmd.Env = append(os.Environ(), "XBIN_TEST_OPENSUB_NS=1")
		cmd.SysProcAttr = &syscall.SysProcAttr{
			Cloneflags:  syscall.CLONE_NEWUSER | syscall.CLONE_NEWNS,
			UidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getuid(), Size: 1}},
			GidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getgid(), Size: 1}},
		}
		var out bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &out
		if err := cmd.Start(); err != nil {
			// the clone itself was refused: EPERM, or ENOSPC where
			// user.max_user_namespaces is 0 (a sandbox that forbids nesting)
			t.Skipf("no user and mount namespace here: %v", err)
		}
		err := cmd.Wait()
		if s := out.String(); err == nil && strings.Contains(s, "--- SKIP: TestOpenSubCrossesAMount") {
			// made, but it may not mount (below): its reason
			var why []string
			for _, l := range strings.Split(s, "\n") {
				if l = strings.TrimSpace(l); l != "" && l != "PASS" && !strings.HasPrefix(l, "=== ") && !strings.HasPrefix(l, "--- ") {
					why = append(why, l)
				}
			}
			t.Skipf("in the namespace: %s", strings.Join(why, "; "))
		}
		if err != nil || !strings.Contains(out.String(), "PASS") {
			t.Fatalf("in the namespace: %v\n%s", err, out.String())
		}
		return
	}
	dir := t.TempDir()
	name := filepath.Join(dir, "scope", "name")
	tMkdir(t, name)
	tWrite(t, filepath.Join(name, "under"), "UNDER-THE-MOUNT")
	if err := unix.Mount("tmpfs", name, "tmpfs", 0, ""); errors.Is(err, unix.EPERM) || errors.Is(err, unix.EACCES) {
		// root of its own user and mount namespace, refused anyway: an LSM
		// or a seccomp filter takes the capability away (Ubuntu's
		// apparmor_restrict_unprivileged_userns, a container's profile)
		t.Skipf("this user namespace may not mount a tmpfs: %v", err)
	} else if err != nil {
		t.Fatalf("mount: %v", err)
	}
	defer unix.Unmount(name, unix.MNT_DETACH)
	tWrite(t, filepath.Join(name, "marker"), "ON-THE-MOUNT")
	for root, sub := range map[string]string{filepath.Join(dir, "scope"): "name", dir: "scope/name"} {
		fd, err := openSub(root, sub, false)
		if err != nil {
			t.Fatalf("openSub(%s, %s): %v", root, sub, err)
		}
		if b, err := os.ReadFile(filepath.Join(fdPath(fd), "marker")); err != nil || string(b) != "ON-THE-MOUNT" {
			t.Errorf("openSub(%s, %s) is not the mount: %q %v", root, sub, b, err)
		}
		if _, err := os.Lstat(filepath.Join(fdPath(fd), "under")); err == nil {
			t.Errorf("openSub(%s, %s) is the directory under the mount", root, sub)
		}
		unix.Close(fd)
	}
	b := Beneath(filepath.Join(dir, "scope"), name, name, false)
	src, isDir, release, err := bindSource(b)
	if err != nil || !isDir {
		t.Fatalf("bindSource(%+v): %v dir=%v", b, err, isDir)
	}
	defer release()
	if c, err := os.ReadFile(filepath.Join(src, "marker")); err != nil || string(c) != "ON-THE-MOUNT" {
		t.Errorf("the bind's source is not the mount: %q %v", c, err)
	}
}

// Beneath splits a path at its root: the root is opened as it is named, the
// rest never through a link; the root itself is a plain bind; a path outside
// the root is a bind that fails, never a bind of that path.
func TestBeneath(t *testing.T) {
	for _, c := range []struct {
		root, p   string
		src, sub  string
		wantError bool
	}{
		{"/ws", "/ws/apps/crm", "/ws", "apps/crm", false},
		{"/ws", "/ws/apps/crm/src/data", "/ws", "apps/crm/src/data", false},
		{"/ws/", "/ws/apps/../apps/crm", "/ws/", "apps/crm", false},
		{"/ws", "/ws", "/ws", "", false},
		{"/ws", "/ws/..data", "/ws", "..data", false},
		{"/ws", "/other/apps/crm", "/ws", "../other/apps/crm", true},
		{"/ws", "/wsx/apps", "/ws", "../wsx/apps", true},
		{"/ws", "/", "/ws", "..", true},
		{"/ws", "relative/p", "/ws", "..", true},
	} {
		b := Beneath(c.root, c.p, "/dst", true)
		if b.Src != c.src || b.Sub != c.sub || b.Dst != "/dst" || !b.RO || b.Mask {
			t.Errorf("Beneath(%q, %q) = %+v, want src %q sub %q", c.root, c.p, b, c.src, c.sub)
		}
		if c.wantError {
			if fd, err := openSub(t.TempDir(), b.Sub, false); err == nil {
				unix.Close(fd)
				t.Errorf("Beneath(%q, %q): sub %q would be opened", c.root, c.p, b.Sub)
			}
		}
	}
}

// Mount points in a NoFollow root: made where missing, walked without
// following; a symlink (absolute, relative, at the point or above it) or a
// file in the way fails naming the path, and nothing is made where the
// symlink points.
func TestPointAtNoFollow(t *testing.T) {
	dir := t.TempDir()
	root, outside := filepath.Join(dir, "root"), filepath.Join(dir, "outside")
	tMkdir(t, filepath.Join(root, "d"))
	tMkdir(t, outside)
	tWrite(t, filepath.Join(root, "file"), "x")
	for link, target := range map[string]string{"abs": outside, "rel": "../outside", "d/up": "../../outside"} {
		if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	rfd, err := unix.Open(root, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(rfd)

	for dst, isDir := range map[string]bool{"/new/deep/dir": true, "/d/cfg.json": false, "/d": true} {
		fd, err := pointAt(rfd, dst, isDir, true)
		if err != nil {
			t.Fatalf("pointAt %s: %v", dst, err)
		}
		unix.Close(fd)
		fi, err := os.Lstat(filepath.Join(root, dst))
		if err != nil || fi.IsDir() != isDir || fi.Mode()&os.ModeSymlink != 0 {
			t.Errorf("%s: %v %v (want isDir=%v)", dst, fi, err, isDir)
		}
	}
	for dst, want := range map[string]string{
		"/abs": "/abs: a symlink is in the way", "/abs/sub": "/abs: a symlink is in the way",
		"/rel/sub": "/rel: a symlink is in the way", "/d/up/sub": "/d/up: a symlink is in the way",
		"/file/sub": "/file: not a directory",
	} {
		for _, create := range []bool{true, false} {
			fd, err := pointAt(rfd, dst, true, create)
			if err == nil {
				unix.Close(fd)
				t.Errorf("pointAt %s (create=%v) went through", dst, create)
			} else if !strings.Contains(err.Error(), want) {
				t.Errorf("pointAt %s (create=%v): %v, want %q", dst, create, err, want)
			}
		}
	}
	if ents, _ := os.ReadDir(outside); len(ents) != 0 {
		t.Errorf("made %v where a symlink pointed", ents)
	}
	if _, err := pointAt(rfd, "/", true, true); err == nil {
		t.Error("the root itself is a mount point")
	}
}

// writeInRoot replaces a symlink planted at the file (absolute or relative)
// with a regular file and never writes through it.
func TestWriteInRootNeverFollows(t *testing.T) {
	dir := t.TempDir()
	root, victim := filepath.Join(dir, "root"), filepath.Join(dir, "victim")
	tMkdir(t, filepath.Join(root, "etc"))
	tMkdir(t, filepath.Join(root, "run"))
	tWrite(t, victim, "precious")
	tWrite(t, filepath.Join(root, "run", "stub"), "stub")
	for _, target := range []string{victim, "../run/stub", "missing"} {
		p := filepath.Join(root, "etc", "resolv.conf")
		_ = os.Remove(p)
		if err := os.Symlink(target, p); err != nil {
			t.Fatal(err)
		}
		if err := writeInRoot(root, "/etc/resolv.conf", []byte("nameserver 10.0.2.3\n")); err != nil {
			t.Fatalf("over a symlink to %s: %v", target, err)
		}
		fi, err := os.Lstat(p)
		if err != nil || !fi.Mode().IsRegular() {
			t.Fatalf("resolv.conf after replacing a symlink to %s: %v %v", target, fi, err)
		}
		if b, _ := os.ReadFile(p); string(b) != "nameserver 10.0.2.3\n" {
			t.Errorf("content %q", b)
		}
	}
	if b, _ := os.ReadFile(victim); string(b) != "precious" {
		t.Errorf("the symlink's target was written: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "run", "stub")); string(b) != "stub" {
		t.Errorf("a relative symlink's target was written: %q", b)
	}
	// A regular file is overwritten in place; a missing directory is made.
	if err := writeInRoot(root, "/etc/resolv.conf", []byte("again\n")); err != nil {
		t.Fatal(err)
	}
	if err := writeInRoot(root, "/etc/new/hosts", []byte("h\n")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "etc", "new", "hosts")); string(b) != "h\n" {
		t.Errorf("hosts: %q", b)
	}
	// A symlinked directory above the file is refused, the target untouched.
	if err := os.Symlink(dir, filepath.Join(root, "etc2")); err != nil {
		t.Fatal(err)
	}
	if err := writeInRoot(root, "/etc2/victim", []byte("x")); err == nil {
		t.Error("wrote through a symlinked directory")
	}
	if b, _ := os.ReadFile(victim); string(b) != "precious" {
		t.Errorf("the victim was written: %q", b)
	}
}

func tWrite(t *testing.T, p, body string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func tMkdir(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
}

// covers the confirm review's item 8 — a bind that says its last component
// is xbind's or the operator's own (Follow) follows a link there, and only
// there: homes/<key> → another disk is opened as the directory it leads
// to, in the Sub form and the plain one, while a link earlier in Sub is
// refused as always and a bind without Follow refuses both.
func TestBindSourceFollowsOnlyTheLastLink(t *testing.T) {
	root, disk := t.TempDir(), t.TempDir()
	for _, d := range []string{filepath.Join(root, "homes"), filepath.Join(disk, "alice")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(disk, "alice", "marker"), []byte("HER-HOME"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(disk, "alice"), filepath.Join(root, "homes", "alice")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "homes"), filepath.Join(root, "h")); err != nil {
		t.Fatal(err)
	}
	read := func(b Bind) (string, error) {
		fd, _, err := openSource(b)
		if err != nil {
			return "", err
		}
		defer unix.Close(fd)
		c, err := os.ReadFile(fdPath(fd) + "/marker")
		return string(c), err
	}
	for name, b := range map[string]Bind{
		"from homes/, by the key": {Src: filepath.Join(root, "homes"), Sub: "alice", Follow: true},
		"from the root":           {Src: root, Sub: "homes/alice", Follow: true},
		"by its path":             {Src: filepath.Join(root, "homes", "alice"), Follow: true},
	} {
		if got, err := read(b); err != nil || got != "HER-HOME" {
			t.Errorf("%s: %q %v, want the home the link leads to", name, got, err)
		}
		b.Follow = false
		if got, err := read(b); err == nil {
			t.Errorf("%s, without Follow: read %q through the link", name, got)
		}
	}
	// a link before the last component is never followed
	if got, err := read(Bind{Src: root, Sub: "h/alice", Follow: true}); err == nil || !strings.Contains(err.Error(), "a symlink is in the way") {
		t.Errorf("a link earlier in Sub: %q %v, want it refused", got, err)
	}
}
