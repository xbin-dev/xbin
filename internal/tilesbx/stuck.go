package tilesbx

// stuck.go — what a stop that ran past endWait leaves in xbind's log: the
// sandbox's processes and what each waits on, so "it is still stopping"
// explains itself. A run ends when its PID 1 exits; one that never does is
// a process SIGKILL can't end — waiting in the kernel (a FUSE request, a
// mount's teardown) — and its state and wait channel say which.

import (
	"bytes"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	stuckMax    = 64              // processes described, at most
	stuckBudget = 2 * time.Second // the description's own deadline
)

// reportStuck logs, once per stop that ran past endWait, what r's
// processes wait on — off the stop's goroutine, so the stop answers at
// once whatever /proc takes. A var for the tests.
var reportStuck = func(m *Manager, r *run) {
	pid := r.proc.Pid()
	tile, name, wait := r.k.Tile, r.def.Name, m.endWait
	go func() {
		slog.Warn("tile sandbox: still stopping", "tile", tile, "sandbox", name, "after", wait,
			"procs", describeProcs("/proc", pid, stuckMax, time.Now().Add(stuckBudget)))
	}()
}

// describeProcs describes pid and its descendants (by the ppid links under
// root, a /proc), at most max of them, pid first then by pid: "<pid>
// ppid <ppid> <comm> <state> <wait channel>" and, where root gives it to
// this uid, the top of the kernel stack — entries joined by "; ". Only the
// comm of a process, never its command line or environment (they can hold
// secrets). Best effort: what can't be read is left out; past deadline the
// walk stops and says so.
func describeProcs(root string, pid, max int, deadline time.Time) string {
	if pid <= 0 {
		return "(no process)"
	}
	pids, cut := treeUnder(root, pid, deadline)
	var parts []string
	more := 0
	for i, p := range pids {
		if i == max {
			more = len(pids) - max
			break
		}
		if time.Now().After(deadline) {
			cut = true
			more = len(pids) - i
			break
		}
		parts = append(parts, describeProc(root, p))
	}
	if more > 0 {
		parts = append(parts, fmt.Sprintf("+%d more", more))
	}
	if cut {
		parts = append(parts, "(the walk ran out of time)")
	}
	return strings.Join(parts, "; ")
}

// describeProc is one process: "<pid> ppid <ppid> <comm> <state>
// <wchan>[ stack <top frame>]"; "<pid> gone" when it can't be read.
func describeProc(root string, pid int) string {
	dir := filepath.Join(root, strconv.Itoa(pid))
	comm, state, ppid, ok := procStat(dir)
	if !ok {
		return strconv.Itoa(pid) + " gone"
	}
	wchan := "-"
	if b, err := os.ReadFile(filepath.Join(dir, "wchan")); err == nil && len(bytes.TrimSpace(b)) > 0 && string(bytes.TrimSpace(b)) != "0" {
		wchan = string(bytes.TrimSpace(b))
	}
	out := fmt.Sprintf("%d ppid %d %q %s %s", pid, ppid, comm, state, wchan)
	if top := stackTop(filepath.Join(dir, "stack")); top != "" {
		out += " stack " + top
	}
	return out
}

// procStat reads a /proc/<pid>/stat: its comm (between the parentheses, which
// it may hold itself), state and ppid.
func procStat(dir string) (comm, state string, ppid int, ok bool) {
	b, err := os.ReadFile(filepath.Join(dir, "stat"))
	if err != nil {
		return "", "", 0, false
	}
	lp, rp := bytes.IndexByte(b, '('), bytes.LastIndexByte(b, ')')
	if lp < 0 || rp < lp {
		return "", "", 0, false
	}
	f := strings.Fields(string(b[rp+1:]))
	if len(f) < 2 {
		return "", "", 0, false
	}
	ppid, _ = strconv.Atoi(f[1])
	return string(b[lp+1 : rp]), f[0], ppid, true
}

// stackTop is a /proc/<pid>/stack's first frame's function ("" when the
// file can't be read: it is root's on most kernels).
func stackTop(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	line, _, _ := strings.Cut(string(b), "\n")
	if i := strings.IndexByte(line, ']'); i >= 0 {
		line = line[i+1:]
	}
	fn, _, _ := strings.Cut(strings.TrimSpace(line), "+")
	return fn
}

// treeUnder is pid and its descendants under root (a /proc), pid first,
// the rest by pid; cut when deadline passed before the walk was done.
func treeUnder(root string, pid int, deadline time.Time) (pids []int, cut bool) {
	ents, err := os.ReadDir(root)
	if err != nil {
		return []int{pid}, false
	}
	children := map[int][]int{}
	for _, e := range ents {
		if time.Now().After(deadline) {
			cut = true
			break
		}
		p, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		if _, _, pp, ok := procStat(filepath.Join(root, e.Name())); ok {
			children[pp] = append(children[pp], p)
		}
	}
	seen := map[int]bool{pid: true}
	queue := []int{pid}
	var rest []int
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		for _, c := range children[p] {
			if !seen[c] {
				seen[c] = true
				rest = append(rest, c)
				queue = append(queue, c)
			}
		}
	}
	sort.Ints(rest)
	return append([]int{pid}, rest...), cut
}
