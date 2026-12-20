// Package tileprocs is a tile's process manager's data (D387): every
// sandbox the registry (internal/sbx) has for one tile, with its cgroup
// usage and limits, and the processes in its cgroup leaf — or, for a
// sandbox without a leaf, the descendants of its first process — and the
// one dangerous verb, ending one of them (kill.go).
//
// What xbind can read of a sandbox's process, found by experiment on
// 2026-12-20 (Linux 7.2.15): a namespace sandbox maps its root to xbind's
// own uid (range mode maps 1–65536 to the user's sub-uids beside it), so a
// backend, a restricted user's terminal and an agent session run, as root
// inside, under xbind's uid on the host, and xbind reads all of /proc of
// them — io and the fd listing included (test/limits TestTileProcsEndAChild
// probes a restricted terminal's child). A process under any other uid in
// the sandbox (a service's user, apt's) runs under a sub-uid, of which xbind
// reads (reproduced with unshare --map-auto --map-root-user and setpriv to
// an inner uid 1000, host 100999):
//
//   - /proc/<pid>/stat, status and cmdline: readable (world-readable);
//     NSpid in status gives the pid as each pid namespace sees it, VmRSS
//     the resident memory (stat's field 24 is a per-CPU approximation
//     since 6.2: it read 0 for a running fuse-overlayfs);
//   - /proc/<pid>/io: denied (mode 0400, the process's uid; stats.go
//     undercounts I/O for the same reason);
//   - listing /proc/<pid>/fd: denied (mode 0500, the process's uid);
//   - the size stat() reports for the directory /proc/<pid>/fd: the number
//     of open descriptors, on Linux 6.2 and later — readable where the
//     listing is not. Earlier kernels report 0, so xbind trusts the size
//     only once its own /proc/self/fd reports more than 0, and lists the
//     directory otherwise;
//   - pidfd_open and pidfd_send_signal: allowed (xbind owns the user
//     namespace, so it holds CAP_KILL in it).
//
// What xbind cannot read is null on the wire: never a guess, never a helper
// run inside the sandbox, never an exec. Proc is the seam: a fake /proc tree
// in the unit tests, the host's everywhere else. Reading /proc and the
// cgroup files is no walk of the workspace (workspaces-on-ceph): /proc is
// the kernel's.
package tileprocs

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// ClockTicks is USER_HZ, the unit of /proc's times: 100 on every Linux
// xbind runs on (stats.go assumes the same).
const ClockTicks = 100

// Proc reads a /proc tree.
type Proc struct {
	// Root is the tree: "/proc" when empty.
	Root string
	// FDSize, when set, is the size stat() reports for <pid>/fd (a test's
	// planted numbers); nil stats the directory.
	FDSize func(pid int) (int64, error)
	// SizeCounts, with FDSize, says the size is a count (a test's kernel).
	SizeCounts bool

	once   sync.Once
	counts bool
}

// HostProc is the host's /proc.
func HostProc() *Proc { return &Proc{} }

func (p *Proc) root() string {
	if p.Root == "" {
		return "/proc"
	}
	return p.Root
}

func (p *Proc) path(pid int, name string) string {
	return filepath.Join(p.root(), strconv.Itoa(pid), name)
}

// Stat is what /proc/<pid>/stat says of one process.
type Stat struct {
	Name    string // comm
	State   string // R, S, D, Z, T, …
	PPid    int    // the host's
	CPU     int64  // utime + stime, clock ticks
	Threads int
	Start   int64 // field 22: clock ticks after boot
}

// ReadStat reads /proc/<pid>/stat. The name sits between the first '(' and
// the last ')': a name may hold both, and spaces.
func (p *Proc) ReadStat(pid int) (Stat, error) {
	b, err := os.ReadFile(p.path(pid, "stat"))
	if err != nil {
		return Stat{}, err
	}
	s := string(b)
	open, close := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
	if open < 0 || close < open {
		return Stat{}, errBadStat
	}
	f := strings.Fields(s[close+1:]) // f[0] is field 3 (state)
	if len(f) < 22 {
		return Stat{}, errBadStat
	}
	n := func(i int) int64 { v, _ := strconv.ParseInt(f[i-3], 10, 64); return v }
	return Stat{Name: s[open+1 : close], State: f[0], PPid: int(n(4)), CPU: n(14) + n(15),
		Threads: int(n(20)), Start: n(22)}, nil
}

type statError string

func (e statError) Error() string { return string(e) }

const errBadStat = statError("tileprocs: a stat line xbind can't read")

// Status is what /proc/<pid>/status says of one process: its pid in each
// pid namespace, the host's first (NSpid; [pid] on a kernel without the
// line), and its resident memory in bytes (VmRSS: exact, where stat's
// field 24 is an approximation the kernel keeps per CPU since 6.2, 0 for a
// zombie).
type Status struct {
	NSpid []int
	RSS   int64
}

// ReadStatus reads /proc/<pid>/status; false when it can't be read.
func (p *Proc) ReadStatus(pid int) (Status, bool) {
	b, err := os.ReadFile(p.path(pid, "status"))
	if err != nil {
		return Status{}, false
	}
	var st Status
	for _, ln := range strings.Split(string(b), "\n") {
		if rest, ok := strings.CutPrefix(ln, "NSpid:"); ok {
			for _, f := range strings.Fields(rest) {
				if v, err := strconv.Atoi(f); err == nil {
					st.NSpid = append(st.NSpid, v)
				}
			}
		} else if rest, ok := strings.CutPrefix(ln, "VmRSS:"); ok {
			if f := strings.Fields(rest); len(f) > 0 {
				kb, _ := strconv.ParseInt(f[0], 10, 64)
				st.RSS = kb << 10
			}
		}
	}
	if len(st.NSpid) == 0 {
		st.NSpid = []int{pid}
	}
	return st, true
}

// maxCmd bounds a command line on the wire.
const maxCmd = 4096

// Cmdline is the process's command line, its arguments joined by spaces,
// at most maxCmd bytes ("" for a zombie or a kernel thread).
func (p *Proc) Cmdline(pid int) (string, bool) {
	b, err := os.ReadFile(p.path(pid, "cmdline"))
	if err != nil {
		return "", false
	}
	s := strings.TrimRight(strings.ReplaceAll(string(b), "\x00", " "), " ")
	if len(s) > maxCmd {
		s = s[:maxCmd] + "…"
	}
	return s, true
}

// FDs is how many descriptors pid holds open: the size stat() reports for
// its fd directory where the kernel counts there (6.2+), else the listing
// where xbind may list it; false where neither says.
func (p *Proc) FDs(pid int) (int, bool) {
	if p.sizeCounts() {
		if n, err := p.fdSize(pid); err == nil {
			return int(n), true
		}
		return 0, false
	}
	ents, err := os.ReadDir(p.path(pid, "fd")) // walk-ok: the kernel's /proc, not the workspace
	if err != nil {
		return 0, false
	}
	return len(ents), true
}

func (p *Proc) fdSize(pid int) (int64, error) {
	if p.FDSize != nil {
		return p.FDSize(pid)
	}
	fi, err := os.Stat(p.path(pid, "fd"))
	if err != nil {
		return 0, err
	}
	return fi.Size(), nil
}

// sizeCounts: the kernel counts descriptors in the fd directory's size —
// xbind's own holds some, so a size of 0 there is an older kernel.
func (p *Proc) sizeCounts() bool {
	if p.FDSize != nil {
		return p.SizeCounts
	}
	p.once.Do(func() {
		fi, err := os.Stat(filepath.Join(p.root(), "self", "fd"))
		p.counts = err == nil && fi.Size() > 0
	})
	return p.counts
}

// Uptime is the seconds since boot (/proc/uptime), 0 when unread.
func (p *Proc) Uptime() float64 {
	b, err := os.ReadFile(filepath.Join(p.root(), "uptime"))
	if err != nil {
		return 0
	}
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(f[0], 64)
	return v
}

// Children is the host's process table as parent → children: one pass
// over /proc, as stats.go's fallback reads it. Only a sandbox without a
// cgroup leaf asks for it.
func (p *Proc) Children() map[int][]int {
	ents, err := os.ReadDir(p.root()) // walk-ok: the kernel's /proc, not the workspace
	if err != nil {
		return nil
	}
	out := map[int][]int{}
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		if st, err := p.ReadStat(pid); err == nil {
			out[st.PPid] = append(out[st.PPid], pid)
		}
	}
	return out
}

// Descendants is root and its transitive children, breadth first.
func Descendants(children map[int][]int, root int) []int {
	out := []int{root}
	seen := map[int]bool{root: true}
	for i := 0; i < len(out); i++ {
		for _, c := range children[out[i]] {
			if !seen[c] {
				seen[c] = true
				out = append(out, c)
			}
		}
	}
	return out
}
