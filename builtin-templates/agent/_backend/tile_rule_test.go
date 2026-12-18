package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// xbin Agent's "always" and xbind's session rule are one meaning (the
// 2026-12-18 real run: an always on ./flaky.sh let a git commit run
// unasked): for every pair of writing calls, the agent skips asking about
// the second after an always on the first exactly when xbind's rule —
// recorded from the request the agent sends (its kind, title and declared
// width, sdk/acp RuleFor) and matched by xbind's own Permissions — answers
// it. Edits are kind-wide and say so; a command is its own words.
func TestTileRuleKeyIsXbindsRule(t *testing.T) {
	type call struct {
		name string
		args map[string]any
	}
	calls := []call{
		{"write", map[string]any{"path": "a.txt"}},
		{"edit", map[string]any{"path": "b.txt"}},
		{"bash", map[string]any{"command": "./flaky.sh"}},
		{"bash", map[string]any{"command": "./flaky.sh", "timeout_s": 5}},
		{"bash", map[string]any{"command": "git add notes.txt && git commit -q -m x"}},
		{"mcp:mail:send", map[string]any{"to": "a"}},
		{"mcp:mail:send", map[string]any{"to": "b"}},
		{"mcp:mail:drafts", map[string]any{}},
	}
	// what the agent sends: the request's call and its _meta.permission
	sent := func(c call) (acp.ToolCallRef, map[string]any) {
		var meta map[string]any
		if tileRuleWide[c.name] {
			meta = map[string]any{"rule": "kind"}
		}
		return acp.ToolCallRef{ID: "c", Kind: tileToolKind(c.name), Title: tileToolTitle(c.name, c.args)}, meta
	}
	opts := []acp.PermissionOption{{OptionID: "allow", Kind: acp.AllowOnce}, {OptionID: "allow_session", Kind: acp.AllowAlways}}
	for _, a := range calls {
		rule := acp.RuleFor(sent(a))
		for _, b := range calls {
			p := acp.NewPermissions()
			p.SetRules([]acp.Rule{rule})
			tc, _ := sent(b)
			_, auto := p.Request(tc, opts, nil)
			agent := tileRuleKey(a.name, a.args) == tileRuleKey(b.name, b.args)
			if agent != (auto != nil) {
				t.Errorf("after an always on %s %v: the agent asks about %s %v: %v; xbind's rule %+v answers it: %v", a.name, a.args, b.name, b.args, !agent, rule, auto != nil)
			}
		}
	}
	if acp.RuleFor(sent(calls[2])) != (acp.Rule{Kind: "execute", Title: "./flaky.sh"}) || acp.RuleFor(sent(calls[0])) != (acp.Rule{Kind: "edit"}) {
		t.Fatalf("the rules: %+v %+v", acp.RuleFor(sent(calls[2])), acp.RuleFor(sent(calls[0])))
	}
	// the table: a kind-wide tool's kind is one xbind records kind-wide
	for name := range tileRuleWide {
		if !slices.Contains(acp.RuleWideKinds, tileToolKind(name)) {
			t.Errorf("%s is kind-wide here, its kind %q is not at xbind", name, tileToolKind(name))
		}
	}
	if tileRuleWide["bash"] || slices.Contains(acp.RuleWideKinds, tileToolKind("bash")) {
		t.Fatal("a command is never kind-wide")
	}
}

// The "always" is worded as what it allows; a command that its title does
// not show whole (several lines, or clipped) is offered no "always" at all.
func TestTilePermOptionsWords(t *testing.T) {
	always := func(name string, args map[string]any) string {
		for _, o := range tilePermOptionsFor(name, args) {
			if o.Kind == acp.AllowAlways {
				return o.Name
			}
		}
		return ""
	}
	for _, c := range []struct {
		name string
		args map[string]any
		want string
	}{
		{"write", map[string]any{"path": "a"}, "Always allow edits in this session"},
		{"edit", map[string]any{"path": "a"}, "Always allow edits in this session"},
		{"bash", map[string]any{"command": "./flaky.sh"}, "Always allow this command in this session"},
		{"mcp:mail:send", map[string]any{}, "Always allow this call in this session"},
		{"bash", map[string]any{"command": "make\nmake test"}, ""},
		{"bash", map[string]any{"command": "echo " + strings.Repeat("x", 200)}, ""},
		{"bash", map[string]any{"command": "ls  -la"}, ""}, // its title folds the spaces: not its own words
	} {
		if got := always(c.name, c.args); got != c.want {
			t.Errorf("%s %v: always %q, want %q", c.name, c.args, got, c.want)
		}
	}
	for _, o := range tilePermOptionsFor("bash", map[string]any{"command": "make\nmake test"}) {
		if o.Kind != acp.AllowOnce && o.Kind != acp.RejectOnce {
			t.Fatalf("a multi-line command's options: %+v", o)
		}
	}
}
