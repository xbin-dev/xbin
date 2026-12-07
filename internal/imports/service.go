package imports

// service.go — the loop (spec §4.1): one for every import, a one-shot timer
// to the earliest deadline — an import's check.next, or the moment a
// waiting version's wait ends — and a kick when something changed. The
// first pass, at start, runs what fell due while xbind was down. A pass
// iterates the plane's import records and the state it caches of them;
// nothing walks the workspace. A due import's work runs in a goroutine of
// its own: remote calls at most maxRemote at once, never under a lock, and
// an install's build awaited apart, so a long build holds up nothing else.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/util"
)

const (
	maxRemote = 4                // remote calls (ls-remote, fetch) at once
	shareFor  = 30 * time.Second // a check's answer serves the requests this soon after it
	maxSleep  = time.Hour        // the loop looks at the records at least this often
)

// Config is what a Service is made of.
type Config struct {
	Root string // the workspace root: state under data/imports
	// WorkspaceID spreads checks over workspaces (Offset); "" takes a
	// random one kept in data/imports/.workspace-seed.
	WorkspaceID string
	Plane       Plane
	Remote      Remote
	Notifier    Notifier
	Settings    Settings
	Clock       Clock // nil: RealClock
	Log         *slog.Logger
	// PostQuantum, when set, is asked after a tile's own daily check went
	// through: whether the host of the ssh sign-in its runs use has since
	// begun to accept post-quantum keys (D296; the store keeps it to once a
	// day per host). Never on a timer of its own.
	PostQuantum func(ctx context.Context, tile, url string)
}

// Service keeps a workspace's imported tiles up to date.
type Service struct {
	cfg   Config
	store *Store
	wsMu  sync.Mutex
	ws    string // WorkspaceID's; "" until it is first needed
	clock Clock
	log   *slog.Logger

	sem  chan struct{} // remote calls under way
	kick chan struct{}

	ctx    context.Context // the service's: installs' waits and loop jobs
	cancel context.CancelFunc
	done   chan struct{} // the loop ended
	wg     sync.WaitGroup

	mu       sync.Mutex
	cond     *sync.Cond
	tiles    map[string]*tileRun
	jobs     int       // checks, loop jobs and installs under way
	parked   bool      // the loop waits for its timer or a kick
	parkedAt time.Time // the instant its timer is set for
	kicked   bool      // a kick the loop hasn't taken yet
	started  bool

	hooks testHooks // nil in xbind; export_test.go sets them
}

// testHooks are where a test forces an interleaving.
type testHooks struct {
	afterClear func(tile string) // Update: the slot is held, failed and review just cleared
	passDone   func()            // the loop: a pass ended
	joining    func(tile string) // an install of the same version is under way: about to wait for it
}

// tileRun is what the service holds of one import.
type tileRun struct {
	stMu sync.Mutex // the state's read-modify-write, and the alert that follows from it

	// guarded by Service.mu
	st         *State      // cached; nil: not read yet
	loop       bool        // a loop job runs
	checking   *flight     // a check under way
	last       *flight     // the check that ended last
	installing *installRun // an install under way
	alert      string      // the alert last set, "" none
	synced     bool        // the alert was set since the service started
}

func (tr *tileRun) busy() bool { return tr.loop || tr.checking != nil || tr.installing != nil }

// flight is one check; requests that come while it runs, or within
// shareFor of its end, get its answer — until an act changes the import
// (acted): what a check answered before a roll back, a hold or a resume
// isn't an answer after it.
type flight struct {
	install bool
	stale   bool   // an act came while it ran: its answer serves nobody else (Service.mu)
	reach   string // the hosts imports could reach when it started (reachKey): it serves only while they are the same
	done    chan struct{}
	ended   time.Time
	item    Item
	deploy  int64
	err     error
}

// Installing is an install under way.
type Installing struct {
	Commit string `json:"commit"`
	Tag    string `json:"tag,omitempty"`
	By     string `json:"by"`
	Deploy int64  `json:"deploy,omitempty"` // 0 until the plane queued it
}

// installRun is a tile's install slot, held from before the state that let
// the install go is changed until its deploy ends: while it is held the
// loop leaves the tile alone. Guarded by Service.mu.
type installRun struct {
	Installing
	queued chan struct{} // closed once Deploy is set, or the attempt ended without one
	closed bool
}

// settleLocked closes run.queued once: whoever waits to join it looks again.
func (run *installRun) settleLocked() {
	if !run.closed {
		run.closed = true
		close(run.queued)
	}
}

// New makes the service; Start runs its loop.
func New(cfg Config) (*Service, error) {
	if cfg.Plane == nil || cfg.Remote == nil || cfg.Notifier == nil || cfg.Settings == nil || cfg.Root == "" {
		return nil, errors.New("imports: a service needs a root, a plane, a remote, a notifier and settings")
	}
	s := &Service{cfg: cfg, store: NewStore(cfg.Root), clock: cfg.Clock, log: cfg.Log,
		sem: make(chan struct{}, maxRemote), kick: make(chan struct{}, 1), done: make(chan struct{}),
		tiles: map[string]*tileRun{}}
	if s.clock == nil {
		s.clock = RealClock{}
	}
	if s.log == nil {
		s.log = slog.Default()
	}
	s.cond = sync.NewCond(&s.mu)
	s.ctx, s.cancel = context.WithCancel(context.Background())
	s.ws = cfg.WorkspaceID
	return s, nil
}

// Store is the service's state files (for the per-tile hooks: removal,
// leftovers, backups).
func (s *Service) Store() *Store { return s.store }

// WorkspaceID is what spreads this workspace's checks (Offset): the id
// the caller gave, else the seed kept beside the state files — made the
// first time an import needs it, so a workspace that imports nothing gains
// no file. A seed that can't be kept is tried again next time; meanwhile
// the workspace's root spreads its checks.
func (s *Service) WorkspaceID() string {
	s.wsMu.Lock()
	defer s.wsMu.Unlock()
	if s.ws == "" {
		ws, err := s.store.workspaceSeed()
		if err != nil {
			s.log.Warn("imports: the workspace's seed can't be kept; checks are spread by its path meanwhile", "err", err)
			return s.cfg.Root
		}
		s.ws = ws
	}
	return s.ws
}

// Start runs the loop until Close.
func (s *Service) Start() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started {
		return
	}
	s.started = true
	go s.loop()
}

// Close stops the loop and waits for every check and install it started;
// their remote calls and the plane's waits are cancelled. A deploy the
// plane queued goes on: the next start reads how it ended from the record.
func (s *Service) Close() {
	s.cancel()
	s.mu.Lock()
	started := s.started
	s.mu.Unlock()
	if started {
		<-s.done
	}
	s.wg.Wait()
}

// Kick makes the loop look at the records now (a new import, a changed
// record).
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

// Settle returns once nothing runs — no check, loop job or install — and
// the loop waits for a timer the clock hasn't reached, or ctx ends. For
// tests driving a fake Clock.
func (s *Service) Settle(ctx context.Context) error {
	stop := context.AfterFunc(ctx, func() {
		s.mu.Lock()
		s.cond.Broadcast()
		s.mu.Unlock()
	})
	defer stop()
	s.mu.Lock()
	defer s.mu.Unlock()
	for !(s.parked && !s.kicked && s.jobs == 0 && (s.parkedAt.IsZero() || s.clock.Now().Before(s.parkedAt))) {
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
			wake = now.Add(maxSleep) // a record that came without a kick is found within the hour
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
				// the channel is a hint, the flag the request: a hint left
				// over from a kick the last pass already covered keeps the
				// timer
				s.mu.Lock()
				waiting = !s.kicked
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

// pass starts every import's due work and is the earliest deadline of the
// rest (zero: none).
func (s *Service) pass() time.Time {
	recs := s.cfg.Plane.Imports()
	defaults := s.cfg.Settings.ImportDefaults()
	now := s.clock.Now()
	var wake time.Time
	live := make(map[string]bool, len(recs))
	for _, it := range recs {
		if s.ctx.Err() != nil {
			return time.Time{}
		}
		live[it.Tile] = true
		pol, _ := Effective(defaults, it.Import.Policy)
		st := s.scheduled(it, pol, now)
		s.mu.Lock()
		tr := s.runLocked(it.Tile)
		busy, synced := tr.busy(), tr.synced
		s.mu.Unlock()
		var retry time.Time // fetching failed: nothing is fetched for the tile before (State.Fetch)
		if st.Fetch != nil {
			retry = st.Fetch.Next
		}
		if !synced { // the alerts live in memory: set them again after a start
			s.retell(it.Tile)
		}
		if busy {
			continue
		}
		at, check := deadline(it.Import, st, pol, now, retry)
		switch {
		case at.IsZero():
		case !at.After(now):
			s.startJob(it.Tile, check)
		case wake.IsZero() || at.Before(wake):
			wake = at
		}
	}
	s.mu.Lock()
	for tile, tr := range s.tiles {
		if !live[tile] && !tr.busy() {
			delete(s.tiles, tile) // its files are the per-tile hooks' (Reset)
		}
	}
	s.mu.Unlock()
	if h := s.hooks.passDone; h != nil {
		h()
	}
	return wake
}

// deadline is when an import has work next, and whether it is a check (or
// the end of a version's wait): a pinned import is never checked by the
// timer.
func deadline(rec deployments.ImportRecord, st State, p Policy, now, retry time.Time) (at time.Time, check bool) {
	if rec.Follow.Kind != gitsrc.FollowPin && !st.Check.Next.IsZero() {
		if !st.Check.Next.After(now) {
			return st.Check.Next, true
		}
		at, check = st.Check.Next, true
	}
	due, next := Pending(rec, st, p, now)
	m := next
	if due != nil {
		m = now
	}
	if !m.IsZero() && m.Before(retry) {
		m = retry
	}
	if !m.IsZero() && (at.IsZero() || m.Before(at)) {
		at, check = m, false
	}
	return at, check
}

// scheduled is the import's state with a check time this policy keeps: one
// set when there is none (the import's own instant, not now, so a start
// with many new imports doesn't check them all at once), or when the one
// it has is further away than a period (a clock that went back, a shorter
// period).
func (s *Service) scheduled(it deployments.ImportedTile, p Policy, now time.Time) State {
	st := s.snapshot(it)
	if it.Import.Follow.Kind == gitsrc.FollowPin {
		return st
	}
	if _, ok := saneNext(st, now, p.Every, s.WorkspaceID(), it.Tile); ok {
		return st
	}
	_, st, _ = s.mutate(it.Tile, &it.Import, func(_ deployments.ImportedTile, st *State) bool {
		if _, ok := saneNext(*st, now, p.Every, s.WorkspaceID(), it.Tile); ok {
			return false
		}
		st.Check.Next = NextCheck(now, p.Every, s.WorkspaceID(), it.Tile)
		return true
	})
	return st
}

func (s *Service) startJob(tile string, check bool) {
	s.mu.Lock()
	tr := s.runLocked(tile)
	if tr.busy() {
		s.mu.Unlock()
		return
	}
	tr.loop = true
	s.jobs++
	s.wg.Add(1)
	s.mu.Unlock()
	go func() {
		defer s.jobDone(tile, func(tr *tileRun) { tr.loop = false })
		if check {
			_, _, _ = s.check(s.ctx, tile, true, By)
			return
		}
		if it, ok := s.cfg.Plane.ImportOf(tile); ok {
			_, _ = s.decide(s.ctx, it, nil, By)
		}
	}()
}

// jobDone ends a job counted in s.jobs: f undoes its mark, and the loop
// looks again.
func (s *Service) jobDone(tile string, f func(*tileRun)) {
	s.mu.Lock()
	if tr := s.tiles[tile]; tr != nil && f != nil {
		f(tr)
	}
	s.jobs--
	s.kicked = true
	s.cond.Broadcast()
	s.mu.Unlock()
	select {
	case s.kick <- struct{}{}:
	default:
	}
	s.wg.Done()
}

// acted drops what tile's last check answered, and marks one under way: an
// act changed the import, so a request that comes after it is answered by
// a check of its own, however soon.
func (s *Service) acted(tile string) {
	s.mu.Lock()
	if tr := s.tiles[tile]; tr != nil {
		tr.last = nil
		if tr.checking != nil {
			tr.checking.stale = true
		}
	}
	s.mu.Unlock()
}

// SignInChanged ends the sharing of tile's last check — every tile's for
// "" (a workspace's sign-in serves many): a sign-in made, replaced, removed
// or trusting another host key changes what a check signs in with, so the
// next request is answered by a check of its own, however soon (D296; as
// D295's hosts end it). A person who signs in after a check said one was
// needed checks again and gets the new answer.
func (s *Service) SignInChanged(tile string) {
	if tile != "" {
		s.acted(tile)
		return
	}
	s.mu.Lock()
	for _, tr := range s.tiles {
		tr.last = nil
		if tr.checking != nil {
			tr.checking.stale = true
		}
	}
	s.mu.Unlock()
}

func (s *Service) runLocked(tile string) *tileRun {
	tr := s.tiles[tile]
	if tr == nil {
		tr = &tileRun{}
		s.tiles[tile] = tr
	}
	return tr
}

func (s *Service) run(tile string) *tileRun {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.runLocked(tile)
}

// --- the state -------------------------------------------------------------

// cachedLocked is tile's state as cached (read from its file the first
// time), fit to rec. tr.stMu is held.
func (s *Service) cachedLocked(tr *tileRun, tile string, rec deployments.ImportRecord) State {
	s.mu.Lock()
	c := tr.st
	s.mu.Unlock()
	var st State
	if c != nil {
		st = c.clone()
	} else {
		var err error
		if st, err = s.store.Load(tile); err != nil {
			s.log.Warn("imports: a state file can't be read; it starts again", "tile", tile, "err", err)
		}
	}
	return Fit(rec, st)
}

func (s *Service) cache(tr *tileRun, st State) {
	c := st.clone()
	s.mu.Lock()
	tr.st = &c
	s.mu.Unlock()
}

// snapshot is the import's state now, fit to its record.
func (s *Service) snapshot(it deployments.ImportedTile) State {
	tr := s.run(it.Tile)
	tr.stMu.Lock()
	defer tr.stMu.Unlock()
	st := s.cachedLocked(tr, it.Tile, it.Import)
	s.cache(tr, st)
	return st
}

// mutate applies f to tile's state, fit to the record as it is now, and
// saves it when f says it changed. of, when set, is the record f's
// observations are of: when what it follows changed since, f isn't run
// (a stale answer). → the record, the state, and whether f ran.
func (s *Service) mutate(tile string, of *deployments.ImportRecord, f func(deployments.ImportedTile, *State) bool) (deployments.ImportedTile, State, bool) {
	tr := s.run(tile)
	tr.stMu.Lock()
	defer tr.stMu.Unlock()
	it, ok := s.cfg.Plane.ImportOf(tile)
	if !ok {
		return it, State{}, false
	}
	st := s.cachedLocked(tr, tile, it.Import)
	if of != nil && sourceKey(of.Source) != sourceKey(it.Import.Source) {
		s.cache(tr, st)
		return it, st, false
	}
	if f(it, &st) {
		if err := s.store.Save(tile, st); err != nil {
			s.log.Warn("imports: can't save a state file", "tile", tile, "err", err)
		}
	}
	s.cache(tr, st)
	return it, st, true
}

// retell sets the tile's alert to what its state says waits for its
// managers, and pushes it to them when it isn't what they were told last
// (State.Told).
func (s *Service) retell(tile string) {
	var push *Told
	it, st, _ := s.mutate(tile, nil, func(it deployments.ImportedTile, st *State) bool {
		p := s.policy(it)
		var cand *Seen
		if p.Mode == deployments.ImportNotify {
			cand = newest(*st)
		}
		t := Situation(it.Import, *st, p, cand)
		a := AlertFor(it.Tile, it.Import, *st, t)
		msg := ""
		if a != nil {
			msg = a.Kind + "\x00" + a.Message
		}
		s.mu.Lock()
		tr := s.runLocked(tile)
		changed := !tr.synced || tr.alert != msg
		tr.alert, tr.synced = msg, true
		s.mu.Unlock()
		if changed {
			s.cfg.Notifier.Alert(tile, a) // under the state's lock: the last state read is the last alert set
		}
		switch {
		case t.What == "" && st.Told != nil:
			st.Told = nil
			return true
		case t.What != "" && (st.Told == nil || *st.Told != t):
			st.Told, push = &t, &t
			return true
		}
		return false
	})
	if push != nil {
		kind, title, body := PushFor(tile, it.Import, st, *push)
		s.cfg.Notifier.Push(tile, kind, title, body)
	}
}

// policy is the import's effective policy now.
func (s *Service) policy(it deployments.ImportedTile) Policy {
	p, _ := Effective(s.cfg.Settings.ImportDefaults(), it.Import.Policy)
	return p
}

// fetchFailed counts a fetch for it that didn't go through — the version
// couldn't be fetched or confirmed, or the store refused what was fetched —
// and sets when xbind next fetches for the tile by itself (State.Fetch): an
// hour on, four more, then the tile's regular instant. → that time.
func (s *Service) fetchFailed(it deployments.ImportedTile, why string, err error) time.Time {
	now := s.clock.Now()
	p := s.policy(it)
	var next time.Time
	_, _, _ = s.mutate(it.Tile, &it.Import, func(_ deployments.ImportedTile, st *State) bool {
		f := st.Fetch
		if f == nil {
			f = &Fetch{}
			st.Fetch = f
		}
		f.Failures++
		f.Next = RetryAt(now, f.Failures, p.Every, s.WorkspaceID(), it.Tile)
		f.Error = why
		f.Marker, f.Host = refusedHost(err)
		next = f.Next
		return true
	})
	return next
}

// fetchOK ends the tile's backing off: a fetch went through.
func (s *Service) fetchOK(it deployments.ImportedTile) {
	_, _, _ = s.mutate(it.Tile, &it.Import, func(_ deployments.ImportedTile, st *State) bool {
		if st.Fetch == nil {
			return false
		}
		st.Fetch = nil
		return true
	})
}

// dropStage removes tile's stage after a fetch whose result nothing will
// use: a stage is a cache of versions that were installed or wait for a
// person, and a version the store refuses is neither.
func (s *Service) dropStage(tile string) {
	if err := s.cfg.Remote.RemoveStage(util.TileKey(tile)); err != nil {
		s.log.Warn("imports: can't remove a stage", "tile", tile, "err", err)
	}
}

// inWords is how long until at, as a sentence ends: "in an hour", "in 4
// hours", "at its next check, in 19 hours".
func inWords(now, at time.Time) string {
	h := int(at.Sub(now).Round(time.Hour) / time.Hour)
	switch {
	case h <= 1:
		return "in an hour"
	default:
		return fmt.Sprintf("in %d hours", h)
	}
}

func (s *Service) publish(tile, op string, data map[string]any) {
	s.cfg.Plane.PublishImport(tile, op, data)
}

// bound is ctx, ended also when the service stops: a person's act under
// way doesn't hold Close for a remote call's whole bound.
func (s *Service) bound(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(s.ctx, cancel)
	return ctx, func() { stop(); cancel() }
}

// --- remote calls, at most maxRemote at once ----------------------------------

func (s *Service) remote(ctx context.Context, f func() error) error {
	select {
	case s.sem <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-s.sem }()
	return f()
}

// DialSlot takes one of the service's remote slots for a git conversation
// the service doesn't make itself — a person's look at a source, an import's
// first fetch — so that xbind as a whole talks to at most maxRemote
// repositories at once, the checks and installs included. release gives it
// back; an error is ctx's.
func (s *Service) DialSlot(ctx context.Context) (release func(), err error) {
	select {
	case s.sem <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	var once sync.Once
	return func() { once.Do(func() { <-s.sem }) }, nil
}

// Every run for a tile is that tile's (gitsrc.WithScope): the sign-in it
// gets, if any, is the one the tile's import uses (D296).

func (s *Service) heads(ctx context.Context, tile string, src gitsrc.Source) (h gitsrc.Heads, err error) {
	ctx = gitsrc.WithScope(ctx, gitsrc.Scope{Tile: tile})
	err = s.remote(ctx, func() (e error) { h, e = s.cfg.Remote.Heads(ctx, src); return })
	return h, err
}

func (s *Service) fetch(ctx context.Context, tile string, src gitsrc.Source, commit string) (st gitsrc.Stage, f gitsrc.Fetched, err error) {
	if st, err = s.cfg.Remote.NewStage(util.TileKey(tile)); err != nil {
		return st, f, err
	}
	ctx = gitsrc.WithScope(ctx, gitsrc.Scope{Tile: tile})
	err = s.remote(ctx, func() (e error) { f, e = s.cfg.Remote.Fetch(ctx, st, src, commit); return })
	return st, f, err
}

func (s *Service) publishes(ctx context.Context, tile string, src gitsrc.Source, commit string) (ok bool, err error) {
	st, err := s.cfg.Remote.NewStage(util.TileKey(tile))
	if err != nil {
		return false, err
	}
	ctx = gitsrc.WithScope(ctx, gitsrc.Scope{Tile: tile})
	err = s.remote(ctx, func() (e error) { ok, e = s.cfg.Remote.Publishes(ctx, st, src, commit); return })
	return ok, err
}

// signInWait is how soon xbind looks again for a tile whose sign-in it
// couldn't use (the vault sealed): not a failure of the source, so nothing
// backs off for it.
const signInWait = time.Hour

// signInUnavailable: the run had a sign-in it couldn't use now (the vault
// sealed) — the source is as it was.
func signInUnavailable(err error) bool { return errors.Is(err, gitsrc.ErrSignInUnavailable) }

// signInWaits records that tile's fetching waits for its sign-in (the vault
// sealed): state.fetch.error says so, and xbind fetches for the tile again
// in signInWait — whatever the failures before, which it doesn't count. →
// that time.
func (s *Service) signInWaits(it deployments.ImportedTile, why string) time.Time {
	next := stamp(s.clock.Now().Add(signInWait))
	_, _, _ = s.mutate(it.Tile, &it.Import, func(_ deployments.ImportedTile, st *State) bool {
		f := st.Fetch
		if f == nil {
			f = &Fetch{}
			st.Fetch = f
		}
		f.Next, f.Error, f.Marker, f.Host = next, why, "", ""
		st.Check.SignIn = &SignInSaid{Unavailable: true} // the Source section's sentence (D296), whichever run met it
		return true
	})
	return next
}

// recheckSignIn asks, after a tile's own daily check went through, whether
// the host of its ssh sign-in has since begun to accept post-quantum keys
// (Config.PostQuantum decides whether it is due: at most once a day per
// host), in one of the remote slots.
func (s *Service) recheckSignIn(ctx context.Context, tile string, src gitsrc.Source) {
	if s.cfg.PostQuantum == nil {
		return
	}
	_ = s.remote(ctx, func() error {
		s.cfg.PostQuantum(ctx, tile, src.URL)
		return nil
	})
}

// --- the workspace's own seed ------------------------------------------------

// workspaceSeed is a random id kept beside the state files, for a
// workspace whose id the caller doesn't give: stable across restarts,
// different between workspaces.
func (s *Store) workspaceSeed() (string, error) {
	p := filepath.Join(s.Dir(), ".workspace-seed")
	if b, err := os.ReadFile(p); err == nil {
		if id := strings.TrimSpace(string(b)); len(id) >= 16 {
			return id, nil
		}
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	id := hex.EncodeToString(b[:])
	if err := fsutil.WriteFileAtomicIn(p, []byte(id+"\n"), 0o644); err != nil {
		return "", fmt.Errorf("imports: can't keep the workspace's seed: %w", hostless(err))
	}
	return id, nil
}
