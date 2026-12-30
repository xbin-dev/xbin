//go:build linux

package cgroup

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// fakeBase is a Manager over a temp dir standing in for xbind's delegated
// cgroup. rmdir behaves as on cgroupfs: a populated leaf is EBUSY, and the
// control files go with the leaf.
func fakeBase(t *testing.T) (*Manager, string) {
	t.Helper()
	base := t.TempDir()
	old := rmdir
	rmdir = func(p string) error {
		if _, err := os.Stat(p); err != nil {
			return err
		}
		if populated(p) {
			return syscall.EBUSY
		}
		return os.RemoveAll(p)
	}
	t.Cleanup(func() { rmdir = old })
	return &Manager{base: base, enabled: true}, base
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAddWithWritesTheLimits(t *testing.T) {
	m, base := fakeBase(t)
	// the shared caps SetLimits installs are not a tile sandbox's
	m.SetLimits(Limits{MemMax: 2 << 30, PidsMax: 512, CPUWeight: 100})

	// namespace mode: memMiB 1024 + 128, no soft ceiling (D306), the sandbox's pids, 2 vCPUs
	leaf, err := m.AddWith("sbx-apps~x-1234-build", 4242, Limits{MemMax: 1152 << 20, PidsMax: 4096, CPUWeight: 100, CPUMax: 2 * cpuPeriod, NoSwap: true})
	if err != nil || leaf != "sbx-apps~x-1234-build" {
		t.Fatalf("AddWith = %q, %v", leaf, err)
	}
	dir := filepath.Join(base, "comp-sbx-apps~x-1234-build")
	for f, want := range map[string]string{
		"memory.max": "1207959552", "memory.high": "max", "pids.max": "4096",
		"cpu.weight": "100", "cpu.max": "200000 100000", "cgroup.procs": "4242", "memory.swap.max": "0",
	} {
		if got := read(t, filepath.Join(dir, f)); got != want {
			t.Errorf("%s = %q, want %q", f, got, want)
		}
	}

	// VM mode: no memory.high (the guest holds its memory by design)
	if _, err := m.AddWith("sbx-vm", 4343, Limits{MemMax: 704 << 20, MemHigh: -1, PidsMax: 512, CPUMax: 3 * cpuPeriod}); err != nil {
		t.Fatal(err)
	}
	vmDir := filepath.Join(base, "comp-sbx-vm")
	if _, err := os.Stat(filepath.Join(vmDir, "memory.high")); !os.IsNotExist(err) {
		t.Error("a VM leaf got a memory.high")
	}
	if got := read(t, filepath.Join(vmDir, "cpu.max")); got != "300000 100000" {
		t.Errorf("VM cpu.max = %q", got)
	}

	// cgroups off: no leaf, no error — the sandbox runs without limits
	if leaf, err := (&Manager{}).AddWith("sbx-x", 1, Limits{MemMax: 1 << 30}); leaf != "" || err != nil {
		t.Errorf("disabled AddWith = %q, %v", leaf, err)
	}
	// a name is one path segment
	for _, bad := range []string{"", ".", "..", "../init", "a/b"} {
		if _, err := m.AddWith(bad, 1, Limits{}); err == nil {
			t.Errorf("AddWith(%q) accepted", bad)
		}
	}
	if _, err := os.Stat(filepath.Join(base, "init", "cgroup.procs")); !os.IsNotExist(err) {
		t.Error("a bad name reached outside the comp- leaves")
	}
}

// A leaf a previous run left is replaced when empty — its old limits gone —
// and refused while a process still holds it.
func TestAddWithStaleLeaf(t *testing.T) {
	m, base := fakeBase(t)
	if _, err := m.AddWith("sbx-a", 1, Limits{MemMax: 1 << 30, CPUMax: cpuPeriod}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(base, "comp-sbx-a")
	if _, err := m.AddWith("sbx-a", 2, Limits{PidsMax: 64}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "cpu.max")); !os.IsNotExist(err) {
		t.Error("the previous run's cpu.max survived")
	}
	if got := read(t, filepath.Join(dir, "cgroup.procs")); got != "2" {
		t.Errorf("cgroup.procs = %q", got)
	}

	_ = os.WriteFile(filepath.Join(dir, "cgroup.events"), []byte("populated 1\nfrozen 0\n"), 0o644)
	if !m.Populated("sbx-a") {
		t.Fatal("Populated = false for a populated leaf")
	}
	if _, err := m.AddWith("sbx-a", 3, Limits{}); err == nil {
		t.Fatal("a start joined a leaf an orphan still holds")
	}
	if got := read(t, filepath.Join(dir, "cgroup.procs")); got != "2" {
		t.Errorf("the refused start touched the leaf: cgroup.procs = %q", got)
	}
	if m.Populated("sbx-none") || (&Manager{}).Populated("sbx-a") {
		t.Error("Populated = true for a missing leaf or with cgroups off")
	}
}

func TestKillWritesCgroupKill(t *testing.T) {
	m, base := fakeBase(t)
	dir := filepath.Join(base, "comp-sbx-k")
	_ = os.Mkdir(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "cgroup.kill"), nil, 0o644)
	if err := m.Kill("sbx-k"); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(dir, "cgroup.kill")); got != "1" {
		t.Errorf("cgroup.kill = %q", got)
	}
	if err := m.Kill("sbx-missing"); err != nil {
		t.Errorf("Kill of a missing leaf: %v", err)
	}
}

// sleeper starts a process for a leaf to list, and reports its exit.
func sleeper(t *testing.T) (*exec.Cmd, chan error) {
	t.Helper()
	cmd := exec.Command("sleep", "60")
	if err := cmd.Start(); err != nil {
		t.Skip("no sleep:", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	return cmd, done
}

func killedBySignal(err error) bool {
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		return false
	}
	ws, ok := ee.Sys().(syscall.WaitStatus)
	return ok && ws.Signaled() && ws.Signal() == syscall.SIGKILL
}

// Without cgroup.kill (kernels before 5.14), Kill SIGKILLs every listed pid
// and waits for the leaf to report empty.
func TestKillFallback(t *testing.T) {
	m, base := fakeBase(t)
	cmd, done := sleeper(t)
	dir := filepath.Join(base, "comp-sbx-f")
	_ = os.Mkdir(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "cgroup.procs"), []byte(strconv.Itoa(cmd.Process.Pid)+"\n"), 0o644)
	events := filepath.Join(dir, "cgroup.events")
	_ = os.WriteFile(events, []byte("populated 1\n"), 0o644)
	exited := make(chan error, 1)
	go func() {
		err := <-done
		_ = os.WriteFile(events, []byte("populated 0\n"), 0o644) // the kernel's view once it exits
		exited <- err
	}()

	if err := m.Kill("sbx-f"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-exited:
		if !killedBySignal(err) {
			t.Fatalf("the process ended with %v, want SIGKILL", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Kill returned before the leaf emptied")
	}
	if _, err := os.Stat(filepath.Join(dir, "cgroup.kill")); !os.IsNotExist(err) {
		t.Error("the fallback created a cgroup.kill")
	}

	// a leaf that never empties: an error after killWait, not a hang
	old := killWait
	killWait = 50 * time.Millisecond
	defer func() { killWait = old }()
	_ = os.WriteFile(events, []byte("populated 1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "cgroup.procs"), []byte(strconv.Itoa(os.Getpid())+"\n1\n"), 0o644) // never signalled
	if err := m.Kill("sbx-f"); err == nil || !strings.Contains(err.Error(), "still populated") {
		t.Fatalf("Kill of a leaf that stays populated: %v", err)
	}
}

// Sweep clears the stale leaves under a prefix — killing what's left in
// them — and nothing else.
func TestSweep(t *testing.T) {
	m, base := fakeBase(t)
	cmd, done := sleeper(t)
	for _, d := range []string{"init", "comp-sbx-a", "comp-sbx-b", "comp-term-x", "comp-apps~x-1234", "comp-sbxnot"} {
		_ = os.Mkdir(filepath.Join(base, d), 0o755)
	}
	_ = os.WriteFile(filepath.Join(base, "comp-sbx-stray-file"), nil, 0o644) // not a leaf
	a := filepath.Join(base, "comp-sbx-a")
	_ = os.WriteFile(filepath.Join(a, "cgroup.procs"), []byte(strconv.Itoa(cmd.Process.Pid)+"\n"), 0o644)
	_ = os.WriteFile(filepath.Join(a, "cgroup.events"), []byte("populated 1\n"), 0o644)
	go func() {
		err := <-done
		_ = os.WriteFile(filepath.Join(a, "cgroup.events"), []byte("populated 0\n"), 0o644)
		done <- err
	}()

	swept, err := m.Sweep("sbx-")
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(swept)
	if !slices.Equal(swept, []string{"sbx-a", "sbx-b"}) {
		t.Errorf("swept %v", swept)
	}
	if err := <-done; !killedBySignal(err) {
		t.Errorf("the stale leaf's process ended with %v, want SIGKILL", err)
	}
	var left []string
	ents, _ := os.ReadDir(base)
	for _, e := range ents {
		left = append(left, e.Name())
	}
	if want := []string{"comp-apps~x-1234", "comp-sbx-stray-file", "comp-sbxnot", "comp-term-x", "init"}; !slices.Equal(left, want) {
		t.Errorf("left %v, want %v", left, want)
	}

	for _, bad := range []string{"", "a/b"} {
		if _, err := m.Sweep(bad); err == nil {
			t.Errorf("Sweep(%q) accepted", bad)
		}
	}
	if s, err := (&Manager{}).Sweep("sbx-"); s != nil || err != nil {
		t.Errorf("disabled Sweep = %v, %v", s, err)
	}
}

// The tile sandboxes' parent: its own caps and controllers, its leaves
// inside it, and a Sweep that never reaches a backend's leaf beside it —
// comp-sbx-foo is the leaf of a backend tile at path "sbx-foo".
func TestParent(t *testing.T) {
	m, base := fakeBase(t)
	backend := filepath.Join(base, "comp-sbx-foo")
	_ = os.Mkdir(backend, 0o755)
	_ = os.WriteFile(filepath.Join(backend, "cgroup.kill"), nil, 0o644)
	dir := filepath.Join(base, "comp-tilesbx-1a2b3c4d")
	_ = os.MkdirAll(filepath.Join(dir, "comp-sbx-left"), 0o755) // a previous xbind's

	// a parent is sized by memory.max and pids.max alone
	p, err := m.Parent("tilesbx-1a2b3c4d", Limits{MemMax: 48 << 30, PidsMax: 32768, MemHigh: 1 << 30, CPUMax: cpuPeriod, CPUWeight: 50})
	if err != nil || !p.Enabled() {
		t.Fatalf("Parent = %v, %v", p, err)
	}
	for f, want := range map[string]string{
		"memory.max": "51539607552", "pids.max": "32768", "cgroup.subtree_control": "+cpu +memory +pids",
	} {
		if got := read(t, filepath.Join(dir, f)); got != want {
			t.Errorf("%s = %q, want %q", f, got, want)
		}
	}
	for _, f := range []string{"memory.high", "cpu.max", "cpu.weight", "cgroup.procs"} {
		if _, err := os.Stat(filepath.Join(dir, f)); !os.IsNotExist(err) {
			t.Errorf("the parent got a %s", f)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "comp-sbx-left")); err != nil {
		t.Fatal("Parent dropped a leftover leaf: the caller sweeps those")
	}

	// its leaves live in it, never beside it
	leaf, err := p.AddWith("sbx-apps~x-1234-build", 4242, Limits{MemMax: 1152 << 20, PidsMax: 4096})
	if err != nil || leaf != "sbx-apps~x-1234-build" {
		t.Fatalf("AddWith = %q, %v", leaf, err)
	}
	in := filepath.Join(dir, "comp-sbx-apps~x-1234-build")
	if got := read(t, filepath.Join(in, "cgroup.procs")); got != "4242" {
		t.Errorf("the leaf's cgroup.procs = %q", got)
	}
	if _, err := os.Stat(filepath.Join(base, "comp-sbx-apps~x-1234-build")); !os.IsNotExist(err) {
		t.Error("a parent's leaf landed beside the parent")
	}
	_ = os.WriteFile(filepath.Join(in, "cgroup.kill"), nil, 0o644) // the kernel's kill, not a SIGKILL to pid 4242
	_ = os.WriteFile(filepath.Join(in, "memory.current"), []byte("1048576\n"), 0o644)
	if u, ok := p.Usage("sbx-apps~x-1234-build"); !ok || u.MemCurrent != 1<<20 || u.MemMax != 1152<<20 {
		t.Errorf("Usage = %+v, %v", u, ok)
	}
	if _, ok := m.Usage("sbx-apps~x-1234-build"); ok {
		t.Error("the base found the parent's leaf as its own")
	}

	swept, err := p.Sweep("sbx-")
	slices.Sort(swept)
	if err != nil || !slices.Equal(swept, []string{"sbx-apps~x-1234-build", "sbx-left"}) {
		t.Fatalf("the parent's Sweep = %v, %v", swept, err)
	}
	if got := read(t, filepath.Join(backend, "cgroup.kill")); got != "" {
		t.Error("the parent's Sweep killed a backend's leaf beside it")
	}
	if _, err := os.Stat(backend); err != nil {
		t.Error("the parent's Sweep removed a backend's leaf beside it")
	}
	if _, err := os.Stat(dir); err != nil {
		t.Error("the parent's Sweep removed the parent")
	}

	// a policy change: the parent's caps, a zero lifting one
	if err := p.SetLimits(Limits{MemMax: 8 << 30}); err != nil {
		t.Fatal(err)
	}
	if mem, pids := read(t, filepath.Join(dir, "memory.max")), read(t, filepath.Join(dir, "pids.max")); mem != "8589934592" || pids != "max" {
		t.Errorf("after SetLimits: memory.max %q, pids.max %q", mem, pids)
	}
	if err := m.SetLimits(Limits{MemMax: 1 << 30}); err != nil {
		t.Error(err)
	}
	if got := read(t, filepath.Join(dir, "memory.max")); got != "8589934592" {
		t.Error("the base's SetLimits wrote the parent's limits")
	}

	// cgroups off: a disabled child, whose every call is a no-op
	off, err := (&Manager{}).Parent("tilesbx-1a2b3c4d", Limits{MemMax: 1 << 30})
	if err != nil || off.Enabled() {
		t.Fatalf("disabled Parent = %v, %v", off, err)
	}
	if f, leaf, err := off.Prepare("sbx-a", Limits{MemMax: 1 << 30}); f != nil || leaf != "" || err != nil {
		t.Errorf("disabled child's Prepare = %v, %q, %v", f, leaf, err)
	}
	if err := off.SetLimits(Limits{MemMax: 1 << 30}); err != nil {
		t.Error(err)
	}
	for _, bad := range []string{"", "..", "a/b"} {
		if _, err := m.Parent(bad, Limits{}); err == nil {
			t.Errorf("Parent(%q) accepted", bad)
		}
	}
}

// Prepare makes a leaf and joins nothing: the fd is the leaf's dir, for
// clone3 to start a child straight into it.
func TestPrepare(t *testing.T) {
	m, base := fakeBase(t)
	p, err := m.Parent("tilesbx-t", Limits{})
	if err != nil {
		t.Fatal(err)
	}
	f, leaf, err := p.Prepare("sbx-a", Limits{MemMax: 1152 << 20, PidsMax: 4096, CPUWeight: 100, CPUMax: 2 * cpuPeriod})
	if err != nil || leaf != "sbx-a" || f == nil {
		t.Fatalf("Prepare = %v, %q, %v", f, leaf, err)
	}
	dir := filepath.Join(base, "comp-tilesbx-t", "comp-sbx-a")
	var fst, dst syscall.Stat_t
	if err := syscall.Fstat(int(f.Fd()), &fst); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Stat(dir, &dst); err != nil || fst.Ino != dst.Ino || fst.Mode&syscall.S_IFMT != syscall.S_IFDIR {
		t.Fatalf("the fd isn't the leaf's dir: %v", err)
	}
	if fl, err := unix.FcntlInt(f.Fd(), unix.F_GETFD, 0); err != nil || fl&unix.FD_CLOEXEC == 0 {
		t.Errorf("the leaf's fd isn't close-on-exec: %d %v", fl, err)
	}
	_ = f.Close()
	for file, want := range map[string]string{
		"memory.max": "1207959552", "memory.high": "max", "pids.max": "4096", "cpu.max": "200000 100000",
	} {
		if got := read(t, filepath.Join(dir, file)); got != want {
			t.Errorf("%s = %q, want %q", file, got, want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "cgroup.procs")); !os.IsNotExist(err) {
		t.Error("Prepare joined something")
	}

	// the stale-leaf rule: a populated leaf refuses, an empty one is replaced
	_ = os.WriteFile(filepath.Join(dir, "cgroup.events"), []byte("populated 1\n"), 0o644)
	if f, _, err := p.Prepare("sbx-a", Limits{}); err == nil || f != nil || !strings.Contains(err.Error(), "still in use") {
		t.Fatalf("Prepare over a populated leaf: %v, %v", f, err)
	}
	_ = os.WriteFile(filepath.Join(dir, "cgroup.events"), []byte("populated 0\n"), 0o644)
	f, _, err = p.Prepare("sbx-a", Limits{PidsMax: 64})
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	if _, err := os.Stat(filepath.Join(dir, "cpu.max")); !os.IsNotExist(err) {
		t.Error("the previous run's cpu.max survived")
	}
	for _, bad := range []string{"", ".", "../comp-x", "a/b"} {
		if f, _, err := p.Prepare(bad, Limits{}); err == nil || f != nil {
			t.Errorf("Prepare(%q) accepted", bad)
		}
	}

	// OOMKills reads memory.events' oom_kill
	_ = os.WriteFile(filepath.Join(dir, "memory.events"), []byte("low 0\nhigh 12\nmax 7\noom 2\noom_kill 3\noom_group_kill 0\n"), 0o644)
	if n := p.OOMKills("sbx-a"); n != 3 {
		t.Errorf("OOMKills = %d, want 3", n)
	}
	if p.OOMKills("sbx-none") != 0 || p.OOMKills("../x") != 0 || (&Manager{}).OOMKills("sbx-a") != 0 {
		t.Error("OOMKills of a missing leaf, a bad name or with cgroups off")
	}
	// OOMs its oom
	if n := p.OOMs("sbx-a"); n != 2 || p.OOMs("../x") != 0 || (&Manager{}).OOMs("sbx-a") != 0 {
		t.Errorf("OOMs = %d, want 2, and 0 of a bad name or with cgroups off", n)
	}
}

// TestSplitLeafRemoved: a tile sandbox's leaf has agent/ and sessions/
// inside (sandbox.SessionLeaf), and cgroupfs refuses to remove a cgroup with
// children — a stale one Prepare replaces, Remove and Sweep all take the
// children first.
func TestSplitLeafRemoved(t *testing.T) {
	m, base := fakeBase(t)
	strict := rmdir
	rmdir = func(p string) error { // as cgroupfs: a cgroup with a child is busy
		ents, _ := os.ReadDir(p)
		for _, e := range ents {
			if e.IsDir() {
				return syscall.EBUSY
			}
		}
		return strict(p)
	}
	m.rmdir = rmdir
	split := func(name string) string {
		t.Helper()
		dir, _, err := m.Prepare(name, Limits{MemMax: 384 << 20})
		if err != nil {
			t.Fatal(err)
		}
		dir.Close()
		leaf := filepath.Join(base, "comp-"+name)
		for _, c := range []string{"agent", "sessions"} {
			if err := os.Mkdir(filepath.Join(leaf, c), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		return leaf
	}
	gone := func(what, leaf string) {
		t.Helper()
		if _, err := os.Stat(leaf); !os.IsNotExist(err) {
			t.Errorf("%s: %s is still there (%v)", what, leaf, err)
		}
	}
	leaf := split("sbx-a")
	m.Remove("sbx-a")
	gone("Remove", leaf)

	leaf = split("sbx-b")
	if _, err := m.Sweep("sbx-"); err != nil {
		t.Fatal(err)
	}
	gone("Sweep", leaf)

	leaf = split("sbx-c")
	if _, _, err := m.Prepare("sbx-c", Limits{MemMax: 384 << 20}); err != nil {
		t.Fatalf("a start over a stale split leaf: %v", err)
	}
	if _, err := os.Stat(filepath.Join(leaf, "agent")); !os.IsNotExist(err) {
		t.Error("the stale leaf's agent/ survived its replacement")
	}
}

// TestBothLeafLayouts: a leaf of either layout — the flat one an xbind
// before the split left (its processes in the leaf itself) or a split one
// (agent/ and sessions/, sandbox.SessionLeaf) — is listed, counted and
// swept the same: ProcsTree finds every process, OOMKills reads the leaf's
// subtree count, Sweep and Remove clear it.
func TestBothLeafLayouts(t *testing.T) {
	m, base := fakeBase(t)
	strict := rmdir
	rmdir = func(p string) error { // as cgroupfs: a cgroup with a child is busy
		ents, _ := os.ReadDir(p)
		for _, e := range ents {
			if e.IsDir() {
				return syscall.EBUSY
			}
		}
		return strict(p)
	}
	m.rmdir = rmdir
	write := func(p, s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// no process is really there: pids past pid_max, nothing populated
	flat := filepath.Join(base, "comp-sbx-old")
	write(filepath.Join(flat, "cgroup.procs"), "2147483001\n2147483002\n")
	write(filepath.Join(flat, "memory.events"), "oom 1\noom_kill 1\n")
	split := filepath.Join(base, "comp-sbx-new")
	write(filepath.Join(split, "agent", "cgroup.procs"), "2147483003\n")
	write(filepath.Join(split, "sessions", "cgroup.procs"), "2147483004\n")
	write(filepath.Join(split, "memory.events"), "oom 2\noom_kill 2\n")
	for _, c := range []struct {
		name string
		pids []int
		oom  int64
	}{{"sbx-old", []int{2147483001, 2147483002}, 1}, {"sbx-new", []int{2147483003, 2147483004}, 2}} {
		if pids, ok := m.ProcsTree(c.name); !ok || !slices.Equal(pids, c.pids) {
			t.Errorf("%s: ProcsTree %v %v, want %v", c.name, pids, ok, c.pids)
		}
		if n := m.OOMKills(c.name); n != c.oom {
			t.Errorf("%s: OOMKills %d, want %d", c.name, n, c.oom)
		}
	}
	swept, err := m.Sweep("sbx-")
	if err != nil || len(swept) != 2 {
		t.Fatalf("Sweep: %v %v", swept, err)
	}
	for _, d := range []string{flat, split} {
		if _, err := os.Stat(d); !os.IsNotExist(err) {
			t.Errorf("%s survived the sweep", d)
		}
	}
}

// What counts against a cgroup's own limit is what only a swap could take from
// it: files it has read, and the kernel's own caches of them, are anybody's who
// needs room.
func TestReadHeld(t *testing.T) {
	dir := t.TempDir()
	if n, ok := ReadHeld(dir); ok || n != 0 {
		t.Errorf("without memory accounting: %d %v", n, ok)
	}
	write := func(f, s string) {
		if err := os.WriteFile(filepath.Join(dir, f), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("memory.current", "1000\n")
	if n, ok := ReadHeld(dir); !ok || n != 1000 {
		t.Errorf("without memory.stat: %d %v", n, ok)
	}
	write("memory.stat", "anon 500\nfile 380\nshmem 80\ninactive_file 200\nactive_file 100\nslab_reclaimable 50\nslab_unreclaimable 20\n")
	if n, ok := ReadHeld(dir); !ok || n != 650 {
		t.Errorf("holds %d %v, want 650", n, ok)
	}
}

// What a leaf's processes hold is their own memory, their tmpfs and the
// kernel's for them, never the files they read; and not what memory.current
// says, which has more in it on a server with many processors.
func TestHeld(t *testing.T) {
	m := &Manager{base: t.TempDir(), enabled: true}
	dir := m.leaf("a")
	if n, ok := m.Held("a"); ok || n != 0 {
		t.Errorf("no leaf: %d, %v", n, ok)
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, s string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("memory.current", "9000000\n")
	write("memory.stat", `anon 1785856
file 7000000
kernel 540672
kernel_stack 131072
pagetables 155648
percpu 13192
sock 100
shmem 5000
inactive_file 6995000
slab_reclaimable 86384
slab_unreclaimable 150024
slab 236408
`)
	if n, ok := m.Held("a"); !ok || n != 1785856+5000+100+540672-86384 {
		t.Errorf("holds %d, %v", n, ok)
	}
	// before Linux 5.18 there is no sum of the kernel's
	write("memory.stat", `anon 1000
file 500
kernel_stack 20
percpu 3
sock 0
shmem 0
slab_reclaimable 400
slab_unreclaimable 7
`)
	if n, ok := m.Held("a"); !ok || n != 1000+20+3+7 {
		t.Errorf("on an older kernel it holds %d, %v", n, ok)
	}
	if n, ok := (&Manager{}).Held("a"); ok || n != 0 {
		t.Errorf("without cgroups: %d, %v", n, ok)
	}
	if n, ok := m.Held("no/such/../name"); ok || n != 0 {
		t.Errorf("a name that is none: %d, %v", n, ok)
	}
}
