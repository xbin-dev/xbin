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
//     else would tell (tellFailed, term.Manager.AgentTell).
//   - A build now of all of them (buildEach): tile_build without a tile, and
//     a request with one of the session's tokens to one of its tiles
//     (buildSeveralFirst).
//   - Before each, every save made so far is waited for (settleSaves): a
//     tile saved in the last moment would go live by itself otherwise.

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/runner"
	"github.com/xbin-dev/xbin/internal/term"
	"github.com/xbin-dev/xbin/internal/turnhold"
	"github.com/xbin-dev/xbin/internal/util"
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
}

// several is what the hooks of a session on several tiles need.
type several struct {
	reg     *registry.Registry
	gate    liveGate
	hub     *events.Hub
	run     together
	failing func(tile, dep string) bool                                         // the deployment's last build or start failed
	rest    func(id string) (mark uint64, rests, inTurn bool)                   // term.Manager.AgentRest
	tell    func(ctx context.Context, id string, mark uint64, text string) bool // term.Manager.AgentTell

	mu sync.Mutex
	// owed is what didn't build or start when a session let go of its tiles
	// to ask its person something, and is told once its turn ends:
	// session → tile
	owed map[string]map[string]runner.BuildResult
}

// wireSeveral is setupTurnHold's part for sessions on several tiles.
func (st *State) wireSeveral(t *turnhold.Tracker, gate liveGate) {
	sv := &several{reg: st.Reg, gate: gate, hub: st.Hub, run: st.Run,
		failing: func(tile, dep string) bool { return st.Run.DeploymentStatus(tile, dep).Error != "" }}
	t.Settle = st.settleSaves
	t.ReleaseAll = sv.release
	t.BuildEach = sv.buildEach
	if st.Term != nil {
		sv.rest, sv.tell = st.Term.AgentRest, st.Term.AgentTell
		st.Term.TurnHold = func(id string, tiles []term.HeldTile, on bool) {
			hs := make([]turnhold.Held, len(tiles))
			for i, h := range tiles {
				hs[i] = turnhold.Held(h)
			}
			t.HoldAll(id, hs, on)
		}
	}
}

// settleSaves returns once the save router knows of every save made so far.
func (st *State) settleSaves() {
	if st.watcher == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), settleMax)
	defer cancel()
	if err := st.watcher.HandOver(ctx); err != nil {
		slog.Debug("the saves made so far were not waited for", "err", err)
	}
}

// release drives what session id, which had tiles, let go of, as one change,
// and tells its agent what of it doesn't run. changed may be empty.
func (sv *several) release(id string, tiles []string, changed []turnhold.Changed) {
	var mark uint64
	rests, inTurn := false, false
	if sv.rest != nil {
		mark, rests, inTurn = sv.rest(id) // before anything is built: who writes meanwhile is heard
	}
	sv.owe(id, changed, sv.drive(changed))
	for !inTurn { // else it waits for its person: told when the turn ends
		owed := sv.settled(id)
		if !rests || len(owed) == 0 || sv.tellFailed(id, mark, tiles, owed) {
			return
		}
		// Somebody wrote while the tiles were built: it is told once that
		// turn has ended. Or it was told often enough.
		sv.owe(id, nil, owed)
		was := mark
		mark, rests, inTurn = sv.rest(id)
		rests = rests && mark != was
	}
}

// drive is routeBatch for several tiles: the targets that nothing keeps are
// one group, and their pages reload once it has taken over.
func (sv *several) drive(changed []turnhold.Changed) (failed []runner.BuildResult) {
	reload, restart, saved := map[string]*registry.Component{}, map[string]bool{}, map[string]time.Time{}
	for _, ch := range changed {
		if c, ok := sv.reg.Component(ch.Tile); ok && !c.Sealed && sv.gate != nil {
			reload[ch.Tile], restart[ch.Tile], saved[ch.Tile] = c, ch.Restart, ch.Saved
		}
	}
	if len(reload) == 0 {
		return nil
	}
	var group []liveTarget
	routeBatch(reload, restart, sv.gate, sv.hub, func(c *registry.Component, dep string) { sv.run.ChangedSaved(c, dep, saved[c.Path]) },
		func(lt liveTarget) bool {
			if _, guarded := sv.gate.Branches(lt.c.Path, lt.dep); guarded {
				return false
			}
			group = append(group, lt)
			return true
		})
	cs := sv.group(group, func(lt liveTarget) runner.Change {
		return runner.Change{C: lt.c, Dep: lt.dep, Rebuild: lt.restart, Saved: saved[lt.c.Path]}
	})
	ctx, cancel := context.WithTimeout(context.Background(), releaseMax)
	defer cancel()
	sv.run.Together(ctx, cs, false, func(i int, res runner.BuildResult) {
		sv.hub.Publish(group[i].event())
		if !res.OK && !res.Stopped {
			failed = append(failed, res)
		}
		if aware, _ := sv.gate.Branches(group[i].c.Path, group[i].dep); aware {
			sv.gate.NoteBranch(group[i].c.Path)
		}
	})
	slices.SortFunc(failed, func(a, b runner.BuildResult) int { return cmp.Compare(a.Tile, b.Tile) })
	return failed
}

// group is targets, by path, as the runner's changes.
func (sv *several) group(targets []liveTarget, as func(liveTarget) runner.Change) []runner.Change {
	slices.SortFunc(targets, func(a, b liveTarget) int { return cmp.Compare(a.c.Path, b.c.Path) })
	cs := make([]runner.Change, len(targets))
	for i, lt := range targets {
		cs[i] = as(lt)
	}
	return cs
}

// owe notes what of changed failed; a tile that built since is owed no more.
func (sv *several) owe(id string, changed []turnhold.Changed, failed []runner.BuildResult) {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	owed := sv.owed[id]
	for _, ch := range changed {
		delete(owed, ch.Tile)
	}
	if len(failed) > 0 && owed == nil {
		if sv.owed == nil {
			sv.owed = map[string]map[string]runner.BuildResult{}
		}
		owed = map[string]runner.BuildResult{}
		sv.owed[id] = owed
	}
	for _, res := range failed {
		owed[res.Tile] = res
	}
	if len(owed) == 0 {
		delete(sv.owed, id)
	}
}

// settled takes what session id is owed, but for what runs by now: a start
// that was tried again, or a save of somebody else's.
func (sv *several) settled(id string) []runner.BuildResult {
	sv.mu.Lock()
	owed := sv.owed[id]
	delete(sv.owed, id)
	sv.mu.Unlock()
	var out []runner.BuildResult
	for _, res := range owed {
		if sv.failing == nil || sv.failing(res.Tile, cmp.Or(res.Deployment, util.MainDeployment)) {
			out = append(out, res)
		}
	}
	slices.SortFunc(out, func(a, b runner.BuildResult) int { return cmp.Compare(a.Tile, b.Tile) })
	return out
}

func (sv *several) tellFailed(id string, mark uint64, tiles []string, failed []runner.BuildResult) (told bool) {
	if sv.tell == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	told = sv.tell(ctx, id, mark, failedWords(tiles, failed))
	slog.Info("a session's tiles went live, not all of them", "session", id, "failed", len(failed), "agentTold", told)
	return told
}

// failedWords tells an agent which of the tiles it changed don't run, and
// why.
func failedWords(tiles []string, failed []runner.BuildResult) string {
	names := make([]string, len(failed))
	for i, res := range failed {
		names[i] = res.Tile
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Your turn ended and what you changed in this session's tiles went live, except in %s.\n", andList(names))
	room := 12000 / len(failed)
	for _, res := range failed {
		what := "doesn't start"
		if res.Phase == runner.PhaseBuild {
			what = "doesn't build"
		}
		serves := "nothing serves it now, and a request to it gets this error"
		if res.Gen > 0 {
			serves = "its version from before serves on"
			if len(tiles) > len(failed) {
				serves += ", beside the new versions of the others"
			}
		}
		fmt.Fprintf(&b, "\n%s %s; %s.\n%s\n", res.Tile, what, serves, clipText(strings.TrimSpace(res.Error), room))
		if len(res.Log) > 0 {
			fmt.Fprintf(&b, "Its log:\n%s\n", clipText(strings.Join(res.Log, "\n"), room/2))
		}
	}
	b.WriteString("\nMend this now. tile_build builds what you save and says how it went; what is saved when this turn ends goes live as before.")
	return b.String()
}

// clipText is s, at most n bytes of it, cut at a line where one is near.
func clipText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = strings.ToValidUTF8(s[:n], "")
	if i := strings.LastIndexByte(s, '\n'); i > n/2 {
		s = s[:i]
	}
	return s + "\n[cut]"
}

// andList is names as a sentence has them.
func andList(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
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
			out[ch.Tile] = turnhold.Built{Err: &dpe{Status: http.StatusNotFound, Msg: "no such tile: " + ch.Tile}}
			continue
		}
		lt, err := buildTarget(sv.gate, c)
		if err != nil {
			out[ch.Tile] = turnhold.Built{Err: err}
			continue
		}
		group = append(group, lt)
	}
	cs := sv.group(group, func(lt liveTarget) runner.Change { return runner.Change{C: lt.c, Dep: lt.dep, Rebuild: true} })
	sv.run.Together(ctx, cs, true, func(i int, res runner.BuildResult) {
		sv.hub.Publish(group[i].event())
		out[group[i].c.Path] = turnhold.Built{BuildResult: res}
	})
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
