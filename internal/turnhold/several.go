package turnhold

// several.go — a session that has several tiles. It holds all of them from
// before its agent has a prompt until the turn ends, and lets go of all in
// one step: nothing of one is driven while another is still held, and what
// is driven (ReleaseAll) is one change of all of them. A tile that another
// session works on as well stays held, as it does today; it is driven when
// that one stops. A build now of several tiles is one build of all of them
// too (BuildAll).
//
// A turn that stops to ask something lets go as well, and goes on while what
// it let go of is still being built. So that build is kept with its tiles
// (tileHold.goes): whoever wants them built meanwhile, tile_build or a
// request of the session's, waits for it and has its answer.
//
// Who asks to drive or build several tiles wants every save made so far in
// it, also those the watcher hasn't handed over yet: a tile whose only saves
// are still there would be left out and go live by itself a moment later. So
// Settle comes first.

import (
	"cmp"
	"context"
	"slices"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/runner"
)

// Held is one tile a session holds, and the reference of the session's token
// for it (auth.TerminalRef): each tile of a session has a token of its own.
type Held struct{ Tile, Ref string }

// Changed is one tile of several and what was withheld for it.
type Changed struct {
	Tile string
	Withheld
}

// LetGo is what a session that had several tiles let go of.
type LetGo struct {
	ID      string
	Tiles   []string  // all the session's
	Changed []Changed // to be driven as one change; empty when it saved nothing since
	Waits   []string  // saved too, and held on: another session works on them
	Paused  []string  // saved while their live reload was paused: that reached nothing (Passed)
	// Built says how it went for each of Changed: who waits for their build
	// has its answer then. It is called once they are built, before the
	// session is told anything; ReleaseAll's return stands for it.
	Built func(map[string]Built)
}

// Built is how a build now went for one tile. Err: nothing was built of it
// (it is gone, its live reload is paused…), and its saves still wait.
type Built struct {
	runner.BuildResult
	Err error
}

// session is one that holds several tiles.
type session struct {
	tiles  []string        // in the session's order: its first tile first
	leaves int             // counts HoldAll's calls: a let-go that a new turn overtook does nothing
	going  bool            // it lets go, once Settle returned
	passed map[string]bool // saved while their live reload was paused (Passed)
}

// HoldAll says that session id works on tiles (on) or no longer does, all of
// them in one step. One tile is Hold. Several are let go once Settle
// returned, without keeping the caller; a turn that starts before that goes
// on holding, and nothing is driven until it ends.
func (t *Tracker) HoldAll(id string, tiles []Held, on bool) {
	switch {
	case t == nil || len(tiles) == 0:
		return
	case len(tiles) == 1:
		t.Hold(tiles[0].Tile, id, tiles[0].Ref, on)
		return
	}
	t.mu.Lock()
	s := t.sessions[id]
	if !on {
		if s == nil || s.going {
			t.mu.Unlock()
			return
		}
		s.going = true
		s.leaves++
		n, all := s.leaves, slices.Clone(s.tiles)
		t.inflight++ // until it let go (Activity)
		t.mu.Unlock()
		go func() {
			defer t.done()
			t.settle(all)
			t.letGo(id, s, n)
		}()
		return
	}
	defer t.mu.Unlock()
	if s == nil {
		s = &session{}
		if t.sessions == nil {
			t.sessions = map[string]*session{}
		}
		t.sessions[id] = s
	}
	s.going = false
	s.leaves++
	for _, h := range tiles {
		if !slices.Contains(s.tiles, h.Tile) {
			s.tiles = append(s.tiles, h.Tile)
		}
	}
	for _, h := range tiles {
		th := t.tiles[h.Tile]
		if th == nil {
			th = t.tileLocked(h.Tile)
		}
		if len(th.holders) == 0 {
			th.since = time.Now()
		}
		th.holders[id] = h.Ref
		t.changedLocked(h.Tile, th)
	}
}

func (t *Tracker) settle(tiles []string) {
	if t.Settle != nil {
		t.Settle(tiles)
	}
}

// Passed says that tiles were saved and that this reached nothing, their
// live reload being paused: nothing is held of them, but a session on
// several tiles hears it at its let-go (LetGo.Paused).
func (t *Tracker) Passed(tiles []string) {
	if t == nil || len(tiles) == 0 {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, s := range t.sessions {
		for _, x := range tiles {
			if slices.Contains(s.tiles, x) {
				if s.passed == nil {
					s.passed = map[string]bool{}
				}
				s.passed[x] = true
			}
		}
	}
}

// letGo is the end of HoldAll's let-go n of session s.
func (t *Tracker) letGo(id string, s *session, n int) {
	t.mu.Lock()
	if t.sessions[id] != s || !s.going || s.leaves != n {
		t.mu.Unlock()
		return
	}
	delete(t.sessions, id)
	now := time.Now() // before anything is read
	l := LetGo{ID: id, Tiles: slices.Clone(s.tiles)}
	f := &flight{done: make(chan struct{}), began: now}
	for _, tile := range s.tiles {
		th := t.tiles[tile]
		if th == nil {
			continue
		}
		delete(th.holders, id)
		switch {
		case len(th.holders) == 0:
			th.since = time.Time{}
			// a build now of it that runs doesn't keep it out: what was saved
			// since is built with the others
			if !th.w.empty() {
				w := th.w.take()
				t.droveLocked(tile, now, w.Restart)
				l.Changed = append(l.Changed, Changed{Tile: tile, Withheld: w})
				th.goes = f
			}
		case !th.w.empty():
			l.Waits = append(l.Waits, tile)
		}
		if s.passed[tile] {
			l.Paused = append(l.Paused, tile)
		}
		t.changedLocked(tile, th)
	}
	t.mu.Unlock()
	l.Built = once(func(res map[string]Built) { t.gone(f, l.Changed, res) })
	if t.ReleaseAll != nil {
		t.ReleaseAll(l)
	}
	l.Built(nil)
}

// gone ends the build f of what was let go of: res is how it went.
func (t *Tracker) gone(f *flight, changed []Changed, res map[string]Built) {
	t.mu.Lock()
	f.res = map[string]Built{}
	for _, ch := range changed {
		b, ok := res[ch.Tile]
		if !ok {
			b.Err = errNoBuild
		}
		f.res[ch.Tile] = b
		if th := t.tiles[ch.Tile]; th != nil && th.goes == f { // else a later let-go drives it by now
			th.goes = nil
			t.changedLocked(ch.Tile, th)
		}
	}
	t.mu.Unlock()
	close(f.done)
}

// TakeBack gives w, which was let go of and isn't built yet, back to tile's
// hold, if the tile is held again and has been saved since: a build now would
// read what the turn that holds it has half written. It goes live with those
// saves then. false: nothing was given back, and it is to be built.
func (t *Tracker) TakeBack(tile string, w Withheld) bool {
	if t == nil || !t.holds(tile) || !t.enabled() {
		return false
	}
	t.settle([]string{tile}) // also what was saved in this moment
	t.mu.Lock()
	defer t.mu.Unlock()
	th := t.tiles[tile]
	if th == nil || len(th.holders) == 0 || th.w.empty() {
		return false
	}
	th.w.add(w.Paths, w.Restart, w.Saved)
	th.w.more += w.Changed - len(w.Paths)
	t.changedLocked(tile, th)
	return true
}

// sessionTilesLocked is how many tiles the session has that has the most
// among th's holders; 0 when each has this one alone.
func (t *Tracker) sessionTilesLocked(th *tileHold) int {
	n := 0
	for id := range th.holders {
		if s := t.sessions[id]; s != nil {
			n = max(n, len(s.tiles))
		}
	}
	return n
}

// ChangedOf is the tiles whose saves wait for a build (or are being built)
// among those of the session on several tiles that holds own with the token
// ref names, in the session's order; nil when tile isn't one of its tiles
// too. It decides, cheaply, whether its request to tile is built for first.
func (t *Tracker) ChangedOf(own, ref, tile string) []string {
	if t == nil || ref == "" {
		return nil
	}
	out := t.changedOf(own, ref, tile)
	if len(out) == 0 || !t.enabled() { // the setting is a file: read last
		return nil
	}
	return out
}

func (t *Tracker) changedOf(own, ref, tile string) (out []string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	th := t.tiles[own]
	if th == nil {
		return nil
	}
	for id, r := range th.holders {
		s := t.sessions[id]
		if r != ref || s == nil || !slices.Contains(s.tiles, tile) {
			continue
		}
		return t.waitingLocked(s.tiles)
	}
	return nil
}

// once is f, for its first call alone.
func once(f func(map[string]Built)) func(map[string]Built) {
	var o sync.Once
	return func(res map[string]Built) { o.Do(func() { f(res) }) }
}

// waitingLocked is those of tiles whose saves wait for a build, or are being
// built: by a build now, or since they were let go of.
func (t *Tracker) waitingLocked(tiles []string) (out []string) {
	for _, x := range tiles {
		if th := t.tiles[x]; th != nil && (th.flight != nil || th.goes != nil || !th.w.empty()) {
			out = append(out, x)
		}
	}
	return out
}

// Going reports whether what is saved in tile is on its way: a build of it
// that somebody asked for runs, or that of what a session let go of, or a
// session is about to let go of it.
func (t *Tracker) Going(tile string) bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, s := range t.sessions {
		if s.going && slices.Contains(s.tiles, tile) {
			return true
		}
	}
	th := t.tiles[tile]
	return th != nil && (th.flight != nil || th.goes != nil || len(th.holders) == 0 && !th.w.empty())
}

// Waits is the tiles among tiles whose saves wait for a build, or are being
// built, in their order, once every save made so far is known.
func (t *Tracker) Waits(tiles []string) []string {
	if t == nil {
		return nil
	}
	t.settle(tiles)
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.waitingLocked(tiles)
}

// BuildAll is BuildNow for several tiles as one build: they take over
// together. A build of one of them that runs, a build now or that of what was
// let go of, is waited for first. Its answer stands for these tiles when it
// is of exactly them and nothing was saved since. Of any other, those it
// built well, with nothing saved since, have their answer and are left as
// they are; the rest is built, and so is what was given back (TakeBack).
func (t *Tracker) BuildAll(ctx context.Context, tiles []string) (map[string]Built, error) {
	out := map[string]Built{}
	left := slices.Clone(tiles)
	for len(left) > 0 {
		t.mu.Lock()
		var runs *flight
		saved := map[string]bool{}
		for _, x := range left {
			th := t.tiles[x]
			if th == nil {
				continue
			}
			if runs == nil {
				runs = cmp.Or(th.flight, th.goes)
			}
			saved[x] = !th.w.empty()
		}
		f := runs
		if runs == nil {
			f = t.takeOffLocked(left)
		}
		t.mu.Unlock()
		select {
		case <-f.done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		all := runs == nil || f.of(left) && !slices.ContainsFunc(left, func(x string) bool { return saved[x] })
		left = slices.DeleteFunc(left, func(x string) bool {
			b, ok := f.res[x]
			if all && !b.Held || ok && !saved[x] && b.OK && b.Err == nil {
				out[x] = b
				return true
			}
			return false
		})
	}
	return out, nil
}

// takeOffLocked begins the build of tiles, which nothing builds.
func (t *Tracker) takeOffLocked(tiles []string) *flight {
	f := &flight{done: make(chan struct{}), began: time.Now()}
	took := make([]Changed, len(tiles))
	ws := make([]withheld, len(tiles))
	for i, x := range tiles {
		th := t.tiles[x]
		if th == nil {
			th = t.tileLocked(x)
		}
		th.flight = f
		ws[i], th.w = th.w, withheld{}
		took[i] = Changed{Tile: x, Withheld: ws[i].export()}
		t.changedLocked(x, th)
	}
	go t.flyAll(f, took, ws)
	return f
}

// of: the flight builds exactly tiles.
func (f *flight) of(tiles []string) bool {
	for _, x := range tiles {
		if _, ok := f.res[x]; !ok {
			return false
		}
	}
	return len(f.res) == len(tiles)
}

// flyAll is fly for a build of several tiles.
func (t *Tracker) flyAll(f *flight, took []Changed, ws []withheld) {
	ctx, cancel := context.WithTimeout(context.Background(), buildTimeout)
	defer cancel()
	res := map[string]Built{}
	if t.BuildEach != nil {
		res = t.BuildEach(ctx, took)
	}
	type rel struct {
		tile string
		w    Withheld
	}
	var out []rel
	t.mu.Lock()
	f.res = map[string]Built{}
	for i, c := range took {
		b, ok := res[c.Tile]
		if !ok {
			b.Err = errNoBuild
		}
		f.res[c.Tile] = b
		th := t.tiles[c.Tile]
		th.flight = nil
		if b.Err != nil {
			th.w.merge(ws[i])
		} else {
			t.droveLocked(c.Tile, f.began, true)
		}
		if w, release := t.releaseLocked(c.Tile, th); release {
			out = append(out, rel{c.Tile, w})
		}
		t.changedLocked(c.Tile, th)
	}
	t.mu.Unlock()
	close(f.done)
	for _, r := range out {
		t.released(r.tile, r.w)
	}
}
