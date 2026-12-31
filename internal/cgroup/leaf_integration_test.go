//go:build linux && integration

// The leaves on the real cgroupfs. Needs a delegated cgroup that holds
// nothing but the test binary (xbind's own situation), so build it first:
//
//	go test -c -tags=integration -o /tmp/cg.test ./internal/cgroup/
//	systemd-run --user --scope -p Delegate=yes /tmp/cg.test -test.v -test.run OnCgroupfs
//
// The test binary doubles as the helpers the tests start into a leaf
// (TestMain). Skips elsewhere.
package cgroup

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// helperEnv names the helper a re-exec of the test binary runs.
const helperEnv = "XBIN_CGROUP_TEST_HELPER"

// TestMain doubles as the helpers: "fork" forks at once and prints where
// the fork and it ran (/proc/self/cgroup, each); "hog" takes memory until
// something kills it; "hog-wait" reads a line first (a backend joins its
// leaf after it starts: AddLimited); "holder" takes 50 MB once it has read a
// line and reads as much from a file, says so, and stays until its input ends.
func TestMain(m *testing.M) {
	if os.Getenv(helperEnv) == "hog-wait" {
		_, _ = fmt.Scanln()
		os.Setenv(helperEnv, "hog")
	}
	switch os.Getenv(helperEnv) {
	case "fork":
		child, err := exec.Command("cat", "/proc/self/cgroup").Output()
		if err != nil {
			fmt.Fprintln(os.Stderr, "fork:", err)
			os.Exit(2)
		}
		self, _ := os.ReadFile("/proc/self/cgroup")
		fmt.Printf("%s%s", child, self)
		os.Exit(0)
	case "holder":
		lines := bufio.NewReader(os.Stdin) // (fmt.Scanln stops at the first letter it didn't expect, and the next one at the second)
		_, _ = lines.ReadString('\n')
		held := make([]byte, 50<<20)
		for i := 0; i < len(held); i += 4096 {
			held[i] = 1
		}
		if _, err := os.ReadFile(os.Args[1]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		runtime.GC() // what it read the file into
		debug.FreeOSMemory()
		fmt.Println("holding")
		_, _ = lines.ReadString('\n')
		os.Exit(int(held[0]) - 1)
	case "hog":
		var held [][]byte
		for range 64 { // 1 GiB, every page touched
			b := make([]byte, 16<<20)
			for i := 0; i < len(b); i += 4096 {
				b[i] = 1
			}
			held = append(held, b)
		}
		fmt.Println("held", len(held))
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestLeavesOnCgroupfs(t *testing.T) {
	m := New()
	if !m.Enabled() {
		t.Skip("no delegated cgroup (run the test binary under systemd-run --user --scope -p Delegate=yes)")
	}
	prefix := fmt.Sprintf("sbx-test%d-", os.Getpid())
	t.Cleanup(func() { _, _ = m.Sweep(prefix) })

	// a small tree that forks only once it is in the leaf
	start := func() (*exec.Cmd, func()) {
		cmd := exec.Command("sh", "-c", "read x; sleep 60 & sleep 60 & wait")
		in, _ := cmd.StdinPipe()
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
		return cmd, func() { _, _ = in.Write([]byte("go\n")) }
	}
	cmd, fork := start()
	name := prefix + "a"
	leaf, err := m.AddWith(name, cmd.Process.Pid, Limits{MemMax: 256 << 20, PidsMax: 64, CPUWeight: 100, CPUMax: 50000})
	if err != nil || leaf != name {
		t.Fatalf("AddWith = %q, %v", leaf, err)
	}
	fork()
	dir := m.leaf(name)
	for f, want := range map[string]string{
		"memory.max": "268435456", "memory.high": "max", "pids.max": "64", "cpu.max": "50000 100000",
	} {
		b, _ := os.ReadFile(filepath.Join(dir, f))
		if got := strings.TrimSpace(string(b)); got != want {
			t.Errorf("%s = %q, want %q", f, got, want)
		}
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		pids, _ := m.Procs(name)
		if len(pids) == 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the tree never showed up in the leaf: %v", pids)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !m.Populated(name) {
		t.Fatal("Populated = false with three processes in the leaf")
	}
	if _, err := m.AddWith(name, os.Getpid(), Limits{}); err == nil {
		t.Fatal("AddWith joined a populated leaf")
	}

	// Kill empties it even while the shell is an unreaped zombie of ours
	if err := m.Kill(name); err != nil {
		t.Fatal(err)
	}
	if m.Populated(name) {
		t.Fatal("populated after Kill")
	}
	if err := cmd.Wait(); err == nil || !strings.Contains(err.Error(), "killed") {
		t.Errorf("the shell ended with %v", err)
	}
	m.Remove(name)
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("Remove left the leaf: %v", err)
	}

	// Sweep kills and removes a stale, populated leaf
	cmd2, fork2 := start()
	if _, err := m.AddWith(prefix+"b", cmd2.Process.Pid, Limits{PidsMax: 16}); err != nil {
		t.Fatal(err)
	}
	fork2()
	swept, err := m.Sweep(prefix)
	if err != nil || len(swept) != 1 || swept[0] != prefix+"b" {
		t.Fatalf("Sweep = %v, %v", swept, err)
	}
	if _, err := os.Stat(m.leaf(prefix + "b")); !os.IsNotExist(err) {
		t.Fatal("Sweep left the leaf")
	}
	if err := cmd2.Wait(); err == nil {
		t.Error("the swept leaf's shell survived")
	}
}

// The tile sandboxes' parent on the real cgroupfs: a child started with
// UseCgroupFD into a prepared leaf is in it from its first instruction —
// a fork it makes at once lands there too — and the parent's memory.max
// binds a leaf whose own cap is far above it.
func TestParentOnCgroupfs(t *testing.T) {
	m := New()
	if !m.Enabled() {
		t.Skip("no delegated cgroup (run the test binary under systemd-run --user --scope -p Delegate=yes)")
	}
	name := fmt.Sprintf("tilesbx-test%d", os.Getpid())
	p, err := m.Parent(name, Limits{MemMax: 96 << 20, PidsMax: 128})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = p.Sweep("sbx-")
		m.Remove(name)
	})
	dir := m.leaf(name)
	for f, want := range map[string]string{"memory.max": "100663296", "pids.max": "128"} {
		if got := strings.TrimSpace(readStr(filepath.Join(dir, f))); got != want {
			t.Errorf("the parent's %s = %q, want %q", f, got, want)
		}
	}
	if sc := readStr(filepath.Join(dir, "cgroup.subtree_control")); !strings.Contains(sc, "memory") || !strings.Contains(sc, "pids") {
		t.Fatalf("the parent's subtree_control = %q", sc)
	}
	// no swap to hide in: the parent's cap is the memory its leaves have
	if err := writeExisting(filepath.Join(dir, "memory.swap.max"), "0"); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}

	start := func(helper, leaf string, l Limits) *exec.Cmd {
		t.Helper()
		f, got, err := p.Prepare(leaf, l)
		if err != nil || got != leaf || f == nil {
			t.Fatalf("Prepare = %v, %q, %v", f, got, err)
		}
		cmd := exec.Command(os.Args[0], "-test.run=^$")
		cmd.Env = append(os.Environ(), helperEnv+"="+helper)
		cmd.SysProcAttr = &syscall.SysProcAttr{UseCgroupFD: true, CgroupFD: int(f.Fd())}
		var out strings.Builder
		cmd.Stdout, cmd.Stderr = &out, &out
		err = cmd.Start()
		_ = f.Close()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill() })
		return cmd
	}

	// clone3 into the leaf: the helper and its first fork are both in it
	fork := start("fork", "sbx-fork", Limits{MemMax: 1 << 30, PidsMax: 64})
	if err := fork.Wait(); err != nil {
		t.Fatalf("the fork helper: %v: %s", err, fork.Stdout)
	}
	want := "0::" + strings.TrimPrefix(p.leaf("sbx-fork"), mount)
	lines := strings.Fields(fmt.Sprint(fork.Stdout))
	if len(lines) != 2 || lines[0] != want || lines[1] != want {
		t.Fatalf("the fork and the helper ran in %q, want both in %q", lines, want)
	}
	if !strings.HasPrefix(want, "0::"+strings.TrimPrefix(dir, mount)+"/") {
		t.Fatalf("the leaf %q isn't under the parent", want)
	}

	// the parent's 96 MiB binds a leaf capped at 1 GiB: the hog is killed,
	// counted in its leaf (oom_kill) with the limit hit in the parent (oom)
	hog := start("hog", "sbx-hog", Limits{MemMax: 1 << 30, MemHigh: -1})
	err = hog.Wait()
	var ee *exec.ExitError
	if !errors.As(err, &ee) || !ee.Sys().(syscall.WaitStatus).Signaled() || ee.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
		t.Fatalf("the hog under a 96 MiB parent ended with %v: %s", err, hog.Stdout)
	}
	if n := p.OOMKills("sbx-hog"); n < 1 {
		t.Errorf("the hog's leaf OOMKills = %d", n)
	}
	if n := m.OOMKills(name); n < 1 {
		t.Errorf("the parent's OOMKills = %d", n)
	}
	leafEvents, parentEvents := filepath.Join(p.leaf("sbx-hog"), "memory.events"), filepath.Join(dir, "memory.events")
	if own, parent := eventCount(leafEvents, "oom"), eventCount(parentEvents, "oom"); own != 0 || parent < 1 {
		t.Errorf("oom events: the leaf's own %d (want 0), the parent's %d (want ≥ 1)", own, parent)
	}
	p.Remove("sbx-hog")
	p.Remove("sbx-fork")
}

// covers D203 — a backend's nested leaf on the real cgroupfs: Resize raises
// memory.max (and the ⅞ memory.high) on a populated leaf at once, and cuts
// it high-first; a hog the leaf's 32 MiB cap stops is OOM-killed, and
// OOMKills reads the kill by the nested name before Remove — none after,
// the counter going with the leaf.
func TestBackendLeafOnCgroupfs(t *testing.T) {
	m := New()
	if !m.Enabled() {
		t.Skip("no delegated cgroup (run the test binary under systemd-run --user --scope -p Delegate=yes)")
	}
	key := fmt.Sprintf("apps~limits-test%d", os.Getpid())
	t.Cleanup(func() { m.Remove(DeploymentLeaf(key, "main")); m.Remove(DeploymentLeaf(key, "dev")) })
	read := func(leaf, file string) string {
		dir, _, _ := m.path(leaf)
		return strings.TrimSpace(readStr(filepath.Join(dir, file)))
	}

	// Resize on a populated leaf
	sleeper := exec.Command("sleep", "60")
	if err := sleeper.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sleeper.Process.Kill(); _ = sleeper.Wait() })
	live := DeploymentLeaf(key, "main")
	m.AddLimited(live, sleeper.Process.Pid, Limits{MemMax: 64 << 20, PidsMax: 64, NodeWeight: PrimaryWeight})
	if got := read(live, "memory.max"); got != "67108864" {
		t.Fatalf("the leaf's memory.max: %q", got)
	}
	if err := m.Resize(live, Limits{MemMax: 128 << 20}); err != nil {
		t.Fatal(err)
	}
	if mx, hi := read(live, "memory.max"), read(live, "memory.high"); mx != "134217728" || hi != "max" {
		t.Errorf("raised on a populated leaf: memory.max %s, memory.high %s", mx, hi)
	}
	if err := m.Resize(live, Limits{MemMax: 96 << 20}); err != nil {
		t.Fatal(err)
	}
	if mx, hi := read(live, "memory.max"), read(live, "memory.high"); mx != "100663296" || hi != "max" {
		t.Errorf("cut: memory.max %s, memory.high %s", mx, hi)
	}
	if read(live, "pids.max") != "64" {
		t.Error("Resize touched pids.max")
	}

	// a hog in a 32 MiB leaf
	hog := exec.Command(os.Args[0], "-test.run=^$")
	hog.Env = append(os.Environ(), helperEnv+"=hog-wait")
	in, _ := hog.StdinPipe()
	var out strings.Builder
	hog.Stdout, hog.Stderr = &out, &out
	if err := hog.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = hog.Process.Kill() })
	leaf := DeploymentLeaf(key, "dev")
	// no soft ceiling: memory.high's reclaim would throttle the hog for tens
	// of seconds before the cap's kill (a backend's leaf keeps its ⅞)
	m.AddLimited(leaf, hog.Process.Pid, Limits{MemMax: 32 << 20, MemHigh: -1, PidsMax: 64, NoSwap: true})
	if _, err := in.Write([]byte("go\n")); err != nil {
		t.Fatal(err)
	}
	err := hog.Wait()
	var ee *exec.ExitError
	if !errors.As(err, &ee) || !ee.Sys().(syscall.WaitStatus).Signaled() || ee.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
		t.Fatalf("the hog in a 32 MiB leaf ended with %v: %s", err, out.String())
	}
	if n := m.OOMKills(leaf); n < 1 {
		t.Errorf("OOMKills before Remove = %d (memory.events: %s)", n, read(leaf, "memory.events"))
	}
	m.Remove(leaf)
	if n := m.OOMKills(leaf); n != 0 {
		t.Errorf("OOMKills after Remove = %d: the counter outlived its leaf", n)
	}
}

// What a leaf's processes hold, of the real kernel: one with 50 MB of its own
// that read as much from a file holds the 50 and a little, not twice that.
func TestHeldOnCgroupfs(t *testing.T) {
	m := New()
	if !m.Enabled() {
		t.Skip("no delegated cgroup (run the test binary under systemd-run --user --scope -p Delegate=yes)")
	}
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, make([]byte, 50<<20), 0o644); err != nil {
		t.Fatal(err)
	}
	if f, err := os.OpenFile(file, os.O_RDWR, 0); err == nil { // written out and dropped, so that whoever reads it next is who it counts for
		_ = f.Sync()
		_ = unix.Fadvise(int(f.Fd()), 0, 0, unix.FADV_DONTNEED)
		f.Close()
	}
	cmd := exec.Command(os.Args[0], file)
	cmd.Env = append(os.Environ(), helperEnv+"=holder", "GOMAXPROCS=2") // (what a Go program has for itself goes by them: up to 29 MB with 192)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("sbx-held%d", os.Getpid())
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait(); m.Remove(name) })
	if _, err := m.AddWith(name, cmd.Process.Pid, Limits{MemMax: 512 << 20}); err != nil {
		t.Fatal(err)
	}
	_, _ = in.Write([]byte("go\n"))
	if l, _ := bufio.NewReader(out).ReadString('\n'); l != "holding\n" {
		t.Fatalf("the helper: %q", l)
	}
	n, ok := m.Held(name)
	if !ok || n < 50<<20 || n > 70<<20 {
		t.Errorf("it holds %d MB (%v), want 50 and a little", n>>20, ok)
	}
	_, _ = in.Write([]byte("end\n"))
}
