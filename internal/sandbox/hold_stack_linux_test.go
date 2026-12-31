//go:build linux && integration

// Run with: go test -tags=integration -run '^TestHoldStack' ./internal/sandbox/
// The stack (D254): a gocryptfs volume in a hold and the overlays inside
// it. Needs user namespaces, FUSE, an unpacked rootfs with python3 and
// setpriv (XBIN_TEST_ROOTFS, or the repo's .rootfs) and xbin's gocryptfs
// with -xbin-fuse-fd (XBIN_GOCRYPTFS, or bin/gocryptfs); skips otherwise —
// fails under XBIN_E2E_REQUIRE=1. XBIN_GOCRYPTFS_STOCK, a gocryptfs
// WITHOUT the mode, adds the "it is refused" case. XBIN_HOLD_TEST_DIR puts
// the volumes on a filesystem of your choice instead of the temp dir.
package sandbox

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// stackSkip skips, or fails where a run must not pass by running nothing.
func stackSkip(t *testing.T, why string) {
	t.Helper()
	if os.Getenv("XBIN_E2E_REQUIRE") == "1" {
		t.Fatalf("XBIN_E2E_REQUIRE=1 and this machine can't run the test: %s", why)
	}
	t.Skip(why)
}

// stackEnv is what a stack test needs: the rootfs its sandboxes run on and
// xbin's gocryptfs.
func stackEnv(t *testing.T) (rootfs, gocryptfs string) {
	t.Helper()
	rootfs = os.Getenv("XBIN_TEST_ROOTFS")
	if rootfs == "" {
		rootfs, _ = filepath.Abs("../../.rootfs")
	}
	if !Available() {
		stackSkip(t, "no user namespaces")
	}
	for _, tool := range []string{"bin/sh", "usr/bin/python3", "usr/bin/setpriv"} {
		if _, err := os.Stat(filepath.Join(rootfs, tool)); err != nil {
			stackSkip(t, "no rootfs with "+tool+" (XBIN_TEST_ROOTFS)")
		}
	}
	if _, err := os.Stat("/dev/fuse"); err != nil {
		stackSkip(t, "no /dev/fuse")
	}
	gocryptfs = os.Getenv("XBIN_GOCRYPTFS")
	if gocryptfs == "" {
		gocryptfs, _ = filepath.Abs("../../bin/gocryptfs")
	}
	out, err := exec.Command(gocryptfs, "-hh").CombinedOutput()
	if !strings.Contains(string(out), "xbin-fuse-fd") {
		stackSkip(t, fmt.Sprintf("no gocryptfs with -xbin-fuse-fd at %s (%v) — make helpers, or GOCRYPTFS_LOCAL=1 make gocryptfs", gocryptfs, err))
	}
	return rootfs, gocryptfs
}

// stackDir is a directory for a test's volumes: under XBIN_HOLD_TEST_DIR
// when set (a real filesystem), else the test's temp dir.
func stackDir(t *testing.T) string {
	t.Helper()
	base := os.Getenv("XBIN_HOLD_TEST_DIR")
	if base == "" {
		return t.TempDir()
	}
	dir, err := os.MkdirTemp(base, "stack-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stackRemove(dir) })
	return dir
}

// stackRemove removes a test's volume directory — the test's own, made by
// stackDir or under t.TempDir. In the sub-uid mode its ciphertext files
// belong to sub-uids, which this user cannot unlink: a user namespace with
// the same mapping can.
func stackRemove(dir string) {
	// the overlay's work directory is mode 000: ours to open again
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			_ = os.Chmod(p, 0o700)
		}
		return nil
	})
	if os.RemoveAll(dir) == nil {
		return
	}
	_ = exec.Command("unshare", "-U", "--map-root-user", "--map-auto", "rm", "-rf", "--", dir).Run()
	_ = os.RemoveAll(dir)
}

const stackPassword = "dGhpcyBpcyBhIHRlc3Qga2V5LCBub3QgYSByZWFsIG9uZQ"

// stackKey is a volume's key as a hold takes it: the read end of a pipe
// holding the password and a newline.
func stackKey(t *testing.T, pw string) *os.File {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString(pw + "\n"); err != nil {
		t.Fatal(err)
	}
	w.Close()
	t.Cleanup(func() { r.Close() })
	return r
}

func stackOpts() HoldOptions { return HoldOptions{HostUID: os.Getuid(), HostGID: os.Getgid()} }

// ownOverlay is a person's own home: an empty lower, every write in the volume.
var ownOverlay = HoldOverlay{Name: "own", Upper: "home", Work: "work"}

// stackVolume makes a new volume and returns its cipher directory.
func stackVolume(t *testing.T, gocryptfs string) string {
	t.Helper()
	cipher := filepath.Join(stackDir(t), "vol")
	if err := os.Mkdir(cipher, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stackRemove(cipher) })
	if err := InitVolume(HoldVolume{Cipher: cipher, Bin: gocryptfs, Key: stackKey(t, stackPassword)}, stackOpts()); err != nil {
		t.Fatalf("create the volume: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cipher, "gocryptfs.conf")); err != nil {
		t.Fatalf("the volume has no gocryptfs.conf: %v", err)
	}
	return cipher
}

// stackStart starts a stack over cipher with the given overlays.
func stackStart(t *testing.T, gocryptfs, cipher string, overlays ...HoldOverlay) *Hold {
	t.Helper()
	hd, err := StartHoldWith(HoldSpec{
		Volume:   &HoldVolume{Cipher: cipher, Bin: gocryptfs, Key: stackKey(t, stackPassword)},
		Overlays: overlays,
	}, stackOpts())
	if err != nil {
		t.Fatalf("start the stack: %v", err)
	}
	t.Cleanup(hd.Close)
	return hd
}

// stackSandbox is a sandbox under way with a clone at /home/h.
type stackSandbox struct {
	cmd  *exec.Cmd
	out  *bytes.Buffer
	done chan error
}

// stackLaunch starts script in a sandbox over rootfs with the clone f
// attached at /home/h and returns at once.
func stackLaunch(t *testing.T, rootfs string, f *os.File, script string) *stackSandbox {
	t.Helper()
	out := &bytes.Buffer{}
	sb := stackLaunchTo(t, rootfs, f, script, out)
	sb.out = out
	return sb
}

// stackLaunchSaid starts script as stackLaunch does, its output on a pipe,
// and returns once it has printed said — while it still runs, so that the
// test acts at that very point of the script — with what it printed so
// far. Its later output is not read: it is ended with stop.
func stackLaunchSaid(t *testing.T, rootfs string, f *os.File, script, said string) (*stackSandbox, string) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		f.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	sb := stackLaunchTo(t, rootfs, f, script, w)
	sb.out = &bytes.Buffer{}
	w.Close() // (the sandbox has its own)
	var got []byte
	buf := make([]byte, 4096)
	_ = r.SetReadDeadline(time.Now().Add(30 * time.Second))
	for !bytes.Contains(got, []byte(said)) {
		n, err := r.Read(buf)
		got = append(got, buf[:n]...)
		if err != nil {
			_ = sb.cmd.Process.Kill()
			t.Fatalf("the sandbox did not say %q (%v):\n%s", said, err, got)
		}
	}
	return sb, string(got)
}

// stop kills the sandbox and returns once it has ended.
func (sb *stackSandbox) stop(t *testing.T) {
	t.Helper()
	_ = sb.cmd.Process.Kill()
	select {
	case <-sb.done:
	case <-time.After(30 * time.Second):
		t.Fatal("the killed sandbox did not end")
	}
}

func stackLaunchTo(t *testing.T, rootfs string, f *os.File, script string, out io.Writer) *stackSandbox {
	t.Helper()
	spec := &Spec{
		Lower: []string{rootfs},
		Binds: []Bind{{Dst: "/home/h", Mount: f}},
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
	sb := &stackSandbox{cmd: cmd, done: make(chan error, 1)}
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		f.Close()
		h.Cleanup()
		t.Fatalf("start: %v", err)
	}
	f.Close() // the init holds its own
	if err := h.SetupUserns(); err != nil {
		_ = cmd.Process.Kill()
		t.Fatalf("userns: %v", err)
	}
	go func() {
		sb.done <- cmd.Wait()
		h.Cleanup()
	}()
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	return sb
}

// wait is what the sandbox printed, once it has ended.
func (sb *stackSandbox) wait(t *testing.T) string {
	t.Helper()
	select {
	case <-sb.done:
	case <-time.After(90 * time.Second):
		_ = sb.cmd.Process.Kill()
		t.Fatalf("the sandbox did not end:\n%s", sb.out.String())
	}
	return sb.out.String()
}

// stackRun runs script in a sandbox with a clone of hd's overlay name at
// /home/h ("raw": the volume itself) and returns what it printed.
func stackRun(t *testing.T, rootfs string, hd *Hold, name, script string) string {
	t.Helper()
	return stackLaunch(t, rootfs, stackClone(t, hd, name), script).wait(t)
}

func stackClone(t *testing.T, hd *Hold, name string) *os.File {
	t.Helper()
	var (
		f   *os.File
		err error
	)
	if name == "raw" {
		f, err = hd.Raw()
	} else {
		f, err = hd.MountOf(name)
	}
	if err != nil {
		t.Fatalf("clone %s: %v", name, err)
	}
	return f
}

func wantAll(t *testing.T, what, out string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(out, want) {
			t.Fatalf("%s: no %q in\n%s", what, want, out)
		}
	}
}

// hostMountLines is every line of a mount table that this test could have
// caused: one that names dir, or a gocryptfs mount.
func hostMountLines(t *testing.T, table, dir string) []string {
	t.Helper()
	b, err := os.ReadFile(table)
	if err != nil {
		if table == "/proc/self/mountinfo" {
			t.Fatal(err)
		}
		t.Logf("%s is not readable here (%v): not checked", table, err)
		return nil
	}
	var out []string
	for _, line := range strings.Split(string(b), "\n") {
		if strings.Contains(line, dir) {
			out = append(out, line)
		}
	}
	return out
}

// stackNoHostMounts fails when this process's mount namespace — or pid
// 1's, as far as it can be read — has a mount under dir, or a mount that
// was not there before and is a hold's: anything at a hold's base
// directory, or a FUSE filesystem with the source name the hold's init
// gives the volume ("gocryptfs": tile data's own mounts are named by their
// cipher directory). before is stackHostMounts' answer from before the
// stack was started; other programs on this machine mount and unmount
// meanwhile, so a count would say nothing.
func stackNoHostMounts(t *testing.T, dir string, before map[string]bool) {
	t.Helper()
	for _, table := range []string{"/proc/self/mountinfo", "/proc/1/mountinfo"} {
		if lines := hostMountLines(t, table, dir); len(lines) > 0 {
			t.Fatalf("%s has a mount under %s: %s", table, dir, strings.Join(lines, "\n"))
		}
	}
	for line := range stackHostMounts(t) {
		if before[line] {
			continue
		}
		if strings.Contains(line, "/bxhold.") || strings.Contains(line, " - fuse.gocryptfs gocryptfs ") {
			t.Fatalf("the host's mount table gained a hold's mount: %s", line)
		}
	}
}

// stackHostMounts is this mount namespace's table, a line per mount (its
// mount point, type, source and options; not its ids, which are reused).
func stackHostMounts(t *testing.T) map[string]bool {
	t.Helper()
	b, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, line := range strings.Split(string(b), "\n") {
		if f := strings.SplitN(line, " ", 4); len(f) == 4 {
			out[f[3]] = true
		}
	}
	return out
}

// stackCipherScan reads every entry under the cipher directory from the
// host and fails when a name or a file's content holds one of markers.
// It returns how many files it read. Where the host cannot read a file
// (a sub-uid's, mode 0600) it reads it in a user namespace with the same
// mapping — the host's root could.
func stackCipherScan(t *testing.T, cipher string, markers ...string) int {
	t.Helper()
	out, err := exec.Command("unshare", "-U", "--map-root-user", "--map-auto", "sh", "-c",
		`cd "$1" && find . -print && find . -type f -exec cat {} +`, "sh", cipher).Output()
	if err != nil {
		// no sub-uid range: every file is ours — but for the overlay's own
		// work directory, mode 000 and empty, which is opened as its owner may
		var b bytes.Buffer
		var locked []string
		defer func() {
			for _, p := range locked {
				_ = os.Chmod(p, 0)
			}
		}()
		err = filepath.WalkDir(cipher, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if fi, e := d.Info(); e == nil && d.IsDir() && fi.Mode().Perm() == 0 {
				if e := os.Chmod(p, 0o700); e != nil {
					return e
				}
				locked = append(locked, p)
			}
			b.WriteString(p + "\n")
			if d.Type().IsRegular() {
				data, err := os.ReadFile(p)
				if err != nil {
					return err
				}
				b.Write(data)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("read the ciphertext: %v", err)
		}
		out = b.Bytes()
	}
	for _, m := range markers {
		if bytes.Contains(out, []byte(m)) {
			t.Fatalf("the host's files under %s hold the plaintext %q", cipher, m)
		}
	}
	n := 0
	_ = filepath.WalkDir(cipher, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			n++
		}
		return nil
	})
	return n
}

// stackRangeMode reports whether sandboxes here map a range of uids.
func stackRangeMode() bool { return detectIDRanges(os.Getuid(), os.Getgid()) != nil }

// One volume, one overlay with an empty lower, several sandboxes: each
// reads what the others wrote, every write lands in the volume, the host
// has no mount and reads no plaintext name or content, a non-root uid
// reads and writes with owners preserved, and the data is there again
// under a new hold.
func TestHoldStack(t *testing.T) {
	rootfs, gocryptfs := stackEnv(t)
	cipher := stackVolume(t, gocryptfs)
	before := stackHostMounts(t)
	hd := stackStart(t, gocryptfs, cipher, ownOverlay)

	const nameMark, bodyMark = "NAME-MARK-7f3a91", "BODY-MARK-c20e55-never-on-the-host"
	one := stackRun(t, rootfs, hd, "own",
		`cd ~ && echo `+bodyMark+` > `+nameMark+`.txt && mkdir -p .claude/projects && echo '{"session":1}' > .claude/projects/s.jsonl && ln -s `+nameMark+`.txt link-to-`+nameMark+` && stat -c 'home %u %a' . && stat -f -c 'blocks %b' . && ls -a`)
	wantAll(t, "the first sandbox", one, "home 0 700", nameMark+".txt", ".claude")
	if strings.Contains(one, "blocks 0\n") {
		t.Errorf("statfs through the overlay reports no blocks to root:\n%s", one)
	}
	two := stackRun(t, rootfs, hd, "own", `cd ~ && cat `+nameMark+`.txt .claude/projects/s.jsonl && readlink link-to-`+nameMark+` && echo more >> .claude/projects/s.jsonl && wc -l < .claude/projects/s.jsonl`)
	wantAll(t, "the second sandbox", two, bodyMark, `{"session":1}`, nameMark+".txt", "2")

	// the host, while the hold is up: no mount, no plaintext
	stackNoHostMounts(t, filepath.Dir(cipher), before)
	if n := stackCipherScan(t, cipher, nameMark, bodyMark, "session", ".claude"); n < 4 {
		t.Fatalf("the cipher directory holds %d files: the writes did not land in the volume", n)
	}

	// the volume itself: root of a sandbox reads it, another uid cannot
	raw := stackRun(t, rootfs, hd, "raw", `ls ~ && cat ~/home/`+nameMark+`.txt; setpriv --reuid=1000 --regid=1000 --clear-groups ls ~ 2>&1 | head -1; true`)
	wantAll(t, "the raw clone", raw, "home", "work", bodyMark)
	if stackRangeMode() && !strings.Contains(raw, "Permission denied") {
		t.Errorf("another uid could list the volume itself:\n%s", raw)
	}

	if stackRangeMode() {
		// a non-root uid of the session: reads, writes, owns what it wrote
		out := stackRun(t, rootfs, hd, "own", `cd ~ && chmod 711 . && mkdir -m 777 pub && chmod 644 `+nameMark+`.txt && setpriv --reuid=1000 --regid=1000 --clear-groups sh -c 'cat ~/`+nameMark+`.txt && echo by-1000 > ~/pub/w && mkdir ~/pub/d && stat -c "%u:%g %n" ~/pub/w ~/pub/d'`)
		wantAll(t, "a non-root uid", out, bodyMark, "1000:1000 /home/h/pub/w", "1000:1000 /home/h/pub/d")
		// … and another sandbox, as root and as that uid, sees the same owners
		out = stackRun(t, rootfs, hd, "own", `stat -c "%u:%g %n" ~/pub/w ~/`+nameMark+`.txt && setpriv --reuid=1000 --regid=1000 --clear-groups sh -c 'cat ~/pub/w && echo again >> ~/pub/w && stat -c "%u %n" ~/pub/w'`)
		wantAll(t, "owners in another sandbox", out, "1000:1000 /home/h/pub/w", "0:0 /home/h/"+nameMark+".txt", "by-1000", "1000 /home/h/pub/w")
	} else {
		t.Log("single-uid mapping here: the non-root uid part is not run")
	}

	pid := hd.Pid()
	hd.Close()
	if err := syscall.Kill(pid, 0); err == nil {
		t.Fatalf("the hold's process %d is still there", pid)
	}
	if _, err := hd.MountOf("own"); err == nil {
		t.Fatal("a clone from a closed hold")
	}
	stackNoHostMounts(t, filepath.Dir(cipher), before)

	// a new hold over the same volume: everything is there
	hd2 := stackStart(t, gocryptfs, cipher, ownOverlay)
	again := stackRun(t, rootfs, hd2, "own", `cat ~/`+nameMark+`.txt && cat ~/.claude/projects/s.jsonl`)
	wantAll(t, "after a restart of the hold", again, bodyMark, `{"session":1}`, "more")
}

// stackPy runs a python script in a sandbox.
func stackPy(script string) string {
	return "python3 -c " + shellQuote(script)
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// Two clones of one overlay, in two sandboxes that are up at the same
// time, are ONE filesystem: a write in one is read in the other at once, a
// flock and a POSIX lock taken in one block the other, and an inotify
// watch in one sees what the other creates.
func TestHoldStackClonesShareOneSuperblock(t *testing.T) {
	rootfs, gocryptfs := stackEnv(t)
	cipher := stackVolume(t, gocryptfs)
	hd := stackStart(t, gocryptfs, cipher, ownOverlay)

	const lib = `
import ctypes, fcntl, os, select, struct, sys, time
H = os.path.expanduser("~")
def wait_for(name, secs=30):
    end = time.time() + secs
    while not os.path.exists(H + "/" + name):
        if time.time() > end:
            print("TIMEOUT waiting for " + name); sys.exit(1)
        time.sleep(0.02)
def touch(name):
    open(H + "/" + name, "w").close()
`
	holder := stackLaunch(t, rootfs, stackClone(t, hd, "own"), stackPy(lib+`
a = open(H + "/flock.lk", "w"); fcntl.flock(a, fcntl.LOCK_EX)
b = open(H + "/posix.lk", "w"); fcntl.lockf(b, fcntl.LOCK_EX)
with open(H + "/shared.txt", "w") as f: f.write("written-by-the-holder\n")
touch("holder-locked")
wait_for("watcher-watching")
touch("made-by-the-holder")
wait_for("watcher-done")
print("holder: " + open(H + "/shared.txt").read().strip())
`))
	watcher := stackLaunch(t, rootfs, stackClone(t, hd, "own"), stackPy(lib+`
wait_for("holder-locked")
print("read: " + open(H + "/shared.txt").read().strip())
for name, lock in (("flock.lk", lambda f: fcntl.flock(f, fcntl.LOCK_EX | fcntl.LOCK_NB)), ("posix.lk", lambda f: fcntl.lockf(f, fcntl.LOCK_EX | fcntl.LOCK_NB))):
    f = open(H + "/" + name, "r+")
    try:
        lock(f); print(name + " NOT-BLOCKED")
    except OSError as e:
        print(name + " BLOCKED")
libc = ctypes.CDLL(None, use_errno=True)
ifd = libc.inotify_init1(0)
if libc.inotify_add_watch(ifd, H.encode(), 0x100) < 0:  # IN_CREATE
    print("inotify_add_watch failed"); sys.exit(1)
touch("watcher-watching")
seen, end = False, time.time() + 20
while not seen and time.time() < end:
    r, _, _ = select.select([ifd], [], [], 0.5)
    if not r: continue
    buf = os.read(ifd, 4096); off = 0
    while off < len(buf):
        _, _, _, n = struct.unpack_from("iIII", buf, off)
        name = buf[off+16:off+16+n].rstrip(b"\0").decode(); off += 16 + n
        if name == "made-by-the-holder": seen = True
print("inotify SEEN" if seen else "inotify NOT-SEEN")
with open(H + "/shared.txt", "a") as f: f.write("and-the-watcher\n")
touch("watcher-done")
`))
	w := watcher.wait(t)
	h := holder.wait(t)
	wantAll(t, "the watcher", w, "read: written-by-the-holder", "flock.lk BLOCKED", "posix.lk BLOCKED", "inotify SEEN")
	wantAll(t, "the holder", h, "and-the-watcher")
	for _, bad := range []string{"NOT-BLOCKED", "NOT-SEEN", "TIMEOUT"} {
		if strings.Contains(w+h, bad) {
			t.Fatalf("%s:\nwatcher:\n%s\nholder:\n%s", bad, w, h)
		}
	}
}

// children are pid's child processes, as the host numbers them.
func children(pid int) []int {
	// (a child belongs to the thread that started it)
	tasks, _ := filepath.Glob(fmt.Sprintf("/proc/%d/task/*/children", pid))
	var out []int
	for _, task := range tasks {
		b, _ := os.ReadFile(task)
		for _, f := range strings.Fields(string(b)) {
			if n, err := strconv.Atoi(f); err == nil {
				out = append(out, n)
			}
		}
	}
	return out
}

// stackGocryptfsPid is the gocryptfs a stack's hold started.
func stackGocryptfsPid(t *testing.T, hd *Hold) int {
	t.Helper()
	for _, pid := range children(hd.Pid()) {
		if b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid)); bytes.HasPrefix(b, []byte("gocryptfs\x00")) {
			return pid
		}
	}
	t.Fatalf("the hold %d has no gocryptfs child (children %v)", hd.Pid(), children(hd.Pid()))
	return 0
}

// gocryptfs killed, or the hold killed: the hold is gone, a sandbox's
// clone answers errors and never the host's files, nothing is mounted on
// the host, the volume is untouched, and the next hold serves it.
//
// "The same data" is what was WRITTEN before the kill — a write(2) that
// returned, which the volume has handed to the ciphertext by then (no
// writeback cache: TestHoldStackKillKeepsWhatWasWritten). So the sandbox
// makes ~/up only once its write of ~/kept.txt has returned (&&), and each
// case has a volume of its own: the ~/up the probe sees is that sandbox's.
// The two cases used to share one volume, and the second's probe saw the
// first's ~/up at once and killed the hold while its sandbox was between
// the truncation of `> ~/kept.txt` and its write — an empty file, which
// the next hold read faithfully (CI, on v0.3.88's tag; 9 runs in 300 on
// two busy cores). A write still under way when its volume dies has not
// returned, and nothing promises it.
func TestHoldStackDies(t *testing.T) {
	rootfs, gocryptfs := stackEnv(t)
	const loop = `echo kept > ~/kept.txt && touch ~/up && while cat ~/kept.txt >/dev/null 2>&1; do sleep 0.05; done; cat ~/kept.txt 2>&1; ls ~ 2>&1; echo SANDBOX-''SAW-IT-DIE`
	for _, c := range []struct {
		name string
		kill func(hd *Hold) int
	}{
		{"gocryptfs is killed", func(hd *Hold) int { return stackGocryptfsPid(t, hd) }},
		{"the hold is killed", func(hd *Hold) int { return hd.Pid() }},
	} {
		t.Run(c.name, func(t *testing.T) {
			cipher := stackVolume(t, gocryptfs)
			before := stackHostMounts(t)
			hd := stackStart(t, gocryptfs, cipher, ownOverlay)
			gc := stackGocryptfsPid(t, hd)
			sb := stackLaunch(t, rootfs, stackClone(t, hd, "own"), loop)
			// wait until the sandbox is reading
			probe := stackClone(t, hd, "own")
			deadline := time.Now().Add(30 * time.Second)
			for {
				out := stackLaunch(t, rootfs, probe, `test -e ~/up && echo U''P`).wait(t)
				if strings.Contains(out, "UP") {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("the sandbox never came up:\n%s", sb.out.String())
				}
				probe = stackClone(t, hd, "own")
			}
			victim := c.kill(hd)
			if err := syscall.Kill(victim, syscall.SIGKILL); err != nil {
				t.Fatalf("kill %d: %v", victim, err)
			}
			select {
			case <-hd.Done():
			case <-time.After(20 * time.Second):
				t.Fatal("the hold did not end")
			}
			for _, pid := range []int{hd.Pid(), gc} {
				end := time.Now().Add(10 * time.Second)
				for syscall.Kill(pid, 0) == nil {
					if time.Now().After(end) {
						t.Fatalf("process %d is still there", pid)
					}
					time.Sleep(10 * time.Millisecond)
				}
			}
			out := sb.wait(t)
			wantAll(t, "the sandbox whose volume died", out, "SANDBOX-SAW-IT-DIE")
			if !strings.Contains(out, "Transport endpoint is not connected") && !strings.Contains(out, "Stale file handle") && !strings.Contains(out, "Input/output error") {
				t.Errorf("the dead clone answered no error:\n%s", out)
			}
			if _, err := hd.MountOf("own"); err == nil {
				t.Fatal("a clone from a dead hold")
			}
			stackNoHostMounts(t, filepath.Dir(cipher), before)
			hd.Close() // (already gone: returns at once)
			// the next hold: the same data
			hd2 := stackStart(t, gocryptfs, cipher, ownOverlay)
			again := stackRun(t, rootfs, hd2, "own", `cat ~/kept.txt`)
			wantAll(t, "the next hold", again, "kept")
			hd2.Close()
		})
	}
}

// What the death of the stack keeps — gocryptfs killed, or the hold: a
// crash, an OOM kill, a kill -9, and every end of a hold, which is a kill
// too (End) — is every write(2) that RETURNED, the file closed or not,
// fsync'd or not: the volume has no writeback cache, so gocryptfs has put
// a write into the ciphertext (the host's page cache; the host's disk is
// then the host's business, as for any file of it) before the write
// returns. The sandbox writes, says so and goes on with its files open;
// the victim is killed the moment it has said so. NOT kept: a store to a
// shared mapping that was never msync'd — the kernel writes such a page
// back through gocryptfs on its own time, and syncfs does not wait for a
// FUSE file's writeback (measured, Linux 7.2: it returns at once with
// gocryptfs stopped), so no sync before the kill could promise it either.
func TestHoldStackKillKeepsWhatWasWritten(t *testing.T) {
	rootfs, gocryptfs := stackEnv(t)
	script := stackPy(`
import os, time
H = os.path.expanduser("~")
a = os.open(H + "/small", os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o644)
os.write(a, b"written\n")
b = os.open(H + "/large", os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o644)
n = os.write(b, b"x" * (1 << 20))  # one write, many requests to gocryptfs
print("WROTE %d" % n, flush=True)
time.sleep(600)
`)
	for _, c := range []struct {
		name string
		kill func(hd *Hold) int
	}{
		{"gocryptfs is killed", func(hd *Hold) int { return stackGocryptfsPid(t, hd) }},
		{"the hold is killed", func(hd *Hold) int { return hd.Pid() }},
	} {
		t.Run(c.name, func(t *testing.T) {
			cipher := stackVolume(t, gocryptfs)
			hd := stackStart(t, gocryptfs, cipher, ownOverlay)
			victim := c.kill(hd)
			sb, said := stackLaunchSaid(t, rootfs, stackClone(t, hd, "own"), script, "WROTE")
			if err := syscall.Kill(victim, syscall.SIGKILL); err != nil {
				t.Fatalf("kill %d: %v", victim, err)
			}
			select {
			case <-hd.Done():
			case <-time.After(20 * time.Second):
				t.Fatal("the hold did not end")
			}
			sb.stop(t)
			hd.Close()
			hd2 := stackStart(t, gocryptfs, cipher, ownOverlay)
			out := stackRun(t, rootfs, hd2, "own", `cat ~/small; echo "large $(wc -c < ~/large) bytes, $(tr -d x < ~/large | wc -c) not x"`)
			hd2.Close()
			wantAll(t, "the next hold (the sandbox said "+strings.TrimSpace(said)+")", out, "written", "large 1048576 bytes, 0 not x")
		})
	}
}

// procSigMask is one of /proc/<pid>/status's signal masks (SigIgn, SigCgt).
func procSigMask(t *testing.T, pid int, field string) uint64 {
	t.Helper()
	v, err := strconv.ParseUint(procStatus(t, pid)[field], 16, 64)
	if err != nil {
		t.Fatalf("%s of %d: %v", field, pid, err)
	}
	return v
}

// A service manager's stop signal does not end a stack. systemd's stop
// (KillMode=control-group, the unit's default) sends SIGTERM to every
// process of xbind's unit at once — each hold's init and its gocryptfs
// among them — while xbind is still ending the sessions on those homes in
// order (the terminals first, boot/serve.go). A hold is xbind's to end,
// so its init and gocryptfs IGNORE SIGTERM, SIGINT and SIGHUP (the kernel
// drops them as they are sent: SigIgn), and after all three the home
// serves as before.
// Through v0.3.88 both exited on SIGTERM: the home died at the start of
// every `systemctl stop`, and what its sessions wrote on their way out (a
// shell's history at its hangup, a program's save) went nowhere.
func TestHoldStackOutlivesAStopSignal(t *testing.T) {
	rootfs, gocryptfs := stackEnv(t)
	cipher := stackVolume(t, gocryptfs)
	hd := stackStart(t, gocryptfs, cipher, ownOverlay)
	gc := stackGocryptfsPid(t, hd)
	sigs := []syscall.Signal{syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP}
	for _, p := range []struct {
		name, hint string
		pid        int
	}{
		{"the hold's init", "", hd.Pid()},
		{"gocryptfs", " — a gocryptfs built before hack/gocryptfs-patches/0002 ignored them: rebuild it (make helpers HELPERS=containerfs, or GOCRYPTFS_LOCAL=1 make gocryptfs)", gc},
	} {
		ign, cgt := procSigMask(t, p.pid, "SigIgn"), procSigMask(t, p.pid, "SigCgt")
		for _, sig := range sigs {
			if ign&(1<<(uint(sig)-1)) == 0 {
				t.Errorf("%s does not ignore %v (SigIgn %016x, SigCgt %016x)%s", p.name, sig, ign, cgt, p.hint)
			}
		}
	}
	if t.Failed() {
		return
	}
	for _, pid := range []int{hd.Pid(), gc} {
		for _, sig := range sigs {
			if err := syscall.Kill(pid, sig); err != nil {
				t.Fatalf("signal %d: %v", pid, err)
			}
		}
	}
	out := stackRun(t, rootfs, hd, "own", `echo still-here > ~/f && cat ~/f`)
	wantAll(t, "the home after the stop signals", out, "still-here")
	select {
	case <-hd.Done():
		t.Fatal("the hold ended")
	default:
	}
	for _, pid := range []int{hd.Pid(), gc} {
		if err := syscall.Kill(pid, 0); err != nil {
			t.Fatalf("process %d is gone: %v", pid, err)
		}
	}
}

// treeDigest is a digest of every entry under dir: its path, type, size
// and content. Entries this user cannot read are listed with their error
// (which is then part of the digest: it must not change either).
func treeDigest(t *testing.T, dir string) string {
	t.Helper()
	var lines []string
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(dir, p)
		if err != nil {
			lines = append(lines, rel+" ERR "+err.Error())
			return nil
		}
		line := rel + " " + d.Type().String()
		if d.Type().IsRegular() {
			if b, err := os.ReadFile(p); err == nil {
				sum := sha256.Sum256(b)
				line += " " + strconv.Itoa(len(b)) + " " + hex.EncodeToString(sum[:8])
			} else {
				line += " unreadable"
			}
		}
		lines = append(lines, line)
		return nil
	})
	sort.Strings(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return fmt.Sprintf("%d entries %s", len(lines), hex.EncodeToString(sum[:]))
}

// What cannot be mounted is refused with the reason and changes nothing:
// a wrong key, a gocryptfs without the mode, a cipher directory that is
// not there (never made), a volume created twice, overlays that would
// share a directory.
func TestHoldStackFailsClosed(t *testing.T) {
	rootfs, gocryptfs := stackEnv(t)
	cipher := stackVolume(t, gocryptfs)
	before := stackHostMounts(t)
	// something in it first
	hd := stackStart(t, gocryptfs, cipher, ownOverlay)
	stackRun(t, rootfs, hd, "own", `echo data > ~/f`)
	hd.Close()
	digest := treeDigest(t, cipher)
	start := func(v HoldVolume, overlays ...HoldOverlay) error {
		hd, err := StartHoldWith(HoldSpec{Volume: &v, Overlays: overlays}, stackOpts())
		if err == nil {
			hd.Close()
		}
		return err
	}
	refused := func(what string, err error, wants ...string) {
		t.Helper()
		if err == nil {
			t.Fatalf("%s: the hold started", what)
		}
		for _, want := range wants {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("%s: the refusal %q does not say %q", what, err, want)
			}
		}
		if now := treeDigest(t, cipher); now != digest {
			t.Fatalf("%s: the volume changed: %s, was %s", what, now, digest)
		}
		stackNoHostMounts(t, filepath.Dir(cipher), before)
	}

	t.Run("a wrong key", func(t *testing.T) {
		t0 := time.Now()
		refused("a wrong key", start(HoldVolume{Cipher: cipher, Bin: gocryptfs, Key: stackKey(t, "not-the-password")}, ownOverlay),
			"gocryptfs: it exited before serving the volume", "Password incorrect")
		if d := time.Since(t0); d > 8*time.Second {
			t.Errorf("the refusal took %v", d)
		}
	})
	t.Run("no key", func(t *testing.T) {
		refused("no key", start(HoldVolume{Cipher: cipher, Bin: gocryptfs}, ownOverlay), "no key")
		empty, w, _ := os.Pipe()
		w.Close()
		defer empty.Close()
		refused("an empty key", start(HoldVolume{Cipher: cipher, Bin: gocryptfs, Key: empty}, ownOverlay), "gocryptfs: it exited before serving the volume")
	})
	t.Run("a gocryptfs without the mode", func(t *testing.T) {
		stock := os.Getenv("XBIN_GOCRYPTFS_STOCK")
		if stock == "" {
			stackSkip(t, "XBIN_GOCRYPTFS_STOCK is not set: it names a gocryptfs WITHOUT -xbin-fuse-fd (any distribution's) — the case \"a stock binary is refused\" needs one")
		}
		err := start(HoldVolume{Cipher: cipher, Bin: stock, Key: stackKey(t, stackPassword)}, ownOverlay)
		if err != nil && strings.Contains(err.Error(), "start gocryptfs:") {
			// a distribution's gocryptfs is linked against its libraries,
			// and the hold has no loader for it: refused before it runs
			// (an operator is told it lacks the mode earlier, by the probe,
			// which runs it on the host)
			refused("a stock gocryptfs", err, "start gocryptfs:")
			return
		}
		refused("a stock gocryptfs", err, "gocryptfs: it exited before serving the volume", "xbin-fuse-fd")
	})
	t.Run("no gocryptfs", func(t *testing.T) {
		refused("no gocryptfs", start(HoldVolume{Cipher: cipher, Bin: "/nonexistent/gocryptfs", Key: stackKey(t, stackPassword)}, ownOverlay), "open gocryptfs")
	})
	t.Run("the cipher directory is not there", func(t *testing.T) {
		gone := filepath.Join(filepath.Dir(cipher), "gone")
		refused("no cipher directory", start(HoldVolume{Cipher: gone, Bin: gocryptfs, Key: stackKey(t, stackPassword)}, ownOverlay), "the volume's cipher directory")
		if _, err := os.Lstat(gone); err == nil {
			t.Fatal("the missing cipher directory was made")
		}
		// a dangling link where it should be (the other disk is not mounted)
		link := filepath.Join(filepath.Dir(cipher), "link")
		if err := os.Symlink(gone, link); err != nil {
			t.Fatal(err)
		}
		refused("a dangling link", start(HoldVolume{Cipher: link, Bin: gocryptfs, Key: stackKey(t, stackPassword)}, ownOverlay), "the volume's cipher directory")
	})
	t.Run("an empty directory is not a volume", func(t *testing.T) {
		empty := filepath.Join(filepath.Dir(cipher), "empty")
		mkdir(t, empty)
		refused("an empty directory", start(HoldVolume{Cipher: empty, Bin: gocryptfs, Key: stackKey(t, stackPassword)}, ownOverlay), "gocryptfs: it exited before serving the volume")
		if ents, _ := os.ReadDir(empty); len(ents) != 0 {
			t.Fatalf("mounting an empty directory made a volume in it: %v", ents)
		}
	})
	t.Run("a volume is created once", func(t *testing.T) {
		err := InitVolume(HoldVolume{Cipher: cipher, Bin: gocryptfs, Key: stackKey(t, "another-password")}, stackOpts())
		refused("a second -init", err, "gocryptfs -init")
	})
	t.Run("overlays", func(t *testing.T) {
		v := func() HoldVolume { return HoldVolume{Cipher: cipher, Bin: gocryptfs, Key: stackKey(t, stackPassword)} }
		refused("two overlays over one upper", start(v(), ownOverlay, HoldOverlay{Name: "twin", Upper: "home", Work: "work2"}), "would share a directory")
		refused("an upper inside another's", start(v(), ownOverlay, HoldOverlay{Name: "inner", Upper: "home/sub", Work: "work2"}), "would share a directory")
		refused("a bad name", start(v(), HoldOverlay{Name: "../x", Upper: "home", Work: "work"}), "not a plain name")
		refused("a path that climbs", start(v(), HoldOverlay{Name: "x", Upper: "../home", Work: "work"}), "not plain paths")
		refused("a lower that is not there", start(v(), HoldOverlay{Name: "x", Lower: "nope", Upper: "u", Work: "w"}), "nope in the volume")
		refused("a mix", func() error {
			hd, err := StartHoldWith(HoldSpec{Lower: "/tmp", Upper: "/tmp/u", Work: "/tmp/w", Volume: &HoldVolume{Cipher: cipher, Bin: gocryptfs, Key: stackKey(t, stackPassword)}}, stackOpts())
			if err == nil {
				hd.Close()
			}
			return err
		}(), "named overlays only")
	})
	t.Run("a hold of one overlay takes no names", func(t *testing.T) {
		lower, upper, work := holdDirs(t)
		hd, err := StartHold(HoldSpec{Lower: lower, Upper: upper, Work: work}, os.Getuid(), os.Getgid())
		if err != nil {
			t.Fatal(err)
		}
		defer hd.Close()
		if err := hd.AddOverlay(HoldOverlay{Name: "x", Upper: "u", Work: "w"}); err == nil {
			t.Error("AddOverlay on a hold of one overlay")
		}
		if err := hd.DropOverlay("x"); err == nil {
			t.Error("DropOverlay on a hold of one overlay")
		}
		if f, err := hd.Raw(); err == nil {
			f.Close()
			t.Error("Raw on a hold of one overlay")
		}
		if f, err := hd.MountOf("own"); err == nil {
			f.Close()
			t.Error("MountOf on a hold of one overlay")
		}
		f, err := hd.Mount() // (and it still serves its overlay)
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
	})
	t.Run("a stack's overlays are cloned by name", func(t *testing.T) {
		hd := stackStart(t, gocryptfs, cipher, ownOverlay)
		if f, err := hd.Mount(); err == nil {
			f.Close()
			t.Fatal("Mount on a stack")
		}
	})
}

// Overlays come and go while the stack runs: a copy-on-write view over
// the person's home in the SAME volume reads the home as it is now, keeps
// its writes in its own layer, and leaves the home as it was.
func TestHoldStackOverlays(t *testing.T) {
	rootfs, gocryptfs := stackEnv(t)
	cipher := stackVolume(t, gocryptfs)
	hd := stackStart(t, gocryptfs, cipher, ownOverlay)
	stackRun(t, rootfs, hd, "own", `cd ~ && echo real > a && mkdir d && echo deep > d/f`)

	if _, err := hd.MountOf("copy-1"); err == nil || !strings.Contains(err.Error(), `no overlay "copy-1"`) {
		t.Fatalf("a clone of an overlay that is not mounted: %v", err)
	}
	copy1 := HoldOverlay{Name: "copy-1", Lower: "home", Upper: "copies/hc_1/upper", Work: "copies/hc_1/work"}
	if err := hd.AddOverlay(copy1); err != nil {
		t.Fatalf("add the copy: %v", err)
	}
	if err := hd.AddOverlay(copy1); err == nil || !strings.Contains(err.Error(), "already mounted") {
		t.Fatalf("the same overlay twice: %v", err)
	}
	if err := hd.AddOverlay(HoldOverlay{Name: "copy-2", Lower: "home", Upper: "copies/hc_1/upper", Work: "copies/hc_2/work"}); err == nil || !strings.Contains(err.Error(), "would share a directory") {
		t.Fatalf("a second overlay over the copy's upper: %v", err)
	}
	out := stackRun(t, rootfs, hd, "copy-1", `cd ~ && cat a d/f && echo changed > a && echo new > only-in-the-copy && rm d/f && ls`)
	wantAll(t, "the copy", out, "real", "deep", "only-in-the-copy")
	// the home is as it was
	out = stackRun(t, rootfs, hd, "own", `cd ~ && cat a d/f; ls; echo later > made-later`)
	wantAll(t, "the home after the copy wrote", out, "real", "deep")
	if strings.Contains(out, "only-in-the-copy") || strings.Contains(out, "changed") {
		t.Fatalf("the copy's writes reached the home:\n%s", out)
	}
	// the copy sees what the home got since, and keeps its own
	out = stackRun(t, rootfs, hd, "copy-1", `cd ~ && cat a made-later only-in-the-copy; test -e d/f || echo d-f-''gone`)
	wantAll(t, "the copy, again", out, "changed", "later", "new", "d-f-gone")
	// its layer is where the spec says, inside the volume
	out = stackRun(t, rootfs, hd, "raw", `ls ~/copies/hc_1/upper && cat ~/copies/hc_1/upper/a ~/home/a`)
	wantAll(t, "the layer in the volume", out, "only-in-the-copy", "changed", "real")

	if err := hd.DropOverlay("copy-1"); err != nil {
		t.Fatalf("drop the copy: %v", err)
	}
	if err := hd.DropOverlay("copy-1"); err == nil {
		t.Fatal("dropped twice")
	}
	if _, err := hd.MountOf("copy-1"); err == nil {
		t.Fatal("a clone of a dropped overlay")
	}
	// dropped is unmounted, not removed: mounted again it has its writes
	if err := hd.AddOverlay(copy1); err != nil {
		t.Fatalf("add the copy again: %v", err)
	}
	out = stackRun(t, rootfs, hd, "copy-1", `cat ~/a ~/only-in-the-copy`)
	wantAll(t, "the copy mounted again", out, "changed", "new")

	// a link where an overlay's directory should be is refused, not followed
	stackRun(t, rootfs, hd, "raw", `ln -s home ~/planted && mkdir ~/realdir && ln -s ../home ~/realdir/upper`)
	for _, o := range []HoldOverlay{
		{Name: "via-link", Upper: "planted", Work: "w1"},
		{Name: "via-deep-link", Upper: "realdir/upper", Work: "w2"},
	} {
		if err := hd.AddOverlay(o); err == nil || !strings.Contains(err.Error(), "not a directory of its own") {
			t.Fatalf("overlay %s over a link: %v", o.Name, err)
		}
	}
}

// A hold's lock: held for as long as the hold lives, by the hold alone.
func TestHoldStackLock(t *testing.T) {
	_, gocryptfs := stackEnv(t)
	cipher := stackVolume(t, gocryptfs)
	lockPath := filepath.Join(filepath.Dir(cipher), "lock")
	open := func() *os.File {
		f, err := os.OpenFile(lockPath, os.O_RDONLY|os.O_CREATE, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	lock := open()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	o := stackOpts()
	o.Lock = lock
	hd, err := StartHoldWith(HoldSpec{Volume: &HoldVolume{Cipher: cipher, Bin: gocryptfs, Key: stackKey(t, stackPassword)}, Overlays: []HoldOverlay{ownOverlay}}, o)
	if err != nil {
		t.Fatal(err)
	}
	defer hd.Close()
	lock.Close() // ours is closed (StartHoldWith did already); the hold has its own
	other := open()
	defer other.Close()
	if err := syscall.Flock(int(other.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
		t.Fatal("the volume's lock was free while its hold was up")
	}
	hd.Close()
	if err := syscall.Flock(int(other.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatalf("the lock is still held after the hold ended: %v", err)
	}
}

// Stacks started and ended leave no process and no mount, and each start
// finds what the last one left.
func TestHoldStackCycles(t *testing.T) {
	rootfs, gocryptfs := stackEnv(t)
	cipher := stackVolume(t, gocryptfs)
	before := stackHostMounts(t)
	n := 30
	if testing.Short() {
		n = 5
	}
	var pids []int
	for i := 0; i < n; i++ {
		hd := stackStart(t, gocryptfs, cipher, ownOverlay)
		pids = append(pids, hd.Pid(), stackGocryptfsPid(t, hd))
		if i%10 == 0 {
			out := stackRun(t, rootfs, hd, "own", fmt.Sprintf("cat ~/n 2>/dev/null; echo %d > ~/n", i))
			if want := fmt.Sprint(i - 10); i > 0 && !strings.Contains(out, want) {
				t.Fatalf("cycle %d: the volume lost the last write (want %s):\n%s", i, want, out)
			}
		}
		hd.Close()
	}
	for _, pid := range pids {
		if err := syscall.Kill(pid, 0); err == nil {
			t.Fatalf("process %d is still running", pid)
		}
	}
	stackNoHostMounts(t, filepath.Dir(cipher), before)
}

// The review's H1, on a stack: gocryptfs stops answering, a request times
// out — and the hold is ENDED by that, so no later request can be paired
// with the late answer. Before, the next Raw got the stale "ok" without a
// mount and the MountOf after it got the RAW VOLUME where a session's
// overlay was asked for.
func TestHoldStackRequestThatFailsEndsTheHold(t *testing.T) {
	rootfs, gocryptfs := stackEnv(t)
	cipher := stackVolume(t, gocryptfs)
	copy1 := HoldOverlay{Name: "copy-1", Lower: "home", Upper: "copies/hc_1/upper", Work: "copies/hc_1/work"}

	t.Run("a request that times out", func(t *testing.T) {
		hd := stackStart(t, gocryptfs, cipher, ownOverlay)
		stackRun(t, rootfs, hd, "own", `echo x > ~/f`)
		gc := stackGocryptfsPid(t, hd)
		old := holdWait
		holdWait = 400 * time.Millisecond
		defer func() { holdWait = old }()
		if err := syscall.Kill(gc, syscall.SIGSTOP); err != nil { // the volume answers nothing
			t.Fatal(err)
		}
		defer syscall.Kill(gc, syscall.SIGCONT)
		// the init has to make the overlay's directories in the volume: it waits
		err := hd.AddOverlay(copy1)
		if err == nil || !strings.Contains(err.Error(), "the hold was ended") {
			t.Fatalf("a request the hold could not answer in time: %v", err)
		}
		select {
		case <-hd.Done():
		case <-time.After(10 * time.Second):
			t.Fatal("the hold was not ended by the request that timed out")
		}
		_ = syscall.Kill(gc, syscall.SIGCONT) // (gone with its pid namespace: nothing answers late)
		if f, err := hd.Raw(); err == nil {
			f.Close()
			t.Fatal("the volume from a hold whose request failed")
		}
		if f, err := hd.MountOf("own"); err == nil {
			var sfs syscall.Statfs_t
			_ = syscall.Fstatfs(int(f.Fd()), &sfs)
			f.Close()
			t.Fatalf("a mount from a hold whose request failed (filesystem type %#x)", sfs.Type)
		}
		for _, pid := range []int{hd.Pid(), gc} {
			if syscall.Kill(pid, 0) == nil {
				t.Fatalf("process %d is still there", pid)
			}
		}
	})

	t.Run("an answer to another request", func(t *testing.T) {
		hd := stackStart(t, gocryptfs, cipher, ownOverlay)
		// the volume, asked for by nobody: its answer waits on the socket
		if _, err := hd.sock.Write([]byte("77 raw")); err != nil {
			t.Fatal(err)
		}
		time.Sleep(150 * time.Millisecond)
		f, err := hd.MountOf("own")
		if err == nil {
			var sfs syscall.Statfs_t
			_ = syscall.Fstatfs(int(f.Fd()), &sfs)
			f.Close()
			t.Fatalf("MountOf took another request's answer (filesystem type %#x: %#x is FUSE, the raw volume)", sfs.Type, fuseMagic)
		}
		if !strings.Contains(err.Error(), `answered request 1 with "77 ok"`) {
			t.Fatalf("the error: %v", err)
		}
		select {
		case <-hd.Done():
		case <-time.After(10 * time.Second):
			t.Fatal("the hold was not ended")
		}
	})

	t.Run("a clone is checked to be what was asked for", func(t *testing.T) {
		hd := stackStart(t, gocryptfs, cipher, ownOverlay)
		if err := hd.AddOverlay(copy1); err != nil {
			t.Fatal(err)
		}
		raw, own, cp := stackClone(t, hd, "raw"), stackClone(t, hd, "own"), stackClone(t, hd, "copy-1")
		defer raw.Close()
		defer own.Close()
		defer cp.Close()
		check := func(f *os.File, what string) error {
			hd.mu.Lock()
			defer hd.mu.Unlock()
			return hd.checkClone(int(f.Fd()), what)
		}
		for _, ok := range []struct {
			f    *os.File
			what string
		}{{raw, rootVolume}, {own, rootOverlay("own")}, {cp, rootOverlay("copy-1")}} {
			if err := check(ok.f, ok.what); err != nil {
				t.Fatalf("%s's own clone: %v", ok.what, err)
			}
		}
		// (the volume and an overlay are two filesystems: two devices. The
		// check asks the kernel for the root's device and inode and nothing
		// of the filesystem's server.)
		for _, bad := range []struct {
			name string
			f    *os.File
			what string
			says string
		}{
			{"the volume for an overlay", raw, rootOverlay("own"), "another mount than was asked for"},
			{"an overlay for the volume", own, rootVolume, "another mount than was asked for"},
			{"another overlay", cp, rootOverlay("own"), "another mount than was asked for"},
			{"the home for a copy", own, rootOverlay("copy-1"), "another mount than was asked for"},
			{"an overlay the hold never named", own, rootOverlay("copy-2"), "never said it has"},
		} {
			if err := check(bad.f, bad.what); err == nil || !strings.Contains(err.Error(), bad.says) {
				t.Errorf("%s: %v, want %q", bad.name, err, bad.says)
			}
		}
		// a dropped overlay is forgotten: its name answers nothing any more
		if err := hd.DropOverlay("copy-1"); err != nil {
			t.Fatal(err)
		}
		if err := check(cp, rootOverlay("copy-1")); err == nil {
			t.Error("a dropped overlay's clone still passes for it")
		}
		// and the hold is as it was: refusals ended nothing
		f, err := hd.MountOf("own")
		if err != nil {
			t.Fatalf("the hold after the checks: %v", err)
		}
		f.Close()
	})
}

// A stack's hold makes nothing at a fixed path either: files at the old
// names stop it no more than a hold of one overlay, and its mount point
// is gone from the base directory once it is up.
func TestHoldStackBaseDirectoryIsPrivate(t *testing.T) {
	_, gocryptfs := stackEnv(t)
	cipher := stackVolume(t, gocryptfs)
	tmp := filepath.Join(t.TempDir(), "tmp")
	mkdir(t, tmp)
	for _, name := range []string{"bxhold.1", "bxroot.1"} {
		if err := os.WriteFile(filepath.Join(tmp, name), []byte("someone else's\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TMPDIR", tmp)
	hd := stackStart(t, gocryptfs, cipher, ownOverlay)
	if got := names(t, tmp); got != "bxhold.1 bxroot.1" {
		t.Fatalf("with the stack up the temp directory holds %q", got)
	}
	hd.Close()
	// … and with a base directory, there
	base := filepath.Join(t.TempDir(), "xbin-0a1b2c3d", "sbx")
	useBaseDir(t, base)
	if err := InitVolume(HoldVolume{Cipher: filepath.Join(t.TempDir(), "nope"), Bin: gocryptfs, Key: stackKey(t, stackPassword)}, stackOpts()); err == nil {
		t.Fatal("a volume was created in a directory that is not there")
	}
	hd = stackStart(t, gocryptfs, cipher, ownOverlay)
	defer hd.Close()
	if got := names(t, base); got != "" {
		t.Fatalf("with the stack up the base directory holds %q", got)
	}
	if got := names(t, tmp); got != "bxhold.1 bxroot.1" {
		t.Fatalf("the temp directory holds %q", got)
	}
}

// procStatus is the fields of /proc/<pid>/status.
func procStatus(t *testing.T, pid int) map[string]string {
	t.Helper()
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, line := range strings.Split(string(b), "\n") {
		if k, v, ok := strings.Cut(line, ":"); ok {
			out[k] = strings.TrimSpace(v)
		}
	}
	return out
}

// gocryptfs runs with the capabilities it needs and no others, and with
// no_new_privs set — and with them a home does what a home has to: its
// person's root reads, re-modes, re-times and gives away files that
// another uid of the session made private, and that uid owns what it makes.
func TestHoldStackGocryptfsIsConfined(t *testing.T) {
	rootfs, gocryptfs := stackEnv(t)
	cipher := stackVolume(t, gocryptfs)
	hd := stackStart(t, gocryptfs, cipher, ownOverlay)
	gc := stackGocryptfsPid(t, hd)

	var mask uint64
	for _, c := range gocryptfsCaps(stackRangeMode()) {
		mask |= 1 << uint(c)
	}
	want := fmt.Sprintf("%016x", mask)
	st := procStatus(t, gc)
	for _, set := range []string{"CapPrm", "CapEff", "CapBnd"} {
		if st[set] != want {
			t.Errorf("gocryptfs's %s is %s, want %s (exactly gocryptfsCaps)", set, st[set], want)
		}
	}
	for _, set := range []string{"CapInh", "CapAmb"} {
		if st[set] != "0000000000000000" {
			t.Errorf("gocryptfs's %s is %s, want none", set, st[set])
		}
	}
	if st["NoNewPrivs"] != "1" {
		t.Errorf("gocryptfs runs without no_new_privs (NoNewPrivs: %s)", st["NoNewPrivs"])
	}
	// what it must NOT have, named: the ones that reach beyond files
	for name, c := range map[string]uint{"CAP_SYS_ADMIN": 21, "CAP_SYS_PTRACE": 19, "CAP_NET_ADMIN": 12, "CAP_NET_RAW": 13, "CAP_SYS_MODULE": 16, "CAP_SETPCAP": 8, "CAP_SYS_RESOURCE": 24, "CAP_MKNOD": 27, "CAP_SYS_CHROOT": 18, "CAP_KILL": 5, "CAP_DAC_READ_SEARCH": 2} {
		for _, set := range []string{"CapPrm", "CapEff", "CapBnd"} {
			var have uint64
			fmt.Sscanf(st[set], "%x", &have)
			if have&(1<<c) != 0 {
				t.Errorf("gocryptfs has %s in %s", name, set)
			}
		}
	}
	// the hold's init keeps what it mounts with (its own sets are untouched)
	ist := procStatus(t, hd.Pid())
	var ieff uint64
	fmt.Sscanf(ist["CapEff"], "%x", &ieff)
	if ieff&(1<<21) == 0 {
		t.Errorf("the hold's init lost CAP_SYS_ADMIN (CapEff %s): it could not mount another overlay", ist["CapEff"])
	}
	if err := hd.AddOverlay(HoldOverlay{Name: "copy-1", Lower: "home", Upper: "copies/hc_1/upper", Work: "copies/hc_1/work"}); err != nil {
		t.Errorf("the init can no longer mount an overlay: %v", err)
	}

	if !stackRangeMode() {
		out := stackRun(t, rootfs, hd, "own", `cd ~ && echo x > f && chmod 600 f && mkdir -m 700 d && mv f d/ && cat d/f && rm -r d && echo ROOT-''OK`)
		wantAll(t, "the home as root (single uid)", out, "x", "ROOT-OK")
		t.Log("single-uid mapping here: the other-uid part is not run")
		return
	}
	as1000 := `setpriv --reuid=1000 --regid=1000 --clear-groups sh -c `
	out := stackRun(t, rootfs, hd, "own", `cd ~ && chmod 711 . && mkdir -m 777 pub &&
`+as1000+`'umask 077; echo private > ~/pub/p; mkdir ~/pub/d; echo inside > ~/pub/d/f; stat -c "made %u:%g %a %n" ~/pub/p ~/pub/d' &&
echo "read: $(cat pub/p) $(cat pub/d/f) $(ls pub/d)" &&
chmod 640 pub/p && stat -c 'mode %a' pub/p &&
touch -d @1000000000 pub/p && stat -c 'mtime %Y' pub/p &&
chown 2000:2000 pub/p && stat -c 'owner %u:%g' pub/p &&
chmod 2770 pub/d && stat -c 'dirmode %a' pub/d &&
echo by-root > given && chown 1000:1000 given && chmod 600 given && `+as1000+`'cat ~/given; echo more >> ~/given; stat -c "given %u:%g" ~/given' &&
rm -r pub && echo ALL-''DONE`)
	wantAll(t, "a home on the confined gocryptfs", out,
		"made 1000:1000 600 /home/h/pub/p", "made 1000:1000 700 /home/h/pub/d", // SETUID, SETGID: a file belongs to who made it
		"read: private inside f",       // DAC_OVERRIDE (and FOWNER: the overlay opens another uid's file O_NOATIME)
		"mode 640", "mtime 1000000000", // FOWNER
		"owner 2000:2000", // CHOWN
		"dirmode 2770",    // FSETID
		"by-root", "given 1000:1000", "ALL-DONE")
}

// End says so when a hold will not die: whoever asked for a key to be out
// of memory is not told "gone".
func TestHoldEndReportsAHoldThatWillNotDie(t *testing.T) {
	holdRootfs(t)
	lower, upper, work := holdDirs(t)
	hd, err := StartHold(HoldSpec{Lower: lower, Upper: upper, Work: work}, os.Getuid(), os.Getgid())
	if err != nil {
		t.Fatal(err)
	}
	pid := hd.Pid()
	kills := 0
	realKill, oldWait := killHold, endWait
	killHold = func(*os.Process) { kills++ } // a hold that no kill reaches
	endWait = 100 * time.Millisecond
	defer func() { killHold, endWait = realKill, oldWait }()
	t0 := time.Now()
	err = hd.End()
	if err == nil || !strings.Contains(err.Error(), "did not end") || !strings.Contains(err.Error(), fmt.Sprint(pid)) {
		t.Fatalf("End of a hold that will not die: %v", err)
	}
	if kills != 2 {
		t.Errorf("the hold was killed %d times, want twice (the kill is sent again before giving up)", kills)
	}
	if d := time.Since(t0); d < 2*endWait || d > 5*time.Second {
		t.Errorf("End took %v", d)
	}
	select {
	case <-hd.Done():
		t.Fatal("the stand-in let the hold die")
	default:
	}
	if err := hd.End(); err == nil { // asked again: still there, still said
		t.Fatal("a second End said the hold is gone")
	}
	// it dies after all: End then says so
	realKill(hd.cmd.Process)
	select {
	case <-hd.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the hold did not die")
	}
	if err := hd.End(); err != nil {
		t.Fatalf("End once the hold is gone: %v", err)
	}
	hd.Close()
}

// gocryptfs — the process that holds a home's key — is not dumpable: a
// process of the same uid WITHOUT CAP_SYS_PTRACE over it cannot read its
// /proc entries (what a dumpable process lets its own uid do), and so the
// kernel writes no core of it for a handler either.
//
// What this can and cannot see. From outside, the kernel shows only
// "dumpable, or not" — it cannot tell 0 (never dumped) from 2 (dumped as
// root to a pipe handler: what fs.suid_dumpable=2 makes of a process
// after a change of ids). That gocryptfs is at 0 again after it has taken
// on a caller's ids is tested inside the patch
// (hack/gocryptfs-patches/0002: TestAsUserKeepsUndumpable). And the
// hold's INIT cannot be looked at this way at all: it holds every
// capability, and the kernel refuses a reader with fewer whatever the
// flag says (red run on record). It sets the flag too; it never reads the
// key — it passes the pipe on.
func TestHoldStackKeyHoldersAreNotDumpable(t *testing.T) {
	rootfs, gocryptfs := stackEnv(t)
	for _, tool := range []string{"nsenter", "setpriv"} {
		if _, err := exec.LookPath(tool); err != nil {
			stackSkip(t, "no "+tool+" on this host (util-linux)")
		}
	}
	cipher := stackVolume(t, gocryptfs)
	hd := stackStart(t, gocryptfs, cipher, ownOverlay)
	if stackRangeMode() { // a create by another uid: gocryptfs changes its ids, twice
		stackRun(t, rootfs, hd, "own", `cd ~ && chmod 711 . && mkdir -m 777 pub && setpriv --reuid=1000 --regid=1000 --clear-groups sh -c 'echo x > ~/pub/f'`)
	}
	gc := stackGocryptfsPid(t, hd)
	// a reader in the hold's own user namespace, as its root — the uid of
	// both processes — with every capability but CAP_SYS_PTRACE
	read := func(pid int, file string, without string) (string, error) {
		args := []string{"-t", fmt.Sprint(hd.Pid()), "-U", "--preserve-credentials", "setpriv", "--inh-caps=-all"}
		if without != "" {
			args = append(args, "--bounding-set=-"+without)
		}
		args = append(args, "head", "-c", "1", fmt.Sprintf("/proc/%d/%s", pid, file))
		out, err := exec.Command("nsenter", args...).CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	for name, pid := range map[string]int{"gocryptfs": gc} {
		// the control: WITH the capability the same reader gets in — so a
		// refusal below is the dumpable flag's, not something else's
		if out, err := read(pid, "environ", ""); err != nil {
			t.Fatalf("%s: the control reader (with CAP_SYS_PTRACE) was refused too (%v: %s) — this test proves nothing here", name, err, out)
		}
		for _, file := range []string{"environ", "mem", "maps"} {
			if out, err := read(pid, file, "sys_ptrace"); err == nil {
				t.Errorf("%s is dumpable: its own uid, without CAP_SYS_PTRACE, read /proc/%d/%s", name, pid, file)
			} else if !strings.Contains(out, "Permission denied") && !strings.Contains(out, "Operation not permitted") {
				t.Errorf("%s: reading /proc/%d/%s failed another way: %s", name, pid, file, out)
			}
		}
	}
}

// A home's gocryptfs holds no more than it needs, as a volume's: no pages of
// 2 MB, whatever the system gives everybody, sixteen processors, and buffers
// for requests of 128 KiB, which is what the mount asks for.
func TestHoldStackGocryptfsHoldsLittle(t *testing.T) {
	rootfs, gocryptfs := stackEnv(t)
	if _, err := exec.LookPath("nsenter"); err != nil {
		stackSkip(t, "no nsenter on this host (util-linux)")
	}
	hd := stackStart(t, gocryptfs, stackVolume(t, gocryptfs), ownOverlay)
	out := stackRun(t, rootfs, hd, "own", `cd ~ && head -c 16000000 /dev/zero > big && cat big | wc -c`)
	wantAll(t, "a file of 16 MB", out, "16000000")
	gc := stackGocryptfsPid(t, hd)
	read := func(file string) string { // it isn't dumpable: as root of its user namespace
		b, err := exec.Command("nsenter", "-t", fmt.Sprint(hd.Pid()), "-U", "--preserve-credentials", "cat", fmt.Sprintf("/proc/%d/%s", gc, file)).Output()
		if err != nil {
			t.Fatalf("read gocryptfs's %s: %v", file, err)
		}
		return string(b)
	}
	want := []string{"PATH=/"}
	if runtime.GOMAXPROCS(0) > 16 {
		want = append(want, "GOMAXPROCS=16")
	}
	if env := strings.Split(strings.TrimSuffix(read("environ"), "\x00"), "\x00"); !slices.Equal(env, want) {
		t.Errorf("its environment is %q, want %q", env, want)
	}
	if _, kb, _ := strings.Cut(read("smaps_rollup"), "\nAnonHugePages:"); !strings.HasPrefix(strings.TrimSpace(kb), "0 kB") {
		t.Errorf("it holds huge pages: %.20s", strings.TrimSpace(kb))
	}
	if m := read("mountinfo"); !strings.Contains(m, ",max_read=131072") {
		t.Errorf("the volume is mounted for larger reads:\n%s", m)
	}
}

// stopProcess stops pid (SIGSTOP) and returns once EVERY thread of it is
// stopped — a stop is asked for and happens a moment later, and a test
// that goes on before it has is a test of something else. The answer
// lets it go on again.
func stopProcess(t *testing.T, pid int) (cont func()) {
	t.Helper()
	if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	cont = func() { _ = syscall.Kill(pid, syscall.SIGCONT) }
	deadline := time.Now().Add(15 * time.Second)
	for {
		all := true
		stats, _ := filepath.Glob(fmt.Sprintf("/proc/%d/task/*/stat", pid))
		for _, st := range stats {
			b, err := os.ReadFile(st)
			if err != nil {
				continue // (a thread that ended meanwhile)
			}
			// "pid (comm) S …": the state follows the last ")"
			rest := strings.TrimSpace(string(b[bytes.LastIndexByte(b, ')')+1:]))
			if rest == "" || (rest[0] != 'T' && rest[0] != 't') {
				all = false
			}
		}
		if all && len(stats) > 0 {
			return cont
		}
		if time.Now().After(deadline) {
			cont()
			t.Fatalf("process %d did not stop", pid)
		}
		time.Sleep(time.Millisecond)
	}
}

// xbind's own process is never held by a server that has stopped
// answering (the hold review's M-1, on a stack), in two halves, each with
// the server stopped BEFORE anything is asked:
//
// gocryptfs stopped — the check of a clone (of the home's overlay over the
// volume, and of the volume itself) and the clones themselves ask it
// nothing: all four return at once, with what was asked for.
//
// the hold's init stopped — a request for a clone gets no answer: it is
// GIVEN UP within its bound, the hold's lock is free for the next caller,
// the hold is kept; and when the init answers again, the late answer is
// drained, the next request gets ITS OWN answer, and no descriptor of the
// late clone is left behind.
//
// A request that CHANGES the stack and is not answered ends it
// (TestHoldStackRequestThatFailsEndsTheHold).
func TestHoldStackServerThatHasStopped(t *testing.T) {
	rootfs, gocryptfs := stackEnv(t)
	cipher := stackVolume(t, gocryptfs)
	hd := stackStart(t, gocryptfs, cipher, ownOverlay)
	stackRun(t, rootfs, hd, "own", `echo x > ~/f`)
	own, raw := stackClone(t, hd, "own"), stackClone(t, hd, "raw")
	defer own.Close()
	defer raw.Close()
	// what is open, by its number and what it leads to: a count would miss a clone
	// that is kept where something of an earlier test is closed meanwhile, or fail
	fds := func() map[string]bool {
		ents, err := os.ReadDir("/proc/self/fd")
		if err != nil {
			t.Fatal(err)
		}
		open := map[string]bool{}
		for _, e := range ents {
			if to, err := os.Readlink("/proc/self/fd/" + e.Name()); err == nil { // (the look's own is closed by now)
				open[e.Name()+" "+to] = true
			}
		}
		return open
	}
	before := fds()
	old := holdWait
	defer func() { holdWait = old }()
	// bounded fails the test when fn does not return — the bug this test
	// is about — after letting the stopped process go on, so the test ends
	bounded := func(what string, release func(), fn func() error) (error, time.Duration) {
		t.Helper()
		done := make(chan error, 1)
		began := time.Now()
		go func() { done <- fn() }()
		select {
		case err := <-done:
			return err, time.Since(began)
		case <-time.After(30 * time.Second):
			release()
			<-done
			t.Fatalf("%s did not return in 30 s: xbind was held by a process that does not answer", what)
			return nil, 0
		}
	}

	// ---- gocryptfs stopped
	holdWait = 5 * time.Second
	contGC := stopProcess(t, stackGocryptfsPid(t, hd))
	defer contGC()
	for what, f := range map[string]*os.File{rootOverlay("own"): own, rootVolume: raw} {
		if err, _ := bounded("the check of "+what, contGC, func() error {
			hd.mu.Lock()
			defer hd.mu.Unlock()
			return hd.checkClone(int(f.Fd()), what)
		}); err != nil {
			t.Fatalf("the check of %s with gocryptfs stopped: %v", what, err)
		}
	}
	for _, c := range []struct {
		what string
		get  func() (*os.File, error)
	}{
		{"a clone of the home's overlay", func() (*os.File, error) { return hd.MountOf("own") }},
		{"a clone of the volume", hd.Raw},
	} {
		err, took := bounded(c.what, contGC, func() error {
			f, err := c.get()
			if err == nil {
				f.Close()
			}
			return err
		})
		// (neither the init's open_tree nor the check asks gocryptfs
		// anything: the clone comes, well inside the bound)
		if err != nil || took >= holdWait {
			t.Fatalf("%s with gocryptfs stopped: %v after %s — it waited for a server that does not answer", c.what, err, took)
		}
	}
	contGC()

	// ---- the hold's init stopped: nothing answers
	holdWait = 500 * time.Millisecond
	contInit := stopProcess(t, hd.Pid())
	defer contInit()
	for i := 0; i < 2; i++ { // (twice: the first one's give-up let go of the hold's lock)
		err, took := bounded("a clone with the hold stopped", contInit, func() error {
			f, err := hd.MountOf("own")
			if err == nil {
				f.Close()
			}
			return err
		})
		if !errors.Is(err, ErrHoldSlow) || strings.Contains(err.Error(), "the hold was ended") {
			t.Fatalf("clone %d with the hold stopped: %v — want it given up, the hold kept", i+1, err)
		}
		if took < holdWait || took > 10*time.Second {
			t.Fatalf("clone %d was given up after %s (its bound is %s)", i+1, took, holdWait)
		}
	}
	hd.mu.Lock()
	given := len(hd.abandoned)
	hd.mu.Unlock()
	if given != 2 {
		t.Fatalf("%d requests are noted as given up, want 2", given)
	}
	select {
	case <-hd.Done():
		t.Fatal("a clone that was not answered in time ended the hold")
	default:
	}
	// it answers again: both late answers are there before the next
	// request's own, which is the third on the socket
	holdWait = old
	contInit()
	f, err := hd.MountOf("own")
	if err != nil {
		t.Fatalf("the request after the hold answers again: %v", err)
	}
	hd.mu.Lock()
	err, left := hd.checkClone(int(f.Fd()), rootOverlay("own")), len(hd.abandoned)
	hd.mu.Unlock()
	f.Close()
	if err != nil {
		t.Fatalf("what that request was handed is not its own answer: %v", err)
	}
	if left != 0 {
		t.Fatalf("%d of the given-up requests' answers were not drained", left)
	}
	for fd := range fds() {
		if !before[fd] {
			t.Fatalf("descriptor %s wasn't open before: a late answer's clone was kept", fd)
		}
	}
	if out := stackRun(t, rootfs, hd, "own", `cat ~/f`); !strings.Contains(out, "x") {
		t.Fatalf("the home after it all:\n%s", out)
	}
}

// Ending a hold kills its FUSE server ITSELF, not only its init. An init
// that waits for an answer its server has taken and not given is not
// woken by any signal — SIGKILL included — and the kernel kills the
// namespace's other processes only once its init has gone: a gocryptfs
// that had stopped answering kept the hold, itself and the volume's key
// alive against every kill, and End could only say so. Here no kill
// reaches the init at all (the stand-in): End still ends the hold,
// because the server is killed through the pidfd its init handed over,
// and the init goes with it.
func TestHoldEndKillsTheServerItself(t *testing.T) {
	_, gocryptfs := stackEnv(t)
	realKill, oldWait := killHold, endWait
	killHold = func(*os.Process) {} // the init: where no signal wakes it
	endWait = 5 * time.Second
	defer func() { killHold, endWait = realKill, oldWait }()
	end := func(t *testing.T, hd *Hold, server int) {
		t.Helper()
		defer realKill(hd.cmd.Process) // (the test's own tidying, should End fail)
		if err := hd.End(); err != nil {
			t.Fatalf("End of a hold whose init no kill reaches: %v — its server (pid %d) was not killed", err, server)
		}
		for _, pid := range []int{hd.Pid(), server} {
			if syscall.Kill(pid, 0) == nil {
				t.Fatalf("process %d is still there", pid)
			}
		}
	}
	t.Run("a stack's gocryptfs", func(t *testing.T) {
		cipher := stackVolume(t, gocryptfs)
		hd := stackStart(t, gocryptfs, cipher, ownOverlay)
		end(t, hd, stackGocryptfsPid(t, hd))
	})
	t.Run("an overlay's fuse-overlayfs", func(t *testing.T) {
		fuse := holdFlavours()[HoldFuse]
		if fuse == "" {
			stackSkip(t, "no fuse-overlayfs here (XBIN_FUSE_OVERLAYFS)")
		}
		lower, upper, work := holdDirs(t)
		hd, err := StartHold(HoldSpec{Lower: lower, Upper: upper, Work: work, Fuse: fuse}, os.Getuid(), os.Getgid())
		if err != nil {
			t.Fatal(err)
		}
		servers := descendants(t, hd.Pid(), "fuse-overlayfs")
		if len(servers) != 1 {
			t.Fatalf("the hold's fuse-overlayfs: %v", servers)
		}
		end(t, hd, servers[0])
	})
	t.Run("a kernel overlay has no server: its init is all there is", func(t *testing.T) {
		lower, upper, work := holdDirs(t)
		hd, err := StartHold(HoldSpec{Lower: lower, Upper: upper, Work: work}, os.Getuid(), os.Getgid())
		if err != nil {
			t.Fatal(err)
		}
		endWait = 100 * time.Millisecond
		defer func() { endWait = 5 * time.Second }()
		if err := hd.End(); err == nil {
			t.Fatal("End said a hold is gone whose init was never killed")
		}
		realKill(hd.cmd.Process)
		<-hd.Done()
	})
}

// gocryptfs holds the volume's lock ITSELF, for its own life (the review's
// E). The lock was the init's alone: a gocryptfs stuck in the kernel can
// outlive its init's exit, and a new hold then started a second server
// over the same cipher directory. Shown here with gocryptfs's very lock:
// the test takes a duplicate of the descriptor gocryptfs holds
// (pidfd_getfd — the same open file, so the same flock), ends the hold,
// and what is left of "gocryptfs's lock" still refuses a new one; let go,
// the volume is free.
func TestHoldStackGocryptfsHoldsTheLock(t *testing.T) {
	_, gocryptfs := stackEnv(t)
	cipher := stackVolume(t, gocryptfs)
	lockPath := filepath.Join(filepath.Dir(cipher), "lock")
	open := func() *os.File {
		f, err := os.OpenFile(lockPath, os.O_RDONLY|os.O_CREATE, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	lock := open()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	o := stackOpts()
	o.Lock = lock
	hd, err := StartHoldWith(HoldSpec{Volume: &HoldVolume{Cipher: cipher, Bin: gocryptfs, Key: stackKey(t, stackPassword)}, Overlays: []HoldOverlay{ownOverlay}}, o)
	if err != nil {
		t.Fatal(err)
	}
	defer hd.Close()
	lock.Close()
	gc := stackGocryptfsPid(t, hd)
	// which of gocryptfs's descriptors is the lock
	var held []int
	fds, err := os.ReadDir(fmt.Sprintf("/proc/%d/fd", gc))
	if err != nil {
		t.Fatalf("gocryptfs's descriptors: %v", err)
	}
	for _, e := range fds {
		if to, _ := os.Readlink(fmt.Sprintf("/proc/%d/fd/%s", gc, e.Name())); to == lockPath {
			n, _ := strconv.Atoi(e.Name())
			held = append(held, n)
		}
	}
	if len(held) != 1 {
		t.Fatalf("gocryptfs holds the volume's lock at %v (of %d descriptors): want exactly one — without it a gocryptfs that outlives its init serves a volume nothing has locked", held, len(fds))
	}
	// a duplicate of THAT descriptor: what stays open of the lock when
	// gocryptfs outlives the hold's init
	pidfd, err := unix.PidfdOpen(gc, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(pidfd)
	left, err := unix.PidfdGetfd(pidfd, held[0], 0)
	if err != nil {
		t.Fatalf("a duplicate of gocryptfs's lock: %v", err)
	}
	if err := hd.End(); err != nil {
		t.Fatal(err)
	}
	other := open()
	defer other.Close()
	if err := syscall.Flock(int(other.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
		unix.Close(left)
		t.Fatal("with the hold's init gone and gocryptfs's lock still open, the volume could be locked for a new hold")
	}
	unix.Close(left)
	if err := syscall.Flock(int(other.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatalf("once nothing of gocryptfs is left the lock is free: %v", err)
	}
}
