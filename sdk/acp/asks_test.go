package acp

import "testing"

// "Asks before acting" is the harness's ask or plan mode and no other:
// the modes that edit or run on their own are Safe (no bypass) and do not
// ask before every edit and command.
func TestAsksIsTheAskAndPlanModesOnly(t *testing.T) {
	// OpenCode: none — its plan agent runs commands and fetches unasked, and a tile's own config and plugins
	// load into the session (opencode 1.18.32, D250 review M2). Codex: none either where its own sandbox works —
	// read-only runs a command that only reads unasked, workspace-write and agent edit and run in its directory
	// (codex-acp 2.15.0's mode table, D312)
	// xbin Agent (D342): ask requests a permission before each change, auto works through a task unasked
	asks := map[string][]string{"claude": {"default", "plan"}, "codex": {}, "gemini": {"default", "plan"}, "opencode": {}, "xbin": {"ask"}}
	acts := map[string][]string{"claude": {"acceptEdits", "auto", "bypassPermissions"}, "codex": {"read-only", "workspace-write", "agent", "agent-full-access"},
		"gemini": {"autoEdit", "yolo"}, "opencode": {"build", "plan"}, "xbin": {"auto"}}
	for _, p := range Catalog() {
		if _, known := asks[p.ID]; !known {
			t.Errorf("%s: a shipped harness this test doesn't know — say which of its modes ask before every edit and command", p.ID)
		}
		for _, m := range asks[p.ID] {
			if !p.Asks(m) {
				t.Errorf("%s %s: doesn't count as asking", p.ID, m)
			}
		}
		for _, m := range append(acts[p.ID], "", "nosuch") {
			if p.Asks(m) {
				t.Errorf("%s %q counts as asking before every edit and command", p.ID, m)
			}
		}
		for _, m := range p.Modes { // every mode is decided here, one way or the other
			known := false
			for _, k := range append(asks[p.ID], acts[p.ID]...) {
				known = known || k == m.ID
			}
			if !known {
				t.Errorf("%s has a mode %q this test doesn't place", p.ID, m.ID)
			}
			if m.Explicit && p.Asks(m.ID) {
				t.Errorf("%s %s is a bypass mode and counts as asking", p.ID, m.ID)
			}
		}
	}
	if (Provider{}).Asks("default") {
		t.Error("a harness the catalog lacks asks")
	}
}

// AskingMode is the one asking mode a session that must ask opens in: the
// ask mode, else the plan mode, else the first of AskModes — and none for
// OpenCode or Codex (D250 review M2; D312).
func TestAskingMode(t *testing.T) {
	want := map[string]string{"claude": "default", "codex": "", "gemini": "default", "opencode": "", "xbin": "ask"}
	for _, p := range Catalog() {
		if got := p.AskingMode(); got != want[p.ID] {
			t.Errorf("%s: %q, want %q", p.ID, got, want[p.ID])
		}
	}
	if got := Fake([]string{"fakeacp", "--no-default-mode"}).AskingMode(); got != "ask" {
		t.Errorf("the fake with no default mode: %q", got)
	}
}

// The mode a session works in without stopping to ask (D251): the default
// of one a person's workspace agent starts — never a bypass mode.
func TestWorkMode(t *testing.T) {
	want := map[string]string{"claude": "auto", "codex": "agent", "gemini": "autoEdit", "opencode": "", "xbin": "auto"}
	for _, p := range Catalog() {
		if got := p.WorkMode(); got != want[p.ID] {
			t.Errorf("%s: work mode %q, want %q", p.ID, got, want[p.ID])
		}
		if m := p.WorkMode(); m != "" && !p.Safe(m) {
			t.Errorf("%s: the work mode %q is a bypass mode", p.ID, m)
		}
	}
	if got := Fake([]string{"fakeacp"}).WorkMode(); got != "auto" {
		t.Errorf("the scripted agent's: %q", got)
	}
}
