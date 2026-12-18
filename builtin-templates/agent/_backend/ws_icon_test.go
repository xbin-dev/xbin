package main

import (
	"fmt"
	"strings"
	"testing"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// covers D369 — a plan that makes a tile and starts its tile agent: that
// agent's brief says the tile is not finished without an icon, drawn by a
// sub-agent of its own — added by this backend before xbin's standing
// lines, shown to the model with the brief — and a start on a tile that
// already exists gets no such paragraph (xbind tells a session on a tile
// without an icon itself).
func TestWsPlanNewTileBriefHasTheIcon(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	f := fakeOf(fx.ag)
	f.on(forRun(s.Run, lastUser("rolls dice")), callTools(tc("p1", "plan_propose", wsDicePlan))).once()
	f.on(forRun(s.Run, lastTool("plan_propose")), say("One plan waits for you.")).once()
	fx.say(t, s, "Make a tool that rolls dice and give it to a new assistant")
	fx.idle(t, s)
	cs := planOf(t, fx)
	fx.x.mu.Lock()
	brief := str(fx.x.planArgs[cs.ID+"/2"]["brief"])
	fx.x.mu.Unlock()
	body, ok := strings.CutSuffix(brief, "\n\n"+xbin.BriefStanding)
	if !ok || !strings.HasSuffix(body, "\n\n"+wsIconParagraph) {
		t.Fatalf("the new tile's brief:\n%s", brief)
	}
	if got := fx.toolResult(t, s, "plan_propose"); !strings.Contains(got, wsIconParagraph) {
		t.Fatalf("the model isn't shown the brief with the icon:\n%s", got)
	}

	const existing = `{"title":"Fix the invoices tile","changes":[{"kind":"agent.start","args":{"tile":"apps/invoices","goal":"Totals add up","done_when":"the totals match the lines"},"why":"Its totals are wrong"}]}`
	f.on(forRun(s.Run, lastUser("fix the totals")), callTools(tc("p2", "plan_propose", existing))).once()
	f.on(forRun(s.Run, lastTool("plan_propose")), say("One plan waits for you.")).once()
	fx.say(t, s, "fix the totals of invoices")
	fx.idle(t, s)
	fx.x.mu.Lock()
	defer fx.x.mu.Unlock()
	n := 0
	for _, cs := range fx.x.sets {
		if !cs.Plan {
			continue
		}
		for _, it := range cs.Items {
			args := fx.x.planArgs[cs.ID+"/"+fmt.Sprint(it.N)]
			if it.Kind == "agent.start" && str(args["tile"]) == "apps/invoices" {
				n++
				if strings.Contains(str(args["brief"]), "icon") {
					t.Fatalf("a start on an existing tile:\n%s", args["brief"])
				}
			}
		}
	}
	if n != 1 {
		t.Fatalf("%d starts on apps/invoices", n)
	}
}
