package agentjobs

// service.go — the scheduler: one loop, one one-shot timer to the earliest
// due time of a job that is on (no ticker, no polling, no walk). A pass
// looks at the jobs it holds in memory:
//
//   - a due time that came: the run's checks (start.go) are made; one that
//     fails is a skip, said with its reason; one that passes waits for a
//     slot — at most MaxRunning runs at once in the workspace, the rest
//     in the order they came due — and its checks are made again, now,
//     when its turn comes;
//   - due times that passed while xbind was down are one run, not one per
//     time missed, started within missedSpread of xbind's start (by the
//     job's own offset, so many jobs don't start at once);
//   - a due time is taken once: Covered — every due time up to the latest
//     that has passed — is written to the job's file before its session
//     is opened, so a restart never runs it twice.

import (
	"context"
	"errors"
	"hash/fnv"
	"log/slog"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/term"
	"github.com/xbin-dev/xbin/internal/util"
)

const (
	maxSleep  = time.Hour       // the loop looks at the jobs at least this often
	closeWait = 5 * time.Second // what Close waits for the runs to let go
)

// Clock is the one way this package reads the time or sets a timer
// (clock.go has the host's): tests drive it.
type Clock interface {
	Now() time.Time
	NewTimer(d time.Duration) Timer
}

// Timer is a one-shot timer.
type Timer interface {
	C() <-chan time.Time
	Stop() bool
}

// Sessions is the term manager as a run uses it: the very calls a person's
// own session goes through (internal/term).
type Sessions interface {
	OpenAgentWith(p auth.Principal, a term.AgentOpen) (term.SessionInfo, int, error)
	AgentPromptWith(ctx context.Context, id string, p agent.Prompt) (uint64, error)
	AgentWait(id string) (next, done <-chan struct{}, err error)
	AgentEvents(id string, since uint64) ([]agent.Event, uint64, bool, error)
	Info(id string) (term.SessionInfo, bool)
	AgentCancel(id string) error
	Kill(id string) bool
}

// Env is the rest of xbind as the jobs see it (boot wires it). None of its
// functions may call back into the Service: they are called under its lock.
type Env struct {
	// Principal is user as a scheduled act (auth.Auth.ScheduledPrincipal):
	// ok false when the account is gone or disabled.
	Principal func(user string) (auth.Principal, bool)
	// Tile is why tile isn't one a run may start on now — not registered,
	// not enabled, a template — or "" when it is.
	Tile func(tile string) string
	// On is the workspace setting agentJobs (nil: on).
	On func() bool
	// XbinWhyNot is why xbin Agent can't serve p (the owner as a scheduled
	// act) on tile now — not offered there, no model connected, none the
	// person may use — or "" when it can.
	XbinWhyNot func(p auth.Principal, tile string) string
	// Sessions opens, follows and ends the runs' sessions.
	Sessions Sessions
	// Notify tells a job's owner (n.User) about it: their inbox row and a
	// push on the agent sessions' path (nil: nobody).
	Notify func(n Notice)
	// Done says that what user was told of job is done: ref one notice (its
	// Collapse), "" every one that says something is stuck, with all every
	// one there is. Called when it is, wherever that was (nil: nobody).
	Done func(user, tile, job, ref string, all bool)
	// Told is what the job's earlier runs told its owner with notify_user:
	// what none of them has said is done, and what they told quietly of late;
	// each the newest first. It goes with the next run's prompt. nil: nothing.
	Told func(user, tile, job string) (open, quiet []Told)
	// Changed is told what changed (the agent-jobs event; nil: nobody).
	Changed func(Event)
}

// Event is one change: op "changed" (the job, or a run of it) or
// "removed".
type Event struct {
	Op    string `json:"op"`
	ID    string `json:"id"`
	Tile  string `json:"tile"`
	Owner string `json:"owner"`
	State string `json:"state,omitempty"`
}

// VisibleTo: a job's changes are its owner's alone (/ws/events).
func (e Event) VisibleTo(p auth.Principal) bool { return p.UserID != "" && p.UserID == e.Owner }

// Config is what a Service is made of.
type Config struct {
	Root string // the workspace: jobs under data/agent-jobs
	Env  Env
	// Clock (nil: the host's), Location (the zone a job without one is
	// read in; nil: the host's), Log (nil: slog's default).
	Clock    Clock
	Location *time.Location
	Log      *slog.Logger
	// MinEvery is the shortest gap a cadence may have (0: MinEvery); a test
	// xbind lowers it (XBIN_AGENT_JOBS_MIN_EVERY), and the missed runs'
	// spread with it.
	MinEvery time.Duration
	// MaxRunning is the workspace's cap on runs at once (0: MaxRunning).
	MaxRunning int
	// CancelWait is how long a run stopped at its time limit has to end its
	// turn before its session is ended (0: 30 s).
	CancelWait time.Duration
}

// Service is the jobs and their scheduler.
type Service struct {
	cfg   Config
	env   Env
	clock Clock
	log   *slog.Logger
	st    store
	loc   *time.Location
	min   time.Duration

	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
	wg     sync.WaitGroup
	kick   chan struct{}

	mu       sync.Mutex
	cond     *sync.Cond
	jobs     map[string]*Job
	queue    []queued           // due runs waiting for a slot, by due time
	active   map[string]*active // job id → its run under way in this process
	runSes   map[string]bool    // the sessions of runs, until each is gone (IsRun, releaseWhenGone)
	starting map[string]bool    // job ids taken from the queue whose run isn't written down yet (runOne)
	started  time.Time          // the loop's start: due times before it were missed while xbind was down
	launches int                // runs between their slot and their session's watch (Settle)
	telling  int                // run ends recorded whose owner is still being told (finish): Settle waits for them
	parked   bool
	parkedAt time.Time
	kicked   bool
	running  bool // Start ran

	// beforeRun, a test's: called as a run's goroutine starts, before it
	// takes the lock (a test holds a run there)
	beforeRun func(id string)
}

// queued is a due run waiting for a slot.
type queued struct {
	id      string
	due     time.Time // the due time (zero: Run now)
	trigger string
}

// active is a run under way.
type active struct {
	run     Run
	session string
}

// New reads the jobs and makes the service; Start runs its loop. A job
// whose file says a run was under way — xbind stopped while it ran — has
// that run ended now: failed, said so, its owner told.
func New(cfg Config) (*Service, error) {
	if cfg.Root == "" || cfg.Env.Sessions == nil || cfg.Env.Principal == nil || cfg.Env.Tile == nil {
		return nil, errors.New("agent jobs: a service needs a root, the sessions, the people and the tiles")
	}
	s := &Service{cfg: cfg, env: cfg.Env, clock: cfg.Clock, log: cfg.Log, loc: cfg.Location, min: cfg.MinEvery,
		st: store{dir: filepath.Join(cfg.Root, "data", "agent-jobs")}, kick: make(chan struct{}, 1), done: make(chan struct{}),
		active: map[string]*active{}, runSes: map[string]bool{}, starting: map[string]bool{}}
	if s.clock == nil {
		s.clock = RealClock{}
	}
	if s.log == nil {
		s.log = slog.Default()
	}
	if s.loc == nil {
		s.loc = time.Local
	}
	if s.min <= 0 {
		s.min = MinEvery
	}
	if s.cfg.MaxRunning <= 0 {
		s.cfg.MaxRunning = MaxRunning
	}
	if s.cfg.CancelWait <= 0 {
		s.cfg.CancelWait = 30 * time.Second
	}
	s.cond = sync.NewCond(&s.mu)
	s.ctx, s.cancel = context.WithCancel(context.Background())
	jobs, err := s.st.load(s.log)
	if err != nil {
		return nil, err
	}
	s.jobs = jobs
	now := s.clock.Now().UTC()
	var notes []func()
	for _, j := range jobs {
		if j.Running == nil {
			continue
		}
		r := *j.Running
		r.End, r.Outcome, r.Reason = now, OutcomeFailed, "xbind stopped while it ran; its transcript is in the tile's history"
		j.Running = nil
		j.addRun(r)
		j.Updated = now
		if err := s.st.write(j); err != nil {
			s.log.Warn("agent jobs: can't save a job", "job", j.ID, "err", err)
		}
		jj := j.clone()
		notes = append(notes, func() { s.tellEnd(jj, r) })
	}
	for _, n := range notes {
		n()
	}
	return s, nil
}

// Start runs the loop until Close.
func (s *Service) Start() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return
	}
	s.running = true
	s.started = s.clock.Now().UTC()
	go s.loop()
}

// Close stops the loop and waits for it, and a few seconds at most for the
// runs it started to stop following their sessions (one still opening its
// session isn't waited for longer). Runs under way are left to xbind's
// stop: their sessions end with it (their transcripts kept), each stays
// written down, and the next start says how it ended.
func (s *Service) Close() {
	s.cancel()
	s.mu.Lock()
	running := s.running
	s.cond.Broadcast()
	s.mu.Unlock()
	if running {
		<-s.done
	}
	runs := make(chan struct{})
	go func() { s.wg.Wait(); close(runs) }()
	t := s.clock.NewTimer(closeWait)
	defer t.Stop()
	select {
	case <-runs:
	case <-t.C():
	}
}

// Kick makes the loop look at the jobs now.
func (s *Service) Kick() {
	s.mu.Lock()
	s.kicked = true
	s.cond.Broadcast()
	s.mu.Unlock()
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// Settle returns once the loop waits for a timer the clock hasn't reached
// and no run is between its slot and its watch — or ctx ends. For tests.
func (s *Service) Settle(ctx context.Context) error {
	stop := context.AfterFunc(ctx, func() {
		s.mu.Lock()
		s.cond.Broadcast()
		s.mu.Unlock()
	})
	defer stop()
	s.mu.Lock()
	defer s.mu.Unlock()
	for !(s.parked && !s.kicked && s.launches == 0 && s.telling == 0 && (s.parkedAt.IsZero() || s.clock.Now().Before(s.parkedAt))) {
		if err := ctx.Err(); err != nil {
			return err
		}
		s.cond.Wait()
	}
	return nil
}

func (s *Service) loop() {
	defer close(s.done)
	for {
		wake := s.pass()
		now := s.clock.Now()
		if wake.IsZero() || wake.Sub(now) > maxSleep {
			wake = now.Add(maxSleep)
		}
		d := max(wake.Sub(now), 0)
		t := s.clock.NewTimer(d)
		s.mu.Lock()
		s.parked, s.parkedAt = true, now.Add(d)
		s.cond.Broadcast()
		s.mu.Unlock()
		for waiting := true; waiting; {
			select {
			case <-s.ctx.Done():
				t.Stop()
				return
			case <-t.C():
				waiting = false
			case <-s.kick:
				s.mu.Lock()
				waiting = !s.kicked // a hint left over from a kick the last pass covered keeps the timer
				s.mu.Unlock()
				if !waiting {
					t.Stop()
				}
			}
		}
		s.mu.Lock()
		s.parked, s.kicked = false, false // the pass to come covers every kick so far
		s.cond.Broadcast()
		s.mu.Unlock()
	}
}

// pass takes every due time that came, starts what has a slot, and is the
// earliest due time still to come (zero: none).
func (s *Service) pass() time.Time {
	s.mu.Lock()
	now := s.clock.Now().UTC()
	var wake time.Time
	var evs []Event
	var tells []func()
	ids := make([]string, 0, len(s.jobs))
	for id := range s.jobs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		j := s.jobs[id]
		if j.State != StateOn || s.isQueued(id) || s.starting[id] {
			continue // (its run is on its way: judged when it starts)
		}
		due := s.nextDue(j)
		if due.IsZero() {
			continue
		}
		at, trigger := due, TriggerSchedule
		if due.Before(s.started) { // missed while xbind was down: once, spread
			at, trigger = s.started.Add(s.spread(id)), TriggerMissed
		}
		if at.After(now) {
			if wake.IsZero() || at.Before(wake) {
				wake = at
			}
			continue
		}
		// due: judged now — a run that can't start is a skip at once, with
		// its reason; one that can waits for a slot (and is judged again)
		if _, key, why := s.admit(j); why != "" {
			s.cover(j, due, now)
			ev, tell := s.skipLocked(j, Run{Trigger: trigger, Due: due}, key, why, now)
			evs, tells = append(evs, ev), append(tells, tell)
			if n := s.nextDue(j); !n.IsZero() && (wake.IsZero() || n.Before(wake)) {
				wake = n
			}
			continue
		}
		s.queue = append(s.queue, queued{id: id, due: due, trigger: trigger})
	}
	starts := s.slotsLocked()
	s.mu.Unlock()
	s.emit(evs...)
	for _, t := range tells {
		t()
	}
	for _, q := range starts {
		s.launch(q)
	}
	return wake
}

// slotsLocked takes the queued runs that have a slot now, oldest due time
// first (Run now's — no due time — in the order they came).
func (s *Service) slotsLocked() []queued {
	sort.SliceStable(s.queue, func(a, b int) bool {
		da, db := s.queue[a].due, s.queue[b].due
		if da.IsZero() != db.IsZero() {
			return !da.IsZero()
		}
		return da.Before(db)
	})
	var out []queued
	for len(s.queue) > 0 && len(s.active)+s.launches < s.cfg.MaxRunning {
		q := s.queue[0]
		s.queue = s.queue[1:]
		if _, busy := s.active[q.id]; busy {
			continue // (a run of it started meanwhile: the queued one is judged at launch)
		}
		s.launches++
		s.starting[q.id] = true // until runOne has written the run down, or skipped it: no pass takes this due time again
		out = append(out, q)
	}
	return out
}

func (s *Service) isQueued(id string) bool {
	for _, q := range s.queue {
		if q.id == id {
			return true
		}
	}
	return false
}

// nextDue is j's next due time after what it has covered (zero: none, or a
// cadence that no longer reads).
func (s *Service) nextDue(j *Job) time.Time {
	if j.State != StateOn {
		return time.Time{}
	}
	c, err := ParseCadence(j.Cadence, j.Timezone, s.loc, s.min)
	if err != nil {
		return time.Time{}
	}
	from := j.Covered
	if j.Enabled.After(from) {
		from = j.Enabled
	}
	return c.Next(from)
}

// cover marks every due time of j up to now taken: Covered becomes the
// latest due time that has passed — one run for all of them, and the next
// due time stays on the cadence (an @every job keeps its own minutes).
func (s *Service) cover(j *Job, due, now time.Time) {
	c, err := ParseCadence(j.Cadence, j.Timezone, s.loc, s.min)
	t := due
	if err == nil {
		for i := 0; i < 200000; i++ {
			n := c.Next(t)
			if n.IsZero() || n.After(now) {
				break
			}
			t = n
		}
	}
	if t.After(now) || t.IsZero() {
		t = now
	}
	if t.After(j.Covered) {
		j.Covered = t
	}
}

// spread is a job's offset into missedSpread (scaled with a test's
// MinEvery): its own, so many missed jobs don't start at once.
func (s *Service) spread(id string) time.Duration {
	w := missedSpread
	if s.min < MinEvery { // a test xbind: as short as its cadences
		w = s.min / 2
	}
	if w <= 0 {
		return 0
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(id))
	return time.Duration(h.Sum64() % uint64(w))
}

// skipLocked records a skipped due time with its reason. Three in a row
// for the same reason switch the job off, and its owner is told, once
// (tell, called after s.mu is let go). The workspace's switch being off
// never counts toward that: its jobs wait for it. ev: the change to tell.
func (s *Service) skipLocked(j *Job, r Run, key, why string, now time.Time) (ev Event, tell func()) {
	r.ID, r.Start, r.End, r.Outcome, r.Reason = newID(), now, now, OutcomeSkipped, clip(why, MaxReason)
	j.addRun(r)
	switch {
	case key == keySwitch || r.Trigger == TriggerNow:
	case key == j.SkipKey:
		j.Skips++
	default:
		j.SkipKey, j.Skips = key, 1
	}
	off := j.State == StateOn && j.Skips >= skipsToOff && key != keySwitch
	if off {
		j.State, j.OffWhy = StateOff, why
		j.Skips, j.SkipKey = 0, ""
	}
	j.Updated = now
	s.save(j)
	s.log.Info("agent job skipped", "job", j.ID, "tile", j.Tile, "owner", j.Owner, "why", why, "switchedOff", off)
	tell = func() {}
	if off && s.env.Notify != nil {
		owner, name, tile, id := j.Owner, j.Name, j.Tile, j.ID
		tell = func() {
			s.env.Notify(Notice{User: owner, Tile: tile, Job: id, JobName: name, Title: "Scheduled job switched off — " + baseOf(tile),
				Body: clip(name+": skipped three times in a row — "+why, 300), Link: "agent-jobs/" + id, Collapse: "agent-job:" + id + ":off"})
		}
	}
	return Event{Op: "changed", ID: j.ID, Tile: j.Tile, Owner: j.Owner, State: j.State}, tell
}

// save writes j's file; a failure is said in xbind's log (the job goes on
// in memory, and the next change tries again).
func (s *Service) save(j *Job) {
	if err := s.st.write(j); err != nil {
		s.log.Error("agent jobs: can't save a job", "job", j.ID, "err", err)
	}
}

func (s *Service) emit(evs ...Event) {
	if s.env.Changed == nil {
		return
	}
	for _, e := range evs {
		s.env.Changed(e)
	}
}

// IsRun reports whether session is the session of a job's run in this
// process (its own events push nothing of their own: the run sends one) —
// from its open until the session is gone, not only while its run is under
// way: the run is over when its watch reads the turn's end from the
// session's log, and the session's pump hands that end to the push hook
// only after the log's readers can see it (term's logOne). Asked while the
// run was over, that end pushed "Agent finished" beside the run's own.
func (s *Service) IsRun(session string) bool {
	if session == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.runSes[session]
}

// releaseWhenGone forgets sid as a run's session once the session is gone:
// its pump has ended, and with it everything it publishes (term closes a
// session's done after its last event, and drops the session after that).
// Never waits: a session still ending is waited for on its own.
func (s *Service) releaseWhenGone(sid string) {
	if sid == "" {
		return
	}
	release := func() {
		s.mu.Lock()
		delete(s.runSes, sid)
		s.mu.Unlock()
	}
	_, done, err := s.env.Sessions.AgentWait(sid)
	if err != nil { // gone already
		release()
		return
	}
	select {
	case <-done:
		release()
	default:
		go func() {
			select {
			case <-done:
			case <-s.ctx.Done(): // xbind stops: its sessions end with it
			}
			release()
		}()
	}
}

func newID() string { return util.RandomToken(8) }

// baseOf names a tile in a notification: its last path element.
func baseOf(tile string) string { return filepath.Base(tile) }
