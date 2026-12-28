//go:build linux && integration

// The room of a leaf on the real cgroupfs, with real processes and no swap
// (D440). Needs a delegated cgroup that holds nothing but the test binary:
//
//	go test -c -tags=integration -o /dev/shm/runner.test ./internal/runner/
//	systemd-run --user --scope -p Delegate=yes --quiet -- /dev/shm/runner.test -test.v -test.run LeafRoomOnCgroupfs
//
// `make integration` runs the runner suite in one. Skips elsewhere.
package runner

import (
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/cgroup"
	"github.com/xbin-dev/xbin/internal/sbx"
)

const (
	// depHelperHold names the MiB a helper backend takes once it is in its
	// leaf, before it listens, and again at each SIGUSR1.
	depHelperHold = "RUNNER_DEPLOYMENTS_HOLD"
	// depHelperWith names how many more processes the backend starts first,
	// each taking as much; in such a process it is "child".
	depHelperWith = "RUNNER_DEPLOYMENTS_WITH"
)

// depHelperKept keeps the children's inputs open for as long as the helper
// lives: a file nobody refers to is closed by a collection, and a child whose
// input ends goes, with what it holds.
var depHelperKept []io.Closer

func init() {
	depHelperStart = func() {
		n, _ := strconv.Atoi(os.Getenv(depHelperHold))
		if n == 0 {
			return
		}
		for { // a backend joins its leaf after it starts: memory taken before is charged elsewhere
			b, _ := os.ReadFile("/proc/self/cgroup")
			if strings.Contains(string(b), "/"+cgroup.DirName("")) {
				break
			}
			time.Sleep(time.Millisecond)
		}
		take := func() {
			if _, err := syscall.Mmap(-1, 0, n<<20, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_ANON|syscall.MAP_PRIVATE|syscall.MAP_POPULATE); err != nil {
				os.Exit(4)
			}
		}
		if os.Getenv(depHelperWith) == "child" {
			take()
			_, _ = os.NewFile(3, "taken").Write([]byte("x"))
			_, _ = io.Copy(io.Discard, os.Stdin) // until its parent is gone
			os.Exit(0)
		}
		with, _ := strconv.Atoi(os.Getenv(depHelperWith))
		for range with {
			child := exec.Command("/proc/self/exe", os.Args[1:]...)
			child.Env = append(os.Environ(), depHelperWith+"=child")
			taken, w, err := os.Pipe()
			child.ExtraFiles = []*os.File{w}
			in, perr := child.StdinPipe()
			if err != nil || perr != nil || child.Start() != nil {
				os.Exit(4)
			}
			depHelperKept = append(depHelperKept, in)
			if _, err := taken.Read(make([]byte, 1)); err != nil {
				os.Exit(4)
			}
		}
		more := make(chan os.Signal, 1)
		signal.Notify(more, syscall.SIGUSR1)
		take()
		go func() {
			for range more {
				take()
			}
		}()
	}
}

// delegatedCgroup is a cgroup manager over the test binary's own scope with
// swap off, or a skip.
func delegatedCgroup(t *testing.T) (*cgroup.Manager, string) {
	t.Helper()
	b, _ := os.ReadFile("/proc/self/cgroup")
	_, rel, _ := strings.Cut(strings.TrimSpace(string(b)), "::")
	base := filepath.Join("/sys/fs/cgroup", rel)
	procs, _ := os.ReadFile(filepath.Join(base, "cgroup.procs"))
	if rel == "" || !slices.Equal(strings.Fields(string(procs)), []string{strconv.Itoa(os.Getpid())}) {
		t.Skip("no cgroup of its own (run the test binary under systemd-run --user --scope -p Delegate=yes)")
	}
	cg := cgroup.New()
	if !cg.Enabled() {
		t.Skip("no delegated cgroup (run the test binary under systemd-run --user --scope -p Delegate=yes)")
	}
	if err := os.WriteFile(filepath.Join(base, "memory.swap.max"), []byte("0"), 0o644); err != nil && !os.IsNotExist(err) {
		t.Skip("swap can't be turned off here: ", err)
	}
	return cg, base
}

// covers D440 — a tile that uses more than half of its memory limit is saved,
// on a host without swap: the kernel kills neither version, the leaf holds
// more than one version's limit while both live, everybody is told the
// tile's own; the old one's drain is cut, and the leaf is back at that. The
// version left is then held to it: past it the kernel kills it, told once
// with the tile's number.
func TestLeafRoomOnCgroupfs(t *testing.T) {
	cg, base := delegatedCgroup(t)
	const limit, each = 256, 160 // MiB
	h := newHostWorld(t, time.Minute)
	t.Setenv(depHelperHold, strconv.Itoa(each))
	h.r.Cgroup, h.r.Sandboxes = cg, sbx.New()
	h.r.LimitsFor = func(tile, dep string) cgroup.Limits { return cgroup.Limits{MemMax: limit << 20, PidsMax: 512} }
	var told oomTape
	h.r.OnOOM = told.on
	t.Cleanup(func() { // what a failed test left alive goes before StopAll waits for its drain
		for _, p := range procsIn(cg, ckX) {
			_ = syscall.Kill(p, syscall.SIGKILL)
		}
	})
	leafFile := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(base, cgroup.DirName(ckX), name))
		return strings.TrimSpace(string(b))
	}
	mibs := func(n int64) string { return strconv.FormatInt(n<<20, 10) }

	if got := h.ensure(); got != "g1" {
		t.Fatalf("ensure: %s", got)
	}
	g1 := curOf(t, h.r, "apps/x", "main")
	if got := leafFile("memory.max"); got != mibs(limit) {
		t.Fatalf("alone: memory.max %s", got)
	}
	above := func() string { b, _ := os.ReadFile(filepath.Join(base, "memory.max")); return string(b) }
	before := above()

	h.r.Changed(h.c)
	waitUntil(t, "g2 beside g1, or a kill", func() bool { return statusOf(h.r, "apps/x") == "healthy g2" || cg.OOMKills(ckX) > 0 })
	if n := cg.OOMKills(ckX); n > 0 || !alive(g1) {
		t.Fatalf("the kernel killed %d of the two versions (g1 alive: %v): memory.max %s, peak %s", n, alive(g1), leafFile("memory.max"), leafFile("memory.peak"))
	}
	g2 := curOf(t, h.r, "apps/x", "main")
	if got := leafFile("memory.max"); got != mibs(2*limit) {
		t.Errorf("both: memory.max %s, want %s", got, mibs(2*limit))
	}
	if u, _ := cg.Usage(ckX); u.MemCurrent <= limit<<20 {
		t.Errorf("both hold %d MiB: this test means to need more than %d", u.MemCurrent>>20, limit)
	}
	if u := h.r.Inspect()[0].Cgroup; u == nil || u.MemMax != limit<<20 {
		t.Errorf("both: the runtime row says %+v, want the tile's %d MiB", u, limit)
	}
	es := h.r.Sandboxes.List(sbx.Filter{Tile: "apps/x"})
	if len(es) != 2 {
		t.Errorf("both: %d generations listed", len(es))
	}
	for _, e := range es {
		if c, ok := h.r.LeafCaps(e); !ok || c.MemMax != limit<<20 || c.PidsMax != 512 {
			t.Errorf("both: %s's caps %+v, want the tile's %d MiB", e.ID, c, limit)
		}
	}

	_ = g1.cmd.Process.Kill() // the drain, cut
	waitUntil(t, "the tile's own limit again", func() bool { return leafFile("memory.max") == mibs(limit) })
	if !alive(g2) || cg.OOMKills(ckX) != 0 {
		t.Fatalf("g2 alive: %v, %d kills after the limit came back", alive(g2), cg.OOMKills(ckX))
	}
	if got := above(); got != before {
		t.Errorf("the cgroup above the leaf went from %q to %q", before, got)
	}

	_ = g2.cmd.Process.Signal(syscall.SIGUSR1) // more than the tile may have
	waitUntil(t, "g2 killed at the limit", func() bool { return !alive(g2) })
	if evs := told.take(); len(evs) != 1 || evs[0] != (OOMEvent{Tile: "apps/x", Deployment: "main", Gen: 2, Kills: 1, LimitMiB: limit}) {
		t.Errorf("told of %+v, want g2's one kill at %d MiB", evs, limit)
	}
}

// covers D440 — a new version that takes more than the tile's limit before it
// serves anybody is refused beside the old one, which goes on: without that
// the room for two would let it take over, and the kernel would end it, with
// nobody behind it, as soon as the old one was gone. What it takes counts over
// all its processes. A raise above what it took starts it.
func TestLeafRoomRefusesAGiant(t *testing.T) {
	t.Run("one process", func(t *testing.T) { refusesAGiant(t, "300", "0") })
	t.Run("three processes", func(t *testing.T) { refusesAGiant(t, "100", "2") })
}

func refusesAGiant(t *testing.T, each, with string) {
	cg, _ := delegatedCgroup(t)
	var limit atomic.Int64
	limit.Store(256 << 20)
	h := newHostWorld(t, 0)
	t.Setenv(depHelperHold, "60")
	h.r.Cgroup = cg
	h.r.LimitsFor = func(tile, dep string) cgroup.Limits { return cgroup.Limits{MemMax: limit.Load(), PidsMax: 512} }
	var told oomTape
	h.r.OnOOM = told.on
	if got := h.ensure(); got != "g1" {
		t.Fatalf("ensure: %s", got)
	}
	g1 := curOf(t, h.r, "apps/x", "main")
	t.Setenv(depHelperHold, each)
	t.Setenv(depHelperWith, with)
	h.r.Changed(h.c)
	failed := func() string { e, _ := h.r.Status()["apps/x"].(map[string]any)["error"].(string); return e }
	waitUntil(t, "g2's start decided", func() bool { return failed() != "" || curOf(t, h.r, "apps/x", "main") != g1 })
	if e := failed(); !strings.Contains(e, "the tile's memory limit is 256 MiB") {
		t.Errorf("g2's start: %q", e)
	}
	if !alive(g1) || curOf(t, h.r, "apps/x", "main") != g1 || cg.OOMKills(ckX) != 0 {
		t.Errorf("the old version alive %v, serving %v, %d kills", alive(g1), curOf(t, h.r, "apps/x", "main") == g1, cg.OOMKills(ckX))
	}
	waitUntil(t, "the leaf back at one version's", func() bool { u, _ := cg.Usage(ckX); return u.MemMax == limit.Load() })
	if evs := told.take(); len(evs) != 1 || evs[0].HeldMiB < 300 || evs[0].HeldMiB > 512 || evs[0].Kills != 0 || evs[0].LimitMiB != 256 {
		t.Errorf("the approvers hear of %+v, want one version that holds 300 MiB and more", evs)
	}
	limit.Store(1 << 30)
	h.r.ApplyLimits("apps/x", false)
	waitUntil(t, "the raise starts it", func() bool { return statusOf(h.r, "apps/x") == "healthy g3" })
}

func procsIn(cg *cgroup.Manager, leaf string) []int { pids, _ := cg.Procs(leaf); return pids }
