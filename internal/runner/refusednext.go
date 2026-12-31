package runner

// refusednext.go: which tiles' backends use what the next release refuses
// them: io_uring, and a user namespace of their own (docs/isolation.md,
// "Kernel interfaces closed to a backend"). It is read off /proc, every ten
// minutes while anything runs and when somebody asks, so what comes and goes
// in between isn't seen. It goes with that release: this file, boot's of the
// same name, and every line that says refusedNext or refused-next.

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/sbx"
)

const (
	useRing   = "io_uring"
	useUserNS = "user namespaces"

	// RefusedNextEvery is how old a look gets while nobody asks.
	RefusedNextEvery = 10 * time.Minute
)

// refusedNextFor is how long a look at one tile takes at most: a tile can open
// millions of descriptors, and make each slow to read. A var for the tests.
var refusedNextFor = time.Second

// refusedNextWait is how long anybody waits for a look. A program can make a
// read of its own maps wait for ever (for a page that a file system of its own
// doesn't bring, with the lock of its address space held). Then that was the
// last look, and what was seen before it stands. A var for the tests.
var refusedNextWait = 3 * time.Second

// refusedNext is what was seen since xbind started: the tiles and what they
// use, with the start of the backend that was last seen to, or zero once all
// that run have started since and none does.
type refusedNext struct {
	mu      sync.Mutex
	at      time.Time // when the last look began
	looking bool      // it isn't over yet
	seen    map[tileUse]time.Time
	look    func() // in place of lookRefusedNext, for the tests
}

type tileUse struct{ tile, what string }

// RefusedNext is which tiles use what of it. It looks first when the last look
// is older than age, and waits refusedNextWait at most.
func (r *Runner) RefusedNext(age time.Duration) map[string][]string {
	k, now := &r.refused, r.now()
	k.mu.Lock()
	due, look := now.Sub(k.at) >= age && !k.looking, k.look
	if due {
		k.at, k.looking = now, true // (whoever comes meanwhile doesn't wait)
	}
	k.mu.Unlock()
	if due {
		if look == nil {
			look = r.lookRefusedNext
		}
		over := make(chan struct{})
		go func() {
			look()
			k.mu.Lock()
			k.looking = false
			k.mu.Unlock()
			close(over)
		}()
		select {
		case <-over:
		case <-time.After(refusedNextWait):
		}
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	out := map[string][]string{}
	for u, started := range k.seen {
		if c, there := r.Reg.Component(u.tile); there && c.HasBackend() && !started.IsZero() {
			out[u.tile] = append(out[u.tile], u.what)
			slices.Sort(out[u.tile])
		}
	}
	return out
}

// lookRefusedNext looks at the backends that run. Not at those that keep what
// they have: a tile's that an admin gave more (cap:net-admin, cap:containers),
// and one in a VM. Nor at a sealed component's, which nobody here can change.
func (r *Runner) lookRefusedNext() {
	k := &r.refused
	var children map[int][]int
	first := map[string]time.Time{} // when the oldest of a tile's backends started: the list has it first
	until := map[string]time.Time{} // when the look at the tile ends at the latest
	for _, e := range r.Sandboxes.List(sbx.Filter{Kind: sbx.Backend}) {
		c, ok := r.Reg.Component(e.Tile)
		if !ok || e.PID <= 0 {
			continue
		}
		if _, ok := first[e.Tile]; !ok {
			first[e.Tile], until[e.Tile] = e.Started, time.Now().Add(refusedNextFor)
		}
		if e.Mode != sbx.Namespace || c.Sealed || r.NetCaps != nil && r.NetCaps(c) || r.ContainerCaps != nil && r.ContainerCaps(c) {
			continue
		}
		if children == nil {
			children = procChildren()
		}
		libuv := c.Manifest.Runtime == "node" || c.Manifest.Runtime == "python"
		for what, pid := range refusedNextOf("/proc", procDescendants(children, e.PID), libuv, until[e.Tile]) {
			k.saw(tileUse{e.Tile, what}, e.Started, pid)
		}
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	for u, started := range k.seen {
		if first[u.tile].After(started) {
			k.seen[u] = time.Time{}
		}
	}
}

// saw notes a use by a backend that started then, and says it in the log the
// first time.
func (k *refusedNext) saw(u tileUse, started time.Time, pid int) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, said := k.seen[u]; !said {
		slog.Warn("a tile's backend uses what the next release refuses it", "component", u.tile, "uses", u.what, "pid", pid, "see", "/docs/changes/2026-12-30-kernel-interfaces.md")
	}
	if k.seen == nil {
		k.seen = map[tileUse]time.Time{}
	}
	k.seen[u] = started
}

// refusedNextOf is what a backend uses of it, and a process of its that does.
// pids are its processes, the first one first; libuv: the tile's runtime can
// have libuv in it.
func refusedNextOf(proc string, pids []int, libuv bool, until time.Time) map[string]int {
	uses, own := map[string]int{}, ""
	for i, pid := range pids {
		dir := filepath.Join(proc, strconv.Itoa(pid))
		ns, _ := os.Readlink(filepath.Join(dir, "ns/user"))
		if i == 0 {
			own = ns
		} else if ns != own && ns != "" && own != "" {
			uses[useUserNS] = pid
		}
		if uses[useRing] == 0 && hasRing(dir, libuv, until) {
			uses[useRing] = pid
		}
	}
	return uses
}

// hasRing reports whether the process in dir has a ring of io_uring open that
// isn't one of libuv's.
func hasRing(dir string, libuv bool, until time.Time) bool {
	d, err := os.Open(filepath.Join(dir, "fd"))
	if err != nil {
		return false // it has ended
	}
	defer d.Close()
	for fds, err := d.Readdirnames(100); err == nil; fds, err = d.Readdirnames(100) {
		for _, fd := range fds {
			if time.Now().After(until) {
				return false
			}
			if to, _ := os.Readlink(filepath.Join(dir, "fd", fd)); to == "anon_inode:[io_uring]" && !libuvs(dir, fd, libuv) {
				return true
			}
		}
	}
	return false
}

var (
	ringMask = regexp.MustCompile(`SqMask:\s+0x([0-9a-f]+)`)
	libuvMap = regexp.MustCompile(`(?m)/(node|nodejs|libuv\.so.*|uvloop/.*)( \(deleted\))?$`)
)

// libuvs reports whether the ring at descriptor fd of the process in dir is
// one that libuv made for itself, of 256 entries or 64. Node, Python's uvloop
// and whatever else has libuv in it ask for such a ring at every start and go
// on when they get none, so there is nothing to tell anybody. A kernel before
// 5.16 doesn't say how large a ring is, nor does a later one while it is busy:
// where libuv is, it is libuv's then.
func libuvs(dir, fd string, libuv bool) bool {
	m := ringMask.FindSubmatch(head(filepath.Join(dir, "fdinfo", fd), 1<<10))
	if m != nil && string(m[1]) != "ff" && string(m[1]) != "3f" {
		return false
	}
	if libuv {
		return true
	}
	maps := head(filepath.Join(dir, "maps"), 1<<20)
	return len(maps) == 0 || libuvMap.Match(maps) // (none: it is ending, and nobody can say)
}

// head is how a file of /proc begins: a tile can make one long.
func head(path string, most int64) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, most))
	return b
}
