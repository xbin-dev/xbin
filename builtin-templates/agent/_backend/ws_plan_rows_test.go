package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// A decided plan's line keeps, for its row on the card (D337), the parts of
// xbind's record a row draws: only the named arguments, each short — a
// longer one left out, never cut —, never a brief; what a start started on.
func TestPlanLineParts(t *testing.T) {
	long := strings.Repeat("a", 201)
	args := wsLineArgs(json.RawMessage(`{"tile":"apps/dice","brief":"Goal: x","harness":"opencode","path":"` + long + `",
		"providers":["apps/a","apps/b"],"add":true,"value":5,"component":{"x":1}}`))
	if len(args) != 4 || args["tile"] != "apps/dice" || args["harness"] != "opencode" || args["add"] != true || len(args["providers"].([]string)) != 2 {
		t.Fatalf("the row's args: %#v", args)
	}
	if got := wsLineArgs(json.RawMessage(`{"providers":["apps/a","` + long + `"]}`)); got != nil {
		t.Fatalf("a list with a long name is left out whole: %#v", got)
	}
	if wsLineArgs(json.RawMessage(`{"brief":"Goal: x"}`)) != nil || wsLineArgs(nil) != nil {
		t.Fatal("nothing a row draws: no args")
	}
	s := wsLineStart(json.RawMessage(`{"tile":"apps/dice","provider":"opencode","providerName":"OpenCode","mode":"","asks":false,"prompt":"Goal: x"}`))
	if s == nil || s.ProviderName != "OpenCode" || s.Mode != "" || s.Asks == nil || *s.Asks {
		t.Fatalf("the start's parts: %+v", s)
	}
	if raw, _ := json.Marshal(s); strings.Contains(string(raw), "Goal") || !strings.Contains(string(raw), `"asks":false`) {
		t.Fatalf("as served: %s", raw)
	}
	if wsLineStart(json.RawMessage(`{"tile":"apps/dice"}`)) != nil || wsLineStart(nil) != nil {
		t.Fatal("a start xbind didn't resolve: none")
	}
}
