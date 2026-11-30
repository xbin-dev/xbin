package server

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/delegation"
)

// covers D269 — a person denies a request with words for their agent: the
// note is kept with the decision (plain text, bounded), readable by the
// person and the agent that filed it, and the person's log says "with a
// note" without its text. Allow never carries one.
func TestDenyWithANote(t *testing.T) {
	w := delegateWorld(t)
	alice, person := delegateCred("d-alice"), w.cookie("alice")
	ask := func() delegation.Request {
		return w.ask(alice, "POST", "/api/apps/x/notes", `{"text":"hello"}`)
	}
	deny := func(id, body string) (int, string) {
		rec := w.do(w.full, "POST", "/api/xbin/delegate/requests/"+id+"/deny", body, person)
		return rec.Code, rec.Body.String()
	}
	if !slices.Contains(approveTakes, "deny-note") {
		t.Fatalf("takes doesn't say a deny takes a note: %v", approveTakes)
	}
	req := ask()
	note := "Not this one: use the staging tile,\nand keep the old notes."
	if c, b := deny(req.ID, `{"note":`+noteJSON(note)+`}`); c != 200 {
		t.Fatalf("deny with a note: %d %s", c, b)
	}
	got, _ := w.store.Request("alice", req.ID)
	if got.State != delegation.Denied || got.Note != note {
		t.Fatalf("stored: %s %q", got.State, got.Note)
	}
	// the agent that filed it reads it (it is what its person said about that request)
	rec := w.do(w.full, "GET", "/api/xbin/delegate/requests/"+req.ID, "", alice)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"note":"Not this one: use the staging tile,\nand keep the old notes."`) {
		t.Fatalf("the agent's read: %d %s", rec.Code, rec.Body.String())
	}
	// the log: "with a note", never its text
	log := w.do(w.full, "GET", "/api/xbin/delegate/audit", "", person).Body.String()
	if !strings.Contains(log, `"class":"decision:denied"`) || !strings.Contains(log, `"note":true`) || strings.Contains(log, "staging tile") {
		t.Fatalf("the log: %s", log)
	}
	// bounds: plain text, at most maxNote bytes, a denial's only
	for _, bad := range []string{`{"note":` + noteJSON(strings.Repeat("x", maxNote+1)) + `}`, `{"note":"a\u0007b"}`, `{"note":"   "}`} {
		r := ask()
		if c, b := deny(r.ID, bad); c != 400 {
			t.Errorf("%.40s…: %d %s", bad, c, b)
		}
		if got, _ := w.store.Request("alice", r.ID); got.State != delegation.Pending {
			t.Errorf("%.40s…: decided anyway (%s)", bad, got.State)
		}
	}
	r := ask()
	if rec := w.do(w.full, "POST", "/api/xbin/delegate/requests/"+r.ID+"/approve", `{"grant":"once","note":"go"}`, person); rec.Code != 400 {
		t.Fatalf("an approval with a note: %d %s", rec.Code, rec.Body.String())
	}
	// the agent can't deny its own request with words in its person's name
	if rec := w.do(w.full, "POST", "/api/xbin/delegate/requests/"+r.ID+"/deny", `{"note":"x"}`, alice); rec.Code < 400 {
		t.Fatalf("the agent denied with a note: %d", rec.Code)
	}
	// a plain deny is as before: no note
	if c, b := deny(r.ID, ``); c != 200 {
		t.Fatalf("plain deny: %d %s", c, b)
	}
	if got, _ := w.store.Request("alice", r.ID); got.Note != "" {
		t.Fatalf("a plain deny kept a note: %q", got.Note)
	}
}

// covers D269 — a proposal rejected with words: the note on the set, the
// log says so; another person's request to an admin takes none.
func TestRejectChangeSetWithANote(t *testing.T) {
	w := delegateWorld(t)
	person := w.cookie("alice")
	cs, err := w.store.NewChangeSet(delegation.ChangeSet{User: "alice", Agent: dHolder, Title: "a plan", Plan: true,
		Items: []delegation.ChangeItem{{ChangeOp: delegation.ChangeOp{Kind: "grant.add"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if rec := w.do(w.full, "POST", "/api/xbin/delegate/changesets/"+cs.ID+"/reject", `{"note":"Make the tile mine, not the org's."}`, person); rec.Code != 200 {
		t.Fatalf("reject with a note: %d %s", rec.Code, rec.Body.String())
	}
	got, _ := w.store.ChangeSet("alice", cs.ID)
	if got.State != delegation.SetRejected || got.Note != "Make the tile mine, not the org's." {
		t.Fatalf("stored: %s %q", got.State, got.Note)
	}
	log := w.do(w.full, "GET", "/api/xbin/delegate/audit", "", person).Body.String()
	if !strings.Contains(log, `"class":"decision:rejected"`) || !strings.Contains(log, `"note":true`) || strings.Contains(log, "mine, not") {
		t.Fatalf("the log: %s", log)
	}
	asked, err := w.store.NewChangeSet(delegation.ChangeSet{User: "alice", Agent: dHolder, Title: "bob asks", From: "bob",
		Items: []delegation.ChangeItem{{ChangeOp: delegation.ChangeOp{Kind: "grant.add"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if rec := w.do(w.full, "POST", "/api/xbin/delegate/changesets/"+asked.ID+"/reject", `{"note":"no"}`, person); rec.Code != 400 {
		t.Fatalf("a note on another person's request: %d %s", rec.Code, rec.Body.String())
	}
}

// A plain Reject — a plan's or admin changes', from xbin's chrome, with no
// note and not from a notification — is in the person's log like every
// deny: who (the person), when, which set and whose agent proposed it;
// an admin's Decline of another person's request too, saying whose. Never
// a note's words.
func TestEveryRejectIsLogged(t *testing.T) {
	w := delegateWorld(t)
	person := w.cookie("alice")
	set := func(from string) delegation.ChangeSet {
		cs, err := w.store.NewChangeSet(delegation.ChangeSet{User: "alice", Agent: dHolder, Title: "a plan", Plan: true, From: from,
			Items: []delegation.ChangeItem{{ChangeOp: delegation.ChangeOp{Kind: "grant.add"}}}})
		if err != nil {
			t.Fatal(err)
		}
		return cs
	}
	type row struct {
		Class, Ticket, Agent, From, Method, Path string
		Note                                     bool
		TS                                       string `json:"ts"`
	}
	logged := func(id string) []row {
		var out struct{ Calls []row }
		_ = json.Unmarshal(w.do(w.full, "GET", "/api/xbin/delegate/audit", "", person).Body.Bytes(), &out)
		return slices.DeleteFunc(out.Calls, func(r row) bool { return r.Ticket != id })
	}
	plain, asked := set(""), set("bob")
	for _, c := range []struct {
		cs   delegation.ChangeSet
		body string
	}{{plain, ""}, {asked, "{}"}} {
		if rec := w.do(w.full, "POST", "/api/xbin/delegate/changesets/"+c.cs.ID+"/reject", c.body, person); rec.Code != 200 {
			t.Fatalf("reject %s: %d %s", c.cs.ID, rec.Code, rec.Body.String())
		}
		rows := logged(c.cs.ID)
		if len(rows) != 1 || rows[0].Class != "decision:rejected" || rows[0].Note || rows[0].Agent != dHolder || rows[0].TS == "" ||
			rows[0].Path != "/api/xbin/delegate/changesets/"+c.cs.ID+"/reject" || rows[0].From != c.cs.From {
			t.Fatalf("the log of a plain reject of %s (from %q): %+v", c.cs.ID, c.cs.From, rows)
		}
	}
	// a refused reject (decided already) writes nothing
	if rec := w.do(w.full, "POST", "/api/xbin/delegate/changesets/"+plain.ID+"/reject", "", person); rec.Code != 409 {
		t.Fatalf("a second reject: %d %s", rec.Code, rec.Body.String())
	}
	if rows := logged(plain.ID); len(rows) != 1 {
		t.Fatalf("a refused reject was logged: %+v", rows)
	}
}

func noteJSON(s string) string { b, _ := json.Marshal(s); return string(b) }
