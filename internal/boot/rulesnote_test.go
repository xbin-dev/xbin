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
// of them: the workspace's for those that read their repository's alone, the
// tile's for a session that starts in its $HOME. What each reads by itself
// was seen offline with the pinned CLIs and a scripted model: Claude Code
// every one up to the root, Codex and OpenCode the tile's repository's.
func TestRulesNote(t *testing.T) {
	ws := t.TempDir()
	st := &State{WS: ws, Cfg: &Config{}}
	reg := st.agentTools()
	root, tile := filepath.Join(ws, "AGENTS.md"), filepath.Join(ws, "apps", "x", "AGENTS.md")
	says := func(provider string, atHome bool) (rootNamed, tileNamed bool) {
		in := reg.Instructions(agenttools.Session{ID: "s1", Tile: "apps/x", Cwd: "apps/x", AtHome: atHome, Provider: provider})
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
	for id, readsUp := range map[string]bool{"claude": true, "xbin": true, "codex": false, "opencode": false, "gemini": false} {
		if r, own := says(id, false); r == readsUp || own {
			t.Errorf("%s, starting in the tile: the workspace's named %v, the tile's %v", id, r, own)
		}
		if r, own := says(id, true); r == readsUp || !own {
			t.Errorf("%s, starting in $HOME: the workspace's named %v, the tile's %v", id, r, own)
		}
	}
	in := reg.Instructions(agenttools.Session{ID: "s1", Tile: "apps/x", AtHome: true, Provider: "codex"})
	if i := strings.Index(in, "read it before you work on the tile."); i < 0 || i > 2000 {
		t.Errorf("the note ends at %d: Claude Code of an older base image keeps 2048 characters", i)
	}
}
