package main

// The scratch directory: TMPDIR and GOTMPDIR of everything the check runs.
// A full run at 192 threads holds a few GiB and some 10^5 inodes there at
// its peak (go build trees, test binaries, the tests' temp trees), so where
// it goes is chosen, not inherited: $XBIN_SCRATCH when set, else the RAM
// filesystem with the most room for this run among $TMPDIR's, /dev/shm,
// $XDG_RUNTIME_DIR and /tmp. A disk that fills mid-run is said once, as
// "scratch full", rather than as every package's [build failed].

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/sys/unix"
)

// What a full parallel run needs free (measured: hack/check's doc in
// docs/maintenance.md has the numbers).
const (
	needBytes  = 8 << 30
	needInodes = 400_000
)

type scratchRoot struct {
	dir                string
	freeBytes, freeIno uint64
	ram                bool
}

func statRoot(dir string) (scratchRoot, bool) {
	if dir == "" || unix.Access(dir, unix.W_OK) != nil {
		return scratchRoot{}, false
	}
	b, i, ram, ok := statfs(dir)
	return scratchRoot{dir: dir, freeBytes: b, freeIno: i, ram: ram}, ok
}

// room is how many full runs fit, by the scarcer of bytes and inodes.
func (r scratchRoot) room() float64 {
	b := float64(r.freeBytes) / needBytes
	i := float64(r.freeIno) / needInodes
	if r.freeIno == 0 { // a filesystem without inode accounting
		i = b
	}
	return min(b, i)
}

// pickScratch returns the scratch directory (created), its root, and why it
// is there; last is the root the previous run picked.
func pickScratch(last string) (dir, root, why string, err error) {
	sub := fmt.Sprintf("xbin-check-%d", os.Getuid())
	if d := os.Getenv("XBIN_SCRATCH"); d != "" {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return "", "", "", err
		}
		return d, "", "XBIN_SCRATCH", nil
	}
	good := func(r scratchRoot) bool { return r.ram && r.room() >= 1 }
	var best scratchRoot
	seen := map[string]bool{}
	for _, d := range append([]string{last}, os.Getenv("TMPDIR"), "/dev/shm", os.Getenv("XDG_RUNTIME_DIR"), "/tmp") {
		if d == "" || seen[d] {
			continue
		}
		seen[d] = true
		r, ok := statRoot(d)
		if !ok {
			continue
		}
		if d == last && r.room() >= 1 {
			best = r // the last run's, while it has room: TMPDIR is in the test cache's key
			break
		}
		// a RAM filesystem with room for a run wins; among equals, the roomiest
		if best.dir == "" || good(r) && !good(best) || good(r) == good(best) && r.room() > best.room() {
			best = r
		}
	}
	if best.dir == "" {
		best.dir = os.TempDir()
	}
	dir = filepath.Join(best.dir, sub)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", "", "", err
	}
	why = fmt.Sprintf("%.0f GiB, %dk inodes free", float64(best.freeBytes)/(1<<30), best.freeIno/1000)
	if best.room() < 1 {
		why += fmt.Sprintf(" — less than a full run needs (%d GiB, %dk inodes; XBIN_SCRATCH=dir picks another)", needBytes>>30, needInodes/1000)
	}
	return dir, best.dir, why, nil
}

// scratchWatch notices a full disk in any output.
type scratchWatch struct {
	dir  string
	mu   sync.Mutex
	full string // the first such line
}

// see notes the first line of s that says a disk is full. ENOSPC from a
// fork/exec or an unshare is no disk: a namespace count at its limit
// (user.max_user_namespaces 0, in a sandbox that forbids nesting), which
// the tests that need a namespace skip on.
func (w *scratchWatch) see(s string) {
	if s == "" {
		return
	}
	l := strings.ToLower(s)
	if !strings.Contains(l, "no space left on device") && !strings.Contains(l, "disk quota exceeded") {
		return
	}
	for _, line := range strings.Split(s, "\n") {
		ll := strings.ToLower(line)
		if !strings.Contains(ll, "no space left on device") && !strings.Contains(ll, "disk quota exceeded") ||
			strings.Contains(ll, "fork/exec") || strings.Contains(ll, "unshare") {
			continue
		}
		w.mu.Lock()
		if w.full == "" {
			w.full = strings.TrimSpace(line)
		}
		w.mu.Unlock()
		return
	}
}

func (w *scratchWatch) report() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.full == "" {
		return ""
	}
	r, _ := statRoot(w.dir)
	return fmt.Sprintf("scratch full: %s (now %.1f GiB, %dk inodes free; first: %s) — failures after it may be that, not the code; XBIN_SCRATCH=dir picks another",
		w.dir, float64(r.freeBytes)/(1<<30), r.freeIno/1000, w.full)
}
