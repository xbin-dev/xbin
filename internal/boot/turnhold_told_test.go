package boot

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/runner"
	"github.com/xbin-dev/xbin/internal/turnhold"
)

// toldRig is a session on apps/a, apps/b and apps/c whose agent keeps what it
// is told. turn: "rests" (it ended by itself), "runs" (or waits for its
// person), "stopped".
type toldRig struct {
	sv      *several
	run     *sevRun
	gate    *sevGate
	turn    string
	mark    uint64
	broken  map[string]bool // what doesn't run now
	waits   map[string]bool // what waits for another session now
	refuses func() bool     // non-nil: the agent isn't told
	told    []string
}

func newToldRig(t *testing.T) *toldRig {
	t.Helper()
	r := &toldRig{turn: "rests", mark: 11, broken: map[string]bool{}, waits: map[string]bool{}}
	r.sv, r.run, r.gate, _ = newSeveral(t)
	r.sv.rest = func(id string) (uint64, bool, bool) { return r.mark, r.turn == "rests", r.turn == "runs" }
	r.sv.failing = func(tile, dep string) string {
		if r.broken[tile] {
			return "it fails"
		}
		return ""
	}
	r.sv.waits = func(tile string) bool { return r.waits[tile] }
	r.sv.tell = func(_ context.Context, id string, mark uint64, text string) bool {
		if r.refuses != nil && r.refuses() || mark != r.mark {
			return false
		}
		r.told = append(r.told, text)
		return true
	}
	return r
}

// fail has the next builds of tile fail with why; "" has them work.
func (r *toldRig) fail(tile, why string) {
	delete(r.run.res, tile)
	if r.broken[tile] = why != ""; why != "" {
		r.run.res[tile] = runner.BuildResult{Phase: runner.PhaseBuild, Error: why, Gen: 4}
	}
}

// letGo lets go of tiles that were changed, and answers what the agent was
// told since the last time.
func (r *toldRig) letGo(tiles ...string) []string {
	r.sv.release(letGo(nil, changedTiles(tiles...)...))
	return r.take()
}

func (r *toldRig) take() []string {
	out := r.told
	r.told = nil
	return out
}

const mendIt = "\nMend this now. tile_build builds what you save and says how it went; what is saved when this turn ends goes live as before."

// Who is told of what failed: an agent at rest, of what still fails, once.
func TestWhoIsTold(t *testing.T) {
	r := newToldRig(t)
	none := func(when string, got []string) {
		t.Helper()
		if len(got) != 0 {
			t.Fatalf("%s: told %q", when, got)
		}
	}
	once := func(when string, got []string, words string) {
		t.Helper()
		if len(got) != 1 || !strings.Contains(got[0], words) {
			t.Fatalf("%s: told %q", when, got)
		}
	}
	none("all of it runs", r.letGo("apps/a", "apps/b"))
	r.fail("apps/b", "main.go:3:1: syntax error")
	once("b fails", r.letGo("apps/a", "apps/b"), "apps/b doesn't build")
	none("the next turn saves nothing", r.letGo())
	r.turn = "runs"
	none("it waits for its person", r.letGo("apps/b"))
	r.turn = "rests"
	once("and its turn ended", r.letGo("apps/a"), "live in apps/a, but not in apps/b.")
	r.turn = "runs"
	r.letGo("apps/b")
	r.broken["apps/b"], r.turn = false, "rests"
	none("it was mended meanwhile, by it or by somebody else", r.letGo())
	r.broken["apps/b"], r.turn = true, "stopped"
	none("its person stopped it", r.letGo("apps/b"))
	r.turn = "rests"
	none("…and wrote nothing since", r.letGo())
	r.run.res["apps/b"] = runner.BuildResult{Stopped: true, Error: "disabled"}
	none("a tile that was disabled is no fault of its code", r.letGo("apps/b"))
	if len(r.sv.news) != 0 {
		t.Errorf("kept %v", r.sv.news)
	}
}

// Somebody writes just as the agent is to be told: it is told when that turn
// has ended, at once where it has by then. An agent that isn't told any more,
// nobody having written, isn't.
func TestToldAfterSomebodyWrote(t *testing.T) {
	r := newToldRig(t)
	r.fail("apps/b", "oops")
	wrote := func(turn string) func() bool {
		did := false
		return func() bool {
			if did {
				return false
			}
			did = true
			r.mark++
			r.turn = turn
			return true
		}
	}
	r.refuses = wrote("runs")
	if got := r.letGo("apps/a", "apps/b"); got != nil {
		t.Fatalf("told %q in somebody's turn", got)
	}
	r.turn = "rests"
	if got := r.letGo("apps/c"); len(got) != 1 || !strings.Contains(got[0], "live in apps/a and apps/c, but not in apps/b.") {
		t.Fatalf("after that turn it was told %q", got)
	}
	r.refuses = wrote("rests")
	if got := r.letGo("apps/b"); len(got) != 1 {
		t.Fatalf("that turn had ended: told %q", got)
	}
	r.refuses = func() bool { return true }
	if got := r.letGo("apps/b"); got != nil || len(r.sv.news) != 0 {
		t.Fatalf("told %q, kept %v", got, r.sv.news)
	}
}

// began lets go of tiles and returns while they are built; the answer ends
// their build and the let-go. n is which build it is of all of the rig's.
func (r *toldRig) began(tiles ...string) (end func()) {
	building, goOn, gone := make(chan struct{}), make(chan struct{}), make(chan struct{})
	was := r.run.during
	r.run.during = func(int) { close(building); <-goOn }
	go func() {
		defer close(gone)
		r.sv.release(letGo(nil, changedTiles(tiles...)...))
	}()
	<-building
	r.run.during = was
	return func() { close(goOn); <-gone }
}

// A turn lets go at a question, goes on, and ends while that is still being
// built: the let-go that is done last tells the agent, if it rests by then.
// Nothing is told twice for one build, and nothing is forgotten.
func TestOverlappingLetGos(t *testing.T) {
	r := newToldRig(t)
	is := func(when string, got []string, want ...string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s: told %q", when, got)
		}
		for i := range want {
			if !strings.Contains(got[i], want[i]) {
				t.Fatalf("%s: told %q", when, got)
			}
		}
	}
	r.fail("apps/b", "no table")

	r.turn = "runs"
	end := r.began("apps/b")
	r.turn = "rests"
	is("the turn's end, b still building", r.letGo())
	end()
	is("b failed after the turn", r.take(), "What you changed in apps/b isn't live.")
	is("the end of the turn that made", r.letGo())

	for _, first := range []bool{true, false} {
		r.turn = "runs"
		asked := r.began("apps/b")
		r.turn = "rests"
		ended := r.began("apps/a", "apps/b")
		if !first {
			asked, ended = ended, asked
		}
		asked()
		is("one of the two still builds", r.take())
		ended()
		is("both are done", r.take(), "live in apps/a, but not in apps/b.")
		is("the end of the turn that made", r.letGo())
	}

	// the question's build ends last, and is of older code: the turn's counts
	r.turn = "runs"
	end = r.began("apps/b") // it fails, as below
	r.turn = "rests"
	r.fail("apps/b", "")
	is("mended before the turn's end", r.letGo("apps/b"))
	r.broken["apps/b"] = true // by a save of somebody else's
	end()
	is("and that isn't the agent's doing", r.take())

	// another turn runs by the time it is known: told at that one's end
	r.fail("apps/b", "no table")
	end = r.began("apps/b")
	r.turn = "runs"
	end()
	is("somebody's turn runs", r.take())
	r.turn = "rests"
	is("it ended", r.letGo("apps/c"), "live in apps/c, but not in apps/b.")
	if len(r.sv.news) != 0 {
		t.Errorf("kept %v", r.sv.news)
	}

	// another let-go begins just as the last one is to tell: that one does
	r.sv.begin("s1")
	r.sv.note(letGo(nil, changedTiles("apps/b")...), 1, map[string]turnhold.Built{"apps/b": {BuildResult: runner.BuildResult{Tile: "apps/b", Phase: runner.PhaseBuild, Error: "no table"}}})
	r.sv.tellNews("s1")
	is("a let-go has begun", r.take())
	if r.sv.end("s1") {
		r.sv.tellNews("s1")
	}
	is("it is done", r.take(), "What you changed in apps/b isn't live.")
}

// What tile_build has answered isn't news, whether the let-go it is about has
// ended or not; what the agent saves after it is.
func TestToldByToolBuild(t *testing.T) {
	r := newToldRig(t)
	r.fail("apps/b", "no table")
	failed, ok := runner.BuildResult{Tile: "apps/b", Error: "no table"}, runner.BuildResult{Tile: "apps/c", OK: true}
	answers := func(saidFirst bool) {
		ended, told := r.sv.builds("s1")
		if saidFirst { // the call has it a moment before xbind hears of it
			told(failed, ok)
		}
		ended(func() {}, failed, ok)
		if !saidFirst {
			told(failed, ok)
		}
	}
	for _, first := range []bool{true, false} {
		r.turn = "runs"
		answers(first) // it has let go of nothing
		r.letGo("apps/a", "apps/b")
		answers(first)
		r.turn = "rests"
		if got := r.letGo(); got != nil {
			t.Fatalf("told again what tile_build said: %q", got)
		}
		r.turn = "runs"
		end := r.began("apps/b")
		answers(first)
		r.turn = "rests"
		r.letGo()
		end()
		if got := r.take(); got != nil {
			t.Fatalf("told again what tile_build said: %q", got)
		}
		r.turn = "runs"
		r.letGo("apps/a")
		answers(first)
		r.turn = "rests"
		if got := r.letGo("apps/b"); len(got) != 1 || !strings.HasPrefix(got[0], "Your turn ended. What you changed is live in apps/a and apps/c, but not in apps/b.\n") {
			t.Fatalf("it saved b again: told %q", got)
		}
	}
	if len(r.sv.news) != 0 {
		t.Errorf("kept %v", r.sv.news)
	}
}

// A build of tile_build that its call wasn't answered about, which ends after
// the turn or before it: the agent is told of it with the rest, once, and the
// next tile_build doesn't answer it.
func TestToldOfAnUnansweredToolBuild(t *testing.T) {
	r := newToldRig(t)
	failed := runner.BuildResult{Tile: "apps/b", Phase: runner.PhaseStart, Error: "no table", Gen: 1}
	r.broken["apps/b"] = true
	forgot := 0
	forget := func() {
		if len(r.told) != 0 {
			t.Error("the agent was told before the old answer was dropped")
		}
		forgot++
	}
	is := func(when string, got []string, want string, n int) {
		t.Helper()
		if want == "" && got != nil || want != "" && (len(got) != 1 || !strings.HasPrefix(got[0], want)) || forgot != n {
			t.Fatalf("%s: told %q, dropped %d", when, got, forgot)
		}
		forgot = 0
	}

	r.turn = "runs"
	ended, _ := r.sv.builds("s1")
	r.turn = "rests"
	is("the turn's end, b still building", r.letGo("apps/a"), "", 0)
	ended(forget, failed)
	is("b failed after it", r.take(), "Your turn ended. What you changed is live in apps/a, but not in apps/b.\n\napps/b doesn't start; its version from before serves on, beside the new version of apps/a.\n", 1)

	r.turn = "runs"
	ended, _ = r.sv.builds("s1")
	ended(forget, failed)
	is("b failed in the turn, and nobody came back for it", r.take(), "", 0)
	r.turn = "rests"
	is("the turn's end", r.letGo(), "Your turn ended. What you changed in apps/b isn't live.\n", 1)

	r.turn = "runs"
	ended, _ = r.sv.builds("s1")
	r.turn = "rests"
	r.letGo("apps/b") // saved again: what comes of that counts
	r.broken["apps/b"] = true
	ended(forget, failed)
	is("a later build of b went well", r.take(), "", 1)

	r.turn = "runs"
	ended, _ = r.sv.builds("s1")
	r.turn = "rests"
	r.letGo()
	r.broken["apps/b"] = false
	ended(forget, runner.BuildResult{Tile: "apps/b", OK: true, Gen: 2})
	is("it went well", r.take(), "", 1)
	if len(r.sv.news) != 0 {
		t.Errorf("kept %v", r.sv.news)
	}
}

// The message says what is so, and no more: which tiles are live, which fail
// and why, which were kept back and why. What isn't so any more is left out.
func TestToldWords(t *testing.T) {
	r := newToldRig(t)
	r.fail("apps/b", "main.go:3:1: syntax error")
	is := func(when string, got []string, want string) {
		t.Helper()
		if len(got) != 1 || got[0] != want {
			t.Errorf("%s: told\n%s\nwant\n%s", when, strings.Join(got, "\n---\n"), want)
		}
	}
	go1 := func(l turnhold.LetGo) []string { r.sv.release(l); return r.take() }

	is("b alone changed", r.letGo("apps/b"),
		"Your turn ended. What you changed in apps/b isn't live.\n\napps/b doesn't build; its version from before serves on.\n```\nmain.go:3:1: syntax error\n```\n"+mendIt)
	is("a and dev are live", r.letGo("apps/a", "apps/b", "apps/dev"),
		"Your turn ended. What you changed is live in apps/a and apps/dev+dev, but not in apps/b.\n\napps/b doesn't build; its version from before serves on, beside the new versions of apps/a and apps/dev+dev.\n```\nmain.go:3:1: syntax error\n```\n"+mendIt)
	r.waits["apps/c"] = true
	l := letGo(nil, changedTiles("apps/a", "apps/b", "apps/guarded")...)
	l.Waits, l.Paused = []string{"apps/c"}, []string{"apps/paused"}
	is("others were kept back", go1(l),
		"Your turn ended. What you changed is live in apps/a, but not in apps/b, apps/c, apps/guarded and apps/paused.\n\n"+
			"apps/b doesn't build; its version from before serves on, beside the new version of apps/a.\n```\nmain.go:3:1: syntax error\n```\n\n"+
			"apps/c isn't live either: another agent session works on it, and it goes live when that one stops.\n\n"+
			"apps/guarded isn't live either: its saves go to a deployment that is assigned a branch, and only while its work tree is on that branch.\n\n"+
			"apps/paused isn't live either: its live reload is paused, so what is saved in it reaches nothing until a person resumes that.\n"+mendIt)

	// by the time it is told the other session has stopped, live reload was
	// resumed, the branch was the right one, and a was broken by somebody else
	r.waits["apps/c"], r.broken["apps/a"] = false, true
	r.gate.lr["apps/paused"] = "main"
	r.gate.check = func(deploy func(bool)) { deploy(false) }
	is("none of that is so any more", go1(l),
		"Your turn ended. What you changed in apps/b isn't live.\n\napps/b doesn't build; its version from before serves on.\n```\nmain.go:3:1: syntax error\n```\n"+mendIt)

	// a work tree that is on another branch pauses live reload
	r.gate.check = nil
	r.gate.lr["apps/guarded"] = ""
	r.gate.guarded["apps/guarded"] = false
	r.run.res["apps/a"] = runner.BuildResult{Stopped: true}
	got := r.letGo("apps/a", "apps/b", "apps/guarded")
	if len(got) != 1 || !strings.Contains(got[0], "\napps/a isn't live either: its backend was stopped, or may not run now.\n") || !strings.Contains(got[0], "\napps/guarded isn't live either: its live reload is paused") {
		t.Errorf("told %q", got)
	}
}

func TestFailedWords(t *testing.T) {
	bad := []runner.BuildResult{
		{Tile: "apps/a", Phase: runner.PhaseStart, Error: "backend did not become healthy", Log: []string{"boom"}},
		{Tile: "apps/b", Phase: runner.PhaseBuild, Error: strings.Repeat("x.go:1: é\n", 4000), Gen: 3},
	}
	s := failedWords([]string{"apps/c", "apps/d", "apps/e", "apps/f"}, bad, []string{"apps/a", "apps/b"}, "")
	for _, want := range []string{"live in apps/c, apps/d, apps/e and apps/f, but not in apps/a and apps/b.\n", "\napps/a doesn't start; nothing serves it now, and a request to it gets this error.\n```\nbackend did not become healthy\n```\nIts log:\n```\nboom\n```\n",
		"\napps/b doesn't build; its version from before serves on, beside the new versions of the 4 that are live.\n", "\n[cut]\n```\n", "tile_build"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q in\n%s", want, s)
		}
	}
	if len(s) > 14000 {
		t.Errorf("%d bytes", len(s))
	}
	if got := fenced("a\n```\nb"); got != "````\na\n```\nb\n````\n" {
		t.Errorf("output with a fence of its own: %q", got)
	}
}

// A session that is opened again on more tiles while its tiles are built, or
// that failed before: the one that goes on for it is told, at the end of the
// turn it begins with (messages were held for it), or at once.
func TestNewsGoAlong(t *testing.T) {
	for _, held := range []bool{true, false} {
		r := newToldRig(t)
		to := map[string]string{}
		r.sv.goesOn = func(id string) string {
			if n := to[id]; n != "" {
				return n
			}
			return id
		}
		var asked, told []string
		rest, tell := r.sv.rest, r.sv.tell
		r.sv.rest = func(id string) (uint64, bool, bool) { asked = append(asked, id); return rest(r.sv.goesOn(id)) } // as AgentRest
		r.sv.tell = func(ctx context.Context, id string, mark uint64, text string) bool {
			told = append(told, id)
			return tell(ctx, id, mark, text)
		}
		r.fail("apps/b", "no table")
		end := r.began("apps/b") // of s1, as its turn ends
		to["s1"] = "s2"
		if held {
			r.turn = "runs"
		}
		end()
		if held {
			if got := r.take(); len(got) != 0 || r.sv.news["s1"] != nil || r.sv.news["s2"] == nil {
				t.Fatalf("a held message began the new session's turn: told %q, kept %v", got, r.sv.news)
			}
			r.turn = "rests"
			l := letGo(nil, changedTiles("apps/c")...)
			l.ID = "s2"
			r.sv.release(l)
		}
		if got := r.take(); len(got) != 1 || !strings.Contains(got[0], "apps/b") || !slices.Equal(told, []string{"s2"}) {
			t.Fatalf("held %v: told %q in %v (asked %v)", held, got, told, asked)
		}
		if len(r.sv.news) != 0 {
			t.Errorf("held %v: kept %v", held, r.sv.news)
		}
	}
}
