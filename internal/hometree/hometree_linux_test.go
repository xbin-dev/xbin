//go:build linux

package hometree

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// TestMain doubles as the tools run in a child: a copy that is killed at an
// exact step needs a process of its own to die.
func TestMain(m *testing.M) {
	if cmd := os.Getenv("HOMETREE_TEST_TOOL"); cmd != "" {
		os.Exit(Main(cmd, os.Args[1:], os.Stdin, os.Stdout))
	}
	if os.Getenv("HOMETREE_TEST_MOUNTED") != "" {
		os.Exit(mountedChild())
	}
	os.Exit(m.Run())
}

// tmp is a directory of the test's on a filesystem with user xattrs.
func tmp(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	if err := unix.Setxattr(d, "user.probe", []byte("1"), 0); err != nil {
		t.Skipf("no user xattrs on %s: %v", d, err)
	}
	_ = unix.Removexattr(d, "user.probe")
	t.Cleanup(func() { // (before the temp dir's removal: copies hold read-only directories)
		_ = filepath.WalkDir(d, func(p string, e fs.DirEntry, err error) error {
			if err == nil && e.IsDir() {
				_ = os.Chmod(p, 0o700)
			}
			return nil
		})
	})
	return d
}

// at is a time in the past with nanoseconds.
func at(sec int64, nsec int64) time.Time { return time.Unix(sec, nsec) }

// fixture builds a home with every kind of entry an unprivileged process
// can make (owners and unreadable modes are the live tests': they need
// the sandbox's uids and capabilities).
func fixture(t *testing.T, root string) {
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	write := func(rel, body string, mode os.FileMode) {
		t.Helper()
		p := filepath.Join(root, rel)
		must(os.MkdirAll(filepath.Dir(p), 0o755))
		must(os.WriteFile(p, []byte(body), 0o600))
		must(os.Chmod(p, mode))
	}
	must(os.MkdirAll(root, 0o700))
	write("plain.txt", "hello\n", 0o644)
	write("empty", "", 0o600)
	write(".hidden/conf", "a=1\n", 0o640)
	write("bin/tool", "#!/bin/sh\necho hi\n", 0o755)
	must(os.Chmod(filepath.Join(root, "bin/tool"), 0o755|os.ModeSetuid|os.ModeSetgid))
	write("-leading-dash", "dash\n", 0o644)
	write("quote's \"and\" back\\slash", "q\n", 0o644)
	write("new\nline", "nl\n", 0o644)
	long := strings.Repeat("n", 255)
	write("deep/"+long, "long name\n", 0o644)
	// a sparse file: data, a large hole, data at the end
	sp := filepath.Join(root, "sparse.img")
	f, err := os.Create(sp)
	must(err)
	_, err = f.WriteAt([]byte("head"), 0)
	must(err)
	_, err = f.WriteAt([]byte("tail"), 64<<20)
	must(err)
	must(f.Close())
	// a file with a trailing hole
	f, err = os.Create(filepath.Join(root, "trailing-hole"))
	must(err)
	_, err = f.WriteAt([]byte("x"), 0)
	must(err)
	must(f.Truncate(8 << 20))
	must(f.Close())
	// hard links across directories (a group of three) and a pair
	write("links/a", "linked content\n", 0o644)
	must(os.MkdirAll(filepath.Join(root, "links/sub"), 0o755))
	must(os.Link(filepath.Join(root, "links/a"), filepath.Join(root, "links/sub/b")))
	must(os.Link(filepath.Join(root, "links/a"), filepath.Join(root, "other-c")))
	write("pair1", "pair\n", 0o600)
	must(os.Link(filepath.Join(root, "pair1"), filepath.Join(root, "pair2")))
	// symlinks: relative, absolute, dangling, to a directory
	must(os.Symlink("plain.txt", filepath.Join(root, "rel-link")))
	must(os.Symlink("/etc/hostname", filepath.Join(root, "abs-link")))
	must(os.Symlink("nowhere/at/all", filepath.Join(root, "dangling")))
	must(os.Symlink("links", filepath.Join(root, "dir-link")))
	// a FIFO and a socket
	must(unix.Mkfifo(filepath.Join(root, "fifo"), 0o620))
	l, err := net.Listen("unix", filepath.Join(root, "sock"))
	must(err)
	l.(*net.UnixListener).SetUnlinkOnClose(false)
	must(l.Close())
	// directories with odd modes: sticky, setgid, read-only
	must(os.MkdirAll(filepath.Join(root, "shared"), 0o755))
	must(os.Chmod(filepath.Join(root, "shared"), 0o1777|os.ModeSetgid))
	write("ro/file", "ro\n", 0o600)
	// xattrs (before the read-only modes)
	must(unix.Setxattr(filepath.Join(root, "plain.txt"), "user.mime", []byte("text/plain"), 0))
	must(unix.Setxattr(filepath.Join(root, ".hidden"), "user.dir", []byte{0, 1, 2, 255}, 0))
	must(unix.Setxattr(filepath.Join(root, "ro/file"), "user.k", []byte("v"), 0))
	must(os.Chmod(filepath.Join(root, "ro/file"), 0o444))
	must(os.Chmod(filepath.Join(root, "ro"), 0o555))
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(root, "ro"), 0o755) })
	// times in the past, with nanoseconds — last, after everything in them
	var dirs []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		n := int64(len(p) - len(root))
		ts := []unix.Timespec{unix.NsecToTimespec(at(1_500_000_000, 0).UnixNano() + n), unix.NsecToTimespec(at(1_400_000_000, 123_456_789).UnixNano() + n*1001)}
		if d.IsDir() {
			dirs = append(dirs, p)
			return nil
		}
		return unix.UtimesNanoAt(unix.AT_FDCWD, p, ts, unix.AT_SYMLINK_NOFOLLOW)
	})
	sort.Sort(sort.Reverse(sort.StringSlice(dirs)))
	for _, p := range dirs {
		ts := []unix.Timespec{unix.NsecToTimespec(at(1_500_000_000, 0).UnixNano()), unix.NsecToTimespec(at(1_300_000_000, 987_654_321).UnixNano() + int64(len(p)-len(root)))}
		must(unix.UtimesNanoAt(unix.AT_FDCWD, p, ts, unix.AT_SYMLINK_NOFOLLOW))
	}
}

// snapshot is every entry's lstat and content as the host sees it — for
// "nothing changed", atime excepted (reading moves it on the host; the
// live tests read through a read-only bind and check it too).
func snapshot(t *testing.T, root string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		var st unix.Stat_t
		if err := unix.Lstat(p, &st); err != nil {
			return err
		}
		fmt.Fprintf(&b, "%q mode=%o uid=%d gid=%d size=%d ino=%d nlink=%d mtime=%d.%d ctime=%d.%d", p, st.Mode, st.Uid, st.Gid, st.Size, st.Ino, st.Nlink, st.Mtim.Sec, st.Mtim.Nsec, st.Ctim.Sec, st.Ctim.Nsec)
		if d.Type().IsRegular() {
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			fmt.Fprintf(&b, " sum=%x", data)
		}
		if d.Type()&fs.ModeSymlink != 0 {
			tgt, _ := os.Readlink(p)
			fmt.Fprintf(&b, " -> %q", tgt)
		}
		b.WriteString("\n")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func mustSum(t *testing.T, root string) Sum {
	t.Helper()
	s, err := TreeSum(root)
	if err != nil {
		t.Fatalf("treesum %s: %v", root, err)
	}
	return s
}

// The digest is a function of what the tree holds: the same tree gives the
// same digest, and each property it covers changes it when changed —
// atime and ctime do not.
func TestTreeSum(t *testing.T) {
	root := filepath.Join(tmp(t), "home")
	fixture(t, root)
	a, b := mustSum(t, root), mustSum(t, root)
	if a.Digest != b.Digest || len(a.Digest) != 64 {
		t.Fatalf("two sums of one tree: %s, %s", a.Digest, b.Digest)
	}
	if a.Format != Format || a.HardLinks != 3 || a.Symlinks != 4 || a.Special != 2 {
		t.Fatalf("counts: %+v", a)
	}
	// reading and touching only atime/ctime change nothing
	p := filepath.Join(root, "plain.txt")
	var st unix.Stat_t
	_ = unix.Lstat(p, &st)
	_ = unix.UtimesNanoAt(unix.AT_FDCWD, p, []unix.Timespec{unix.NsecToTimespec(time.Now().UnixNano()), st.Mtim}, 0)
	_ = os.Chmod(p, 0o600)
	_ = os.Chmod(p, 0o644) // (ctime moved; the mode is what it was)
	if mustSum(t, root).Digest != a.Digest {
		t.Fatal("atime or ctime is in the digest")
	}
	changes := map[string]func(){
		"content": func() {
			_ = os.WriteFile(p, []byte("hellO\n"), 0o644)
			_ = unix.UtimesNanoAt(unix.AT_FDCWD, p, []unix.Timespec{st.Atim, st.Mtim}, 0)
		},
		"mode":   func() { _ = os.Chmod(p, 0o640) },
		"setgid": func() { _ = os.Chmod(filepath.Join(root, "shared"), 0o1777) },
		"mtime-ns": func() {
			_ = unix.UtimesNanoAt(unix.AT_FDCWD, p, []unix.Timespec{st.Atim, {Sec: st.Mtim.Sec, Nsec: st.Mtim.Nsec + 1}}, 0)
		},
		"xattr":       func() { _ = unix.Setxattr(p, "user.mime", []byte("text/x"), 0) },
		"xattr-added": func() { _ = unix.Setxattr(p, "user.new", nil, 0) },
		"link-target": func() {
			l := filepath.Join(root, "dangling")
			var lst unix.Stat_t
			_ = unix.Lstat(l, &lst)
			_ = os.Remove(l)
			_ = os.Symlink("nowhere/at/al1", l)
			_ = unix.UtimesNanoAt(unix.AT_FDCWD, l, []unix.Timespec{lst.Atim, lst.Mtim}, unix.AT_SYMLINK_NOFOLLOW)
		},
		"hard-link-broken": func() {
			// pair2 becomes a file of its own with the same content and times
			q := filepath.Join(root, "pair2")
			var qst unix.Stat_t
			_ = unix.Lstat(q, &qst)
			_ = os.Remove(q)
			_ = os.WriteFile(q, []byte("pair\n"), 0o600)
			_ = unix.UtimesNanoAt(unix.AT_FDCWD, q, []unix.Timespec{qst.Atim, qst.Mtim}, 0)
		},
		"sparse-tail": func() {
			f, _ := os.OpenFile(filepath.Join(root, "trailing-hole"), os.O_RDWR, 0)
			var tst unix.Stat_t
			_ = unix.Fstat(int(f.Fd()), &tst)
			_, _ = f.WriteAt([]byte{1}, 4<<20)
			f.Close()
			_ = unix.UtimesNanoAt(unix.AT_FDCWD, filepath.Join(root, "trailing-hole"), []unix.Timespec{tst.Atim, tst.Mtim}, 0)
		},
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			r := filepath.Join(tmp(t), "home")
			fixture(t, r)
			before := mustSum(t, r)
			if before.Digest != a.Digest {
				// (a fixture made again is the same tree, times included)
				t.Fatalf("the fixture made twice sums differently: %s / %s", before.Digest, a.Digest)
			}
			old := root
			root, p = r, filepath.Join(r, "plain.txt")
			_ = unix.Lstat(p, &st)
			change()
			root, p = old, filepath.Join(old, "plain.txt")
			if after := mustSum(t, r); after.Digest == before.Digest {
				t.Fatalf("a change of %s left the digest as it was", name)
			}
		})
	}
}

// runTool runs a tool in a child process (the test binary), with env.
func runTool(t *testing.T, cmd string, stdin []byte, env []string, args ...string) (out []byte, code int) {
	t.Helper()
	c := exec.Command(os.Args[0], args...)
	c.Env = append(append(os.Environ(), "HOMETREE_TEST_TOOL="+cmd), env...)
	c.Stdin = bytes.NewReader(stdin)
	var errb bytes.Buffer
	c.Stderr = &errb
	out, err := c.Output()
	if ee, ok := err.(*exec.ExitError); ok {
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return out, -int(ws.Signal())
		}
		return out, ee.ExitCode()
	} else if err != nil {
		t.Fatalf("%s: %v %s", cmd, err, errb.String())
	}
	return out, 0
}

func copySpec(src, dst string) []byte {
	b, _ := json.Marshal(CopySpec{Src: src, Dst: dst, Name: "home"})
	return b
}

// The copy is the tree: every kind of entry, owners, modes (set-id bits
// and sticky), times to the nanosecond, xattrs, hard-link groups across
// directories, symlinks dangling and absolute, a FIFO, a socket, holes —
// digest for digest. The source is not changed by it. A second run writes
// nothing.
func TestCopyTree(t *testing.T) {
	base := tmp(t)
	src, vol := filepath.Join(base, "src"), filepath.Join(base, "vol")
	fixture(t, src)
	if err := os.Mkdir(vol, 0o700); err != nil {
		t.Fatal(err)
	}
	want := mustSum(t, src)
	before := snapshot(t, src)
	r, err := CopyTree(CopySpec{Src: src, Dst: vol, Name: "home"})
	if err != nil {
		t.Fatal(err)
	}
	got := mustSum(t, filepath.Join(vol, "home"))
	if got.Digest != want.Digest {
		t.Fatalf("the copy's digest %s, the source's %s\nsrc:\n%s\ncopy:\n%s", got.Digest, want.Digest, before, snapshot(t, filepath.Join(vol, "home")))
	}
	if after := snapshot(t, src); after != before {
		t.Fatalf("the copy changed the source:\nbefore:\n%s\nafter:\n%s", before, after)
	}
	if r.Copied == 0 || r.Skipped != 0 || r.HardLinks != 3 {
		t.Fatalf("first run: %+v", r)
	}
	// holes stay holes: the 64 MiB file takes a few blocks
	var st unix.Stat_t
	if err := unix.Lstat(filepath.Join(vol, "home", "sparse.img"), &st); err != nil {
		t.Fatal(err)
	}
	if st.Size != 64<<20+4 || st.Blocks*512 > 1<<20 {
		t.Fatalf("the sparse file's copy: size %d, %d bytes allocated", st.Size, st.Blocks*512)
	}
	// hard links: one inode for the three names
	var a, b, c unix.Stat_t
	_ = unix.Lstat(filepath.Join(vol, "home/links/a"), &a)
	_ = unix.Lstat(filepath.Join(vol, "home/links/sub/b"), &b)
	_ = unix.Lstat(filepath.Join(vol, "home/other-c"), &c)
	if a.Ino != b.Ino || a.Ino != c.Ino || a.Nlink != 3 {
		t.Fatalf("the hard-link group was not kept: %d %d %d nlink %d", a.Ino, b.Ino, c.Ino, a.Nlink)
	}
	// again: nothing written, the same tree
	r2, err := CopyTree(CopySpec{Src: src, Dst: vol, Name: "home"})
	if err != nil {
		t.Fatal(err)
	}
	if r2.Copied != 0 || r2.Written != 0 || r2.Skipped == 0 {
		t.Fatalf("a second run copied again: %+v", r2)
	}
	if mustSum(t, filepath.Join(vol, "home")).Digest != want.Digest {
		t.Fatal("a second run changed the copy")
	}
	if after := snapshot(t, src); after != before {
		t.Fatal("a second run changed the source")
	}
}

// Killed at every step (SIGKILL, at an exact count of changes — not a
// timing), then run again: the copy is the tree each time. And the source
// never changes.
func TestCopyKilledAndResumed(t *testing.T) {
	base := tmp(t)
	src := filepath.Join(base, "src")
	fixture(t, src)
	// a file that takes several write steps, so a kill lands in its middle
	big := make([]byte, 3<<20+17)
	for i := range big {
		big[i] = byte(i * 7)
	}
	if err := os.WriteFile(filepath.Join(src, "big.bin"), big, 0o644); err != nil {
		t.Fatal(err)
	}
	want := mustSum(t, src)
	before := snapshot(t, src)
	// how many steps a whole copy takes
	full := filepath.Join(base, "full")
	_ = os.Mkdir(full, 0o700)
	r, err := CopyTree(CopySpec{Src: src, Dst: full, Name: "home"})
	if err != nil {
		t.Fatal(err)
	}
	total := r.Steps
	if total < 40 {
		t.Fatalf("a whole copy took only %d steps", total)
	}
	var points []int64
	for n := int64(1); n < total; n = n*3/2 + 1 {
		points = append(points, n)
	}
	points = append(points, total-1)
	if len(points) < 10 {
		t.Fatalf("only %d kill points", len(points))
	}
	killed := 0
	for i, n := range points {
		vol := filepath.Join(base, "vol"+strconv.Itoa(i))
		_ = os.Mkdir(vol, 0o700)
		out, code := runTool(t, "__homecopy", copySpec(src, vol), []string{StopAfterEnv + "=" + strconv.FormatInt(n, 10)})
		if code != -int(syscall.SIGKILL) {
			t.Fatalf("stop after %d: exit %d, %s", n, code, out)
		}
		killed++
		// and a second kill of the resumed run, further on
		if out, code := runTool(t, "__homecopy", copySpec(src, vol), []string{StopAfterEnv + "=" + strconv.FormatInt(n/2+1, 10)}); code != -int(syscall.SIGKILL) && code != 0 {
			t.Fatalf("second stop after %d: exit %d, %s", n/2+1, code, out)
		}
		out, code = runTool(t, "__homecopy", copySpec(src, vol), nil)
		if code != 0 {
			t.Fatalf("the run after a kill at %d: exit %d, %s", n, code, out)
		}
		if got := mustSum(t, filepath.Join(vol, "home")); got.Digest != want.Digest {
			t.Fatalf("killed at step %d of %d and resumed: the copy's digest %s, the source's %s\n%s", n, total, got.Digest, want.Digest, snapshot(t, filepath.Join(vol, "home")))
		}
	}
	if after := snapshot(t, src); after != before {
		t.Fatal("the source changed")
	}
	t.Logf("killed and resumed at %d points of %d steps: %v", killed, total, points)
}

// The copy never follows a link it finds in its own tree: a symlink where
// a directory belongs, or where a file belongs, pointing outside, is
// replaced — what it pointed at is not written. And what the source does
// not have is removed from the copy, and only from the copy.
func TestCopyNeverLeavesItsTree(t *testing.T) {
	base := tmp(t)
	src, vol, outside := filepath.Join(base, "src"), filepath.Join(base, "vol"), filepath.Join(base, "outside")
	fixture(t, src)
	for _, d := range []string{vol, outside, filepath.Join(vol, "home"), filepath.Join(outside, "links")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(outside, "plain.txt"), []byte("OUTSIDE"), 0o644); err != nil {
		t.Fatal(err)
	}
	// planted in the copy: links where a directory and a file belong, an
	// extra file, an extra directory, a killed run's temporary name
	plant := map[string]string{"links": outside + "/links", "plain.txt": outside + "/plain.txt", ".hidden": outside}
	for name, target := range plant {
		if err := os.Symlink(target, filepath.Join(vol, "home", name)); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(vol, "home", "stale"), []byte("x"), 0o600)
	_ = os.MkdirAll(filepath.Join(vol, "home", "stale-dir/x"), 0o700)
	_ = os.WriteFile(filepath.Join(vol, "home", ".xbin-copy-1-1"), []byte("half"), 0o600)
	outBefore := snapshot(t, outside)
	if _, err := CopyTree(CopySpec{Src: src, Dst: vol, Name: "home"}); err != nil {
		t.Fatal(err)
	}
	if got := snapshot(t, outside); got != outBefore {
		t.Fatalf("the copy wrote outside its tree:\nbefore:\n%s\nafter:\n%s", outBefore, got)
	}
	if mustSum(t, filepath.Join(vol, "home")).Digest != mustSum(t, src).Digest {
		t.Fatal("the copy is not the source")
	}
	// a link AT the copy's root is refused: nothing is written through it
	vol2 := filepath.Join(base, "vol2")
	_ = os.Mkdir(vol2, 0o700)
	if err := os.Symlink(outside, filepath.Join(vol2, "home")); err != nil {
		t.Fatal(err)
	}
	if _, err := CopyTree(CopySpec{Src: src, Dst: vol2, Name: "home"}); err == nil {
		t.Fatal("a copy into a link was made")
	}
	if got := snapshot(t, outside); got != outBefore {
		t.Fatal("a copy into a link wrote through it")
	}
	// and a link as the source's root is not walked
	if err := os.Symlink(src, filepath.Join(base, "src-link")); err != nil {
		t.Fatal(err)
	}
	if _, err := TreeSum(filepath.Join(base, "src-link")); err == nil {
		t.Fatal("a link was summed as a tree")
	}
}

// The skip rule: a file whose copy has its size and mtime is not written
// again — so a change in place with the mtime set back is not seen by a
// copy (it is by the digest), and a Full copy writes it.
func TestCopySkipAndFull(t *testing.T) {
	base := tmp(t)
	src, vol := filepath.Join(base, "src"), filepath.Join(base, "vol")
	fixture(t, src)
	_ = os.Mkdir(vol, 0o700)
	if _, err := CopyTree(CopySpec{Src: src, Dst: vol, Name: "home"}); err != nil {
		t.Fatal(err)
	}
	// a change of the same size with a new mtime is copied again
	q := filepath.Join(src, ".hidden/conf")
	if err := os.WriteFile(q, []byte("a=2\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	if _, err := CopyTree(CopySpec{Src: src, Dst: vol, Name: "home"}); err != nil {
		t.Fatal(err)
	}
	if mustSum(t, filepath.Join(vol, "home")).Digest != mustSum(t, src).Digest {
		t.Fatal("a file changed to the same size with a new mtime was not copied again")
	}
	p := filepath.Join(src, "plain.txt")
	var st unix.Stat_t
	_ = unix.Lstat(p, &st)
	if err := os.WriteFile(p, []byte("HELLO\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = unix.UtimesNanoAt(unix.AT_FDCWD, p, []unix.Timespec{st.Atim, st.Mtim}, 0)
	if _, err := CopyTree(CopySpec{Src: src, Dst: vol, Name: "home"}); err != nil {
		t.Fatal(err)
	}
	if mustSum(t, filepath.Join(vol, "home")).Digest == mustSum(t, src).Digest {
		t.Fatal("a file changed with its mtime set back was copied by the skip rule (the test's premise)")
	}
	r, err := CopyTree(CopySpec{Src: src, Dst: vol, Name: "home", Full: true})
	if err != nil {
		t.Fatal(err)
	}
	if mustSum(t, filepath.Join(vol, "home")).Digest != mustSum(t, src).Digest || r.Skipped != 0 {
		t.Fatalf("a full copy did not make the copy the source: %+v", r)
	}
}

// The preflight: counts, and every refusal with its path — an overlay's
// xattr, a 0:0 character device (a whiteout).
func TestCheckTree(t *testing.T) {
	base := tmp(t)
	src := filepath.Join(base, "src")
	fixture(t, src)
	c, err := CheckTree(src)
	if err != nil {
		t.Fatal(err)
	}
	if c.RefusedCount != 0 || c.Files == 0 || c.Bytes == 0 || c.Cipher < c.Allocated {
		t.Fatalf("a clean tree: %+v", c)
	}
	names := map[string]string{}
	for _, x := range c.Xattrs {
		names[x.Name] = x.Path
	}
	if names["user.mime"] != "plain.txt" || names["user.dir"] != ".hidden" || len(names) != 3 {
		t.Fatalf("the xattrs the volume is asked to take: %+v", c.Xattrs)
	}
	if err := unix.Setxattr(filepath.Join(src, "links"), "user.overlay.opaque", []byte("y"), 0); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mknod(filepath.Join(src, "deep/wh"), unix.S_IFCHR|0o600, 0); err != nil {
		t.Skipf("no whiteout here: %v", err)
	}
	c, err = CheckTree(src)
	if err != nil {
		t.Fatal(err)
	}
	if c.RefusedCount != 2 {
		t.Fatalf("refusals: %+v", c.Refused)
	}
	got := fmt.Sprint(c.Refused)
	for _, want := range []string{"links", "user.overlay.opaque", "deep/wh", "0:0 character device"} {
		if !strings.Contains(got, want) {
			t.Fatalf("no %q in the refusals %s", want, got)
		}
	}
	// the copy refuses them too, and says which
	vol := filepath.Join(base, "vol")
	_ = os.Mkdir(vol, 0o700)
	out, code := runTool(t, "__homecopy", copySpec(src, vol), nil)
	if code != ExitRefused || !bytes.Contains(out, []byte(`"refused"`)) {
		t.Fatalf("the copy of a tree with a whiteout: exit %d, %s", code, out)
	}
	if out, code := runTool(t, "__homecheck", nil, nil, src); code != ExitRefused || !bytes.Contains(out, []byte("deep/wh")) {
		t.Fatalf("bx __homecheck: exit %d, %s", code, out)
	}
}

// A mount beneath the tree is refused by the preflight and by the digest
// (in a user and mount namespace of the test's own).
func TestMountBeneath(t *testing.T) {
	if exec.Command("unshare", "-U", "-m", "--map-root-user", "true").Run() != nil {
		t.Skip("no user namespaces")
	}
	base := tmp(t)
	src := filepath.Join(base, "src")
	fixture(t, src)
	c := exec.Command("unshare", "-U", "-m", "--map-root-user", os.Args[0])
	c.Env = append(os.Environ(), "HOMETREE_TEST_MOUNTED="+src)
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, want := range []string{"check: links: another filesystem is mounted here", "sum: links/sub: another filesystem", "copy: refused"} {
		if !strings.Contains(string(out), want) {
			t.Fatalf("no %q in:\n%s", want, out)
		}
	}
}

// mountedChild mounts a tmpfs beneath the tree and runs the tools on it.
func mountedChild() int {
	src := os.Getenv("HOMETREE_TEST_MOUNTED")
	if err := unix.Mount("", "/", "", unix.MS_REC|unix.MS_PRIVATE, ""); err != nil {
		fmt.Println("private:", err)
		return 1
	}
	if err := unix.Mount("tmpfs", filepath.Join(src, "links/sub"), "tmpfs", 0, ""); err != nil {
		fmt.Println("mount:", err)
		return 1
	}
	c, err := CheckTree(src)
	if err != nil {
		fmt.Println("check error:", err)
	} else {
		for _, r := range c.Refused {
			fmt.Printf("check: %s: %s\n", filepath.Dir(r.Path), r.Why)
		}
	}
	if _, err := TreeSum(src); err != nil {
		fmt.Println("sum:", err)
	}
	vol, _ := os.MkdirTemp(filepath.Dir(src), "vol")
	if _, err := CopyTree(CopySpec{Src: src, Dst: vol, Name: "home"}); err != nil {
		if _, why, ok := IsRefused(err); ok {
			fmt.Println("copy: refused:", why)
		} else {
			fmt.Println("copy error:", err)
		}
	}
	return 0
}

// bx __treesum prints the digest and the counts as JSON.
func TestTreeSumTool(t *testing.T) {
	root := filepath.Join(tmp(t), "home")
	fixture(t, root)
	out, code := runTool(t, "__treesum", nil, nil, root)
	var s Sum
	if code != 0 || json.Unmarshal(out, &s) != nil || s.Digest != mustSum(t, root).Digest {
		t.Fatalf("bx __treesum: exit %d, %s", code, out)
	}
	if out, code := runTool(t, "__treesum", nil, nil, filepath.Join(root, "nope")); code != ExitError || !bytes.Contains(out, []byte(`"error"`)) {
		t.Fatalf("bx __treesum of nothing: exit %d, %s", code, out)
	}
}
