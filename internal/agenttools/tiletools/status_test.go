package tiletools

import (
	"fmt"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/agenttools"
)

// covers D438 — an agent building a tile reads from tile_status how a
// notification the tile sent could be better; without one, nothing of it.
func TestStatusSaysTheNotifyHint(t *testing.T) {
	tl := &tools{}
	answer := func(hint string) agenttools.Result {
		return tl.statusAnswer(agenttools.Session{Tile: "apps/x"}, &depState{Tile: "apps/x"}, &tileStatus{NotifyHint: hint}, "main", "main", nil)
	}
	res := answer("It stands in front of the person and names no place to act.")
	if !strings.Contains(res.Text, "A notification this tile sent could be better: It stands in front of the person and names no place to act.") ||
		!strings.Contains(fmt.Sprintf("%s", res.Structured), `"notifyHint":"It stands`) {
		t.Fatalf("with a hint: %+v", res)
	}
	if res = answer(""); strings.Contains(res.Text, "notification") {
		t.Fatalf("without one: %s", res.Text)
	}
}
