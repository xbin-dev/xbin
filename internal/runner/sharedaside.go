package runner

// sharedaside.go — what is compiled for all tiles in the background gives way to
// the tiles' own builds, where the memory isn't enough for both.
//
// After an upgrade a small server does its hardest work: every tile that
// somebody opens is built again, and a large one's compiler alone takes
// 750 MB. Go's library, made at the same time, was one too many. With 2 GB and
// two processors the two compilers took each other's memory until nothing on
// the server moved any more, xbind neither, and the kernel ended none of them.
//
// So the background doesn't begin while a tile is being built, nor right after
// it, for one build seldom comes alone, and ends what it is at when a tile's
// build begins. Nothing is lost but its work: it begins again once the builds
// are over.

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// asideFree is the free memory from which both have room: a large tile's
// compiler, and those of a shared cache (sharedMem), with what they leave to
// the rest.
const asideFree = 1536 << 20

// asideQuiet is how long after the last tile's build the background begins, and
// asideLook how often it looks whether it may. Variables for the tests.
var (
	asideQuiet = 20 * time.Second
	asideLook  = 2 * time.Second
)

// asideWork is what is known of the tiles' builds, for the background's.
type asideWork struct {
	mu     sync.Mutex
	builds int                // under way
	last   time.Time          // when the last of them ended
	end    context.CancelFunc // ends what the background is at; nil: nothing
}

// tileBuild says that a tile's build begins; what it answers, that it is over.
func (r *Runner) tileBuild() (over func()) {
	a := &r.builds.aside
	a.mu.Lock()
	a.builds++
	end := a.end
	a.mu.Unlock()
	if end != nil && r.shortForBoth() {
		end()
	}
	return func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.builds--
		a.last = time.Now()
	}
}

// shortForBoth reports whether a tile's build and the background's would take
// each other's memory.
func (r *Runner) shortForBoth() bool {
	f := r.builds.shared.MemFree
	if f == nil {
		return false
	}
	free := f()
	return free > 0 && free < asideFree
}

// aside runs work, of the background, when no tile's build is in its way, and
// again from the beginning where one came and ended it.
func (r *Runner) aside(ctx context.Context, work func(context.Context) error) error {
	a := &r.builds.aside
	for {
		mine, end := context.WithCancel(ctx)
		for !r.asideTurn(end) {
			select {
			case <-ctx.Done():
				end()
				return ctx.Err()
			case <-time.After(asideLook):
			}
		}
		err := work(mine)
		gave := mine.Err() != nil && ctx.Err() == nil
		a.mu.Lock()
		a.end = nil
		a.mu.Unlock()
		end()
		if !gave {
			return err
		}
		slog.Info("go build: what is compiled for all tiles waits, a tile's build needs the memory")
	}
}

// asideTurn reports whether the background may begin, and notes how a tile's
// build ends it then.
func (r *Runner) asideTurn(end context.CancelFunc) bool {
	short := r.shortForBoth()
	a := &r.builds.aside
	a.mu.Lock()
	defer a.mu.Unlock()
	if short && (a.builds > 0 || time.Since(a.last) < asideQuiet) {
		return false
	}
	a.end = end
	return true
}
