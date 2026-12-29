package boot

// turnhold_told.go — what xbind tells the agent of a session on several
// tiles after its turn (term.Manager.AgentTell): which of the tiles it
// changed don't build or start and why, which are live, and which are not
// for another reason. Nobody else would tell it: the turn has ended, and it
// asked for no build. Nothing is said while all that was built runs.
//
// A session can let go more than once while its tiles are built: its turn
// stops at a question, goes on and ends. What each let-go did is noted here
// tile by tile, and the one that is done last tells it all, if the agent
// rests by then; if a turn runs, that turn's end does. A build that
// tile_build began counts as one of them: it goes on where its call was
// answered that it still runs, and the agent may end its turn instead of
// calling again. What the agent was answered by tile_build isn't news. A
// session that is opened again on more tiles takes along what its agent
// hasn't been told.

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/runner"
	"github.com/xbin-dev/xbin/internal/turnhold"
	"github.com/xbin-dev/xbin/internal/util"
)

// news is what became of a session's changes since its agent was last told.
type news struct {
	n       int // the let-gos so far, and the builds of tile_build
	driving int // those of them whose tiles are still built
	at      map[string]outcome
	forget  []func() // drop what tile_build has to say of builds that nobody came back for
}

// put keeps o, unless a later let-go or build has said how tile stands.
func (s *news) put(tile string, o outcome) {
	if s.at[tile].n <= o.n {
		s.at[tile] = o
	}
}

// outcome is what became of the changes in one tile.
type outcome struct {
	n    int // the let-go it is of: a later one's counts
	kind int
	res  runner.BuildResult // wentLive, wentWrong
}

const (
	wentLive  = iota
	wentWrong // it doesn't build or start
	answered  // …and tile_build has told the agent so
	stopped   // its backend was stopped, or may not run now
	waiting   // another session works on it, or its own does again
	paused    // its live reload is paused
	checked   // it goes live by itself, if its work tree is on the branch its deployment is assigned
)

// begin counts a let-go of session id, and answers its number.
func (sv *several) begin(id string) int {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	s := sv.newsLocked(id)
	s.n++
	s.driving++
	return s.n
}

// end says that a let-go's tiles are built; last: no other's are being built.
func (sv *several) end(id string) (last bool) {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	s := sv.newsLocked(id)
	s.driving--
	return s.driving == 0
}

func (sv *several) newsLocked(id string) *news {
	s := sv.news[id]
	if s == nil {
		if sv.news == nil {
			sv.news = map[string]*news{}
		}
		s = &news{at: map[string]outcome{}}
		sv.news[id] = s
	}
	return s
}

// note keeps what let-go n came to.
func (sv *several) note(l turnhold.LetGo, n int, built map[string]turnhold.Built) {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	s := sv.newsLocked(l.ID)
	put := func(tile string, o outcome) { o.n = n; s.put(tile, o) }
	for _, ch := range l.Changed {
		switch b, ok := built[ch.Tile]; {
		case !ok:
		case b.Held:
			put(ch.Tile, outcome{kind: waiting})
		case b.Err != nil:
			if c, ok := sv.reg.Component(ch.Tile); !ok || c.Sealed || sv.gate == nil {
				continue // it is gone
			} else if _, attached := sv.gate.LiveReload(ch.Tile); !attached {
				put(ch.Tile, outcome{kind: paused})
			} else if s.at[ch.Tile].n < n { // else it has passed its check already
				put(ch.Tile, outcome{kind: checked})
			}
		case b.OK:
			put(ch.Tile, outcome{kind: wentLive, res: b.BuildResult})
		case b.Stopped:
			put(ch.Tile, outcome{kind: stopped})
		default:
			put(ch.Tile, outcome{kind: wentWrong, res: b.BuildResult})
		}
	}
	for _, tile := range l.Waits {
		put(tile, outcome{kind: waiting})
	}
	for _, tile := range l.Paused {
		if _, ok := built[tile]; !ok {
			put(tile, outcome{kind: paused})
		}
	}
}

// builds counts a build that the agent of session id asks for (tile_build).
// ended notes how it went, as a let-go's: if the agent has no answer when its
// turn ends, or later, it is told. forget is called before it is, and at a
// turn's end that has nothing to tell: what tile_build would still answer is
// of code from before that. told says that the agent has been answered so:
// that isn't told again, also when a let-go from before still builds it.
func (sv *several) builds(id string) (ended func(forget func(), built ...runner.BuildResult), told func(built ...runner.BuildResult)) {
	if sv == nil {
		return func(func(), ...runner.BuildResult) {}, func(...runner.BuildResult) {}
	}
	n := sv.begin(id)
	ended = func(forget func(), built ...runner.BuildResult) {
		sv.mu.Lock()
		s := sv.newsLocked(id)
		s.forget = append(s.forget, forget)
		for _, res := range built {
			o := outcome{n: n, kind: wentLive, res: res}
			if !res.OK {
				o.kind = wentWrong
			}
			if s.at[res.Tile].n < n { // else the agent has been answered already
				s.at[res.Tile] = o
			}
		}
		sv.mu.Unlock()
		if sv.end(id) {
			sv.tellNews(id)
		}
	}
	told = func(built ...runner.BuildResult) {
		sv.mu.Lock()
		defer sv.mu.Unlock()
		s := sv.news[id]
		if s == nil {
			return
		}
		for _, res := range built {
			o := outcome{n: n, kind: answered, res: res}
			if res.OK {
				o.kind = wentLive
			}
			s.put(res.Tile, o)
		}
	}
	return ended, told
}

// passedCheck says that tile, of let-go n, went live by itself: its branch
// was the right one. Whether it runs is for its own events to say.
func (sv *several) passedCheck(id string, n int, tile string) {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	if s := sv.news[id]; s != nil && s.at[tile].n <= n {
		s.at[tile] = outcome{n: n, kind: answered}
	}
}

// tellNews tells the agent of session id what it doesn't know, unless a
// let-go is still building (its end tells), or a turn runs (that one's does).
func (sv *several) tellNews(id string) {
	for {
		mark, rests, inTurn := uint64(0), false, false
		if sv.rest != nil && sv.tell != nil {
			mark, rests, inTurn = sv.rest(id)
		}
		to := id
		if sv.goesOn != nil {
			to = sv.goesOn(id)
		}
		sv.mu.Lock()
		s := sv.news[id]
		if s == nil || s.driving > 0 || inTurn && to == id {
			sv.mu.Unlock()
			return
		}
		delete(sv.news, id)
		forget := s.forget
		s.forget = nil
		sv.mu.Unlock()
		for _, f := range forget {
			f()
		}
		if to != id { // asked again for that one: its turn may have ended before this was there
			sv.keep(to, s)
			id = to
			continue
		}
		if !rests {
			return
		}
		text := sv.words(s)
		if text == "" {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		told := sv.tell(ctx, id, mark, text)
		cancel()
		slog.Info("a session's tiles went live, not all of them", "session", id, "agentTold", told)
		if told {
			return
		}
		// Somebody wrote since it was asked: it is told once that turn has
		// ended. Or it was told often enough.
		if now, _, inTurn := sv.rest(id); now == mark && !inTurn {
			return
		}
		sv.keep(id, s)
	}
}

// keep puts back what couldn't be told; what a later let-go noted counts.
func (sv *several) keep(id string, was *news) {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	s := sv.newsLocked(id)
	for tile, o := range was.at {
		if _, ok := s.at[tile]; !ok {
			o.n = 0
			s.at[tile] = o
		}
	}
}

// words is what s has to say now, of what is still so; "" when nothing that
// went wrong is.
func (sv *several) words(s *news) string {
	var live, notLive []string
	var bad []runner.BuildResult
	var kept strings.Builder
	keep := func(tile, why string) {
		notLive = append(notLive, tile)
		fmt.Fprintf(&kept, "\n%s isn't live either: %s\n", tile, why)
	}
	tiles := make([]string, 0, len(s.at))
	for tile := range s.at {
		tiles = append(tiles, tile)
	}
	slices.Sort(tiles)
	for _, tile := range tiles {
		o := s.at[tile]
		attached, dep := true, cmp.Or(o.res.Deployment, util.MainDeployment)
		if sv.gate != nil {
			_, attached = sv.gate.LiveReload(tile)
		}
		switch o.kind {
		case wentLive:
			if sv.failing == nil || sv.failing(tile, dep) == "" {
				live = append(live, builtName(o.res))
			}
		case wentWrong:
			if sv.failing == nil || sv.failing(tile, dep) != "" {
				bad = append(bad, o.res)
			}
		case stopped:
			keep(tile, "its backend was stopped, or may not run now.")
		case waiting:
			if sv.waits != nil && sv.waits(tile) {
				keep(tile, "another agent session works on it, and it goes live when that one stops.")
			}
		case paused:
			if !attached {
				keep(tile, "its live reload is paused, so what is saved in it reaches nothing until a person resumes that.")
			}
		case checked:
			if attached {
				keep(tile, "its saves go to a deployment that is assigned a branch, and only while its work tree is on that branch.")
			} else {
				keep(tile, "its work tree isn't on the branch that is assigned to the deployment its saves go to, so its live reload was paused.")
			}
		}
	}
	if len(bad) == 0 {
		return ""
	}
	names := make([]string, len(bad))
	for i, res := range bad {
		names[i] = builtName(res)
	}
	return failedWords(live, bad, append(names, notLive...), kept.String())
}

// builtName names the tile of res, and the deployment where that isn't main.
func builtName(res runner.BuildResult) string {
	if res.Deployment != "" {
		return res.Tile + "+" + res.Deployment
	}
	return res.Tile
}

// failedWords tells an agent which of the tiles it changed don't run, and
// why. live took over, notLive is every one it changed that didn't, kept
// says why of those that aren't among failed.
func failedWords(live []string, failed []runner.BuildResult, notLive []string, kept string) string {
	var b strings.Builder
	if len(live) > 0 {
		fmt.Fprintf(&b, "Your turn ended. What you changed is live in %s, but not in %s.\n", andList(live), andList(notLive))
	} else {
		fmt.Fprintf(&b, "Your turn ended. What you changed in %s isn't live.\n", andList(notLive))
	}
	beside := ""
	switch {
	case len(live) > 3:
		beside = fmt.Sprintf(", beside the new versions of the %d that are live", len(live))
	case len(live) > 1:
		beside = ", beside the new versions of " + andList(live)
	case len(live) == 1:
		beside = ", beside the new version of " + live[0]
	}
	room := 12000 / len(failed)
	for _, res := range failed {
		what := "doesn't start"
		if res.Phase == runner.PhaseBuild {
			what = "doesn't build"
		}
		serves := "nothing serves it now, and a request to it gets this error"
		if res.Gen > 0 {
			serves = "its version from before serves on" + beside
		}
		fmt.Fprintf(&b, "\n%s %s; %s.\n%s", builtName(res), what, serves, fenced(clipText(strings.TrimSpace(res.Error), room)))
		if len(res.Log) > 0 {
			fmt.Fprintf(&b, "Its log:\n%s", fenced(clipText(strings.Join(res.Log, "\n"), room/2)))
		}
	}
	b.WriteString(kept)
	b.WriteString("\nMend this now. tile_build builds what you save and says how it went; what is saved when this turn ends goes live as before.")
	return b.String()
}

// fenced is a program's output as it is, in a message that is drawn as
// markdown: a compiler's "# apps/shop" is no heading.
func fenced(s string) string {
	mark := "```"
	for strings.Contains(s, mark) {
		mark += "`"
	}
	return mark + "\n" + s + "\n" + mark + "\n"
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
