package turnhold

// several.go — a session that has several tiles. It holds all of them from
// before its agent has a prompt until the turn ends, and lets go of all in
// one step: nothing of one is driven while another is still held, and what
// is driven (ReleaseAll) is one change of all of them. A tile that another
// session works on as well stays held, as it does today; it is driven when
// that one stops. A build now of several tiles is one build of all of them
// too (BuildAll).
//
// Who asks to drive or build several tiles wants every save made so far in
// it, also those the watcher hasn't handed over yet: a tile whose only saves
// are still there would be left out and go live by itself a moment later. So
// Settle comes first.

import (
	"context"
	"slices"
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

// Built is how a build now went for one tile. Err: nothing was built of it
// (it is gone, its live reload is paused…), and its saves still wait.
type Built struct {
	runner.BuildResult
	Err error
}

// session is one that holds several tiles.
type session struct {
	tiles  []string // in the session's order: its first tile first
	leaves int      // counts HoldAll's calls: a let-go that a new turn overtook does nothing
	going  bool     // it lets go, once Settle returned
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
		n := s.leaves
		t.inflight++ // until it let go (Activity)
		t.mu.Unlock()
		go func() {
			defer t.done()
			t.settle()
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

func (t *Tracker) settle() {
	if t.Settle != nil {
		t.Settle()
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
	var drive []Changed
	for _, tile := range s.tiles {
		th := t.tiles[tile]
		if th == nil {
			continue
		}
		delete(th.holders, id)
		if len(th.holders) == 0 {
			th.since = time.Time{}
			// a build now of it that runs doesn't keep it out: what was saved
			// since is built with the others
			if !th.w.empty() {
				w := th.w.take()
				t.droveLocked(tile, now, w.Restart)
				drive = append(drive, Changed{Tile: tile, Withheld: w})
			}
		}
		t.changedLocked(tile, th)
	}
	t.mu.Unlock()
	if t.ReleaseAll != nil {
		t.ReleaseAll(id, slices.Clone(s.tiles), drive)
	}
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

// waitingLocked is those of tiles whose saves wait for a build, or are being
// built.
func (t *Tracker) waitingLocked(tiles []string) (out []string) {
	for _, x := range tiles {
		if th := t.tiles[x]; th != nil && (th.flight != nil || !th.w.empty()) {
			out = append(out, x)
		}
	}
	return out
}

// Waits is the tiles among tiles whose saves wait for a build, or are being
// built, in their order, once every save made so far is known.
func (t *Tracker) Waits(tiles []string) []string {
	if t == nil {
		return nil
	}
	t.settle()
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.waitingLocked(tiles)
}

// BuildAll is BuildNow for several tiles as one build: they take over
// together. A build now of one of them that runs is waited for first, and
// joined when it is of exactly these tiles and nothing was saved since.
func (t *Tracker) BuildAll(ctx context.Context, tiles []string) (map[string]Built, error) {
	if len(tiles) == 0 {
		return nil, nil
	}
	for {
		t.mu.Lock()
		var runs *flight
		fresh := true
		for _, x := range tiles {
			th := t.tiles[x]
			if th == nil {
				continue
			}
			if th.flight != nil && runs == nil {
				runs = th.flight
			}
			fresh = fresh && th.w.empty()
		}
		if runs != nil {
			t.mu.Unlock()
			select {
			case <-runs.done:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			if fresh && runs.of(tiles) {
				return runs.res, nil
			}
			continue
		}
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
		t.mu.Unlock()
		go t.flyAll(f, took, ws)
		select {
		case <-f.done:
			return f.res, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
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
