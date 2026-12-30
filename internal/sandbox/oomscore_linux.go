package sandbox

// oomscore_linux.go — who is ended when a machine, or the cgroup that xbind
// and all its sandboxes are in, has no memory left. The kernel ends the
// process that holds the most, and of all that run in a workspace that is
// often xbind: every tile, terminal and agent then goes with it. So whatever
// runs in a sandbox gives itself a higher score first: a tile's backend is
// ended, which starts again, and xbind says so (runner/oom.go).
//
// The score is a share of the memory that ran out, added to what a process
// holds, so xbind is taken only where it holds that much more than the
// largest sandbox. All in a sandbox have the same, so where a cgroup of its
// own is full the choice in it is what it was. A person's instance of a tile
// has as much again above the others (Spec.FirstToGo): when hundreds of them
// grow at once, one of them goes, and not the tile that holds the most, which
// may be anybody's. Two that set scores
// themselves keep their order above it: a tile sandbox's commands (500,
// agentcore) before its agent, a browser's pages (300) before the browser.
//
// Raising a score needs no right; it lasts through an exec and for every
// child. What runs in the sandbox may put it back to xbind's, no lower.

import (
	"os"
	"strconv"
	"strings"
)

// oomScore is how much more than xbind's own the score of what runs in a
// sandbox is, in thousandths of the memory.
const oomScore = 250

// raiseOOMScore raises this process's score, a sandbox's init's, from the one
// it has from xbind. Without it the sandbox runs on as well.
func raiseOOMScore(s *Spec) {
	const p = "/proc/self/oom_score_adj"
	more := oomScore
	if s.FirstToGo {
		more *= 2
	}
	b, err := os.ReadFile(p)
	own, aerr := strconv.Atoi(strings.TrimSpace(string(b)))
	if err == nil && aerr == nil {
		err = os.WriteFile(p, []byte(strconv.Itoa(min(own+more, 1000))), 0)
	}
	dbg(s.Debug, "oom score: %d and %d more (%v)", own, more, err)
}
