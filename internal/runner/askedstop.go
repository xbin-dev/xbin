package runner

// askedstop.go — a backend stopped because a workspace admin asked, from a
// tile's Runtime view (D387): POST /tiles/runtime/backend's stop, and the
// kill route's answer to a backend's first process. And the one line each
// such act leaves in the backend's log.

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/xbin-dev/xbin/internal/util"
)

// StopAsked stops deployment dep of tile's backend (its global instance;
// a person's partition stops with StopPartition) the way an idle stop
// does: the state forgets its current generation before the generation
// ends (stopState), so the crash watch sees a stop and the breaker counts
// nothing, a pending start retry is dropped, and the state is left dirty —
// the next request starts the backend again. stopState marks the stop in
// the tile's history (D386). false when none was running.
func (r *Runner) StopAsked(tile, dep string) bool {
	s := r.existingStateOf(tile, dep)
	if s == nil {
		return false
	}
	s.mu.Lock()
	running := s.cur != nil
	if running {
		s.dirty = true // next request restarts lazily, as after an idle stop
	}
	s.mu.Unlock()
	r.stopState(s)
	return running
}

// NoteLog appends one line to the backend log of deployment dep of tile,
// or of a person's partition of it (pkey: the partition key its registry
// id names): main's log, .xbin/log/<CompKey>.log, is made when the tile
// never ran a backend; any other log is written only where it exists.
func (r *Runner) NoteLog(tile, dep, pkey, line string) {
	if r.Root == "" {
		return
	}
	rel, create := deploymentLog(tile, dep), dep == util.MainDeployment && pkey == ""
	if pkey != "" {
		rel = partitionLog(tile, dep, pkey)
	}
	p := filepath.Join(r.Root, filepath.FromSlash(rel))
	flags := os.O_APPEND | os.O_WRONLY
	if create {
		if os.MkdirAll(filepath.Dir(p), 0o755) != nil {
			return
		}
		flags |= os.O_CREATE
	}
	f, err := os.OpenFile(p, flags, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "--- %s %s ---\n", line, r.now().UTC().Format(time.RFC3339))
}
