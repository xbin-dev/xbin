package delegation

import (
	"encoding/json"
	"errors"
	"testing"
)

const (
	wsAgent    = "xbin/wsagent"
	otherAgent = "xbin/other"
)

// A request replaced by its agent (D265): one step under the person's lock
// — the old one withdrawn, the new one filed saying what it replaces in
// xbind's words — so a reader never sees both waiting; a replacement at
// the pending cap fits (the old one makes room); an approved ticket of the
// old content is dead; what is decided, another agent's, another person's
// or unknown is never replaced, and nothing is filed then.
func TestReplaceRequest(t *testing.T) {
	s, _ := testStore(t)
	call := func(agent string) Request {
		return Request{User: "bob", Agent: agent, Kind: KindCall, Method: "POST", Target: "/api/apps/x/a", Tile: "apps/x"}
	}
	old, err := s.NewRequest(call(wsAgent), []byte(`{"n":1}`))
	if err != nil {
		t.Fatal(err)
	}
	in := call(wsAgent)
	in.Replaces, in.ReplacedBy = &Replacement{ID: old.ID, Line: "the agent's words", Created: old.Created.AddDate(-1, 0, 0)}, "forged"
	nw, err := s.NewRequest(in, []byte(`{"n":2}`))
	if err != nil {
		t.Fatal(err)
	}
	if nw.State != Pending || nw.Replaces == nil || nw.Replaces.ID != old.ID || nw.Replaces.Line != ReplacesRequestLine || !nw.Replaces.Created.Equal(old.Created) || nw.ReplacedBy != "" {
		t.Fatalf("the replacement: %+v %+v", nw, nw.Replaces)
	}
	if got, _ := s.Request("bob", old.ID); got.State != Withdrawn || got.ReplacedBy != nw.ID || got.Body != "" || got.Decided.IsZero() || got.WithdrawnBy != "" {
		t.Fatalf("the replaced one: %+v", got)
	}
	if pend, _ := s.Requests("bob", true); len(pend) != 1 || pend[0].ID != nw.ID {
		t.Fatalf("waiting: %+v", pend)
	}

	// at the pending cap a replacement fits: the old one makes room
	for i := 1; i < MaxPending; i++ {
		if _, err := s.NewRequest(call(wsAgent), nil); err != nil {
			t.Fatal(i, err)
		}
	}
	if _, err := s.NewRequest(call(wsAgent), nil); !errors.Is(err, ErrTooMany) {
		t.Fatalf("past the cap: %v", err)
	}
	in = call(wsAgent)
	in.Replaces = &Replacement{ID: nw.ID}
	third, err := s.NewRequest(in, nil)
	if err != nil {
		t.Fatalf("a replacement at the cap: %v", err)
	}
	if pend, _ := s.Requests("bob", true); len(pend) != MaxPending {
		t.Fatalf("%d waiting after a replacement at the cap", len(pend))
	}

	// an approved ticket of the old content is dead once it is replaced
	if _, _, err := s.Decide("bob", third.ID, GrantOnce, "", "session"); err != nil {
		t.Fatal(err)
	}
	in = call(wsAgent)
	in.Replaces = &Replacement{ID: third.ID}
	if _, err := s.NewRequest(in, nil); err != nil {
		t.Fatalf("replacing an approved, unused ticket: %v", err)
	}
	var re *RedeemError
	if _, err := s.Redeem("bob", third.ID, "POST", "/api/apps/x/a", "apps/x", "", nil); !errors.As(err, &re) || re.Reason != ReasonWithdrawn {
		t.Fatalf("the replaced ticket redeemed: %v", err)
	}

	// decided: nothing filed, and the error says what became of it
	if _, err := s.WithdrawPending("bob"); err != nil {
		t.Fatal(err)
	}
	pending := func() int { p, _ := s.Requests("bob", true); return len(p) }
	before := pending()
	denied := mustPending(t, s, call(wsAgent))
	if _, _, err := s.Decide("bob", denied.ID, "", "", "session"); err != nil {
		t.Fatal(err)
	}
	in = call(wsAgent)
	in.Replaces = &Replacement{ID: denied.ID}
	var ne *NotOpenError
	if _, err := s.NewRequest(in, nil); !errors.Is(err, ErrNotPending) || !errors.As(err, &ne) || ne.State != Denied || ne.ID != denied.ID {
		t.Fatalf("replacing a denied request: %v", err)
	}
	if pending() != before {
		t.Fatal("a refused replacement filed something")
	}

	// another agent's, another person's, an unknown id: none of this agent's to replace
	theirs := mustPending(t, s, call(otherAgent))
	alices := mustPending(t, s, Request{User: "alice", Agent: wsAgent, Kind: KindCall, Method: "POST", Target: "/api/apps/x/a", Tile: "apps/x"})
	for name, id := range map[string]string{"another agent's": theirs.ID, "another person's": alices.ID, "unknown": "0123456789abcdef01234567"} {
		in = call(wsAgent)
		in.Replaces = &Replacement{ID: id}
		if _, err := s.NewRequest(in, nil); !errors.Is(err, ErrNoRequest) {
			t.Errorf("replacing %s: %v", name, err)
		}
	}
	if got, _ := s.Request("bob", theirs.ID); got.State != Pending {
		t.Fatalf("another agent's request after a refused replacement: %s", got.State)
	}

	// withdrawing: an agent only its own; the person any of theirs
	if _, err := s.WithdrawAs("bob", theirs.ID, wsAgent); !errors.Is(err, ErrNoRequest) {
		t.Fatalf("an agent withdraws another agent's request: %v", err)
	}
	if _, err := s.WithdrawAs("alice", theirs.ID, otherAgent); !errors.Is(err, ErrNoRequest) {
		t.Fatalf("withdrawn under another person: %v", err)
	}
	if got, err := s.WithdrawAs("bob", theirs.ID, otherAgent); err != nil || got.State != Withdrawn {
		t.Fatalf("its own agent withdraws it: %+v %v", got, err)
	}
	if got, err := s.WithdrawAs("alice", alices.ID, ""); err != nil || got.State != Withdrawn {
		t.Fatalf("the person withdraws theirs: %+v %v", got, err)
	}
	var no *NotOpenError
	if _, err := s.WithdrawAs("bob", denied.ID, wsAgent); !errors.Is(err, ErrNotPending) || !errors.As(err, &no) || no.State != Denied {
		t.Fatalf("withdrawing a denied request: %v", err)
	}
}

// A start that failed for a reason not the agent's, which its person may
// try again, is still theirs to decide: its agent may withdraw or replace
// it; one that may not be tried again is over.
func TestWithdrawAFailedStart(t *testing.T) {
	s, _ := testStore(t)
	start := Request{User: "bob", Agent: wsAgent, Kind: KindSession, Method: "POST", Target: "/api/xbin/term/sessions", Tile: "apps/x"}
	fail := func(retry bool) Request {
		r := mustPending(t, s, start)
		if _, _, err := s.Decide("bob", r.ID, GrantOnce, "", "session"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Redeem("bob", r.ID, "POST", "/api/xbin/term/sessions", "apps/x", "", nil); err != nil {
			t.Fatal(err)
		}
		if _, err := s.MarkFailed("bob", r.ID, "the sandbox didn't start", retry); err != nil {
			t.Fatal(err)
		}
		return r
	}
	again := fail(true)
	if got, err := s.WithdrawAs("bob", again.ID, wsAgent); err != nil || got.State != Withdrawn {
		t.Fatalf("withdrawing a start its person may try again: %+v %v", got, err)
	}
	over := fail(false)
	if _, err := s.WithdrawAs("bob", over.ID, wsAgent); !errors.Is(err, ErrNotPending) {
		t.Fatalf("withdrawing a start that failed for good: %v", err)
	}
}

// A proposal replaced by its agent: the old one withdrawn, the new one
// saying what it replaces; at the open cap it fits; what is decided, an
// admin's copy of someone's ask, an undo set the person made, another
// agent's and another person's are never replaced.
func TestReplaceChangeSet(t *testing.T) {
	s, _ := testStore(t)
	op := ChangeOp{Kind: "grant.add", Args: json.RawMessage(`{"from":"apps/a","target":"apps/b","role":"reader"}`)}
	set := func(user, agent string) ChangeSet {
		return ChangeSet{User: user, Agent: agent, Title: "t", Plan: true, Items: []ChangeItem{{ChangeOp: op, Line: "xbind's line"}}}
	}
	old, err := s.NewChangeSet(set("bob", wsAgent))
	if err != nil {
		t.Fatal(err)
	}
	in := set("bob", wsAgent)
	in.Replaces, in.ReplacedBy = &Replacement{ID: old.ID, Line: "the agent's words"}, "forged"
	nw, err := s.NewChangeSet(in)
	if err != nil {
		t.Fatal(err)
	}
	if nw.State != SetProposed || nw.Replaces == nil || nw.Replaces.ID != old.ID || nw.Replaces.Line != ReplacesSetLine || nw.ReplacedBy != "" || !nw.Replaces.Created.Equal(old.Created) {
		t.Fatalf("the replacement: %+v", nw)
	}
	if got, _ := s.ChangeSet("bob", old.ID); got.State != SetWithdrawn || got.ReplacedBy != nw.ID || got.Decided.IsZero() {
		t.Fatalf("the replaced one: %+v", got)
	}
	open := func() (n int) {
		sets, _ := s.ChangeSets("bob")
		for _, cs := range sets {
			if cs.Open() {
				n++
			}
		}
		return n
	}
	if open() != 1 {
		t.Fatalf("%d open after a replacement", open())
	}
	for i := 1; i < MaxOpenSets; i++ {
		if _, err := s.NewChangeSet(set("bob", wsAgent)); err != nil {
			t.Fatal(i, err)
		}
	}
	in = set("bob", wsAgent)
	in.Replaces = &Replacement{ID: nw.ID}
	if _, err := s.NewChangeSet(in); err != nil {
		t.Fatalf("a replacement at the open cap: %v", err)
	}
	// decided: refused, with what became of it
	rejected, _ := s.NewChangeSet(set("carol", wsAgent))
	if _, err := s.UpdateChangeSet("carol", rejected.ID, func(c *ChangeSet) error { c.State = SetRejected; return nil }); err != nil {
		t.Fatal(err)
	}
	in = set("carol", wsAgent)
	in.Replaces = &Replacement{ID: rejected.ID}
	var ne *NotOpenError
	if _, err := s.NewChangeSet(in); !errors.Is(err, ErrSetNotOpen) || !errors.As(err, &ne) || ne.State != SetRejected {
		t.Fatalf("replacing a rejected set: %v", err)
	}
	ask := set("carol", wsAgent)
	ask.From, ask.AskOf, ask.AskID = "dave", "x", "y"
	asked, _ := s.NewChangeSet(ask)
	undo, _ := s.NewChangeSet(set("carol", ""))
	theirs, _ := s.NewChangeSet(set("carol", otherAgent))
	alices, _ := s.NewChangeSet(set("alice", wsAgent))
	for name, id := range map[string]string{"an admin's copy of an ask": asked.ID, "an undo set": undo.ID, "another agent's": theirs.ID, "another person's": alices.ID, "unknown": "0123456789abcdef01234567"} {
		in = set("carol", wsAgent)
		in.Replaces = &Replacement{ID: id}
		if _, err := s.NewChangeSet(in); !errors.Is(err, ErrNoChangeSet) {
			t.Errorf("replacing %s: %v", name, err)
		}
	}
	if got, _ := s.ChangeSet("carol", theirs.ID); got.State != SetProposed {
		t.Fatalf("another agent's set after a refused replacement: %s", got.State)
	}
}

func mustPending(t *testing.T, s *Store, r Request) Request {
	t.Helper()
	out, err := s.NewRequest(r, nil)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
