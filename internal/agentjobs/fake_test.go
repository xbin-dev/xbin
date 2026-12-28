package agentjobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/term"
	"github.com/xbin-dev/xbin/internal/users"
)

// --- a clock that moves only when told --------------------------------------

type fakeClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*fakeTimer
}

func newClock(t time.Time) *fakeClock { return &fakeClock{now: t} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) NewTimer(d time.Duration) Timer {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &fakeTimer{c: c, at: c.now.Add(d), ch: make(chan time.Time, 1)}
	if d <= 0 {
		t.done = true
		t.ch <- c.now
		return t
	}
	c.timers = append(c.timers, t)
	return t
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	keep := c.timers[:0]
	for _, t := range c.timers {
		if t.done {
			continue
		}
		if !t.at.After(c.now) {
			t.done = true
			t.ch <- c.now
			continue
		}
		keep = append(keep, t)
	}
	c.timers = keep
}

type fakeTimer struct {
	c    *fakeClock
	at   time.Time
	ch   chan time.Time
	done bool
}

func (t *fakeTimer) C() <-chan time.Time { return t.ch }
func (t *fakeTimer) Stop() bool {
	t.c.mu.Lock()
	defer t.c.mu.Unlock()
	was := !t.done
	t.done = true
	return was
}

// --- the term manager as a run sees it ------------------------------------------

type fakeSession struct {
	id       string
	open     term.AgentOpen
	p        auth.Principal
	prompt   agent.Prompt
	log      []agent.Event
	next     chan struct{}
	done     chan struct{}
	ended    bool
	pending  int
	cancels  int
	killed   bool
	prompted chan struct{}
}

type fakeSessions struct {
	mu        sync.Mutex
	n         int
	sessions  map[string]*fakeSession
	order     []string
	openErr   error
	promptErr error
	// onCancel: what a cancel does (nil: the turn ends cancelled)
	onCancel func(id string)
	// asyncKill: a kill only asks the session to end, as term's does (its
	// pump ends later, publishing what it logged first); gone ends it
	asyncKill bool
	// onPrompt: what the agent does as its prompt is taken, before
	// AgentPromptWith returns (a turn that ends at once)
	onPrompt func(id string)
}

func newSessions() *fakeSessions { return &fakeSessions{sessions: map[string]*fakeSession{}} }

func (f *fakeSessions) OpenAgentWith(p auth.Principal, a term.AgentOpen) (term.SessionInfo, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.openErr != nil {
		return term.SessionInfo{}, 403, f.openErr
	}
	f.n++
	id := fmt.Sprintf("s%d", f.n)
	f.sessions[id] = &fakeSession{id: id, open: a, p: p, next: make(chan struct{}), done: make(chan struct{}), prompted: make(chan struct{})}
	f.order = append(f.order, id)
	return term.SessionInfo{ID: id, Cwd: a.Cwd, Provider: a.Provider, Mode: a.Mode, Job: a.Job}, 200, nil
}

func (f *fakeSessions) AgentPromptWith(ctx context.Context, id string, p agent.Prompt) (uint64, error) {
	f.mu.Lock()
	s := f.sessions[id]
	if s == nil {
		f.mu.Unlock()
		return 0, term.ErrNoSession
	}
	if f.promptErr != nil {
		f.mu.Unlock()
		return 0, f.promptErr
	}
	s.prompt = p
	close(s.prompted)
	f.appendLocked(s, agent.EvMessageDelta, map[string]any{"role": "user", "text": p.Text, "from": p.From})
	on := f.onPrompt
	f.mu.Unlock()
	if on != nil {
		on(id)
	}
	return 1, nil
}

func (f *fakeSessions) appendLocked(s *fakeSession, typ string, data any) {
	raw, _ := json.Marshal(data)
	s.log = append(s.log, agent.Event{Seq: uint64(len(s.log) + 1), Type: typ, Data: raw})
	close(s.next)
	s.next = make(chan struct{})
}

func (f *fakeSessions) AgentWait(id string) (<-chan struct{}, <-chan struct{}, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.sessions[id]
	if s == nil {
		return nil, nil, term.ErrNoSession
	}
	return s.next, s.done, nil
}

func (f *fakeSessions) AgentEvents(id string, since uint64) ([]agent.Event, uint64, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.sessions[id]
	if s == nil {
		return nil, 0, false, term.ErrNoSession
	}
	if since >= uint64(len(s.log)) {
		return nil, since, false, nil
	}
	evs := append([]agent.Event(nil), s.log[since:]...)
	return evs, uint64(len(s.log)), false, nil
}

func (f *fakeSessions) Info(id string) (term.SessionInfo, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.sessions[id]
	if s == nil || s.ended {
		return term.SessionInfo{}, false
	}
	return term.SessionInfo{ID: id, Pending: s.pending}, true
}

func (f *fakeSessions) AgentCancel(id string) error {
	f.mu.Lock()
	s := f.sessions[id]
	if s == nil {
		f.mu.Unlock()
		return term.ErrNoSession
	}
	s.cancels++
	on := f.onCancel
	if on == nil {
		f.appendLocked(s, agent.EvTurnEnd, map[string]any{"turn": 1, "stopReason": "cancelled"})
	}
	f.mu.Unlock()
	if on != nil {
		on(id)
	}
	return nil
}

func (f *fakeSessions) Kill(id string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.sessions[id]
	if s == nil || s.ended {
		return false
	}
	s.killed = true
	if f.asyncKill {
		return true
	}
	s.ended = true
	close(s.done)
	return true
}

// gone ends a killed session (asyncKill): its pump is over.
func (f *fakeSessions) gone(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s := f.sessions[id]; !s.ended {
		s.ended = true
		close(s.done)
	}
}

// say, ask, answer, end: what the session's agent does.
func (f *fakeSessions) emit(id, typ string, data any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.appendLocked(f.sessions[id], typ, data)
}
func (f *fakeSessions) say(id, text string) {
	f.emit(id, agent.EvMessageDelta, map[string]any{"role": "agent", "text": text})
}
func (f *fakeSessions) tool(id string) {
	f.emit(id, agent.EvToolCall, map[string]any{"id": "t1", "title": "run", "kind": "execute"})
}
func (f *fakeSessions) ask(id string) {
	f.mu.Lock()
	f.sessions[id].pending = 1
	f.mu.Unlock()
	f.emit(id, agent.EvPermissionRequest, map[string]any{"pid": "p1"})
}
func (f *fakeSessions) answer(id string) {
	f.mu.Lock()
	f.sessions[id].pending = 0
	f.mu.Unlock()
	f.emit(id, agent.EvPermissionResolved, map[string]any{"pid": "p1", "optionId": "once"})
}
func (f *fakeSessions) end(id, reason, errText string) {
	d := map[string]any{"turn": 1, "stopReason": reason}
	if errText != "" {
		d["error"] = errText
	}
	f.emit(id, agent.EvTurnEnd, d)
}

// crash ends a session with no turn end.
func (f *fakeSessions) crash(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.sessions[id]
	s.ended = true
	close(s.done)
}

// get is a copy of session id, read under the fake's lock.
func (f *fakeSessions) get(id string) fakeSession {
	f.mu.Lock()
	defer f.mu.Unlock()
	return *f.sessions[id]
}

func (f *fakeSessions) opened() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.order...)
}

// --- the rest of xbind ----------------------------------------------------------

type push struct {
	user, title, body, link, collapse string
	n                                 Notice // the whole notice (its tile, job and needs: the inbox row's)
}

type world struct {
	mu       sync.Mutex
	people   map[string]*users.User // id → account (nil: gone)
	tiles    map[string]string      // tile → why not ("" fine)
	on       bool
	xbinWhy  string
	pushes   []push
	stands   map[string]Notice // collapse → what the owner has in front of them: told, and not said done since
	holdPush chan struct{}     // while set, a push waits on it before it is recorded
	events   []Event
	switchOn func() bool
}

func newWorld() *world {
	w := &world{
		people: map[string]*users.User{
			"alice": {ID: "alice", Role: "user", Tiles: map[string]string{"apps/cal": users.LevelTerminal, "apps/b": users.LevelTerminal, "apps/c": users.LevelTerminal, "apps/d": users.LevelTerminal, "apps/e": users.LevelTerminal, "apps/f": users.LevelTerminal}},
			"bob":   {ID: "bob", Role: "user", Tiles: map[string]string{"apps/cal": users.LevelRead}},
		},
		tiles: map[string]string{"apps/cal": "", "apps/b": "", "apps/c": "", "apps/d": "", "apps/e": "", "apps/f": ""},
		on:    true,
	}
	return w
}

func (w *world) env(ses Sessions) Env {
	return Env{
		Principal: func(user string) (auth.Principal, bool) {
			w.mu.Lock()
			defer w.mu.Unlock()
			u := w.people[user]
			if u == nil || u.Disabled {
				return auth.Principal{}, false
			}
			c := *u
			return auth.Principal{UserID: user, User: &c, Via: auth.ViaScheduled}, true
		},
		Tile: func(tile string) string {
			w.mu.Lock()
			defer w.mu.Unlock()
			why, ok := w.tiles[tile]
			if !ok {
				return "the tile " + tile + " no longer exists"
			}
			return why
		},
		On: func() bool {
			w.mu.Lock()
			defer w.mu.Unlock()
			return w.on
		},
		XbinWhyNot: func(p auth.Principal, tile string) string {
			w.mu.Lock()
			defer w.mu.Unlock()
			return w.xbinWhy
		},
		Sessions: ses,
		Notify: func(n Notice) {
			w.mu.Lock()
			hold := w.holdPush
			w.mu.Unlock()
			if hold != nil {
				<-hold // a test holds the owner's telling (TestSettleWaitsForTheTelling)
			}
			w.mu.Lock()
			defer w.mu.Unlock()
			w.pushes = append(w.pushes, push{n.User, n.Title, n.Body, n.Link, n.Collapse, n})
			if w.stands == nil {
				w.stands = map[string]Notice{}
			}
			w.stands[n.Collapse] = n
		},
		Done: func(user, tile, job, ref string, all bool) {
			w.mu.Lock()
			defer w.mu.Unlock()
			for k, n := range w.stands {
				if n.User == user && n.Tile == tile && n.Job == job && (all || ref == k || ref == "" && !n.Quiet) {
					delete(w.stands, k)
				}
			}
		},
		Changed: func(e Event) {
			w.mu.Lock()
			defer w.mu.Unlock()
			w.events = append(w.events, e)
		},
	}
}

func (w *world) set(fn func(w *world)) {
	w.mu.Lock()
	defer w.mu.Unlock()
	fn(w)
}

func (w *world) pushList() []push {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]push(nil), w.pushes...)
}

// standing is what the owner has in front of them, titles sorted, quiet ones
// in brackets.
func (w *world) standing() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []string
	for _, n := range w.stands {
		if n.Quiet {
			out = append(out, "("+n.Title+")")
		} else {
			out = append(out, n.Title)
		}
	}
	slices.Sort(out)
	return strings.Join(out, "; ")
}

// --- the rig ---------------------------------------------------------------------

type rig struct {
	t    *testing.T
	root string
	clk  *fakeClock
	ses  *fakeSessions
	w    *world
	s    *Service
	max  int
}

// t0 is a Monday, 08:00 UTC.
var t0 = time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC)

func newRig(t *testing.T) *rig {
	r := &rig{t: t, root: t.TempDir(), clk: newClock(t0), ses: newSessions(), w: newWorld()}
	r.boot()
	return r
}

// boot makes (or remakes, as after a restart) the service and starts it.
func (r *rig) boot() {
	r.t.Helper()
	s, err := New(Config{Root: r.root, Env: r.w.env(r.ses), Clock: r.clk, Location: time.UTC, MaxRunning: r.max})
	if err != nil {
		r.t.Fatal(err)
	}
	r.s = s
	s.Start()
	r.t.Cleanup(s.Close)
	r.settle()
}

// stop is xbind stopping (its sessions end with it).
func (r *rig) stop() {
	r.s.Close()
	for _, id := range r.ses.opened() {
		r.ses.Kill(id)
	}
}

func (r *rig) settle() {
	r.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := r.s.Settle(ctx); err != nil {
		r.t.Fatalf("the service didn't settle: %v", err)
	}
}

// advance moves the clock and lets the service catch up.
func (r *rig) advance(d time.Duration) {
	r.t.Helper()
	r.clk.Advance(d)
	r.settle()
}

func (r *rig) create(owner, tile, name, cadence, prompt string, state string) View {
	r.t.Helper()
	v, err := r.s.Create(owner, tile, Spec{Name: name, Cadence: cadence, Prompt: prompt, Notify: NotifyAlways}, state, ByPerson, "") // every run's end: the behaviour these tests pin
	if err != nil {
		r.t.Fatalf("create %s: %v", name, err)
	}
	r.settle()
	return v
}

func (r *rig) job(owner, id string) View {
	r.t.Helper()
	v, err := r.s.Get(owner, id)
	if err != nil {
		r.t.Fatalf("get %s: %v", id, err)
	}
	return v
}

// eventually waits for cond (a run's goroutine reaching its state).
func (r *rig) eventually(what string, cond func() bool) {
	r.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	r.t.Fatalf("timed out waiting for %s", what)
}

// finished waits for job id's run to have ended with outcome.
func (r *rig) finished(owner, id, outcome string) Run {
	r.t.Helper()
	var last Run
	r.eventually("job "+id+" "+outcome, func() bool {
		v, err := r.s.Get(owner, id)
		if err != nil || v.Running != nil || len(v.Runs) == 0 {
			return false
		}
		last = v.Runs[0]
		return true
	})
	if last.Outcome != outcome {
		r.t.Fatalf("the run ended %s (%s), want %s", last.Outcome, last.Reason, outcome)
	}
	r.settle()
	return last
}

var errNope = errors.New("nope")
