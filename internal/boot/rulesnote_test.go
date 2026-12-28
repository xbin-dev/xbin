package boot

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/agenttools"
)

// Which AGENTS.md a session's coding agent starts without is named in the
// instructions of xbind's tool server, the one road that reaches every one
// of them: the workspace's for those that read their repository's alone or
// none, the tile's for one that reads none and for a session that starts in
// its $HOME. What each reads by itself was seen offline with the pinned CLIs
// and a scripted model: Claude Code every one up to the root, Codex and
// OpenCode the tile's repository's, Gemini CLI its GEMINI.md.
func TestRulesNote(t *testing.T) {
	ws := t.TempDir()
	st := &State{WS: ws, Cfg: &Config{}}
	reg := st.agentTools()
	root, tile := filepath.Join(ws, "AGENTS.md"), filepath.Join(ws, "apps", "x", "AGENTS.md")
	claudes := filepath.Join(filepath.Dir(tile), "CLAUDE.md")
	instructions := func(provider string, atHome bool) string {
		return reg.Instructions(agenttools.Session{ID: "s1", Tile: "apps/x", Cwd: "apps/x", AtHome: atHome, Provider: provider})
	}
	says := func(provider string, atHome bool) (rootNamed, tileNamed bool) {
		in := instructions(provider, atHome)
		return strings.Contains(in, root), strings.Contains(in, tile)
	}
	for _, p := range agent.Providers() { // no such files: nothing is named
		if r, own := says(p.ID, true); r || own {
			t.Errorf("%s: names files that aren't there: %v %v", p.ID, r, own)
		}
	}
	if err := os.MkdirAll(filepath.Dir(tile), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{root, tile} {
		if err := os.WriteFile(f, []byte("rules\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for id, reads := range map[string]struct{ up, tile bool }{
		"claude": {true, true}, "xbin": {true, true}, "codex": {false, true}, "opencode": {false, true}, "gemini": {false, false},
	} {
		if r, own := says(id, false); r == reads.up || own == reads.tile {
			t.Errorf("%s, starting in the tile: the workspace's named %v, the tile's %v", id, r, own)
		}
		if r, own := says(id, true); r == reads.up || !own {
			t.Errorf("%s, starting in $HOME: the workspace's named %v, the tile's %v", id, r, own)
		}
	}
	if in := instructions("one the catalog doesn't know", false); strings.Contains(in, "AGENTS.md") {
		t.Errorf("an unknown agent is told: %s", in)
	}
	// Claude Code of an older base image keeps 2048 characters: both notes come before that
	if i := strings.Index(instructions("codex", true), "read it before you work on the tile."); i < 0 || i > 2000 {
		t.Errorf("the note ends at %d", i)
	}

	// a link is a file to read; where there is no AGENTS.md, a CLAUDE.md is
	if err := os.Remove(tile); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(claudes, []byte("rules\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if in := instructions("claude", true); !strings.Contains(in, claudes) {
		t.Errorf("a tile with a CLAUDE.md alone: %s", in)
	}
	if err := os.Symlink("CLAUDE.md", tile); err != nil {
		t.Fatal(err)
	}
	if in := instructions("claude", true); !strings.Contains(in, tile) || strings.Contains(in, claudes) {
		t.Errorf("a tile whose AGENTS.md is a link: %s", in)
	}
}
