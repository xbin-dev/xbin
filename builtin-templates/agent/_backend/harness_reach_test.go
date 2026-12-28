package main

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// A coding agent in a box is told what the box bounds, in its own setting
// (D312): /tmp and its home where the manager isolates the box in one of
// the contract's words, the whole box where the manager says it is
// confined — and its mode table is the one it has there (Codex: its full
// access). A box isolated as "other" gets nothing.
func TestHarnessReach(t *testing.T) {
	look := func(id string) acp.Provider { p, _ := acp.Lookup(id); return p }
	confined := &sbxSandbox{Isolation: "namespace", Home: "/home/dev", Confined: true}
	open := &sbxSandbox{Isolation: "vm", Home: "/home/dev"}
	other := &sbxSandbox{Isolation: "other", Home: "/home/dev", Confined: true}

	oc := harnessReach(confined, look("opencode"))
	if oc.Env["OPENCODE_PERMISSION"] != `{"external_directory":{"*":"allow"}}` || !slices.Equal(oc.Dirs, []string{"/tmp", "/home/dev"}) {
		t.Errorf("opencode, confined: %#v", oc) // 1.x's permission, 2.x's additional directories
	}
	if oc := harnessReach(open, look("opencode")); oc.Env["OPENCODE_PERMISSION"] != `{"external_directory":{"/home/dev/*":"allow","/tmp/*":"allow"}}` {
		t.Errorf("opencode, a box not said confined: %#v", oc)
	}
	cl := harnessReach(confined, look("claude"))
	meta, _ := json.Marshal(cl.SessionMeta)
	if !slices.Equal(cl.Dirs, []string{"/tmp", "/home/dev"}) || string(meta) != `{"claudeCode":{"options":{"allowedTools":["Read(//**)"],"settings":{"pluginConfigs":{"cc-plugin-agents-md@builtin":{"options":{"instructionFiles":"claude-md-and-agents-md"}}}},"thinking":{"display":"summarized","type":"adaptive"}}}}` {
		t.Errorf("claude, confined: %#v %s", cl, meta)
	}
	if g := harnessReach(confined, look("gemini")); !slices.Equal(g.Args, []string{"--include-directories", "/tmp"}) {
		t.Errorf("gemini: %#v", g)
	}
	for _, id := range []string{"opencode", "claude", "codex", "gemini"} {
		if r := harnessReach(other, look(id)); !reflect.DeepEqual(r, acp.ReachSetup{}) {
			t.Errorf("%s in a box isolated as other: %#v", id, r)
		}
	}

	codex := look("codex")
	if in := inBox(confined, codex); in.DefaultMode != "agent-full-access" || autoModeOf(in) != "agent-full-access" || !in.Safe("agent-full-access") {
		t.Errorf("codex in a confined box: %+v", in)
	}
	for _, b := range []*sbxSandbox{open, other, nil} {
		if in := inBox(b, codex); autoModeOf(in) != "agent" || in.Safe("agent-full-access") {
			t.Errorf("codex in %+v: %+v", b, in)
		}
	}
	if r := harnessReach(confined, codex); !slices.Equal(r.Dirs, []string{"/home/dev"}) {
		t.Errorf("codex's writable root: %#v", r)
	}
}

// The mode a coding agent (re)starts in: its hands-off one as it has it in
// its box when the agent picked it (Auto), else the one named or set — a
// project task's own rule first.
func TestHarnessStartModeInBox(t *testing.T) {
	codex, _ := acp.Lookup("codex")
	confinedCodex := inBox(&sbxSandbox{Isolation: "namespace", Confined: true}, codex)
	s := &hsess{prov: confinedCodex}
	if m := s.startMode(&HarnessConfig{Mode: "agent", Auto: true}); m != "agent-full-access" {
		t.Errorf("codex, hands-off, confined box: %q", m)
	}
	if m := s.startMode(&HarnessConfig{Mode: "agent"}); m != "agent" {
		t.Errorf("codex, agent named: %q", m)
	}
	if m := (&hsess{prov: codex}).startMode(&HarnessConfig{Mode: "agent", Auto: true}); m != "agent" {
		t.Errorf("codex, hands-off, a box not confined: %q", m)
	}
	if m := (&hsess{prov: confinedCodex, task: true}).startMode(&HarnessConfig{Mode: "read-only"}); m != "agent-full-access" {
		t.Errorf("a project task's codex, confined: %q", m)
	}
	if got := approveModeOf(codex); got != "read-only" {
		t.Errorf("codex's approve: %q (its own default: it has none that asks before every edit and command)", got)
	}
	if oc, _ := acp.Lookup("opencode"); approveModeOf(oc) != "" {
		t.Error("opencode's approve: its own")
	}
}
