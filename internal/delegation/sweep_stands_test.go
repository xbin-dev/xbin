package delegation

import (
	"errors"
	"os"
	"strings"
	"testing"
)

// A ticket a standing approval allowed is good only while that approval
// stands, judged where it is redeemed — so taking the approval back holds
// even when its tickets could not be voided (a write that failed), and an
// approvals file nobody can read allows nothing.
func TestSweptTicketNeedsItsApproval(t *testing.T) {
	s, _ := testStore(t)
	d := fileCall(t, s, "xbin/agent", "apps/mail", "POST", "/api/apps/mail/send", nil)
	kept := fileCall(t, s, "xbin/agent", "apps/mail", "POST", "/api/apps/mail/send", nil)
	unread := fileCall(t, s, "xbin/agent", "apps/mail", "POST", "/api/apps/mail/send", nil)
	_, ap, swept, err := s.DecideAll("bob", d.ID, Decision{Grant: GrantAlways, Scope: ScopeCall, Via: "session"})
	if err != nil || len(swept) != 2 {
		t.Fatalf("%d swept, %v", len(swept), err)
	}
	redeem := func(id string) error {
		_, err := s.Redeem("bob", id, "POST", "/api/apps/mail/send", "apps/mail", "application/json", nil)
		return err
	}
	voidedWords := func(err error) {
		t.Helper()
		var re *RedeemError
		if !errors.As(err, &re) || re.Reason != ReasonVoided || !strings.Contains(re.Msg, "standing approval that no longer stands") {
			t.Fatalf("refused as %v, want the voided reason in the standing approval's words", err)
		}
	}

	// the approvals can't be read: nothing redeems under one of them
	apsFile := s.userFile("bob", "approvals.json")
	aps, err := os.ReadFile(apsFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(apsFile, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	voidedWords(redeem(unread.ID))
	if err := os.WriteFile(apsFile, aps, 0o600); err != nil {
		t.Fatal(err)
	}

	// the revoke can't void the tickets (the requests can't be read): the
	// approval still goes, the failure is said …
	reqFile := s.userFile("bob", "requests.json")
	reqs, err := os.ReadFile(reqFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(reqFile, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, found, err := s.RevokeApproval("bob", ap.ID); !found || err == nil {
		t.Fatalf("revoke with unreadable requests: found %v, err %v — want the approval gone and the failure said", found, err)
	}
	if _, ok := s.Covers("bob", "apps/mail", "POST", "/api/apps/mail/send"); ok {
		t.Fatal("the approval still covers after its revoke")
	}
	// … and the tickets it had allowed, still marked approved on disk, are
	// no tickets: their approval no longer stands
	if err := os.WriteFile(reqFile, reqs, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{kept.ID, unread.ID} {
		if r, _ := s.Request("bob", id); r.State != Approved {
			t.Fatalf("the test's premise: %s is %s on disk, want approved (never voided)", id, r.State)
		}
		voidedWords(redeem(id))
	}
}

// A ticket voided with its approval says so in the approval's words, not
// as one voided by a stop.
func TestVoidedWithItsApprovalSaysSo(t *testing.T) {
	s, _ := testStore(t)
	d := fileCall(t, s, "xbin/agent", "apps/mail", "POST", "/api/apps/mail/send", nil)
	w := fileCall(t, s, "xbin/agent", "apps/mail", "POST", "/api/apps/mail/send", nil)
	_, ap, _, err := s.DecideAll("bob", d.ID, Decision{Grant: GrantAlways, Scope: ScopeCall, Via: "session"})
	if err != nil {
		t.Fatal(err)
	}
	if voided, _, err := s.RevokeApproval("bob", ap.ID); err != nil || ids(voided) != w.ID {
		t.Fatalf("voided %q (%v)", ids(voided), err)
	}
	_, err = s.Redeem("bob", w.ID, "POST", "/api/apps/mail/send", "apps/mail", "application/json", nil)
	var re *RedeemError
	if !errors.As(err, &re) || re.Reason != ReasonVoided || !strings.Contains(re.Msg, "standing approval") || strings.Contains(re.Msg, "paused or stopped") {
		t.Fatalf("a ticket voided with its approval: %v", err)
	}
	// one voided by a stop keeps its own words
	o := fileCall(t, s, "xbin/agent", "apps/mail", "POST", "/api/apps/mail/other", nil)
	if _, _, err := s.DecideAs("bob", o.ID, Decision{Grant: GrantOnce, Via: "session"}); err != nil {
		t.Fatal(err)
	}
	// (two go: this one, and the request the person answered "always" on —
	// their own approval of that call, which the revoke rightly left)
	if n, err := s.VoidTickets("bob"); err != nil || n != 2 {
		t.Fatalf("voided %d (%v)", n, err)
	}
	_, err = s.Redeem("bob", o.ID, "POST", "/api/apps/mail/other", "apps/mail", "application/json", nil)
	if !errors.As(err, &re) || re.Reason != ReasonVoided || !strings.Contains(re.Msg, "paused or stopped") {
		t.Fatalf("a ticket voided by a stop: %v", err)
	}
}
