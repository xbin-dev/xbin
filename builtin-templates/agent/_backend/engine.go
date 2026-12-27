// engine.go — what moves runs forward.
//
// One in-process ACTOR per run that has work: a goroutine that loops "pass"
// (actor.go) until the run parks, then exits. Everything that could give a
// run work — an HTTP input written to the inbox, a subagent settling, a timer
// — commits its row and then calls Poke. There is no dispatcher query on a
// clock and no ticker anywhere: a run that needs nothing costs nothing, and a
// run that needs something is started by the event that made it so.
//
// Ownership. Exactly one process drives runs: the one holding an exclusive
// flock on "<db>.engine" (owner.go). A blue/green swap boots the new process
// while the old still serves; the new one answers HTTP at once (handlers only
// write inbox rows) and its engine blocks on the lock — blocking, not polling —
// until the old process exits, then takes over within milliseconds. A crash
// hands over the same way: the kernel drops the lock with the process. Every
// actor transaction also checks the engine epoch the owner bumped at takeover,
// so even a lock that does not work cannot let two engines write.
package main

import (
	"context"
	"errors"
	"os"
	"sync"
	"time"
)

// Cancellation causes. A step cancelled for a handoff writes nothing — the
// successor re-issues it; interrupt and cancel are recorded by the pass that
// consumes their inbox row.
var (
	errHandoff   = errors.New("handoff: the backend is being replaced")
	errFenced    = errors.New("another engine owns this database")
	errInterrupt = errors.New("interrupted by the owner")
	errCancel    = errors.New("cancelled")
)

type actor struct {
	id    int64
	dirty bool
	// cancel aborts the step in flight (a model call, a tool batch).
	cancel context.CancelCauseFunc
	// idleBefore: the turn the pass starts comes from rest or from a wait
	// for a person, and this is the run as the pass found it — its last
	// turn's start, not this one's; the turn's first step judges the idle
	// compaction by it (idle_compact.go).
	idleBefore *Run
}

type Engine struct {
	db  *DB
	ag  *Agent
	llm LLM

	gate *llmGate
	hub  *eventHub

	// titling: conversations being named right now (title.go)
	titleMu sync.Mutex
	titling map[int64]bool
	// bg: the titler's goroutines (title.go), which Shutdown waits for like
	// actors: their write lands before the database closes, never after
	bg sync.WaitGroup
	// clearing: the takeover's clearing of the last owner's wake jobs
	// (owner.go clearWakeJobs), which Shutdown waits for before it leaves
	// its own — a delete of the clearing's landing after the exit's
	// registration left a process stopped right after its takeover no way
	// back. Once closing is set it sends nothing more, so the wait is one
	// cron call's (cronCallTimeout) at most.
	clearing sync.WaitGroup
	// hkills: the kills of coding agents' commands under way (harness_pipe.go
	// pipeKill), each from its Kill to its DELETE's answer: Shutdown waits
	// for them (bounded), and once closing they delete at once.
	hkills killCount

	// replayRuns: runs whose provider refused the plain reasoning sent back
	// (llm_effort.go); under replayMu
	replayMu   sync.Mutex
	replayRuns map[int64]map[string]*runReplay // run → Via → its state

	// treeSeen: what each root's summary last said of the runs below it
	// (events.go withTreeWaitLive, D198)
	treeMu   sync.Mutex
	treeSeen map[int64]treeWait
	// rowClock: when a root's row last went out for what it is at (last_said.go)
	rowClock rowClock
	// judging: turns being judged right now (judge.go, D198; under titleMu)
	judging map[int64]bool
	gen     string // this process: event cursors, the row marker old binaries respect

	lockPath string
	lockFile *os.File

	base       context.Context
	cancelBase context.CancelCauseFunc
	closingCh  chan struct{}

	mu       sync.Mutex
	owned    bool
	closing  bool
	epoch    int64
	actors   map[int64]*actor
	timers   map[int64]*time.Timer
	idle     map[int64]*idleTimer      // a resting run's idle mark while this process is up (idle_compact.go): holds nothing up
	jobWatch map[int64]*jobWatch       // a sleeping run's watcher over its sandbox jobs (sandbox_wait.go)
	delivery map[int64][]chan struct{} // inbox id → closed when consumed
	drafts   map[int64]*draft
	harness  map[int64]*hsess      // the coding agents this process drives (harness_engine.go)
	guided   map[int64]*hGuided    // the guided sign-ins under way here (harness_guided.go)
	hlocks   map[int64]*sync.Mutex // a harness run's start lock (ensureHarness)
	hretry   map[int64]int         // a takeover's unanswered attaches in a row (resumeHarness)
	idleCh   chan struct{}         // closed when the last actor exits during shutdown

	undoLearning sync.Map // run → true: its model's window is being read for what an undo comes to (undo_compact.go)

	wf workflowSet // the workflows open here (workflow_pass.go, workflow_view.go)

	hretrying sync.Map // run → struct{}: hretry's runs, read without e.mu (reattaching: inside transactions)

	legacyTimer *time.Timer
	hbrake      *time.Timer // a person's partition: the look at the halt while a coding agent works (harness_partition.go)
	hold        holder

	// The project worker, its jobs and the owner loops (project_worker.go):
	// joined (bounded) by Shutdown, so none outlives the engine; loopMode is
	// the process's mode as the owner loops were started under.
	projWG   sync.WaitGroup
	loopMode agentMode
	// settleLooked is closed once the settle loop's first look at takeover
	// (settleRecover) is over: a test plants what that look would act on
	// only after it, not while it may run (project_settle.go).
	settleLooked     chan struct{}
	settleLookedOnce sync.Once

	// consumers: every adapter's event consumer (hsess.consume), also one
	// whose session was forgotten or replaced — it drains on until its
	// adapter's output ends, reading the process's mode as it goes. Nothing
	// here waits for them (an adapter outlives a handoff); a test that
	// changes the process's mode afterwards does (settleHarnesses).
	consumers sync.WaitGroup

	// A host's engine over team (hosted_engine.go): its own epoch key, the
	// conversations it may drive, its own wake-up at exit. Zero on every
	// other engine, which then behaves exactly as before.
	epochKey string                               // "" = "engine_epoch"
	scope    func(id int64) bool                  // nil = every run
	wake     func()                               // nil = ag.leaveWakeUp(db)
	keep     *Agent                               // whose way back the hold and takeover keep (resume_keep.go): ag; a host engine's, the partition's
	decorate func(r *Run, summary map[string]any) // nil = a run's summary as it is (publishRun)

	// Test seams.
	now       func() time.Time
	onTakeup  func()                                     // called after takeover (tests)
	readEpoch func(q queryer, key string) (int64, error) // nil = readEpoch (epoch.go)
	effortFn  func(model string) *effortRec              // nil = the provider's list says (llm_effort.go)
}

// epochName is the settings key of this engine's epoch.
func (e *Engine) epochName() string {
	if e.epochKey != "" {
		return e.epochKey
	}
	return "engine_epoch"
}

// chat is a model call: e.llm's, once nothing refuses it (llmRefuseHooks).
func (e *Engine) chat(ctx context.Context, req LLMRequest, onEvent func(LLMEvent)) (LLMReply, error) {
	for _, f := range llmRefuseHooks {
		if err := f(req); err != nil {
			return LLMReply{}, err
		}
	}
	if err := e.analysisAdmit(req); err != nil { // an analysis's ceiling of calls and tokens (trace_analyses.go, D356)
		return LLMReply{}, err
	}
	e.replayOf(&req) // what the run remembers of its provider refusing reasoning sent back (llm_effort.go)
	if req.Trace == nil {
		req.Trace = e.traceFor(req.Run, req.Purpose) // the trace of its request (trace_capture.go, D354)
	}
	reply, err := e.llm.Chat(ctx, req, onEvent)
	e.analysisSpent(req, reply, err) // counted against its analysis's ceiling (trace_analyses.go)
	if err == nil {
		e.replayLearn(req, reply)
	}
	if p, _ := ctx.Value(traceKeyOut{}).(*string); p != nil {
		*p = reply.trace.keyOf()
	}
	return reply, err
}

func newEngine(db *DB, ag *Agent, llm LLM, lockPath string) *Engine {
	base, cancel := context.WithCancelCause(context.Background())
	e := &Engine{
		db: db, ag: ag, llm: llm, lockPath: lockPath,
		gen:  generationID(),
		base: base, cancelBase: cancel, closingCh: make(chan struct{}),
		actors: map[int64]*actor{}, timers: map[int64]*time.Timer{}, idle: map[int64]*idleTimer{}, jobWatch: map[int64]*jobWatch{},
		delivery: map[int64][]chan struct{}{}, drafts: map[int64]*draft{}, harness: map[int64]*hsess{},
		settleLooked: make(chan struct{}),
		titling:      map[int64]bool{},
		now:          time.Now,
		keep:         ag,
	}
	e.gate = newLLMGate(gateLimit(parseConfig(db.getSetting("config"))))
	e.hub = newEventHub(e.gen)
	if ag != nil {
		ag.eng = e
	}
	return e
}

func (e *Engine) unix() int64 { return e.now().Unix() }

// Start acquires ownership in the background and takes over when it has it.
func (e *Engine) Start() {
	go func() {
		if err := e.acquireLock(); err != nil {
			logf("engine lock unavailable (%v) — relying on the epoch fence alone", err)
		}
		e.takeOver()
	}()
}

// takeOver makes this process the owner: bump the epoch (fencing any other
// engine), then find every run with something to do. Recovery is one pass,
// not a loop: after this, only events move runs.
func (e *Engine) takeOver() {
	e.mu.Lock()
	if e.closing {
		e.mu.Unlock()
		return
	}
	e.mu.Unlock()
	var epoch int64
	err := retryEpochRead(func() error { // a failed read is tried again, never taken for 0 (epoch.go)
		return e.db.Tx(func(t *DB) error {
			ep, err := e.epochIn(t.q)
			if err != nil {
				return err
			}
			epoch = ep + 1
			return t.putSetting(e.epochName(), itoa(epoch))
		})
	})
	if err != nil {
		logf("engine takeover failed: %v", err)
		return
	}
	e.mu.Lock()
	e.owned, e.epoch = true, epoch
	clear := e.ag != nil && !e.closing
	if clear {
		e.clearing.Add(1) // under e.mu, before closing can be set: Shutdown's wait sees it
	}
	e.mu.Unlock()
	if e.ag != nil {
		if clear {
			go func() {
				defer e.clearing.Done()
				if e.ag.clearWakeJobs(e.isClosing) {
					e.keep.wakeKeepReady() // a person's partition keeps them from now on (resume_keep.go)
				}
			}()
		}
		go e.sweepSigninExecs(nowMs()) // sign-in execs an earlier process left (harness_guided.go)
		e.startProjects()              // the project worker and the owner loops (project_worker.go)
	}
	e.recover()
	outboxKick() // replies the previous owner wrote after our streams connected
	if e.onTakeup != nil {
		e.onTakeup()
	}
}

// recover pokes every run that may have something to do. The pass decides;
// a run that turns out to need nothing (a future wake) arms its timer and
// its actor exits at once.
func (e *Engine) recover() {
	e.mu.Lock()
	owned, closing := e.owned, e.closing
	e.mu.Unlock()
	if !owned || closing {
		return
	}
	// Runs an old (pre-engine) process still drives: leave them until its
	// leases lapse, then look once more (one timer, first upgrade only).
	busy, until := e.db.legacyLeaseLive(e.leaseMark())
	skip := map[int64]bool{}
	for _, id := range busy {
		skip[id] = true
	}
	if until > 0 {
		d := time.Until(time.Unix(until+1, 0))
		e.mu.Lock()
		if e.legacyTimer == nil && !e.closing {
			e.legacyTimer = time.AfterFunc(d, func() {
				e.mu.Lock()
				e.legacyTimer = nil
				e.mu.Unlock()
				e.db.adoptLegacy(false)
				e.recover()
			})
		}
		e.mu.Unlock()
	}
	ids := scanIDs(e.db.q.Query(`
		SELECT id FROM runs WHERE status IN ('running','queued','blocked','awaiting','sleeping')
		UNION SELECT DISTINCT run_id FROM inbox WHERE delivered_at=0
		UNION SELECT DISTINCT parent_id FROM links WHERE state<>'running' AND delivered=0
		UNION ` + harnessRecoverSQL))
	for _, id := range ids {
		if !skip[id] {
			e.Poke(id)
		}
	}
}

// Poke asks for a pass over a run. Cheap and idempotent; call it AFTER the
// write that gave the run work has committed (DB.AfterCommit).
func (e *Engine) Poke(id int64) {
	if id == 0 {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closing || !e.owned {
		return // the owner (this process later, or the successor) recovers it
	}
	if a := e.actors[id]; a != nil {
		a.dirty = true
		return
	}
	a := &actor{id: id, dirty: true}
	e.actors[id] = a
	e.updateHoldLocked()
	go e.runActor(a)
}

// runActor loops passes while the run keeps getting work. The exit check and
// the map delete happen under the same lock Poke takes, so a poke can never
// fall between "nothing to do" and "gone" and be lost.
func (e *Engine) runActor(a *actor) {
	defer func() {
		if r := recover(); r != nil {
			logf("run #%d: engine panic: %v", a.id, r)
			e.mu.Lock()
			delete(e.actors, a.id)
			e.afterActorExitLocked()
			e.mu.Unlock()
		}
	}()
	if e.scope == nil || e.scope(a.id) { // a host's engine marks only what it may drive (pass checks each time)
		e.markDriving(a.id)
	}
	for {
		e.mu.Lock()
		if !a.dirty || e.closing {
			delete(e.actors, a.id)
			e.afterActorExitLocked()
			closing := e.closing
			if !closing {
				e.bg.Add(1) // before closing is set: who waits for the engine's end waits for this too
			}
			e.mu.Unlock()
			if !closing {
				defer e.bg.Done()
				e.idleArm(a.id) // its idle mark, while this process is up (idle_compact.go)
			}
			return
		}
		a.dirty = false
		e.mu.Unlock()
		e.pass(a)
	}
}

func (e *Engine) afterActorExitLocked() {
	if e.closing && len(e.actors) == 0 && e.idleCh != nil {
		close(e.idleCh)
		e.idleCh = nil
	}
	e.updateHoldLocked()
}

func (e *Engine) isClosing() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.closing
}

// setStepCancel records (or clears) the cancel func of the step in flight.
func (e *Engine) setStepCancel(id int64, c context.CancelCauseFunc) {
	e.mu.Lock()
	if a := e.actors[id]; a != nil {
		a.cancel = c
	}
	e.mu.Unlock()
}

// Signal aborts a run's step in flight (interrupt, cancel). The row that says
// why is already committed; the pass that follows consumes it.
func (e *Engine) Signal(id int64, cause error) {
	e.mu.Lock()
	var c context.CancelCauseFunc
	if a := e.actors[id]; a != nil {
		c = a.cancel
		a.dirty = true
	}
	e.mu.Unlock()
	if c != nil {
		c(cause)
	}
	e.Poke(id)
}

// fenced runs fn in one transaction that first proves this engine still owns
// the database. With _txlock=immediate the check and the writes are atomic
// against any other process. Only an epoch that was read and differs fences
// this engine out: a read that fails tries the transaction again (fn hasn't
// run), and one that keeps failing is returned, nothing written (epoch.go).
func (e *Engine) fenced(fn func(t *DB) error) error {
	err := retryEpochRead(func() error {
		return e.db.Tx(func(t *DB) error {
			ep, err := e.epochIn(t.q)
			if err != nil {
				return err
			}
			e.mu.Lock()
			mine := e.epoch
			e.mu.Unlock()
			if ep != mine {
				e.lostOwnership()
				return errFenced
			}
			return fn(t)
		})
	})
	var re *epochReadError
	if errors.As(err, &re) {
		logf("an engine write was dropped: %v (tried %d times; this engine still owns the database)", err, epochReadTries)
	}
	return err
}

// lostOwnership stops this engine: another one bumped the epoch, so the lock
// did not keep us apart and nothing we write can be trusted any more.
func (e *Engine) lostOwnership() {
	e.mu.Lock()
	if e.closing || !e.owned {
		e.mu.Unlock()
		return
	}
	e.owned = false
	e.mu.Unlock()
	logf("another engine took over this database — this one stops driving runs")
	e.letHarnessesGo()
	e.cancelBase(errFenced)
}

// --- timers ---------------------------------------------------------------

// armTimer pokes a run at a unix time (a yield's wake, the earliest subagent
// deadline). One timer per run; re-arming replaces it. A time already past
// pokes at once.
func (e *Engine) armTimer(id int64, at int64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closing {
		return
	}
	if t := e.timers[id]; t != nil {
		t.Stop()
	}
	d := time.Until(time.Unix(at, 0))
	if at <= e.unix() {
		d = 0
	}
	e.timers[id] = time.AfterFunc(d, func() {
		e.mu.Lock()
		delete(e.timers, id)
		e.updateHoldLocked()
		e.mu.Unlock()
		e.Poke(id)
	})
	e.updateHoldLocked()
}

func (e *Engine) disarmTimer(id int64) {
	e.mu.Lock()
	if t := e.timers[id]; t != nil {
		t.Stop()
		delete(e.timers, id)
		e.updateHoldLocked()
	}
	e.mu.Unlock()
}

// --- inbox delivery waiters (compact) ------------------------------------

// waitDelivered blocks until an inbox row this process queued is consumed, or
// the timeout. Event-driven: the consuming pass closes the channel.
func (e *Engine) waitDelivered(inboxID int64, timeout time.Duration) bool {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return e.waitConsumed(ctx, inboxID)
}

// waitConsumed is waitDelivered until ctx ends. A row the pass consumed
// before the wait began — the pass ran first, as on a loaded machine — is
// read from the table: once, after the waiter is in place, so a consume is
// either seen there or closes the channel (it once waited the whole bound:
// POST /compact answered 202 for a compaction already done).
func (e *Engine) waitConsumed(ctx context.Context, inboxID int64) bool {
	ch := make(chan struct{})
	e.mu.Lock()
	e.delivery[inboxID] = append(e.delivery[inboxID], ch)
	e.mu.Unlock()
	defer e.dropWaiter(inboxID, ch)
	if e.db.consumed(inboxID) {
		return true
	}
	select {
	case <-ch:
		return true
	case <-ctx.Done():
		return false
	case <-e.closingCh:
		return false
	}
}

// dropWaiter forgets a waiter that is still listed (its wait ended first).
func (e *Engine) dropWaiter(inboxID int64, ch chan struct{}) {
	e.mu.Lock()
	defer e.mu.Unlock()
	chs := e.delivery[inboxID]
	for i, c := range chs {
		if c == ch {
			chs = append(chs[:i], chs[i+1:]...)
			break
		}
	}
	if len(chs) == 0 {
		delete(e.delivery, inboxID)
	} else {
		e.delivery[inboxID] = chs
	}
}

func (e *Engine) delivered(inboxID int64) {
	e.mu.Lock()
	chs := e.delivery[inboxID]
	delete(e.delivery, inboxID)
	e.mu.Unlock()
	for _, c := range chs {
		close(c)
	}
}

// --- shutdown ---------------------------------------------------------------

// BeginShutdown stops everything at once: no new passes, every step in
// flight cancelled with cause handoff (so nothing is written for it), the
// live streams told to reconnect. Idempotent.
func (e *Engine) BeginShutdown() {
	e.mu.Lock()
	if e.closing {
		e.mu.Unlock()
		return
	}
	e.closing = true
	close(e.closingCh)
	for id, t := range e.timers {
		t.Stop()
		delete(e.timers, id)
	}
	for id, t := range e.idle {
		t.t.Stop()
		delete(e.idle, id)
	}
	if e.legacyTimer != nil {
		e.legacyTimer.Stop()
	}
	if len(e.actors) > 0 {
		e.idleCh = make(chan struct{})
	}
	e.mu.Unlock()
	e.stopRestingCreds() // a person's partition: none resting with a saved sign-in outlives it (harness_engine.go)
	e.stopProjects()     // the project worker and the owner loops (project_worker.go)
	e.letHarnessesGo()   // the successor attaches to the rest: never killed here
	e.cancelBase(errHandoff)
	e.hub.closeAll()
	e.hold.stop()
}

// Shutdown is BeginShutdown plus: wait (bounded) for the actors to unwind,
// leave a wake-up behind if work is pending with no successor to take it,
// and drop the lock so a successor takes over the moment we exit.
func (e *Engine) Shutdown(wait time.Duration) {
	e.BeginShutdown()
	e.mu.Lock()
	idle := e.idleCh
	owned := e.owned
	e.mu.Unlock()
	if idle != nil {
		t := time.NewTimer(wait)
		select {
		case <-idle:
		case <-t.C:
		}
		t.Stop()
	}
	e.waitProjects(wait)
	waitGroupFor(&e.bg, wait)
	e.hkills.wait(wait) // a coding agent stopped just now: deleted before the exit, not left running (harness_pipe.go)
	if s := traceStoreOf(e.db); s != nil {
		s.flush(2 * time.Second) // the trace of the last calls (trace_store.go)
	}
	e.clearing.Wait() // the takeover's clearing is over: none of its deletes lands after the way back below
	if owned && e.wake != nil {
		e.wake() // a host's engine (hosted_engine.go)
	} else if owned && e.ag != nil {
		e.ag.leaveWakeUp(e.db) // resume_mode.go: today's rule, or a person's partition's
	}
	e.releaseLock()
}

// hasWork reports runs that need the engine without a human doing anything.
func (d *DB) hasWork() bool {
	var n int
	_ = d.q.QueryRow(`SELECT
		(SELECT count(*) FROM runs WHERE status IN ('running','queued','blocked','awaiting','sleeping'))
		+ (SELECT count(*) FROM inbox i WHERE i.delivered_at=0 AND ` + d.gateHeld() + `) -- a task parked for a person (project_gate.go)
		+ ` + harnessWorkSQL).Scan(&n)
	return n > 0 || d.projectsWork() // the project worker's jobs (project_worker.go)
}

// --- the row marker old binaries respect -----------------------------------

// leaseMark is written into runs.lease_owner when an actor starts on a run.
// The engine does not use leases; a PRE-engine binary sharing the file during
// the first upgrade does, and a live-looking lease is what stops it driving a
// run this engine owns. One write per actor, never renewed, never cleared (it
// lapses; engines ignore "engine:" marks).
func (e *Engine) leaseMark() string { return "engine:" + e.gen }

func (e *Engine) markDriving(id int64) {
	_, _ = e.db.q.Exec(`UPDATE runs SET lease_owner=?, lease_until=? WHERE id=?`, e.leaseMark(), e.unix()+3600, id)
}
