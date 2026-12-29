package server

// covers D441 — more of delegate_several_test.go: the rules that only show
// with the second tile of a session, in the order things happen to it.

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agentpolicy"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/term"
	"github.com/xbin-dev/xbin/internal/users"
)

// A tile bob can't even read any more hides the session as one that isn't
// there does: one answer, no name, and none in the log.
func TestATileOfASessionThatIsHiddenNow(t *testing.T) {
	w := newSetWorld(t)
	s := w.start(w.agent, "Goal: x.", []string{"apps/x", "apps/b"}, nil)
	waitIdle(t, w.dWorld, s.ID)
	at := severalStart + "/" + s.ID
	l := bobsLevels()
	delete(l, "apps/b")
	w.levels(l)
	rec := w.do(w.full, "GET", at+"/events", "", w.agent)
	if want := noTileFor("bob"); rec.Code != 403 || !strings.Contains(rec.Body.String(), want) {
		t.Fatalf("read: %d %s; want %q", rec.Code, rec.Body.String(), want)
	}
	calls, _ := w.store.Audit.Read("bob", time.Time{}, 1) // (the newest first)
	if len(calls) != 1 || calls[0].Tile != "" || len(calls[0].Tiles) != 0 || calls[0].Refused == "" {
		t.Fatalf("the log of it: %+v", calls)
	}
	for _, path := range []string{severalStart, "/api/xbin/delegate/term-sessions"} {
		if rec := w.do(w.full, "GET", path, "", w.agent); strings.Contains(rec.Body.String(), s.ID) {
			t.Errorf("%s still lists it: %s", path, rec.Body.String())
		}
	}
}

// What is shown of a session marks the conversation with the orgs of every
// one of its tiles: listed, and read by its id.
func TestASeveralSessionMarksTheConversation(t *testing.T) {
	w := newSetWorld(t)
	s := w.start(w.agent, "Goal: x.", []string{"apps/x", "apps/mail"}, nil) // (the second is Finance's)
	waitIdle(t, w.dWorld, s.ID)
	for _, path := range []string{severalStart, severalStart + "/" + s.ID} {
		h, err := w.store.NewAgentSession("bob", dHolder, nil, "local/test")
		if err != nil {
			t.Fatal(err)
		}
		bare := delegateCredBare("d-bob")
		if rec := w.do(w.full, "GET", path, "", bare, header(HeaderAgentSession, h.ID)); rec.Code != 200 {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
		if now, _ := w.store.AgentSession("bob", dHolder, h.ID); !slices.Contains(now.Tainted, "fin") {
			t.Errorf("%s left it unmarked: %v", path, now.Tainted)
		}
	}
}

// Finance's data goes to a session that is held to Finance's rule by one of
// its tiles, whichever that is — and to no other; and a tile that turns its
// agent level off takes the whole session from it.
func TestWhatIsSaidToASeveralSession(t *testing.T) {
	w := newSetWorld(t)
	free := w.start(w.agent, "Goal: x.", []string{"apps/x", "apps/a"}, nil)
	waitIdle(t, w.dWorld, free.ID)
	held := w.start(w.agent, "Goal: x.", []string{"apps/x", "apps/mail"}, nil)
	waitIdle(t, w.dWorld, held.ID)
	say := func(id string) (int, string) {
		rec := w.fileRaw(w.agent, severalStart+"/"+id+"/prompt", `{"text":"and this"}`)
		return rec.Code, rec.Body.String()
	}
	h, _ := testHandles.Load("d-bob")
	if err := w.store.TaintAgentSession("bob", dHolder, h.(string), []string{"fin"}); err != nil {
		t.Fatal(err)
	}
	if code, why := say(free.ID); code != 403 || !strings.Contains(why, "Finance") {
		t.Errorf("Finance's data to a session nothing holds to its rule: %d %s", code, why)
	}
	p := auth.Principal{UserID: "bob", Agent: dHolder, AgentSession: h.(string), Via: "delegate"}
	on := term.SessionInfo{Cwd: "apps/x", LLM: agentpolicy.ServedConnector}
	if why := w.s.liveRefusal(p, "-", on); !strings.Contains(why, "Finance") {
		t.Errorf("a session of the connector's on one tile: %q", why)
	}
	if on.Tiles = []string{"apps/x", "apps/mail"}; w.s.liveRefusal(p, "-", on) != "" {
		t.Errorf("…to one its second tile holds to it: %q", w.s.liveRefusal(p, "-", on))
	}
	w.s.AgentLevel = func(c *registry.Component) (string, string) {
		if c.Path == "apps/mail" {
			return registry.AgentOff, ""
		}
		return "", ""
	}
	if why := w.s.levelOffAt(held.ID); !strings.Contains(why, "apps/mail") || w.s.levelOffAt(free.ID) != "" {
		t.Errorf("its second tile's agent level is off: %q", why)
	}
}

// What may run on some tiles is asked of each: one hidden, and one bob opens
// no terminal on, are refused as a start on them is.
func TestStartDefaultsOnSeveral(t *testing.T) {
	w := newSetWorld(t)
	get := func(tiles ...string) (int, string) {
		q := "/api/xbin/delegate/start-defaults?tile=apps/x"
		for _, tl := range tiles {
			q += "&tiles=" + tl
		}
		rec := w.do(w.full, "GET", q, "", w.agent)
		return rec.Code, rec.Body.String()
	}
	if code, why := get("apps/a"); code != 200 {
		t.Fatalf("two he works on: %d %s", code, why)
	}
	if code, why := get("apps/a", "apps/secret"); code != 403 || strings.Contains(why, "secret") {
		t.Errorf("one hidden: %d %s", code, why)
	}
	if code, why := get("apps/a", "apps/r"); code != 403 || !strings.Contains(why, "apps/r") {
		t.Errorf("one he only reads: %d %s", code, why)
	}
}

// A tile its person left out is asked nothing more: what happens to it
// between the approval and the open keeps the others from nothing.
func TestALeftOutTileIsAskedNothing(t *testing.T) {
	w := newSetWorld(t)
	body := w.body("Goal: x.", []string{"apps/x", "apps/a", "apps/b"})
	req := w.ask(w.agent, "POST", severalStart, body)
	if code, why := w.allow(req.ID, map[string]any{"tiles": []string{"apps/x", "apps/a"}}); code != 200 {
		t.Fatalf("allow: %d %s", code, why)
	}
	l := bobsLevels()
	l["apps/b"] = users.LevelRead
	w.levels(l)
	w.policy.set(func(d *dPolicy) { d.deny["apps/b"] = errors.New("its org keeps workspace agents out") })
	rec := w.do(w.full, "POST", severalStart, body, w.agent, header(HeaderTicket, req.ID))
	if rec.Code != 200 || !slices.Equal(decode[opened](t, rec).Tiles, []string{"apps/x", "apps/a"}) {
		t.Fatalf("the start on the two left: %d %s", rec.Code, rec.Body.String())
	}
	if rec := w.do(w.full, "GET", "/api/xbin/delegate/requests/"+req.ID+"?tiles=apps/x", "", w.person); rec.Code != 400 {
		t.Errorf("a start that ran, drawn again: %d %s", rec.Code, rec.Body.String())
	}
}

// Finance's own tile beside the others is what lets Finance's data go to the
// session: with it left out, none goes.
func TestALeftOutTileVouchesForNothing(t *testing.T) {
	w := newSetWorld(t)
	h, _ := testHandles.Load("d-bob")
	if err := w.store.TaintAgentSession("bob", dHolder, h.(string), []string{"fin"}); err != nil {
		t.Fatal(err)
	}
	body := w.body("Goal: x.", []string{"apps/x", "apps/a", "apps/mail"})
	req := w.ask(w.agent, "POST", severalStart, body)
	if rec := w.do(w.full, "GET", "/api/xbin/delegate/requests/"+req.ID+"?tiles=apps/x&tiles=apps/a", "", w.person); rec.Code != 409 || !strings.Contains(rec.Body.String(), "Finance") {
		t.Errorf("its sheet, drawn again without it: %d %s", rec.Code, rec.Body.String())
	}
	if code, why := w.allow(req.ID, map[string]any{"tiles": []string{"apps/x", "apps/a"}}); code != 409 || !strings.Contains(why, "Finance") {
		t.Errorf("allowed without it: %d %s", code, why)
	}
	// …nor as it opens, whatever was approved
	p := auth.Principal{UserID: "bob", Agent: dHolder, AgentSession: h.(string), Via: "delegate", User: &users.User{ID: "bob", Role: users.RoleUser, TermAPI: true, Tiles: bobsLevels()}}
	asked := sessionAskOf([]byte(body))
	if _, _, why := w.s.startStill(p, req, &term.DelegateStart{Provider: "fake", Tiles: []string{"apps/x", "apps/a"}}, asked); !strings.Contains(why, "Finance") {
		t.Errorf("opened without it: %q", why)
	}
	if _, _, why := w.s.startStill(p, req, &term.DelegateStart{Provider: "fake", Tiles: req.Tiles}, asked); why != "" {
		t.Errorf("opened with it: %q", why)
	}
}

// A resume picks no coding agent: each of its tiles is still asked, as it is
// filed and as it is allowed.
func TestAResumesTilesAreAsked(t *testing.T) {
	w := newSetWorld(t)
	s := w.start(w.agent, "Goal: x.", []string{"apps/x", "apps/a"}, nil)
	waitIdle(t, w.dWorld, s.ID)
	w.s.Term.Kill(s.ID)
	gone(t, w.dWorld, s.ID)
	body := `{"cwd":"apps/x","kind":"agent","resume":"` + s.ID + `","prompt":"Go on."}`
	keep := func(harness string) { w.policy.set(func(*dPolicy) { w.rules.keepsOut["apps/a"] = harness }) }
	keep("fake")
	if rec := w.fileRaw(w.agent, severalStart, body); rec.Code != 403 {
		t.Errorf("its coding agent is kept out of the second tile: %d %s", rec.Code, rec.Body.String())
	}
	keep("")
	req := w.ask(w.agent, "POST", severalStart, body)
	l := bobsLevels()
	l["apps/a"] = users.LevelRead
	w.levels(l)
	if code, why := w.allow(req.ID, nil); code != 409 || !strings.Contains(why, "apps/a") {
		t.Errorf("his terminal on the second tile went: %d %s", code, why)
	}
	w.levels(bobsLevels())
	w.policy.set(func(d *dPolicy) { d.deny["apps/a"] = errors.New("its org keeps workspace agents out") })
	if code, why := w.allow(req.ID, nil); code != 409 || !strings.Contains(why, "keeps workspace agents out") {
		t.Errorf("the second tile's org turned agents away: %d %s", code, why)
	}
}

// A start on several tiles that failed to open is tried again as it is
// allowed: by a client that shows each tile, on the ones left ticked.
func TestTryingAnotherTimeOnSeveral(t *testing.T) {
	w := newSetWorld(t)
	body := w.body("Goal: x.", []string{"apps/x", "apps/a", "apps/b"})
	req := w.askKnows(w.agent, "POST", severalStart, body, "retry")
	if code, why := w.allow(req.ID, nil); code != 200 {
		t.Fatalf("allow: %d %s", code, why)
	}
	bx := w.s.Term.BxPath
	w.s.Term.BxPath = ""
	if rec := w.do(w.full, "POST", severalStart, body, w.agent, header(HeaderTicket, req.ID)); !strings.Contains(rec.Body.String(), `"refusal":"start-failed"`) {
		t.Fatalf("a start that can't open: %d %s", rec.Code, rec.Body.String())
	}
	w.s.Term.BxPath = bx
	again := func(more string) (int, string) {
		rec := w.do(w.full, "POST", "/api/xbin/delegate/requests/"+req.ID+"/retry", w.seen("bob", req.ID, more), w.person)
		return rec.Code, rec.Body.String()
	}
	if code, why := again(`{"knows":["continue"]}`); code != 409 || !strings.Contains(why, `"review":true`) {
		t.Errorf("by a client that can't show them: %d %s", code, why)
	}
	if code, why := again(`{"knows":["continue","tiles"],"tiles":["apps/a"]}`); code != 400 {
		t.Errorf("without the tile it starts in: %d %s", code, why)
	}
	if code, why := again(`{"knows":["continue","tiles"],"tiles":["apps/x","apps/b"]}`); code != 200 {
		t.Fatalf("on two of them: %d %s", code, why)
	}
	rec := w.do(w.full, "POST", severalStart, body, w.agent, header(HeaderTicket, req.ID))
	if rec.Code != 200 || !slices.Equal(decode[opened](t, rec).Tiles, []string{"apps/x", "apps/b"}) {
		t.Fatalf("the start, tried again: %d %s", rec.Code, rec.Body.String())
	}
	if got, _ := w.store.Request("bob", req.ID); !slices.Equal(got.Tiles, []string{"apps/x", "apps/b"}) {
		t.Errorf("the request is on %v", got.Tiles)
	}
}
