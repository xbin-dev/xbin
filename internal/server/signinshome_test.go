package server

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/signins"
	"github.com/xbin-dev/xbin/internal/term"
)

// homeView is GET/PUT /agent/signins/home's answer.
type homeView struct {
	Home struct {
		Mode    string
		Ask     bool
		Choice  string
		Trusted bool
		Trust   *struct {
			Basis   string
			Tile    string
			Owner   string
			Editors []string
			Allowed bool
		}
		Fresh *struct{ ID string }
	}
	Ended int
	Trust *struct{ ID string }
}

// covers D255 — which home on a tile, over the API: asked (GET …/home: ask,
// the question), answered by the person's own session alone (PUT …/home:
// fresh, or trust with its basis and what was shown), remembered,
// withdrawn by "fresh" and by "stop trusting"; refused to a tile's frame, a
// terminal's token, the person's agent, view-as and a backend; a start
// that asks with no answer is 409 {needsHome} and starts nothing.
func TestHomeChoiceRoutes(t *testing.T) {
	h, s, _ := signinsServer(t)
	alice := s.Auth.NewSession("alice", "")
	owner, others := "user:bob", []string{"carol"}
	s.Term.Signins, s.Term.SigninDev = s.Signins, true
	s.Term.SigninSource = testSource(&owner, &others)
	s.Term.Isolate = true // the rule judges (nothing here starts a sandbox)
	if err := os.MkdirAll(filepath.Join(s.Term.Root, "apps", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	do := func(sid, method, path, body string) (int, string) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, withCookie(method, "/api/xbin/agent/signins"+path, body, sid))
		return w.Code, strings.TrimSpace(w.Body.String())
	}
	read := func(code int, body string, want int) homeView {
		t.Helper()
		var v homeView
		if code != want || json.Unmarshal([]byte(body), &v) != nil {
			t.Fatalf("%d %s, want %d", code, body, want)
		}
		return v
	}
	get := func() homeView { t.Helper(); c, b := do(alice, "GET", "/home?tile=apps/x", ""); return read(c, b, 200) }
	put := func(body string, want int) homeView {
		t.Helper()
		c, b := do(alice, "PUT", "/home", body)
		return read(c, b, want)
	}

	// no answer yet: ask, and the question — whose tile, who can change it, its basis
	v := get()
	if v.Home.Mode != term.HomeFresh || !v.Home.Ask || v.Home.Choice != "" || v.Home.Trust == nil || v.Home.Trust.Owner != "bob" ||
		len(v.Home.Trust.Editors) != 1 || !strings.HasPrefix(v.Home.Trust.Basis, "tb2_") || v.Home.Fresh != nil {
		t.Fatalf("no answer yet: %+v (trust %+v)", v.Home, v.Home.Trust)
	}
	basis := v.Home.Trust.Basis

	// only her own session answers it — never a terminal's token, her agent,
	// the tile's frame or backend, an admin viewing as her
	for name, cred := range map[string]string{
		"a tile terminal's token":      s.Auth.MintTerminal("apps/x", "alice"),
		"a workspace terminal's token": s.Auth.MintTerminal("", "alice"),
	} {
		for _, try := range [][3]string{{"GET", "/home?tile=apps/x", ""}, {"PUT", "/home", `{"tile":"apps/x","choice":"fresh"}`},
			{"PUT", "/home", `{"tile":"apps/x","choice":"trust","basis":"` + basis + `","shown":"signin+home"}`}} {
			r := httptest.NewRequest(try[0], "/api/xbin/agent/signins"+try[1], strings.NewReader(try[2]))
			r.Header.Set("Authorization", "Bearer "+cred)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != 403 {
				t.Errorf("%s, %s %s: %d %s", name, try[0], try[1], w.Code, w.Body.String())
			}
		}
	}
	for name, p := range map[string]auth.Principal{
		"the tile's frame":        {Component: "apps/x", Via: "frame", UserID: "alice"},
		"her workspace agent":     {UserID: "alice", Via: "delegate", Agent: "xbin/wsagent"},
		"an admin viewing as her": {UserID: "alice", Impersonator: "bob"},
		"the tile's backend":      {Component: "apps/x", Via: "instance"},
	} {
		for _, try := range [][3]string{{"GET", "/api/xbin/agent/signins/home?tile=apps/x", ""}, {"PUT", "/api/xbin/agent/signins/home", `{"tile":"apps/x","choice":"fresh"}`},
			{"PUT", "/api/xbin/agent/signins/home", `{"tile":"apps/x","choice":"trust","basis":"` + basis + `","shown":"signin+home"}`}} {
			r := httptest.NewRequest(try[0], try[1], strings.NewReader(try[2]))
			r = r.WithContext(auth.WithPrincipal(r.Context(), p))
			w := httptest.NewRecorder()
			if try[0] == "GET" {
				s.apiSigninsHomeGet(w, r)
			} else {
				s.apiSigninsHomePut(w, r)
			}
			if w.Code != 403 {
				t.Errorf("%s, %s: %d %s", name, try[0], w.Code, w.Body.String())
			}
		}
	}
	if v := get(); v.Home.Choice != "" || len(s.Signins.Trusted("alice")) != 0 {
		t.Fatalf("something that isn't her own session answered: %+v %+v", v.Home, s.Signins.Trusted("alice"))
	}
	for body, want := range map[string]int{`{}`: 400, `{"tile":"apps/x"}`: 400, `{"tile":"apps/x","choice":"copy"}`: 400, `{"tile":"","choice":"fresh"}`: 400,
		`{"tile":"apps/none","choice":"fresh"}`: 404, `{"tile":"apps/x","choice":"trust","shown":"signin+home"}`: 400} {
		if c, b := do(alice, "PUT", "/home", body); c != want {
			t.Errorf("PUT /home %s: %d %s, want %d", body, c, b, want)
		}
	}

	// a start that says it asks, with no answer: 409, the question, nothing started
	s.Term.BxPath = filepath.Join(t.TempDir(), "bx")
	start := func(body string) (int, string) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, withCookie("POST", "/api/xbin/term/sessions", body, alice))
		return w.Code, strings.TrimSpace(w.Body.String())
	}
	c, b := start(`{"cwd":"apps/x","kind":"agent","provider":"claude","home":"ask"}`)
	var needs struct {
		NeedsHome *struct{ Basis, Tile string }
		Docs      string
	}
	if c != 409 || json.Unmarshal([]byte(b), &needs) != nil || needs.NeedsHome == nil || needs.NeedsHome.Basis != basis || needs.Docs != term.HomeDocs {
		t.Fatalf("a start that asks, no answer: %d %s", c, b)
	}
	if rows := s.Term.List(); len(rows) != 0 {
		t.Fatalf("a refused start left sessions: %+v", rows)
	}
	if _, err := os.Stat(filepath.Join(s.Term.Root, "data", "home-copies")); !os.IsNotExist(err) {
		t.Fatalf("a refused start made a home: %v", err)
	}
	// without the word: past the question (it fails later here: no sandbox)
	if c, b := start(`{"cwd":"apps/x","kind":"agent","provider":"claude"}`); c == 409 && strings.Contains(b, "needsHome") {
		t.Fatalf("a start that doesn't ask was asked: %d %s", c, b)
	}

	// "a fresh home here": remembered
	v = put(`{"tile":"apps/x","choice":"fresh"}`, 200)
	if v.Home.Mode != term.HomeFresh || v.Home.Ask || v.Home.Choice != term.HomeChoseFresh || v.Ended != 0 {
		t.Fatalf("fresh: %+v", v)
	}
	if c, b := start(`{"cwd":"apps/x","kind":"agent","provider":"claude","home":"ask"}`); c == 409 && strings.Contains(b, "needsHome") {
		t.Fatalf("answered, the start is still asked: %d %s", c, b)
	}

	// trust: the question's own rules — what was shown, the basis
	if c, b := do(alice, "PUT", "/home", `{"tile":"apps/x","choice":"trust","basis":"`+basis+`"}`); c != 409 || !strings.Contains(b, `"reload":true`) {
		t.Fatalf("trust without what was shown: %d %s", c, b)
	}
	others = []string{"carol", "mallory"}
	if c, b := do(alice, "PUT", "/home", `{"tile":"apps/x","choice":"trust","basis":"`+basis+`","shown":"signin+home"}`); c != 409 || !strings.Contains(b, `"changed":true`) {
		t.Fatalf("trust for a tile that changed since: %d %s", c, b)
	}
	basis = get().Home.Trust.Basis
	v = put(`{"tile":"apps/x","choice":"trust","basis":"`+basis+`","shown":"signin+home"}`, 200)
	if v.Home.Mode != term.HomeOwn || !v.Home.Trusted || v.Home.Choice != term.HomeChoseTrust || v.Trust == nil || v.Trust.ID == "" {
		t.Fatalf("trust: %+v", v)
	}
	tr := s.Signins.Trusted("alice")
	if len(tr) != 1 || tr[0].Via != "sheet" {
		t.Fatalf("her trust: %+v", tr)
	}
	// trusting forgot "fresh": should the trust go void, she is asked again
	others = []string{"carol", "mallory", "zed"}
	if v := get(); v.Home.Mode != term.HomeFresh || !v.Home.Ask || v.Home.Choice != "" {
		t.Fatalf("a void trust: %+v", v.Home)
	}
	others = []string{"carol", "mallory"}
	basis = get().Home.Trust.Basis
	put(`{"tile":"apps/x","choice":"trust","basis":"`+basis+`","shown":"signin+home"}`, 200)

	// back to "fresh": the trust is withdrawn
	v = put(`{"tile":"apps/x","choice":"fresh"}`, 200)
	if v.Home.Mode != term.HomeFresh || v.Home.Choice != term.HomeChoseFresh || v.Home.Trusted || len(s.Signins.Trusted("alice")) != 0 {
		t.Fatalf("fresh again: %+v, trusted %+v", v.Home, s.Signins.Trusted("alice"))
	}
	// "stop trusting" from the list remembers fresh too
	put(`{"tile":"apps/x","choice":"trust","basis":"`+basis+`","shown":"signin+home"}`, 200)
	tr = s.Signins.Trusted("alice")
	if c, b := do(alice, "DELETE", "/trust/"+tr[0].ID, ""); c != 200 {
		t.Fatalf("untrust: %d %s", c, b)
	}
	if v := get(); v.Home.Mode != term.HomeFresh || v.Home.Ask || v.Home.Choice != term.HomeChoseFresh {
		t.Fatalf("after stop trusting: %+v", v.Home)
	}

	// her own tile: nothing to choose
	owner, others = "user:alice", nil
	if c, b := do(alice, "PUT", "/home", `{"tile":"apps/x","choice":"fresh"}`); c != 409 || !strings.Contains(b, "yours alone") {
		t.Fatalf("fresh on her own tile: %d %s", c, b)
	}
	if v := get(); v.Home.Mode != term.HomeOwn || v.Home.Ask || v.Home.Trusted {
		t.Fatalf("her own tile: %+v", v.Home)
	}

	// THE ROOT TOKEN answers for itself, under the key of its home
	owner = "user:bob"
	root := s.Auth.OwnerTokenValue()
	rootDo := func(method, path, body string) (int, string) {
		r := httptest.NewRequest(method, "/api/xbin/agent/signins"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+root)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, strings.TrimSpace(w.Body.String())
	}
	if c, b := rootDo("PUT", "/home", `{"tile":"apps/x","choice":"fresh"}`); c != 200 {
		t.Fatalf("the root token's answer: %d %s", c, b)
	}
	src, _ := s.Term.SigninSource(signins.RootTokenUser, "apps/x")
	if dir := filepath.Join(s.Term.Root, "data", "home-copies", "owner"); !strings.Contains(metasUnder(t, dir), "chosen") || src.ID == "" {
		t.Fatalf("the root token's answer is not kept under its home's key")
	}
}

// metasUnder reads every meta.json under dir, joined.
func metasUnder(t *testing.T, dir string) string {
	t.Helper()
	var out strings.Builder
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.Name() == "meta.json" {
			b, _ := os.ReadFile(p)
			out.Write(b)
		}
		return nil
	})
	return out.String()
}
