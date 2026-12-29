package runner

// together.go — tiles that changed together take over together. An agent
// session that has several tiles writes one change into all of them, and
// they go live in one step at its turn's end. Each tile's new version is
// built and started beside the old one, as after any save; built alone, it
// would take over as soon as it is up, and until the slowest build ends the
// new version of one tile would meet the old version of another. So in
// buildAndStart a new version of such a tile waits twice (awaitOthers), and
// the old versions serve until both waits are over:
//   - once it is compiled, before it starts, until every other one is
//     compiled, has failed or has left. A new version may change its tile's
//     stored data as it starts (a database gets a column, say), and the old
//     version, which serves on, doesn't know what it then finds. That lasts
//     as long as the others take to start, never as long as one takes to
//     compile. A setup script can take as long as a compiler, and runs
//     before this wait, too;
//   - once it is up, right before it is installed, until every other one is
//     up, has failed or has left. Then all take over within milliseconds.
//
// At neither does anything wait that somebody could be waiting for:
//   - a tile whose old version doesn't run starts and takes over at once. A
//     request may wait for it, and that request may be another member's
//     start. At a turn's end it is no member at all, and keeps nobody
//     waiting (later);
//   - one whose old version ends while it waits goes on at once. That is
//     also why one whose old version has to stop before it starts (a VM's,
//     stopFirst) waits once: compiled, while the old one serves, not up;
//   - a person's partition is never a member;
//   - a deploy or a restart asked for meanwhile doesn't wait behind a wait:
//     the new version starts and takes over at once, then the deploy has its
//     turn;
//   - a build now of one tile alone (BuildNow) takes it out of its group: it
//     is built again, and takes over by itself;
//   - one that doesn't start keeps nobody waiting, and is started once more
//     when the others have taken over (together_again.go);
//   - a request is answered by the old version, also one that took the build
//     or waited for it (servedLocked);
//   - what waits for the others holds no turn (turn), and the turns to start
//     are none of those to compile: what has started, which the old versions
//     feel, waits for no compile of another group either.
//
// A save, a grant or any other change of a member makes its new version old:
// it is stopped if it runs, built again, and waits in its place. From the
// moment of the change on the others wait for the next one (markLocked, arrive),
// so nobody takes over beside a version without the change they belong to. A
// member that is stopped or removed (its tile disabled or deleted) leaves at
// once, and its version that waits is stopped, or never starts.
//
// Both waits ask how far every member is now, not whether all once were that
// far. So a member that is built again while the others are compiled keeps
// them from starting. One that is built again, or joins, once others have
// started finds nobody else compiling and starts as soon as it is compiled;
// those that have started wait for it, up. That is the one compile their old
// versions may meet changed data for. Groups that share a tile become one:
// with two, each could wait for the other. A group waits togetherMax at most
// for both, counted from its first member that is compiled; after that
// nobody waits, at either.

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/tilehist"
	"github.com/xbin-dev/xbin/internal/util"
)

// togetherMax is how long a new version waits for the others at most.
const togetherMax = 5 * time.Minute

// waiting is a state's part of it (under the state's mu).
type waiting struct {
	at       *place        // where its new version waits for the others; nil: it doesn't
	wake     chan struct{} // closed when the build under way should look again (wakeLocked)
	up       chan struct{} // closed when the old version answers who took that build (servedLocked)
	turns    int           // deploys that wait for the state's turn
	asked    bool          // somebody waits for the build under way (askedLocked)
	onceMore               // together_again.go: a start that is tried once more
}

// place is one wait of a new version, which a stop ends by taking it away.
type place struct {
	inst *instance // it is up; nil: it is compiled, and nothing of it runs yet
}

// wakeLocked makes a build of s that waits, for the others or for a turn,
// look again whether it still has to; the caller holds s.mu and changed what
// that depends on: the old version, dirty, whether somebody waits for it.
func (s *state) wakeLocked() {
	if s.tog.wake != nil {
		close(s.tog.wake)
		s.tog.wake = nil
	}
}

// wokenLocked is closed by the next wakeLocked; the caller holds s.mu, and
// is the build of s under way.
func (s *state) wokenLocked() <-chan struct{} {
	s.tog.wake = make(chan struct{})
	return s.tog.wake
}

// markLocked is what a change does to s; the caller holds s.mu.
func (r *Runner) markLocked(s *state) {
	s.dirty = true
	s.crashes = nil
	resetRetryLocked(s) // retry.go: a save starts once, now
	r.tog.stale(s)
	s.wakeLocked() // what waits is built again
}

// servedLocked tells everybody who waits for the build under way that the
// version before it serves on; the caller holds s.mu.
func (s *state) servedLocked() {
	close(s.buildDone)
	s.buildDone, s.tog.asked = make(chan struct{}), false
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
	mu       sync.Mutex
	of       map[*state]*groupMember
	compiles chan struct{} // turn
	starts   chan struct{} // awaitCompiled
	late     chan struct{} // later
	ahead    sync.Mutex    // later: a place is looked for and taken in one step
}

// group is tiles that take over together.
type group struct {
	into    *group // the group this one became part of
	members map[*state]*groupMember
	marking int             // changes whose tiles are in it and aren't all marked yet (enter)
	gone    bool            // it took over: nobody waits any more
	took    bool            // …and at least one version did so with it
	left    int             // members that took over with it and aren't done
	ready   []chan struct{} // closed once all its members are compiled
	on      []chan struct{} // closed when it takes over
	over    []chan struct{} // closed once those that took over with it are done
	first   time.Time       // when its first member was compiled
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
	s  *state
	g  *group
	at stage // how far its new version is
	// whose changes its build is, one for each Together that waits for it:
	// what gives each back (Change.Back; nil: nothing does)
	backs map[*group]func() bool
}

// stage is how far a member's new version is.
type stage int

const (
	building stage = iota
	compiled       // nothing of it runs yet, or it is starting
	up
	out // it didn't start: the others wait no more for it (together_again.go)
)

// enter puts states into g, all in one step: none can be the last one the
// group waits for before the others are in it. Until marked is called nothing
// of the group goes on: with versions from before this change it could be
// over by the time its last tile is marked, and each would then go live by
// itself. backs (nil: none): see groupMember.
func (t *together) enter(g *group, states []*state, backs []func() bool) []*groupMember {
	t.mu.Lock()
	defer t.mu.Unlock()
	g.marking++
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
			m = &groupMember{s: s, g: g, backs: map[*group]func() bool{}}
			t.of[s], g.root().members[s] = m, m
		} else if a, b := m.g.root(), g.root(); a != b {
			b.join(a)
		}
		m.backs[g] = nil
		if backs != nil {
			m.backs[g] = backs[i]
		}
		out[i] = m
	}
	return out
}

// marked says that every tile that entered with g is marked.
func (t *together) marked(g *group) {
	t.mu.Lock()
	defer t.mu.Unlock()
	g = g.root()
	g.marking--
	t.check(g)
}

// join makes a part of g; the wait that began first counts for both.
func (g *group) join(a *group) {
	a.into = g
	g.marking += a.marking
	for s, m := range a.members {
		g.members[s] = m
	}
	g.ready, g.on, g.over = append(g.ready, a.ready...), append(g.on, a.on...), append(g.over, a.over...)
	if a.stop != nil && (g.stop == nil || a.first.Before(g.first)) {
		g.first, g.stop, a.stop = a.first, a.stop, g.stop
	}
	if a.stop != nil {
		a.stop()
	}
	a.members, a.ready, a.on, a.over, a.stop = nil, nil, nil, nil, nil
}

// memberLocked is s in a group that hasn't taken over; nil: it is in none,
// as a person's partition always is. The caller holds t.mu.
func (t *together) memberLocked(s *state) *groupMember {
	if s.pt != nil {
		return nil
	}
	return t.of[s]
}

func (t *together) has(s *state) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.memberLocked(s) != nil
}

// arrive says that s's new version is compiled, or up, or didn't start (out);
// the caller holds s.mu. others is closed once every other member is that far,
// or its group waits no more; m nil: there is nobody to wait for.
//
// A version whose tile changed since its build began never arrives. It has
// nothing of that change, and the others would take over beside it for as
// long as its next build takes. It is built again in its place
// (errBuildAgain). Where nothing serves the tile, or a deploy waits for its
// turn, it goes on by itself, and the next one arrives.
func (r *Runner) arrive(s *state, at stage) (m *groupMember, others <-chan struct{}, err error) {
	t := &r.tog
	t.mu.Lock()
	defer t.mu.Unlock()
	if m = t.memberLocked(s); m == nil {
		return nil, nil, nil
	}
	g := m.g.root()
	if s.dirty {
		if m.at = building; s.aloneLocked() {
			return nil, nil, nil
		}
		s.takeAgainLocked()
		return nil, nil, errBuildAgain
	}
	c := make(chan struct{})
	m.at, others = at, c
	switch at {
	case compiled:
		g.ready = append(g.ready, c)
	case up:
		g.on = append(g.on, c)
	case out: // it isn't one of those that take over: it waits until they are done
		g.over = append(g.over, c)
	}
	if g.stop == nil {
		g.first = r.now()
		g.stop = r.afterFunc(togetherMax, func() {
			t.mu.Lock()
			defer t.mu.Unlock()
			t.takeOver(g.root())
		})
	}
	t.check(g)
	return m, others, nil
}

// aloneLocked: a new version of s has nobody to wait for, whatever its group
// does; the caller holds s.mu.
func (s *state) aloneLocked() bool { return s.cur == nil || s.tog.turns > 0 }

// takeAgainLocked takes the build of s that follows the one under way, whose
// version is older than its tile by now; the caller holds s.mu.
func (s *state) takeAgainLocked() {
	s.dirty, s.readAt = false, time.Now() // as ensureState takes a build
	s.servedLocked()
}

// back says that m's version that waited is built again; false when the
// group has taken over meanwhile.
func (t *together) back(m *groupMember) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if m.g.root().gone {
		return false
	}
	m.at = building
	return true
}

// stale says that s's tile has changed: whatever its new version was, compiled
// or up, the others wait for the next one from this moment on.
func (t *together) stale(s *state) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if m := t.memberLocked(s); m != nil {
		m.at = building
	}
}

// done says that the Together that made by has its answer for m: with the last
// of them m leaves a group that still waits, whatever became of its build.
func (t *together) done(m *groupMember, by *group) {
	if m == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if delete(m.backs, by); len(m.backs) > 0 {
		return
	}
	g := m.g.root()
	if !g.gone {
		t.drop(m)
		return
	}
	if m.at == up {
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
	m.at = building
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

// check lets those of g that are compiled start when nobody in it is still
// building, and g take over when all are up.
func (t *together) check(g *group) {
	if g.marking > 0 {
		return
	}
	least := out
	for _, m := range g.members {
		least = min(least, m.at)
	}
	if least >= compiled {
		g.ready = closeAll(g.ready)
	}
	if least >= up {
		t.takeOver(g)
	}
}

func closeAll(cs []chan struct{}) []chan struct{} {
	for _, c := range cs {
		close(c)
	}
	return nil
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
		if m.at == up {
			g.left++
		}
	}
	g.took = g.left > 0
	g.ready, g.on = closeAll(g.ready), closeAll(g.on)
	g.settle()
}

// settle: once those that took over together are done, whoever waits for
// that goes on.
func (g *group) settle() {
	if !g.gone || g.left > 0 {
		return
	}
	g.over = closeAll(g.over)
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

// turn waits for a turn to compile, for a member of a group: a session can
// have 50 tiles, and as many compilers at once would take a small machine's
// memory. A member starts on a turn as well (awaitCompiled): as many starts
// at once would take its processors, so that most of them miss their health
// deadline. A turn ends when done is called. Any other build compiles and
// starts at once.
//
// By the time it has one the next turn may be writing its tile. Then nothing
// is built (errGivenBack): its change is given back to who holds the tile
// (Change.Back), its version from before serves on, and the group goes on
// without it.
func (r *Runner) turn(s *state) (done func(), err error) {
	if !r.tog.has(s) {
		return func() {}, nil
	}
	done = r.tog.take(s, &r.tog.compiles)
	if r.givenBack(s) {
		done()
		return func() {}, errGivenBack
	}
	return done, nil
}

// givenBack asks whether the change that s is about to be built for is given
// back. It isn't where somebody waits for the build.
func (r *Runner) givenBack(s *state) bool {
	s.mu.Lock()
	wanted := s.wantedLocked()
	s.mu.Unlock()
	if wanted {
		return false
	}
	var backs []func() bool
	r.tog.mu.Lock()
	if m := r.tog.memberLocked(s); m != nil {
		for i := range m.backs {
			backs = append(backs, m.backs[i])
		}
	}
	r.tog.mu.Unlock()
	all := len(backs) > 0
	for _, back := range backs { // each is a change of its own
		all = (back != nil && back()) && all
	}
	return all
}

// take waits for one of turns. Whoever is waited for needs none: a request
// has to wait for its build, and that request may be the start of one that
// has a turn.
func (t *together) take(s *state, of *chan struct{}) (done func()) {
	turns := t.some(of)
	s.mu.Lock()
	defer s.mu.Unlock()
	for !s.wantedLocked() {
		woken := s.wokenLocked()
		s.mu.Unlock()
		select {
		case turns <- struct{}{}:
			s.mu.Lock()
			return sync.OnceFunc(func() { <-turns })
		case <-woken:
		}
		s.mu.Lock()
	}
	return func() {}
}

// some is *turns, made when missing: so many at once.
func (t *together) some(turns *chan struct{}) chan struct{} {
	t.mu.Lock()
	defer t.mu.Unlock()
	if *turns == nil {
		*turns = make(chan struct{}, max(2, runtime.NumCPU()/2))
	}
	return *turns
}

// askedLocked says that somebody waits for the build of s under way; the
// caller holds s.mu.
func (s *state) askedLocked() {
	if !s.tog.asked {
		s.tog.asked = true
		s.wakeLocked()
	}
}

// wantedLocked: somebody waits for the build of s under way; the caller
// holds s.mu.
func (s *state) wantedLocked() bool { return s.tog.asked || s.tog.turns > 0 }

// Why a version that waited doesn't take over.
var (
	errBuildAgain  = errors.New("its tile changed while it waited: it is built again")
	errStoppedWait = fmt.Errorf("%w: it was stopped as it was about to take over", errRetryStart)
	errEndedWait   = fmt.Errorf("the new backend ended by itself before it took over: %w", errExited)
	errGivenBack   = errors.New("its tile is being changed again: it is built when that is let go") // turn
)

// awaitCompiled is a new version of s, view v, compiled and about to be
// started: it returns when it may be, at once unless s belongs to a group,
// or why it may not (notTogether). turnOver ends the turn it compiled on,
// which it gives back before it waits; done ends the one it starts on.
func (r *Runner) awaitCompiled(s *state, v *registry.Component, turnOver func()) (done func(), err error) {
	if !r.tog.has(s) {
		s.mu.Lock()
		second := s.tog.second // together_again.go: many may be started once more in one moment
		s.tog.second = false
		s.mu.Unlock()
		if second {
			turnOver()
			return r.tog.take(s, &r.tog.starts), nil
		}
		return turnOver, nil
	}
	if r.Isolate && sandboxable(v.Manifest.Runtime) {
		if _, err := r.ensureEnvLayer(v); err != nil { // its setup script; its start finds that done
			return turnOver, err
		}
	}
	s.mu.Lock()
	m, others, err := r.arrive(s, compiled)
	s.mu.Unlock()
	if m == nil {
		return turnOver, err // its group has taken over meanwhile: it starts as it is
	}
	turnOver()
	starts := r.tog.some(&r.tog.starts)
	turn, err := r.awaitOthers(s, m, others, &place{}, starts)
	if !turn {
		return func() {}, err
	}
	return sync.OnceFunc(func() { <-starts }), nil
}

// awaitTogether is a new version of s, inst, up and about to be installed:
// it returns when it may be, at once unless s belongs to a group, or why it
// may not (notTogether).
func (r *Runner) awaitTogether(s *state, inst *instance) error {
	s.mu.Lock()
	m, others, err := r.arrive(s, up)
	s.mu.Unlock()
	if m == nil {
		return err
	}
	_, err = r.awaitOthers(s, m, others, &place{inst}, nil)
	return err
}

// awaitOthers is one wait (at) of m, s's new version. It ends once others is
// closed, or the version has nothing to wait for any more, or may not go on
// (err). turns (nil: it needs none) is where it then takes one, unless
// somebody waits for it.
func (r *Runner) awaitOthers(s *state, m *groupMember, others <-chan struct{}, at *place, turns chan struct{}) (turn bool, err error) {
	var ends chan struct{}
	if at.inst != nil {
		ends = at.inst.waitCh
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tog.at = at
	defer func() {
		s.tog.at = nil
		if err != nil && turn {
			<-turns
			turn = false
		}
	}()
	for served, free, ended := false, false, false; ; {
		alone := s.aloneLocked()
		if free = free || alone || closed(others); free {
			others = nil
		}
		switch {
		case r.live.isStopping():
			return turn, errStopping
		case s.tog.at != at:
			return turn, errStoppedWait
		case ended:
			return turn, errEndedWait
		case s.dirty && !alone && r.tog.back(m):
			s.takeAgainLocked()
			return turn, errBuildAgain
		case free && (turns == nil || turn || s.wantedLocked()):
			return turn, nil
		}
		if !served && s.cur != nil {
			served = true
			s.servedLocked()
		}
		var next chan struct{}
		if free {
			next = turns
		}
		woken := s.wokenLocked()
		s.mu.Unlock()
		select {
		case <-others:
		case <-woken:
		case <-ends:
			ended = true
		case next <- struct{}{}:
			turn = true
		}
		s.mu.Lock()
	}
}

func closed(c <-chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}

// notTogether ends a new version of s that awaitCompiled (inst nil: nothing
// of it runs) or awaitTogether didn't let go on; why is buildAndStart's
// answer.
func (r *Runner) notTogether(s *state, inst *instance, release func(), why error) error {
	defer release()
	switch why {
	case errStopping, errStoppedWait: // who stops the others stops it (StopAll, stopState)
		if inst != nil && inst.waitCh != nil {
			<-inst.waitCh
		}
		return why
	}
	if inst != nil {
		r.discardGen(s, inst)
	}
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
	s.tog.asked = false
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
		again := err == errBuildAgain
		for err == errBuildAgain {
			s.mu.Lock()
			epoch = s.retry.epoch
			s.mu.Unlock()
			if now, ok := r.Reg.Component(c.Path); ok { // its manifest as saved
				c = now
			}
			err = r.runCurrent(c, s)
		}
		if again && err == errGivenBack {
			r.emitState(s, "build-ok", "") // one was announced: the version before serves on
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
	return s.tog.at != nil && s.tog.at.inst != nil
}

// Change is what several tiles' saves ask of one of them (Together).
type Change struct {
	C       *registry.Component
	Dep     string    // the deployment live reload follows
	Rebuild bool      // false: only its pages changed
	Saved   time.Time // the last of its saves (ChangedSaved); zero: unknown
	// Back is asked right before it is built, once it had to wait for that: an
	// agent may have its tile again by then. True: it has been saved again, and
	// this change goes live with those saves; nothing is built for it now
	// (BuildResult.Held). nil: it is built whatever happens.
	Back func() bool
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
	held, backs := make([]atomic.Bool, len(cs)), make([]func() bool, len(cs))
	cs = slices.Clone(cs)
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
		// People's partitions build at once, and a tile's instances share the build.
		if _, parts := r.partitionSpec(c.C.Path); c.Back != nil && !parts {
			backs[i] = func() bool {
				if c.Back() {
					held[i].Store(true)
				}
				return held[i].Load()
			}
		}
		cs[i].Back = backs[i]
	}
	members := r.tog.enter(g, states, backs)
	began := time.Now()
	starts, answers := make([]func(), len(cs)), make([]func() BuildResult, len(cs))
	for i, c := range cs { // all are marked before the first is built
		starts[i], answers[i] = r.beginChange(ctx, c, g, now, late[i], began)
	}
	r.tog.marked(g)
	over := r.tog.overOf(g)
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
			if held[i].Load() {
				res = BuildResult{Tile: res.Tile, Deployment: res.Deployment, Backend: true, Held: true, Gen: res.Gen}
			}
			r.tog.done(members[i], g)
			<-over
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
func (r *Runner) beginChange(ctx context.Context, ch Change, g *group, now, late bool, began time.Time) (start func(), answer func() BuildResult) {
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
		s := r.stateOf(c.Path, dep)
		s.mu.Lock()
		s.tog.with = g // together_again.go
		s.mu.Unlock()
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
		r.markLocked(s)
		s.tog.with = g // together_again.go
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
			if taken, may := r.later(ctx, c, dep, ch.Back); may {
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
