package boot

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/events"
)

// settleEvent is the hub event settle publishes behind everything else: once
// the rig's subscriber has it, it has every event published before it.
const settleEvent = "test-settled"

// settleN numbers settle's events.
var settleN atomic.Uint64

// activity is what settle reads of the daemon: whether anything is under
// way, and the counts that move with every step (watch.Watcher.Activity,
// turnhold.Tracker.Activity, runner.Runner.Activity).
type activity struct {
	watch, hold, run bool
	seq              [3]uint64
}

func (a activity) busy() bool { return a.watch || a.hold || a.run }

func (a activity) String() string {
	var b []string
	for _, x := range []struct {
		on   bool
		name string
	}{{a.watch, "the watcher (a change in its debounce, or a batch its loop has not done)"}, {a.hold, "the hold tracker (an event in its delay, a build now, a release)"}, {a.run, "the runner (a build, or a rebuild a change asked for)"}} {
		if x.on {
			b = append(b, x.name)
		}
	}
	return strings.Join(b, "; ")
}

func (x *holdE2E) activity() activity {
	var a activity
	a.watch, a.seq[0] = x.st.watcher.Activity()
	a.hold, a.seq[1] = x.st.turnHold.Activity()
	a.run, a.seq[2] = x.st.Run.Activity()
	return a
}

// settle returns once the daemon has done everything asked of it so far —
// every save made before the call taken in by the watcher (a barrier
// through the kernel's event queue, watch.Watcher.Sync), its debounce run
// out, its batch routed by the watch loop (held, driven or covered), the
// hold tracker's events published and releases driven, the runner's builds
// and the rebuilds a change asked for ended — and every event published by
// then is in the rig's list. Each part says whether it is under way and
// counts its steps: a pass whose counts did not move across the barrier,
// nothing under way at its end, saw a daemon with nothing to do. So after
// settle, a reload or a build that a broken hold would have made has
// happened and been seen: a count of none proves none. A daemon that never
// settles fails the test; there is no time after which it passes.
func (x *holdE2E) settle(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for {
		before := x.activity()
		ctx, cancel := context.WithDeadline(context.Background(), deadline)
		err := x.st.watcher.Sync(ctx)
		cancel()
		if err != nil {
			t.Fatalf("settle: the watcher's barrier: %v (busy: %s)", err, x.activity())
		}
		after := x.activity()
		if !after.busy() && after.seq == before.seq {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("settle: the daemon never settled (busy: %s)", after)
		}
		time.Sleep(5 * time.Millisecond) // a poll of the condition, not a wait for time
	}
	id := fmt.Sprintf("settle %d", settleN.Add(1))
	x.st.Hub.Publish(events.Event{Type: settleEvent, Text: id})
	x.waitFor(t, "the rig to have every event ("+id+")", func() bool {
		x.mu.Lock()
		defer x.mu.Unlock()
		for i := len(x.evs) - 1; i >= 0; i-- {
			if e := x.evs[i]; e.Type == settleEvent && e.Text == id {
				return true
			}
		}
		return x.lost
	})
	if x.lost {
		t.Fatal("settle: the hub dropped the rig's subscriber (it fell 64 events behind): its counts are not every event")
	}
}

// taken returns once the watcher has taken in every change made so far
// (watch.Watcher.Sync), whatever became of them after.
func (x *holdE2E) taken(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	if err := x.st.watcher.Sync(ctx); err != nil {
		t.Fatalf("the watcher's barrier: %v", err)
	}
}

// onDisk waits until the agent's save of tile's rel reads want, then
// settles: that save has had its chance to drive (or be held).
func (x *holdE2E) onDisk(t *testing.T, tile, rel, want string) {
	t.Helper()
	p := filepath.Join(x.ws, filepath.FromSlash(tile), filepath.FromSlash(rel))
	x.waitFor(t, tile+"/"+rel+" to read "+want, func() bool {
		b, err := os.ReadFile(p)
		return err == nil && string(b) == want
	})
	x.settle(t)
}

// gate is a file outside the workspace a scripted step waits for: the test
// opens it once what the step's length stood for has happened (a save held,
// another session's work done), so a turn lasts as long as the case needs —
// not a guessed number of seconds.
type gate struct {
	path string
	wait string // the shell that waits for it, for a fakeacp step or a backend's start
}

var gateN atomic.Uint64

func (x *holdE2E) gate(t *testing.T) gate {
	t.Helper()
	p := filepath.Join(x.gates, fmt.Sprintf("g%d", gateN.Add(1)))
	return gate{path: p, wait: "until [ -e '" + p + "' ]; do sleep 0.01; done"}
}

// open lets what waits for g go on.
func (g gate) open(t *testing.T) {
	t.Helper()
	if err := os.WriteFile(g.path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
}
