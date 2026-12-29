package main

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// workspaceViewX is the fake xbind whose start-defaults with no tile answers
// the workspace's view (D300): OpenCode on the workspace's model, the
// person signed in to Codex, Claude Code needing a sign-in — or refuses it,
// as an xbind from before D300 does. It counts the reads.
type workspaceViewX struct {
	*fakeXbin
	reads  *atomic.Int32
	refuse bool
}

func (x workspaceViewX) StartDefaults(ctx context.Context, sid, tile string, others ...string) (wsStartDefaults, error) {
	if tile != "" {
		return x.fakeXbin.StartDefaults(ctx, sid, tile, others...)
	}
	x.reads.Add(1)
	if x.refuse {
		return wsStartDefaults{}, &xbin.DelegateError{Status: 403, Message: "alice doesn't have terminal access there: their agent can't start a tile agent"}
	}
	return wsStartDefaults{Harness: "codex", Harnesses: []wsHarness{
		{ID: "claude", Name: "Claude Code", SignIn: "needed"},
		{ID: "codex", Name: "Codex", SignIn: "own"},
		{ID: "gemini", Name: "Gemini CLI"},
		{ID: "opencode", Name: "OpenCode", NoSignIn: true, SignIn: "connector"},
	}}, nil
}

// covers D300 — the per-turn block says which coding agents are ready and
// which a start that names none runs on, from xbind's workspace view, asked
// at most once a minute; nothing when xbind doesn't say.
func TestWsPromptCodingAgents(t *testing.T) {
	want := "Coding agents (for tile agents): a start that names none runs on Codex, unless a tile's rules or your person's choice for it differ.\n" +
		"- Claude Code: needs your person's sign-in\n" +
		"- Codex: ready — your person is signed in\n" +
		"- Gemini CLI: needs your person's own sign-in (none seen yet)\n" +
		"- OpenCode: ready — runs on the workspace's model\n"
	var reads atomic.Int32
	d, _ := workspaceViewX{reads: &reads}.StartDefaults(context.Background(), "", "")
	if got := wsCodingAgentsOf(d); got != want {
		t.Fatalf("the passage:\n%s\nwant:\n%s", got, want)
	}
	if got := wsCodingAgentsOf(wsStartDefaults{}); got != "" {
		t.Fatalf("no coding agent: %q", got)
	}
	offered := wsStartDefaults{Harness: "claude", Harnesses: []wsHarness{{ID: "claude", Name: "Claude Code", SignIn: "needed", SignInOffered: true}}}
	if got := wsCodingAgentsOf(offered); !strings.Contains(got, "- Claude Code: ready if your person approves the start with their saved sign-in\n") || strings.Contains(got, "si_") {
		t.Fatalf("a saved sign-in offered: %q", got)
	}

	for _, refuse := range []bool{false, true} {
		// a subtest each: one fixture's engine is drained, and the seams put back, before the next one's
		t.Run(map[bool]string{false: "allowed", true: "refused"}[refuse], func(t *testing.T) {
			fx := newWsFix(t)
			s := fx.main(t)
			reads.Store(0)
			fx.useX(t, workspaceViewX{fakeXbin: fx.x, reads: &reads, refuse: refuse})
			f := fakeOf(fx.ag)
			f.on(forRun(s.Run, lastUser("what runs")), callTools(tc("m1", "workspace_map", `{}`))).once()
			f.on(forRun(s.Run, lastTool("workspace_map")), say("Codex, by default.")).once()
			fx.say(t, s, "what runs my tile agents?")
			fx.idle(t, s)
			calls := f.callsFor(s.Run)
			if len(calls) < 2 {
				t.Fatalf("%d model calls", len(calls))
			}
			for _, c := range calls {
				dyn := systemOf(c)[len(wsSystem()):]
				if has := strings.Contains(dyn, want); has == refuse {
					t.Fatalf("refused %v: the block:\n%s", refuse, dyn)
				}
				if refuse && strings.Contains(dyn, "Coding agents") {
					t.Fatalf("a refused read still speaks of coding agents:\n%s", dyn)
				}
			}
			if n := reads.Load(); n != 1 {
				t.Fatalf("refused %v: xbind asked %d times for %d model calls", refuse, n, len(calls))
			}
		})
	}
}

// covers D300 — a brief's and a start's answer say why xbin picked the
// coding agent when nobody named one, in the rule's words, and what it runs
// on; the person's own choice is named as theirs.
func TestWsRunsOnSaysXbinsPick(t *testing.T) {
	hs := []wsHarness{
		{ID: "claude", Name: "Claude Code", SignIn: "needed"},
		{ID: "codex", Name: "Codex", SignIn: "own"},
		{ID: "opencode", Name: "OpenCode", NoSignIn: true, SignIn: "connector"},
		{ID: "gemini", Name: "Gemini CLI", SignInOffered: true},
	}
	chosen := func(id, from string) *wsChosenNow {
		return &wsChosenNow{Harness: id, From: map[string]string{"harness": from}}
	}
	for _, c := range []struct {
		d             wsStartDefaults
		picked, named string
		want          string
	}{
		{wsStartDefaults{Harness: "opencode", Harnesses: hs, Chosen: chosen("opencode", "default")}, "", "",
			"OpenCode (xbin's pick: the workspace's model serves it), acts without asking, on the workspace's model with no sign-in"},
		{wsStartDefaults{Harness: "codex", Harnesses: hs, Chosen: chosen("codex", "default")}, "", "",
			"Codex (xbin's pick: one your person is signed in to), acts without asking, on your person's own sign-in"},
		{wsStartDefaults{Harness: "gemini", Harnesses: hs, Chosen: chosen("gemini", "default")}, "", "",
			"Gemini CLI (xbin's pick: one your person is signed in to), acts without asking, on your person's saved sign-in if they approve the start with it (xbin's approval names it)"},
		{wsStartDefaults{Harness: "opencode", Harnesses: hs, Chosen: chosen("codex", "tile")}, "", "",
			"Codex (your person's own choice for this tile), acts without asking, on your person's own sign-in"},
		{wsStartDefaults{Harness: "opencode", Harnesses: hs, Chosen: chosen("opencode", "default")}, "codex", "",
			"Codex, acts without asking, on your person's own sign-in"},
		// their own model, and a model the start names, which comes before it where offered (D380)
		{wsStartDefaults{Harness: "codex", Harnesses: hs, Chosen: &wsChosenNow{Harness: "codex", Model: "gpt-5", From: map[string]string{"harness": "preference", "model": "preference"}}}, "", "",
			"Codex (your person's preference), model gpt-5, acts without asking, on your person's own sign-in"},
		{wsStartDefaults{Harness: "codex", Harnesses: hs, Chosen: &wsChosenNow{Harness: "codex", Model: "gpt-5", From: map[string]string{"harness": "preference", "model": "preference"}}}, "", "o3",
			"Codex (your person's preference), model o3 as named, where offered, acts without asking, on your person's own sign-in"},
		// what the approval would preselect, from xbind's dry run (D380): the coding agent and model the start names
		// first; its mode held to asking where the person's own asks, and said where it has none that asks
		{wsStartDefaults{Harness: "codex", Harnesses: hs, Chosen: &wsChosenNow{Harness: "gemini", Model: "flash", Mode: "default", Asks: true, ModeHeld: "…",
			From: map[string]string{"harness": "agent", "model": "agent", "mode": "held"}}}, "", "",
			"Gemini CLI (as you named it: the approval preselects it), model flash as named, asks before acting (held so: your person's own choice asks), on your person's saved sign-in if they approve the start with it (xbin's approval names it)"},
		{wsStartDefaults{Harness: "claude", Harnesses: hs, Chosen: &wsChosenNow{Harness: "codex", Mode: "agent", ModeHeld: "…",
			From: map[string]string{"harness": "agent", "model": "default", "mode": "default"}}}, "", "",
			"Codex (as you named it: the approval preselects it), acts without asking (it has no mode that asks, though your person's own choice does: say so when you ask), on your person's own sign-in"},
	} {
		if got := wsRunsOnOf(c.d, c.picked, c.named); got != c.want {
			t.Errorf("%s picked %q:\n got %s\nwant %s", c.d.Chosen.Harness, c.picked, got, c.want)
		}
	}
	// the one they named needs a sign-in: said, with the ready ones pointed to
	d := wsStartDefaults{Harness: "opencode", Harnesses: hs, Chosen: chosen("opencode", "default")}
	if got := wsRunsOnOf(d, "claude", ""); !strings.Contains(got, "it would start signed out") || !strings.Contains(got, `another coding agent is ready ("Coding agents", under This session)`) {
		t.Fatalf("a named one that needs a sign-in: %s", got)
	}
}
