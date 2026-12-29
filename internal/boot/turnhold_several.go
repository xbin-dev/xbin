package boot

// turnhold_several.go — sessions on several tiles, wired into the daemon
// (internal/turnhold/several.go, runner/together.go): what such a session
// lets go of at its turn's end, or builds before it, is one change. Its
// tiles build at once and take over together, and their pages reload after
// that.
//
//   - A turn's end (releaseSeveral): what each tile's saves drive is asked
//     as for one tile. A paused tile yields nothing, one whose target is
//     assigned a branch goes its own way through the branch check, the rest
//     is one group.
//   - That builds and starts every backend it changed that may run, also
//     one that wasn't running (runner.Together): the agent has gone, and its
//     person looks at one of the tiles at most.
//   - What of it doesn't build or start is told to the agent, which nobody
//     else would tell (turnhold_told.go).
//   - A build now of all of them (buildEach): tile_build without a tile, and
//     a request with one of the session's tokens to one of its tiles
//     (buildSeveralFirst).
//   - Before each, every save made in these tiles so far is waited for
//     (settleSaves): a tile saved in the last moment would go live by itself
//     otherwise.
//   - A tile that has to wait for its turn to compile may be held and saved
//     again by then: its change is given back, and goes live with those saves
//     (runner.Change.Back, turnhold.Tracker.TakeBack).
//   - A tile that fails has its pages reloaded right before that is said, as
//     after any save (goTogether): a reload ends a failure for whoever shows
//     one.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/runner"
	"github.com/xbin-dev/xbin/internal/term"
	"github.com/xbin-dev/xbin/internal/turnhold"
)

const (
	// settleMax bounds the wait for the watcher's consumer: past it a turn
	// lets go with what is known.
	settleMax = 5 * time.Second
	// releaseMax bounds a turn's end's builds, as a save's rebuild is.
	releaseMax = 10 * time.Minute
)

// together is what drives several tiles as one change (*runner.Runner).
type together interface {
	Together(ctx context.Context, cs []runner.Change, now bool, each func(i int, res runner.BuildResult))
	ChangedSaved(c *registry.Component, dep string, saved time.Time)
	BeforeError(tile, dep string, do func()) (cancel func())
}

// several is what the hooks of a session on several tiles need.
type several struct {
	reg     *registry.Registry
	gate    liveGate
	hub     *events.Hub
	run     together
	failing func(tile, dep string) string                                       // why the deployment's last build or start failed; ""
	waits   func(tile string) bool                                              // saves of it wait for another session
	back    func(tile string, w turnhold.Withheld) bool                         // turnhold.Tracker.TakeBack; nil: never
	rest    func(id string) (mark uint64, rests, inTurn bool)                   // term.Manager.AgentRest
	tell    func(ctx context.Context, id string, mark uint64, text string) bool // term.Manager.AgentTell
	goesOn  func(id string) string                                              // term.Manager.StandsFor; nil: none is opened again

	mu   sync.Mutex
	news map[string]*news // by session: what its agent hasn't been told (turnhold_told.go)
}

// wireSeveral is setupTurnHold's part for sessions on several tiles.
func (st *State) wireSeveral(t *turnhold.Tracker, gate liveGate) {
	sv := &several{reg: st.Reg, gate: gate, hub: st.Hub, run: st.Run,
		failing: func(tile, dep string) string { return st.Run.DeploymentStatus(tile, dep).Error },
		waits:   func(tile string) bool { h := t.StatusOf(tile); return h.Held && h.Changed > 0 },
		back:    t.TakeBack}
	st.several = sv
	st.settling = &settling{saves: st.settleSaves, going: st.goesLive}
	t.Settle = st.settleSaves
	t.ReleaseAll = func(l turnhold.LetGo) {
		defer st.settling.driven(l.ID)()
		sv.release(l)
	}
	t.BuildEach = sv.buildEach
	if st.Term != nil {
		sv.rest, sv.tell, sv.goesOn = st.Term.AgentRest, st.Term.AgentTell, st.Term.StandsFor
		st.settling.starter, st.settling.told = st.Term.AgentStarter, st.Broker.NotifyHolder
		st.Term.TurnHold = func(id string, tiles []term.HeldTile, on bool) {
			hs := make([]turnhold.Held, len(tiles))
			for i, h := range tiles {
				hs[i] = turnhold.Held(h)
			}
			st.settling.turn(id, hs, on)
			t.HoldAll(id, hs, on)
		}
	}
}

// settleSaves returns once the save router knows of every save made in tiles
// so far. Everybody else's saves keep their debounce: a tile that has nothing
// to do with the session isn't built from half of what somebody saves.
func (st *State) settleSaves(tiles []string) {
	if st.watcher == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), settleMax)
	defer cancel()
	err := st.watcher.HandOver(ctx, func(path string) bool {
		c, _, ok := st.Reg.Resolve(path)
		return ok && slices.Contains(tiles, c.Path)
	})
	if err != nil {
		slog.Debug("the saves made so far were not waited for", "err", err)
	}
}

// notePaused tells hold of the tiles among reload whose live reload is
// paused: their saves reach nothing, so the router never asks about them
// (turnhold.Tracker.Passed).
func notePaused(hold *turnhold.Tracker, gate liveGate, reload map[string]*registry.Component) {
	var tiles []string
	for tile := range reload {
		if _, attached := gate.LiveReload(tile); !attached {
			tiles = append(tiles, tile)
		}
	}
	hold.Passed(tiles)
}

// release drives what a session that had several tiles let go of, as one
// change, and tells its agent what of it doesn't run.
func (sv *several) release(l turnhold.LetGo) {
	n := sv.begin(l.ID)
	built := sv.drive(l.Changed, func(tile string) { sv.passedCheck(l.ID, n, tile) })
	sv.note(l, n, built)
	l.Built(built)
	if sv.end(l.ID) {
		sv.tellNews(l.ID)
	}
}

// drive is routeBatch for several tiles: the targets that nothing keeps are
// one group, and their pages reload once it has taken over. It answers for
// each of changed; the one that nothing was built of says why. passed is
// called for a tile that goes live by itself, once its branch was checked.
func (sv *several) drive(changed []turnhold.Changed, passed func(tile string)) map[string]turnhold.Built {
	out := map[string]turnhold.Built{}
	reload, restart, saved := map[string]*registry.Component{}, map[string]bool{}, map[string]time.Time{}
	was := map[string]turnhold.Withheld{}
	for _, ch := range changed {
		c, ok := sv.reg.Component(ch.Tile)
		if !ok || c.Sealed || sv.gate == nil {
			out[ch.Tile] = turnhold.Built{Err: noSuchTile(ch.Tile)}
			continue
		}
		reload[ch.Tile], restart[ch.Tile], saved[ch.Tile], was[ch.Tile] = c, ch.Restart, ch.Saved, ch.Withheld
		if _, err := buildTarget(sv.gate, c); err != nil {
			out[ch.Tile] = turnhold.Built{Err: err}
		}
	}
	if len(reload) == 0 {
		return out
	}
	var group []liveTarget
	routeBatch(reload, restart, checkedGate{sv.gate, passed}, sv.hub, func(c *registry.Component, dep string) { sv.run.ChangedSaved(c, dep, saved[c.Path]) },
		func(lt liveTarget) bool {
			if _, guarded := sv.gate.Branches(lt.c.Path, lt.dep); guarded {
				return false
			}
			group = append(group, lt)
			return true
		})
	ctx, cancel := context.WithTimeout(context.Background(), releaseMax)
	defer cancel()
	sv.goTogether(ctx, group, false, func(lt liveTarget) runner.Change {
		ch := runner.Change{C: lt.c, Dep: lt.dep, Rebuild: lt.restart, Saved: saved[lt.c.Path]}
		if sv.back != nil {
			ch.Back = func() bool { return sv.back(lt.c.Path, was[lt.c.Path]) }
		}
		return ch
	}, func(lt liveTarget, res runner.BuildResult) {
		if res.Held {
			out[lt.c.Path] = turnhold.Built{BuildResult: res, Err: errHeldAgain}
			return
		}
		out[lt.c.Path] = turnhold.Built{BuildResult: res}
		if aware, _ := sv.gate.Branches(lt.c.Path, lt.dep); aware {
			sv.gate.NoteBranch(lt.c.Path)
		}
	})
	return out
}

// checkedGate says when a tile passed the branch check it was handed to.
type checkedGate struct {
	liveGate
	passed func(tile string)
}

func (g checkedGate) GuardBatch(c *registry.Component, dep string, restart bool, deploy func(bool)) {
	g.liveGate.GuardBatch(c, dep, restart, func(restart bool) {
		deploy(restart)
		g.passed(c.Path)
	})
}

// goTogether builds targets as one change, has the pages of each reload once,
// and calls each with how it went. The pages of all reload after they took
// over. Those of one that fails reload right before that is said, which is
// the order after any save: a reload that came later would say that all is
// well. A failure that was said before this began, by a build that somebody
// asked for, is said again after the reload.
func (sv *several) goTogether(ctx context.Context, targets []liveTarget, now bool, as func(liveTarget) runner.Change, each func(liveTarget, runner.BuildResult)) {
	slices.SortFunc(targets, func(a, b liveTarget) int { return cmp.Compare(a.c.Path, b.c.Path) })
	cs := make([]runner.Change, len(targets))
	said := make([]atomic.Bool, len(targets))
	for i, lt := range targets {
		cs[i] = as(lt)
		defer sv.run.BeforeError(lt.c.Path, lt.dep, func() {
			said[i].Store(true)
			sv.hub.Publish(lt.event())
		})()
	}
	sv.run.Together(ctx, cs, now, func(i int, res runner.BuildResult) {
		lt := targets[i]
		if res.Held { // nothing of it was built, and its pages are as they were
			each(lt, res)
			return
		}
		if res.OK || !said[i].Load() {
			sv.hub.Publish(lt.event())
			if !res.OK && !res.Stopped && ctx.Err() == nil && sv.failing != nil {
				if why := sv.failing(lt.c.Path, lt.dep); why != "" {
					sv.hub.Publish(lt.failure(why))
				}
			}
		}
		each(lt, res)
	})
}

// errHeldAgain: a turn was writing in the tile by the time it was to be built.
var errHeldAgain = errors.New("it is being changed again, and goes live with that")

func noSuchTile(tile string) error {
	return &dpe{Status: http.StatusNotFound, Msg: "no such tile: " + tile}
}

// buildEach builds and reloads several tiles now, as one change
// (turnhold.Tracker.BuildEach). One that builds nothing now (it is gone, its
// live reload is paused or goes to a target assigned a branch) is answered
// with why, and the others go on.
func (sv *several) buildEach(ctx context.Context, changed []turnhold.Changed) map[string]turnhold.Built {
	out := map[string]turnhold.Built{}
	var group []liveTarget
	for _, ch := range changed {
		c, ok := sv.reg.Component(ch.Tile)
		if !ok || c.Sealed || sv.gate == nil {
			out[ch.Tile] = turnhold.Built{Err: noSuchTile(ch.Tile)}
			continue
		}
		lt, err := buildTarget(sv.gate, c)
		if err != nil {
			out[ch.Tile] = turnhold.Built{Err: err}
			continue
		}
		group = append(group, lt)
	}
	sv.goTogether(ctx, group, true, func(lt liveTarget) runner.Change { return runner.Change{C: lt.c, Dep: lt.dep, Rebuild: true} },
		func(lt liveTarget, res runner.BuildResult) { out[lt.c.Path] = turnhold.Built{BuildResult: res} })
	return out
}

// buildSeveralFirst is the proxy's BuildFirst for a request with a token of a
// session on several tiles to one of them: every tile of the session whose
// saves wait is built first, together, since what the called tile calls in
// turn has to be what the session wrote too. nil: nothing was built.
func buildSeveralFirst(ctx context.Context, t *turnhold.Tracker, p auth.Principal, tile string) http.Header {
	tiles := t.ChangedOf(p.Component, p.TermRef, tile)
	if len(tiles) == 0 {
		return nil
	}
	res, err := t.BuildAll(ctx, tiles)
	if err != nil {
		return nil
	}
	return buildAllHeaders(tiles, res)
}

// headerTiles is how many tiles a build's headers name.
const headerTiles = 20

// buildAllHeaders is several tiles' build as response headers: what
// buildHeaders says for one, once for all.
func buildAllHeaders(tiles []string, res map[string]turnhold.Built) http.Header {
	var built, failed, errs []string
	phase, ms := "", int64(0)
	for _, x := range tiles {
		b := res[x]
		if b.Err != nil { // nothing was built of it
			continue
		}
		ms = max(ms, b.DurationMs)
		built = append(built, x)
		if !b.OK {
			phase = cmp.Or(phase, b.Phase)
			failed = append(failed, x)
			errs = append(errs, x+": "+oneLine(b.Error, 300))
		}
	}
	if len(built) == 0 {
		return nil
	}
	names := func(xs []string) string {
		more := ""
		if len(xs) > headerTiles {
			more = fmt.Sprintf(",+%d", len(xs)-headerTiles)
			xs = xs[:headerTiles]
		}
		return oneLine(strings.Join(xs, ",")+more, 4096)
	}
	h := http.Header{}
	if len(failed) == 0 {
		h.Set(headerBuild, fmt.Sprintf("ok; ms=%d; tiles=%s", ms, names(built)))
		return h
	}
	h.Set(headerBuild, fmt.Sprintf("failed; phase=%s; ms=%d; tiles=%s; failed=%s", phase, ms, names(built), names(failed)))
	h.Set(headerBuildError, oneLine(strings.Join(errs[:min(len(errs), 5)], " | "), 1500))
	return h
}
