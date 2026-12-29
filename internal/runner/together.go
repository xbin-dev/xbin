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
//     wait for it, and that request may be another member's start. At a
//     turn's end it is no member at all, and keeps nobody waiting (later);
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
// and its waiting version stops with it. A group waits togetherMax at most,
// counted from its first member that is up. Groups that share a tile become
// one: with two, each could wait for the other.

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
	asked bool          // somebody waits for the build under way (askedLocked)
	queue chan struct{} // closed then, while the build waits for its turn
}

// wakeLocked makes a version of s that waits look again whether it still
// has to; the caller holds s.mu and changed what that depends on: the old
// version, dirty, a deploy that wants its turn.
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
	s.askedLocked()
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
	mu    sync.Mutex
	of    map[*state]*groupMember
	turns chan struct{} // turn
	late  chan struct{} // later
	ahead sync.Mutex    // later: a place is looked for and taken in one step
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

// turn waits for a turn to be built and started, for a member of a group: a
// session can have 50 tiles, and as many compilers at once would take a
// small machine's memory, as many starts at once its processors, so that
// most of them miss their health deadline. The turn ends when done is
// called, once. Whoever is waited for has no turn: a request has to wait
// for its build, and that request may be the start of one that has a turn.
// Any other build is built and started at once.
func (t *together) turn(s *state) (done func()) {
	t.mu.Lock()
	member, turns := t.of[s] != nil, t.turns
	if turns == nil {
		turns = make(chan struct{}, max(2, runtime.NumCPU()/2))
		t.turns = turns
	}
	t.mu.Unlock()
	if !member {
		return func() {}
	}
	s.mu.Lock()
	asked := make(chan struct{})
	if s.tog.asked {
		close(asked)
	} else {
		s.tog.queue = asked
	}
	s.mu.Unlock()
	select {
	case turns <- struct{}{}:
		return sync.OnceFunc(func() { <-turns })
	case <-asked:
		return func() {}
	}
}

// askedLocked says that somebody waits for the build of s under way; the
// caller holds s.mu.
func (s *state) askedLocked() {
	s.tog.asked = true
	if s.tog.queue != nil {
		close(s.tog.queue)
		s.tog.queue = nil
	}
}

// Why a version that waited doesn't take over.
var (
	errBuildAgain  = errors.New("its tile changed while it waited: it is built again")
	errStoppedWait = fmt.Errorf("%w: it was stopped as it was about to take over", errRetryStart)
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
		case s.cur == nil, s.tog.turns > 0:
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

// takeLocked takes s's build for whoever holds s.mu, and answers what runs
// it, in a goroutine of its own. That returns when the build ended — or when
// its new version waits for other tiles, so that a request that took a build
// is served by the version before it. An error is a start to try again
// (state.built).
func (r *Runner) takeLocked(ctx context.Context, c *registry.Component, s *state) (run func() error) {
	s.building = true
	s.dirty = false
	s.lastReq = r.now()   // the idle reaper counts from here, whoever asked
	s.readAt = time.Now() // the wall clock the watcher's batches carry (watch.Event.At)
	s.buildDone = make(chan struct{})
	s.tog.asked, s.tog.queue = false, nil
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
		if r.fitsNow(r.cgroups(), c.Path, s.dep, err) {
			r.ChangedTile(c) // raised as soon as its refusal was told: ApplyLimits found no refused version yet
		}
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
// together. Every backend that may run is built and started, also one that
// isn't running: at a turn's end nobody else would learn that its new code
// doesn't build or start. now: a build now, as BuildNow is; else it is that
// turn's end, where one that isn't running keeps none of the others waiting
// (later). each is called once for each change, one after the other, after
// the tiles have taken over; a tile that takes longer than togetherMax, or
// that is built later, is told of when it is done. Together returns after
// the last.
func (r *Runner) Together(ctx context.Context, cs []Change, now bool, each func(i int, res BuildResult)) {
	g := &group{members: map[*state]*groupMember{}}
	states, late := make([]*state, len(cs)), make([]bool, len(cs))
	for i, c := range cs {
		switch {
		case !c.Rebuild || !c.C.HasBackend() || r.noGlobal(c.C.Path, c.Dep):
			continue
		case c.Dep == r.primary(c.C.Path):
			states[i] = r.stateOf(c.C.Path, c.Dep)
		default:
			states[i] = r.existingStateOf(c.C.Path, c.Dep)
		}
		if late[i] = !now && states[i].down(); late[i] {
			states[i] = nil
		}
	}
	members := r.tog.enter(g, states)
	began := time.Now()
	starts, answers := make([]func(), len(cs)), make([]func() BuildResult, len(cs))
	for i, c := range cs { // all are marked before the first is built
		starts[i], answers[i] = r.beginChange(ctx, c, now, late[i], began)
	}
	for _, start := range starts {
		start()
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

// beginChange marks what ch asks for; start builds it, and answer waits for
// its result, or, for one that is built later, does both.
// The state is marked and its build taken in one step: a request between the
// two would find it dirty, take the build and wait for it, and the request
// may be another member's start.
func (r *Runner) beginChange(ctx context.Context, ch Change, now, late bool, began time.Time) (start func(), answer func() BuildResult) {
	c, dep, primary := ch.C, ch.Dep, ch.Dep == r.primary(ch.C.Path)
	start, done := func() {}, func() {}
	var taken *state
	wait := func() BuildResult { return r.buildAnswer(ctx, c, dep, taken, done, began) }
	nothing := func() BuildResult {
		res := BuildResult{Tile: c.Path, Backend: c.HasBackend(), OK: true}
		if dep != util.MainDeployment {
			res.Deployment = dep
		}
		return res
	}
	switch {
	case !ch.Rebuild || !c.HasBackend():
		return start, nothing
	case !now && primary && !ch.Saved.IsZero() && r.hasRead(c, ch.Saved):
		return start, wait // a build that read these saves runs, or has ended
	}
	if !now {
		ctx = withCause(ctx, tilehist.CauseReload)
	}
	if primary {
		r.nextBuild(c.Path)
	}
	s, refused := r.runnable(c, dep)
	late = late && refused == nil
	if s == nil {
		s = r.existingStateOf(c.Path, dep)
	}
	builds, run := now || late, (func() error)(nil)
	if s != nil {
		s.mu.Lock()
		builds = builds || (s.cur != nil || s.building || s.lastErr != nil) && r.shouldRun(c.Path, dep)
		s.markLocked()
		if builds && !late && refused == nil && !s.building {
			run, taken = r.takeLocked(ctx, c, s), s
		}
		s.mu.Unlock()
	}
	if primary {
		done = r.changedPartitions(c, builds)
	}
	switch {
	case late:
		return start, func() BuildResult {
			if taken, may := r.later(ctx, c, dep); may {
				return r.buildAnswer(ctx, c, dep, taken, done, began)
			}
			done()
			return nothing()
		}
	case run != nil:
		start = func() { r.background(func() { _ = run() }) }
	}
	if !builds {
		return start, nothing
	}
	return start, wait
}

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
func (r *Runner) later(ctx context.Context, c *registry.Component, dep string) (taken *state, may bool) {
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
