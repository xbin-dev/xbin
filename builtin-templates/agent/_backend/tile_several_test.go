package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// severalWorkspace makes a workspace of tiles that call each other; the
// second has an AGENTS.md of its own.
func severalWorkspace(t *testing.T, names ...string) (ws string, dirs []string) {
	ws = t.TempDir()
	writeFile(t, filepath.Join(ws, "AGENTS.md"), "WORKSPACE RULES")
	for i, n := range names {
		d := filepath.Join(ws, "apps", n)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(d, "server.js"), "// "+n+"\nconst price = 1;\n")
		if i == 1 {
			writeFile(t, filepath.Join(d, "AGENTS.md"), "RULES OF "+n)
		}
		dirs = append(dirs, d)
	}
	return ws, dirs
}

// A session on one tile is what it was: no further directory, or none that
// is another tile's, leaves every text as it stood.
func TestTileOneIsAsBefore(t *testing.T) {
	ws, dirs := severalWorkspace(t, "orders")
	env := tileEnv{Workspace: ws, Tile: "apps/orders", API: true, Shell: "/bin/bash"}
	for _, more := range [][]string{nil, {}, {dirs[0]}, {dirs[0] + "/", "apps/rel", ""}} {
		if s := tileSetOf(env, dirs[0], more); s != nil {
			t.Fatalf("%q: %v", more, s)
		}
	}
	want := "\n\n# Environment\n- Tile: apps/orders — its directory, your working directory: " + dirs[0] + "\n- Workspace root: " + ws + "\n- Platform: "
	block := tileEnvBlock(env, dirs[0], nil)
	if !strings.HasPrefix(block, want) || !strings.HasSuffix(block, "- Tile API: $XBIN_URL is xbind and $XBIN_TOKEN acts as this tile (bx and curl use them).") {
		t.Fatalf("the environment block:\n%s", block)
	}
	if p := tileSystemPrompt(env, dirs[0], nil); p != tileBasePrompt+block+tileInstructions(env, dirs[0]) {
		t.Fatal("the prompt of a session on one tile isn't the base, the environment and the instructions")
	}
	ss := &tileSession{cwd: dirs[0], srv: &tileServer{env: env}}
	args := map[string]any{"path": "server.js"}
	if k := ss.ruleKey("edit", args); k != tileRuleKey("edit", args) || ss.permWidth("edit", args)["rule"] != "kind" || ss.permOptions("edit", args)[1].Name != "Always allow edits in this session" {
		t.Fatalf("an always on an edit: %q %v", k, ss.permWidth("edit", args))
	}
}

// The wording for several tiles: every sentence it replaces is there to be
// replaced (one reworded in tileBasePrompt and not here would leave "you
// work on one tile" in the prompt), within the same bound, the icon's
// section gone.
func TestTileSeveralPromptWords(t *testing.T) {
	p := tileSeveralPrompt()
	for _, s := range []string{"one tile at", "that tile's sandbox", "Its icon", "icon.svg", "the icon", "the tile's directory", "inside the tile's", "build the tile", "the tile's files", "the tile's primary"} {
		if strings.Contains(p, s) {
			t.Errorf("the prompt for several tiles says %q", s)
		}
	}
	for _, s := range []string{"You work on several tiles at once", "go live together", "without a tile it builds every tile you changed", "read it before you change that tile", "# Sub-agents, forks, workflows", "# The sandbox"} {
		if !strings.Contains(p, s) {
			t.Errorf("the prompt for several tiles lacks %q", s)
		}
	}
	if n := len(strings.Fields(p)); n > 1500 {
		t.Errorf("%d words", n)
	}
	tileSetNow.Store(&tileSet{{"/w/a", "a"}, {"/w/b", "b"}})
	defer tileSetNow.Store(nil)
	if k := tileKidWords(); strings.Contains(k, "this tile") || strings.Contains(k, "rest of the tile") || strings.Contains(k, "the tile's settings") {
		t.Errorf("a sub-agent's contract: %s", k)
	}
	for _, s := range sandboxFileSpecs() {
		b, _ := json.Marshal(s)
		if strings.Contains(string(b), "this tile") || (s.Function.Name == "glob" || s.Function.Name == "grep") && !strings.Contains(string(b), "default: every tile you work on") {
			t.Errorf("%s: %s", s.Function.Name, b)
		}
	}
}

// The environment section names each tile with its whole path: the one the
// commands start in, one that isn't there, one with rules of its own, and
// whose API the session lacks.
func TestTileSeveralEnvironment(t *testing.T) {
	ws, dirs := severalWorkspace(t, "orders", "shop")
	getenv := map[string]string{"XBIN_WORKSPACE": ws, "XBIN_COMPONENT": "apps/orders", "XBIN_TILES": `{"apps/orders":"","apps/shop":"t2","apps/gone":""}`}
	env := readTileEnv(func(k string) string { return getenv[k] })
	set := tileSetOf(env, dirs[0], []string{dirs[1], filepath.Join(ws, "apps", "gone"), dirs[1] + "/"})
	got := tileEnvBlock(env, dirs[0], set)
	want := "\n\n# Environment\n- Tiles you work on; name their files by these whole paths:\n" +
		"  - apps/orders: " + dirs[0] + " (your working directory)\n" +
		"  - apps/shop: " + dirs[1] + " (read its AGENTS.md before you change it)\n" +
		"  - apps/gone: " + ws + "/apps/gone (not there)\n- Workspace root: " + ws + "\n"
	if !strings.HasPrefix(got, want) || !strings.HasSuffix(got, "prints that tile's token, for curl. This session has no API of apps/gone, apps/orders.") {
		t.Fatalf("the environment block:\n%s", got)
	}
	if n := set.at(dirs[1] + "/web/x.js"); n != "apps/shop" {
		t.Fatal(n)
	}
	if n := set.at(dirs[1] + "-old/x.js"); n != "" {
		t.Fatal(n)
	}
	// a person's partition starts in $HOME: the first tile is named as well
	home := t.TempDir()
	if set := tileSetOf(env, home, dirs); len(set) != 2 || set[0].name != "apps/orders" || strings.Contains(set.lines(home), "working directory") {
		t.Fatalf("from $HOME: %v", set)
	}
}

// Over the real client: a session on three tiles is told them, searches
// them all when no path is named, edits in two of them by whole paths; the
// same conversation goes on with one tile more, and is told that too.
func TestTileACPSeveralTiles(t *testing.T) {
	tileTest(t)
	ws, dirs := severalWorkspace(t, "orders", "shop", "stock", "late")
	steps := [][]tileFakeCall{
		{fcall("g", "glob", map[string]any{"pattern": "*.js"}), fcall("r", "grep", map[string]any{"pattern": "const price"}),
			fcall("n", "grep", map[string]any{"pattern": "nowhere to be found"}), fcall("p", "grep", map[string]any{"pattern": "price", "path": dirs[2]})},
		{fcall("e1", "edit", map[string]any{"path": dirs[1] + "/server.js", "old_string": "price = 1", "new_string": "price = 2"}),
			fcall("e2", "edit", map[string]any{"path": dirs[2] + "/server.js", "old_string": "price = 1", "new_string": "price = 2"})},
	}
	results := map[string]string{}
	f := newTileFakeModel(t, func(r *tileReq) tileReply {
		done := 0
		for i := len(r.Msgs) - 1; i >= 0 && r.Msgs[i]["role"] != "user"; i-- {
			if m := r.Msgs[i]; m["role"] == "tool" {
				results[fmt.Sprint(m["tool_call_id"])] = stripReminder(msgText(m))
			} else if m["role"] == "assistant" {
				done++
			}
		}
		if r.lastUser() == "work" && done < len(steps) {
			return tileReply{Calls: steps[done]}
		}
		return tileReply{Text: "done"}
	})
	env := tileTestEnv(t, f)
	env.Workspace, env.Tile = ws, "apps/orders"
	h, err := startTile(t, env, dirs[0], tileStart{mode: tileModeAuto, dirs: dirs[1:3]})
	if err != nil {
		t.Fatal(err)
	}
	if stop, from, end := h.prompt("work"); stop != "end_turn" {
		t.Fatalf("stop %q: %s", stop, dumpEvents(h.events()[from:end]))
	}
	js := func(d string) string { return d + "/server.js" }
	if want := js(dirs[0]) + "\n" + js(dirs[1]) + "\n" + js(dirs[2]); results["g"] != want {
		t.Errorf("glob with no path:\n%s\nwant\n%s", results["g"], want)
	}
	if want := js(dirs[0]) + ":2: const price = 1;\n" + js(dirs[1]) + ":2: const price = 1;\n" + js(dirs[2]) + ":2: const price = 1;"; results["r"] != want {
		t.Errorf("grep with no path:\n%s\nwant\n%s", results["r"], want)
	}
	if want := `nothing matches "nowhere to be found" in any of the 3 tiles`; results["n"] != want {
		t.Errorf("a grep that finds nothing: %q", results["n"])
	}
	if results["p"] != js(dirs[2])+":2: const price = 1;" {
		t.Errorf("grep in one tile: %q", results["p"])
	}
	for i, want := range []string{"price = 1", "price = 2", "price = 2"} {
		if b, _ := os.ReadFile(js(dirs[i])); !strings.Contains(string(b), want) {
			t.Errorf("%s: %s", dirs[i], b)
		}
	}
	sys := f.calls("turn")[0].system()
	for _, s := range []string{"You work on several tiles at once", dirs[1] + " (read its AGENTS.md before you change it)", "WORKSPACE RULES", "glob and grep without a path look in every tile"} {
		if !strings.Contains(sys, s) {
			t.Errorf("the prompt lacks %q", s)
		}
	}
	if strings.Contains(sys, dirs[3]) || strings.Contains(sys, "RULES OF") {
		t.Error("the prompt names a tile the session doesn't have, or carries another tile's rules")
	}
	id, _ := h.c.Session()
	h.close()

	before := len(f.calls("turn"))
	h, err = startTile(t, env, dirs[0], tileStart{resume: id, dirs: dirs[1:4]})
	if err != nil {
		t.Fatal(err)
	}
	if stop, _, _ := h.prompt("and late"); stop != "end_turn" {
		t.Fatal(stop)
	}
	last := f.calls("turn")[before]
	if !strings.Contains(last.system(), "  - apps/late: "+dirs[3]+"\n") || !last.has("work") {
		t.Errorf("resumed with one tile more: %s", last.system())
	}
	h.close()

	// and on one tile again, it is a session on one tile
	h, err = startTile(t, env, dirs[0], tileStart{resume: id})
	if err != nil {
		t.Fatal(err)
	}
	before = len(f.calls("turn"))
	if stop, _, _ := h.prompt("alone"); stop != "end_turn" {
		t.Fatal(stop)
	}
	if sys := f.calls("turn")[before].system(); !strings.HasPrefix(sys, tileBasePrompt) || strings.Contains(sys, "every tile") {
		t.Error("resumed on one tile, the prompt is still the one for several")
	}
	h.close()
}

// In "Ask before changes" an always on an edit holds for the tile it is in:
// the next edit there isn't asked about, one in another tile is, and a file
// in none of them is asked about each time. The rule xbind records says the
// same.
func TestTileACPSeveralAlways(t *testing.T) {
	tileTest(t)
	ws, dirs := severalWorkspace(t, "orders", "shop")
	outside := filepath.Join(t.TempDir(), "note.txt")
	w := func(id, path string) []tileFakeCall {
		return []tileFakeCall{fcall(id, "write", map[string]any{"path": path, "content": id})}
	}
	steps := [][]tileFakeCall{w("a1", "a.txt"), w("a2", dirs[0]+"/b.txt"), w("b1", dirs[1]+"/a.txt"), w("b2", dirs[1]+"/b.txt"), w("o1", outside), w("o2", outside+"2"), w("a3", dirs[0]+"/c.txt")}
	f := newTileFakeModel(t, func(r *tileReq) tileReply {
		n := 0
		for _, m := range r.Msgs {
			if m["role"] == "tool" {
				n++
			}
		}
		if n < len(steps) {
			return tileReply{Calls: steps[n]}
		}
		return tileReply{Text: "done"}
	})
	env := tileTestEnv(t, f)
	env.Workspace, env.Tile = ws, "apps/orders"
	h, err := startTile(t, env, dirs[0], tileStart{mode: tileModeAsk, dirs: dirs[1:]})
	if err != nil {
		t.Fatal(err)
	}
	from := len(h.events())
	if err := h.c.Send(context.Background(), "write"); err != nil {
		t.Fatal(err)
	}
	type asked struct{ Call, Always, Rule string }
	var got []asked
	for at := from; len(got) < 4; {
		ev, i := h.waitEvent(at, 20*time.Second, "a permission request", func(e acp.Event, _ map[string]any) bool { return e.Type == acp.EvPermissionRequest })
		var p struct {
			PID      string
			ToolCall struct{ Title string }
			Options  []acp.PermissionOption
			Rule     acp.Rule
		}
		_ = json.Unmarshal(ev.Data, &p)
		got = append(got, asked{p.ToolCall.Title, p.Options[1].Name, p.Rule.Title})
		rs, err := h.perms.Answer(p.PID, "allow_session", "", "user:t")
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rs {
			if err := h.c.RespondPermission(r); err != nil {
				t.Fatal(err)
			}
		}
		at = i + 1
	}
	if stop, end := h.turnEnd(from); stop != "end_turn" || len(h.ofType(from, end, acp.EvPermissionRequest)) != 4 {
		t.Fatalf("stop %q, asked %d times", stop, len(h.ofType(from, end, acp.EvPermissionRequest)))
	}
	want := []asked{
		{"Write a.txt", "Always allow edits in apps/orders in this session", "edits in apps/orders"},
		{"Write apps/shop/a.txt", "Always allow edits in apps/shop in this session", "edits in apps/shop"},
		{"Write " + outside, "Always allow this call in this session", "Write " + outside},
		{"Write " + outside + "2", "Always allow this call in this session", "Write " + outside + "2"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("asked\n%v\nwant\n%v", got, want)
	}
	h.close()
}

// On several tiles too, the agent stays silent about an edit exactly when
// the rule xbind recorded answers it (TestTileRuleKeyIsXbindsRule for one).
func TestTileSeveralRuleKeyIsXbindsRule(t *testing.T) {
	ss := &tileSession{cwd: "/w/apps/orders", srv: &tileServer{env: tileEnv{Home: "/home/p"}},
		tiles: tileSet{{"/w/apps/orders", "apps/orders"}, {"/w/apps/shop", "apps/shop"}, {"/w/apps/shop/admin", "apps/shop/admin"}}}
	type call struct {
		name string
		args map[string]any
	}
	var calls []call
	for _, p := range []string{"a.txt", "/w/apps/orders/b.txt", "../shop/a.txt", "/w/apps/shop/b.txt", "/w/apps/shop/admin/a.txt", "/w/apps/shop-old/a.txt", "~/a.txt", "/tmp/a.txt"} {
		calls = append(calls, call{"write", map[string]any{"path": p}}, call{"edit", map[string]any{"path": p}})
	}
	calls = append(calls, call{"bash", map[string]any{"command": "./x.sh"}}, call{"bash", map[string]any{"command": "git add ."}}, call{"mcp:mail:send", map[string]any{"to": "a"}})
	// what xbind records for an always on a, and whether that answers b
	// (sdk/acp Permissions: the same kind and title, or the rule b declares)
	rule := func(c call) (acp.Rule, acp.ToolCallRef) {
		tc := acp.ToolCallRef{ID: "c", Kind: tileToolKind(c.name), Title: tileToolTitle(c.name, c.args)}
		return acp.RuleFor(tc, ss.permWidth(c.name, c.args)), tc
	}
	for _, a := range calls {
		for _, b := range calls {
			ra, _ := rule(a)
			rb, tc := rule(b)
			answered := ra == rb || ra.Kind == tc.Kind && (ra.Title == "" || ra.Title == tc.Title)
			if silent := ss.ruleKey(a.name, a.args) == ss.ruleKey(b.name, b.args); silent != answered {
				t.Errorf("after an always on %s %v: the agent is silent about %s %v: %v; xbind answers it: %v", a.name, a.args, b.name, b.args, silent, answered)
			}
		}
	}
}
