package boot

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/sbx"
	"github.com/xbin-dev/xbin/internal/users"
)

// startSleeper is a host process standing for a sandbox's first process.
func startSleeper(t *testing.T) int {
	t.Helper()
	cmd := exec.Command("sleep", "300")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	return cmd.Process.Pid
}

// GET /tiles/runtime/procs, every caller (D387): an admin (the root token,
// an admin's login) sees every sandbox and may kill; a person with
// terminal level sees the shared backend and their own session, the other
// person's counted; a person with write, one with no level, the tile's
// terminal and frame credentials, a system component and a missing tile
// get nothing. And the POSTs: an admin's alone, their refusals in words.
func TestTileProcsRoutes(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a workspace")
	}
	d := zsBoot(t, zsWorkspace(t))
	for _, u := range []users.User{
		{ID: "wsad", Role: users.RoleAdmin},
		{ID: "bob", Role: users.RoleUser, Tiles: map[string]string{"apps/zs": users.LevelTerminal}},
		{ID: "carol", Role: users.RoleUser, Tiles: map[string]string{"apps/zs": users.LevelWrite}},
		{ID: "nell", Role: users.RoleUser},
	} {
		if _, err := d.st.Users.Upsert(u, "password1"); err != nil {
			t.Fatal(err)
		}
	}
	cookie := func(id string) string {
		return "Cookie: " + auth.CookieName + "=" + d.st.Auth.NewSession(id, "127.0.0.1")
	}
	owner := "Bearer " + d.owner
	backend, bobs, carols := startSleeper(t), startSleeper(t), startSleeper(t)
	for _, e := range []sbx.Entry{
		{ID: "backend:apps~zs-0d38f4f5:g1", Kind: sbx.Backend, Tile: "apps/zs", Mode: sbx.Host, PID: backend, Gen: 1},
		{ID: "bobterm", Kind: sbx.Terminal, Tile: "apps/zs", User: "bob", Mode: sbx.Host, PID: bobs},
		{ID: "carolterm", Kind: sbx.Terminal, Tile: "apps/zs", User: "carol", Mode: sbx.Host, PID: carols},
	} {
		t.Cleanup(d.st.Sbx.Add(e))
	}
	type answer struct {
		CanKill   bool `json:"canKill"`
		Sandboxes []struct {
			ID    string `json:"id"`
			Mine  bool   `json:"mine"`
			Procs []struct {
				PID   int     `json:"pid"`
				Name  string  `json:"name"`
				Cmd   *string `json:"cmd"`
				Start int64   `json:"start"`
			} `json:"procs"`
		} `json:"sandboxes"`
		Others struct{ Sandboxes int } `json:"others"`
	}
	get := func(name, q, cred string, want int) answer {
		t.Helper()
		code, body := d.do(t, "GET", "/api/xbin/tiles/runtime/procs"+q, cred)
		if code != want {
			t.Fatalf("%s: %d %s, want %d", name, code, body, want)
		}
		var a answer
		if code == 200 {
			if err := json.Unmarshal(body, &a); err != nil {
				t.Fatal(err)
			}
		} else if code != 401 && !strings.Contains(string(body), `"error"`) { // 401 is the auth middleware's, before any route
			t.Errorf("%s: %s, want the error shape", name, body)
		}
		return a
	}
	for name, cred := range map[string]string{"the root token": owner, "an admin's login": cookie("wsad")} {
		a := get(name, "?tile=apps/zs", cred, 200)
		if !a.CanKill || len(a.Sandboxes) != 3 || a.Others.Sandboxes != 0 {
			t.Errorf("%s: %+v", name, a)
		}
		for _, s := range a.Sandboxes {
			if len(s.Procs) != 1 || s.Procs[0].Name != "sleep" || s.Procs[0].Start <= 0 {
				t.Errorf("%s: %s's processes %+v", name, s.ID, s.Procs)
			}
			if hasCmd := s.Procs[0].Cmd != nil; hasCmd != (s.ID == "backend:apps~zs-0d38f4f5:g1") {
				t.Errorf("%s: %s's cmd given: %v", name, s.ID, hasCmd)
			}
		}
	}
	a := get("a person with terminal level", "?tile=apps/zs", cookie("bob"), 200)
	if a.CanKill || len(a.Sandboxes) != 2 || a.Sandboxes[0].ID != "backend:apps~zs-0d38f4f5:g1" || a.Sandboxes[1].ID != "bobterm" ||
		!a.Sandboxes[1].Mine || a.Others.Sandboxes != 1 || a.Sandboxes[1].Procs[0].Cmd == nil {
		t.Errorf("bob: %+v", a)
	}
	frame := httptest.NewRequest("GET", d.url+"/api/xbin/tiles/runtime/procs?tile=apps/zs", nil)
	frame.RequestURI = ""
	frame.Header.Set(auth.FrameTokenHeader, d.st.Auth.MintFrameToken("apps/zs", "bob", time.Minute))
	if resp, err := http.DefaultClient.Do(frame); err != nil || resp.StatusCode != 403 {
		t.Errorf("the tile's frame: %v %v", resp, err)
	} else {
		resp.Body.Close()
	}
	for name, c := range map[string]struct {
		q, cred string
		want    int
	}{
		"a person with write":              {"?tile=apps/zs", cookie("carol"), 403},
		"a person with no level":           {"?tile=apps/zs", cookie("nell"), 403},
		"the tile's terminal, bob's":       {"?tile=apps/zs", "Bearer " + d.st.Auth.MintTerminal("apps/zs", "bob"), 403},
		"the tile's owner-driven terminal": {"?tile=apps/zs", "Bearer " + d.st.Auth.MintTerminal("apps/zs", ""), 403},
		"no tile":                          {"", owner, 400},
		"a system component":               {"?tile=xbin/agent", owner, 400},
		"a tile that doesn't exist":        {"?tile=apps/none", owner, 404},
		"no credential":                    {"?tile=apps/zs", "", 401},
	} {
		get(name, c.q, c.cred, c.want)
	}

	// the POSTs
	post := func(name, path, body, cred string, want int, words string) map[string]any {
		t.Helper()
		req, _ := http.NewRequest("POST", d.url+"/api/xbin"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if c, ok := strings.CutPrefix(cred, "Cookie: "); ok {
			req.Header.Set("Cookie", c)
		} else {
			req.Header.Set("Authorization", cred)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != want || !strings.Contains(string(b), words) {
			t.Errorf("%s: %d %s, want %d %q", name, resp.StatusCode, b, want, words)
		}
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		return m
	}
	child := `{"tile":"apps/zs","sandbox":"bobterm","pid":` + itoa(bobs+100000) + `,"start":1,"signal":"TERM"}`
	post("a kill by a person with terminal level", "/tiles/runtime/kill", child, cookie("bob"), 403, "workspace admin's")
	post("a kill by the tile's terminal", "/tiles/runtime/kill", child, "Bearer "+d.st.Auth.MintTerminal("apps/zs", ""), 403, "workspace admin's")
	post("a kill with HUP", "/tiles/runtime/kill", strings.Replace(child, "TERM", "HUP", 1), owner, 400, `\"TERM\" or \"KILL\"`)
	post("a kill with an unknown field", "/tiles/runtime/kill", strings.Replace(child, `"start"`, `"stat":1,"start"`, 1), owner, 400, "bad body")
	m := post("a kill in a sandbox without a leaf", "/tiles/runtime/kill", child, cookie("wsad"), 409, `"refusal":"no-leaf"`)
	if stop, _ := m["stop"].(map[string]any); stop == nil || int(stop["pid"].(float64)) != bobs {
		t.Errorf("the stop offered: %v", m)
	}
	post("a backend stop by a person with terminal level", "/tiles/runtime/backend", `{"tile":"apps/zsnode","action":"stop"}`, cookie("bob"), 403, "workspace admin's")
	post("a backend action that isn't one", "/tiles/runtime/backend", `{"tile":"apps/zsnode","action":"pause"}`, owner, 400, `\"restart\" or \"stop\"`)
	post("a tile without a backend", "/tiles/runtime/backend", `{"tile":"apps/zs","action":"stop"}`, owner, 400, "has no backend")
	post("a deployment it doesn't have", "/tiles/runtime/backend", `{"tile":"apps/zsnode","deployment":"dev","action":"stop"}`, owner, 404, "dev")
	post("a partition's restart", "/tiles/runtime/backend", `{"tile":"apps/zsnode","partition":"user:bob","action":"restart"}`, owner, 400, "starts again on its next request")
	post("a stop of a backend that doesn't run", "/tiles/runtime/backend", `{"tile":"apps/zsnode","action":"stop"}`, owner, 200, `"stopped":false`)
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

// The callers no credential of the gateway can be built for in a test
// boot: a tile holding xbin:admin, an admin's workspace agent, an admin
// viewing as a person — each refused by the handler itself.
func TestTileProcsRefusesComponentsAndDelegates(t *testing.T) {
	st := &State{}
	admin := &users.User{ID: "ada", Role: users.RoleAdmin}
	for name, p := range map[string]auth.Principal{
		"a tile holding xbin:admin":     {Component: "tiles/admin", Via: "instance"},
		"the admin tile's frame of ada": {Component: "tiles/admin", Via: "frame", UserID: "ada", User: admin, Gen: "s.x"},
		"ada's workspace agent":         {UserID: "ada", User: admin, Via: "delegate", Agent: "xbin/agent"},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/tiles/runtime/procs?tile=apps/x", nil)
		st.serveTileProcs(w, r.WithContext(auth.WithPrincipal(r.Context(), p)))
		if w.Code != 403 {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
		w = httptest.NewRecorder()
		r = httptest.NewRequest("POST", "/tiles/runtime/backend", strings.NewReader(`{"tile":"apps/x","action":"stop"}`))
		st.serveTileBackend(w, r.WithContext(auth.WithPrincipal(r.Context(), p)))
		if w.Code != 403 {
			t.Errorf("%s's backend stop: %d %s", name, w.Code, w.Body)
		}
	}
}
