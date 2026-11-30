//go:build linux && integration

// Run with: go test -tags=integration ./internal/homestore/
// Real holds, a real vault, real sandboxes. Needs user namespaces, FUSE, an
// unpacked rootfs with python3 and setpriv (XBIN_TEST_ROOTFS, or the repo's
// .rootfs) and xbin's gocryptfs with -xbin-fuse-fd (XBIN_GOCRYPTFS, or
// bin/gocryptfs); skips otherwise — fails under XBIN_E2E_REQUIRE=1.
// XBIN_GOCRYPTFS_STOCK, a gocryptfs WITHOUT the mode, adds the "it is
// refused" cases. XBIN_HOLD_TEST_DIR puts the workspaces on a filesystem
// of your choice instead of the temp dir. The cgroup leaf's test runs in a
// delegated scope (systemd-run --user --scope -p Delegate=yes) and skips
// elsewhere.
package homestore

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/cgroup"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/vault"
)

// TestMain doubles as the sandbox's re-exec init.
func TestMain(m *testing.M) {
	if len(os.Args) > 2 && os.Args[1] == sandbox.InitArg {
		sandbox.RunInit(os.Args[2])
	}
	// as xbind's main does: what this process was started with (a CI
	// runner's pipes) is its launcher's, and goes to no sandbox —
	// TestSandboxesCannotReachAHold counts every descriptor one inherits
	sandbox.SealInherited()
	code := m.Run()
	for _, f := range afterTests {
		f()
	}
	os.Exit(code)
}

// afterTests run once every test has (what the tests built for all of
// them: the migration tests' bx).
var afterTests []func()

func itSkip(t *testing.T, why string) {
	t.Helper()
	if os.Getenv("XBIN_E2E_REQUIRE") == "1" {
		t.Fatalf("XBIN_E2E_REQUIRE=1 and this machine can't run the test: %s", why)
	}
	t.Skip(why)
}

// itEnv is what these tests need: the rootfs their sandboxes run on and
// xbin's gocryptfs.
func itEnv(t *testing.T) (rootfs, gocryptfs string) {
	t.Helper()
	rootfs = os.Getenv("XBIN_TEST_ROOTFS")
	if rootfs == "" {
		rootfs, _ = filepath.Abs("../../.rootfs")
	}
	if !sandbox.Available() {
		itSkip(t, "no user namespaces")
	}
	for _, tool := range []string{"bin/sh", "usr/bin/python3", "usr/bin/setpriv"} {
		if _, err := os.Stat(filepath.Join(rootfs, tool)); err != nil {
			itSkip(t, "no rootfs with "+tool+" (XBIN_TEST_ROOTFS)")
		}
	}
	if _, err := os.Stat("/dev/fuse"); err != nil {
		itSkip(t, "no /dev/fuse")
	}
	gocryptfs = os.Getenv("XBIN_GOCRYPTFS")
	if gocryptfs == "" {
		gocryptfs, _ = filepath.Abs("../../bin/gocryptfs")
	}
	if err := CheckGocryptfs(gocryptfs); err != nil {
		itSkip(t, err.Error())
	}
	return rootfs, gocryptfs
}

// itRoot is a new workspace root: under XBIN_HOLD_TEST_DIR when set (a
// real filesystem), else the test's temp dir. It is removed with the test —
// the test's own tree, which in sub-uid mode holds files of other uids.
func itRoot(t *testing.T) string {
	t.Helper()
	var dir string
	if base := os.Getenv("XBIN_HOLD_TEST_DIR"); base != "" {
		var err error
		if dir, err = os.MkdirTemp(base, "homestore-"); err != nil {
			t.Fatal(err)
		}
	} else {
		dir = filepath.Join(t.TempDir(), "ws")
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	itRemove(t, dir)
	return dir
}

// blockedFor is the first directory on the way to dir (dir included) that
// another, unprivileged user of the host cannot pass ("": none).
func blockedFor(dir string) string {
	var chain []string
	for d := filepath.Clean(dir); ; d = filepath.Dir(d) {
		chain = append(chain, d)
		if d == "/" {
			break
		}
	}
	for i := len(chain) - 1; i >= 0; i-- {
		fi, err := os.Stat(chain[i])
		if err != nil || fi.Mode().Perm()&0o001 == 0 {
			return chain[i]
		}
	}
	return ""
}

// itReachableRoot is a new workspace root that another user of the host
// can reach by construction — every directory on its way passable by
// others: the first of XBIN_HOLD_TEST_DIR, the temp dir, /dev/shm and /tmp
// whose way is (the integration run's TMPDIR, under a 0700 directory of
// its harness, was not: TestHomeHostView's other user was refused by that,
// not by the home). None is: the test skips naming the blocking directory,
// or fails under XBIN_E2E_REQUIRE.
func itReachableRoot(t *testing.T) string {
	t.Helper()
	var blocked []string
	for _, base := range []string{os.Getenv("XBIN_HOLD_TEST_DIR"), os.TempDir(), "/dev/shm", "/tmp"} {
		if base == "" {
			continue
		}
		if b := blockedFor(base); b != "" {
			blocked = append(blocked, b)
			continue
		}
		dir, err := os.MkdirTemp(base, "homestore-hostview-")
		if err != nil {
			blocked = append(blocked, base+": "+err.Error())
			continue
		}
		if err := os.Chmod(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		itRemove(t, dir)
		return dir
	}
	itSkip(t, "no directory another user of the host can reach to put the workspace in: blocked at "+strings.Join(blocked, ", "))
	return ""
}

// itRemove removes dir with the test (the test's own tree, which in
// sub-uid mode holds files of other uids).
func itRemove(t *testing.T, dir string) {
	t.Cleanup(func() {
		_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err == nil && d.IsDir() {
				_ = os.Chmod(p, 0o700) // (the overlay's work directory is mode 000)
			}
			return nil
		})
		if os.RemoveAll(dir) != nil {
			_ = exec.Command("unshare", "-U", "--map-root-user", "--map-auto", "rm", "-rf", "--", dir).Run()
			_ = os.RemoveAll(dir)
		}
	})
}

// world is a workspace with a real vault and a Store over it.
type world struct {
	t       *testing.T
	root    string
	rootfs  string
	barrier *vault.Barrier
	s       *Store

	mu       sync.Mutex
	ended    []string // Options.Ended's calls
	sessions []string // Options.EndSessions' calls
}

const itPassphrase = "a test passphrase, not a real one"

func newWorld(t *testing.T, mod func(*Options)) *world {
	t.Helper()
	rootfs, gocryptfs := itEnv(t)
	return newWorldAt(t, itRoot(t), rootfs, gocryptfs, mod)
}

// newWorldAt is newWorld over the workspace root.
func newWorldAt(t *testing.T, root, rootfs, gocryptfs string, mod func(*Options)) *world {
	t.Helper()
	w := &world{t: t, root: root, rootfs: rootfs}
	w.barrier = openVault(t, w.root, true)
	w.s = w.store(gocryptfs, w.barrier, mod)
	return w
}

// openVault opens the workspace's vault, initialising it when asked.
func openVault(t *testing.T, root string, init bool) *vault.Barrier {
	t.Helper()
	b, err := vault.Open(filepath.Join(root, "data", "vault"))
	if err != nil {
		t.Fatal(err)
	}
	if init {
		err = b.Init(itPassphrase)
	} else {
		err = b.Unseal(itPassphrase)
	}
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// store makes a Store over the world's workspace.
func (w *world) store(gocryptfs string, b *vault.Barrier, mod func(*Options)) *Store {
	o := Options{
		Root: w.root, Gocryptfs: gocryptfs, Derive: b.DeriveKey, Isolated: true,
		Ended: func(a Account, why string) {
			w.mu.Lock()
			w.ended = append(w.ended, a.ID)
			w.mu.Unlock()
		},
		EndSessions: func(a Account, why string) int {
			w.mu.Lock()
			w.sessions = append(w.sessions, a.ID+": "+why)
			w.mu.Unlock()
			return 0
		},
	}
	if mod != nil {
		mod(&o)
	}
	s := New(o)
	w.t.Cleanup(func() { _ = s.Close() })
	return s
}

// run runs script in a sandbox with the lease's home at /home/h and
// returns what it printed.
func (w *world) run(l *Lease, script string) string {
	w.t.Helper()
	f, err := l.Mount()
	if err != nil {
		w.t.Fatalf("mount: %v", err)
	}
	return w.runMount(f, script)
}

func (w *world) runMount(f *os.File, script string) string {
	return w.runSpec(f, nil, script)
}

// runSpec runs script in a sandbox — with the mount f at /home/h when
// there is one — after mod has made the spec the kind of sandbox it is.
func (w *world) runSpec(f *os.File, mod func(*sandbox.Spec), script string, env ...string) string {
	w.t.Helper()
	return w.startSpec(f, mod, script, env...).wait()
}

// running is a sandbox under way.
type running struct {
	t    *testing.T
	pid  int // its init, as the host numbers it
	cmd  *exec.Cmd
	out  *bytes.Buffer
	done chan error
}

// wait is what the sandbox printed, once it has ended.
func (r *running) wait() string {
	r.t.Helper()
	select {
	case <-r.done:
	case <-time.After(90 * time.Second):
		_ = r.cmd.Process.Kill()
		r.t.Fatalf("the sandbox did not end:\n%s", r.out.String())
	}
	return r.out.String()
}

// startSpec starts script in a sandbox and returns at once.
func (w *world) startSpec(f *os.File, mod func(*sandbox.Spec), script string, env ...string) *running {
	t := w.t
	t.Helper()
	spec := &sandbox.Spec{
		Lower: []string{w.rootfs},
		Entry: "/bin/sh", Argv: []string{"sh", "-c", script},
		Env:     append([]string{"PATH=" + sandbox.RootfsPATH, "HOME=/home/h"}, env...),
		HostUID: os.Getuid(), HostGID: os.Getgid(),
		NoFollow: true, FollowBase: true, MountGuard: true,
	}
	if f != nil {
		spec.Binds = []sandbox.Bind{{Dst: "/home/h", Mount: f}}
	}
	if mod != nil {
		mod(spec)
	}
	closeMount := func() {
		if f != nil {
			f.Close()
		}
	}
	cmd, h, err := sandbox.Launch(spec)
	if err != nil {
		closeMount()
		t.Fatalf("launch: %v", err)
	}
	r := &running{t: t, cmd: cmd, out: &bytes.Buffer{}, done: make(chan error, 1)}
	cmd.Stdout, cmd.Stderr = r.out, r.out
	if err := cmd.Start(); err != nil {
		closeMount()
		h.Cleanup()
		t.Fatalf("start: %v", err)
	}
	closeMount() // the init holds its own
	r.pid = cmd.Process.Pid
	if err := h.SetupUserns(); err != nil {
		_ = cmd.Process.Kill()
		t.Fatalf("userns: %v", err)
	}
	go func() {
		r.done <- cmd.Wait()
		h.Cleanup()
	}()
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	return r
}

func wantAll(t *testing.T, what, out string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(out, want) {
			t.Fatalf("%s: no %q in\n%s", what, want, out)
		}
	}
}

// holdPids are the processes of account's hold as the host numbers them:
// the hold's init and its gocryptfs.
func (w *world) holdPids(s *Store, a Account) (init, gocryptfs int) {
	w.t.Helper()
	s.mu.Lock()
	hd := s.holds[a.volume()]
	s.mu.Unlock()
	if hd == nil {
		w.t.Fatalf("%s has no hold", a.ID)
	}
	init = hd.h.(*sandbox.Hold).Pid()
	tasks, _ := filepath.Glob(fmt.Sprintf("/proc/%d/task/*/children", init))
	for _, task := range tasks {
		b, _ := os.ReadFile(task)
		for _, f := range strings.Fields(string(b)) {
			pid, _ := strconv.Atoi(f)
			if c, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid)); bytes.HasPrefix(c, []byte("gocryptfs\x00")) {
				return init, pid
			}
		}
	}
	w.t.Fatalf("the hold %d has no gocryptfs child", init)
	return 0, 0
}

// gone waits until the processes are gone.
func gone(t *testing.T, pids ...int) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for _, pid := range pids {
		for syscall.Kill(pid, 0) == nil {
			if time.Now().After(deadline) {
				t.Fatalf("process %d is still there", pid)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
}

// hostMounts is this mount namespace's table, a line per mount.
func hostMounts(t *testing.T) map[string]bool {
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

// noHostMounts fails when the host's mount table — this process's, and
// pid 1's as far as it can be read — names the workspace, or gained a
// hold's mount since before.
func (w *world) noHostMounts(before map[string]bool) {
	t := w.t
	t.Helper()
	for _, table := range []string{"/proc/self/mountinfo", "/proc/1/mountinfo"} {
		b, err := os.ReadFile(table)
		if err != nil {
			if table == "/proc/self/mountinfo" {
				t.Fatal(err)
			}
			t.Logf("%s is not readable here (%v): not checked", table, err)
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			if strings.Contains(line, w.root) {
				t.Fatalf("%s has a mount in the workspace: %s", table, line)
			}
		}
	}
	// (scoped to this test's own mounts: a hold's private tmpfs, or the
	// workspace — another xbind on the machine mounts tile data's gocryptfs
	// on the host as it runs, which says nothing about this test's homes)
	for line := range hostMounts(t) {
		if !before[line] && (strings.Contains(line, "/bxhold.") || strings.Contains(line, w.root)) {
			t.Fatalf("the host's mount table gained a hold's mount: %s", line)
		}
	}
}

// hostReads reads everything under dir as the host can — as its root
// could: in sub-uid mode through a user namespace with the same mapping —
// and fails when a name or a file's content holds one of markers. It
// answers how many regular files it read.
func hostReads(t *testing.T, dir string, markers ...string) int {
	t.Helper()
	out, err := exec.Command("unshare", "-U", "--map-root-user", "--map-auto", "sh", "-c",
		`cd "$1" && find . -print && find . -type f -exec cat {} + && echo && find . -type f | wc -l`, "sh", dir).Output()
	if err != nil {
		// no sub-uid range: every file is ours, but for the overlay's own
		// work directory (mode 000, empty)
		var b bytes.Buffer
		n := 0
		var locked []string
		defer func() {
			for _, p := range locked {
				_ = os.Chmod(p, 0)
			}
		}()
		err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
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
				n++
			}
			return nil
		})
		if err != nil {
			t.Fatalf("read %s: %v", dir, err)
		}
		out = append(b.Bytes(), []byte("\n"+strconv.Itoa(n)+"\n")...)
	}
	for _, m := range markers {
		if bytes.Contains(out, []byte(m)) {
			t.Fatalf("the host's files under %s hold the plaintext %q", dir, m)
		}
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	n, _ := strconv.Atoi(strings.TrimSpace(lines[len(lines)-1]))
	return n
}

// rangeMode reports whether sandboxes here map a range of uids (the
// sub-uid mode): newuidmap and a range for this user.
func rangeMode(t *testing.T) bool {
	return exec.Command("unshare", "-U", "--map-root-user", "--map-auto", "true").Run() == nil
}

// A home born encrypted, end to end: created, opened by several users at
// once through ONE hold, written and read back in sandboxes, by root and
// by another uid; while it is open the host has no mount of it and reads
// no plaintext name or content anywhere under homes/; the last release
// ends the hold and gocryptfs; opened again, everything is there.
func TestHomeEncrypted(t *testing.T) {
	w := newWorld(t, nil)
	s := w.s
	before := hostMounts(t)
	if err := s.Probe(); err != nil {
		t.Fatalf("the probe: %v", err)
	}
	if ents := encEntries(s); len(ents) != 0 {
		t.Fatalf("the probe left %v", ents)
	}
	t0 := time.Now()
	if err := s.Create(acct("alice")); err != nil {
		t.Fatalf("create: %v", err)
	}
	created := time.Since(t0)
	if st, err := s.StateOf(acct("alice")); err != nil || st != StateEncrypted {
		t.Fatalf("state %q %v", st, err)
	}
	if _, err := os.Lstat(s.plainHome(acct("alice"))); err == nil {
		t.Fatal("a plaintext home exists for a home born encrypted")
	}

	// concurrent opens: one hold
	const n = 12
	leases := make([]*Lease, n)
	var wg sync.WaitGroup
	t0 = time.Now()
	for i := range leases {
		wg.Add(1)
		go func() {
			defer wg.Done()
			l, err := s.Acquire(acct("alice"))
			if err != nil {
				t.Errorf("acquire %d: %v", i, err)
				return
			}
			leases[i] = l
		}()
	}
	wg.Wait()
	if t.Failed() {
		return
	}
	opened := time.Since(t0)
	initPid, gcPid := w.holdPids(s, acct("alice"))
	for _, l := range leases {
		if l.hd != leases[0].hd {
			t.Fatal("two holds for one person's concurrent opens")
		}
	}

	const nameMark, bodyMark = "NAME-MARK-41c9d0", "BODY-MARK-9ae317-never-on-the-host"
	one := w.run(leases[0], `cd ~ && echo `+bodyMark+` > `+nameMark+`.txt && mkdir -p .claude/projects && echo '{"session":"history"}' > .claude/projects/s.jsonl && stat -c 'home %u %a' . && stat -f -c 'blocks %b' .`)
	wantAll(t, "the first session", one, "home 0 700")
	if strings.Contains(one, "blocks 0\n") {
		t.Errorf("statfs reports no blocks to root:\n%s", one)
	}
	two := w.run(leases[1], `cat ~/`+nameMark+`.txt ~/.claude/projects/s.jsonl && echo more >> ~/.claude/projects/s.jsonl`)
	wantAll(t, "a second session", two, bodyMark, `{"session":"history"}`)

	if rangeMode(t) {
		out := w.run(leases[2], `cd ~ && chmod 711 . && mkdir -m 777 pub && setpriv --reuid=1000 --regid=1000 --clear-groups sh -c 'echo by-1000 > ~/pub/w && stat -c "%u:%g %n" ~/pub/w'`)
		wantAll(t, "a non-root uid", out, "1000:1000 /home/h/pub/w")
		out = w.run(leases[3], `stat -c "%u:%g %n" ~/pub/w && setpriv --reuid=1000 --regid=1000 --clear-groups cat ~/pub/w`)
		wantAll(t, "owners in another session", out, "1000:1000 /home/h/pub/w", "by-1000")
	}

	// the host, with the home open
	w.noHostMounts(before)
	homes := filepath.Join(w.root, "homes")
	if files := hostReads(t, homes, nameMark, bodyMark, "session", "history", ".claude", "by-1000"); files < 5 {
		t.Fatalf("homes/ holds %d files: the writes did not land in the volume", files)
	}
	// what the host does see, and where
	ents, _ := os.ReadDir(homes)
	if len(ents) != 1 || ents[0].Name() != encDir {
		t.Fatalf("homes/ holds %v, want only %s", ents, encDir)
	}
	// the key is nowhere a process listing shows it
	k, err := w.barrier.DeriveKey(keyLabel(acct("alice")))
	if err != nil {
		t.Fatal(err)
	}
	pw := string(mustPassword(t, k))
	for _, pid := range []int{initPid, gcPid} {
		for _, f := range []string{"cmdline", "environ"} {
			b, err := os.ReadFile(fmt.Sprintf("/proc/%d/%s", pid, f))
			if err != nil {
				t.Logf("/proc/%d/%s: %v (not checked)", pid, f, err)
				continue
			}
			if bytes.Contains(b, []byte(pw)) {
				t.Fatalf("the home's password is in /proc/%d/%s", pid, f)
			}
		}
	}
	rss := vmRSS(gcPid)

	// released one by one: the hold lives until the last
	for _, l := range leases[:n-1] {
		l.Release()
	}
	if syscall.Kill(initPid, 0) != nil || syscall.Kill(gcPid, 0) != nil {
		t.Fatal("the hold ended with a lease still out")
	}
	leases[n-1].Release()
	if syscall.Kill(initPid, 0) == nil || syscall.Kill(gcPid, 0) == nil {
		t.Fatalf("the last release returned with the hold (%d) or gocryptfs (%d) still running: a key is still in memory", initPid, gcPid)
	}
	w.noHostMounts(before)
	hostReads(t, homes, nameMark, bodyMark, "history")

	// opened again: everything is there
	l, err := s.Acquire(acct("alice"))
	if err != nil {
		t.Fatalf("re-open: %v", err)
	}
	again := w.run(l, `cat ~/`+nameMark+`.txt ~/.claude/projects/s.jsonl`)
	wantAll(t, "after a re-open", again, bodyMark, `{"session":"history"}`, "more")
	l.Release()
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.ended) != 0 {
		t.Errorf("holds this Store ended were reported as deaths: %v", w.ended)
	}
	t.Logf("measured here: Create %v; %d concurrent opens (one hold start) %v; gocryptfs RSS with the home open %s", created.Round(time.Millisecond), n, opened.Round(time.Millisecond), rss)
}

// mustPassword is the password text of a derived key (keys.go's encoding).
func mustPassword(t *testing.T, k []byte) []byte {
	t.Helper()
	s := &Store{o: Options{Derive: func(string) ([]byte, error) { return k, nil }}}
	pw, err := s.password(acct("x"))
	if err != nil {
		t.Fatal(err)
	}
	return pw
}

// vmRSS is a process's resident memory, as /proc says it.
func vmRSS(pid int) string {
	b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			return strings.Join(strings.Fields(line)[1:], " ")
		}
	}
	return "(unknown)"
}

// A sealed vault: an open is refused with the reason; sealing ends the
// holds — no gocryptfs is left, the host still reads no plaintext — and
// after the unseal the home is as it was.
func TestHomeSealedVault(t *testing.T) {
	w := newWorld(t, nil)
	s := w.s
	before := hostMounts(t)
	if err := s.Create(acct("alice")); err != nil {
		t.Fatal(err)
	}
	l, err := s.Acquire(acct("alice"))
	if err != nil {
		t.Fatal(err)
	}
	const mark = "SEALED-MARK-77b0c2"
	w.run(l, `echo `+mark+` > ~/f`)
	initPid, gcPid := w.holdPids(s, acct("alice"))

	// the seal: the vault's key goes, then the homes
	w.barrier.Seal()
	accounts, _, err := s.Seal("The vault was sealed, so this session was ended: your home is encrypted with it.")
	if ids(accounts) != "[alice]" || err != nil {
		t.Fatalf("sealed %v, %v", accounts, err)
	}
	if syscall.Kill(initPid, 0) == nil || syscall.Kill(gcPid, 0) == nil {
		t.Fatalf("Seal returned with the hold (%d) or gocryptfs (%d) still running", initPid, gcPid)
	}
	select {
	case <-l.Done():
	default:
		t.Fatal("a lease across a seal is not Done")
	}
	if f, err := l.Mount(); err == nil {
		f.Close()
		t.Fatal("a mount from a sealed home")
	}
	w.mu.Lock()
	if len(w.sessions) != 1 || !strings.HasPrefix(w.sessions[0], "alice: The vault was sealed") {
		t.Errorf("sessions ended: %q", w.sessions)
	}
	if len(w.ended) != 0 {
		t.Errorf("a seal was reported as a death: %v", w.ended)
	}
	w.mu.Unlock()
	w.noHostMounts(before)
	hostReads(t, filepath.Join(w.root, "homes"), mark)

	// sealed: refused, with the reason, and nothing started
	_, err = s.Acquire(acct("alice"))
	if !IsSealed(err) || !strings.Contains(err.Error(), "the vault is sealed — an admin has to unseal it") {
		t.Fatalf("an open while sealed: %v", err)
	}
	if err := s.Create(acct("bob")); !IsSealed(err) {
		t.Fatalf("a creation while sealed: %v", err)
	}
	if _, err := os.Lstat(s.dir(acct("bob"))); err == nil {
		t.Fatal("a home was created while sealed")
	}
	if len(s.Holding()) != 0 {
		t.Fatalf("holding %v while sealed", s.Holding())
	}
	l.Release()

	// unsealed: the home is as it was
	if err := w.barrier.Unseal(itPassphrase); err != nil {
		t.Fatal(err)
	}
	l2, err := s.Acquire(acct("alice"))
	if err != nil {
		t.Fatalf("after the unseal: %v", err)
	}
	defer l2.Release()
	wantAll(t, "after the unseal", w.run(l2, `cat ~/f`), mark)
}

// A wrong key — another workspace's vault over this workspace's homes — is
// refused, and the volume is not touched; so is a gocryptfs without the
// mode, and an xbind without sandboxes. None of them opens the plaintext
// directory that sits where a kept original would.
func TestHomeFailsClosed(t *testing.T) {
	w := newWorld(t, nil)
	s := w.s
	_, gocryptfs := itEnv(t)
	before := hostMounts(t)
	if err := s.Create(acct("alice")); err != nil {
		t.Fatal(err)
	}
	l, err := s.Acquire(acct("alice"))
	if err != nil {
		t.Fatal(err)
	}
	w.run(l, `echo real > ~/f`)
	l.Release()
	// a kept original beside the volume: must never be what a session gets
	const kept = "KEPT-ORIGINAL-must-not-be-mounted"
	mustWrite(t, filepath.Join(s.plainHome(acct("alice")), "old"), kept)
	digest := tree(t, filepath.Join(w.root, "homes"))
	refused := func(what string, s2 *Store, wants ...string) {
		t.Helper()
		l, err := s2.Acquire(acct("alice"))
		if err == nil {
			out := w.run(l, `ls ~; cat ~/old 2>&1`)
			l.Release()
			t.Fatalf("%s: the home was opened:\n%s", what, out)
		}
		for _, want := range wants {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("%s: the refusal %q does not say %q", what, err, want)
			}
		}
		if now := tree(t, filepath.Join(w.root, "homes")); now != digest {
			t.Fatalf("%s: homes/ changed:\n%s\nwas:\n%s", what, now, digest)
		}
		if len(s2.Holding()) != 0 {
			t.Fatalf("%s: a hold is registered", what)
		}
		w.noHostMounts(before)
	}

	// another vault: its own data key, so another password for "home:alice"
	otherDir := t.TempDir()
	other, err := vault.Open(otherDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := other.Init("another workspace's passphrase"); err != nil {
		t.Fatal(err)
	}
	refused("another vault's key", w.store(gocryptfs, other, nil), "could not be mounted", "Password incorrect")

	if stock := os.Getenv("XBIN_GOCRYPTFS_STOCK"); stock != "" {
		refused("a gocryptfs without the mode", w.store(stock, w.barrier, nil), "lacks -xbin-fuse-fd", "is not opened any other way")
	} else {
		t.Log("XBIN_GOCRYPTFS_STOCK is not set: the stock-gocryptfs case is not run")
	}
	refused("no gocryptfs", w.store("", w.barrier, nil), "no gocryptfs binary", "is not opened any other way")
	refused("without sandboxes", w.store(gocryptfs, w.barrier, func(o *Options) { o.Isolated = false }), "--isolate", "is not opened any other way")

	// state.json gone, or damaged: refused, the volume untouched, nothing made
	state := filepath.Join(s.dir(acct("alice")), stateName)
	good, _ := os.ReadFile(state)
	for name, body := range map[string][]byte{"damaged": []byte(`{"v":1,"state":"encr`), "missing": nil} {
		if body == nil {
			if err := os.Rename(state, state+".aside"); err != nil { // (the test's own move)
				t.Fatal(err)
			}
		} else if err := os.WriteFile(state, body, 0o600); err != nil {
			t.Fatal(err)
		}
		digest = tree(t, filepath.Join(w.root, "homes"))
		refused("state.json "+name, s, "this home's state cannot be read")
		if err := s.Create(acct("alice")); err == nil {
			t.Fatalf("state.json %s: a new volume was created over the home", name)
		}
		if now := tree(t, filepath.Join(w.root, "homes")); now != digest {
			t.Fatalf("state.json %s: homes/ changed", name)
		}
		if body == nil {
			_ = os.Rename(state+".aside", state)
		}
	}
	if err := os.WriteFile(state, good, 0o600); err != nil {
		t.Fatal(err)
	}

	// and the right key still opens it, with what was there
	l, err = s.Acquire(acct("alice"))
	if err != nil {
		t.Fatalf("the right key: %v", err)
	}
	defer l.Release()
	out := w.run(l, `cat ~/f; ls ~`)
	wantAll(t, "the right key", out, "real")
	if strings.Contains(out, "old") {
		t.Fatalf("the kept original's file is in the encrypted home:\n%s", out)
	}
}

// gocryptfs killed, or the hold killed: reported once, for that person;
// their state is untouched; nothing is mounted on the host; the next open
// works and finds the data.
func TestHomeDeath(t *testing.T) {
	w := newWorld(t, nil)
	s := w.s
	before := hostMounts(t)
	for _, id := range []string{"alice", "bob"} {
		if err := s.Create(acct(id)); err != nil {
			t.Fatal(err)
		}
	}
	lb, err := s.Acquire(acct("bob"))
	if err != nil {
		t.Fatal(err)
	}
	defer lb.Release()
	bobInit, bobGC := w.holdPids(s, acct("bob"))
	for i, c := range []struct {
		name   string
		victim func(init, gc int) int
	}{
		{"gocryptfs is killed", func(_, gc int) int { return gc }},
		{"the hold is killed", func(init, _ int) int { return init }},
	} {
		t.Run(c.name, func(t *testing.T) {
			l, err := s.Acquire(acct("alice"))
			if err != nil {
				t.Fatal(err)
			}
			w.run(l, fmt.Sprintf(`echo round-%d >> ~/rounds`, i))
			initPid, gcPid := w.holdPids(s, acct("alice"))
			stateJSON, _ := os.ReadFile(filepath.Join(s.dir(acct("alice")), stateName))
			if err := syscall.Kill(c.victim(initPid, gcPid), syscall.SIGKILL); err != nil {
				t.Fatal(err)
			}
			select {
			case <-l.Done():
			case <-time.After(20 * time.Second):
				t.Fatal("the lease was not told its hold is gone")
			}
			gone(t, initPid, gcPid)
			deadline := time.Now().Add(10 * time.Second)
			for {
				w.mu.Lock()
				n := len(w.ended)
				w.mu.Unlock()
				if n == i+1 {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("deaths reported: %v, want %d", w.ended, i+1)
				}
				time.Sleep(5 * time.Millisecond)
			}
			if f, err := l.Mount(); err == nil {
				f.Close()
				t.Fatal("a mount from a dead hold")
			}
			if now, _ := os.ReadFile(filepath.Join(s.dir(acct("alice")), stateName)); !bytes.Equal(now, stateJSON) {
				t.Fatalf("the death changed state.json:\n%s\nwas:\n%s", now, stateJSON)
			}
			w.noHostMounts(before)
			// the next open works, with what was written
			l2, err := s.Acquire(acct("alice"))
			if err != nil {
				t.Fatalf("the next open: %v", err)
			}
			out := w.run(l2, `cat ~/rounds`)
			for r := 0; r <= i; r++ {
				wantAll(t, "the next open", out, fmt.Sprintf("round-%d", r))
			}
			l.Release() // the dead hold's lease: releases nothing
			if s.Open(acct("alice")) != 1 {
				t.Fatalf("open %d after the old lease's release", s.Open(acct("alice")))
			}
			l2.Release()
		})
	}
	w.mu.Lock()
	if fmt.Sprint(w.ended) != "[alice alice]" {
		t.Errorf("deaths reported: %v", w.ended)
	}
	w.mu.Unlock()
	if syscall.Kill(bobInit, 0) != nil || syscall.Kill(bobGC, 0) != nil {
		t.Fatal("another person's hold ended")
	}
	wantAll(t, "another person's home", w.run(lb, `echo fine`), "fine")
}

// Two xbinds on one workspace: the second cannot serve a volume the first
// holds — two gocryptfs never run on one cipher directory.
func TestHomeOneHoldPerVolume(t *testing.T) {
	w := newWorld(t, nil)
	_, gocryptfs := itEnv(t)
	if err := w.s.Create(acct("alice")); err != nil {
		t.Fatal(err)
	}
	l, err := w.s.Acquire(acct("alice"))
	if err != nil {
		t.Fatal(err)
	}
	w.run(l, `echo first > ~/f`)
	second := w.store(gocryptfs, w.barrier, nil)
	old := lockWait
	lockWait = 300 * time.Millisecond
	defer func() { lockWait = old }()
	if l2, err := second.Acquire(acct("alice")); err == nil {
		l2.Release()
		t.Fatal("a second xbind opened a volume the first is serving")
	} else if !strings.Contains(err.Error(), "still held") {
		t.Fatalf("the refusal: %v", err)
	}
	wantAll(t, "the first xbind's session", w.run(l, `cat ~/f`), "first")
	// the first lets go: the second serves it
	l.Release()
	lockWait = old
	l2, err := second.Acquire(acct("alice"))
	if err != nil {
		t.Fatalf("the second xbind, after the first let go: %v", err)
	}
	defer l2.Release()
	wantAll(t, "the second xbind's session", w.run(l2, `cat ~/f`), "first")
}

// The probe, for real: it passes here, leaves nothing, and changes nothing
// else under homes/; a gocryptfs without the mode is refused with the
// reason and no volume is made with it.
func TestHomeProbe(t *testing.T) {
	w := newWorld(t, nil)
	_, gocryptfs := itEnv(t)
	homes := filepath.Join(w.root, "homes")
	mustWrite(t, filepath.Join(homes, "bob", ".bashrc"), "bob's plaintext home")
	mustWrite(t, filepath.Join(homes, "owner", ".claude", "x"), "the root token's")
	before := hostMounts(t)
	was := tree(t, homes)
	t0 := time.Now()
	if err := w.s.Probe(); err != nil {
		t.Fatalf("the probe: %v", err)
	}
	took := time.Since(t0)
	if ents := encEntries(w.s); len(ents) != 0 {
		t.Fatalf("the probe left %v", ents)
	}
	if there, marked := w.s.encState(); !there || !marked {
		t.Fatal("the homes/.enc the probe made does not carry xbind's marker")
	}
	_ = os.Remove(filepath.Join(w.s.encRoot(), encMarker)) // (the test's own two: so the trees compare)
	_ = os.Remove(w.s.encRoot())
	if now := tree(t, homes); now != was {
		t.Fatalf("the probe changed homes/:\n%s\nwas:\n%s", now, was)
	}
	w.noHostMounts(before)
	if out, _ := exec.Command("pgrep", "-f", w.root).Output(); len(bytes.TrimSpace(out)) != 0 {
		t.Fatalf("the probe left a process: %s", out)
	}
	t.Logf("measured here: the probe (create a volume, mount it, write through it, remove it) %v", took.Round(time.Millisecond))

	// the vault sealed: the probe still passes (it uses nothing of the vault's)
	w.barrier.Seal()
	if err := w.store(gocryptfs, w.barrier, nil).Probe(); err != nil {
		t.Fatalf("the probe with the vault sealed: %v", err)
	}
	_ = w.barrier.Unseal(itPassphrase)

	stock := os.Getenv("XBIN_GOCRYPTFS_STOCK")
	if stock == "" {
		itSkip(t, "XBIN_GOCRYPTFS_STOCK is not set: it names a gocryptfs WITHOUT -xbin-fuse-fd (any distribution's) — the stock-gocryptfs case needs one")
	}
	s2 := w.store(stock, w.barrier, nil)
	err := s2.Probe()
	if err == nil || !strings.Contains(err.Error(), "lacks -xbin-fuse-fd") {
		t.Fatalf("a stock gocryptfs: %v", err)
	}
	if err := s2.Create(acct("carol")); err == nil || !strings.Contains(err.Error(), "lacks -xbin-fuse-fd") {
		t.Fatalf("a creation with a stock gocryptfs: %v", err)
	}
	if _, err := os.Lstat(s2.dir(acct("carol"))); err == nil {
		t.Fatal("a home was created with a gocryptfs that cannot serve it")
	}
}

// The processes that hold a home's key: no core dumps, the vault's
// passphrase not in gocryptfs' environment, and — where xbind has a
// delegated cgroup — a leaf of their own with a memory ceiling and no swap.
func TestHomeKeyHolders(t *testing.T) {
	t.Setenv("XBIN_VAULT_PASSPHRASE", "PASSPHRASE-SENTINEL-must-not-reach-gocryptfs")
	cg := cgroup.New()
	w := newWorld(t, func(o *Options) { o.Leaf = CgroupLeaf(cg) })
	s := w.s
	if err := s.Create(acct("alice")); err != nil {
		t.Fatal(err)
	}
	l, err := s.Acquire(acct("alice"))
	if err != nil {
		t.Fatal(err)
	}
	w.run(l, `echo x > ~/f`)
	initPid, gcPid := w.holdPids(s, acct("alice"))
	for _, pid := range []int{initPid, gcPid} {
		b, err := os.ReadFile(fmt.Sprintf("/proc/%d/limits", pid))
		if err != nil {
			t.Fatalf("limits of %d: %v", pid, err)
		}
		found := false
		for _, line := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(line, "Max core file size") {
				found = true
				if f := strings.Fields(line); len(f) < 6 || f[4] != "0" || f[5] != "0" {
					t.Errorf("process %d may dump core: %s", pid, line)
				}
			}
		}
		if !found {
			t.Errorf("no core limit line for %d", pid)
		}
	}
	env, err := os.ReadFile(fmt.Sprintf("/proc/%d/environ", gcPid))
	if err != nil {
		t.Logf("gocryptfs' environment is not readable here (%v): not checked", err)
	} else if bytes.Contains(env, []byte("SENTINEL")) || bytes.Contains(env, []byte("XBIN_")) {
		t.Errorf("gocryptfs' environment holds xbind's: %q", env)
	}
	if hostEnv, err := os.ReadFile(fmt.Sprintf("/proc/%d/environ", initPid)); err == nil && bytes.Contains(hostEnv, []byte("SENTINEL")) {
		t.Errorf("the hold's init has the vault passphrase in its environment")
	}
	cmdline, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", gcPid))
	args := strings.Split(strings.TrimRight(string(cmdline), "\x00"), "\x00")
	want := "gocryptfs -fg -q -nosyslog -xbin-fuse-fd"
	if !strings.HasPrefix(strings.Join(args, " "), want) || !strings.Contains(strings.Join(args, " "), "-passfile /proc/self/fd/5 /c /dev/fd/4") {
		t.Errorf("gocryptfs runs as %q", args)
	}

	if !cg.Enabled() {
		l.Release()
		// The leaf is the ONE check that a home's key is kept out of swap.
		// A delegated cgroup is no prerequisite of an encrypted home (the
		// hold then runs in xbind's own cgroup) — but a run that REQUIRES
		// its prerequisites does not pass over this in silence: it fails,
		// unless whoever runs it has said, out loud, that this machine has
		// no delegation (XBIN_E2E_NO_CGROUP=1: make homes-check sets it
		// where systemd-run cannot delegate, and writes that into the
		// job's summary).
		const why = "no delegated cgroup here: the hold's leaf — memory.swap.max=0, the no-swap rule of a home's key — is NOT checked (run under systemd-run --user --scope -p Delegate=yes)"
		if os.Getenv("XBIN_E2E_REQUIRE") == "1" && os.Getenv("XBIN_E2E_NO_CGROUP") != "1" {
			t.Fatalf("XBIN_E2E_REQUIRE=1 and %s", why)
		}
		t.Skip(why)
	}
	for _, pid := range []int{initPid, gcPid} {
		b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cgroup", pid))
		if !strings.Contains(string(b), "comp-home-alice") {
			t.Errorf("process %d is in cgroup %q, not the home's leaf", pid, strings.TrimSpace(string(b)))
		}
	}
	b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cgroup", gcPid))
	leaf := filepath.Join("/sys/fs/cgroup", strings.TrimPrefix(strings.TrimSpace(string(b)), "0::"))
	for file, want := range map[string]string{"memory.max": strconv.Itoa(HoldMemMax), "memory.swap.max": "0"} {
		got, err := os.ReadFile(filepath.Join(leaf, file))
		if err != nil || strings.TrimSpace(string(got)) != want {
			t.Errorf("%s/%s = %q (%v), want %s", leaf, file, strings.TrimSpace(string(got)), err, want)
		}
	}
	l.Release()
	if _, err := os.Stat(leaf); err == nil {
		t.Errorf("the leaf %s is still there after the hold ended", leaf)
	}
}

// reachProbe is run inside a sandbox with TARGETS, the host's pids of
// another person's hold and its gocryptfs, and of this sandbox's own
// person's. It tries every way a process could get at another process or
// at a mount it was not given, and prints "REACH <what>" for each that
// works; "PROBE-DONE" at its end.
const reachProbe = `
import os
# what it was handed, before anything here opens a file of its own
handed = {}
for fd in os.listdir("/proc/self/fd"):
    try: handed[fd] = os.readlink("/proc/self/fd/" + fd)
    except OSError: pass
import ctypes, errno, sys
libc = ctypes.CDLL(None, use_errno=True)
def name(e): return errno.errorcode.get(e, str(e))
def tried(what, ok, detail=""):
    print(("REACH " if ok else "no    ") + what + (" (" + detail + ")" if detail else ""))
def host_process(argv):
    a0 = os.path.basename(argv[0]) if argv and argv[0] else ""
    # (a sandbox's own fuse-overlayfs, serving its root, is a process of the sandbox)
    return a0 in ("gocryptfs", "xbind") or a0.endswith(".test") or (len(argv) > 1 and argv[1] == "__sandbox-init")
def look(proc):
    pids = [p for p in os.listdir(proc) if p.isdigit()]
    for p in pids:
        try: argv = open("%s/%s/cmdline" % (proc, p), "rb").read().decode("utf-8", "replace").split(chr(0))
        except OSError: continue
        if host_process(argv): tried("%s shows a process of the host: pid %s %s" % (proc, p, " ".join(argv)[:70]), True)
    return len(pids)
print("procs-visible %d" % look("/proc"))
procs = ["/proc"] + [p for p in os.environ.get("ALSO_PROC", "").split(",") if p]   # (the control: a /proc it must never be given)
for p in procs[1:]: print("%s shows %d processes" % (p, look(p)))
for t in [int(x) for x in os.environ["TARGETS"].split(",")]:
  for proc in procs:
    for f in ("root", "cwd", "fd", "mem", "environ", "maps", "ns/mnt", "ns/user", "ns/pid"):
        path = "%s/%d/%s" % (proc, t, f)
        try:
            if f in ("root", "cwd", "fd"): os.listdir(path)
            elif f.startswith("ns/"): os.readlink(path)
            else: open(path, "rb").read(1)
            tried(path, True)
        except OSError as e: tried(path, False, name(e.errno))
  try:
    os.kill(t, 0); tried("kill(%d, 0)" % t, True)
  except OSError as e: tried("kill(%d, 0)" % t, False, name(e.errno))
  r = libc.ptrace(0x4206, t, 0, 0); e = ctypes.get_errno()   # PTRACE_SEIZE
  tried("ptrace(SEIZE, %d)" % t, r == 0, name(e))
  r = libc.syscall(434, t, 0); e = ctypes.get_errno()        # pidfd_open
  tried("pidfd_open(%d)" % t, r >= 0, name(e))
  if r >= 0: os.close(r)
# what this sandbox's mount table holds
mi = open("/proc/self/mountinfo").read()
print("proc-mounts %d" % len([l for l in mi.splitlines() if " - proc " in l]))
if "fuse.gocryptfs" in mi or " - fuse" in mi and "gocryptfs" in mi: tried("a gocryptfs mount is in this sandbox's mount table", True)
if os.path.isdir("/home/h/.") and os.environ.get("HAS_HOME") == "1":
    st = os.statvfs("/home/h")
    home = [l.split(" - ")[1].split(" ")[0] for l in mi.splitlines() if " /home/h " in l]
    print("home-is " + ",".join(home))
    if home != ["overlay"]: tried("the home is not the overlay: " + ",".join(home), True)
    for d in ("/home/h/../v", "/home/h/../../v", "/v", "/c", "/e", "/m"):
        if os.path.isdir(d) and d in ("/v", "/c", "/m"): tried("a directory of the hold's root is here: " + d, True)
# a /proc of its own making, where it may mount one
os.makedirs("/tmp/p", exist_ok=True)
if libc.mount(b"proc", b"/tmp/p", b"proc", 0, None) == 0: print("new-proc-mount shows %d processes" % look("/tmp/p"))
else: print("new-proc-mount refused " + name(ctypes.get_errno()))
# the cgroup tree, where it may mount one: as it is, and in a cgroup namespace of its own
def cg(at):
    os.makedirs(at, exist_ok=True)
    if libc.mount(b"cgroup2", at.encode(), b"cgroup2", 0, None) != 0:
        print("cgroup-mount at %s refused %s" % (at, name(ctypes.get_errno()))); return
    seen = []
    for root, dirs, files in os.walk(at):
        for d in dirs:
            seen.append(os.path.join(root, d))
            if "home-" in d: tried("a home hold's cgroup is visible: %s (cgroup.kill writable: %s)" % (os.path.join(root, d), os.access(os.path.join(root, d, "cgroup.kill"), os.W_OK)), True)
    print("cgroup-mount at %s shows %d groups" % (at, len(seen)))
cg("/tmp/cg1")
if libc.unshare(0x02000000) == 0: cg("/tmp/cg2")   # CLONE_NEWCGROUP
else: print("cgroup-namespace refused " + name(ctypes.get_errno()))
# what it was handed: nothing but its own three, and the listing's own
for fd, to in sorted(handed.items()):
    if int(fd) > 2 and not to.startswith("/proc/"): tried("an inherited descriptor %s -> %s" % (fd, to), True)
print("handed-descriptors " + " ".join("%s=%s" % kv for kv in sorted(handed.items())))
print("PROBE-DONE")
`

// CODE IN A SANDBOX CANNOT REACH A HOME'S HOLD — another person's, or its
// own person's raw volume — through /proc, a signal, ptrace, a pidfd, a
// /proc or cgroup tree of its own mounting, or a descriptor it inherited.
// For each kind of sandbox xbind runs: an admin's terminal (every
// capability in its own user namespace), a member's (restricted), a tile's
// backend, a container-host tile's, and xbind's own file tools. In both
// uid modes sandbox root is xbind's own host uid — the uid that, ON THE
// HOST, can read a hold through /proc (the honest negative, asserted in
// TestHomeHostReaders): what keeps a sandbox out is that it has no name
// for the hold's processes, not who it is.
func TestSandboxesCannotReachAHold(t *testing.T) {
	cg := cgroup.New()
	w := newWorld(t, func(o *Options) { o.Leaf = CgroupLeaf(cg) })
	s := w.s
	for _, id := range []string{"alice", "bob"} {
		if err := s.Create(acct(id)); err != nil {
			t.Fatal(err)
		}
	}
	la, err := s.Acquire(acct("alice"))
	if err != nil {
		t.Fatal(err)
	}
	defer la.Release()
	lb, err := s.Acquire(acct("bob"))
	if err != nil {
		t.Fatal(err)
	}
	defer lb.Release()
	const secret = "BOBS-SECRET-5c1e"
	w.run(lb, `echo `+secret+` > ~/secret`)
	w.run(la, `echo alices > ~/mine`)
	aInit, aGC := w.holdPids(s, acct("alice"))
	bInit, bGC := w.holdPids(s, acct("bob"))
	targets := fmt.Sprintf("TARGETS=%d,%d,%d,%d", bInit, bGC, aInit, aGC)

	for _, c := range []struct {
		name string
		home bool // alice's home is mounted (a session of hers)
		mod  func(*sandbox.Spec)
	}{
		{"an admin's terminal", true, func(sp *sandbox.Spec) { sp.MountGuard = false }},
		{"an admin's terminal on the host's network", true, func(sp *sandbox.Spec) { sp.HostNet = true }},
		{"a member's terminal", true, func(sp *sandbox.Spec) { sp.Restricted = true }},
		{"a tile's backend", false, func(sp *sandbox.Spec) { sp.Unprivileged, sp.MountGuard = true, false }},
		{"a container-host tile", false, func(sp *sandbox.Spec) { sp.Unprivileged, sp.Containers, sp.MountGuard = true, true, false }},
		{"xbind's file tool", false, func(sp *sandbox.Spec) { sp.Unprivileged, sp.FileCaps, sp.MountGuard = true, true, false }},
	} {
		t.Run(c.name, func(t *testing.T) {
			var f *os.File
			env := []string{targets}
			if c.home {
				var err error
				if f, err = la.Mount(); err != nil {
					t.Fatal(err)
				}
				env = append(env, "HAS_HOME=1")
			}
			out := w.runSpec(f, c.mod, "python3 -c "+shellQuote(reachProbe)+" 2>&1", env...)
			if !strings.Contains(out, "PROBE-DONE") {
				t.Fatalf("the probe did not finish:\n%s", out)
			}
			var reached, facts []string
			for _, line := range strings.Split(out, "\n") {
				switch {
				case strings.HasPrefix(line, "REACH "):
					reached = append(reached, line)
				case line != "" && !strings.HasPrefix(line, "no    ") && line != "PROBE-DONE":
					facts = append(facts, line)
				}
			}
			if len(reached) > 0 {
				t.Errorf("code in %s can reach a hold:\n  %s\n(all of it:\n%s)", c.name, strings.Join(reached, "\n  "), out)
			}
			if strings.Contains(out, secret) {
				t.Errorf("%s read another person's file:\n%s", c.name, out)
			}
			t.Logf("%s: %s", c.name, strings.Join(facts, "; "))
		})
	}
	// The control: the probe SEES a way in when there is one. A sandbox
	// that is handed the host's /proc — which no sandbox of xbind's is —
	// finds the host's processes there.
	t.Run("the control: a sandbox handed the host's /proc", func(t *testing.T) {
		out := w.runSpec(nil, func(sp *sandbox.Spec) {
			sp.MountGuard = false
			sp.Binds = append(sp.Binds, sandbox.Bind{Src: "/proc", Dst: "/mnt/hostproc"})
		}, "python3 -c "+shellQuote(reachProbe)+" 2>&1", targets, "ALSO_PROC=/mnt/hostproc")
		if !strings.Contains(out, "PROBE-DONE") {
			t.Fatalf("the probe did not finish:\n%s", out)
		}
		if !strings.Contains(out, "REACH /mnt/hostproc shows a process of the host") {
			t.Fatalf("the probe did not notice the host's /proc it was handed:\n%s", out)
		}
		var reached []string
		for _, line := range strings.Split(out, "\n") {
			if strings.HasPrefix(line, "REACH ") && !strings.Contains(line, "shows a process of the host") {
				reached = append(reached, line)
			}
		}
		// what even THAT gives of a hold (recorded, not required): the hold's
		// processes are not dumpable, and a sibling user namespace has no
		// capability over them
		t.Logf("with the host's /proc, of the holds' processes: %d paths reached %v", len(reached), reached)
	})
	// both holds are as they were
	wantAll(t, "bob's home after the probes", w.run(lb, `cat ~/secret`), secret)
	wantAll(t, "alice's home after the probes", w.run(la, `cat ~/mine`), "alices")
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// WHAT THE HOST SEES OF AN OPEN HOME, each claim of the spec's §1 held to
// the code:
//
//   - while a session has the home attached (not after): no mount of it in
//     the host's mount table — this process's, a helper's in the host's
//     namespaces, pid 1's — though the session's own table has it;
//   - the honest negative: a host process of xbind's own uid — not an
//     ancestor of the hold — READS the home through /proc/<hold>/root, and
//     can open gocryptfs's memory. Asserted, so the spec stays true;
//   - another user of the host (a process with another uid and no
//     capabilities) can do none of it, and cannot read the ciphertext.
func TestHomeHostView(t *testing.T) {
	rootfs, gocryptfs := itEnv(t)
	w := newWorldAt(t, itReachableRoot(t), rootfs, gocryptfs, nil)
	s := w.s
	before := hostMounts(t)
	if err := s.Create(acct("alice")); err != nil {
		t.Fatal(err)
	}
	l, err := s.Acquire(acct("alice"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release()
	const mark = "HOST-VIEW-MARK-e41b7"
	f, err := l.Mount()
	if err != nil {
		t.Fatal(err)
	}
	// (~/up once the mark is written: the host's reads below look for it)
	session := w.startSpec(f, nil, `echo `+mark+` > ~/f && touch ~/up; while [ ! -e ~/stop ]; do sleep 0.05; done; echo session-''ended`)
	stop := func() string {
		w.run(l, `touch ~/stop`) // (another session of hers: one filesystem)
		return session.wait()
	}
	deadline := time.Now().Add(30 * time.Second)
	for !strings.Contains(w.run(l, `test -e ~/up && echo U''P`), "UP") {
		if time.Now().After(deadline) {
			t.Fatalf("the session never came up:\n%s", session.out.String())
		}
	}
	initPid, gcPid := w.holdPids(s, acct("alice"))

	// 1. the mount tables, with the session alive
	theirs, err := os.ReadFile(fmt.Sprintf("/proc/%d/mountinfo", session.pid))
	if err != nil {
		t.Fatalf("the session's mount table: %v", err)
	}
	has := false
	for _, line := range strings.Split(string(theirs), "\n") {
		if strings.Contains(line, " /home/h ") && strings.Contains(line, " - overlay ") {
			has = true
		}
	}
	if !has {
		t.Fatalf("the session has no overlay at its home (so this test proves nothing):\n%s", theirs)
	}
	w.noHostMounts(before)
	helper, err := exec.Command("cat", "/proc/self/mountinfo").Output() // a process of the host's namespaces
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(helper), "\n") {
		if strings.Contains(line, w.root) || strings.Contains(line, "/bxhold.") {
			t.Fatalf("a host process sees a mount of the home while a session has it: %s", line)
		}
	}
	hostReads(t, filepath.Join(w.root, "homes"), mark)

	// 2. the honest negative: xbind's own uid, from the host
	viaRoot := fmt.Sprintf("/proc/%d/root/v/home/f", initPid)
	out, err := exec.Command("cat", viaRoot).CombinedOutput()
	if err != nil || !strings.Contains(string(out), mark) {
		t.Errorf("a host process of xbind's uid could NOT read the open home through %s (%v: %s) — the spec says it can (§1.2): if the kernel now refuses, say so there", viaRoot, err, bytes.TrimSpace(out))
	}
	if mem, err := os.Open(fmt.Sprintf("/proc/%d/mem", gcPid)); err != nil {
		t.Logf("gocryptfs's memory could not be opened from the host by xbind's uid here: %v (the spec says it can; Yama or an LSM may refuse)", err)
	} else {
		mem.Close()
	}

	// 3. another user of the host. The workspace itself is made reachable
	// to everybody first (the test's own directories), so that what keeps
	// that user out is the home's own modes and nothing above them — and
	// the probe says so ("CONTROL").
	if b := blockedFor(w.root); b != "" {
		t.Fatalf("the workspace was put where another user cannot reach it (%s): itReachableRoot's own fault", b)
	}
	cipher := filepath.Join(s.dir(acct("alice")), volumeDir)
	probe := fmt.Sprintf(`
no() { if "$@" >/dev/null 2>&1; then echo "REACH $*"; else echo "no    $*"; fi; }
no cat /proc/%[1]d/root/v/home/f
no ls /proc/%[1]d/root/
no ls /proc/%[1]d/fd
no cat /proc/%[1]d/environ
no cat /proc/%[2]d/environ
no head -c1 /proc/%[2]d/mem
no ls /proc/%[2]d/root/
no kill -0 %[1]d
no kill -0 %[2]d
no ls %[3]s
no cat %[3]s/gocryptfs.conf
no cat %[4]s/state.json
no ls %[4]s
no ls %[5]s/homes
no ls %[5]s/homes/.enc
if ls %[5]s >/dev/null 2>&1; then echo CONTROL-the-workspace-is-reachable; fi
id -u
echo PROBE-DONE`, initPid, gcPid, cipher, s.dir(acct("alice")), w.root)
	other, err := exec.Command("unshare", "-U", "--map-root-user", "--map-auto",
		"setpriv", "--reuid=1000", "--regid=1000", "--clear-groups", "--inh-caps=-all", "sh", "-c", probe).CombinedOutput()
	switch {
	case err != nil || !strings.Contains(string(other), "PROBE-DONE"):
		// no sub-uid range for this user: there is no second uid to be
		t.Logf("another host user could not be played here (%v: %s): that claim is reasoned on this host, not tested — the home's directory is mode 0700, and /proc/<pid> of another uid's process gives nothing without CAP_SYS_PTRACE", err, bytes.TrimSpace(other))
	case strings.Contains(string(other), "REACH "):
		t.Errorf("another user of the host can reach an open home:\n%s", other)
	case !strings.Contains(string(other), "CONTROL-the-workspace-is-reachable"):
		t.Errorf("the other user could not reach the workspace at all, so its refusals prove nothing about the home:\n%s", other)
	default:
		t.Logf("another user of the host (a sub-uid, no capabilities): every one of %d attempts refused", strings.Count(string(other), "no    "))
	}

	if out := stop(); !strings.Contains(out, "session-ended") {
		t.Fatalf("the session:\n%s", out)
	}
}

// Two accounts of one id, on real volumes: the second — made after the
// first was deleted — has a home of its own beside the first's, sees
// nothing of it, and cannot open it even when a determined hand has
// renamed the first's directory AND rewritten its state to pass: the key
// is the id's and the instance's, and gocryptfs refuses it.
func TestHomeOfAnotherAccountWithTheSameID(t *testing.T) {
	first, second := acct("alice"), acct2("alice")
	w := newWorld(t, func(o *Options) {
		// (the users store's tombstones: the first alice was deleted, and
		// so was — for the forgery below — the second)
		o.Retired = func(id, instance string) bool {
			return id == "alice" && (instance == first.Instance || instance == second.Instance)
		}
	})
	s := w.s
	const mark = "THE-FIRST-ALICES-FILE-93ab"
	if err := s.Create(first); err != nil {
		t.Fatal(err)
	}
	l, err := s.Acquire(first)
	if err != nil {
		t.Fatal(err)
	}
	w.run(l, `echo `+mark+` > ~/hers`)
	if err := l.Release(); err != nil {
		t.Fatal(err)
	}
	// the account is deleted; its volume stays. Another alice:
	if st, err := s.StateOf(second); err != nil || st != StatePlain {
		t.Fatalf("the new account: %q %v", st, err)
	}
	if err := s.Create(second); err != nil {
		t.Fatal(err)
	}
	l2, err := s.Acquire(second)
	if err != nil {
		t.Fatal(err)
	}
	out := w.run(l2, `ls -a ~; cat ~/hers 2>&1; echo mine > ~/mine`)
	if strings.Contains(out, mark) || strings.Contains(out, "hers\n") {
		t.Fatalf("the new account sees the deleted account's home:\n%s", out)
	}
	if err := l2.Release(); err != nil {
		t.Fatal(err)
	}
	if kept := s.Kept(second); len(kept) != 1 || kept[0] != first.volume() {
		t.Fatalf("kept: %v", kept)
	}

	// the forgery: the first's volume under a third account's name, its
	// state rewritten to say so
	third := Account{ID: "alice", Instance: instanceOf("alice", 3)}
	if err := os.Rename(s.dir(first), s.dir(third)); err != nil {
		t.Fatal(err)
	}
	if err := writeState(s.dir(third), stateFile{State: StateEncrypted, Account: third.ID, Instance: third.Instance, Since: 1, Born: true}); err != nil {
		t.Fatal(err)
	}
	digest := tree(t, s.dir(third))
	l3, err := s.Acquire(third)
	if err == nil {
		out := w.run(l3, `cat ~/hers`)
		l3.Release()
		t.Fatalf("another account opened the first account's volume:\n%s", out)
	}
	if !strings.Contains(err.Error(), "could not be mounted") || !strings.Contains(err.Error(), "Password incorrect") {
		t.Fatalf("the refusal: %v", err)
	}
	if now := tree(t, s.dir(third)); now != digest {
		t.Fatal("the volume was changed by the refused open")
	}
	// put back, the first account still opens its own
	if err := os.Rename(s.dir(third), s.dir(first)); err != nil {
		t.Fatal(err)
	}
	if err := writeState(s.dir(first), stateFile{State: StateEncrypted, Account: first.ID, Instance: first.Instance, Since: 1, Born: true}); err != nil {
		t.Fatal(err)
	}
	l, err = s.Acquire(first)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release()
	wantAll(t, "the first account's own home", w.run(l, `cat ~/hers`), mark)
}

// A home's raw volume in one of xbind's confined runs — the one way to
// it — and what a session gets instead: its home, and nothing else of the
// volume.
func TestHomeVolumeInAConfinedRun(t *testing.T) {
	w := newWorld(t, nil)
	s := w.s
	alice := acct("alice")
	if err := s.Create(alice); err != nil {
		t.Fatal(err)
	}
	l, err := s.Acquire(alice)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release()
	out := w.run(l, `echo from-a-session > ~/f; ls -a ~; ls ~/.. 2>&1 | head -3`)
	if strings.Contains(out, "work") {
		t.Fatalf("a session sees the volume's own directories:\n%s", out)
	}
	if f, err := l.RawVolume(confine.RawToken{}); err == nil {
		f.Close()
		t.Fatal("the raw volume was handed to a caller that is not internal/confine")
	}
	confine.Configure(w.rootfs)
	defer confine.Configure("")
	const at = "/mnt/home-volume"
	b, done, err := confine.MountedVolume(l, at, true)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	res, err := confine.Run(context.Background(), confine.Cmd{
		Argv:   []string{"sh", "-c", "ls " + at + " && cat " + at + "/home/f && du -sb " + at + "/home | cut -f1"},
		Binds:  []sandbox.Bind{b},
		FSCaps: true,
	})
	if err != nil {
		t.Fatalf("a confined run with the volume: %v\n%s%s", err, res.Stdout, res.Stderr)
	}
	wantAll(t, "the volume in a confined run", string(res.Stdout), "home", "work", "from-a-session")
	if _, err := os.Lstat(at); err == nil {
		t.Fatalf("%s exists on the host", at)
	}
}

// stoppingHold is a real hold whose gocryptfs is stopped (SIGSTOP) the
// moment its first clone has been handed out: what a caller that then
// works THROUGH the clone finds is a server that answers nothing.
type stoppingHold struct {
	*sandbox.Hold
	t       *testing.T
	stopped chan int
}

func (h *stoppingHold) MountOf(name string) (*os.File, error) {
	f, err := h.Hold.MountOf(name)
	if err != nil {
		return nil, err
	}
	tasks, _ := filepath.Glob(fmt.Sprintf("/proc/%d/task/*/children", h.Hold.Pid()))
	for _, task := range tasks {
		b, _ := os.ReadFile(task)
		for _, c := range strings.Fields(string(b)) {
			pid, _ := strconv.Atoi(c)
			if cmd, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid)); bytes.HasPrefix(cmd, []byte("gocryptfs\x00")) {
				if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
					h.t.Errorf("stop gocryptfs: %v", err)
				}
				h.stopped <- pid
				return f, nil
			}
		}
	}
	h.t.Errorf("the hold %d has no gocryptfs child", h.Hold.Pid())
	return f, nil
}

// xbind works through a clone in ONE place — the probe's throwaway
// volume — and there it can be given up: with gocryptfs stopped the
// moment the clone is out, the probe does not hang (the hold review's
// M-1, for homestore). It answers "does not work here" within its bound,
// ends the hold — the stopped gocryptfs with it — and removes its
// throwaway volume; nothing stays mounted or running.
func TestHomeProbeServerThatHasStopped(t *testing.T) {
	w := newWorld(t, nil)
	s := w.s
	before := hostMounts(t)
	stopped := make(chan int, 1)
	s.start = func(hs sandbox.HoldSpec, o sandbox.HoldOptions) (hold, error) {
		hd, err := sandbox.StartHoldWith(hs, o)
		if err != nil {
			return nil, err
		}
		return &stoppingHold{Hold: hd, t: t, stopped: stopped}, nil
	}
	old := probeWait
	probeWait = 2 * time.Second
	defer func() { probeWait = old }()
	s.mu.Lock()
	s.probe = probeState{swept: true} // not asked yet
	s.mu.Unlock()

	done := make(chan error, 1)
	began := time.Now()
	go func() { done <- s.Probe() }()
	var gc int
	select {
	case gc = <-stopped:
	case <-time.After(60 * time.Second):
		t.Fatal("the probe never mounted its volume")
	}
	defer syscall.Kill(gc, syscall.SIGCONT) // (the test's own tidying, should the probe hang)
	var err error
	select {
	case err = <-done:
	case <-time.After(40 * time.Second):
		_ = syscall.Kill(gc, syscall.SIGCONT)
		<-done
		t.Fatal("the probe did not return in 40 s with gocryptfs stopped: xbind was held by it")
	}
	if err == nil || !strings.Contains(err.Error(), "does not work here") || !strings.Contains(err.Error(), "no answer within") {
		t.Fatalf("the probe on a volume whose gocryptfs answers nothing: %v", err)
	}
	if took := time.Since(began); took > 20*time.Second {
		t.Fatalf("the probe took %s (its bound on the work is %s)", took, probeWait)
	}
	// the stopped gocryptfs went with its hold, and nothing is left
	gone(t, gc)
	if ents := encEntries(s); len(ents) != 0 {
		t.Fatalf("the probe left %v under homes/.enc", ents)
	}
	w.noHostMounts(before)
	// and this answer is asked again later, like any failure that can pass
	if err := s.Available(); err == nil {
		t.Fatal("a probe that could not finish was taken for a yes")
	}
}

// What a session that outlived its seal can still read (the review's note
// (e)): a process in a sandbox holds a file of the home open — and has read
// its first bytes, so its page is in the kernel's cache — when the seal
// ends the home's server. Measured on 2026-11-27 (Linux 7.2), and held
// here so the threat model (plans/homes/encrypted-homes.md §1.2) cannot
// drift from it — this test fails the day the kernel answers otherwise:
//
//   - a read through the descriptor that was open across the seal STILL
//     RETURNS the file's bytes that were in the page cache (the overlay
//     reads its upper file's cached pages; the dead FUSE connection is not
//     asked);
//   - opening the file again by its path, and listing the home, fail
//     ("Transport endpoint is not connected").
//
// So what a session process had open and read stays readable to it until
// it closes the file or dies. The seal ends every session on the home
// FIRST (Options.EndSessions: their processes are killed) and only then
// the server, which is what keeps this to a process that outlived the
// end — and the pages stay in the kernel's memory until they are evicted.
func TestHomeOpenFileAfterTheSeal(t *testing.T) {
	w := newWorld(t, nil)
	s := w.s
	alice := acct("alice")
	if err := s.Create(alice); err != nil {
		t.Fatal(err)
	}
	l, err := s.Acquire(alice)
	if err != nil {
		t.Fatal(err)
	}
	const secret = "SEAL-OPENFD-SECRET-4e91d0"
	w.run(l, `printf 'ABCD`+secret+`' > ~/f`)
	sig := t.TempDir()
	f, err := l.Mount()
	if err != nil {
		t.Fatal(err)
	}
	// it reads 4 bytes (the whole page comes into the cache), says so,
	// waits for the seal, then reads on through the same descriptor, opens
	// the file again and lists the home
	r := w.startSpec(f, func(sp *sandbox.Spec) {
		sp.Binds = append(sp.Binds, sandbox.Bind{Src: sig, Dst: "/sig", RO: true})
	}, `exec 3< ~/f; dd bs=1 count=4 <&3 2>/dev/null; echo; echo READY
while [ ! -e /sig/go ]; do sleep 0.05; done
echo "AFTER-FD:$(dd bs=64 count=1 <&3 2>&1)"
echo "AFTER-REOPEN:$(cat ~/f 2>&1)"
echo "AFTER-LS:$(ls -a ~ 2>&1)"`)
	for deadline := time.Now().Add(60 * time.Second); !strings.Contains(r.out.String(), "READY"); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the reader never got ready:\n%s", r.out.String())
		}
	}
	w.barrier.Seal()
	if _, _, err := s.Seal("sealed"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sig, "go"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	out := r.wait()
	t.Logf("after the seal, a process that held the file open:\n%s", out)
	if !strings.Contains(out, "ABCD") {
		t.Fatalf("the read before the seal:\n%s", out)
	}
	line := func(tag string) string {
		i := strings.Index(out, tag)
		if i < 0 {
			t.Fatalf("no %s in:\n%s", tag, out)
		}
		rest := out[i+len(tag):]
		if j := strings.Index(rest, "\nAFTER-"); j >= 0 {
			rest = rest[:j]
		}
		return rest
	}
	if fd := line("AFTER-FD:"); !strings.Contains(fd, secret) {
		t.Fatalf("the open descriptor no longer reads the cached bytes after the seal (the threat model says it does — update §1.2): %q", fd)
	}
	for _, tag := range []string{"AFTER-REOPEN:", "AFTER-LS:"} {
		if got := line(tag); strings.Contains(got, secret) || !strings.Contains(got, "not connected") {
			t.Fatalf("%s after the seal: %q — want the dead connection's error", tag, got)
		}
	}
	l.Release()
}

// A home's overlay — the kernel's, over the volume's FUSE mount — answers
// a mkdir that races the creation of its parent directory with ECHILD
// ("No child processes"), where it should answer ENOENT or succeed: a
// Linux overlayfs race with a FUSE upper (seen on 7.2.15; 849 rounds of
// 2000 here). The same race on the raw FUSE volume, on a kernel overlay
// over a plain directory, on tmpfs or on fuse-overlayfs answers it never.
// It is what made a coding agent (opencode, whose start makes its
// directories in parallel threads) fail at its start on an encrypted home
// now and then (the integration run's TestConnectorOnlyLive/opencode:
// "ECHILD: unknown error, mkdir …/.local/share/opencode/repos").
// Opt-in (XBIN_HOMES_OVERLAY_RACE=1) until the stack no longer meets it:
// it fails where the kernel has the race.
func TestHomeOverlayMkdirRace(t *testing.T) {
	if os.Getenv("XBIN_HOMES_OVERLAY_RACE") == "" {
		t.Skip("opt-in (XBIN_HOMES_OVERLAY_RACE=1): a kernel race the stack still meets")
	}
	w := newWorld(t, nil)
	alice := acct("alice")
	if err := w.s.Create(alice); err != nil {
		t.Fatal(err)
	}
	l, err := w.s.Acquire(alice)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release()
	confine.Configure(w.rootfs)
	defer confine.Configure("")
	bin := t.TempDir()
	build := exec.Command("go", "build", "-o", filepath.Join(bin, "racemkdir"), "./testdata/racemkdir")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build the race: %v\n%s", err, out)
	}
	run := func(binds []sandbox.Bind, dir string) string {
		t.Helper()
		res, err := confine.Run(context.Background(), confine.Cmd{
			Argv:  []string{"/opt/race/racemkdir", dir, "2000"},
			Binds: append(binds, confine.At(bin, "/opt/race", true)), FSCaps: true, Timeout: 5 * time.Minute,
		})
		if err != nil {
			t.Fatalf("the race in %s: %v\n%s%s", dir, err, res.Stdout, res.Stderr)
		}
		return strings.TrimSpace(string(res.Stdout))
	}
	raw, done, err := confine.MountedVolume(l, "/mnt/v", false)
	if err != nil {
		t.Fatal(err)
	}
	onRaw := run([]sandbox.Bind{raw}, "/mnt/v")
	done()
	f, err := l.Mount()
	if err != nil {
		t.Fatal(err)
	}
	onHome := run([]sandbox.Bind{{Dst: "/mnt/h", Mount: f}}, "/mnt/h")
	t.Logf("the raw FUSE volume: %s; the home's overlay over it: %s", onRaw, onHome)
	if !strings.HasPrefix(onHome, "ECHILD 0 ") {
		t.Fatalf("a mkdir racing its parent's creation answered ECHILD on the home (%s; the raw volume: %s)", onHome, onRaw)
	}
}
