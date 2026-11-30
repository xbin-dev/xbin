package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// signedOutX is the fake xbind where every coding agent would start signed
// out (start-defaults signIn "needed", D267).
type signedOutX struct{ *fakeXbin }

func (x signedOutX) StartDefaults(ctx context.Context, sid, tile string) (wsStartDefaults, error) {
	d, err := x.fakeXbin.StartDefaults(ctx, sid, tile)
	for i := range d.Harnesses {
		d.Harnesses[i].SignIn = "needed"
	}
	return d, err
}

// A brief whose start would begin signed out says so before anything else
// — tell your person, file nothing more — and says it once.
func TestWsBriefLeadsWithSignedOut(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	old := wsX
	wsX = signedOutX{fx.x}
	t.Cleanup(func() { wsX = old })
	f := fakeOf(fx.ag)
	f.on(forRun(s.Run, lastUser("square dots")), callTools(tc("b1", "tile_agent_brief", `{"tile":"apps/orders","goal":"Square status dots","done_when":"Every dot is an 8 px square"}`))).once()
	f.on(forRun(s.Run, lastTool("tile_agent_brief")), say("Waiting for the sign-in.")).once()
	fx.say(t, s, "square dots on Orders")
	fx.idle(t, s)
	got := fx.toolResult(t, s, "tile_agent_brief")
	if !strings.HasPrefix(got, "Before anything else: it would start signed out: your person must sign in to") || !strings.Contains(got, "file nothing more") {
		t.Fatalf("the brief's answer doesn't lead with the sign-in:\n%s", got)
	}
	if n := strings.Count(got, "signed out:"); n != 1 {
		t.Fatalf("the sign-in is said %d times:\n%s", n, got)
	}
}

// Two starts filed in one turn are two reviews: the second's answer says
// to make them one plan, naming the first; a start in a later turn, after
// the person wrote, says nothing of it. Every brief ends with xbin's
// standing lines, word for word.
func TestWsSameTurnStartsSayPlan(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	f := fakeOf(fx.ag)
	f.on(forRun(s.Run, lastUser("restyle both")), callTools(
		tc("b1", "tile_agent_brief", `{"tile":"apps/orders","goal":"Square status dots","done_when":"Every dot is an 8 px square"}`),
		tc("b2", "tile_agent_brief", `{"tile":"apps/invoices","goal":"Square status dots","done_when":"Every dot is an 8 px square"}`),
		tc("s1", "tile_agent_start", `{"brief":1}`), tc("s2", "tile_agent_start", `{"brief":2}`))).once()
	f.on(forRun(s.Run, lastTool("tile_agent_start")), say("Filed.")).once()
	fx.say(t, s, "restyle both tiles")
	fx.idle(t, s)
	result := func(id string) string {
		var c string
		_ = fx.ag.db.q.QueryRow(`SELECT content FROM messages WHERE run_id=? AND tool_call_id=?`, s.Run, id).Scan(&c)
		return c
	}
	if first := result("s1"); strings.Contains(first, "one plan") {
		t.Fatalf("the first start speaks of a plan: %s", first)
	}
	second := result("s2")
	reqs := fx.ag.db.wsReqs(`WHERE run_id=? AND kind=? ORDER BY id`, s.Run, wsReqSession)
	if len(reqs) != 2 {
		t.Fatalf("%d start requests", len(reqs))
	}
	for _, want := range []string{"file these as one plan so your person reviews once", "request_withdraw " + i64s(reqs[0].ID) + ", request_withdraw " + i64s(reqs[1].ID), "plan_propose", "request " + i64s(reqs[0].ID) + " (start a tile agent in apps/orders)"} {
		if !strings.Contains(second, want) {
			t.Errorf("the second start's answer lacks %q:\n%s", want, second)
		}
	}
	var asked wsAgentStart
	_ = json.Unmarshal(reqs[0].Body, &asked)
	if !strings.HasSuffix(asked.Prompt, "\n\n"+xbin.BriefStanding) {
		t.Fatalf("the brief doesn't end with xbin's standing lines:\n%s", asked.Prompt)
	}
	// a later turn: a start then is not part of that batch
	f.on(forRun(s.Run, lastUser("and calendar")), callTools(
		tc("b3", "tile_agent_brief", `{"tile":"apps/calendar","goal":"Square status dots","done_when":"Every dot is an 8 px square"}`),
		tc("s3", "tile_agent_start", `{"brief":3}`))).once()
	f.on(forRun(s.Run, lastTool("tile_agent_start")), say("Filed.")).once()
	fx.say(t, s, "and calendar, later")
	fx.idle(t, s)
	if third := result("s3"); strings.Contains(third, "one plan") {
		t.Fatalf("a start of a later turn speaks of the earlier ones: %s", third)
	}
}

func i64s(n int64) string { b, _ := json.Marshal(n); return string(b) }
