package server

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/util"
)

// replace files a request as the agent that replaces old; the answer as it came.
func (w *dWorld) replace(agent cred, old, method, path, body string) (int, string) {
	w.t.Helper()
	in, _ := json.Marshal(map[string]string{"method": method, "path": path, "body": body, "summary": "the agent's words", "replaces": old})
	rec := w.do(w.full, "POST", "/api/xbin/delegate/requests", string(in), agent)
	return rec.Code, rec.Body.String()
}

// otherHolder seals a second holder that acts for bob: a request it files
// is bob's, and not his workspace agent's.
func (w *dWorld) otherHolder() cred {
	w.t.Helper()
	const other = "xbin/other-agent"
	w.t.Cleanup(auth.TestSealDelegate(other))
	w.s.Auth.RegisterInstancePartition("o-bob", other, "", util.UserPartition("bob"), "uid-bob")
	h, err := w.store.NewAgentSession("bob", other, nil, "local/test")
	if err != nil {
		w.t.Fatal(err)
	}
	testHandles.Store("o-bob", h.ID)
	return delegateCred("o-bob")
}

// The agent replaces what waits for its person (D265): one step — the new
// request names the old in xbind's words, the old is withdrawn, the
// person's list holds the new one only, the old one's notification is taken
// back and the log says it was replaced. An approved ticket of the old
// content dies with it. A decided one is never replaced (409, what became
// of it, nothing filed); neither is one of another person's, another
// agent's, or none (404).
func TestDelegateReplaceRequest(t *testing.T) {
	w, l := pushWorld(t)
	bob, person := delegateCred("d-bob"), w.cookie("bob")
	old := w.ask(bob, "POST", "/api/apps/x/a", `{"n":1}`)
	code, body := w.replace(bob, old.ID, "POST", "/api/apps/x/a", `{"n":2}`)
	if code != 200 {
		t.Fatalf("replace: %d %s", code, body)
	}
	var nw delegation.Request
	_ = json.Unmarshal([]byte(body), &nw)
	if nw.State != delegation.Pending || nw.Replaces == nil || nw.Replaces.ID != old.ID || nw.Replaces.Line != delegation.ReplacesRequestLine || strings.Contains(body, "the agent's words\",\"line") {
		t.Fatalf("the replacement: %s", body)
	}
	rec := w.do(w.full, "GET", "/api/xbin/delegate/requests", "", person)
	list := decode[struct{ Requests []delegation.Request }](t, rec)
	if len(list.Requests) != 1 || list.Requests[0].ID != nw.ID || list.Requests[0].Replaces == nil {
		t.Fatalf("what waits for bob: %s", rec.Body.String())
	}
	if got, _ := w.store.Request("bob", old.ID); got.State != delegation.Withdrawn || got.ReplacedBy != nw.ID {
		t.Fatalf("the old one: %+v", got)
	}
	pushes, clears := l.snapshot()
	if len(clears) != 1 || clears[0] != "agent-approval:"+old.ID || pushes[len(pushes)-1].Collapse != "agent-approval:"+nw.ID {
		t.Fatalf("notifications: pushes %+v, clears %v", pushes, clears)
	}
	rec = w.do(w.full, "GET", "/api/xbin/delegate/audit", "", person)
	if !strings.Contains(rec.Body.String(), `"method":"DELETE","path":"/api/xbin/delegate/requests/`+old.ID+`"`) || !strings.Contains(rec.Body.String(), `"under":"replaced"`) {
		t.Fatalf("the log of a replacement: %s", rec.Body.String())
	}

	// approved and not used: replaced, and its ticket is dead
	w.approve(person, nw.ID, "once")
	if code, body := w.replace(bob, nw.ID, "POST", "/api/apps/x/a", `{"n":3}`); code != 200 {
		t.Fatalf("replacing an approved request: %d %s", code, body)
	}
	if rec := w.do(w.inv, "POST", "/api/apps/x/a", `{"n":2}`, bob, header(HeaderTicket, nw.ID)); rec.Code != 403 || !strings.Contains(rec.Body.String(), `"reason":"withdrawn"`) {
		t.Fatalf("the replaced ticket: %d %s", rec.Code, rec.Body.String())
	}

	// decided: 409, what became of it — nothing filed, nothing withdrawn
	denied := w.ask(bob, "POST", "/api/apps/x/b", "")
	if rec := w.do(w.full, "POST", "/api/xbin/delegate/requests/"+denied.ID+"/deny", "", person); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	waiting := func() int { p, _ := w.store.Requests("bob", true); return len(p) }
	before := waiting()
	if code, body := w.replace(bob, denied.ID, "POST", "/api/apps/x/b", `{}`); code != 409 || !strings.Contains(body, `"replaces":{"id":"`+denied.ID+`","state":"denied"`) {
		t.Fatalf("replacing a denied request: %d %s", code, body)
	}
	if waiting() != before {
		t.Fatal("a refused replacement filed something")
	}

	// another person's, another agent's, none: no request of this agent's
	alices := w.ask(delegateCred("d-alice"), "POST", "/api/apps/x/a", "")
	theirs := w.ask(w.otherHolder(), "POST", "/api/apps/x/a", "")
	for name, id := range map[string]string{"another person's": alices.ID, "another agent's": theirs.ID, "none": "0123456789abcdef01234567"} {
		if code, body := w.replace(bob, id, "POST", "/api/apps/x/a", ""); code != 404 {
			t.Errorf("replacing %s: %d %s", name, code, body)
		}
		if rec := w.do(w.full, "DELETE", "/api/xbin/delegate/requests/"+id, "", bob); rec.Code != 404 {
			t.Errorf("withdrawing %s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	for user, id := range map[string]string{"alice": alices.ID, "bob": theirs.ID} {
		if got, _ := w.store.Request(user, id); got.State != delegation.Pending {
			t.Fatalf("%s's request after the refusals: %s", user, got.State)
		}
	}
	// the person dismisses any of theirs; withdrawing a decided one says what it is
	if rec := w.do(w.full, "DELETE", "/api/xbin/delegate/requests/"+theirs.ID, "", person); rec.Code != 200 {
		t.Fatalf("the person withdraws another agent's request of theirs: %d %s", rec.Code, rec.Body.String())
	}
	if rec := w.do(w.full, "DELETE", "/api/xbin/delegate/requests/"+denied.ID, "", bob); rec.Code != 409 || !strings.Contains(rec.Body.String(), `"state":"denied"`) {
		t.Fatalf("withdrawing a denied request: %d %s", rec.Code, rec.Body.String())
	}
	// a replacement that isn't one: a bad id
	if code, body := w.replace(bob, "../x", "POST", "/api/apps/x/a", ""); code != 400 {
		t.Fatalf("a malformed id to replace: %d %s", code, body)
	}
}

// A plan the agent changes is a new plan that replaces the old one whole
// (D265): one review waits; a decided plan is never replaced; DELETE
// ?open=1 withdraws only a proposal still waiting — a decided plan with a
// line that waits is left as it is.
func TestDelegateReplacePlan(t *testing.T) {
	w := delegateWorld(t)
	w.s.AgentWorld = fakeWorld{}
	w.s.ChangeSets = planStub{}
	alice := delegateCred("d-alice")
	plan := func(extra string) (int, delegation.ChangeSet, string) {
		rec := w.do(w.full, "POST", "/api/xbin/delegate/plans", `{"title":"t",`+extra+`"items":[{"kind":"agent.start","args":{"tile":"apps/x","brief":"Goal: fix the bug."},"why":"w"}]}`, alice)
		var cs delegation.ChangeSet
		_ = json.Unmarshal(rec.Body.Bytes(), &cs)
		return rec.Code, cs, rec.Body.String()
	}
	_, old, _ := plan("")
	code, nw, body := plan(`"replaces":"` + old.ID + `",`)
	if code != 200 || nw.Replaces == nil || nw.Replaces.ID != old.ID || nw.Replaces.Line != delegation.ReplacesSetLine {
		t.Fatalf("replace a plan: %d %s", code, body)
	}
	sets, _ := w.store.ChangeSets("alice")
	open := 0
	for _, cs := range sets {
		if cs.Open() {
			open++
		}
		if cs.ID == old.ID && (cs.State != delegation.SetWithdrawn || cs.ReplacedBy != nw.ID) {
			t.Fatalf("the old plan: %+v", cs)
		}
	}
	if open != 1 {
		t.Fatalf("%d plans wait", open)
	}
	if code, _, body := plan(`"replaces":"` + old.ID + `",`); code != 409 || !strings.Contains(body, `"state":"withdrawn"`) {
		t.Fatalf("replacing a withdrawn plan: %d %s", code, body)
	}
	if code, _, body := plan(`"replaces":"0123456789abcdef01234567",`); code != 404 {
		t.Fatalf("replacing no plan: %d %s", code, body)
	}
	if code, _, body := plan(`"dryRun":true,"replaces":"` + nw.ID + `",`); code != 400 {
		t.Fatalf("a dry run that replaces: %d %s", code, body)
	}
	// decided: ?open=1 leaves it as it is
	if _, err := w.store.UpdateChangeSet("alice", nw.ID, func(c *delegation.ChangeSet) error { c.State = delegation.SetApplied; return nil }); err != nil {
		t.Fatal(err)
	}
	if rec := w.do(w.full, "DELETE", "/api/xbin/delegate/changesets/"+nw.ID+"?open=1", "", alice); rec.Code != 409 || !strings.Contains(rec.Body.String(), `"state":"applied"`) {
		t.Fatalf("withdrawing a decided plan, only if open: %d %s", rec.Code, rec.Body.String())
	}
	// another person's: none of this agent's
	_, bobs, _ := func() (int, delegation.ChangeSet, string) {
		rec := w.do(w.full, "POST", "/api/xbin/delegate/plans", `{"title":"t","items":[{"kind":"agent.start","args":{"tile":"apps/x","brief":"Goal: x."},"why":"w"}]}`, delegateCred("d-bob"))
		var cs delegation.ChangeSet
		_ = json.Unmarshal(rec.Body.Bytes(), &cs)
		return rec.Code, cs, rec.Body.String()
	}()
	if code, _, body := plan(`"replaces":"` + bobs.ID + `",`); code != 404 {
		t.Fatalf("replacing another person's plan: %d %s", code, body)
	}
	if rec := w.do(w.full, "DELETE", "/api/xbin/delegate/changesets/"+bobs.ID, "", alice); rec.Code != 404 {
		t.Fatalf("withdrawing another person's plan: %d %s", rec.Code, rec.Body.String())
	}
	// still proposed: ?open=1 withdraws it as before
	_, third, _ := plan("")
	if rec := w.do(w.full, "DELETE", "/api/xbin/delegate/changesets/"+third.ID+"?open=1", "", alice); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"state":"withdrawn"`) {
		t.Fatalf("withdrawing a waiting plan: %d %s", rec.Code, rec.Body.String())
	}
}
