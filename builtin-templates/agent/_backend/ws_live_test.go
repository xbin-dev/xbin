package main

// covers ws_live.go — D441: what a tile agent's report says of what it
// changed is so when it is read, on one tile and on several.

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// saved is how xbind says that what is saved in tile stands from now on.
func (f *fakeXbin) saved(tile string, v wsTileSaved, log ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	view := &wsTileView{Saved: &v}
	if len(log) > 0 {
		view.Log.Shown, view.Log.Lines = true, log
	}
	if f.access.views == nil {
		f.access.views = map[string]*wsTileView{}
	}
	f.access.views[tile] = view
}

// A tile agent's turn is over while what it saved is still being built: the
// conversation is woken once that is over, and reads then how it went.
func TestWsToldOnceWhatItSavedRuns(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	row, sess := fx.seedAgent(t, s, "apps/orders")
	fx.x.setAgent(sess, func(a *wsAgent) { a.Status, a.Turn, a.Settling = "idle", 1, true })
	if open := fx.ag.wsReconcileSession(t.Context(), s, false); !open {
		t.Error("nothing looks again: its session is still settling")
	}
	if now := fx.agentRow(t, row.ID); now.Status != "idle" || now.Owed || now.Wake {
		t.Fatalf("while it is built: %+v", now)
	}
	fx.x.setAgent(sess, func(a *wsAgent) { a.Settling = false })
	fx.ag.wsReconcileSession(t.Context(), s, false)
	if now := fx.agentRow(t, row.ID); !now.Owed || !now.Wake {
		t.Fatalf("once it runs: %+v", now)
	}
}

// Asked before, the report waits for it, and says how long; past its time it
// says which is still being built. A tile agent that goes on meanwhile has no
// result yet.
func TestWsReportWaitsForWhatGoesLive(t *testing.T) {
	fx, s := orderFix(t)
	was, look := wsLiveWait.Load(), wsLiveLook.Load()
	t.Cleanup(func() { wsLiveWait.Store(was); wsLiveLook.Store(look) })
	wsLiveLook.Store(int64(time.Millisecond))
	files := []wsFileStat{{Path: "backend/main.go", Add: 1, Del: 1}}
	row, sess := fx.seedAgent(t, s, "apps/orders")
	fx.x.mu.Lock()
	fx.x.reports[sess] = wsAgentReport{Status: "end_turn", Answer: "Done.", Files: files}
	fx.x.mu.Unlock()
	fx.x.setAgent(sess, func(a *wsAgent) { a.Status, a.Turn, a.Settling = "idle", 1, true })
	ask := func() chan string {
		out := make(chan string, 1)
		go func() { out <- fx.tool(t, s, "tile_agent_result", map[string]any{"agent": fmt.Sprintf("#%d", row.ID)}) }()
		return out
	}
	looked := func(n int) {
		t.Helper()
		waitFor(t, "it to look again", func() bool { return fx.x.count("Agent "+sess) >= n })
	}

	fx.x.saved("apps/orders", wsTileSaved{State: "building"})
	got := ask()
	looked(4)
	fx.x.setAgent(sess, func(a *wsAgent) { a.Settling = false }) // (past its two minutes, the tile still says it)
	waitFor(t, "it to look at the tile", func() bool { return fx.x.count("TileStanding apps/orders") >= 3 })
	select {
	case out := <-got:
		t.Fatalf("answered while it is built: %s", out)
	default:
	}
	fx.x.saved("apps/orders", wsTileSaved{State: "live"})
	if out := <-got; !strings.Contains(out, "The tile, by xbin's record:\n- apps/orders: 1 file (+1 −1), live\n") {
		t.Errorf("once it runs: %s", out)
	}

	// it goes on by itself
	fx.x.setAgent(sess, func(a *wsAgent) { a.Settling = true })
	n := fx.x.count("Agent " + sess)
	got = ask()
	looked(n + 3)
	fx.x.setAgent(sess, func(a *wsAgent) { a.Status, a.Settling = "running", false })
	if out := <-got; !strings.Contains(out, "is working") || !strings.Contains(out, "It has no result yet") || strings.Contains(out, "live\n") {
		t.Errorf("gone on: %s", out)
	}

	// past its time
	wsLiveWait.Store(int64(1100 * time.Millisecond))
	fx.x.setAgent(sess, func(a *wsAgent) { a.Status, a.Turn = "idle", 2 })
	fx.x.saved("apps/orders", wsTileSaved{State: "building"})
	if out := <-ask(); !strings.Contains(out, "(what it saved was still going live: waited 1 s for it):\n- apps/orders: 1 file (+1 −1), still being built: not live yet\n") || !strings.Contains(out, "call tile_agent_result again before you say that it is") {
		t.Errorf("past its time: %s", out)
	}
}

// Each tile's clause: live, or why not — the first line that says something.
func TestWsHowATileStands(t *testing.T) {
	fx, s := orderFix(t)
	for _, c := range []struct {
		v    wsTileSaved
		log  []string
		says string
	}{
		{v: wsTileSaved{State: "live"}, says: ", live"},
		{v: wsTileSaved{State: "live", Deployment: "next"}, says: ", live in its deployment next, which isn't the one people use"},
		{v: wsTileSaved{State: "building"}, says: ", still being built: not live yet"},
		{v: wsTileSaved{State: "failed", Serves: true, Why: "build failed:\n# fam-prices/backend\nbackend/main.go:48:14: syntax error: unexpected {\n./x.go:1: more"}, says: ", not live: it doesn't build: «backend/main.go:48:14: syntax error: unexpected {»; the version before serves on"},
		{v: wsTileSaved{State: "failed", Why: "build failed:\n"}, says: ", not live: it doesn't build"},
		{v: wsTileSaved{State: "failed", Why: "backend did not become healthy: the backend exited before it listened"},
			log:  []string{"--- gen 1 start x ---", "Error: an old one", "--- gen 2 start x ---", "listening", "panic: no table of prices", "", "goroutine 1 [running]:", "--- the start failed; retrying in 10s (1 of 3) x ---"},
			says: ", not live: it doesn't start: «backend did not become healthy: the backend exited before it listened», its log says «panic: no table of prices»"},
		{v: wsTileSaved{State: "failed", Why: "exited"}, log: []string{"--- gen 1 start x ---", "Traceback (most recent call last):", `  File "server.py", line 3`, `    raise ValueError("no")`, "ValueError: no"}, says: ", not live: it doesn't start: «exited», its log says «ValueError: no»"},
		{v: wsTileSaved{State: "held"}, says: ", not live: another agent session works in it, and it goes live when that one stops"},
		{v: wsTileSaved{State: "paused"}, says: ", not live: its live reload is paused, so what is saved reaches nothing until a person resumes it"},
		{v: wsTileSaved{State: "branch", Deployment: "next"}, says: ", live only while its work tree is on the branch that its deployment next is assigned"},
	} {
		fx.x.saved("apps/orders", c.v, c.log...)
		if got := fx.ag.wsRunsNow(t.Context(), s, "apps/orders"); got.says != c.says || got.live != (c.v.State == "live") || got.going != (c.v.State == "building") {
			t.Errorf("%+v:\n%+v\nwant %s", c.v, got, c.says)
		}
	}
	fx.x.mu.Lock()
	fx.x.access.views["apps/orders"] = &wsTileView{Backend: &wsTileViewBackend{State: "idle"}}
	fx.x.access.views["apps/shop"] = &wsTileView{Backend: &wsTileViewBackend{State: "idle", Lifecycle: "disabled"}}
	fx.x.mu.Unlock()
	if got := fx.ag.wsRunsNow(t.Context(), s, "apps/orders"); !got.live || !strings.HasPrefix(got.says, ", live at its first call") {
		t.Errorf("nothing runs it: %+v", got)
	}
	if got := fx.ag.wsRunsNow(t.Context(), s, "apps/shop"); got.live || got.says != ", the tile is disabled" {
		t.Errorf("disabled: %+v", got)
	}

	// a tile nothing changed in is said by name where what it has doesn't run
	row := &wsAgentRow{Tile: "apps/orders", Tiles: wsTilesOf([]string{"apps/orders", "apps/shop", "apps/stock"})}
	out := fx.ag.wsEachTile(row, wsAgentReport{Files: []wsFileStat{{Tile: "apps/orders", Path: "a", Add: 1}}}, map[string]wsRuns{"apps/orders": {live: true, says: ", live"}, "apps/shop": {says: ", not live: x"}, "apps/stock": {live: true, says: ", live"}}, 0)
	if out != "Each tile, by xbin's record:\n- apps/orders: 1 file (+1 −0), live\n- apps/shop: nothing changed, not live: x\n- nothing changed in apps/stock\n" {
		t.Errorf("the lines: %s", out)
	}
}

// Every sentence about a tile agent on several tiles says so, in each state
// it can be in; one on a single tile is named as ever.
func TestWsEverySentenceSaysWhereItWorks(t *testing.T) {
	for _, nudgeOff := range []bool{false, true} {
		wsNudgeOffSaid.Store(nudgeOff)
		t.Cleanup(func() { wsNudgeOffSaid.Store(false) })
		for _, st := range []wsAgentRow{{Status: "starting"}, {Status: "running"}, {Status: "running", Told: "waiting:" + wsSigninWait}, {Status: "idle"}, {Status: "failed", Last: "x"}, {Status: "stopped"}, {Status: "ended"}, {Status: "idle", Waits: true}, {Status: "idle", Waits: true, Waiting: wsSigninWait}} {
			st.ID, st.Tile, st.Harness = 3, "apps/orders", "Codex"
			for _, said := range []func(*wsAgentRow) string{wsAgentLine, wsStatusWords} {
				one := said(&st)
				if !strings.Contains(one, "#3 in apps/orders (Codex") {
					t.Errorf("%+v on one tile: %s", st, one)
				}
				two := st
				two.Tiles = wsTilesOf([]string{"apps/orders", "apps/shop"})
				if s := said(&two); !strings.Contains(s, "#3 on 2 tiles (apps/orders, apps/shop) (Codex") || strings.Contains(s, "in apps/orders") {
					t.Errorf("%+v on two: %s", st, s)
				}
			}
		}
	}
	two := &wsAgentRow{ID: 3, Tile: "apps/orders", Tiles: wsTilesOf([]string{"apps/orders", "apps/shop"}), Status: "stopped"}
	if s, _ := wsReportUnread(two, errWsNoTranscript); !strings.Contains(s, "What it changed in its 2 tiles stays") {
		t.Errorf("no transcript: %s", s)
	}
	fx, s := orderFix(t)
	row, sess := fx.seedAgent(t, s, "apps/orders")
	_, _ = fx.ag.db.q.Exec(`UPDATE ws_agents SET tiles=? WHERE id=?`, two.Tiles, row.ID)
	fx.x.setAgent(sess, func(a *wsAgent) { a.Status, a.Turn, a.Tiles = "failed", 1, two.Tiles.list() })
	for _, dry := range []bool{true, false} {
		if got := fx.tool(t, s, "tile_agent_nudge", map[string]any{"agent": fmt.Sprintf("#%d", row.ID), "preset": "resume", "dry_run": dry}); !strings.Contains(got, "on 2 tiles (apps/orders, apps/shop)") {
			t.Errorf("a preset (dry %v): %s", dry, got)
		}
	}
}

// A line changed once is counted once: xbind says what each call changed, and
// after the turn what the whole of it did.
func TestWsReportCountsALineOnce(t *testing.T) {
	change := func(tile, p string, add, del int) map[string]any {
		return map[string]any{"tile": tile, "path": p, "add": add, "del": del}
	}
	type ev struct {
		typ  string
		data map[string]any
	}
	user := ev{"message.delta", map[string]any{"role": "user", "text": "go"}}
	xbin := ev{"message.delta", map[string]any{"role": "user", "text": "apps/b doesn't build", "from": "xbin"}}
	call := func(cs ...any) ev { return ev{"files.changed", map[string]any{"toolCallId": "c", "changes": cs}} }
	made := func(id string) ev { return ev{"tool.call", map[string]any{"id": id, "kind": "execute"}} }
	of := func(id string, cs ...any) ev {
		return ev{"files.changed", map[string]any{"toolCallId": id, "changes": cs}}
	}
	whole := func(turn int, cs ...any) ev { return ev{"files.changed", map[string]any{"turn": turn, "changes": cs}} }
	end := func(turn int) ev { return ev{"turn.end", map[string]any{"turn": turn, "stopReason": "end_turn"}} }
	for name, c := range map[string]struct {
		log  []ev
		want string
	}{
		"the turn's word is what it changed":         {[]ev{user, call(change("a", "x", 1, 1)), call(change("a", "x", 3, 1)), end(1), whole(1, change("a", "x", 2, 1))}, "a/x +2 -1"},
		"while it runs, its calls'":                  {[]ev{user, call(change("a", "x", 1, 1)), call(change("a", "x", 3, 1), change("b", "y", 1, 0))}, "a/x +4 -2, b/y +1 -0"},
		"the turn's word before its end":             {[]ev{user, call(change("a", "x", 1, 1)), whole(1, change("a", "x", 1, 1)), end(1)}, "a/x +1 -1"},
		"an earlier turn's word, told late":          {[]ev{user, end(1), user, whole(1, change("a", "old", 9, 9)), call(change("a", "x", 1, 1)), end(2), whole(2, change("a", "x", 1, 1))}, "a/x +1 -1"},
		"the turn that xbind's message made as well": {[]ev{user, call(change("b", "y", 5, 0)), end(1), xbin, whole(1, change("b", "y", 5, 0)), call(change("b", "y", 1, 1)), end(2), whole(2, change("b", "y", 1, 1))}, "b/y +6 -1"},
		"a call's told after its turn's end":         {[]ev{user, made("1"), end(1), of("1", change("a", "x", 1, 20)), whole(1, change("a", "x", 1, 20))}, "a/x +1 -20"},
		"and before the turn's own word":             {[]ev{user, made("1"), end(1), of("1", change("a", "x", 1, 20))}, "a/x +1 -20"},
		"and in the turn that follows":               {[]ev{user, made("1"), end(1), xbin, made("2"), of("1", change("a", "x", 1, 20)), whole(1, change("a", "x", 1, 20)), of("2", change("a", "x", 2, 1)), end(2), whole(2, change("a", "x", 2, 1))}, "a/x +3 -21"},
		"one of an earlier piece of work":            {[]ev{user, made("1"), end(1), user, of("1", change("a", "old", 9, 9)), whole(1, change("a", "old", 9, 9)), made("2"), of("2", change("a", "x", 1, 1)), end(2)}, "a/x +1 -1"},
		"one tile says no tile":                      {[]ev{user, call(change("", "x", 1, 1)), end(4), whole(4, change("", "x", 1, 1))}, "x +1 -1"},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var evs []map[string]any
			for i, e := range c.log {
				evs = append(evs, map[string]any{"seq": i + 1, "type": e.typ, "data": e.data})
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"events": evs})
		}))
		h := wsHTTP{via: &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", srv.Listener.Addr().String())
		}}}}
		rep, err := h.AgentReport(t.Context(), "s", "a")
		srv.Close()
		var got []string
		for _, f := range rep.Files {
			got = append(got, fmt.Sprintf("%s +%d -%d", f.at(), f.Add, f.Del))
		}
		if err != nil || strings.Join(got, ", ") != c.want {
			t.Errorf("%s: %q %v, want %s", name, got, err, c.want)
		}
	}
}
