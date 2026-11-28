//go:build linux && integration

package homestore

// The migration engine on real holds, real gocryptfs, real confined runs
// of a bx built from this tree (D256; plans/homes/encrypted-homes.md
// §8.1 tests 6 and 7). Run with the rest of the live tests:
// go test -tags=integration ./internal/homestore/ -run TestMigrat.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/hometree"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/vault"
	"golang.org/x/sys/unix"
)

func init() {
	// the test binary is also the host-side snapshot taker (snapshotChild):
	// it runs under unshare, before TestMain's dispatch
	if root := os.Getenv("HOMESTORE_TEST_SNAPSHOT"); root != "" {
		os.Exit(snapshotChild(root, os.Getenv("HOMESTORE_TEST_SNAPSHOT_AT")))
	}
}

var (
	bxOnce sync.Once
	bxPath string
	bxErr  error
)

// migBx is bx built from this tree (CGO off, as a release builds it): the
// tool every confined run of a migration runs.
func migBx(t *testing.T) string {
	t.Helper()
	bxOnce.Do(func() {
		dir, err := os.MkdirTemp("", "homestore-bx-")
		if err != nil {
			bxErr = err
			return
		}
		afterTests = append(afterTests, func() { _ = os.RemoveAll(dir) })
		bxPath = filepath.Join(dir, "bx")
		repo, _ := filepath.Abs("../..")
		c := exec.Command("go", "build", "-o", bxPath, "./cmd/bx")
		c.Dir, c.Env = repo, append(os.Environ(), "CGO_ENABLED=0")
		if out, err := c.CombinedOutput(); err != nil {
			bxErr = fmt.Errorf("build bx: %v: %s", err, out)
		}
	})
	if bxErr != nil {
		t.Fatal(bxErr)
	}
	return bxPath
}

// migWorld is a world whose confined runs are sandboxed (as xbind's are
// with --isolate), and the options a migration of it runs with.
func migWorld(t *testing.T, mod func(*Options)) (*world, MigrateOptions) {
	t.Helper()
	w := newWorld(t, mod)
	confine.Configure(w.rootfs)
	t.Cleanup(func() { confine.Configure("") })
	if err := w.s.Probe(); err != nil {
		t.Fatalf("probe: %v", err)
	}
	// a small margin: the test's filesystem is the machine's
	return w, MigrateOptions{Tool: migBx(t), MarginPercent: 0.0001, MarginMin: 1 << 20}
}

// singleUID runs the rest of the test with sandboxes that map one uid (as
// a host with no sub-uid range): without newuidmap on PATH.
func singleUID(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	for _, tool := range []string{"unshare", "rm", "sh", "go"} {
		if p, err := exec.LookPath(tool); err == nil {
			_ = os.Symlink(p, filepath.Join(dir, tool))
		}
	}
	t.Setenv("PATH", dir)
	if r, _ := sandbox.IDMapStatus(os.Getuid(), os.Getgid()); r {
		t.Fatal("range mapping is still available")
	}
}

// fixtureScript builds a home with every kind of entry, as root in a
// sandbox with the home at /home/h: argv[1] "1" adds files of other uids.
const fixtureScript = `
import os, socket, sys
h = "/home/h"
multi = sys.argv[1] == "1"
big = sys.argv[2] == "1"
def w(rel, body, mode=0o644):
    p = os.path.join(h, rel)
    os.makedirs(os.path.dirname(p), exist_ok=True)
    with open(p, "wb") as f:
        f.write(body)
    os.chmod(p, mode)
w("plain.txt", b"hello\n")
w("empty", b"", 0o600)
w(".config/app/settings.json", b'{"theme":"dark"}\n', 0o600)
w("big.bin", bytes((i * 7) % 251 for i in range(3 << 20)), 0o644)
with open(h + "/sparse.img", "wb") as f:
    f.write(b"head")
    f.seek((5 << 30) if big else (64 << 20))
    f.write(b"tail")
with open(h + "/trailing-hole", "wb") as f:
    f.write(b"x")
    f.truncate(16 << 20)
w("links/a", b"linked\n")
os.makedirs(h + "/links/sub", exist_ok=True)
os.link(h + "/links/a", h + "/links/sub/b")
os.link(h + "/links/a", h + "/other-c")
w("pair1", b"pair\n", 0o600)
os.link(h + "/pair1", h + "/pair2")
os.symlink("plain.txt", h + "/rel-link")
os.symlink("/etc/hostname", h + "/abs-link")
os.symlink("no/where/at/all", h + "/dangling")
os.mkfifo(h + "/fifo", 0o620)
s = socket.socket(socket.AF_UNIX)
s.bind(h + "/sock")
s.close()
w("bin/tool", b"#!/bin/sh\necho tool\n", 0o755)
os.chmod(h + "/bin/tool", 0o6755)
os.makedirs(h + "/shared")
os.chmod(h + "/shared", 0o3777)
w("-leading-dash", b"dash\n")
w("q'u\"o\\te", b"quote\n")
w("new\nline", b"nl\n")
w("deep/" + "n" * 255, b"long name\n")
os.setxattr(h + "/plain.txt", "user.mime", b"text/plain")
os.setxattr(h + "/.config", "user.dir", bytes(range(256)))
if multi:
    os.makedirs(h + "/alice-files")
    w("alice-files/notes", b"alice's\n", 0o600)
    for p in ("alice-files", "alice-files/notes"):
        os.chown(h + "/" + p, 1000, 1000)
    w("bob.txt", b"bob's\n", 0o640)
    os.chown(h + "/bob.txt", 1001, 100)
    os.lchown(h + "/rel-link", 1000, 1000)
    os.chown(h + "/shared", 1000, 1000)
    os.chmod(h + "/shared", 0o3777)
w("locked/secret", b"s3cret\n", 0o000)
w("ro/file", b"read only\n", 0o444)
# times in the past, with nanoseconds: files, then directories bottom up
dirs = []
for root, ds, fs in os.walk(h):
    for n in fs + [d for d in ds if os.path.islink(os.path.join(root, d))]:
        p = os.path.join(root, n)
        k = len(p)
        os.utime(p, ns=(1500000000 * 10**9 + k, 1400000000 * 10**9 + 123456789 + k * 1001), follow_symlinks=False)
    dirs.append(root)
os.chmod(h + "/locked", 0o000)
os.chmod(h + "/ro", 0o555)
for d in sorted(dirs, key=len, reverse=True):
    os.utime(d, ns=(1500000000 * 10**9, 1300000000 * 10**9 + 987654321 + len(d)), follow_symlinks=False)
print("fixture ok")
`

// fixtureHome makes homes/<id> and fills it in a sandbox (other uids'
// files where the sandboxes map a range).
func (w *world) fixtureHome(id string, big bool) string {
	w.t.Helper()
	home := filepath.Join(w.root, "homes", id)
	if err := os.MkdirAll(home, 0o700); err != nil {
		w.t.Fatal(err)
	}
	multi, b := "0", "0"
	if rangeModeNow() {
		multi = "1"
	}
	if big {
		b = "1"
	}
	out := w.runSpec(nil, func(s *sandbox.Spec) {
		s.Binds = append(s.Binds, sandbox.Bind{Src: home, Dst: "/home/h"})
		s.Entry, s.Argv = "/usr/bin/python3", []string{"python3", "-I", "-c", fixtureScript, multi, b}
	}, "")
	if !strings.Contains(out, "fixture ok") {
		w.t.Fatalf("the fixture: %s", out)
	}
	return home
}

// rangeModeNow: the sandboxes map a range of uids now (PATH included).
func rangeModeNow() bool {
	r, _ := sandbox.IDMapStatus(os.Getuid(), os.Getgid())
	return r
}

// snapshot is homes/<id> as the host has it — every entry's lstat with
// atime and ctime, and each regular file's content — taken through a
// READ-ONLY bind in a user and mount namespace of its own, so that taking
// it moves no atime. Byte-level: anything that touched the tree shows.
func snapshot(t *testing.T, home string) string {
	t.Helper()
	at := t.TempDir()
	args := []string{"-U", "-m", "--map-root-user"}
	if rangeModeNow() {
		args = append(args, "--map-auto")
	}
	args = append(args, os.Args[0])
	c := exec.Command("unshare", args...)
	c.Env = append(os.Environ(), "HOMESTORE_TEST_SNAPSHOT="+home, "HOMESTORE_TEST_SNAPSHOT_AT="+at)
	var errb bytes.Buffer
	c.Stderr = &errb
	out, err := c.Output()
	if err != nil {
		t.Fatalf("snapshot of %s: %v: %s", home, err, errb.String())
	}
	return string(out)
}

// snapshotChild walks root through a read-only bind at at.
func snapshotChild(root, at string) int {
	fail := func(err error) int { fmt.Fprintln(os.Stderr, err); return 1 }
	if err := unix.Mount("", "/", "", unix.MS_REC|unix.MS_PRIVATE, ""); err != nil {
		return fail(err)
	}
	if err := unix.Mount(root, at, "", unix.MS_BIND, ""); err != nil {
		return fail(err)
	}
	// read-only, keeping the flags the kernel locks for a user namespace
	var sfs unix.Statfs_t
	if err := unix.Statfs(at, &sfs); err != nil {
		return fail(err)
	}
	flags := uintptr(unix.MS_REMOUNT | unix.MS_BIND | unix.MS_RDONLY)
	for st, ms := range map[int64]uintptr{unix.ST_NOSUID: unix.MS_NOSUID, unix.ST_NODEV: unix.MS_NODEV, unix.ST_NOEXEC: unix.MS_NOEXEC,
		unix.ST_NOATIME: unix.MS_NOATIME, unix.ST_NODIRATIME: unix.MS_NODIRATIME, unix.ST_RELATIME: unix.MS_RELATIME} {
		if sfs.Flags&st != 0 {
			flags |= ms
		}
	}
	if err := unix.Mount("", at, "", flags, ""); err != nil {
		return fail(fmt.Errorf("remount read-only: %w", err))
	}
	var walk func(dir, rel string) error
	walk = func(dir, rel string) error {
		var st unix.Stat_t
		if err := unix.Lstat(dir, &st); err != nil {
			return err
		}
		fmt.Printf("%q mode=%o uid=%d gid=%d size=%d nlink=%d ino=%d atime=%d.%d mtime=%d.%d ctime=%d.%d",
			rel, st.Mode, st.Uid, st.Gid, st.Size, st.Nlink, st.Ino, st.Atim.Sec, st.Atim.Nsec, st.Mtim.Sec, st.Mtim.Nsec, st.Ctim.Sec, st.Ctim.Nsec)
		switch st.Mode & unix.S_IFMT {
		case unix.S_IFREG:
			f, err := os.Open(dir)
			if err != nil {
				return err
			}
			h := sha256.New()
			_, err = io.Copy(h, f)
			f.Close()
			if err != nil {
				return err
			}
			fmt.Printf(" sha256=%x", h.Sum(nil))
		case unix.S_IFLNK:
			tgt, _ := os.Readlink(dir)
			fmt.Printf(" -> %q", tgt)
		}
		buf := make([]byte, 1<<16)
		if n, err := unix.Llistxattr(dir, buf); err == nil && n > 0 {
			names := strings.Split(strings.TrimRight(string(buf[:n]), "\x00"), "\x00")
			sort.Strings(names)
			for _, x := range names {
				v := make([]byte, 1<<16)
				m, _ := unix.Lgetxattr(dir, x, v)
				fmt.Printf(" %s=%x", x, v[:max(m, 0)])
			}
		}
		fmt.Println()
		if st.Mode&unix.S_IFMT != unix.S_IFDIR {
			return nil
		}
		ents, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, e := range ents {
			if err := walk(filepath.Join(dir, e.Name()), rel+"/"+e.Name()); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(at, "."); err != nil {
		return fail(err)
	}
	return 0
}

// sumOf is bx __treesum of the plaintext home in a confined run.
func (w *world) sumOf(o MigrateOptions, home string) hometree.Sum {
	w.t.Helper()
	sum, err := w.s.treesum(context.Background(), o, []sandbox.Bind{confine.At(home, srcMount, true)}, srcMount)
	if err != nil {
		w.t.Fatalf("treesum %s: %v", home, err)
	}
	return sum
}

// volumeSum is bx __treesum of a's volume's home, through a hold of the
// volume ALONE, whatever its state — taken before any session: a kernel
// overlay's first mount writes its own user.overlay.uuid on its upper's
// root (measured: kernel 7.2), which is the volume's home/.
func (w *world) volumeSum(o MigrateOptions, a Account) hometree.Sum {
	w.t.Helper()
	h, gone, err := w.s.startVolumeHold(a, nil)
	if err != nil {
		w.t.Fatalf("open %s's volume: %v", a.ID, err)
	}
	defer gone()
	defer func() { _ = h.End() }()
	b, done, err := confine.MountedVolume(rawOf{h}, volMount, true)
	if err != nil {
		w.t.Fatal(err)
	}
	defer done()
	sum, err := w.s.treesum(context.Background(), o, []sandbox.Bind{b}, volMount+"/"+volHome)
	if err != nil {
		w.t.Fatalf("treesum of %s's volume: %v", a.ID, err)
	}
	return sum
}

func (w *world) migrate(a Account, o MigrateOptions) Outcome {
	w.t.Helper()
	out, err := w.s.Migrate(context.Background(), a, o)
	if err != nil {
		w.t.Fatalf("migrate %s: %v", a.ID, err)
	}
	return out
}

// statScript lists what a session sees of the fixture: owner, mode, size,
// type and content of each entry, sorted.
const statScript = `cd /home/h && find . -mindepth 1 -printf '%U:%G %m %y %p\n' | sort && find . -type f -printf '%s %n %p\n' | sort && cat plain.txt links/sub/b locked/secret && readlink dangling && head -c 4 sparse.img && tail -c 4 sparse.img && echo`

// A home with every kind of entry is moved into its volume and verified:
// the volume's digest is the home's; the home's own digest is what it was
// before, and nothing under homes/<id> changed — not a byte, not an
// atime, not a ctime, not a directory's mtime; a session then gets the
// volume — the same entries, owners, modes and content — and its mount
// table has no trace of the kept original. In both uid modes.
func TestMigrateEveryKindOfEntry(t *testing.T) {
	for _, mode := range []string{"range", "single"} {
		t.Run(mode, func(t *testing.T) {
			if mode == "single" {
				singleUID(t)
			} else if !rangeModeNow() {
				t.Skip("no sub-uid range here")
			}
			w, o := migWorld(t, nil)
			alice := acct("alice")
			home := w.fixtureHome("alice", mode == "range")
			before := snapshot(t, home)
			sum0 := w.sumOf(o, home)
			if snapshot(t, home) != before {
				t.Fatal("a digest of the home changed the home")
			}
			// what a session on the plaintext home saw
			plainView := w.runSpec(nil, func(s *sandbox.Spec) {
				s.Binds = append(s.Binds, sandbox.Bind{Src: home, Dst: "/home/h", RO: true})
			}, statScript)
			began := time.Now()
			out := w.migrate(alice, o)
			took := time.Since(began)
			if out.Result != ResultEncrypted || out.State != StateEncrypted || out.Digest != sum0.Digest || out.Kept == nil || out.Kept.Path != "homes/alice" {
				t.Fatalf("the outcome: %+v (the home's digest %s)", out, sum0.Digest)
			}
			t.Logf("%s mode: %d entries, %d bytes moved in %s (%d files written, %d steps)", mode, sum0.Entries, sum0.Bytes, took, out.Copied, out.Steps)
			if got := w.volumeSum(o, alice); got.Digest != sum0.Digest {
				t.Fatalf("the volume's digest %s, the home's %s", got.Digest, sum0.Digest)
			}
			if sum1 := w.sumOf(o, home); sum1.Digest != sum0.Digest {
				t.Fatal("the home's own digest changed")
			}
			if after := snapshot(t, home); after != before {
				t.Fatalf("homes/alice changed:\nbefore:\n%s\nafter:\n%s", before, after)
			}
			// the state, on disk
			st, err := readState(w.s.dir(alice), alice)
			if err != nil || st.State != StateEncrypted || st.Migration == nil || st.Migration.Digest != sum0.Digest || st.Migration.Verified == 0 {
				t.Fatalf("state.json: %+v %v", st, err)
			}
			if _, ok, _ := w.s.recorded(alice); !ok {
				t.Fatal("the encrypted home is not in xbind's record")
			}
			// a session: the volume, with what the plaintext home had
			l, err := w.s.Acquire(alice)
			if err != nil {
				t.Fatal(err)
			}
			encView := w.run(l, statScript)
			mounts := w.run(l, `cat /proc/self/mountinfo`)
			_ = l.Release()
			if encView != plainView {
				t.Fatalf("a session's view of the volume is not the home's:\nplaintext:\n%s\nvolume:\n%s", plainView, encView)
			}
			for _, line := range strings.Split(mounts, "\n") {
				if f := strings.Fields(line); len(f) > 4 && (strings.Contains(f[3], "/homes/alice") || strings.Contains(f[3], w.root)) {
					t.Fatalf("the session's mount table shows the kept original: %s", line)
				}
			}
			if !strings.Contains(mounts, " /home/h ") {
				t.Fatalf("no home in the session's mounts:\n%s", mounts)
			}
			if after := snapshot(t, home); after != before {
				t.Fatal("a session on the volume changed the kept original")
			}
			// the policy: encrypted, and never the kept original
			p := &Policy{Store: w.s, UID: func(id string) (string, bool) { return alice.Instance, id == "alice" }}
			if h, err := p.Look("alice"); err != nil || !h.Encrypted {
				t.Fatalf("Look after the flip: %+v %v", h, err)
			}
			if _, err := p.UsePlain("alice", Pin{}); !errors.Is(err, ErrNowEncrypted) {
				t.Fatalf("a plain use after the flip: %v", err)
			}
			// again: nothing to do
			if again := w.migrate(alice, o); again.Result != ResultEncrypted || len(again.Notes) == 0 {
				t.Fatalf("a second run: %+v", again)
			}
			if after := snapshot(t, home); after != before {
				t.Fatal("a second run changed the kept original")
			}
		})
	}
}

// The copy killed at 12 exact points (the copier SIGKILLs itself at a
// count of its changes — a hook, not a timing), each followed by a run
// again: encrypted, with the home's digest, and the home unchanged.
func TestMigrateCopyKilled(t *testing.T) {
	w, o := migWorld(t, nil)
	// how many changes a whole copy makes
	ref := acct("ref")
	w.fixtureHome("ref", false)
	full := w.migrate(ref, o)
	if full.Result != ResultEncrypted || full.Steps < 40 {
		t.Fatalf("the reference run: %+v", full)
	}
	var points []int64
	for n := int64(1); n < full.Steps-1; n = n*3/2 + 1 {
		points = append(points, n)
	}
	points = append(points, full.Steps-1)
	if len(points) < 10 {
		t.Fatalf("%d kill points over %d steps", len(points), full.Steps)
	}
	for i, n := range points {
		id := "kill" + strconv.Itoa(i)
		a := acct(id)
		home := w.fixtureHome(id, false)
		before := snapshot(t, home)
		sum0 := w.sumOf(o, home)
		w.s.toolEnv = []string{hometree.StopAfterEnv + "=" + strconv.FormatInt(n, 10)}
		out := w.migrate(a, o)
		w.s.toolEnv = nil
		if out.Result != ResultMigrating || !strings.Contains(out.Why, "the copy did not finish") {
			t.Fatalf("killed at %d: %+v", n, out)
		}
		if st, _ := w.s.StateOf(a); st != StateMigrating {
			t.Fatalf("killed at %d: the state is %s", n, st)
		}
		// as after a restart: another Store over the workspace
		w.s = w.store(w.s.o.Gocryptfs, w.barrier, nil)
		if err := w.s.Probe(); err != nil {
			t.Fatal(err)
		}
		out = w.migrate(a, o)
		if out.Result != ResultEncrypted || out.Digest != sum0.Digest {
			t.Fatalf("killed at %d of %d, run again: %+v", n, full.Steps, out)
		}
		if got := w.volumeSum(o, a); got.Digest != sum0.Digest {
			t.Fatalf("killed at %d: the volume's digest %s, the home's %s", n, got.Digest, sum0.Digest)
		}
		if after := snapshot(t, home); after != before {
			t.Fatalf("killed at %d: the home changed", n)
		}
	}
	t.Logf("killed at %v of %d steps, each resumed to the home's digest", points, full.Steps)
}

// A crash at every point of the run after the copy — between the digests,
// before and after the volume was synced, before the flip, DURING the
// flip's write (its temporary file written, not renamed) and after it
// (renamed, xbind's record not yet written): the state is migrating or
// encrypted, never anything else, encrypted only with the verified
// digest, and a run again finishes.
func TestMigrateCrashPoints(t *testing.T) {
	w, o := migWorld(t, nil)
	crash := errors.New("crashed here (a test's hook)")
	cases := []struct {
		point string
		write func(dir string, st stateFile) error // the flip's write, as it crashes
		want  State
	}{
		{point: "created", want: StateMigrating},
		{point: "copied", want: StateMigrating},
		{point: "dest-summed", want: StateMigrating},
		{point: "synced", want: StateMigrating},
		{point: "source-summed", want: StateMigrating},
		{point: "verified", want: StateMigrating},
		{point: "flip", want: StateMigrating},
		{point: "write-before-rename", want: StateMigrating, write: func(dir string, st stateFile) error {
			// the new state's bytes in a temporary file beside state.json; no rename
			f, err := os.CreateTemp(dir, ".state.json.*.tmp")
			if err != nil {
				return err
			}
			fmt.Fprintf(f, `{"v":1,"state":"encrypted","account":%q,"instance":%q}`, st.Account, st.Instance)
			f.Close()
			return crash
		}},
		{point: "write-after-rename", want: StateEncrypted, write: func(dir string, st stateFile) error {
			if err := writeState(dir, st); err != nil {
				return err
			}
			return crash // (before xbind's record)
		}},
	}
	for i, c := range cases {
		t.Run(c.point, func(t *testing.T) {
			id := "crash" + strconv.Itoa(i)
			a := acct(id)
			home := w.fixtureHome(id, false)
			before := snapshot(t, home)
			sum0 := w.sumOf(o, home)
			w.s.migrateHook = func(p string) error {
				if p == c.point {
					return crash
				}
				return nil
			}
			w.s.writeStateHook = c.write
			_, err := w.s.Migrate(context.Background(), a, o)
			w.s.migrateHook, w.s.writeStateHook = nil, nil
			if !errors.Is(err, crash) && !strings.Contains(fmt.Sprint(err), "crashed here") {
				t.Fatalf("the run that crashed at %s: %v", c.point, err)
			}
			// a restart
			w.s = w.store(w.s.o.Gocryptfs, w.barrier, nil)
			if err := w.s.Probe(); err != nil {
				t.Fatal(err)
			}
			st, err := w.s.StateOf(a)
			if err != nil || st != c.want {
				t.Fatalf("after a crash at %s: state %q, %v (want %s)", c.point, st, err, c.want)
			}
			if st == StateEncrypted {
				fs, _ := readState(w.s.dir(a), a)
				if fs.Migration == nil || fs.Migration.Digest != sum0.Digest {
					t.Fatalf("encrypted without the verified digest: %+v", fs.Migration)
				}
				if got := w.volumeSum(o, a); got.Digest != sum0.Digest {
					t.Fatal("encrypted, and the volume is not the home")
				}
				if _, ok, _ := w.s.recorded(a); !ok {
					t.Fatal("xbind's record was not repaired at the first look")
				}
			}
			if out := w.migrate(a, o); out.Result != ResultEncrypted || out.Digest != sum0.Digest {
				t.Fatalf("the run after a crash at %s: %+v", c.point, out)
			}
			if after := snapshot(t, home); after != before {
				t.Fatalf("a crash at %s changed the home", c.point)
			}
		})
	}
}

// The home changed from the host between the copy and its digest: the
// digests differ, it is not flipped, the next copy is a full one — and a
// run again moves the home as it is now.
func TestMigrateSourceChangedMeanwhile(t *testing.T) {
	w, o := migWorld(t, nil)
	a := acct("alice")
	home := w.fixtureHome("alice", false)
	var edited string
	w.s.migrateHook = func(p string) error {
		if p != "copied" {
			return nil
		}
		// a host edit in place, its mtime set back: the copier's skip rule
		// cannot see it, the digest does
		f := filepath.Join(home, "plain.txt")
		var st unix.Stat_t
		if err := unix.Lstat(f, &st); err != nil {
			return err
		}
		if err := os.WriteFile(f, []byte("HELLO\n"), 0o644); err != nil {
			return err
		}
		edited = "yes"
		return unix.UtimesNanoAt(unix.AT_FDCWD, f, []unix.Timespec{st.Atim, st.Mtim}, 0)
	}
	out := w.migrate(a, o)
	w.s.migrateHook = nil
	if edited == "" || out.Result != ResultMigrating || !strings.Contains(out.Why, "does not match") || !strings.Contains(out.Why, "first at plain.txt: its content differs") {
		t.Fatalf("a home edited meanwhile: %+v", out)
	}
	if st, _ := w.s.StateOf(a); st != StateMigrating {
		t.Fatalf("flipped over a copy that did not match: %s", st)
	}
	if fs, _ := readState(w.s.dir(a), a); fs.Migration == nil || !fs.Migration.Full {
		t.Fatal("the next copy is not marked a full one")
	}
	sum := w.sumOf(o, home)
	if out := w.migrate(a, o); out.Result != ResultEncrypted || out.Digest != sum.Digest || out.Skipped != 0 {
		t.Fatalf("the run again: %+v", out)
	}
}

// homes/<id> replaced by another directory while the run reads it (a
// host's rename): the copy's and the digest's runs check the directory's
// identity against the preflight's — not flipped, nothing of the other
// directory's taken for the home.
func TestMigrateSourceReplacedMeanwhile(t *testing.T) {
	w, o := migWorld(t, nil)
	a := acct("alice")
	home := w.fixtureHome("alice", false)
	other := filepath.Join(w.root, "elsewhere")
	if err := os.MkdirAll(filepath.Join(other, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, point := range []string{"created", "copied"} {
		w.s.migrateHook = func(p string) error {
			if p != point {
				return nil
			}
			// the host swaps the two directories
			aside := home + ".aside"
			if err := os.Rename(home, aside); err != nil {
				return err
			}
			if err := os.Rename(other, home); err != nil {
				return err
			}
			if err := os.Rename(aside, other); err != nil {
				return err
			}
			return nil
		}
		out := w.migrate(a, o)
		w.s.migrateHook = nil
		if out.Result != ResultMigrating || !strings.Contains(out.Why, "was replaced meanwhile") {
			t.Fatalf("swapped at %s: %+v", point, out)
		}
		if st, _ := w.s.StateOf(a); st != StateMigrating {
			t.Fatalf("swapped at %s: flipped (%s)", point, st)
		}
		// (and back)
		aside := home + ".aside"
		_ = os.Rename(home, aside)
		_ = os.Rename(other, home)
		_ = os.Rename(aside, other)
	}
	if out := w.migrate(a, o); out.Result != ResultEncrypted {
		t.Fatalf("with the home back in place: %+v", out)
	}
}

// A session on the plaintext home refuses the run; one opened between
// the digests and the flip refuses the flip — and so does one opened AND
// closed there (it may have written); and the caller's own count (Busy).
// Each time nothing is changed: the state stays migrating, the home is
// as it was.
func TestMigrateRefusesLiveSessions(t *testing.T) {
	w, o := migWorld(t, nil)
	a := acct("alice")
	home := w.fixtureHome("alice", false)
	before := snapshot(t, home)
	uid := func() string { return a.Instance }
	rel, err := w.s.usePlain("alice", uid, nil)
	if err != nil {
		t.Fatal(err)
	}
	if out := w.migrate(a, o); out.Result != ResultNotMigrated || !strings.Contains(out.Why, "session") {
		t.Fatalf("with a session open: %+v", out)
	}
	rel()
	if _, err := os.Lstat(w.s.dir(a)); err == nil {
		t.Fatal("a volume was made for a home with a session open")
	}
	for _, c := range []struct {
		name  string
		point string
		act   func() func()
		why   string
	}{
		{"open at the flip", "verified", func() func() { r, _ := w.s.usePlain("alice", uid, nil); return r }, "were opened before the home"},
		{"opened and closed after the digests", "source-summed", func() func() { r, _ := w.s.usePlain("alice", uid, nil); r(); return func() {} }, "after the home's digest was taken"},
		{"the caller's own count", "", nil, "of this person are open"},
	} {
		var held func()
		var busy int
		w.s.migrateHook = func(p string) error {
			if p == c.point && c.act != nil {
				held = c.act()
			}
			if p == "verified" && c.act == nil {
				busy = 1
			}
			return nil
		}
		o2 := o
		o2.Busy = func() int { return busy }
		out := w.migrate(a, o2)
		w.s.migrateHook = nil
		if held != nil {
			held()
		}
		if out.Result != ResultMigrating || !strings.Contains(out.Why, c.why) {
			t.Fatalf("%s: %+v", c.name, out)
		}
		if st, _ := w.s.StateOf(a); st != StateMigrating {
			t.Fatalf("%s: the state is %s", c.name, st)
		}
		if snapshot(t, home) != before {
			t.Fatalf("%s: the home changed", c.name)
		}
	}
	if out := w.migrate(a, o); out.Result != ResultEncrypted {
		t.Fatalf("with no session: %+v", out)
	}
}

// What the volume cannot be given — a whiteout (0:0 character device), an
// overlay's xattr — and too little space: not migrated, the reason (with
// the entry's path), nothing made, and the plaintext home is in use as
// before: a session opens on it.
func TestMigrateRefusals(t *testing.T) {
	w, o := migWorld(t, nil)
	p := &Policy{Store: w.s, UID: func(id string) (string, bool) { return acct(id).Instance, true }}
	for _, c := range []struct {
		id, script string
		o          func(*MigrateOptions)
		why, path  string
	}{
		{id: "whiteout", script: `mkdir -p /home/h/sub && mknod /home/h/sub/wh c 0 0`, why: "0:0 character device", path: "sub/wh"},
		{id: "overlayx", script: `mkdir -p /home/h/d && python3 -I -c 'import os; os.setxattr("/home/h/d", "user.overlay.opaque", b"y")'`, why: "user.overlay.opaque", path: "d"},
		{id: "nospace", o: func(o *MigrateOptions) { o.MarginMin = 1 << 60 }, why: "needs "},
		// measured: gocryptfs (without -acl) refuses POSIX ACLs; it takes a
		// file capability and refuses to read it back — the probe reads back
		{id: "acl", script: `python3 -I -c 'import os, struct; open("/home/h/f","w").write("x"); os.setxattr("/home/h/f", "system.posix_acl_access", struct.pack("<I", 2) + struct.pack("<HHI", 1, 6, 0xffffffff) + struct.pack("<HHI", 2, 4, 1000) + struct.pack("<HHI", 4, 4, 0xffffffff) + struct.pack("<HHI", 16, 4, 0xffffffff) + struct.pack("<HHI", 32, 4, 0xffffffff))'`, why: "does not take its extended attribute system.posix_acl_access", path: "f"},
		{id: "filecap", script: `python3 -I -c 'import os, struct; open("/home/h/f","w").write("x"); os.chmod("/home/h/f", 0o755); os.setxattr("/home/h/f", "security.capability", struct.pack("<IIIII", 0x02000001, 1 << 10, 0, 0, 0))'`, why: "does not keep its extended attribute security.capability", path: "f"},
	} {
		home := w.fixtureHome(c.id, false)
		if c.script != "" {
			w.runSpec(nil, func(s *sandbox.Spec) { s.Binds = append(s.Binds, sandbox.Bind{Src: home, Dst: "/home/h"}) }, c.script)
		}
		before := snapshot(t, home)
		oo := o
		if c.o != nil {
			c.o(&oo)
		}
		out := w.migrate(acct(c.id), oo)
		if out.Result != ResultNotMigrated || out.State != StatePlain || !strings.Contains(out.Why, c.why) || out.Path != c.path {
			t.Fatalf("%s: %+v", c.id, out)
		}
		if _, err := os.Lstat(w.s.dir(acct(c.id))); err == nil {
			t.Fatalf("%s: a volume was made", c.id)
		}
		if n, ok := w.s.MigrationNoteOf(c.id); !ok || n.Result != ResultNotMigrated || !strings.Contains(n.Why, c.why) {
			t.Fatalf("%s: the note: %+v", c.id, n)
		}
		if snapshot(t, home) != before {
			t.Fatalf("%s: the home changed", c.id)
		}
		h, err := p.Look(c.id)
		if err != nil || h.Encrypted || h.Why != WhyExisting {
			t.Fatalf("%s: the home after a refusal: %+v %v", c.id, h, err)
		}
		rel, err := p.UsePlain(c.id, Pin{})
		if err != nil {
			t.Fatalf("%s: a session on the plaintext home after a refusal: %v", c.id, err)
		}
		rel()
	}
	// nothing left of the probes' throwaway volumes
	for _, e := range encEntries(w.s) {
		if strings.HasPrefix(e, probePrefix) {
			t.Fatalf("a throwaway volume was left: %s", e)
		}
	}
}

// What cannot run here is an error, and makes nothing: a sealed vault, no
// sandboxes, the root token's home, a run already under way. The
// operator's switch for new homes does not stop an asked-for run — it is
// said in the outcome.
func TestMigrateCannotRunHere(t *testing.T) {
	w, o := migWorld(t, nil)
	alice := acct("alice")
	home := w.fixtureHome("alice", false)
	before := snapshot(t, home)
	sealed := false
	p := &Policy{Store: w.s, UID: func(id string) (string, bool) { return alice.Instance, id == "alice" || id == "owner" },
		Sealed: func() bool { return sealed }}
	if _, err := p.Migrate(context.Background(), "owner", o); !errors.Is(err, ErrNotAnAccount) {
		t.Fatalf("the owner key's home: %v", err)
	}
	sealed = true
	if _, err := p.Migrate(context.Background(), "alice", o); !IsSealed(err) {
		t.Fatalf("a sealed vault (the policy): %v", err)
	}
	sealed = false
	w.barrier.Seal()
	if _, err := w.s.Migrate(context.Background(), alice, o); !IsSealed(err) || !errors.Is(err, vault.ErrSealed) {
		t.Fatalf("a sealed vault (the store): %v", err)
	}
	w.barrier = openVault(t, w.root, false)
	w.s = w.store(w.s.o.Gocryptfs, w.barrier, nil)
	_ = w.s.Probe()
	off := w.store(w.s.o.Gocryptfs, w.barrier, func(o *Options) { o.Isolated = false })
	if _, err := off.Migrate(context.Background(), alice, o); !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), "--isolate") {
		t.Fatalf("no sandboxes: %v", err)
	}
	if snapshot(t, home) != before || len(encEntries(w.s)) > 0 {
		t.Fatalf("a refused run changed something: %v", encEntries(w.s))
	}
	w.s.mu.Lock()
	w.s.migrations["alice"] = true
	w.s.mu.Unlock()
	if _, err := w.s.Migrate(context.Background(), alice, o); !errors.Is(err, ErrMigrationRunning) {
		t.Fatalf("a second run at once: %v", err)
	}
	w.s.mu.Lock()
	delete(w.s.migrations, "alice")
	w.s.migrations["bob"] = true
	w.s.mu.Unlock()
	if _, err := w.s.Migrate(context.Background(), alice, o); !errors.Is(err, ErrMigrationRunning) || !strings.Contains(err.Error(), "bob's home") {
		t.Fatalf("a run while another home is moved: %v", err)
	}
	w.s.mu.Lock()
	delete(w.s.migrations, "bob")
	w.s.mu.Unlock()
	p = &Policy{Store: w.s, UID: func(id string) (string, bool) { return alice.Instance, id == "alice" }, Off: func() bool { return true }}
	out, err := p.Migrate(context.Background(), "alice", o)
	if err != nil || out.Result != ResultEncrypted || !strings.Contains(strings.Join(out.Notes, " "), "--homes-encrypt=off") {
		t.Fatalf("with new homes switched off: %+v %v", out, err)
	}
}

// §8.1 test 7, for what exists: after the migration the account is deleted
// and its id made again; a month passes; xbind restarts. homes/<id> — the
// kept original — is byte for byte what it was, and nobody is given it:
// not the new account (refused, with the reason), not a session, not a
// migration of the new account.
func TestMigratedOriginalIsNeverTaken(t *testing.T) {
	w, o := migWorld(t, nil)
	alice := acct("alice")
	home := w.fixtureHome("alice", false)
	if out := w.migrate(alice, o); out.Result != ResultEncrypted {
		t.Fatalf("%+v", out)
	}
	before := snapshot(t, home)
	// deleted: its instance is a tombstone's; a new account has the id
	again := acct2("alice")
	retired := func(id, inst string) bool { return id == "alice" && inst == alice.Instance }
	w.s = w.store(w.s.o.Gocryptfs, w.barrier, func(o *Options) { o.Retired = retired })
	month := time.Now().Add(31 * 24 * time.Hour)
	w.s.clock = func() time.Time { return month }
	if err := w.s.Probe(); err != nil {
		t.Fatal(err)
	}
	p := &Policy{Store: w.s, UID: func(id string) (string, bool) { return again.Instance, id == "alice" }}
	for name, err := range map[string]error{
		"Look":     func() error { _, err := p.Look("alice"); return err }(),
		"Open":     func() error { _, err := p.Open("alice"); return err }(),
		"UsePlain": func() error { _, err := p.UsePlain("alice", Pin{}); return err }(),
		"Migrate":  func() error { _, err := p.Migrate(context.Background(), "alice", o); return err }(),
	} {
		if !errors.Is(err, ErrKeptOriginal) || !strings.Contains(err.Error(), "homes/alice") {
			t.Fatalf("%s for the new account of the id: %v", name, err)
		}
	}
	if w.s.KeptOriginal("alice") != alice.volume() {
		t.Fatalf("KeptOriginal: %q", w.s.KeptOriginal("alice"))
	}
	if after := snapshot(t, home); after != before {
		t.Fatalf("the kept original changed:\nbefore:\n%s\nafter:\n%s", before, after)
	}
	if _, err := os.Lstat(w.s.dir(again)); err == nil {
		t.Fatal("a volume was made for the new account over the kept original")
	}
}

// TestMigrateMeasure is the measurement behind the plan's §3.14 — not a
// check, so it runs only when asked (XBIN_HOMEMIG_MEASURE=1):
//
//   - the base rootfs's own copiers (GNU cp -a, rsync -aHAXS) through a
//     volume's raw clone, with and without the file capabilities: which of
//     the fixture's properties each keeps (its digest against the home's,
//     holes, hard links), and how they resume;
//   - a home of about 1 GiB in about 50,000 files moved by the engine:
//     the time of each phase, and the ciphertext against the plaintext.
func TestMigrateMeasure(t *testing.T) {
	if os.Getenv("XBIN_HOMEMIG_MEASURE") == "" {
		t.Skip("XBIN_HOMEMIG_MEASURE=1 runs the measurement")
	}
	w, o := migWorld(t, nil)
	ref := w.fixtureHome("ref", rangeModeNow())
	refSum := w.sumOf(o, ref)
	for _, caps := range []bool{true, false} {
		h, done, err := w.s.throwawayVolume()
		if err != nil {
			t.Fatal(err)
		}
		vb, closeClone, err := confine.MountedVolume(rawOf{h}, volMount, false)
		if err != nil {
			t.Fatal(err)
		}
		script := `cd /mnt/volume && mkdir cp rsync && ` +
			`( cp -a --preserve=all /mnt/home/. cp/ 2>&1 | head -5; echo "cp exit ${PIPESTATUS[0]}" ) ; ` +
			`( rsync -aHAXS --numeric-ids /mnt/home/ rsync/ 2>&1 | head -5; echo "rsync exit ${PIPESTATUS[0]}" ) ; ` +
			`for d in cp rsync; do echo "$d: sparse $(du -k --apparent-size $d/sparse.img | cut -f1)K apparent, $(du -k $d/sparse.img | cut -f1)K allocated; links $(stat -c %h $d/links/a) (want 3); owner of bob.txt $(stat -c %u:%g $d/bob.txt 2>/dev/null); mode of bin/tool $(stat -c %a $d/bin/tool)"; done; ` +
			`echo "home: sparse $(du -k /mnt/home/sparse.img | cut -f1)K allocated"`
		res, err := confine.Run(context.Background(), confine.Cmd{Argv: []string{"bash", "-c", script}, FSCaps: caps,
			Binds: []sandbox.Bind{confine.At(ref, srcMount, true), vb}, Timeout: 10 * time.Minute})
		t.Logf("rootfs copiers, file capabilities %v: %v\n%s%s", caps, err, res.Stdout, res.Stderr)
		closeClone()
		for _, d := range []string{"cp", "rsync"} {
			vb, closeClone, err := confine.MountedVolume(rawOf{h}, volMount, true)
			if err != nil {
				t.Fatal(err)
			}
			out, code, err := w.s.run(context.Background(), o, []sandbox.Bind{vb}, nil, "__treesum", volMount+"/"+d)
			closeClone()
			var sum hometree.Sum
			if err != nil || code != 0 || json.Unmarshal(out, &sum) != nil {
				t.Logf("  %s (caps %v): no digest: %v %d %s", d, caps, err, code, out)
				continue
			}
			t.Logf("  %s (caps %v): digest equal to the home's: %v (%d entries, the home %d)", d, caps, sum.Digest == refSum.Digest, sum.Entries, refSum.Entries)
		}
		done()
	}

	// a home of ~1 GiB in ~50,000 files, ~2,600 directories
	a := acct("big")
	home := filepath.Join(w.root, "homes", "big")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	gen := `
import os, random
random.seed(7)
h = "/home/h"
n = 0
for d in range(2500):
    p = "%s/d%03d/s%02d" % (h, d // 25, d % 25)
    os.makedirs(p, exist_ok=True)
    for f in range(19):
        size = random.choice([0, 100, 700, 2000, 4000, 9000, 30000])
        with open("%s/f%02d" % (p, f), "wb") as o:
            o.write(os.urandom(size))
        n += 1
os.makedirs(h + "/big", exist_ok=True)
for i in range(1000):
    with open("%s/big/b%04d" % (h, i), "wb") as o:
        o.write(os.urandom(800 * 1024))
    n += 1
print("files", n)
`
	out := w.runSpec(nil, func(s *sandbox.Spec) {
		s.Binds = append(s.Binds, sandbox.Bind{Src: home, Dst: "/home/h"})
		s.Entry, s.Argv = "/usr/bin/python3", []string{"python3", "-I", "-c", gen}
	}, "")
	t.Logf("the big home: %s", strings.TrimSpace(out))
	marks := map[string]time.Time{}
	began := time.Now()
	w.s.migrateHook = func(p string) error { marks[p] = time.Now(); return nil }
	res := w.migrate(a, o)
	w.s.migrateHook = nil
	end := time.Since(began)
	if res.Result != ResultEncrypted {
		t.Fatalf("%+v", res)
	}
	cipher, err := confine.DiskUsage(context.Background(), filepath.Join(w.s.dir(a), volumeDir))
	if err != nil {
		t.Fatal(err)
	}
	ms := func(a, b string) time.Duration { return marks[b].Sub(marks[a]).Round(time.Millisecond) }
	t.Logf("moved %d entries, %s logical, %s allocated: preflight+space+probe+volume %s, copy %s, the copy's digest %s, end+sync %s, the home's digest %s, compare %s, the flip with its last look %s; total %s",
		res.Kept.Entries, gib(res.Kept.Bytes), gib(res.Kept.Allocated),
		marks["created"].Sub(began).Round(time.Millisecond), ms("created", "copied"), ms("copied", "dest-summed"),
		ms("dest-summed", "synced"), ms("synced", "source-summed"), ms("source-summed", "verified"),
		(end - marks["verified"].Sub(began)).Round(time.Millisecond), end.Round(time.Millisecond))
	t.Logf("the window from the end of the home's digest to the flip's write (the last look closes all of it but its own tail): %s", (end - marks["source-summed"].Sub(began)).Round(time.Millisecond))
	t.Logf("ciphertext %s for %s allocated plaintext: %.1f %% more", gib(cipher), gib(res.Kept.Allocated), 100*float64(cipher-res.Kept.Allocated)/float64(res.Kept.Allocated))
	// a resumed run whose copy finds everything copied: the skip rule's
	// cost (another home, the same shape; the first run stopped after its
	// copy as a crash would)
	b := acct("big2")
	home2 := filepath.Join(w.root, "homes", "big2")
	if err := os.Rename(home, home2); err != nil { // (the first one's tree: it is not needed again)
		t.Fatal(err)
	}
	w.s.migrateHook = func(p string) error {
		if p == "copied" {
			return errors.New("stop")
		}
		return nil
	}
	_, _ = w.s.Migrate(context.Background(), b, o)
	w.s.migrateHook = nil
	marks = map[string]time.Time{}
	w.s.migrateHook = func(p string) error { marks[p] = time.Now(); return nil }
	began = time.Now()
	again := w.migrate(b, o)
	w.s.migrateHook = nil
	if again.Result != ResultEncrypted || again.Copied != 0 {
		t.Fatalf("%+v", again)
	}
	t.Logf("a resumed run with everything copied: copy (%d skipped) %s, total %s", again.Skipped,
		marks["copied"].Sub(marks["created"]).Round(time.Millisecond), time.Since(began).Round(time.Millisecond))
}

// hostChown gives path, in a user namespace of the test's own with the
// whole sub-uid range (container 1..65536 → the range), to container uid
// cuid: 65536 is a host uid the SANDBOXES do not map (they map 1..65535).
func hostChown(t *testing.T, path string, cuid int) {
	t.Helper()
	out, err := exec.Command("unshare", "-U", "--map-root-user", "--map-auto", "chown", "-h", strconv.Itoa(cuid)+":"+strconv.Itoa(cuid), path).CombinedOutput()
	if err != nil {
		t.Fatalf("chown %s to %d: %v %s", path, cuid, err, out)
	}
}

// A host edit AFTER the home's digest was taken — the reviewer's test: a
// hook right after the source digest — is seen by the flip's last look
// (the manifest: every entry's ctime moves with any change), whether the
// edit keeps its mtime or not: not flipped (the review's F1). And an edit
// while the copy was summed and synced comes before the home's digest
// now, and is named by the first differing entry (F2).
func TestMigrateHostEditAfterTheDigest(t *testing.T) {
	w, o := migWorld(t, nil)
	for i, c := range []struct {
		point   string
		setBack bool // the edit sets the mtime back
		why     string
	}{
		{"source-summed", false, "changed after its digest was taken"},
		{"source-summed", true, "changed after its digest was taken"},
		{"verified", true, "changed after its digest was taken"},
		{"dest-summed", true, "first at plain.txt: its content differs"},
	} {
		id := "edit" + strconv.Itoa(i)
		a := acct(id)
		home := w.fixtureHome(id, false)
		f := filepath.Join(home, "plain.txt")
		edited := false
		w.s.migrateHook = func(p string) error {
			if p != c.point || edited {
				return nil
			}
			edited = true
			var st unix.Stat_t
			if err := unix.Lstat(f, &st); err != nil {
				return err
			}
			if err := os.WriteFile(f, []byte("HELLO\n"), 0o644); err != nil {
				return err
			}
			if c.setBack {
				return unix.UtimesNanoAt(unix.AT_FDCWD, f, []unix.Timespec{st.Atim, st.Mtim}, 0)
			}
			return nil
		}
		out := w.migrate(a, o)
		w.s.migrateHook = nil
		if !edited || out.Result != ResultMigrating || !strings.Contains(out.Why, c.why) || out.Partial != w.s.dir(a) {
			t.Fatalf("an edit at %s (mtime set back %v): %+v", c.point, c.setBack, out)
		}
		if st, _ := w.s.StateOf(a); st != StateMigrating {
			t.Fatalf("an edit at %s: flipped (%s)", c.point, st)
		}
		// a run again moves the home as it is now
		sum := w.sumOf(o, home)
		if out := w.migrate(a, o); out.Result != ResultEncrypted || out.Digest != sum.Digest {
			t.Fatalf("the run after an edit at %s: %+v", c.point, out)
		}
		if b, _ := os.ReadFile(f); string(b) != "HELLO\n" {
			t.Fatal("the home changed")
		}
	}
}

// An owner the sandboxes do not map is refused, with the path — in the
// sub-uid mode too, where it shows as 65534, which the sandboxes' range
// covers; and so is a file that really is nobody's, which looks the same
// (the review's F3). In both uid modes; nothing is made.
func TestMigrateUnmappedOwners(t *testing.T) {
	if !rangeModeNow() {
		t.Skip("no sub-uid range here: the files of another host uid cannot be made")
	}
	t.Run("range", func(t *testing.T) {
		w, o := migWorld(t, nil)
		for id, mk := range map[string]func(home string){
			"stranger": func(home string) {
				p := filepath.Join(home, "deep", "theirs.txt")
				_ = os.MkdirAll(filepath.Dir(p), 0o755)
				if err := os.WriteFile(p, []byte("not the person's\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				hostChown(t, p, 65536) // a host uid outside the sandboxes' map
			},
			"nobodys": func(home string) {
				w.runSpec(nil, func(s *sandbox.Spec) { s.Binds = append(s.Binds, sandbox.Bind{Src: home, Dst: "/home/h"}) },
					`mkdir -p /home/h/deep && echo n > /home/h/deep/theirs.txt && chown 65534:65534 /home/h/deep/theirs.txt`)
			},
		} {
			home := filepath.Join(w.root, "homes", id)
			if err := os.MkdirAll(home, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(home, "mine.txt"), []byte("mine\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			mk(home)
			before := snapshot(t, home)
			out := w.migrate(acct(id), o)
			if out.Result != ResultNotMigrated || out.Path != "deep/theirs.txt" || !strings.Contains(out.Why, "65534") {
				t.Fatalf("%s: %+v", id, out)
			}
			if _, err := os.Lstat(w.s.dir(acct(id))); err == nil {
				t.Fatalf("%s: a volume was made", id)
			}
			if snapshot(t, home) != before {
				t.Fatalf("%s: the home changed", id)
			}
		}
	})
	t.Run("single", func(t *testing.T) {
		w, o := migWorld(t, nil)
		home := filepath.Join(w.root, "homes", "stranger")
		if err := os.MkdirAll(filepath.Join(home, "deep"), 0o700); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(home, "deep", "theirs.txt")
		if err := os.WriteFile(p, []byte("not the person's\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		hostChown(t, p, 1) // a sub-uid: no uid but xbind's is mapped here
		singleUID(t)
		out := w.migrate(acct("stranger"), o)
		if out.Result != ResultNotMigrated || out.Path != "deep/theirs.txt" {
			t.Fatalf("single-uid: %+v", out)
		}
	})
}

// Times the volume does not keep — after 2262-04-11 or before 1677-09-21,
// the range of a 64-bit count of nanoseconds (measured) — and an xattr
// value larger than the volume takes (65,504 bytes, measured; tmpfs takes
// 65,536) on a LATER entry than a small one of the same name: refused by
// the probe, with the path, before anything is made (the review's F2 and
// the probe's largest value). Without the probe each looped "migrating".
func TestMigrateWhatTheVolumeDoesNotKeep(t *testing.T) {
	w, o := migWorld(t, nil)
	for _, c := range []struct {
		id, script, why, path string
	}{
		{"future", `mkdir -p /home/h/d && echo x > /home/h/d/f && python3 -I -c 'import os; os.utime("/home/h/d/f", ns=(16725225600*10**9, 16725225600*10**9))'`, "does not keep its modification time 2500-01-01", "d/f"},
		{"past", `mkdir -p /home/h/d && echo x > /home/h/d/f && python3 -I -c 'import os; os.utime("/home/h/d/f", ns=(-9223372037*10**9, -9223372037*10**9))'`, "does not keep its modification time 1677-09-21", "d/f"},
		{"bigxattr", `echo a > /home/h/a && echo z > /home/h/z && python3 -I -c 'import os; os.setxattr("/home/h/a", "user.v", b"s"); os.setxattr("/home/h/z", "user.v", b"x" * 65536)'`, "does not take its extended attribute user.v", "z"},
	} {
		home := filepath.Join(w.root, "homes", c.id)
		if err := os.MkdirAll(home, 0o700); err != nil {
			t.Fatal(err)
		}
		w.runSpec(nil, func(s *sandbox.Spec) { s.Binds = append(s.Binds, sandbox.Bind{Src: home, Dst: "/home/h"}) }, c.script)
		out := w.migrate(acct(c.id), o)
		if out.Result != ResultNotMigrated || out.State != StatePlain || !strings.Contains(out.Why, c.why) || out.Path != c.path {
			t.Fatalf("%s: %+v", c.id, out)
		}
		if _, err := os.Lstat(w.s.dir(acct(c.id))); err == nil {
			t.Fatalf("%s: a volume was made", c.id)
		}
	}
}

// What a resume must not run over (the review's F5): a homes/<id> made
// again since the unfinished copy began (the admin deleted it, a session
// made a new one), and a volume that has been mounted as a home (a
// session's traces in it) — each refused, the partial copy untouched,
// and said where it is. A drop removes the unfinished copy, the volume
// alone, and a run then starts afresh.
func TestMigrateWhatAResumeMustNotRunOver(t *testing.T) {
	w, o := migWorld(t, nil)
	stop := func(a Account) {
		t.Helper()
		w.s.toolEnv = []string{hometree.StopAfterEnv + "=40"}
		out := w.migrate(a, o)
		w.s.toolEnv = nil
		if out.Result != ResultMigrating || out.Partial != w.s.dir(a) {
			t.Fatalf("the killed copy: %+v", out)
		}
	}
	// a home made again
	a := acct("reborn")
	home := w.fixtureHome("reborn", false)
	stop(a)
	partial := w.volumeSum(o, a)
	aside := filepath.Join(w.root, "the-old-home")
	if err := os.Rename(home, aside); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(home, 0o700); err != nil {
		t.Fatal(err)
	}
	out := w.migrate(a, o)
	if out.Result != ResultMigrating || !strings.Contains(out.Why, "is not the directory this unfinished copy was made from") || !strings.Contains(out.Why, "nothing was changed") || out.Partial != w.s.dir(a) {
		t.Fatalf("a home made again: %+v", out)
	}
	if got := w.volumeSum(o, a); got.Digest != partial.Digest {
		t.Fatal("the partial copy was changed")
	}
	// the admin drops the unfinished copy; a run then starts afresh
	p := &Policy{Store: w.s, UID: func(id string) (string, bool) { return acct(id).Instance, true }}
	if _, err := p.DropMigration(context.Background(), "reborn", o); err != nil {
		t.Fatal(err)
	}
	if st, err := w.s.StateOf(a); err != nil || st != StatePlain {
		t.Fatalf("after the drop: %s %v", st, err)
	}
	for _, e := range encEntries(w.s) {
		if strings.Contains(e, "reborn") {
			t.Fatalf("the drop left %s", e)
		}
	}
	if out := w.migrate(a, o); out.Result != ResultEncrypted {
		t.Fatalf("a run after the drop: %+v", out)
	}
	// a volume a session mounted
	b := acct("mounted")
	w.fixtureHome("mounted", false)
	stop(b)
	h, gone, err := w.s.startHold(b) // (what a session's open would mount: the own overlay)
	if err != nil {
		t.Fatal(err)
	}
	_ = h.End()
	gone()
	partial = w.volumeSum(o, b)
	out = w.migrate(b, o)
	if out.Result != ResultMigrating || !strings.Contains(out.Why, "has been mounted as a person's home") {
		t.Fatalf("a volume with a session's traces: %+v", out)
	}
	if got := w.volumeSum(o, b); got.Digest != partial.Digest {
		t.Fatal("a volume with a session's traces was written")
	}
	if _, err := p.DropMigration(context.Background(), "mounted", o); !errors.Is(err, ErrNotMigrating) || !strings.Contains(err.Error(), "mounted as a person's home") {
		t.Fatalf("a drop of a volume with a session's traces: %v", err)
	}
}

// The volume's ciphertext not written to disk at the end (a writeback
// error — here a fault's: the kernel's own reporting of one is not
// produced by this test): the run ends unfinished, never a flip (the
// review's F6). The cipher directory is opened before the copy writes.
func TestMigrateSyncFailure(t *testing.T) {
	w, o := migWorld(t, nil)
	a := acct("alice")
	w.fixtureHome("alice", false)
	cipher := filepath.Join(w.s.dir(a), volumeDir)
	// the descriptors of the cipher directory that are open when the copy
	// has run: the one synced must be one of them — opened BEFORE the copy
	// wrote (an fd opened after it is not told of an earlier writeback error)
	before := map[uintptr]bool{}
	w.s.migrateHook = func(p string) error {
		if p != "copied" {
			return nil
		}
		ents, _ := os.ReadDir("/proc/self/fd")
		for _, e := range ents {
			if l, err := os.Readlink("/proc/self/fd/" + e.Name()); err == nil && l == cipher {
				n, _ := strconv.Atoi(e.Name())
				before[uintptr(n)] = true
			}
		}
		return nil
	}
	synced := false
	w.s.syncHook = func(f *os.File) error {
		if l, err := os.Readlink("/proc/self/fd/" + strconv.Itoa(int(f.Fd()))); err != nil || l != cipher {
			return fmt.Errorf("syncfs of %q, not the cipher directory", l)
		}
		synced = before[f.Fd()]
		return syscall.EIO
	}
	out := w.migrate(a, o)
	w.s.migrateHook, w.s.syncHook = nil, nil
	if out.Result != ResultMigrating || !strings.Contains(out.Why, "could not be written to disk") || !synced {
		t.Fatalf("a failed sync (the fd synced was open before the copy: %v): %+v", synced, out)
	}
	if st, _ := w.s.StateOf(a); st != StateMigrating {
		t.Fatalf("flipped after a failed sync: %s", st)
	}
	if out := w.migrate(a, o); out.Result != ResultEncrypted {
		t.Fatalf("the run again: %+v", out)
	}
}
