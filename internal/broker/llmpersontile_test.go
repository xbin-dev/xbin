package broker

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/users"
)

// covers D287 — the LLM connector's question for a person's call that
// names a tile: a person acting as themselves, with terminal level on that
// registered tile, and nobody else; never a directory in a tile, a tile
// that isn't there or a sealed component.
func TestLLMPersonTile(t *testing.T) {
	b := testBroker(t)
	if err := os.MkdirAll(filepath.Join(b.Reg.Root, "apps", "calendar", "backend"), 0o755); err != nil {
		t.Fatal(err)
	}
	termUser := person("tess", map[string]string{"apps/*": users.LevelTerminal})
	noTerm := person("nora", map[string]string{"apps/calendar": users.LevelTerminal})
	noTerm.User.NoTerminal = true
	viewAs := termUser
	viewAs.Impersonator = "ada"
	frame := termUser
	frame.Component, frame.Via = "apps/calendar", "frame"
	terminal := termUser
	terminal.Component, terminal.Via = "apps/calendar", "terminal"
	delegate := termUser
	delegate.Via, delegate.Agent = "delegate", "xbin/wsagent"
	for _, tc := range []struct {
		name string
		p    auth.Principal
		tile string
		want bool
	}{
		{"terminal level", termUser, "apps/calendar", true},
		{"the owner token", codeOwner, "apps/calendar", true},
		{"write level", person("will", map[string]string{"apps/calendar": users.LevelWrite}), "apps/calendar", false},
		{"read level", person("rita", map[string]string{"apps/calendar": users.LevelRead}), "apps/calendar", false},
		{"a noTerminal account", noTerm, "apps/calendar", false},
		{"view-as", viewAs, "apps/calendar", false},
		{"a frame", frame, "apps/calendar", false},
		{"a terminal token", terminal, "apps/calendar", false},
		{"a workspace agent", delegate, "apps/calendar", false},
		{"an LLM key", auth.Principal{Via: "llm", UserID: "tess", User: termUser.User}, "apps/calendar", false},
		{"a directory in a tile", termUser, "apps/calendar/backend", false},
		{"no such tile", termUser, "apps/nope", false},
		{"the owner on no such tile", codeOwner, "apps/nope", false},
		{"a sealed component", codeOwner, "xbin/wsagent", false},
		{"a path that isn't one", codeOwner, "../apps/calendar", false},
	} {
		if got := b.LLMPersonTile(tc.p, tc.tile); got != tc.want {
			t.Errorf("%s on %s: %v, want %v", tc.name, tc.tile, got, tc.want)
		}
	}
}
