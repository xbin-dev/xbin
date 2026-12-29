package boot

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/term"
	"github.com/xbin-dev/xbin/internal/users"
)

// agentBins builds bx and the scripted agent, for a daemon that opens real
// agent sessions.
func agentBins(t *testing.T) (bin string) {
	t.Helper()
	bin = t.TempDir()
	repo, _ := filepath.Abs("../..")
	for _, b := range [][2]string{{"bx", "./cmd/bx"}, {"fakeacp", "./hack/fakeacp"}} {
		cmd := exec.Command("go", "build", "-o", filepath.Join(bin, b[0]), b[1]) // exec-ok: a test builds the tree's own tools
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build %s: %v\n%s", b[1], err, out)
		}
	}
	t.Setenv(agent.FakeEnv, filepath.Join(bin, "fakeacp"))
	return bin
}

// covers D441, D387 — GET /tiles/runtime/procs says of a person's session
// what the session's own routes would say to the same caller: an admin who
// views the workspace as them reads neither the name nor a command line of
// one on several tiles, nor of one on a tile that keeps each person's data
// apart, but for them counts it; of a session they may open as that person,
// all as ever. And the person, once they lost one of its tiles.
func TestTileProcsViewAs(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a workspace")
	}
	bin := agentBins(t)
	ws := zsWorkspace(t)
	if err := os.MkdirAll(filepath.Join(ws, "apps/apart"), 0o755); err != nil {
		t.Fatal(err)
	}
	for rel, body := range map[string]string{"xbin.json": `{"partition":["user","global"]}`, "index.html": "<!doctype html>"} {
		if err := os.WriteFile(filepath.Join(ws, "apps/apart", rel), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	d := zsBootWith(t, ws, func(c *Config) { c.Bin = bin })
	levels := map[string]string{"apps/zs": users.LevelTerminal, "apps/zsnode": users.LevelTerminal, "apps/apart": users.LevelTerminal}
	for _, u := range []users.User{{ID: "wsad", Role: users.RoleAdmin}, {ID: "bob", Role: users.RoleUser, Tiles: levels}} {
		if _, err := d.st.Users.Upsert(u, "password1"); err != nil {
			t.Fatal(err)
		}
	}
	u, _ := d.st.Users.Get("bob")
	bob := auth.Principal{UserID: "bob", User: u, Via: "session"}
	open := func(tiles ...string) string {
		t.Helper()
		info, code, err := d.st.Term.OpenAgentWith(bob, term.AgentOpen{Cwd: tiles[0], Tiles: tiles, Provider: "fake", Mode: "yolo", Name: "TOPSECRETNAME"})
		if err != nil {
			t.Fatalf("a session on %v: %d %v", tiles, code, err)
		}
		t.Cleanup(func() { d.st.Term.Kill(info.ID) })
		return info.ID
	}
	one, apart, both := open("apps/zs"), open("apps/apart"), open("apps/zs", "apps/zsnode")

	type row struct {
		ID, Name string
		Mine     bool
		Procs    []struct{ Cmd *string }
	}
	list := func(tile, cookie string) (rows map[string]row, others int) {
		t.Helper()
		code, body := d.do(t, "GET", "/api/xbin/tiles/runtime/procs?tile="+tile, "Cookie: "+cookie)
		var a struct {
			Sandboxes []row
			Others    struct{ Sandboxes int }
		}
		if code != 200 || json.Unmarshal(body, &a) != nil {
			t.Fatalf("%s: %d %s", tile, code, body)
		}
		rows = map[string]row{}
		for _, r := range a.Sandboxes {
			rows[r.ID] = r
		}
		return rows, a.Others.Sandboxes
	}
	themselves := auth.CookieName + "=" + d.st.Auth.NewSession("bob", "127.0.0.1")
	view := d.viewAs(t, "wsad", "bob")["Cookie"]
	for _, c := range []struct {
		who, cookie string
		shown       []string // of the three, on whichever of their tiles
	}{
		{"the person", themselves, []string{one, apart, both}},
		{"an admin viewing as them", view, []string{one}},
	} {
		for tile, on := range map[string][]string{"apps/zs": {one, both}, "apps/zsnode": {both}, "apps/apart": {apart}} {
			rows, others := list(tile, c.cookie)
			counted := 0
			for _, id := range on {
				r, there := rows[id]
				if want := slices.Contains(c.shown, id); there != want {
					t.Errorf("%s, %s: session %s is listed: %v, want %v", c.who, tile, id, there, want)
				} else if !want {
					counted++
				} else if !r.Mine || r.Name != "TOPSECRETNAME" || id != both && (len(r.Procs) == 0 || r.Procs[0].Cmd == nil) {
					t.Errorf("%s, %s: %+v", c.who, tile, r)
				}
			}
			if others != counted {
				t.Errorf("%s, %s: %d counted, want %d", c.who, tile, others, counted)
			}
		}
	}

	delete(levels, "apps/zsnode")
	if _, err := d.st.Users.Upsert(users.User{ID: "bob", Role: users.RoleUser, Tiles: levels}, ""); err != nil {
		t.Fatal(err)
	}
	if rows, others := list("apps/zs", themselves); rows[both].ID != "" || rows[one].ID == "" || others != 1 {
		t.Errorf("after they lost one of its tiles: %+v, %d counted", rows, others)
	}
}
