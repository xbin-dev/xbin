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
// The second takes no CPU limit away. A backend has none (cgroup.Limits: a
// share of the processors, no cap), and one that a unit or a container puts
// over all of xbind is not to be seen from inside a sandbox, where no
// cgroupfs is mounted: Go takes every processor of the server there. So 16 is
// never more than what it took before, and a program that wants another
// number says so itself: runtime.GOMAXPROCS.
//
// Backends that are large by nature start as they always did: a VM (its guest
// counts its own processors), a container host, a tile with a GPU.

import (
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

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
	const procs = "GOMAXPROCS="
	set := slices.ContainsFunc(spec.Env, func(e string) bool { return strings.HasPrefix(e, procs) })
	if c.Manifest.Runtime == "go" && hostProcs() > backendProcs && !set {
		spec.Env = append(spec.Env[:len(spec.Env):len(spec.Env)], procs+strconv.Itoa(backendProcs)) // a copy: never into the caller's spare capacity
	}
}
