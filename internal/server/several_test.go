package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/term"
	"github.com/xbin-dev/xbin/internal/users"
)

// severalWorld is a server with a real session manager over three tiles:
// carol has terminal level on apps/x, apps/y and apps/z, reads apps/r, and
// may not know apps/secret; alice is an admin.
type severalWorld struct {
	t     *testing.T
	h     http.Handler
	s     *Server
	m     *term.Manager
	rec   *recTokens
	carol string
	alice string
	ended chan string
}

func (w *severalWorld) levels(tiles map[string]string) {
	w.t.Helper()
	if _, err := w.s.Auth.Users.Upsert(users.User{ID: "carol", Role: users.RoleUser, TermAPI: true, Tiles: tiles}, ""); err != nil {
		w.t.Fatal(err)
	}
}

func carolsLevels() map[string]string {
	return map[string]string{"apps/x": users.LevelTerminal, "apps/y": users.LevelTerminal, "apps/z": users.LevelTerminal, "apps/r": users.LevelRead}
}

func newSeveralWorld(t *testing.T) *severalWorld {
	t.Helper()
	bx, fake := realAgentBins(t)
	t.Setenv(agent.FakeEnv, fake)
	h, s := impServer(t)
	w := &severalWorld{t: t, h: h, s: s, ended: make(chan string, 64)}
	if _, err := s.Auth.Users.Upsert(users.User{ID: "carol", Role: users.RoleUser, TermAPI: true, Tiles: carolsLevels()}, "pw-carol-1"); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	tiles := []string{"apps/x", "apps/y", "apps/z", "apps/r", "apps/secret"}
	for _, d := range tiles {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(d), "src"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(root, "apps", "x"), filepath.Join(root, "apps", "linked")); err != nil {
		t.Fatal(err)
	}
	m := term.NewManager(root, nil)
	m.BxPath = bx
	m.TileAt = func(rel string) (string, bool) {
		for _, tl := range append(tiles, "apps/linked") {
			if rel == tl || strings.HasPrefix(rel, tl+"/") {
				return tl, true
			}
		}
		return "", false
	}
	w.rec = &recTokens{a: s.Auth}
	m.Tokens = w.rec
	s.Term, s.Hub, w.m = m, events.NewHub(), m
	m.OnChange = func(op, homeKey, id, cwd string) {
		s.TermChanged(op, homeKey, id, cwd)
		if op == "close" {
			w.ended <- id
		}
	}
	m.OnEvent, m.OnStatus = s.SessionEvent, s.TermStatus
	w.carol, w.alice = s.Auth.NewSession("carol", ""), s.Auth.NewSession("alice", "")
	t.Cleanup(func() {
		live := m.List()
		for _, r := range live {
			m.Kill(r["id"].(string))
		}
		for deadline := time.Now().Add(20 * time.Second); len(m.List()) > 0; time.Sleep(5 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Errorf("sessions left: %v", m.List())
				return
			}
		}
	})
	return w
}

// asCaller is a credential as a request carries it: a cookie, a bearer, a
// page's token.
type asCaller struct{ cookie, bearer, page string }

func (w *severalWorld) call(c asCaller, method, path, body string) (int, map[string]any, string) {
	w.t.Helper()
	r := withCookie(method, "/api/xbin"+path, body, c.cookie)
	if c.bearer != "" {
		r.Header.Set("Authorization", "Bearer "+c.bearer)
	}
	if c.page != "" {
		r.Header.Set(auth.FrameTokenHeader, c.page)
	}
	rr := httptest.NewRecorder()
	w.h.ServeHTTP(rr, r)
	var out map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &out)
	return rr.Code, out, strings.TrimSpace(rr.Body.String())
}

func (w *severalWorld) rows(c asCaller, path string) []map[string]any {
	w.t.Helper()
	code, _, body := w.call(c, "GET", path, "")
	var out []map[string]any
	if code != 200 || json.Unmarshal([]byte(body), &out) != nil {
		w.t.Fatalf("GET %s: %d %s", path, code, body)
	}
	return out
}

func ids(rows []map[string]any) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r["id"].(string))
	}
	return out
}

// open starts carol's agent session on tiles (cwd the first) and answers its
// id and its tokens, the first tile's first, the others in their order.
func (w *severalWorld) open(tiles ...string) (string, []string) {
	w.t.Helper()
	w.rec.mu.Lock()
	had := len(w.rec.minted)
	w.rec.mu.Unlock()
	b, _ := json.Marshal(map[string]any{"cwd": tiles[0], "kind": "agent", "provider": "fake", "mode": "ask", "tiles": tiles})
	code, out, body := w.call(asCaller{cookie: w.carol}, "POST", "/term/sessions", string(b))
	if code != 200 {
		w.t.Fatalf("open on %v: %d %s", tiles, code, body)
	}
	w.rec.mu.Lock()
	defer w.rec.mu.Unlock()
	return out["id"].(string), slices.Clone(w.rec.minted[had:])
}

// shell opens carol's shell on tiles and answers its id and tokens.
func (w *severalWorld) shell(tiles ...string) (string, []string) {
	w.t.Helper()
	w.rec.mu.Lock()
	had := len(w.rec.minted)
	w.rec.mu.Unlock()
	was := map[string]bool{}
	for _, r := range w.m.List() {
		was[r["id"].(string)] = true
	}
	_, why := w.dial(w.carol, tiles[0], tiles[1:]...) // (no socket here: the upgrade is refused, the session stays with no client)
	for _, r := range w.m.List() {
		if id := r["id"].(string); !was[id] {
			w.rec.mu.Lock()
			defer w.rec.mu.Unlock()
			return id, slices.Clone(w.rec.minted[had:])
		}
	}
	w.t.Fatalf("no shell on %v: %s", tiles, why)
	return "", nil
}

func (w *severalWorld) dial(cookie, cwd string, tiles ...string) (int, string) {
	w.t.Helper()
	q := "/ws/term?cwd=" + cwd
	for _, t := range tiles {
		q += "&tiles=" + t
	}
	return w.ws(cookie, q)
}

func (w *severalWorld) ws(cookie, path string) (int, string) {
	w.t.Helper()
	r := withCookie("GET", path, "", cookie)
	p, ok := w.s.Auth.FromRequest(r)
	if !ok {
		w.t.Fatal("the session didn't authenticate")
	}
	rr := httptest.NewRecorder()
	w.m.ServeWS(rr, r.WithContext(auth.WithPrincipal(r.Context(), p)))
	return rr.Code, strings.TrimSpace(rr.Body.String())
}

// Every refusal of a session on several tiles names its tile and opens
// nothing: for the first tile and for another, an agent session and a
// terminal alike — and a tile that isn't there reads as one the person may
// not know of.
func TestSeveralTilesRefusedByName(t *testing.T) {
	w := newSeveralWorld(t)
	const unknown = "there is no such tile, or your account doesn't have terminal access to it"
	const noLevel = "your account doesn't have terminal access to this tile"
	for _, c := range []struct {
		name  string
		cwd   string
		tiles []string
		about string
		says  string
	}{
		{"no level on the first", "apps/r", []string{"apps/r", "apps/x"}, "apps/r", noLevel},
		{"no level on another", "apps/x", []string{"apps/x", "apps/r"}, "apps/r", noLevel},
		{"no level on the last of three", "apps/x", []string{"apps/y", "apps/r"}, "apps/r", noLevel},
		{"one that isn't there", "apps/x", []string{"apps/x", "apps/nope"}, "apps/nope", unknown},
		{"one that isn't theirs to know", "apps/x", []string{"apps/x", "apps/secret"}, "apps/secret", unknown},
		{"xbind's own trees", "apps/x", []string{"apps/x", "data"}, "data", "xbind's own directories"},
		{"a path that leaves the workspace", "apps/x", []string{"apps/x", "../etc"}, "../etc", unknown},
		{"a pattern", "apps/x", []string{"apps/x", "apps/*"}, "apps/*", unknown},
		{"a sealed component", "apps/x", []string{"apps/x", "xbin/wsagent"}, "", "system component"},
	} {
		b, _ := json.Marshal(map[string]any{"cwd": c.cwd, "kind": "agent", "provider": "fake", "tiles": c.tiles})
		code, out, body := w.call(asCaller{cookie: w.carol}, "POST", "/term/sessions", string(b))
		if code < 400 || code >= 500 || !strings.Contains(body, c.says) {
			t.Errorf("%s: an agent session: %d %s", c.name, code, body)
		}
		if c.about != "" && (code != 403 || out["tile"] != c.about || !strings.HasPrefix(out["error"].(string), c.about+": ")) {
			t.Errorf("%s: the refusal doesn't name %s: %d %s", c.name, c.about, code, body)
		}
		if c.cwd == "apps/x" { // (a terminal's own tile is refused in words, as ever)
			code, body := w.dial(w.carol, c.cwd, c.tiles...)
			var out map[string]any
			_ = json.Unmarshal([]byte(body), &out)
			if code != 403 || !strings.Contains(body, c.says) || c.about != "" && out["tile"] != c.about {
				t.Errorf("%s: a terminal: %d %s", c.name, code, body)
			}
		}
	}
	// a link where the tile's directory was
	w.levels(map[string]string{"apps/x": users.LevelTerminal, "apps/linked": users.LevelTerminal})
	if code, out, body := w.call(asCaller{cookie: w.carol}, "POST", "/term/sessions", `{"cwd":"apps/x","kind":"agent","provider":"fake","tiles":["apps/linked"]}`); code != 403 || out["tile"] != "apps/linked" || !strings.Contains(body, "without a link") {
		t.Errorf("a linked tile: %d %s", code, body)
	}
	many := []string{}
	for i := range 51 {
		many = append(many, "apps/n"+string(rune('a'+i%26))+string(rune('a'+i/26)))
	}
	b, _ := json.Marshal(map[string]any{"cwd": "apps/x", "kind": "agent", "provider": "fake", "tiles": append(many, many...)})
	if code, _, body := w.call(asCaller{cookie: w.alice}, "POST", "/term/sessions", string(b)); code != 403 {
		t.Errorf("a hundred names: %d %s", code, body)
	}
	if n := len(w.m.List()); n != 0 {
		t.Errorf("%d sessions opened: %v", n, w.m.List())
	}
	if n := len(w.rec.minted); n != 0 {
		t.Errorf("%d tokens were minted for sessions that didn't open", n)
	}
	// tiles that say the one tile again are an ordinary session
	w.levels(carolsLevels())
	if code, out, body := w.call(asCaller{cookie: w.carol}, "POST", "/term/sessions", `{"cwd":"apps/x","kind":"agent","provider":"fake","tiles":["apps/x","apps/x/"]}`); code != 200 || out["tiles"] != nil {
		t.Errorf("the one tile named twice: %d %s", code, body)
	}
}

// sessionRoutes is every route of one agent session that shows, drives or
// changes it, with a body it would take from its person.
func sessionRoutes(id string) [][3]string {
	p := "/term/sessions/" + id
	return [][3]string{
		{"GET", p, ""}, {"GET", p + "/events", ""}, {"GET", p + "/events?limit=5", ""}, {"GET", p + "/log", ""}, {"GET", p + "/image?ref=1.0", ""},
		{"GET", p + "/diff?turn=1", ""}, {"GET", p + "/trace/caps", ""},
		{"POST", p + "/prompt", `{"text":"hi"}`}, {"POST", p + "/queue", `{"text":"hi"}`}, {"DELETE", p + "/queue", ""}, {"POST", p + "/cancel", ""},
		{"POST", p + "/permissions/p1", `{"decision":"allow_once"}`}, {"POST", p + "/elicitations/e1", `{"action":"decline"}`},
		{"POST", p + "/options", `{"id":"model","value":"m"}`}, {"POST", p + "/restart", `{}`}, {"PATCH", p, `{"name":"mine"}`},
	}
}

// A session on several tiles is its person's alone: no admin, nobody
// viewing as them, no other session's token — a shell's on its first tile
// or on another, an agent's —, no page and no backend of any of its tiles
// sees or drives it; its own tokens read it as an ordinary agent's do, and
// drive nothing. Any admin sees that it runs, and may end it.
func TestSeveralTilesArePersonsAlone(t *testing.T) {
	w := newSeveralWorld(t)
	id, own := w.open("apps/x", "apps/y", "apps/z")
	if len(own) != 3 {
		t.Fatalf("%d tokens for three tiles", len(own))
	}
	_, shellX := w.shell("apps/x")
	_, shellY := w.shell("apps/y")
	_, agentX := w.open("apps/x")
	_, both := w.shell("apps/x", "apps/y", "apps/z") // another session of hers on the same tiles
	carol := asCaller{cookie: w.carol}

	view := func() asCaller {
		admin, _ := w.s.Auth.FromRequest(withCookie("GET", "/", "", w.alice))
		tk, err := w.s.Auth.NewImpersonationTicket(admin, "carol")
		if err != nil {
			t.Fatal(err)
		}
		rr := httptest.NewRecorder()
		w.h.ServeHTTP(rr, withCookie("GET", "/login?impersonate="+tk, "", w.alice))
		return asCaller{cookie: sessionCookie(t, rr)}
	}()
	pc, _ := w.s.Auth.FromRequest(withCookie("GET", "/", "", w.carol))
	w.s.Auth.RegisterInstance("instance-x", "apps/x")
	w.s.Auth.RegisterInstance("instance-y", "apps/y")
	strangers := map[string]asCaller{
		"an admin":                       {cookie: w.alice},
		"the root token":                 {bearer: w.s.Auth.OwnerTokenValue()},
		"an admin viewing as her":        view,
		"her shell on the first tile":    {bearer: shellX[0]},
		"her shell on another tile":      {bearer: shellY[0]},
		"her agent on the first tile":    {bearer: agentX[0]},
		"her other shell on all of them": {bearer: both[0]},
		"that shell's token of another":  {bearer: both[1]},
		"the first tile's page":          {page: w.s.Auth.MintFrameTokenFor(pc, "apps/x", time.Hour)},
		"another tile's page":            {page: w.s.Auth.MintFrameTokenFor(pc, "apps/y", time.Hour)},
		"the first tile's backend":       {bearer: "instance-x"},
		"another tile's backend":         {bearer: "instance-y"},
		"the page its own token minted":  {page: mintFrameWith(t, w, own[1], "apps/y")},
	}
	for who, c := range strangers {
		for _, rt := range sessionRoutes(id) {
			code, _, body := w.call(c, rt[0], rt[1], rt[2])
			if code != 403 && !(code == 404 && strings.Contains(rt[1], "/trace/")) {
				t.Errorf("%s: %s %s: %d %s", who, rt[0], rt[1], code, body)
			}
			if strings.Contains(body, "apps/z") { // a tile none of them is on
				t.Errorf("%s: %s %s names a tile of its: %s", who, rt[0], rt[1], body)
			}
		}
	}
	// its own tokens: what an ordinary agent session's does with itself
	for i, tok := range own {
		c := asCaller{bearer: tok}
		for _, rt := range sessionRoutes(id) {
			code, _, body := w.call(c, rt[0], rt[1], rt[2])
			reads := rt[0] == "GET" && !strings.Contains(rt[1], "/diff") || strings.HasSuffix(rt[1], "/cancel") || rt[0] == "PATCH"
			if reads == (code == 403) {
				t.Errorf("its own token %d: %s %s: %d %s", i, rt[0], rt[1], code, body)
			}
		}
		if code, _, body := w.call(c, "POST", "/term/sessions", `{"cwd":"apps/x","kind":"agent","provider":"fake","mode":"auto-approve"}`); code != 403 {
			t.Errorf("its own token %d opened a session: %d %s", i, code, body)
		}
	}
	// what lists it
	if !slices.Contains(ids(w.rows(carol, "/term/sessions")), id) {
		t.Error("her own listing hasn't it")
	}
	for who, c := range strangers {
		if strings.Contains(who, "page") || strings.Contains(who, "backend") || who == "an admin viewing as her" {
			continue
		}
		if slices.Contains(ids(w.rows(c, "/term/sessions?several=1")), id) {
			t.Errorf("%s lists it", who)
		}
	}
	w.m.Rename(id, "my secret plan")
	for who, path := range map[string]string{"an admin": "/term/sessions?user=carol", "an admin viewing as her": "/term/sessions"} {
		var row map[string]any
		for _, r := range w.rows(strangers[who], path) {
			if r["id"] == id {
				row = r
			}
		}
		if row == nil || row["name"] != "" || len(row["tiles"].([]any)) != 3 {
			t.Errorf("%s: that it runs and on what, without its name: %v", who, row)
		}
	}
	// an attach to a terminal on several: the same rule
	sh, _ := w.shell("apps/x", "apps/y")
	if code, body := w.ws(w.alice, "/ws/term?session="+sh); code != 403 {
		t.Errorf("an admin attaches to her terminal: %d %s", code, body)
	}
	// her level on one of them: hers no more, first tile or another
	for _, lost := range []string{"apps/x", "apps/z"} {
		lv := carolsLevels()
		lv[lost] = users.LevelRead
		w.levels(lv)
		for _, rt := range sessionRoutes(id) {
			if code, _, body := w.call(carol, rt[0], rt[1], rt[2]); code != 403 && !(code == 404 && strings.Contains(rt[1], "/trace/")) {
				t.Errorf("she without terminal level on %s: %s %s: %d %s", lost, rt[0], rt[1], code, body)
			}
		}
		if code, _, body := w.call(carol, "GET", "/term/sessions/"+id+"/signin/device", ""); code != 403 {
			t.Errorf("she without terminal level on %s signs its agent in: %d %s", lost, code, body)
		}
		if slices.Contains(ids(w.rows(carol, "/term/sessions")), id) {
			t.Errorf("listed without terminal level on %s", lost)
		}
		if code, _, _ := w.call(asCaller{bearer: own[0]}, "GET", "/term/sessions/"+id, ""); code != 403 {
			t.Errorf("its own token reads it without her level on %s: %d", lost, code)
		}
	}
	w.levels(carolsLevels())
	if code, _, body := w.call(carol, "GET", "/term/sessions/"+id, ""); code != 200 {
		t.Errorf("hers again: %d %s", code, body)
	}
	// signing its coding agent in: hers, signed in as herself
	for who, c := range strangers {
		for _, m := range []string{"POST", "GET", "DELETE"} {
			if code, _, body := w.call(c, m, "/term/sessions/"+id+"/signin/device", ""); code != 403 {
				t.Errorf("%s: %s its sign-in: %d %s", who, m, code, body)
			}
		}
	}
	// ending it: no tile's credential, but any admin
	for who, c := range strangers {
		if who == "an admin" || who == "the root token" {
			continue
		}
		if code, _, body := w.call(c, "DELETE", "/term/sessions/"+id, ""); code != 403 {
			t.Errorf("%s ends it: %d %s", who, code, body)
		}
	}
	if code, _, body := w.call(strangers["an admin"], "DELETE", "/term/sessions/"+id, ""); code != 204 {
		t.Errorf("an admin ends it: %d %s", code, body)
	}
}

// mintFrameWith is the page token a session's own token mints for its tile.
func mintFrameWith(t *testing.T, w *severalWorld, tok, tile string) string {
	t.Helper()
	p, ok := w.s.Auth.TerminalPrincipal(tok)
	if !ok {
		t.Fatal("the session's token authenticates no one")
	}
	return w.s.Auth.MintFrameTokenFor(p, tile, time.Hour)
}

// The events of a session on several tiles go to its person and its own
// tokens; a shell's token on its first tile, which gets every ordinary
// session's there, gets none of them — nor does an admin.
func TestSeveralTilesEventsAreTheirsAlone(t *testing.T) {
	w := newSeveralWorld(t)
	_, shellX := w.shell("apps/x")
	follow := func(p auth.Principal) func() []events.Event {
		ch, stop := w.s.Hub.Subscribe(w.s.eventFilter(p))
		t.Cleanup(stop)
		return func() []events.Event {
			var out []events.Event
			for {
				select {
				case e := <-ch:
					out = append(out, e)
				default:
					return out
				}
			}
		}
	}
	of := func(c asCaller) auth.Principal {
		r := withCookie("GET", "/", "", c.cookie)
		if c.bearer != "" {
			r.Header.Set("Authorization", "Bearer "+c.bearer)
		}
		p, ok := w.s.Auth.FromRequest(r)
		if !ok {
			t.Fatal("no such caller")
		}
		return p
	}
	hers, shell, admin := follow(of(asCaller{cookie: w.carol})), follow(of(asCaller{bearer: shellX[0]})), follow(of(asCaller{cookie: w.alice}))
	id, own := w.open("apps/x", "apps/y")
	self := follow(of(asCaller{bearer: own[1]}))
	if code, _, body := w.call(asCaller{cookie: w.carol}, "POST", "/term/sessions/"+id+"/prompt", `{"text":"say hello"}`); code != 200 {
		t.Fatalf("prompt: %d %s", code, body)
	}
	waitTurn(t, w, id)
	w.m.Kill(id)
	for got := ""; got != id; {
		select {
		case got = <-w.ended:
		case <-time.After(15 * time.Second):
			t.Fatal("it didn't end")
		}
	}
	kinds := map[string]int{}
	for _, e := range hers() {
		kinds[e.Type]++
		b, _ := json.Marshal(e)
		if !strings.Contains(string(b), `"tiles":["apps/x","apps/y"]`) || e.Component != "apps/x" {
			t.Errorf("an event of it says other tiles: %s", b)
		}
	}
	if kinds["session"] == 0 || kinds["term"] < 2 {
		t.Errorf("her own events: %v", kinds)
	}
	if n := len(self()); n == 0 {
		t.Error("its own token follows nothing of it")
	}
	if got := shell(); len(got) != 0 {
		t.Errorf("her shell on the first tile got %d of its events: %+v", len(got), got[0])
	}
	if got := admin(); len(got) != 0 {
		t.Errorf("an admin got %d of its events: %+v", len(got), got[0])
	}
}

func waitTurn(t *testing.T, w *severalWorld, id string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	for {
		next, _, err := w.m.AgentWait(id)
		if err != nil {
			t.Fatal(err)
		}
		evs, _, _, _ := w.m.AgentEvents(id, 0)
		if slices.ContainsFunc(evs, func(e agent.Event) bool { return e.Type == agent.EvTurnEnd }) {
			return
		}
		select {
		case <-next:
		case <-ctx.Done():
			t.Fatalf("no turn ended in %s: %d events", id, len(evs))
		}
	}
}

// What a session's token opens: tiles of its own session's, by what its
// person may do there now; never one its session hasn't, and an agent's
// opens nothing. What it opened, it drives.
func TestSeveralTilesOpenedWithASessionsToken(t *testing.T) {
	w := newSeveralWorld(t)
	_, toks := w.shell("apps/x", "apps/y")
	open := func(tok, body string) (int, map[string]any, string) {
		return w.call(asCaller{bearer: tok}, "POST", "/term/sessions", body)
	}
	for i, tok := range toks {
		for _, cwd := range []string{"apps/x", "apps/y"} {
			code, out, body := open(tok, `{"cwd":"`+cwd+`","kind":"agent","provider":"fake","mode":"ask","tiles":["apps/x","apps/y"]}`)
			if code != 200 || len(out["tiles"].([]any)) != 2 {
				t.Fatalf("token %d opens both from %s: %d %s", i, cwd, code, body)
			}
			id := out["id"].(string)
			for _, by := range toks { // `bx agent run` prompts and follows what it opened, with whichever token
				if code, _, body := w.call(asCaller{bearer: by}, "GET", "/term/sessions/"+id, ""); code != 200 {
					t.Errorf("the shell that opened it reads it: %d %s", code, body)
				}
			}
			if code, _, body := w.call(asCaller{bearer: toks[1-i]}, "POST", "/term/sessions/"+id+"/cancel", ""); code != 200 {
				t.Errorf("the shell that opened it drives it: %d %s", code, body)
			}
			if code, _, body := w.call(asCaller{bearer: toks[i]}, "DELETE", "/term/sessions/"+id, ""); code != 204 {
				t.Errorf("the shell that opened it ends it: %d %s", code, body)
			}
		}
		if code, out, body := open(tok, `{"cwd":"apps/x","kind":"agent","provider":"fake","tiles":["apps/x","apps/z"]}`); code != 403 || out["tile"] != "apps/z" {
			t.Errorf("token %d opens a tile its session hasn't: %d %s", i, code, body)
		}
		if code, _, body := open(tok, `{"cwd":"apps/z","kind":"agent","provider":"fake"}`); code != 403 {
			t.Errorf("token %d opens on a tile its session hasn't: %d %s", i, code, body)
		}
	}
	_, one := w.shell("apps/x")
	if code, out, body := open(one[0], `{"cwd":"apps/x","kind":"agent","provider":"fake","tiles":["apps/x","apps/y"]}`); code != 403 || out["tile"] != "apps/y" {
		t.Errorf("an ordinary shell's token opens two tiles: %d %s", code, body)
	}
	lv := carolsLevels()
	lv["apps/y"] = users.LevelRead
	w.levels(lv)
	if code, out, body := open(toks[0], `{"cwd":"apps/x","kind":"agent","provider":"fake","tiles":["apps/x","apps/y"]}`); code != 403 || out["tile"] != "apps/y" {
		t.Errorf("without her level there any more: %d %s", code, body)
	}
}

// A start on several tiles that names no coding agent takes one every tile
// allows, and what may run says which tile keeps one out.
func TestSeveralTilesProviders(t *testing.T) {
	w := newSeveralWorld(t)
	w.m.AgentGate = func(_ auth.Principal, tile, harness string) error {
		if tile == "apps/y" && harness != "fake" {
			return errors.New("Acme allows the fake agent only")
		}
		return nil
	}
	carol := asCaller{cookie: w.carol}
	for _, r := range w.rows(carol, "/agent/providers?cwd=apps/x&all=1&tiles=apps/x&tiles=apps/y&tiles=apps/secret") {
		why, _ := r["unavailable"].(string)
		switch {
		case r["id"] == "fake" && (why != "" || r["default"] != true):
			t.Errorf("the one every tile allows: %v", r)
		case r["id"] == "claude" && why != "apps/y: Acme allows the fake agent only":
			t.Errorf("one that apps/y keeps out: %q", why)
		}
	}
	code, out, body := w.call(carol, "POST", "/term/sessions", `{"cwd":"apps/x","kind":"agent","tiles":["apps/x","apps/y"]}`)
	if code != 200 || out["provider"] != "fake" {
		t.Errorf("a start that names none: %d %s", code, body)
	}
}
