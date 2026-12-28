//go:build linux && integration

package isolated

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/test/xbindtest"
)

// covers D441 — xbin Agent and bx in a real session on several tiles, over a
// release-style xbind with hack/fakeopenai as the model (a "ws:" line of the
// prompt is its script): it is told its tiles, finds and changes files in each
// by whole paths, and nowhere else; bx in its sandbox acts as the tile whose
// directory it stands in, as the first from $HOME, and as the one named; each
// tile has a token of its own. The conversation goes on with one tile more.
func TestXbinAgentSeveralTiles(t *testing.T) {
	a := xbindtest.Require(t).WithSealedBuilds(t)
	d := xbindtest.Start(t, a, xbindtest.Options{Auth: true, Production: true, Env: []string{"XBIN_VAULT_PASSPHRASE=xbindtest-vault"}})
	fake := xbindtest.FakeOpenAI(t, a)
	d.Must(t, "PUT", "/api/xbin/llm/upstreams/fake", map[string]any{"baseURL": fake + "/v1", "key": "sk-fake-XBINAGENT-0441"}, 200)
	d.Must(t, "PUT", "/api/xbin/llm/config", map[string]any{"defaults": map[string]any{"model": "fake/fake-chat"}}, 200)
	const pw = "pw-alice-x4s1"
	set := []string{"apps/orders", "apps/shop", "tools/stock"}
	const late, other = "tools/late", "apps/other"
	levels := map[string]string{other: "write"}
	for _, tile := range append(slices.Clone(set), late, other) {
		files := map[string]string{"xbin.json": fmt.Sprintf(`{"title": "The %s"}`, filepath.Base(tile)), "index.html": "<!doctype html>", "app.js": "export const price = 1;\n"}
		if tile == "apps/shop" {
			files["AGENTS.md"] = "In the shop, prices are whole numbers.\n"
		}
		d.WriteTile(t, tile, files)
		if tile != other {
			levels[tile] = "terminal"
		}
	}
	d.AddUser(t, "alice", pw, "user", levels, map[string]any{"termNet": true, "termApi": true})
	alice := xbindtest.Header{K: "Authorization", V: "Bearer " + d.Login(t, "alice", pw)}
	at := func(tile string) string { return filepath.Join(d.Workspace(), filepath.FromSlash(tile)) }

	type session struct {
		ID, Provider, Status string
		Tiles                []string
	}
	open := func(body map[string]any) session {
		t.Helper()
		var s session
		d.Must(t, "POST", "/api/xbin/term/sessions", body, 200, alice).Decode(t, &s)
		xbindtest.Eventually(t, 2*time.Minute, "the session idle", func() (bool, string) {
			var o struct{ Session session }
			d.Must(t, "GET", "/api/xbin/term/sessions/"+s.ID, nil, 200, alice).Decode(t, &o)
			return o.Session.Status == "idle", o.Session.Status
		})
		return s
	}
	// turn plays a script and answers what each of its calls came back with
	turn := func(id string, steps ...string) []string {
		t.Helper()
		events := func() []xaEvent {
			var o struct{ Events []xaEvent }
			d.Must(t, "GET", "/api/xbin/term/sessions/"+id+"/events?since=0&limit=5000", nil, 200, alice).Decode(t, &o)
			return o.Events
		}
		from := len(events())
		d.Must(t, "POST", "/api/xbin/term/sessions/"+id+"/prompt", map[string]any{"text": "ws: " + strings.Join(steps, " ;; ")}, 200, alice)
		var got []xaEvent
		xbindtest.Eventually(t, 3*time.Minute, "the end of the turn", func() (bool, string) {
			got = events()[from:]
			return slices.ContainsFunc(got, func(e xaEvent) bool { return e.Type == "turn.end" }), dump(got)
		})
		var order []string
		out := map[string]string{}
		for _, e := range got {
			call, _ := e.Data["id"].(string)
			if e.Type == "tool.call" && !slices.Contains(order, call) {
				order = append(order, call)
			}
			if s := resultText(e); s != "" {
				out[call] = s
			}
		}
		var res []string
		for _, c := range order {
			res = append(res, out[c])
		}
		if len(res) != len(steps) {
			t.Fatalf("%d calls ran of %d:\n%s", len(res), len(steps), dump(got))
		}
		return res
	}
	bash := func(cmd string) string { return fmt.Sprintf(`bash {"command":%q,"timeout_s":60}`, cmd) }

	s := open(map[string]any{"cwd": set[0], "tiles": set, "kind": "agent"})
	if s.Provider != "xbin" || !slices.Equal(s.Tiles, set) {
		t.Fatalf("the session: %+v", s)
	}
	edit := func(tile string) string {
		return fmt.Sprintf(`edit {"path":%q,"old_string":"price = 1","new_string":"price = 2"}`, at(tile)+"/app.js")
	}
	who := `for d in ` + at(set[0]) + ` ` + at(set[1]) + ` ` + at(set[2]) + ` "$HOME"; do cd "$d" && printf '%s ' "$(bx token | sha256sum | cut -c1-12)" && bx code prs >/dev/null && bx build | head -1; done; bx token ` + set[2] + ` | sha256sum | cut -c1-12`
	res := turn(s.ID, `glob {"pattern":"app.js"}`, `grep {"pattern":"whole numbers"}`, edit(set[1]), edit(set[2]),
		fmt.Sprintf(`write {"path":%q,"content":"x"}`, at(other)+"/x.txt"), bash(who))
	if want := at(set[0]) + "/app.js\n" + at(set[1]) + "/app.js\n" + at(set[2]) + "/app.js"; res[0] != want {
		t.Errorf("glob over all tiles: %q", res[0])
	}
	if want := at(set[1]) + "/AGENTS.md:1: In the shop, prices are whole numbers."; res[1] != want {
		t.Errorf("grep over all tiles: %q", res[1])
	}
	if !strings.Contains(res[4], "read-only file system") {
		t.Errorf("a write in a tile that isn't one of them: %q", res[4])
	}
	for i, want := range []string{"price = 1", "price = 2", "price = 2"} {
		if b, _ := os.ReadFile(at(set[i]) + "/app.js"); !strings.Contains(string(b), want) {
			t.Errorf("%s: %q, want %q", set[i], b, want)
		}
	}
	// bx: a token for each directory's tile, the first one's from $HOME, and
	// the build of the tile it stood in
	lines := strings.Split(strings.TrimSpace(res[5]), "\n")
	if len(lines) < 5 {
		t.Fatalf("bx in the sandbox:\n%s", res[5])
	}
	var tokens []string
	for i, tile := range []string{set[0], set[1], set[2], set[0]} {
		tok, built, _ := strings.Cut(lines[i], " ")
		tokens = append(tokens, tok)
		if !strings.HasPrefix(built, tile+" ") {
			t.Errorf("bx build, line %d: %q, want %s", i, lines[i], tile)
		}
	}
	if tokens[0] == tokens[1] || tokens[1] == tokens[2] || tokens[0] == tokens[2] || tokens[3] != tokens[0] || strings.TrimSpace(lines[4]) != tokens[2] {
		t.Errorf("the tokens: %q, bx token %s: %q", tokens, set[2], lines[4])
	}
	d.Must(t, "DELETE", "/api/xbin/term/sessions/"+s.ID, nil, 204, alice)

	// the same conversation with one tile more
	var hist []struct {
		ID    string
		Tiles []string
	}
	xbindtest.Eventually(t, 30*time.Second, "its history", func() (bool, string) {
		d.Must(t, "GET", "/api/xbin/agent/history?cwd="+set[1]+"&several=1", nil, 200, alice).Decode(t, &hist)
		return len(hist) == 1, fmt.Sprint(hist)
	})
	more := append(slices.Clone(set), late)
	slices.Sort(more[1:])
	if s = open(map[string]any{"cwd": set[0], "tiles": more, "kind": "agent", "resume": hist[0].ID}); !slices.Equal(s.Tiles, more) {
		t.Fatalf("resumed: %+v", s)
	}
	res = turn(s.ID, edit(late), bash("bx -t "+late+" build; bx token "+late+" | sha256sum | cut -c1-12"))
	if b, _ := os.ReadFile(at(late) + "/app.js"); !strings.Contains(string(b), "price = 2") || !strings.HasPrefix(res[1], late+" ") {
		t.Errorf("the tile that came with the resume: %q %q", b, res)
	}
}

// resultText is what a call came back with, as its tool.update carries it: a
// text of its content, or a command's output.
func resultText(e xaEvent) string {
	if e.Type != "tool.update" {
		return ""
	}
	var b strings.Builder
	list, _ := e.Data["content"].([]any)
	for _, it := range list {
		m, _ := it.(map[string]any)
		inner, _ := m["content"].(map[string]any)
		s, _ := inner["text"].(string)
		b.WriteString(s)
	}
	if out, _ := e.Data["output"].(string); b.Len() == 0 {
		return out
	}
	return b.String()
}
