// ws_live.go — whether what a tile agent changed runs, in its report
// (tile_agent_result; docs/workspace-agent.md §Tile agents). A turn's end is
// when its saves begin to go live, so the report waits until that is over,
// two minutes at most, and then says of each tile, from xbind's record: it
// is live, it isn't and why, or it is still being built. The conversation
// isn't told that the turn ended before that either (wsSeen), so that what
// it reads first is so.
package main

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"time"
)

// wsLiveWait is how long a report waits for what the turn saved to go live,
// wsLiveLook how often it looks (vars: tests shorten them).
var wsLiveWait, wsLiveLook atomic.Int64

func init() {
	wsLiveWait.Store(int64(2 * time.Minute))
	wsLiveLook.Store(int64(time.Second))
}

// wsTileSaved is how what is saved in a tile stands (GET /delegate/tile's
// saved).
type wsTileSaved struct {
	State      string `json:"state"` // live | building | failed | held | paused | branch
	Why        string `json:"why"`
	Serves     bool   `json:"serves"`     // failed: the version before serves on
	Deployment string `json:"deployment"` // where saves go, when it isn't the one people use
}

// wsStanding of a tile of a tile agent: what the report says of it.
type wsRuns struct {
	says  string // a clause after the tile's changes, "" where xbind doesn't say
	live  bool
	going bool // still being built or started
}

// wsWentLive waits until what row's turn saved in tiles runs or doesn't, and
// answers each tile's standing and how long that took. again: the tile agent
// works again meanwhile.
func (ag *Agent) wsWentLive(ctx context.Context, s *wsSession, row *wsAgentRow, tiles []string) (runs map[string]wsRuns, waited time.Duration, again bool) {
	runs = map[string]wsRuns{}
	began, settling := time.Now(), row.live()
	for {
		if settling {
			var a wsAgent
			err := ag.wsWith(ctx, s, func(sid string) (err error) { a, err = wsX.Agent(ctx, sid, row.Session); return })
			if err == nil && (a.Status == "running" || a.Status == "starting") && !a.waits() {
				return nil, time.Since(began), true
			}
			settling = err == nil && a.Settling
		}
		over := time.Since(began) >= time.Duration(wsLiveWait.Load()) || ctx.Err() != nil
		if !settling || over {
			going := false
			for _, t := range tiles {
				if r, ok := runs[t]; !ok || r.going {
					runs[t] = ag.wsRunsNow(ctx, s, t)
				}
				going = going || runs[t].going
			}
			if !going || over {
				return runs, time.Since(began), false
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Duration(wsLiveLook.Load())):
		}
	}
}

// wsRunsNow is whether what is saved in a tile runs now, from xbind's
// standing of it.
func (ag *Agent) wsRunsNow(ctx context.Context, s *wsSession, tile string) wsRuns {
	var st wsTileView
	if err := ag.wsWith(ctx, s, func(sid string) (err error) { st, err = wsX.TileStanding(ctx, sid, tile); return }); err != nil {
		return wsRuns{}
	}
	if b := st.Backend; b != nil && b.Lifecycle != "" {
		return wsRuns{says: ", the tile is " + b.Lifecycle}
	}
	v := st.Saved
	if v == nil {
		return wsRuns{}
	}
	in := ""
	if v.Deployment != "" {
		in = " in its deployment " + v.Deployment + ", which isn't the one people use"
	}
	switch v.State {
	case "live":
		if b := st.Backend; b != nil && b.State == "idle" {
			return wsRuns{live: true, says: ", live" + in + " at its first call: nothing runs it now, so whether it starts isn't known"}
		}
		return wsRuns{live: true, says: ", live" + in}
	case "building":
		return wsRuns{going: true, says: ", still being built: not live yet"}
	case "failed":
		says := ", not live: " + wsWhyNot(v.Why, st.Log.Lines)
		if v.Serves {
			says += "; the version before serves on"
		}
		return wsRuns{says: says}
	case "held":
		return wsRuns{says: ", not live: another agent session works in it, and it goes live when that one stops"}
	case "paused":
		return wsRuns{says: ", not live: its live reload is paused, so what is saved reaches nothing until a person resumes it"}
	case "branch":
		return wsRuns{says: ", live only while its work tree is on the branch that its deployment" + strings.TrimSuffix(" "+v.Deployment, " ") + " is assigned"}
	}
	return wsRuns{}
}

// wsWhyNot is why a tile's new version doesn't run: what the compiler, or
// the failed start, said first that says something. log is the end of the
// tile's log ([] none may be read).
func wsWhyNot(why string, log []string) string {
	kind := "it doesn't start"
	if rest, ok := strings.CutPrefix(strings.TrimSpace(why), "build failed:"); ok {
		kind, why = "it doesn't build", rest
	}
	for _, l := range strings.Split(why, "\n") {
		if l = strings.TrimSpace(l); l == "" || strings.HasPrefix(l, "# ") { // ("# <package>": the go tool's heading)
			continue
		}
		if kind == "it doesn't start" {
			if said := wsLogSays(log); said != "" {
				return kind + ": " + wsQuote(l) + ", its log says " + wsQuote(said)
			}
		}
		return kind + ": " + wsQuote(l)
	}
	return kind
}

// wsFault is a line of a program that ended by a fault of its own.
var wsFault = regexp.MustCompile(`(?i)^\S.*(panic|fatal|error|exception|cannot|can't|not found|no such)|^(panic|fatal|error)`)

// wsLogSays is what the last start in log ended with ("" nothing that says
// it): xbind heads each start with a line of its own.
func wsLogSays(log []string) string {
	from := 0
	for i, l := range log {
		if strings.HasPrefix(l, "--- gen ") {
			from = i + 1
		}
	}
	for _, l := range log[from:] {
		if !strings.HasPrefix(l, "--- ") && wsFault.MatchString(l) {
			return l
		}
	}
	return ""
}

// wsEachTile is a report's part from xbind's record: a line a tile, what
// changed there and whether that runs. A tile nothing changed in is named
// once, with the others — unless what it has doesn't run.
func (ag *Agent) wsEachTile(row *wsAgentRow, rep wsAgentReport, runs map[string]wsRuns, waited time.Duration) string {
	type sum struct{ files, add, del int }
	by := map[string]sum{}
	for _, f := range rep.Files {
		tile := orStr(f.Tile, row.Tile)
		t := by[tile]
		t.files, t.add, t.del = t.files+1, t.add+f.Add, t.del+f.Del
		by[tile] = t
	}
	var b strings.Builder
	var quiet []string
	going := false
	for _, t := range row.all() {
		c, r := by[t], runs[t]
		going = going || r.going
		switch {
		case c.files > 0:
			fmt.Fprintf(&b, "- %s: %d %s (+%d −%d)%s\n", t, c.files, map[bool]string{true: "file", false: "files"}[c.files == 1], c.add, c.del, r.says)
		case !r.live && r.says != "":
			fmt.Fprintf(&b, "- %s: nothing changed%s\n", t, r.says)
		default:
			quiet = append(quiet, t)
		}
	}
	if len(quiet) > 0 && row.Tiles != "" {
		b.WriteString("- nothing changed in " + wsNames(quiet) + "\n")
	}
	if b.Len() == 0 {
		return ""
	}
	out := map[bool]string{true: "Each tile", false: "The tile"}[row.Tiles != ""] + ", by xbin's record"
	if waited >= time.Second {
		out += fmt.Sprintf(" (what it saved was still going live: waited %d s for it)", int(waited/time.Second))
	}
	out += ":\n" + b.String()
	if going {
		out += "What is still being built isn't done: call tile_agent_result again before you say that it is.\n"
	}
	return out
}

// wsChangedIn is what an agent's log says changed, a turn at a time: xbind
// says it after each call and once more for the whole turn, which is then
// what the turn changed. A call's comes from a snapshot that is made beside
// the agent: it can be told after its turn's end, and is that turn's still.
type wsChangedIn struct {
	turns []*wsTurnFiles // the last one runs, or nothing said that it ended
	from  int            // the turn before the first of them
	calls map[string]*wsTurnFiles
}

type wsTurnFiles struct {
	turn  int  // its number, once it ended
	whole bool // files is the turn's own word, not its calls' sum
	files map[string]wsFileStat
}

func (c *wsChangedIn) last() *wsTurnFiles {
	if len(c.turns) == 0 {
		c.turns = append(c.turns, &wsTurnFiles{files: map[string]wsFileStat{}})
	}
	return c.turns[len(c.turns)-1]
}

// called: the turn that runs made this call.
func (c *wsChangedIn) called(id string) {
	if c.calls == nil {
		c.calls = map[string]*wsTurnFiles{}
	}
	c.calls[id] = c.last()
}

// ended: turn n is over.
func (c *wsChangedIn) ended(n int) {
	c.last().turn = n
	c.turns = append(c.turns, &wsTurnFiles{files: map[string]wsFileStat{}})
}

// anew: what follows is another piece of work.
func (c *wsChangedIn) anew() {
	for _, t := range c.turns {
		c.from = max(c.from, t.turn)
	}
	c.turns = nil
}

// add takes one files.changed: that of the whole of turn, or of a call. What
// a call of an earlier piece of work changed goes with that one's turn.
func (c *wsChangedIn) add(turn int, call string, changes []wsFileStat) {
	if turn > 0 && turn <= c.from { // an earlier piece of work's, told late
		return
	}
	t := c.last()
	if turn > 0 {
		if i := slices.IndexFunc(c.turns, func(t *wsTurnFiles) bool { return t.turn == turn }); i >= 0 {
			t = c.turns[i]
		}
		t.whole, t.files = true, map[string]wsFileStat{}
	} else {
		if of := c.calls[call]; of != nil {
			t = of
		}
		if t.whole {
			return
		}
	}
	for _, f := range changes {
		was := t.files[f.Tile+"\x00"+f.Path]
		f.Add, f.Del = f.Add+was.Add, f.Del+was.Del
		t.files[f.Tile+"\x00"+f.Path] = f
	}
}

// files is every file, with its lines added up over the turns.
func (c *wsChangedIn) all() []wsFileStat {
	sum := map[string]wsFileStat{}
	for _, t := range c.turns {
		for k, f := range t.files {
			f.Add, f.Del = f.Add+sum[k].Add, f.Del+sum[k].Del
			sum[k] = f
		}
	}
	out := make([]wsFileStat, 0, len(sum))
	for _, f := range sum {
		out = append(out, f)
	}
	slices.SortFunc(out, func(a, b wsFileStat) int { return strings.Compare(a.at(), b.at()) })
	return out
}
