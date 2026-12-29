package runner

// together_later.go — what a turn's end builds of a tile of which nothing
// runs (Together, now false): beside the group, after the others or before
// them.

import (
	"context"
	"runtime"

	"github.com/xbin-dev/xbin/internal/registry"
)

// down says that nothing of s runs and nobody builds it; nil: it never ran.
func (s *state) down() bool {
	if s == nil {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cur == nil && !s.building
}

// later builds and starts deployment dep of c, which a turn changed and of
// which nothing runs, and returns once that has ended. taken: whose build it
// took (nil: a request came first); may: false when it is left for its next
// request.
// Nobody is served by it and nobody asked for it, so it takes nothing from
// anybody. Only a few are built and started at once, on turns of their own:
// a small machine that started 50 backends at once would see some of them
// miss their health deadline. Until its turn comes it is an idle tile like
// any other, which a request, another tile's start say, builds at once. A
// deployment that isn't the primary needs one of the places those share in
// the workspace, and is left once half of them are taken. It stops again
// when nobody comes, as any backend does.
func (r *Runner) later(ctx context.Context, c *registry.Component, dep string, back func() bool) (taken *state, may bool) {
	t := &r.tog
	t.mu.Lock()
	if t.late == nil {
		t.late = make(chan struct{}, max(2, runtime.NumCPU()/4))
	}
	turns := t.late
	t.mu.Unlock()
	select {
	case turns <- struct{}{}:
		defer func() { <-turns }()
	case <-ctx.Done():
		return nil, false
	}
	s, refused := r.runnable(c, dep)
	if refused != nil { // disabled or removed since
		return nil, false
	}
	if back != nil && back() { // as a member's (turn)
		return nil, false
	}
	t.ahead.Lock()
	if dep != r.primary(c.Path) && !r.roomAhead(c.Path, dep) {
		t.ahead.Unlock()
		return nil, false
	}
	var run func() error
	s.mu.Lock()
	if s.dirty && !s.building {
		run, taken = r.takeLocked(ctx, c, s), s
	}
	s.mu.Unlock()
	t.ahead.Unlock()
	if run != nil {
		_ = run()
	}
	return taken, true
}

// roomAhead says whether deployment dep of tile, not its primary, may start
// with nobody asking for it: fewer than half of the places those have are
// taken, so that one somebody opens finds one.
func (r *Runner) roomAhead(tile, dep string) bool {
	tileN, wsN, _ := r.nonPrimaries(tile, dep)
	return tileN < MaxNonPrimaryPerTile && wsN < MaxNonPrimaryRunning/2
}
