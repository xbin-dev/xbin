package runner

// together.go — tiles that changed together take over together. An agent
// session that has several tiles writes one change into all of them, and
// they go live in one step at its turn's end. Each tile's new version is
// built and started beside the old one, as after any save; built alone, it
// would take over as soon as it is up, and until the slowest build ends the
// new version of one tile would meet the old version of another. So a new
// version of such a tile waits once it is up, right before it is installed
// (awaitTogether, in buildAndStart), until every other one is up, has failed
// or has left; then all take over within milliseconds. Until then the old
// versions serve.
//
// Nothing waits that somebody could be waiting for:
//   - a tile whose old version doesn't run takes over at once. A request may
//     wait for it, and that request may be another member's start;
//   - so does one whose old version had to stop first (a VM's, stopFirst),
//     and one whose old version ends while it waits;
//   - a person's partition is never a member;
//   - a deploy or a restart asked for meanwhile doesn't wait behind the wait:
//     the new version takes over at once, then the deploy has its turn;
//   - a request is answered by the old version, also one that waited for the
//     build (servedLocked).
//
// A save, a grant or any other change of a member that waits makes its
// waiting version old: it is stopped, built again, and waits in its place,
// so no version of a member meets the others before all are ready. A member
// that is stopped or removed (its tile disabled or deleted) leaves at once,
// and its waiting version stops with it. A group waits togetherMax at most, counted from its first
// member that is up. Groups that share a tile become one: with two, each
// could wait for the other.

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/tilehist"
	"github.com/xbin-dev/xbin/internal/util"
)

// togetherMax is how long a new version waits for the others at most.
const togetherMax = 5 * time.Minute

// waiting is a state's part of it (under the state's mu).
type waiting struct {
	inst  *instance     // the new version that is up and waits; nil: none
	wake  chan struct{} // closed when it should look again (wakeLocked)
	up    chan struct{} // closed when the build under way is up and waits (servedLocked)
	turns int           // deploys that wait for the state's turn
}

// wakeLocked makes a version of s that waits look again whether it still
// has to; the caller holds s.mu and changed what that depends on: the old
// version, dirty, gone, a deploy that wants its turn.
func (s *state) wakeLocked() {
	if s.tog.wake != nil {
		close(s.tog.wake)
		s.tog.wake = nil
	}
}

// markLocked is what a change does to s; the caller holds s.mu.
func (s *state) markLocked() {
	s.dirty = true
	s.crashes = nil
	resetRetryLocked(s) // retry.go: a save starts once, now
	s.wakeLocked()      // a version that waits is built again
}

// servedLocked tells everybody who waits for the build under way that the
// version before it serves on; the caller holds s.mu.
func (s *state) servedLocked() {
	close(s.buildDone)
	s.buildDone = make(chan struct{})
	if s.tog.up != nil {
		close(s.tog.up)
		s.tog.up = nil
	}
}

// wantTurn says that a deploy waits for s's turn until the answer is called.
func (s *state) wantTurn() (got func()) {
	s.mu.Lock()
	s.tog.turns++
	s.wakeLocked()
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		s.tog.turns--
		s.mu.Unlock()
	}
}

// together is the groups that haven't taken over yet (the zero value is
// ready). Its lock is taken under a state's, never around one.
type together struct {
	mu      sync.Mutex
	of      map[*state]*groupMember
	ended   bool          // xbind is stopping: nothing waits
	compile chan struct{} // turn
}

// group is tiles that take over together.
type group struct {
	into    *group // the group this one became part of
	members map[*state]*groupMember
	gone    bool            // it took over: nobody waits any more
	left    int             // members that took over with it and aren't done
	on      []chan struct{} // closed when it takes over
	over    []chan struct{} // closed once those that took over with it are done
	first   time.Time       // when its first member was up
	stop    func() bool     // togetherMax's timer
}

func (g *group) root() *group {
	for g.into != nil {
		g = g.into
	}
	return g
}

// groupMember is one tile's deployment in a group.
type groupMember struct {
	s        *state
	g        *group
	builders int  // Together calls that wait for its build
	up       bool // its new version is up
}

// enter puts states into g, all in one step: none can be the last one the
// group waits for before the others are in it.
func (t *together) enter(g *group, states []*state) []*groupMember {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]*groupMember, len(states))
	if t.ended {
		return out
	}
	if t.of == nil {
		t.of = map[*state]*groupMember{}
	}
	for i, s := range states {
		if s == nil {
			continue
		}
		m := t.of[s]
		if m == nil {
			m = &groupMember{s: s, g: g}
			t.of[s], g.root().members[s] = m, m
		} else if a, b := m.g.root(), g.root(); a != b {
			b.join(a)
		}
		m.builders++
		out[i] = m
	}
	return out
}

// join makes a part of g; the wait that began first counts for both.
func (g *group) join(a *group) {
	a.into = g
	for s, m := range a.members {
		g.members[s] = m
	}
	g.on, g.over = append(g.on, a.on...), append(g.over, a.over...)
	if a.stop != nil && (g.stop == nil || a.first.Before(g.first)) {
		g.first, g.stop, a.stop = a.first, a.stop, g.stop
	}
	if a.stop != nil {
		a.stop()
	}
	a.members, a.on, a.over, a.stop = nil, nil, nil, nil
}

// has says whether s belongs to a group that hasn't taken over.
func (t *together) has(s *state) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.of[s] != nil
}

// arrive says that s's new version is up. on is closed when its group takes
// over; nil: s belongs to none.
func (r *Runner) arrive(s *state) (m *groupMember, on chan struct{}) {
	t := &r.tog
	t.mu.Lock()
	defer t.mu.Unlock()
	if m = t.of[s]; m == nil {
		return nil, nil
	}
	g := m.g.root()
	m.up, on = true, make(chan struct{})
	g.on = append(g.on, on)
	if g.stop == nil {
		g.first = r.now()
		g.stop = r.afterFunc(togetherMax, func() {
			t.mu.Lock()
			defer t.mu.Unlock()
			t.takeOver(g.root())
		})
	}
	t.check(g)
	return m, on
}

// back says that m's version that was up is built again; false when the
// group has taken over meanwhile.
func (t *together) back(m *groupMember) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if m.g.root().gone {
		return false
	}
	m.up = false
	return true
}

// done says that one who waited for m's build has its answer: with the last
// of them m leaves a group that still waits, whatever became of its build.
func (t *together) done(m *groupMember) {
	if m == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if m.builders--; m.builders > 0 {
		return
	}
	g := m.g.root()
	if !g.gone {
		t.drop(m)
		return
	}
	if m.up {
		g.left--
		g.settle()
	}
}

// drop takes m out of its group, which hasn't taken over.
func (t *together) drop(m *groupMember) {
	g := m.g.root()
	if t.of[m.s] != m {
		return // leave did
	}
	m.up = false
	delete(g.members, m.s)
	delete(t.of, m.s)
	t.check(g)
}

// leave takes s out of its group: it was stopped or removed, and the others
// don't wait for what still builds of it.
func (t *together) leave(s *state) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if m := t.of[s]; m != nil {
		t.drop(m)
	}
}

// check lets g take over when nobody in it is still building.
func (t *together) check(g *group) {
	for _, m := range g.members {
		if !m.up {
			return
		}
	}
	t.takeOver(g)
}

func (t *together) takeOver(g *group) {
	if g.gone {
		return
	}
	g.gone = true
	if g.stop != nil {
		g.stop()
	}
	for s, m := range g.members {
		delete(t.of, s)
		if m.up {
			g.left++
		}
	}
	for _, c := range g.on {
		close(c)
	}
	g.on = nil
	g.settle()
}

// settle: once those that took over together are done, whoever waits for
// that goes on.
func (g *group) settle() {
	if !g.gone || g.left > 0 {
		return
	}
	for _, c := range g.over {
		close(c)
	}
	g.over = nil
}

// overOf is closed once g has taken over and the members that did so
// together are done.
func (t *together) overOf(g *group) <-chan struct{} {
	t.mu.Lock()
	defer t.mu.Unlock()
	g = g.root()
	c := make(chan struct{})
	g.over = append(g.over, c)
	if len(g.members) == 0 {
		t.takeOver(g) // a group without a build
	}
	g.settle()
	return c
}

// shut ends every wait: xbind is stopping.
func (t *together) shut() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.ended = true
	for _, m := range t.of {
		t.takeOver(m.g.root())
	}
}

// turn waits for a turn to compile, for a member of a group: a session can
// have 50 tiles, and as many compilers at once would take a small machine's
// memory. Any other build compiles at once.
func (t *together) turn(s *state) (done func()) {
	t.mu.Lock()
	if t.of[s] == nil {
		t.mu.Unlock()
		return func() {}
	}
	if t.compile == nil {
		t.compile = make(chan struct{}, max(2, runtime.NumCPU()/2))
	}
	c := t.compile
	t.mu.Unlock()
	c <- struct{}{}
	return func() { <-c }
}

// Why a version that waited doesn't take over.
var (
	errBuildAgain  = errors.New("its tile changed while it waited: it is built again")
	errStoppedWait = fmt.Errorf("%w: it was stopped while it waited for the tiles that changed with it", errRetryStart)
	errEndedWait   = fmt.Errorf("the new backend ended by itself before it took over: %w", errExited)
)

// awaitTogether is a new version of s, inst, up and about to be installed:
// it returns when it may be, at once unless s belongs to a group, or why it
// may not (notTogether).
func (r *Runner) awaitTogether(s *state, inst *instance) error {
	if s.pt != nil {
		return nil
	}
	m, on := r.arrive(s)
	if m == nil {
		return nil
	}
	inst.member = true
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tog.inst = inst
	defer func() { s.tog.inst = nil }()
	for first := true; ; first = false {
		switch {
		case r.live.isStopping():
			return errStopping
		case s.tog.inst != inst:
			return errStoppedWait
		case s.gone, s.cur == nil, s.tog.turns > 0:
			return nil
		}
		select {
		case <-on:
			return nil
		default:
		}
		if s.dirty {
			if !r.tog.back(m) {
				return nil
			}
			s.dirty, s.readAt = false, time.Now() // as ensureState takes a build
			s.servedLocked()
			return errBuildAgain
		}
		if first {
			s.servedLocked()
		}
		wake, ended := make(chan struct{}), false
		s.tog.wake = wake
		s.mu.Unlock()
		select {
		case <-on:
		case <-wake:
		case <-inst.waitCh:
			ended = true
		}
		s.mu.Lock()
		if ended && s.tog.inst == inst && !r.live.isStopping() {
			return errEndedWait
		}
	}
}

// notTogether ends inst, which awaitTogether didn't let take over; why is
// buildAndStart's answer.
func (r *Runner) notTogether(s *state, inst *instance, release func(), why error) error {
	defer release()
	switch why {
	case errStopping, errStoppedWait: // who stops the others stops it (StopAll, stopState)
		if inst.waitCh != nil {
			<-inst.waitCh
		}
		return why
	}
	r.discardGen(s, inst)
	if why != errBuildAgain {
		r.emitState(s, "build-error", why.Error())
	}
	return why
}

// linger is how long a version that was replaced together with others' still
// takes connections. Several tiles that call each other switch at once under
// whatever people do, and a request routed a moment before may not have
// reached its version yet: a stop closes the socket under it, and one with a
// body can't be sent again.
var linger = 250 * time.Millisecond

// stopReplaced ends old, which by has replaced.
func (r *Runner) stopReplaced(old, by *instance) {
	if by.member {
		time.Sleep(linger)
	}
	r.stopGen(old, drainDeadline)
}

// takeLocked takes s's build for whoever holds s.mu, and answers what runs
// it, in a goroutine of its own. That returns when the build ended — or when
// its new version waits for other tiles, so that a request that took a build
// is served by the version before it. An error is a start to try again
// (state.built).
func (r *Runner) takeLocked(ctx context.Context, c *registry.Component, s *state) (run func() error) {
	s.building = true
	s.dirty = false
	s.readAt = time.Now() // the wall clock the watcher's batches carry (watch.Event.At)
	s.buildDone = make(chan struct{})
	epoch, up := s.retry.epoch, make(chan struct{})
	s.tog.up = up
	r.histCause(ctx, s) // hist.go: why it starts (D386)
	return func() error { return r.takenBuild(c, s, epoch, up) }
}

func (r *Runner) takenBuild(c *registry.Component, s *state, epoch int, up <-chan struct{}) error {
	r.moved() // activity.go
	ended := make(chan error, 1)
	go func() {
		err := r.runCurrent(c, s)
		for err == errBuildAgain {
			s.mu.Lock()
			epoch = s.retry.epoch
			s.mu.Unlock()
			if now, ok := r.Reg.Component(c.Path); ok { // its manifest as saved
				c = now
			}
			err = r.runCurrent(c, s)
		}
		retry := s.built(err)
		r.moved()
		r.startEnded(s, err, epoch) // retry.go: a failure that can clear by itself is tried again later
		if !retry {
			err = nil
		}
		ended <- err
	}()
	select {
	case err := <-ended:
		return err
	case <-up:
		return nil
	}
}

// WaitsTogether says whether tile's primary has a new version that is up and
// waits for the tiles that changed with it.
func (r *Runner) WaitsTogether(tile string) bool {
	s := r.existingState(tile)
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tog.inst != nil
}

// Change is what several tiles' saves ask of one of them (Together).
type Change struct {
	C       *registry.Component
	Dep     string    // the deployment live reload follows
	Rebuild bool      // false: only its pages changed
	Saved   time.Time // the last of its saves (ChangedSaved); zero: unknown
}

// Together does what the saves of several tiles ask for, as one step: what
// has to be built is built at once, and the new versions take over
// together. now: every backend is built and started, also one that isn't
// running, as BuildNow does; else as after a save (ChangedSaved), where a
// backend that nobody started is built at its next request. each is called
// once for each change, one after the other, after the tiles have taken over;
// a tile that takes longer than togetherMax is told of when it is done.
// Together returns after the last.
func (r *Runner) Together(ctx context.Context, cs []Change, now bool, each func(i int, res BuildResult)) {
	g := &group{members: map[*state]*groupMember{}}
	states := make([]*state, len(cs))
	for i, c := range cs {
		switch {
		case !c.Rebuild || !c.C.HasBackend() || r.noGlobal(c.C.Path, c.Dep):
		case c.Dep == r.primary(c.C.Path):
			states[i] = r.stateOf(c.C.Path, c.Dep)
		default:
			states[i] = r.existingStateOf(c.C.Path, c.Dep)
		}
	}
	members := r.tog.enter(g, states)
	began := time.Now()
	answers := make([]func() BuildResult, len(cs))
	for i, c := range cs { // all are marked before the first new version starts
		answers[i] = r.beginChange(ctx, c, now, began)
	}
	var one sync.Mutex
	var all sync.WaitGroup
	for i := range cs {
		all.Add(1)
		r.background(func() { // counted: activity.go
			defer all.Done()
			res := answers[i]()
			r.tog.done(members[i])
			<-r.tog.overOf(g)
			one.Lock()
			defer one.Unlock()
			each(i, res)
		})
	}
	all.Wait()
}

// beginChange starts what c asks for and answers what waits for its result.
// The state is marked and its build taken in one step: a request between the
// two would find it dirty, take the build and wait for it, and the request
// may be another member's start.
func (r *Runner) beginChange(ctx context.Context, ch Change, now bool, began time.Time) (answer func() BuildResult) {
	c, dep, primary := ch.C, ch.Dep, ch.Dep == r.primary(ch.C.Path)
	done := func() {}
	wait := func() BuildResult { return r.buildAnswer(ctx, c, dep, done, began) }
	nothing := func() BuildResult {
		res := BuildResult{Tile: c.Path, Backend: c.HasBackend(), OK: true}
		if dep != util.MainDeployment {
			res.Deployment = dep
		}
		return res
	}
	switch {
	case !ch.Rebuild || !c.HasBackend():
		return nothing
	case !now && primary && !ch.Saved.IsZero() && r.hasRead(c, ch.Saved):
		return wait // a build that read these saves runs, or has ended
	}
	if !now {
		ctx = withCause(ctx, tilehist.CauseReload)
	}
	if primary {
		r.nextBuild(c.Path)
	}
	s, refused := r.runnable(c, dep)
	if s == nil {
		s = r.existingStateOf(c.Path, dep)
	}
	builds, run := now, (func() error)(nil)
	if s != nil {
		s.mu.Lock()
		builds = now || (s.cur != nil || s.building || s.lastErr != nil) && r.shouldRun(c.Path, dep)
		s.markLocked()
		if builds && refused == nil && !s.building {
			run = r.takeLocked(ctx, c, s)
		}
		s.mu.Unlock()
	}
	if primary {
		done = r.changedPartitions(c, builds)
	}
	if run != nil {
		r.background(func() { _ = run() })
	}
	if !builds {
		return nothing
	}
	return wait
}
