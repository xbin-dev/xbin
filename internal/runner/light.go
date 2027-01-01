package runner

// light.go: what an ordinary backend starts with so that it holds little
// memory while it does little. There is one for each tile, and for a tile
// that keeps people apart one for each person.
//
//   - No huge pages it didn't ask for (sandbox.Spec.NoHugePages).
//   - On a server with more processors than backendProcs, a Go backend is
//     told to run on that many. Go keeps some memory for each processor it
//     may use, used or not: with 192 a small backend holds 7 MB, with 16
//     less than 2.
//
//   - A Go backend is told to collect before it holds 80 % of what its tile
//     may use (GOMEMLIMIT). Go knows no limit by itself: it lets the heap
//     double before it collects, and with half of the limit in use the kernel
//     ended the program for garbage. What is above is for what Go doesn't
//     count: the program's file, its children, memory it maps itself. It is a
//     target, not a cap, and the SDK moves it where more is needed and gives
//     memory back when the program is idle (sdk/memory.go).
//
// The second takes no CPU limit away. A backend has none (cgroup.Limits: a
// share of the processors, no cap), and one that a unit or a container puts
// over all of xbind is not to be seen from inside a sandbox, where no
// cgroupfs is mounted: Go takes every processor of the server there. So 16 is
// never more than what it took before, and a program that wants another
// number says so itself: runtime.GOMAXPROCS.
//
// Not for backends that are large by nature: a VM (its guest counts its own
// processors), a container host, a tile with a GPU.

import (
	"cmp"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/util"
)

// memTarget is the share of its memory limit that a Go backend's collector
// keeps it below, in per cent.
const memTarget = 80

// backendProcs is how many processors a Go backend starts with at most.
const backendProcs = 16

// hostProcs is how many processors xbind, and so a backend, may run on; the
// tests stand another in.
var hostProcs = runtime.NumCPU

// light makes spec, a generation's of view c, an ordinary small backend's,
// unless it is one of the large kinds (gpu: it was given one).
func (r *Runner) light(c *registry.Component, spec *sandbox.Spec, gpu bool) {
	if gpu || spec.Containers || r.wantsVM(c) {
		return
	}
	spec.NoHugePages = true
	if c.Manifest.Runtime != "go" {
		return
	}
	tell := func(name, value string) { // unless it is set
		if !slices.ContainsFunc(spec.Env, func(e string) bool { return strings.HasPrefix(e, name+"=") }) {
			spec.Env = append(spec.Env[:len(spec.Env):len(spec.Env)], name+"="+value) // a copy: never into the caller's spare capacity
		}
	}
	if hostProcs() > backendProcs {
		tell("GOMAXPROCS", strconv.Itoa(backendProcs))
	}
	if cg := r.cgroups(); cg != nil { // without cgroups nothing holds it to a limit
		if most := r.leafLimits(cg, c.Path, cmp.Or(c.Deployment, util.MainDeployment)).MemMax; most > 0 {
			tell("GOMEMLIMIT", strconv.FormatInt(most/100*memTarget, 10))
		}
	}
}
