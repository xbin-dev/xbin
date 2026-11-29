package main

import (
	"strings"
	"testing"
	"time"
)

// A tile agent that comes up signed out (D267): xbind's row says it waits
// for its person's sign-in — not failed — and the conversation is woken
// and told, in words of its own: only its person can sign in, it is never
// given the sign-in, the brief goes in once they did, and no new session
// is the answer. When it runs again, it is told that too.
func TestWsTileAgentWaitsForItsPersonsSignin(t *testing.T) {
	// the wire: xbind's compact row, as the agent reads it
	a := wsSessionWire{ID: "s1", Cwd: "apps/orders", Kind: "agent", Provider: "claude", Status: "error", Origin: "agent", NeedsSignin: true}.agent()
	if a.Status != "idle" || !a.waits() || !a.live() || a.Waiting != wsSigninWait {
		t.Fatalf("a session that waits for its person's sign-in, as read: %+v", a)
	}

	fx := newWsFix(t)
	s := fx.main(t)
	coordWakeEvery.Store(int64(10 * time.Minute))
	f := fakeOf(fx.ag)
	f.on(forRun(s.Run, lastUser("start it")), callTools(
		tc("b1", "tile_agent_brief", `{"tile":"apps/orders","goal":"List what is in the tile","done_when":"the files are listed"}`),
		tc("s1", "tile_agent_start", `{"brief":1}`))).once()
	f.on(forRun(s.Run, lastTool("tile_agent_start")), say("Waiting for you to allow the start.")).once()
	f.on(forRun(s.Run, lastUser("started in apps/orders")), say("It has started.")).once()
	f.on(forRun(s.Run, lastUser("to sign in to")), say("Please sign in to Claude Code in the tile.")).once()
	f.on(forRun(s.Run, lastUser("is working now")), say("It runs.")).once()
	fx.say(t, s, "start it")
	fx.idle(t, s)
	fx.x.decide(fx.x.pending(t).ID, "approved")
	fx.notify(t)
	waitFor(t, "the approval's wake", func() bool { return fx.lastAssistant(t, s) == "It has started." })
	fx.idle(t, s)
	rows := fx.ag.db.wsAgents(`WHERE run_id=?`, s.Run)
	if len(rows) != 1 {
		t.Fatalf("the tile agents: %+v", rows)
	}

	fx.x.setAgent(rows[0].Session, func(a *wsAgent) { a.Status, a.NeedsSignin, a.Waiting = "idle", true, wsSigninWait })
	fx.notify(t)
	waitFor(t, "the sign-in's wake", func() bool { return fx.lastAssistant(t, s) == "Please sign in to Claude Code in the tile." })
	fx.idle(t, s)
	up := fx.updates(t, s)
	last := up[len(up)-1]
	for _, w := range []string{"waits for your person to sign in to Claude Code", "only they can", "never given the sign-in", "sends it the brief once they did", "don't start another session"} {
		if !strings.Contains(last, w) {
			t.Fatalf("the update lacks %q: %q", w, last)
		}
	}
	if strings.Contains(last, "Only they can answer it") {
		t.Fatalf("the update words a sign-in as a question: %q", last)
	}
	// its own words in a read
	if got := wsStatusWords(fx.ag.db.wsAgents(`WHERE run_id=?`, s.Run)[0]); !strings.Contains(got, "to sign in to Claude Code") || strings.Contains(got, "Only they can answer.") {
		t.Fatalf("tile_agent_result's words: %q", got)
	}

	fx.x.setAgent(rows[0].Session, func(a *wsAgent) { a.Status, a.NeedsSignin, a.Waiting = "running", false, "" })
	fx.notify(t)
	waitFor(t, "the run's wake", func() bool { return fx.lastAssistant(t, s) == "It runs." })
	if up := fx.updates(t, s); !strings.Contains(up[len(up)-1], "is working now: your person signed in, and xbin sent it the brief") {
		t.Fatalf("the update once it runs: %q", up[len(up)-1])
	}
}
