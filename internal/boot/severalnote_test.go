package boot

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/agenttools"
	"github.com/xbin-dev/xbin/internal/registry"
)

// What a coding agent on several tiles is told of them, for 2, 6, 20 and 50:
// what matters first, whole; then the tiles, and within what the agent keeps
// (Claude Code: 2048 characters) — in short where it is long, and where it
// doesn't end, saying so. The same text for the same tiles; none in a
// session on one.
func TestSeveralNote(t *testing.T) {
	ws := zsWorkspace(t)
	const n = 50
	var tiles []string
	var grants []registry.Grant
	for i := range n {
		tiles = append(tiles, fmt.Sprintf("apps/member%02d", i))
	}
	for i, tile := range tiles {
		dir := filepath.Join(ws, filepath.FromSlash(tile))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		files := map[string]string{"xbin.json": fmt.Sprintf(`{"title":"Member %d"}`, i), "index.html": "<!doctype html>\n"}
		if i%2 == 0 { // every other one has rules of its own
			files["AGENTS.md"] = "rules\n"
		}
		for name, body := range files {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if i > 0 { // each calls the first, and something that isn't in the session
			grants = append(grants, registry.Grant{From: tile, Target: tiles[0], Role: "reader"}, registry.Grant{From: tile, Target: "apps/zs", Role: "reader"})
		}
	}
	for _, tile := range tiles[1 : n-1] { // the last one calls them all
		grants = append(grants, registry.Grant{From: tiles[n-1], Target: tile, Role: "reader"})
	}
	raw, _ := json.Marshal(map[string]any{"schema": 1, "grants": grants})
	if err := os.WriteFile(filepath.Join(ws, "xbin.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "AGENTS.md"), []byte("how a tile is built\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := zsBoot(t, ws).st
	reg := st.Term.AgentTools
	session := func(provider string, k int) agenttools.Session {
		return agenttools.Session{ID: "s", Tile: tiles[0], Tiles: tiles[:k], Cwd: tiles[0], Provider: provider, Person: "owner", API: true}
	}
	told := []string{
		"tiles at once in this session and can change all of them",
		"every tile you changed is built and they go live together, by themselves",
		"Name files by their whole path (" + ws + "/apps/member01/…)",
		"What a tile's own AGENTS.md says holds in that tile: read it before you change that tile.",
		"call tile_build without a tile",
		"tile_build does the same at once: write the whole change first, in every tile and its pages, then call it.",
		"`bx -t apps/member01 status`", "`bx token apps/member01`", "`bx preview 'apps/member01?id=7' --text` says what its page shows",
	}
	for _, p := range agent.Providers() {
		for _, k := range []int{2, 6, 20, 50} {
			s := session(p.ID, k)
			in := reg.Instructions(s)
			if in != reg.Instructions(s) {
				t.Fatalf("%s, %d tiles: two texts for one set", p.ID, k)
			}
			if !strings.HasPrefix(in, "This server is xbind's own, the xbin workspace this coding session runs in (on "+fmt.Sprint(k)+" tiles).") {
				t.Errorf("%s, %d tiles: it begins %q", p.ID, k, clipTo(in, 200))
			}
			list := strings.Index(in, "\n\nThe tiles")
			if list < 0 {
				t.Fatalf("%s, %d tiles: no list in\n%s", p.ID, k, in)
			}
			for _, w := range told {
				if i := strings.Index(in, w); i < 0 || i > list {
					t.Errorf("%s, %d tiles: %q at %d, the list at %d", p.ID, k, w, i, list)
				}
			}
			text, _, _ := strings.Cut(in[list+2:], "\n\n")
			end := list + 2 + len(text)
			room := 12 << 10
			if p.ID == "claude" { // what the oldest one here keeps of these instructions
				room = 2048
			}
			if end > room {
				t.Errorf("%s, %d tiles: the list ends at %d, past %d", p.ID, k, end, room)
			}
			named := 0
			for i, tile := range tiles[:k] {
				line := lineWith(text, tile, st.WS)
				if line == "" {
					continue
				}
				named++
				reads := i%2 == 0 && (i > 0 || p.Docs == "") // the first one's are given to an agent that reads its own directory's
				if got := strings.Contains(line, "AGENTS.md first") || strings.HasPrefix(line, "- "+tile+"*"); got != reads {
					t.Errorf("%s, %d tiles: %q, its AGENTS.md to read: %v", p.ID, k, line, reads)
				}
				calls := ", calls " + tiles[0]
				if i == n-1 {
					calls += ", apps/member01, apps/member02, apps/member03, apps/member04, apps/member05 and 43 more"
				}
				if got := strings.HasSuffix(line, calls); got != (i > 0) || strings.Contains(line, "apps/zs") {
					t.Errorf("%s, %d tiles: whom %s calls: %q", p.ID, k, tile, line)
				}
			}
			more := fmt.Sprintf("\n- and %d more: tile_status names all of them", k-named)
			if named < k && !strings.HasSuffix(text, more) || named == k && strings.Contains(text, "more:") {
				t.Errorf("%s, %d tiles, %d of them named: the list ends %q", p.ID, k, named, text[max(0, len(text)-90):])
			}
			if p.ID != "claude" && named != k || p.ID == "claude" && named < min(k, 5) {
				t.Errorf("%s, %d tiles: only %d are named\n%s", p.ID, k, named, text)
			}
			if !utf8.ValidString(in) || strings.Contains(in, "What holds for this tile alone") || strings.Contains(in, "icon") {
				t.Errorf("%s, %d tiles: what a session on one tile is told is in it\n%s", p.ID, k, in)
			}
			if p.Docs != "up" && !strings.Contains(in[:list], filepath.Join(ws, "AGENTS.md")) {
				t.Errorf("%s, %d tiles: the workspace's AGENTS.md isn't named before the list", p.ID, k)
			}
			if testing.Verbose() && (p.ID == "claude" || p.ID == "codex") && k != 50 {
				t.Logf("%s, %d tiles (%d bytes to the list's end):\n%s", p.ID, k, end, in[:end])
			}
		}
		// on one tile: nothing of it, with or without the set named
		one := session(p.ID, 1)
		in := reg.Instructions(one)
		one.Tiles = nil
		if in != reg.Instructions(one) || strings.Contains(in, "The tiles") || strings.Contains(in, "at once") || !strings.Contains(in, "(on the tile "+tiles[0]+")") {
			t.Errorf("%s, one tile: %s", p.ID, in)
		}
	}
	// a session with no tile API is told of no credential
	s := session("claude", 3)
	s.API = false
	if in := reg.Instructions(s); strings.Contains(in, "bx token") || !strings.Contains(in, "The tiles") {
		t.Errorf("without the API: %s", in)
	}
}

// lineWith is the list's line on tile, by its directory or by its path.
func lineWith(text, tile, ws string) string {
	for _, l := range strings.Split(text, "\n") {
		if rest, ok := strings.CutPrefix(l, "- "+ws+"/"+tile); ok && strings.HasPrefix(rest, " (") {
			return l
		}
		if rest, ok := strings.CutPrefix(l, "- "+tile); ok && (rest == "" || rest[0] == '*' || rest[0] == ',') {
			return l
		}
	}
	return ""
}

func clipTo(s string, n int) string { return s[:min(n, len(s))] }
