package server

// covers D441 — what a conversation is told of a start's second tile marks
// it with that tile's orgs, whichever answer says it: the rules it is held
// to afterwards are those of a conversation that read of the tile alone.

import (
	"net/http"
	"slices"
	"strings"
	"testing"
)

// conversation is a new one of bob's, and what it is marked with.
func (w *setWorld) conversation() (cred, func() []string) {
	w.t.Helper()
	h, err := w.store.NewAgentSession("bob", dHolder, nil, "local/test")
	if err != nil {
		w.t.Fatal(err)
	}
	bare := delegateCredBare("d-bob")
	return func(r *http.Request) { bare(r); r.Header.Set(HeaderAgentSession, h.ID) },
		func() []string { now, _ := w.store.AgentSession("bob", dHolder, h.ID); return now.Tainted }
}

func TestASecondTileMarksTheConversation(t *testing.T) {
	w := newSetWorld(t)
	w.s.ChangeSets = planStub{}
	two := w.body("Goal: x.", []string{"apps/x", "apps/mail"}) // (the second is Finance's)
	plan := func(dry string) string {
		return `{"title":"t"` + dry + `,"items":[{"kind":"agent.start","args":{"tile":"apps/x","tiles":["apps/x","apps/mail"],"brief":"Goal: x.","harness":"fake"}}]}`
	}
	filer, _ := w.conversation()
	req := w.ask(filer, "POST", severalStart, two)
	rec := w.do(w.full, "POST", "/api/xbin/delegate/plans", plan(""), filer)
	if rec.Code != 200 {
		t.Fatalf("the plan: %d %s", rec.Code, rec.Body.String())
	}
	set := decode[struct{ ID string }](t, rec).ID
	for what, call := range map[string]func(cred) (int, string){
		"start-defaults": func(c cred) (int, string) {
			r := w.do(w.full, "GET", "/api/xbin/delegate/start-defaults?tile=apps/x&tiles=apps/mail", "", c)
			return r.Code, r.Body.String()
		},
		"a dry run": func(c cred) (int, string) {
			r := w.do(w.full, "POST", severalStart, two, c, header(HeaderDryRun, "1"))
			return r.Code, r.Body.String()
		},
		"a request": func(c cred) (int, string) {
			r := w.fileRaw(c, severalStart, two)
			return r.Code, r.Body.String()
		},
		"a request read by another conversation": func(c cred) (int, string) {
			r := w.do(w.full, "GET", "/api/xbin/delegate/requests/"+req.ID, "", c)
			return r.Code, r.Body.String()
		},
		"a plan's dry run": func(c cred) (int, string) {
			r := w.do(w.full, "POST", "/api/xbin/delegate/plans", plan(`,"dryRun":true`), c)
			return r.Code, r.Body.String()
		},
		"a plan": func(c cred) (int, string) {
			r := w.do(w.full, "POST", "/api/xbin/delegate/plans", plan(""), c)
			return r.Code, r.Body.String()
		},
		"a plan read by another conversation": func(c cred) (int, string) {
			r := w.do(w.full, "GET", "/api/xbin/delegate/changesets/"+set, "", c)
			return r.Code, r.Body.String()
		},
		"the plans listed": func(c cred) (int, string) {
			r := w.do(w.full, "GET", "/api/xbin/delegate/changesets", "", c)
			return r.Code, r.Body.String()
		},
	} {
		c, marked := w.conversation()
		if code, body := call(c); code != 200 || !strings.Contains(body, "apps/mail") && what != "start-defaults" {
			t.Fatalf("%s: %d %s", what, code, body)
		}
		if !slices.Contains(marked(), "fin") {
			t.Errorf("%s says something of Finance's tile and leaves the conversation marked with %v", what, marked())
		}
	}
	// its person's own look at a request marks nobody
	_, marked := w.conversation()
	if r := w.do(w.full, "GET", "/api/xbin/delegate/requests/"+req.ID, "", w.person); r.Code != 200 || len(marked()) != 0 {
		t.Errorf("read by its person: %d, marked %v", r.Code, marked())
	}
}

// A session is given Finance's tile by a conversation that knows of it: what
// it runs on from then is held to Finance's rule by that tile, so the
// conversation may brief it — and not one that is given another tile.
func TestGivingASessionATileOfAnOrgWithARule(t *testing.T) {
	w := newSetWorld(t)
	s := w.start(w.agent, "Goal: x.", []string{"apps/x", "apps/a"}, nil)
	waitIdle(t, w.dWorld, s.ID)
	h, _ := testHandles.Load("d-bob")
	if err := w.store.TaintAgentSession("bob", dHolder, h.(string), []string{"fin"}); err != nil {
		t.Fatal(err)
	}
	req := w.ask(w.agent, "POST", severalStart, w.body("Also this.", []string{"apps/x", "apps/a", "apps/mail"}, "continue", s.ID))
	if c, _ := sessOf(req)["continue"].(map[string]any); c == nil {
		t.Errorf("given Finance's tile it isn't continued: %v", sessOf(req))
	}
	if r := w.fileRaw(w.agent, severalStart, w.body("Also this.", []string{"apps/x", "apps/a", "apps/b"}, "continue", s.ID)); r.Code != 403 || !strings.Contains(r.Body.String(), "holds data of fin") {
		t.Errorf("given another it takes Finance's data: %d %s", r.Code, r.Body.String())
	}
}
