package boot

// kerneluse.go — which tiles' backends use a kernel interface that the next
// release refuses them (internal/kerneluse): the store is there before the
// first backend starts, the routes and the alert are the broker's.

import (
	"errors"
	"path/filepath"

	"github.com/xbin-dev/xbin/internal/kerneluse"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

func (st *State) bootKernelUse() {
	st.Run.KernelUse = kerneluse.Open(filepath.Join(st.WS, "data", "kernel-use.json"))
}

// kernelUnwatched says why no backend is watched here; nil: they are.
func (st *State) kernelUnwatched() error {
	if !st.Run.Isolate {
		return errors.New("tiles run without sandboxes here (--isolate is off)")
	}
	return sandbox.SurfaceWatchable()
}
