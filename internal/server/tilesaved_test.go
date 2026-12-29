package server

// covers D441 — tilesaved.go: a person's agent reads how what is saved in a
// tile stands, and that a session whose turn is over still settles; the
// person's own list of their sessions says nothing more than it did.

import (
	"strings"
	"testing"
)

func TestTheAgentReadsWhatGoesLive(t *testing.T) {
	w := newSetWorld(t)
	s := w.start(w.agent, "Goal: x.", []string{"apps/x"}, nil)
	waitIdle(t, w.dWorld, s.ID)
	settling := true
	w.s.TurnSettling = func(id string) bool { return settling && id == s.ID }
	w.s.TileSaved = func(tile string) TileSaved {
		return TileSaved{State: SavedFailed, Why: "build failed:\nmain.go:1: x", Serves: true}
	}
	const list = severalStart + "?origin=agent&compact=1"
	if rec := w.do(w.full, "GET", list, "", w.agent); !strings.Contains(rec.Body.String(), `"settling":true`) {
		t.Errorf("the agent's list: %s", rec.Body.String())
	}
	if rec := w.do(w.full, "GET", list, "", w.person); rec.Code != 200 || strings.Contains(rec.Body.String(), "settling") {
		t.Errorf("the person's list: %d %s", rec.Code, rec.Body.String())
	}
	settling = false
	if rec := w.do(w.full, "GET", list, "", w.agent); strings.Contains(rec.Body.String(), "settling") {
		t.Errorf("once it settled: %s", rec.Body.String())
	}
	rec := w.do(w.full, "GET", "/api/xbin/delegate/tile?tile=apps/x", "", w.agent)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"saved":{"state":"failed","why":"build failed:\nmain.go:1: x","serves":true}`) {
		t.Errorf("where the tile stands: %d %s", rec.Code, rec.Body.String())
	}
}
