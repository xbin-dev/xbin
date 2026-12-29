// Package turnhold keeps a tile from reloading and rebuilding on each save
// while a coding agent works on it (D344, docs/compat.md "Held while an
// agent works"). A tile is held while any agent session on it is working:
// from the moment a turn starts until the turn ends, the agent stops to
// wait for the person, or the session ends. Held, a save neither reloads
// frames nor rebuilds the backend — the save router asks Withhold and
// remembers the files instead — and when the last session lets go, what
// the withheld saves would have driven is driven once (Release: the
// router's own drive, for the target live reload names then).
//
// Everything here is in memory beside the save router: no record, no
// checkpoint, nothing to clean up after a restart (the sessions end with
// xbind). It is not the paused live reload of tile deployments (D119): a
// tile whose live reload a person paused yields no target to the router,
// so nothing is withheld for it and nothing builds there at a turn's end.
//
// Holds are per (tile, session): several sessions, of one person or
// several, can work on one tile, and the tile is held while any does.
// BuildNow builds and reloads a tile at once, held or not, and clears what
// was withheld; BuildFirst is the same for a holding session's own request
// to its tile, when saves wait. Concurrent callers share one build. The
// workspace setting agentTurnHold (Enabled) turns the whole behaviour off:
// a save then drives what it drives today. A session that has several tiles
// holds and lets go of all of them in one step (several.go).
package turnhold

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/runner"
)

const (
	// MaxPaths is how many withheld paths a tile keeps; the count goes on
	// beyond them (Withheld.Changed).
	MaxPaths = 1000
	// EventType is the event a change of a tile's hold publishes.
	EventType = "hold"

	defaultDelay = 200 * time.Millisecond
	buildTimeout = 10 * time.Minute
)

// Tracker is the workspace's holds and what they withheld. Its hooks are
// set before it is used; the zero value of each is safe.
type Tracker struct {
	// Enabled is the workspace setting agentTurnHold; nil = on.
	Enabled func() bool
	// Release drives what tile's withheld saves would have driven, once.
	Release func(tile string, w Withheld)
	// Build builds and reloads tile now; w is what was withheld until then
	// (what it builds, beside anything else the work tree holds). An error
	// means nothing was built (the tile is gone, its live reload is
	// paused…): those saves still wait.
	Build func(ctx context.Context, tile string, w Withheld) (runner.BuildResult, error)
	// ReleaseAll is Release for a session that had several tiles: what each
	// of those it let go of withheld, driven as one change (several.go).
	ReleaseAll func(l LetGo)
	// BuildEach is Build for several tiles as one build, answered for each.
	BuildEach func(ctx context.Context, changed []Changed) map[string]Built
	// Settle returns once every save made in tiles before it has reached
	// Withhold; nil: at once (several.go).
	Settle func(tiles []string)
	// Publish sends a hold event; nil = none.
	Publish func(events.Event)
	// Delay coalesces a tile's changes into one event; 0 = 200 ms.
	Delay time.Duration

	mu     sync.Mutex
	tiles  map[string]*tileHold
	drove  map[string]drive // a tile's last drive by the tracker itself (covered)
	closed chan struct{}    // Follow's end (Close)

	sessions map[string]*session // the sessions that hold several tiles, by id (several.go)

	// what Activity reads: releases and events decided under the lock and
	// not yet driven, and a count of every change of a hold, event and
	// release
	inflight int
	seq      uint64
}

// drive is when the tracker itself last drove a tile's saves — a release,
// or a build now that ran — taken before the drive read anything, and
// whether it rebuilt the backend.
type drive struct {
	at      time.Time
	restart bool
}

// tileHold is one tile's holders and withheld saves.
type tileHold struct {
	holders map[string]string // session id → its token's reference (auth.TerminalRef)
	since   time.Time         // when the first holder came
	w       withheld
	flight  *flight     // a build now under way
	goes    *flight     // the build of what a session on several tiles let go of (several.go)
	pub     shown       // what the last event said
	timer   *time.Timer // the coalesced event's
}

// withheld is what saves were kept from driving.
type withheld struct {
	paths   map[string]struct{}
	more    int // saved paths beyond MaxPaths
	restart bool
	saved   time.Time
}

// Withheld is what a hold kept from driving: the files, at most MaxPaths of
// them, tile-relative and sorted; how many changed (more than Paths when
// the bound was reached); whether any batch would have rebuilt the backend
// (not a native-entry-only change); and when the last of them was saved
// (the tile's own time in the watcher's batches, for runner.ChangedSaved).
type Withheld struct {
	Paths   []string
	Changed int
	Restart bool
	Saved   time.Time
}

// flight is one build now, shared by every caller that joins it; or that of
// what a session on several tiles let go of (tileHold.goes).
type flight struct {
	done  chan struct{}
	began time.Time        // before the build read anything (covered)
	res   map[string]Built // each of its tiles', once done closed
}

// shown is a tile's hold as its event says it.
type shown struct {
	held     bool
	changed  int
	sessions int
	building bool
	tiles    int
}

// Event is the data of a hold event, {"type":"hold","component":<tile>,
// "data":{held, changed, sessions, building?, tiles?}}: to the tile's readers.
type Event struct {
	Held     bool `json:"held"`
	Changed  int  `json:"changed"`
	Sessions int  `json:"sessions"`
	Building bool `json:"building,omitempty"`
	// Tiles is how many tiles the session has that holds this one, when it
	// has several (the most, with several such sessions).
	Tiles int `json:"tiles,omitempty"`
	tile  string
}

// VisibleTo: the tile's readers (its own credentials, people who can read
// it, admins).
func (e Event) VisibleTo(p auth.Principal) bool { return p.CanReadTile(e.tile) }

// Status is a tile's hold as the API says it.
type Status struct {
	Enabled  bool     `json:"enabled"`            // the workspace setting agentTurnHold
	Held     bool     `json:"held"`               // an agent session works on it, and the setting is on
	Changed  int      `json:"changed"`            // files saved since it was held, not built yet
	Paths    []string `json:"paths,omitempty"`    // those files, tile-relative (at most MaxPaths)
	Sessions int      `json:"sessions"`           // agent sessions working on it
	Since    string   `json:"since,omitempty"`    // when it became held, RFC 3339
	Building bool     `json:"building,omitempty"` // a build now runs
	Tiles    int      `json:"tiles,omitempty"`    // the tiles of the session that holds it, when it has several
}

func (t *Tracker) enabled() bool { return t.Enabled == nil || t.Enabled() }

func (t *Tracker) delay() time.Duration {
	if t.Delay > 0 {
		return t.Delay
	}
	return defaultDelay
}

// Hold says that session id (whose token's reference is ref) works on tile
// (on) or no longer does. Idempotent. When the last holder lets go and
// saves were withheld, Release drives them, once, before Hold returns.
func (t *Tracker) Hold(tile, id, ref string, on bool) {
	if t == nil || tile == "" {
		return
	}
	t.mu.Lock()
	th := t.tiles[tile]
	if on {
		if th == nil {
			th = t.tileLocked(tile)
		}
		if _, had := th.holders[id]; had {
			t.mu.Unlock()
			return
		}
		if len(th.holders) == 0 {
			th.since = time.Now()
		}
		th.holders[id] = ref
		t.changedLocked(tile, th)
		t.mu.Unlock()
		return
	}
	if th == nil {
		t.mu.Unlock()
		return
	}
	if _, had := th.holders[id]; !had {
		t.mu.Unlock()
		return
	}
	delete(th.holders, id)
	w, release := t.releaseLocked(tile, th)
	t.changedLocked(tile, th)
	t.mu.Unlock()
	if release {
		t.released(tile, w)
	}
}

// Withhold is the save router's question for one batch's changes of a
// tile: held (and the setting on), the batch is remembered — paths, asked
// only then, are its files, tile-relative — and true is answered: the
// router drives nothing for it. Otherwise false, and the router drives it
// — unless the tracker's own last drive of the tile already took the batch
// in (covered): true then too, and nothing is remembered.
func (t *Tracker) Withhold(tile string, restart bool, saved time.Time, paths func() []string) bool {
	held, covered := t.withhold(tile, restart, saved, paths)
	return held || covered
}

// withhold is Withhold, saying which it was: the batch was remembered for
// a held tile (held), or the tracker's own last drive of the tile already
// took it in (covered) — then it is neither driven nor remembered.
func (t *Tracker) withhold(tile string, restart bool, saved time.Time, paths func() []string) (held, covered bool) {
	// the in-memory questions first: a save of a tile nobody holds — every
	// save of a workspace with no agent at work — reads nothing from disk
	// (D119d's save path), not even the setting
	if t == nil {
		return false, false
	}
	if t.covered(tile, restart, saved) {
		return false, true
	}
	if !t.holds(tile) || !t.enabled() {
		return false, false
	}
	var ps []string
	if paths != nil {
		ps = paths() // outside the lock: the registry answers it
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	th := t.tiles[tile]
	if th == nil || len(th.holders) == 0 { // let go meanwhile: the router drives it
		return false, false
	}
	th.w.add(ps, restart, saved)
	t.changedLocked(tile, th)
	return true, false
}

// holds reports whether any session holds tile.
func (t *Tracker) holds(tile string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	th := t.tiles[tile]
	return th != nil && len(th.holders) > 0
}

// covered reports a batch that the tracker's own last drive of tile
// already took in: nothing more is driven or remembered for it. The watcher
// hands a save over only after its debounce, so a save made as a turn ends
// — or just before a build now — arrives after the release or the build
// that read it, and driving it again would reload and rebuild the tile a
// second time for nothing. A batch is covered when every save in it was
// written before that drive began (saved, the tile's own time in the
// watcher's batch — the latest of its paths', watch.Event.LastOf — is at
// or after each of its writes, so this never drops a save the drive could
// have missed; a watcher that ran late only costs the extra reload) and the
// drive rebuilt the backend if the batch would. Another tile's save in the
// same batch has no say. A batch with a later save of the tile ends the
// question: batches arrive in the order they were saved.
func (t *Tracker) covered(tile string, restart bool, saved time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	d, ok := t.drove[tile]
	if !ok {
		return false
	}
	if saved.IsZero() || saved.After(d.at) {
		delete(t.drove, tile)
		return false
	}
	return d.restart || !restart
}

// droveLocked records that the tracker drives tile's saves itself, from at
// on (covered).
func (t *Tracker) droveLocked(tile string, at time.Time, restart bool) {
	if t.drove == nil {
		t.drove = map[string]drive{}
	}
	if d, ok := t.drove[tile]; ok && d.at.After(at) && (d.restart || !restart) {
		return // a later drive took in more
	}
	t.drove[tile] = drive{at: at, restart: restart}
}

// Recheck applies the setting as it is now: turned off, every tile's
// withheld saves are driven at once, and no tile reads as held.
func (t *Tracker) Recheck() {
	if t == nil {
		return
	}
	on := t.enabled()
	type rel struct {
		tile string
		w    Withheld
	}
	var out []rel
	t.mu.Lock()
	for tile, th := range t.tiles {
		if !on && !th.w.empty() {
			w := th.w.take()
			t.droveLocked(tile, time.Now(), w.Restart)
			if t.Release != nil {
				t.inflight++ // until released
				out = append(out, rel{tile, w})
			}
		}
		t.changedLocked(tile, th)
	}
	t.mu.Unlock()
	for _, r := range out {
		t.released(r.tile, r.w)
	}
}

// Follow rechecks the holds each time subscribe's channel delivers — the
// hub's workspace-settings events: agentTurnHold turned off drives what
// waits at once — until Close. A channel the hub closed (a slow reader) is
// subscribed again.
func (t *Tracker) Follow(subscribe func() (<-chan events.Event, func())) {
	t.mu.Lock()
	if t.closed == nil {
		t.closed = make(chan struct{})
	}
	closed := t.closed
	t.mu.Unlock()
	go func() {
		for {
			ch, cancel := subscribe()
			for open := true; open; {
				select {
				case _, open = <-ch:
					if open {
						t.Recheck()
					}
				case <-closed:
					cancel()
					return
				}
			}
			cancel()
		}
	}()
}

// Close ends Follow.
func (t *Tracker) Close() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed != nil {
		select {
		case <-t.closed:
		default:
			close(t.closed)
		}
	}
}

// Waiting reports whether the session whose token's reference is ref holds
// tile while saves wait for a build (or one runs): what decides, cheaply,
// whether its request is built for first (BuildFirst).
func (t *Tracker) Waiting(tile, ref string) bool {
	if t == nil || ref == "" {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	th := t.tiles[tile]
	return th != nil && holdsRef(th, ref) && (th.flight != nil || !th.w.empty())
}

// StatusOf is tile's hold now.
func (t *Tracker) StatusOf(tile string) Status {
	if t == nil {
		return Status{Enabled: true}
	}
	st := Status{Enabled: t.enabled()}
	t.mu.Lock()
	defer t.mu.Unlock()
	th := t.tiles[tile]
	if th == nil {
		return st
	}
	st.Sessions = len(th.holders)
	st.Held = st.Enabled && st.Sessions > 0
	st.Changed = th.w.count()
	st.Paths = th.w.sorted()
	st.Building = th.flight != nil
	st.Tiles = t.sessionTilesLocked(th)
	if !th.since.IsZero() && st.Held {
		st.Since = th.since.UTC().Format(time.RFC3339)
	}
	return st
}

// HeldTiles is every tile held now, sorted.
func (t *Tracker) HeldTiles() []string {
	if t == nil || !t.enabled() {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	var out []string
	for tile, th := range t.tiles {
		if len(th.holders) > 0 {
			out = append(out, tile)
		}
	}
	slices.Sort(out)
	return out
}

// BuildNow builds and reloads tile now (Build), held or not, and waits for
// it (ctx bounds the wait; the build goes on for the others waiting on
// it). The saves withheld until then are what it builds: they are cleared,
// and the tile stays held. A build now under way is joined when nothing
// was saved since it began, else waited for and followed by another.
func (t *Tracker) BuildNow(ctx context.Context, tile string) (runner.BuildResult, error) {
	res, _, err := t.build(ctx, tile, "")
	return res, err
}

// BuildFirst is BuildNow for a request of session ref's (auth.TerminalRef
// of its token) to its own tile: only while that session holds tile and
// saves wait for it (or a build now runs, which it joins). ran is false
// when nothing was built for it: the request goes on as it would have.
func (t *Tracker) BuildFirst(ctx context.Context, tile, ref string) (res runner.BuildResult, ran bool, err error) {
	if t == nil || ref == "" || !t.enabled() {
		return runner.BuildResult{}, false, nil
	}
	return t.build(ctx, tile, ref)
}

// build is BuildNow (ref "") and BuildFirst (ref: the holding session's).
func (t *Tracker) build(ctx context.Context, tile, ref string) (runner.BuildResult, bool, error) {
	for {
		t.mu.Lock()
		th := t.tiles[tile]
		if ref != "" && (th == nil || !holdsRef(th, ref) || th.flight == nil && th.w.empty()) {
			t.mu.Unlock()
			return runner.BuildResult{}, false, nil
		}
		if th != nil && th.flight != nil {
			f, fresh := th.flight, th.w.empty() // nothing saved since it began: its build is this one's
			t.mu.Unlock()
			select {
			case <-f.done:
			case <-ctx.Done():
				return runner.BuildResult{}, true, ctx.Err()
			}
			if b, ok := f.res[tile]; fresh && ok {
				return b.BuildResult, true, b.Err
			}
			continue
		}
		if th == nil {
			th = t.tileLocked(tile)
		}
		f := &flight{done: make(chan struct{}), began: time.Now()}
		th.flight = f
		w := th.w // what it builds: cleared, given back if it never ran
		th.w = withheld{}
		t.changedLocked(tile, th)
		t.mu.Unlock()
		go t.fly(tile, th, f, w)
		select {
		case <-f.done:
			b := f.res[tile]
			return b.BuildResult, true, b.Err
		case <-ctx.Done():
			return runner.BuildResult{}, true, ctx.Err()
		}
	}
}

// fly runs one build now; a build that never ran gives back the saves it
// took (they still wait — or, the tile let go meanwhile, are driven).
func (t *Tracker) fly(tile string, th *tileHold, f *flight, w withheld) {
	ctx, cancel := context.WithTimeout(context.Background(), buildTimeout)
	defer cancel()
	b := Built{Err: errNoBuild}
	if t.Build != nil {
		b.BuildResult, b.Err = t.Build(ctx, tile, w.export())
	}
	f.res = map[string]Built{tile: b}
	t.mu.Lock()
	th.flight = nil
	if b.Err != nil {
		th.w.merge(w)
	} else {
		t.droveLocked(tile, f.began, true) // it built and reloaded what was saved before it began
	}
	rw, release := t.releaseLocked(tile, th)
	t.changedLocked(tile, th)
	t.mu.Unlock()
	close(f.done)
	if release {
		t.released(tile, rw)
	}
}

// holdsRef: the session whose token's reference is ref holds th.
func holdsRef(th *tileHold, ref string) bool {
	for _, r := range th.holders {
		if r == ref {
			return true
		}
	}
	return false
}

// tileLocked makes tile's entry.
func (t *Tracker) tileLocked(tile string) *tileHold {
	if t.tiles == nil {
		t.tiles = map[string]*tileHold{}
	}
	th := &tileHold{holders: map[string]string{}}
	t.tiles[tile] = th
	return th
}

// releaseLocked takes th's withheld saves when nobody holds it any more
// and no build now runs (one that does takes care of it at its end): what
// the caller hands Release once the lock is let go.
func (t *Tracker) releaseLocked(tile string, th *tileHold) (Withheld, bool) {
	if len(th.holders) > 0 {
		return Withheld{}, false
	}
	th.since = time.Time{}
	if th.flight != nil || th.w.empty() || t.Release == nil {
		return Withheld{}, false
	}
	w := th.w.take()
	t.droveLocked(tile, time.Now(), w.Restart) // before Release reads anything
	t.inflight++                               // until released
	return w, true
}

// released drives a release decided under the lock (releaseLocked, Recheck:
// counted in inflight there) and counts it done.
func (t *Tracker) released(tile string, w Withheld) {
	defer t.done()
	t.Release(tile, w)
}

// done counts a release or an event decided under the lock as driven.
func (t *Tracker) done() {
	t.mu.Lock()
	t.inflight--
	t.seq++
	t.mu.Unlock()
}

// Activity reports whether the tracker has something left to do — a hold
// event waiting out its coalescing delay or being published, a build now
// running, a release being driven — and a count that moves with every
// change of a hold, every event and every release: two reads with the same
// count, not busy, saw nothing happen in between. For tests (internal/boot's
// settle).
func (t *Tracker) Activity() (busy bool, seq uint64) {
	if t == nil {
		return false, 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	busy = t.inflight > 0
	for _, th := range t.tiles {
		if th.timer != nil || th.flight != nil {
			busy = true
		}
	}
	return busy, t.seq
}

// changedLocked schedules tile's event (coalesced), and drops an entry that
// holds nothing any more once its last state was published.
func (t *Tracker) changedLocked(tile string, th *tileHold) {
	t.seq++
	if t.Publish == nil {
		t.gcLocked(tile, th)
		return
	}
	if th.timer == nil {
		th.timer = time.AfterFunc(t.delay(), func() { t.flush(tile) })
	}
}

// flush publishes tile's hold if it changed since its last event.
func (t *Tracker) flush(tile string) {
	on := t.enabled()
	t.mu.Lock()
	th := t.tiles[tile]
	if th == nil {
		t.mu.Unlock()
		return
	}
	th.timer = nil
	now := shown{held: on && len(th.holders) > 0, changed: th.w.count(), sessions: len(th.holders), building: th.flight != nil, tiles: t.sessionTilesLocked(th)}
	changed := now != th.pub
	th.pub = now
	t.gcLocked(tile, th)
	if changed {
		t.inflight++ // until it is published (Activity)
	}
	t.seq++
	t.mu.Unlock()
	if changed {
		t.Publish(events.Event{Type: EventType, Component: tile,
			Data: Event{Held: now.held, Changed: now.changed, Sessions: now.sessions, Building: now.building, Tiles: now.tiles, tile: tile}})
		t.done()
	}
}

// gcLocked drops th when nothing is left of it: no holder, nothing
// withheld, no build, its last event said so and none is pending.
func (t *Tracker) gcLocked(tile string, th *tileHold) {
	if len(th.holders) == 0 && th.w.empty() && th.flight == nil && th.goes == nil && th.pub == (shown{}) && th.timer == nil {
		delete(t.tiles, tile)
	}
}

// ---- the withheld set ----

func (w *withheld) empty() bool { return len(w.paths) == 0 && w.more == 0 && w.saved.IsZero() }

func (w *withheld) count() int { return len(w.paths) + w.more }

func (w *withheld) add(paths []string, restart bool, saved time.Time) {
	if w.paths == nil {
		w.paths = map[string]struct{}{}
	}
	for _, p := range paths {
		if _, ok := w.paths[p]; ok {
			continue
		}
		if len(w.paths) >= MaxPaths {
			w.more++
			continue
		}
		w.paths[p] = struct{}{}
	}
	w.restart = w.restart || restart
	if saved.After(w.saved) {
		w.saved = saved
	}
	if w.saved.IsZero() { // a batch with no time still counts as one
		w.saved = time.Now()
	}
}

func (w *withheld) merge(o withheld) {
	if o.empty() {
		return
	}
	ps := make([]string, 0, len(o.paths))
	for p := range o.paths {
		ps = append(ps, p)
	}
	w.add(ps, o.restart, o.saved)
	w.more += o.more
}

func (w *withheld) sorted() []string {
	if len(w.paths) == 0 {
		return nil
	}
	out := make([]string, 0, len(w.paths))
	for p := range w.paths {
		out = append(out, p)
	}
	slices.Sort(out)
	return out
}

// export is the set as Withheld.
func (w *withheld) export() Withheld {
	return Withheld{Paths: w.sorted(), Changed: w.count(), Restart: w.restart, Saved: w.saved}
}

// take is the set as Withheld, leaving it empty.
func (w *withheld) take() Withheld {
	out := w.export()
	*w = withheld{}
	return out
}

// errNoBuild: the tracker has no Build hook.
var errNoBuild = errors.New("turnhold: nothing builds here")
