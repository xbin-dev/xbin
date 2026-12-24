package runner

// partwarm.go — a person's partition started a moment before they ask for
// it (D415): their shell just loaded, or they were just given what the tile
// is. What it buys is the wait — volumes mounted, a sandbox and a process
// started, on a first start a store made — and what it may cost is bounded:
//
//   - it is a background start like a cron job's or a mail's (they share
//     maxBackgroundStarts), and unlike them it takes no one's place: it
//     evicts nobody, and starts only while less than half of what the caps
//     allow runs (StartWarm in admitPartition). A morning on which three
//     hundred people load their shells starts as many as fit in that half,
//     two at a time; the rest start when they are used, as ever;
//   - it is no use of the partition: one nobody comes to stops after the
//     tile's idle time (the workspace agent's: three minutes).

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
)

// warmStarts is how many warm starts run at once, workspace-wide: fewer
// than the background starts may, so a delivery never waits for them all.
const warmStarts = 2

// warming is the warm starts asked for and not done yet.
type warming struct {
	mu  sync.Mutex
	set map[string]bool // stateKey and partition → asked for
	sem chan struct{}
}

// WarmPartition starts partition part ("user:<id>") of c's primary in the
// background if nothing of it runs and there is room to spare. It returns
// at once, and says nothing of a start that didn't happen: the person's
// first request starts it, with every check and every answer that has.
func (r *Runner) WarmPartition(c *registry.Component, part string) {
	dep := r.primary(c.Path)
	if s := r.partStateFor(c.Path, dep, part); s != nil {
		s.mu.Lock()
		busy := s.live() || s.lastErr != nil // running, starting, or failed: the person's own request says how
		s.mu.Unlock()
		if busy {
			return
		}
	}
	w, k := &r.warm, partIndexKey(c.Path, dep, part)
	w.mu.Lock()
	defer w.mu.Unlock()
	perTile, _ := r.partitionCaps(c.Path)
	if w.set[k] || len(w.set) >= max(1, perTile/2) {
		return
	}
	if w.set == nil {
		w.set, w.sem = map[string]bool{}, make(chan struct{}, warmStarts)
	}
	w.set[k] = true
	go func() {
		w.sem <- struct{}{}
		defer func() {
			<-w.sem
			w.mu.Lock()
			delete(w.set, k)
			w.mu.Unlock()
		}()
		if !r.roomToWarm(c.Path) { // before the gate, which mounts the person's volumes
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if _, err := r.EnsurePartition(ctx, c, dep, part, StartWarm); err != nil {
			slog.Debug("a person's instance was not started ahead", "component", c.Path, "err", err)
		}
	}()
}

// roomToWarm: less than half of tile's running cap and of the workspace's
// is taken.
func (r *Runner) roomToWarm(tile string) bool {
	perTile, workspace := r.partitionCaps(tile)
	a := &r.parts.adm
	a.mu.Lock()
	defer a.mu.Unlock()
	tileN, wsN, _ := r.partitionLoad(tile, "", r.now(), StartWarm, perTile, a.reserved)
	return warmFits(tileN, wsN, perTile, workspace)
}

func warmFits(tileN, wsN, perTile, workspace int) bool {
	return tileN < max(1, perTile/2) && wsN < max(1, workspace/2)
}
