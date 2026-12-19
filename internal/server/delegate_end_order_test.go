package server

import (
	"encoding/json"
	"testing"
)

// covers D321 — an end's answer names who opened each session from the same
// read of xbind's record its permission was judged on: the kill takes the
// session (and its record) out of the manager, here forced to finish before
// the answer is written, and the agent's own session still reads "this
// agent" (before, "person"). The permission can't be the wrong one: a
// session's origin is fixed when it is made, before anyone can list or end
// it; a person's own session is refused without their approval however far
// the teardown of another has gone, and it stays open.
func TestDelegateEndLabelledFromItsPermission(t *testing.T) {
	tw := newTermWorld(t)
	testAfterKill = func(id string) { gone(t, tw.dWorld, id) } // the teardown done before the answer is written
	t.Cleanup(func() { testAfterKill = nil })
	rec := tw.do(tw.full, "POST", "/api/xbin/delegate/term-sessions/end", `{"ids":["`+tw.agent+`"]}`, tw.agentCred)
	if rec.Code != 200 {
		t.Fatalf("ending its own: %d %s", rec.Code, rec.Body.String())
	}
	var out struct{ Ended []endedRow }
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if len(out.Ended) != 1 || out.Ended[0].ID != tw.agent || out.Ended[0].By != "this agent" {
		t.Fatalf("its own session, ended and gone before the answer: %+v", out)
	}
	// the person's own terminal: the permission's read says "person" — refused, still open
	if rec := tw.do(tw.full, "POST", "/api/xbin/delegate/term-sessions/end", `{"ids":["`+tw.shell+`"]}`, tw.agentCred); rec.Code != 403 {
		t.Fatalf("the person's terminal without approval: %d %s", rec.Code, rec.Body.String())
	}
	if _, live := tw.s.Term.Info(tw.shell); !live {
		t.Fatal("the person's terminal was ended without their approval")
	}
}
