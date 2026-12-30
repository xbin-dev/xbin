package boot

// gocache.go — the server's shared Go caches (runner/sharedcache.go): Go's
// library and SQLite's packages, compiled once for every tile. What there is
// of them is used from the first build on; what is missing is made in the
// background, the library a moment after the start.

import (
	"path/filepath"
	"time"

	"github.com/xbin-dev/xbin/internal/runner"
)

// goCacheDelay is how long after the start xbind begins to make them: the
// backends that start with it go first.
const goCacheDelay = 20 * time.Second

// stepGoCache tells the runner which bx builds run as their cache helper, and
// starts the making. Without isolation builds have one cache for all anyway.
func (st *State) stepGoCache() error {
	if !st.Cfg.Isolate || st.bxDir == "" {
		return nil
	}
	bx, err := filepath.Abs(filepath.Join(st.bxDir, "bx"))
	if err != nil {
		return nil
	}
	st.Run.SetSharedGo(runner.SharedGo{Bx: bx, MemFree: func() int64 { return hostMachine.available() }})
	st.Run.StartSharedGo(goCacheDelay)
	return nil
}
