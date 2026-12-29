package server

// covers D441 — a person's workspace agent and sessions on several tiles:
// every rule it is held to on one tile is asked of each of them, when a start
// is filed, when its person allows it and when it opens; one approval, of
// which a tile may be unticked; and what it may know of such a session it
// may only know while it may know every tile of it.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/sesslimits"
	"github.com/xbin-dev/xbin/internal/signins"
	"github.com/xbin-dev/xbin/internal/term"
	"github.com/xbin-dev/xbin/internal/users"
	xbin "github.com/xbin-dev/xbin/sdk"
)

const severalStart = "/api/xbin/term/sessions"

// setWorld is realDelegateWorld over more tiles: bob, no admin, has terminal
// level on apps/x, apps/a, apps/b and apps/mail, reads apps/r, and may not
// know apps/secret. rules holds what an org lets run where.
type setWorld struct {
	*dWorld
	agent, person cred
	rules         *tilePolicy
}

// tilePolicy is dPolicy with a coding-agent list a tile.
type tilePolicy struct {
	*dPolicy
	keepsOut map[string]string // tile → the coding agent its org keeps out
}

func (p *tilePolicy) SessionAllows(s delegation.Subject, provider string) error {
	p.mu.Lock()
	no := p.keepsOut[s.Tile] == provider
	p.mu.Unlock()
	if no {
		return errors.New("its org's rules don't allow " + provider)
	}
	return p.dPolicy.SessionAllows(s, provider)
}

func (w *setWorld) levels(tiles map[string]string) {
	w.t.Helper()
	if _, err := w.s.Auth.Users.Upsert(users.User{ID: "bob", Role: users.RoleUser, TermAPI: true, Tiles: tiles}, ""); err != nil {
		w.t.Fatal(err)
	}
}

func bobsLevels() map[string]string {
	return map[string]string{"apps/x": users.LevelTerminal, "apps/a": users.LevelTerminal, "apps/b": users.LevelTerminal, "apps/mail": users.LevelTerminal, "apps/r": users.LevelRead}
}

func newSetWorld(t *testing.T, fakeArgs ...string) *setWorld {
	t.Helper()
	w := realDelegateWorld(t, append([]string{"--auto-mode"}, fakeArgs...)...)
	sw := &setWorld{dWorld: w, agent: delegateCred("d-bob"), person: w.cookie("bob")}
	root := t.TempDir()
	tiles := []string{"apps/x", "apps/a", "apps/b", "apps/mail", "apps/r", "apps/secret"}
	for _, tile := range tiles {
		for _, r := range []string{root, w.s.Term.Root} {
			dir := filepath.Join(r, filepath.FromSlash(tile))
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "xbin.json"), []byte(`{}`), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	reg, err := registry.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	w.s.Reg = reg
	w.s.Term.TileAt = func(rel string) (string, bool) {
		for _, tl := range tiles {
			if rel == tl || strings.HasPrefix(rel, tl+"/") {
				return tl, true
			}
		}
		return "", false
	}
	w.s.AgentWorld = fakeWorld{} // (apps/mail is Finance's: private models only)
	sw.rules = &tilePolicy{dPolicy: w.policy, keepsOut: map[string]string{}}
	w.s.AgentPolicy, w.s.Term.AgentPolicy = sw.rules, sw.rules
	sw.levels(bobsLevels())
	t.Cleanup(func() {
		for _, si := range w.s.Term.ListFor("bob", "", nil) {
			w.s.Term.Kill(si.ID)
		}
		for end := time.Now().Add(20 * time.Second); len(w.s.Term.ListFor("bob", "", nil)) > 0; time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Error("bob's sessions didn't end")
				return
			}
		}
	})
	return sw
}

// scoped is a conversation of bob's that may see only tiles.
func (w *setWorld) scoped(tiles ...string) cred {
	w.t.Helper()
	h, err := w.store.NewAgentSession("bob", dHolder, &delegation.SessionScope{Tiles: tiles}, "local/test")
	if err != nil {
		w.t.Fatal(err)
	}
	bare := delegateCredBare("d-bob")
	return func(r *http.Request) { bare(r); r.Header.Set(HeaderAgentSession, h.ID) }
}

// body is a start on tiles, the first where it starts, on the scripted agent.
func (w *setWorld) body(brief string, tiles []string, kv ...any) string {
	m := map[string]any{"cwd": tiles[0], "kind": "agent", "prompt": brief, "provider": "fake"}
	if len(tiles) > 1 {
		reasons := map[string]string{}
		for _, t := range tiles {
			reasons[t] = "it is needed: " + t
		}
		m["tiles"], m["reasons"] = tiles, reasons
	}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i].(string)] = kv[i+1]
	}
	b, _ := json.Marshal(m)
	return string(b)
}

// rowsShown is a request's rows, as a client reads them.
func rowsShown(t *testing.T, r delegation.Request) map[string]startTile {
	t.Helper()
	out := map[string]startTile{}
	for _, row := range rowsOf(sessOf(r)) {
		out[row.Tile] = row
	}
	return out
}

// allow approves id as bob with body's members, from a client that shows
// several tiles.
func (w *setWorld) allow(id string, more map[string]any) (int, string) {
	w.t.Helper()
	m := map[string]any{"grant": "once", "knows": []string{"continue", "tiles"}}
	for k, v := range more {
		m[k] = v
	}
	b, _ := json.Marshal(m)
	rec := w.do(w.full, "POST", "/api/xbin/delegate/requests/"+id+"/approve", w.seen("bob", id, string(b)), w.person)
	return rec.Code, rec.Body.String()
}

type opened struct {
	ID, Was            string
	Tiles              []string
	Continued, Resumed bool
}

// start files, allows and makes a start on tiles → its session.
func (w *setWorld) start(c cred, brief string, tiles []string, more map[string]any, kv ...any) opened {
	w.t.Helper()
	body := w.body(brief, tiles, kv...)
	req := w.ask(c, "POST", severalStart, body)
	if code, why := w.allow(req.ID, more); code != 200 {
		w.t.Fatalf("allow a start on %v: %d %s", tiles, code, why)
	}
	rec := w.do(w.full, "POST", severalStart, body, c, header(HeaderTicket, req.ID))
	if rec.Code != 200 {
		w.t.Fatalf("the start on %v: %d %s", tiles, rec.Code, rec.Body.String())
	}
	return decode[opened](w.t, rec)
}

// told is what session id was told, oldest first.
func (w *setWorld) told(id string) (out []string) {
	evs, _, _, _ := w.s.Term.AgentEvents(id, 0)
	for _, e := range evs {
		var d struct{ Role, Text string }
		if e.Type == agent.EvMessageDelta && json.Unmarshal(e.Data, &d) == nil && d.Role == "user" {
			out = append(out, d.Text)
		}
	}
	return out
}

func TestAStartOnSeveralTiles(t *testing.T) {
	w := newSetWorld(t)
	w.s.TileWorking = func(tile string) int { return map[string]int{"apps/b": 1}[tile] }
	tiles := []string{"apps/x", "apps/b", "apps/a"}
	body := w.body("Goal: change the API.", tiles)
	req := w.ask(w.agent, "POST", severalStart, body)
	if want := []string{"apps/x", "apps/a", "apps/b"}; req.Tile != "apps/x" || !slices.Equal(req.Tiles, want) {
		t.Fatalf("the request is on %s, %v", req.Tile, req.Tiles)
	}
	rows := rowsShown(t, req)
	if len(rows) != 3 || !rows["apps/x"].First || rows["apps/a"].First || rows["apps/a"].Reason != "it is needed: apps/a" || rows["apps/a"].Level != "terminal" || rows["apps/b"].Working != 1 || rows["apps/a"].Working != 0 {
		t.Fatalf("its rows: %+v", rows)
	}
	if p := w.s.requestPush(req); !strings.Contains(p.Body, "3 tiles") || p.Agent["request"].(map[string]any)["tiles"] != 3 {
		t.Fatalf("its notification: %+v", p)
	}

	// a client that can't show several tiles decides none of it, whatever it says of the rest
	at := "/api/xbin/delegate/requests/" + req.ID
	rec := w.do(w.full, "POST", at+"/approve", w.seen("bob", req.ID, `{"grant":"once","knows":["continue"]}`), w.person)
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), `"review":true`) {
		t.Fatalf("allowed by a client that shows one tile: %d %s", rec.Code, rec.Body.String())
	}
	if got, _ := w.store.Request("bob", req.ID); got.State != delegation.Pending {
		t.Fatalf("…and it is %s", got.State)
	}

	// drawn again for the ones left ticked: its person's sheet only
	if rec := w.do(w.full, "GET", at+"?tiles=apps/x&tiles=apps/a", "", w.agent); rec.Code != 403 {
		t.Fatalf("the agent asked what fewer tiles would be: %d", rec.Code)
	}
	fewer := decode[delegation.Request](t, w.do(w.full, "GET", at+"?tiles=apps/x&tiles=apps/a", "", w.person))
	left := leftOutOf(sessOf(fewer))
	if got := namesOf(rowsOf(sessOf(fewer))); !slices.Equal(got, []string{"apps/x", "apps/a"}) || left == nil || !slices.Equal(left.Tiles, []string{"apps/b"}) {
		t.Fatalf("without apps/b: %v, left out %+v", got, left)
	}
	for ticks, says := range map[string]string{`["apps/a","apps/b"]`: "starts in apps/x", `["apps/x","apps/mail"]`: "apps/mail is not a tile of this start"} {
		var l []string
		_ = json.Unmarshal([]byte(ticks), &l)
		if code, why := w.allow(req.ID, map[string]any{"tiles": l}); code != 400 || !strings.Contains(why, says) {
			t.Fatalf("ticks %s: %d %s", ticks, code, why)
		}
	}

	// allowed without apps/b: the session has the others, and is told what was left out
	if code, why := w.allow(req.ID, map[string]any{"tiles": []string{"apps/x", "apps/a"}}); code != 200 {
		t.Fatalf("allowed without one: %d %s", code, why)
	}
	if got, _ := w.store.Request("bob", req.ID); !slices.Equal(got.Tiles, []string{"apps/x", "apps/a"}) {
		t.Fatalf("the allowed request is on %v", got.Tiles)
	}
	rec = w.do(w.full, "POST", severalStart, body, w.agent, header(HeaderTicket, req.ID)) // the call as it was filed
	if rec.Code != 200 {
		t.Fatalf("the start: %d %s", rec.Code, rec.Body.String())
	}
	s := decode[opened](t, rec)
	if !slices.Equal(s.Tiles, []string{"apps/x", "apps/a"}) {
		t.Fatalf("it opened on %v", s.Tiles)
	}
	waitIdle(t, w.dWorld, s.ID)
	if got := w.told(s.ID); len(got) != 1 || got[0] != "Goal: change the API.\n\n"+left.Line || !strings.Contains(left.Line, "bob left apps/b out") {
		t.Fatalf("it was told %q", got)
	}

	// the log names every tile of each call about it
	calls, err := w.store.Audit.Read("bob", time.Time{}, 50)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(calls, func(c delegation.Call) bool {
		return c.Path == severalStart && c.Status == 200 && slices.Equal(c.Tiles, []string{"apps/x", "apps/a", "apps/b"})
	}) {
		t.Fatalf("the log: %+v", calls)
	}

	// all but the first unticked: an ordinary session on that tile
	if one := w.start(w.agent, "Goal: only here.", tiles, map[string]any{"tiles": []string{"apps/x"}}); one.Tiles != nil {
		t.Fatalf("a start with one tile left is on %v", one.Tiles)
	}
}

// Every rule a start on one tile meets is asked of the second tile too —
// when it is filed, when it is allowed, when it opens.
func TestASeveralStartAsksEachTile(t *testing.T) {
	w := newSetWorld(t)
	file := func(c cred, tiles ...string) (int, string) {
		rec := w.fileRaw(c, severalStart, w.body("Goal: x.", tiles))
		return rec.Code, rec.Body.String()
	}
	// not there and not his: one answer, which names neither
	_, missing := file(w.agent, "apps/x", "apps/nope")
	code, hidden := file(w.agent, "apps/x", "apps/secret")
	if code != 403 || missing != hidden || strings.Contains(hidden, "secret") {
		t.Fatalf("a hidden tile: %d %s; one that isn't there: %s", code, hidden, missing)
	}
	// the conversation's scope: said, no tile named
	if code, why := file(w.scoped("apps/x", "apps/a"), "apps/x", "apps/a", "apps/b"); code != 403 || !strings.Contains(why, "hidden by you: one of its tiles") || strings.Contains(why, "apps/b") {
		t.Fatalf("outside the conversation's scope: %d %s", code, why)
	}
	// his level
	if code, why := file(w.agent, "apps/x", "apps/r"); code != 403 || !strings.Contains(why, "apps/r") {
		t.Fatalf("a tile he only reads: %d %s", code, why)
	}
	// the preference that lets starts go unasked: never on several
	w.policy.set(func(d *dPolicy) {
		d.prefs["bob"] = delegation.StartPrefs{Mode: "ask", API: true}
	})
	if rec := w.do(w.full, "POST", severalStart, w.body("Goal: x.", []string{"apps/x", "apps/a"}), w.agent); rec.Code != 403 || !strings.Contains(rec.Body.String(), "needs-approval") {
		t.Fatalf("started unasked: %d %s", rec.Code, rec.Body.String())
	}
	if rec := w.do(w.full, "POST", severalStart, w.body("Goal: x.", []string{"apps/x", "apps/a"}), w.agent, header(HeaderDryRun, "1")); !strings.Contains(rec.Body.String(), `"needsApproval":true`) {
		t.Fatalf("its dry run: %s", rec.Body.String())
	}
	w.policy.set(func(d *dPolicy) { delete(d.prefs, "bob") })
	// the limit of the org that owns the second tile
	alone := w.start(w.agent, "Goal: x.", []string{"apps/a"}, nil)
	waitIdle(t, w.dWorld, alone.ID)
	w.s.Term.SessionLimits = orgOf{"apps/a": "sales"}
	if rec := w.do(w.full, "POST", severalStart, w.body("Goal: x.", []string{"apps/x", "apps/a"}), w.agent, header(HeaderDryRun, "1")); !strings.Contains(rec.Body.String(), `"refusalCode":"limit"`) {
		t.Fatalf("the second tile's org is full: %s", rec.Body.String())
	}
	w.s.Term.SessionLimits = nil
	w.s.Term.Kill(alone.ID)
	gone(t, w.dWorld, alone.ID)

	// the coding agents of the second tile's org, and its switch for workspace agents
	keep := func(harness string) { w.policy.set(func(*dPolicy) { w.rules.keepsOut["apps/a"] = harness }) }
	turnAway := func(on bool) {
		w.policy.set(func(d *dPolicy) {
			if delete(d.deny, "apps/a"); on {
				d.deny["apps/a"] = errors.New("its org keeps workspace agents out")
			}
		})
	}
	for name, rule := range map[string]func(on bool){
		"its coding agents": func(on bool) { keep(map[bool]string{true: "fake"}[on]) },
		"its switch":        turnAway,
		"his level": func(on bool) {
			l := bobsLevels()
			if on {
				l["apps/a"] = users.LevelRead
			}
			w.levels(l)
		},
	} {
		tiles := []string{"apps/x", "apps/a"}
		rule(true)
		if code, why := file(w.agent, tiles...); code != 403 {
			t.Errorf("%s, filed: %d %s", name, code, why)
		}
		rule(false)
		body := w.body("Goal: x.", tiles)
		req := w.ask(w.agent, "POST", severalStart, body)
		rule(true)
		if code, why := w.allow(req.ID, nil); code != 409 {
			t.Errorf("%s, allowed: %d %s", name, code, why)
		}
		rule(false)
		if code, why := w.allow(req.ID, nil); code != 200 {
			t.Fatalf("%s, allowed again: %d %s", name, code, why)
		}
		rule(true)
		if rec := w.do(w.full, "POST", severalStart, body, w.agent, header(HeaderTicket, req.ID)); rec.Code < 400 {
			t.Errorf("%s, opened: %d %s", name, rec.Code, rec.Body.String())
		}
		rule(false)
		if n := len(w.s.Term.ListFor("bob", "", nil)); n != 0 {
			t.Fatalf("%s: %d sessions opened", name, n)
		}
	}

	// the coding agents offered are those each tile allows
	keep("claude")
	req := w.ask(w.agent, "POST", severalStart, w.body("Goal: x.", []string{"apps/x", "apps/a"}))
	if choiceOf(sessOf(req), "claude") != nil || choiceOf(sessOf(req), "fake") == nil {
		t.Fatalf("offered: %v", sessOf(req)["choices"])
	}
	keep("")

	// what the conversation holds: Finance's data goes to no session but one held to Finance's rule — which one of
	// the tiles being Finance's own makes it
	h, _ := testHandles.Load("d-bob")
	if err := w.store.TaintAgentSession("bob", dHolder, h.(string), []string{"fin"}); err != nil {
		t.Fatal(err)
	}
	if code, why := file(w.agent, "apps/x", "apps/a"); code != 403 || !strings.Contains(why, "Finance") {
		t.Fatalf("Finance's data to a session on its person's sign-in: %d %s", code, why)
	}
	if code, why := file(w.agent, "apps/x", "apps/mail"); code != 200 {
		t.Fatalf("…to one held to Finance's rule by its second tile: %d %s", code, why)
	}
}

// orgOf is a workspace whose tiles belong to orgs, each with a limit of one
// session a person.
type orgOf map[string]string

func (o orgOf) TileOrg(tile string) string { return o[tile] }
func (o orgOf) SessionCaps(_, tile string) sesslimits.Caps {
	c := sesslimits.DefaultCaps()
	if org := o[tile]; org != "" {
		c.Org.ID = org
		c.InOrg.Value = 1
	}
	return c
}

// What a conversation may know of a session on several tiles, and do with it,
// it may only while it may know each of them.
func TestSeeingASeveralSession(t *testing.T) {
	w := newSetWorld(t)
	s := w.start(w.agent, "Goal: x.", []string{"apps/x", "apps/a", "apps/b"}, nil)
	waitIdle(t, w.dWorld, s.ID)
	narrow, wide := w.scoped("apps/x", "apps/a"), w.scoped("apps/x", "apps/a", "apps/b")
	at := severalStart + "/" + s.ID
	get := func(c cred, path string) (int, string) {
		rec := w.do(w.full, "GET", path, "", c)
		return rec.Code, rec.Body.String()
	}
	reads := []string{at, at + "/events?limit=5", at + "/log", at + "/diff?turn=1"}
	for _, path := range reads {
		if code, why := get(wide, path); code == 403 {
			t.Errorf("%s, all tiles in scope: %d %s", path, code, why)
		}
		if code, why := get(narrow, path); code != 403 || strings.Contains(why, "apps/b") || !strings.Contains(why, "one of its tiles") {
			t.Errorf("%s, one tile out of scope: %d %s", path, code, why)
		}
	}
	lists := []string{severalStart, severalStart + "?cwd=apps/x", severalStart + "?compact=1", "/api/xbin/delegate/tile?tile=apps/x", "/api/xbin/delegate/term-sessions"}
	for _, path := range lists {
		if _, body := get(wide, path); !strings.Contains(body, s.ID) || !strings.Contains(body, `"tiles":["apps/x","apps/a","apps/b"]`) {
			t.Errorf("%s doesn't list it: %s", path, body)
		}
		if _, body := get(narrow, path); strings.Contains(body, s.ID) {
			t.Errorf("%s lists a session one of whose tiles is hidden: %s", path, body)
		}
	}
	// it is on its second tile as on its first
	if _, body := get(wide, "/api/xbin/delegate/tile?tile=apps/a"); !strings.Contains(body, s.ID) {
		t.Errorf("where apps/a stands: %s", body)
	}
	running := func(c cred) map[string]int {
		_, body := get(c, "/api/xbin/delegate/map")
		var m struct {
			Tiles []struct {
				Tile       string
				TileAgents int
			}
		}
		if err := json.Unmarshal([]byte(body), &m); err != nil {
			t.Fatal(err)
		}
		out := map[string]int{}
		for _, r := range m.Tiles {
			out[r.Tile] = r.TileAgents
		}
		return out
	}
	if r := running(wide); r["apps/x"] != 1 || r["apps/a"] != 1 || r["apps/b"] != 1 {
		t.Errorf("the map: %v", r)
	}
	if r := running(narrow); r["apps/x"] != 0 {
		t.Errorf("the map of a conversation that may not see it: %v", r)
	}
	// a message, a preset, an end
	msg := func(c cred) (int, string) {
		rec := w.fileRaw(c, at+"/prompt", `{"text":"and this"}`)
		return rec.Code, rec.Body.String()
	}
	if code, why := msg(narrow); code < 400 || strings.Contains(why, "apps/b") {
		t.Errorf("a message from it: %d %s", code, why)
	}
	if rec := w.do(w.full, "POST", "/api/xbin/delegate/term-sessions/"+s.ID+"/nudge", `{"preset":"report"}`, narrow); rec.Code != 403 {
		t.Errorf("a preset from it: %d %s", rec.Code, rec.Body.String())
	}
	if rec := w.do(w.full, "POST", endSessionsPath, `{"ids":["`+s.ID+`"]}`, narrow); rec.Code != 404 {
		t.Errorf("an end from it: %d %s", rec.Code, rec.Body.String())
	}
	if code, body := msg(wide); code != 200 || !strings.Contains(body, `"tiles":["apps/x","apps/a","apps/b"]`) {
		t.Errorf("a message from one that sees it: %d %s", code, body)
	}

	// a hidden row marks the conversation with nothing: apps/mail beside a tile it may not see
	m := w.start(w.agent, "Goal: x.", []string{"apps/x", "apps/b", "apps/mail"}, nil)
	waitIdle(t, w.dWorld, m.ID)
	mail := w.scoped("apps/x", "apps/mail")
	get(mail, severalStart)
	if _, body := get(mail, "/api/xbin/delegate/sessions"); strings.Contains(body, `"fin"`) {
		t.Errorf("a hidden session tainted the conversation: %s", body)
	}

	// his level on the second tile gone: nothing of it is there for his agent, as for him
	l := bobsLevels()
	l["apps/a"] = users.LevelRead
	w.levels(l)
	if code, _ := get(wide, at); code != 403 {
		t.Errorf("read after his level on one tile went: %d", code)
	}
	w.levels(bobsLevels())

	// one he started himself: his agent knows of it, and drives it as little as his others
	b, _ := json.Marshal(map[string]any{"cwd": "apps/x", "kind": "agent", "provider": "fake", "mode": "ask", "tiles": []string{"apps/a"}})
	own := decode[opened](t, w.do(w.full, "POST", severalStart, string(b), w.person))
	if _, body := get(wide, severalStart); !strings.Contains(body, own.ID) {
		t.Errorf("his own session on several: %s", body)
	}
	if rec := w.do(w.full, "POST", severalStart+"/"+own.ID+"/prompt", `{"text":"hello"}`, wide); rec.Code != 403 {
		t.Errorf("his agent prompted his own session: %d %s", rec.Code, rec.Body.String())
	}

	// ended by its agent, and past: read as it was
	if rec := w.do(w.full, "POST", endSessionsPath, `{"ids":["`+s.ID+`"]}`, wide); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"tiles":["apps/x","apps/a","apps/b"]`) {
		t.Fatalf("its end: %d %s", rec.Code, rec.Body.String())
	}
	gone(t, w.dWorld, s.ID)
	past := "/api/xbin/agent/history"
	if _, body := get(wide, past); !strings.Contains(body, s.ID) {
		t.Errorf("its past sessions: %s", body)
	}
	if _, body := get(narrow, past); strings.Contains(body, s.ID) {
		t.Errorf("the past sessions of one that may not see it: %s", body)
	}
	if code, _ := get(wide, past+"/"+s.ID+"/events"); code != 200 {
		t.Errorf("its transcript: %d", code)
	}
	if code, why := get(narrow, past+"/"+s.ID+"/events"); code != 403 || strings.Contains(why, "apps/b") {
		t.Errorf("its transcript, for one that may not see it: %d %s", code, why)
	}
}

// A follow-up goes into a session on the same tiles, or — its person's
// approval again — on fewer of them, which then has the others too. One for
// one tile never goes into a session on several, nor the other way.
func TestContinuingASeveralSession(t *testing.T) {
	w := newSetWorld(t)
	s := w.start(w.agent, "Goal: x.", []string{"apps/x", "apps/a"}, nil)
	waitIdle(t, w.dWorld, s.ID)
	offered := func(tiles ...string) map[string]any {
		t.Helper()
		req := w.ask(w.agent, "POST", severalStart, w.body("Goal: y.", tiles, "continue", s.ID))
		c, _ := sessOf(req)["continue"].(map[string]any)
		_, _ = w.store.Withdraw("bob", req.ID)
		return c
	}
	if c := offered("apps/x"); c != nil {
		t.Fatalf("a start on one tile is offered a session on two: %v", c)
	}
	if c := offered("apps/x", "apps/b"); c != nil {
		t.Fatalf("a start on other tiles is offered it: %v", c)
	}
	if c := offered("apps/x", "apps/a"); c == nil || c["adds"] != nil {
		t.Fatalf("the same tiles: %v", c)
	}
	one := w.start(w.agent, "Goal: x.", []string{"apps/x"}, nil)
	waitIdle(t, w.dWorld, one.ID)
	req := w.ask(w.agent, "POST", severalStart, w.body("Goal: y.", []string{"apps/x", "apps/a"}, "continue", one.ID))
	if c := sessOf(req)["continue"]; c != nil {
		t.Fatalf("a start on two tiles is offered a session on one: %v", c)
	}

	// the same tiles: the session that is there
	same := w.start(w.agent, "And this.", []string{"apps/x", "apps/a"}, map[string]any{"continue": true}, "continue", s.ID)
	if !same.Continued || same.ID != s.ID || same.Was != "" {
		t.Fatalf("continued on the same tiles: %+v", same)
	}
	waitIdle(t, w.dWorld, s.ID)

	// more of them, one of the new ones unticked
	body := w.body("Also these.", []string{"apps/x", "apps/a", "apps/b", "apps/mail"}, "continue", s.ID)
	req = w.ask(w.agent, "POST", severalStart, body)
	c, _ := sessOf(req)["continue"].(map[string]any)
	if got, _ := json.Marshal(c["adds"]); string(got) != `["apps/b","apps/mail"]` {
		t.Fatalf("what it adds: %v", c)
	}
	if si, _ := w.s.Term.Info(s.ID); si.Home == nil || c["home"] != si.Home.Mode {
		t.Fatalf("its home: %v, of %+v", c["home"], si.Home)
	}
	if rows := rowsShown(t, req); !rows["apps/a"].Has || rows["apps/b"].Has {
		t.Fatalf("its rows: %+v", rows)
	}
	if code, why := w.allow(req.ID, map[string]any{"continue": true, "tiles": []string{"apps/x", "apps/b"}}); code != 409 {
		t.Fatalf("a tile it has taken away: %d %s", code, why)
	}
	if code, why := w.allow(req.ID, map[string]any{"continue": true, "tiles": []string{"apps/x", "apps/a", "apps/mail"}}); code != 200 {
		t.Fatalf("allowed with one of the two: %d %s", code, why)
	}
	rec := w.do(w.full, "POST", severalStart, body, w.agent, header(HeaderTicket, req.ID))
	if rec.Code != 200 {
		t.Fatalf("continued with more: %d %s", rec.Code, rec.Body.String())
	}
	more := decode[opened](t, rec)
	if !more.Continued || !more.Resumed || more.Was != s.ID || more.ID == s.ID || !slices.Equal(more.Tiles, []string{"apps/x", "apps/a", "apps/mail"}) {
		t.Fatalf("it is now %+v", more)
	}
	waitIdle(t, w.dWorld, more.ID)
	told := w.told(more.ID)
	if len(told) == 0 || !strings.HasPrefix(told[len(told)-1], "Also these.\n\nbob left apps/b out") {
		t.Fatalf("it was told %q", told)
	}
	if w.s.Term.AgentOrigin(more.ID) != dHolder {
		t.Fatal("it is no longer the agent's")
	}
}

// One line of trust for every tile somebody else can change: one press
// trusts each, as each was shown; the fresh home is each one's answer too;
// and a tile that changed since trusts none.
func TestTrustingTheTilesOfAStart(t *testing.T) {
	w := newSetWorld(t)
	w.s.Signins = signins.New(signins.Options{Dir: filepath.Join(t.TempDir(), "signins"), AllowPlaintext: true})
	owners := map[string]string{"apps/a": "user:carol", "apps/b": "user:dave"} // apps/x is his own
	w.s.Term.Signins, w.s.Term.SigninDev, w.s.Term.Isolate = w.s.Signins, true, true
	w.s.Term.SigninSource = func(user, tile string) (signins.Source, bool) {
		owner := owners[tile]
		return testSource(&owner, nil)(user, tile)
	}
	tiles := []string{"apps/x", "apps/a", "apps/b"}
	ask := func() delegation.Request { return w.ask(w.agent, "POST", severalStart, w.body("Goal: x.", tiles)) }
	asks := func(r delegation.Request) (out []string) {
		for _, q := range homeAsks(sessOf(r)) {
			out = append(out, q.Tile)
		}
		return out
	}
	trusted := func() (out []string) {
		for _, tr := range w.s.Signins.Trusted("bob") {
			out = append(out, tr.Tile)
		}
		slices.Sort(out)
		return out
	}
	req := ask()
	if got := asks(req); !slices.Equal(got, []string{"apps/a", "apps/b"}) {
		t.Fatalf("it asks about %v: %v", got, sessOf(req)["home"])
	}
	if rows := rowsShown(t, req); !slices.Equal(rows["apps/a"].Others, []string{"carol"}) || rows["apps/x"].Others != nil {
		t.Fatalf("who else can change them: %+v", rows)
	}
	// without one of the two, the other alone; without both, nothing to ask
	for keep, want := range map[string][]string{"apps/a": {"apps/a"}, "": nil} {
		q := "?tiles=apps/x"
		if keep != "" {
			q += "&tiles=" + keep
		}
		drawn := decode[delegation.Request](t, w.do(w.full, "GET", "/api/xbin/delegate/requests/"+req.ID+q, "", w.person))
		if got := asks(drawn); !slices.Equal(got, want) {
			t.Errorf("with %q ticked it asks about %v", keep, got)
		}
	}
	bases := func(r delegation.Request) []string {
		out := []string{}
		for _, q := range homeAsks(sessOf(r)) {
			out = append(out, q.Basis)
		}
		return out
	}
	// what is trusted is what the sheet showed: said, and still so
	trust := func(shown []string) map[string]any {
		seen := map[string]any{"signInId": "", "net": sessOf(req)["net"]}
		if shown != nil {
			seen["trust"] = shown
		}
		return map[string]any{"home": "trust", "shown": signins.TrustShown, "seen": seen}
	}
	if code, why := w.allow(req.ID, trust(nil)); code != 400 || len(trusted()) != 0 {
		t.Fatalf("trusted by a sheet that doesn't say what it showed: %d %s", code, why)
	}
	owners["apps/b"] = "user:eve"
	if code, why := w.allow(req.ID, trust(bases(req))); code != 409 || !strings.Contains(why, `"changed":"trust"`) || len(trusted()) != 0 {
		t.Fatalf("trusted after one of them changed hands: %d %s, trusted %v", code, why, trusted())
	}
	owners["apps/b"] = "user:dave"
	if code, why := w.allow(req.ID, trust(bases(req))); code != 200 || !slices.Equal(trusted(), []string{"apps/a", "apps/b"}) {
		t.Fatalf("trusted: %d %s, %v", code, why, trusted())
	}
	if got := asks(ask()); got != nil {
		t.Fatalf("asked again about %v", got)
	}
	for _, tr := range w.s.Signins.Trusted("bob") {
		if _, err := w.s.Signins.Untrust("bob", tr.ID); err != nil {
			t.Fatal(err)
		}
	}
	// the fresh home, without one of them: the answer of those the start is on
	if code, why := w.allow(ask().ID, map[string]any{"home": "fresh", "tiles": []string{"apps/x", "apps/a"}}); code != 200 || !strings.Contains(why, `"home":"fresh"`) {
		t.Fatalf("a fresh home: %d %s", code, why)
	}
	chose := func(tile string) string {
		return w.s.Term.HomeRule(auth.Principal{UserID: "bob", Via: "session"}, tile).Choice
	}
	if chose("apps/a") != term.HomeChoseFresh || chose("apps/b") == term.HomeChoseFresh {
		t.Fatalf("answered for apps/a %q, apps/b %q", chose("apps/a"), chose("apps/b"))
	}
}

// A plan's start line on several tiles: the number and the names in its
// sentence, each tile in what is held to rules and in what makes it stale;
// applied only by a client that shows them; and a tile an earlier line makes
// may be among them.
func TestAPlansStartOnSeveralTiles(t *testing.T) {
	w := newSetWorld(t)
	w.s.ChangeSets = planStub{}
	var opened *term.DelegateStart
	var bodies []string
	w.s.PlanStarter = func(ctx context.Context, _ auth.Principal, body []byte) (string, int, string) {
		opened, _ = ctx.Value(delegateStartKey{}).(*term.DelegateStart)
		bodies = append(bodies, string(body))
		return "s1", 200, ""
	}
	propose := func(c cred, args string) (int, delegation.ChangeSet, string) {
		rec := w.do(w.full, "POST", "/api/xbin/delegate/plans", `{"title":"t","items":[{"kind":"agent.start","args":`+args+`}]}`, c)
		var cs delegation.ChangeSet
		_ = json.Unmarshal(rec.Body.Bytes(), &cs)
		if full, ok := w.store.ChangeSet("bob", cs.ID); ok {
			cs = full
		}
		return rec.Code, cs, rec.Body.String()
	}
	const args = `{"tile":"apps/x","tiles":["apps/b","apps/x","apps/a"],"reasons":{"apps/a":"it reads the API"},"brief":"Goal: x.","harness":"fake"}`
	code, cs, body := propose(w.agent, args)
	if code != 200 {
		t.Fatalf("propose: %d %s", code, body)
	}
	it := cs.Items[0]
	if !strings.HasPrefix(it.Line, "Start a tile agent on 3 tiles: apps/x, apps/a, apps/b — ") || it.Blocked != "" || !strings.Contains(strings.Join(it.Effects, " "), "in all of these tiles") {
		t.Fatalf("its line: %+v", it)
	}
	if got := shownTiles(it.Start); !slices.Equal(got, []string{"apps/x", "apps/a", "apps/b"}) || !strings.Contains(string(it.Start), "it reads the API") {
		t.Fatalf("its start: %s", it.Start)
	}
	// each of them may write what a later line waits for
	if st := startsOf(cs.Items, 2, false); len(st) != 3 || st[2].Tile != "apps/b" || st[2].N != 1 {
		t.Fatalf("what its tile agent may write: %+v", st)
	}
	_, two, _ := propose(w.agent, strings.Replace(args, `"apps/b",`, "", 1))
	if two.Items[0].Pin == it.Pin {
		t.Fatal("a line with another tile has the same pin")
	}
	at := "/api/xbin/delegate/changesets/" + cs.ID + "/approve"
	if rec := w.do(w.full, "POST", at, `{"items":[1]}`, w.person); rec.Code != 409 || !strings.Contains(rec.Body.String(), `"review":true`) || !strings.Contains(rec.Body.String(), `"kinds":["tiles"]`) {
		t.Fatalf("applied by a client that shows one tile: %d %s", rec.Code, rec.Body.String())
	}
	if rec := w.do(w.full, "POST", at, `{"items":[1],"knows":["tiles"]}`, w.person); rec.Code != 200 || opened == nil || !slices.Equal(opened.Tiles, []string{"apps/x", "apps/a", "apps/b"}) {
		t.Fatalf("applied: %d %s, opened %+v", rec.Code, rec.Body.String(), opened)
	}
	// the second tile's rules, at the proposal and at Apply
	if _, cs, _ := propose(w.scoped("apps/x", "apps/a"), args); cs.Items[0].Blocked == "" || strings.Contains(cs.Items[0].Blocked, "apps/b") {
		t.Fatalf("a line on a tile out of the conversation's scope: %+v", cs.Items[0])
	}
	_, cs, _ = propose(w.agent, args)
	w.policy.set(func(d *dPolicy) { d.deny["apps/b"] = errors.New("its org keeps workspace agents out") })
	opened = nil
	rec := w.do(w.full, "POST", "/api/xbin/delegate/changesets/"+cs.ID+"/approve", `{"items":[1],"knows":["tiles"]}`, w.person)
	if done := decode[delegation.ChangeSet](t, rec); done.Items[0].Result != delegation.ItemFailed || opened != nil {
		t.Fatalf("applied after one of them turned agents away: %+v", done.Items[0])
	}
	w.policy.set(func(d *dPolicy) { delete(d.deny, "apps/b") })

	// one of them made by an earlier line of the plan
	pv, err := w.s.previewStart(w.s.agentOf(cs, auth.Principal{UserID: "bob", User: &users.User{ID: "bob", Role: users.RoleUser, TermAPI: true, Tiles: bobsLevels()}, Via: "session"}),
		delegation.ChangeOp{Kind: delegation.KindAgentStart, Args: json.RawMessage(`{"tile":"apps/x","tiles":["apps/new"],"brief":"Goal: x.","harness":"fake"}`)},
		[]delegation.PlannedTile{{N: 1, Path: "apps/new", Owner: "user:bob"}})
	if err != nil || pv.Blocked != "" || !pv.Deferred || !slices.Equal(pv.Uses, []int{1}) || !slices.Equal(pv.Tiles, []string{"apps/x"}) || !strings.Contains(string(pv.Start), `"new":true`) {
		t.Fatalf("with a tile the plan makes: %v %+v %s", err, pv, pv.Start)
	}
}

// A past session on several tiles goes on: on those it had, asked of each.
func TestResumingASeveralSession(t *testing.T) {
	w := newSetWorld(t)
	s := w.start(w.agent, "Goal: x.", []string{"apps/x", "apps/a", "apps/b"}, nil)
	waitIdle(t, w.dWorld, s.ID)
	w.s.Term.Kill(s.ID)
	gone(t, w.dWorld, s.ID)
	body := `{"cwd":"apps/x","kind":"agent","resume":"` + s.ID + `","prompt":"Go on."}`
	if rec := w.fileRaw(w.scoped("apps/x", "apps/a"), severalStart, body); rec.Code != 403 || strings.Contains(rec.Body.String(), "apps/b") {
		t.Fatalf("resumed where one tile is out of scope: %d %s", rec.Code, rec.Body.String())
	}
	req := w.ask(w.agent, "POST", severalStart, body)
	if want := []string{"apps/x", "apps/a", "apps/b"}; !slices.Equal(req.Tiles, want) || !slices.Equal(namesOf(rowsOf(sessOf(req))), want) {
		t.Fatalf("a resume that names no tiles is on %v", req.Tiles)
	}
	if code, why := w.allow(req.ID, nil); code != 200 {
		t.Fatalf("allow: %d %s", code, why)
	}
	rec := w.do(w.full, "POST", severalStart, body, w.agent, header(HeaderTicket, req.ID))
	if rec.Code != 200 || !slices.Equal(decode[opened](t, rec).Tiles, []string{"apps/x", "apps/a", "apps/b"}) {
		t.Fatalf("resumed: %d %s", rec.Code, rec.Body.String())
	}
}

// A brief for several tiles ends with xbin's standing lines for several: the
// same block to xbind, marked where it is, and no text of its own may carry
// its first line.
func TestStandingLinesOfASeveralBrief(t *testing.T) {
	prompt := "Goal: x.\n\n" + xbin.BriefStandingSeveral
	by, bad := briefByText(prompt)
	at := briefStandingOf(prompt)
	if by != BriefByAgentXbin || bad != "" || at["at"] != len("Goal: x.") || at["at"]+at["len"] != len(prompt) {
		t.Fatalf("%q %q %v", by, bad, at)
	}
	if by, bad := briefByText(xbin.BriefStandingSeveral + "\nMore."); bad == "" {
		t.Fatalf("inside the text: %q", by)
	}
}
