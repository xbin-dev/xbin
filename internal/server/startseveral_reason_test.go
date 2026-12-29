package server

// covers D441 — why a start needs a tile is a line that shows all it holds:
// it stands on the approval beside xbind's own words of that tile.

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAReasonShowsAllItHolds(t *testing.T) {
	ask := func(why string) error {
		return checkReasons(delegatedStart{agentCreateBody: agentCreateBody{Cwd: "apps/x", Tiles: []string{"apps/x", "apps/a"}}, Reasons: map[string]string{"apps/a": why}})
	}
	for _, r := range []rune{0, 7, '\t', '\n', '\v', 0x1b, 0x7f, 0x85, 0xad, 0x200b, 0x200d, 0x200f, 0x2028, 0x2029, 0x202e, 0x2060, 0x2066, 0xfeff, 0xe0041} {
		if ask("it reads"+string(r)+" the orders API") == nil {
			t.Errorf("U+%04X is taken", r)
		}
	}
	if err := ask("it reads the orders API — “0042”, für jede Bestellung, 注文番号 🙂"); err != nil {
		t.Errorf("ordinary text: %v", err)
	}

	// asked of a start, and of a plan's line
	w := newSetWorld(t)
	w.s.ChangeSets = planStub{}
	start := map[string]any{"cwd": "apps/x", "kind": "agent", "prompt": "Goal: x.", "provider": "fake", "tiles": []string{"apps/x", "apps/a"}, "reasons": map[string]string{"apps/a": "it reads \u202eeht IPA"}}
	line := map[string]any{"tile": "apps/x", "brief": "Goal: x.", "harness": "fake", "tiles": start["tiles"], "reasons": start["reasons"]}
	body, _ := json.Marshal(start)
	plan, _ := json.Marshal(map[string]any{"title": "t", "items": []any{map[string]any{"kind": "agent.start", "args": line}}})
	filed := w.fileRaw(w.agent, severalStart, string(body))
	planned := w.do(w.full, "POST", "/api/xbin/delegate/plans", string(plan), w.agent)
	for what, rec := range map[string]string{"a start": filed.Body.String(), "a plan's line": planned.Body.String()} {
		if !strings.Contains(rec, "a character that isn't shown") {
			t.Errorf("%s: %s", what, rec)
		}
	}
	if filed.Code < 400 || planned.Code < 400 {
		t.Errorf("filed %d, planned %d", filed.Code, planned.Code)
	}
}
