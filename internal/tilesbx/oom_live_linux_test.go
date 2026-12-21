//go:build linux && integration

package tilesbx

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/sandbox/vm/proto"
)

// leafDir is the cgroupfs directory of the cgroup pid runs in.
func leafDir(pid int) string {
	b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cgroup", pid))
	return filepath.Join("/sys/fs/cgroup", strings.TrimSpace(strings.TrimPrefix(string(b), "0::")))
}

// leafReport says what a sandbox's leaf holds — every process in it and
// below, with its name, oom_score_adj, oom_score and RSS, and the memory
// files the OOM killer acts on — so a failure names the candidates.
func leafReport(dir string) string {
	var sb strings.Builder
	var walk func(d string)
	walk = func(d string) {
		rel, _ := filepath.Rel(filepath.Dir(dir), d)
		fmt.Fprintf(&sb, "%s:", rel)
		for _, f := range []string{"memory.max", "memory.current", "memory.peak", "memory.oom.group"} {
			if b, err := os.ReadFile(filepath.Join(d, f)); err == nil {
				fmt.Fprintf(&sb, " %s=%s", strings.TrimPrefix(f, "memory."), strings.TrimSpace(string(b)))
			}
		}
		for _, f := range []string{"memory.events", "memory.events.local"} {
			if b, err := os.ReadFile(filepath.Join(d, f)); err == nil {
				fmt.Fprintf(&sb, " [%s: %s]", f, strings.Join(strings.Fields(string(b)), " "))
			}
		}
		if b, err := os.ReadFile(filepath.Join(d, "memory.stat")); err == nil {
			for _, l := range strings.Split(string(b), "\n") {
				if f := strings.Fields(l); len(f) == 2 && (f[0] == "anon" || f[0] == "file" || f[0] == "shmem" || f[0] == "kernel" || f[0] == "anon_thp") {
					fmt.Fprintf(&sb, " %s=%s", f[0], f[1])
				}
			}
		}
		sb.WriteString("\n")
		b, _ := os.ReadFile(filepath.Join(d, "cgroup.procs"))
		var pids []int
		for _, f := range strings.Fields(string(b)) {
			if p, err := strconv.Atoi(f); err == nil {
				pids = append(pids, p)
			}
		}
		sort.Ints(pids)
		for _, p := range pids {
			comm, _ := os.ReadFile(fmt.Sprintf("/proc/%d/comm", p))
			adj, _ := os.ReadFile(fmt.Sprintf("/proc/%d/oom_score_adj", p))
			score, _ := os.ReadFile(fmt.Sprintf("/proc/%d/oom_score", p))
			rss := ""
			if st, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", p)); err == nil {
				for _, l := range strings.Split(string(st), "\n") {
					if v, ok := strings.CutPrefix(l, "VmRSS:"); ok {
						rss = strings.Join(strings.Fields(v), " ")
					}
				}
			}
			fmt.Fprintf(&sb, "  pid %d %s oom_score_adj=%s oom_score=%s rss=%s\n", p,
				strings.TrimSpace(string(comm)), strings.TrimSpace(string(adj)), strings.TrimSpace(string(score)), rss)
		}
		ents, _ := os.ReadDir(d)
		for _, e := range ents {
			if e.IsDir() {
				walk(filepath.Join(d, e.Name()))
			}
		}
	}
	walk(dir)
	return sb.String()
}

// sandboxLeaf is the cgroupfs directory of the sandbox r's leaf: its agent's
// cgroup, or that cgroup's parent where the agent has a child of its own
// (the sessions' leaf beside it).
func sandboxLeaf(r *run) string {
	dir := leafDir(r.proc.Pid())
	if filepath.Base(dir) == "agent" {
		return filepath.Dir(dir)
	}
	return dir
}

// rssKiB is a process's VmRSS.
func rssKiB(pid int) int {
	st, _ := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	for _, l := range strings.Split(string(st), "\n") {
		if v, ok := strings.CutPrefix(l, "VmRSS:"); ok {
			n, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(v), " kB"))
			return n
		}
	}
	return 0
}

// testOOMLeftover is the order that once took a sandbox down at memory.max
// (the "a session past memory.max" subtest's failure), forced. The kernel
// releases a killed session's memory some time after its exit has been
// reported — its huge pages tens of milliseconds later — and while it is
// still charged the sandbox sits at its cap with no session left to kill:
// whatever the agent allocates then (reaping the session, reporting it)
// meets the OOM killer, whose only candidates are the agent and
// fuse-overlayfs. Here the session's memory outlives it for good (a SysV
// segment in the sandbox's own IPC namespace, never removed), and the
// agent's ordinary work — reading what xbind sends it — needs memory: 16
// file writes, each a frame of 1 MiB the agent reads in whole before it
// writes a byte (well within the agent's reserve, agentReserveMiB; far past
// the few MiB the dead session's private memory gave back).
func testOOMLeftover(t *testing.T, le *liveEnv) {
	le.t = t
	if le.m.cg == nil {
		t.Skip("no delegated cgroup (see live_linux_test.go's header)")
	}
	le.create(map[string]any{"name": "sb-held", "mode": "namespace", "memMiB": 256, "mounts": []any{probeMount}})
	le.start("sb-held")
	defer func() {
		if r := le.runOf("sb-held"); r != nil {
			_ = le.m.Stop(le.k, "sb-held", "")
		}
	}()
	r := le.runOf("sb-held")
	leaf := sandboxLeaf(r)
	before := leafReport(leaf)
	out, ex := le.probe("sb-held", "shm", "1024")
	if ex.Signal != int(syscall.SIGKILL) {
		t.Fatalf("the session filling the sandbox ended %+v: %q\nbefore it:\n%s\nafter it:\n%s\nthe sandbox's log:\n%s",
			ex, out, before, leafReport(leaf), le.logOf("sb-held"))
	}
	held := leafReport(leaf)
	agent, base := r.proc.Pid(), rssKiB(r.proc.Pid())
	frame := make([]byte, 4+(1<<20)-1) // a 1 MiB frame, its last byte never sent
	binary.BigEndian.PutUint32(frame, 1<<20)
	var conns []net.Conn
	defer func() {
		for _, c := range conns {
			c.Close()
		}
	}()
	for i := 0; i < 16; i++ {
		c, err := r.fac.Dial()
		if err != nil {
			break // the agent is gone: the wait below says so
		}
		conns = append(conns, c)
		hello, _ := json.Marshal(proto.Hello{Kind: "file", File: &proto.FileOp{Op: "write", Path: fmt.Sprintf("/held-%d", i)}})
		_, _ = c.Write(append(hello, '\n'))
		go func() { _, _ = c.Write(frame) }() // the agent's read is what lets it through
	}
	deadline := time.Now().Add(30 * time.Second)
	for rssKiB(agent) < base+14<<10 {
		select {
		case <-r.done:
			in, _ := le.m.infoOf(le.k, "sb-held")
			t.Fatalf("the sandbox ended under its agent's own work: %s\nheld by the session's leftover:\n%s\nthe sandbox's log:\n%s",
				in.StateDetail, held, le.logOf("sb-held"))
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("the agent never read the writes (rss %d KiB, from %d)\n%s", rssKiB(agent), base, leafReport(leaf))
		}
		time.Sleep(10 * time.Millisecond)
	}
	for _, c := range conns {
		c.Close()
	}
	conns = nil
	if in, _ := le.m.infoOf(le.k, "sb-held"); in.State != StateRunning {
		t.Fatalf("the sandbox: %+v\n%s", in, leafReport(leaf))
	}
	le.stop("sb-held")
}
