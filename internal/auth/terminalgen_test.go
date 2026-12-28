package auth

import (
	"testing"
	"time"
)

// What a terminal or agent session's token mints for its own tile — a frame
// token, its renewals, the document's asset token, a path ticket — works
// while the session runs and not after: another session of the same person
// on the same tile doesn't keep it alive, a login of theirs neither. A
// session without a person (the root token's) mints what ends with the owner
// token too, as before.
func TestWhatASessionMintsEndsWithIt(t *testing.T) {
	for _, tc := range []struct{ name, user string }{{"a person's", "bob"}, {"the root token's", ""}} {
		t.Run(tc.name, func(t *testing.T) {
			a := bindingAuth(t)
			_ = a.NewSession("bob", "") // signed in in a browser all the while
			tok := a.MintTerminal("apps/x", tc.user)
			beside := a.MintTerminal("apps/x", tc.user)
			p := principalOf(t, a, "", tok)
			frame := a.MintFrameTokenFor(p, "apps/x", time.Minute)
			fp, ok := a.FramePrincipal(frame)
			if !ok || fp.UserID != tc.user || fp.Component != "apps/x" {
				t.Fatalf("the session's page: %+v %v", fp, ok)
			}
			renewed := a.MintFrameTokenFor(fp, "apps/x", time.Minute)
			asset := a.MintAssetTokenFor(p, "apps/x")
			ticket, _, err := a.MintPathTicket(fp, "files")
			if err != nil {
				t.Fatal(err)
			}
			works := func() [4]bool {
				_, as := a.VerifyAssetToken(asset)
				_, _, pt := a.VerifyPathTicket(ticket)
				return [4]bool{frameOK(a, frame), frameOK(a, renewed), as, pt}
			}
			if got := works(); got != [4]bool{true, true, true, true} {
				t.Fatalf("while it runs (frame, renewed, asset, ticket): %v", got)
			}
			a.RevokeTerminal(tok)
			if got := works(); got != [4]bool{} {
				t.Fatalf("after it ended (frame, renewed, asset, ticket): %v", got)
			}
			if !frameOK(a, a.MintFrameTokenFor(principalOf(t, a, "", beside), "apps/x", time.Minute)) {
				t.Fatal("the session beside it mints nothing any more")
			}
		})
	}
}

// The two ways a session's token ends without the session: "sign out
// everywhere", and for one without a person the owner token's rotation —
// after which the session, which runs on, mints what works again.
func TestWhatASessionMintsEndsWithItsPersonsCredentials(t *testing.T) {
	a := bindingAuth(t)
	bob := a.MintFrameTokenFor(principalOf(t, a, "", a.MintTerminal("apps/x", "bob")), "apps/x", time.Minute)
	root := principalOf(t, a, "", a.MintTerminal("apps/x", ""))
	owners := a.MintFrameTokenFor(root, "apps/x", time.Minute)
	if !frameOK(a, bob) || !frameOK(a, owners) {
		t.Fatal("fixture: a session's page is refused")
	}
	a.DropUserSessions("bob")
	if frameOK(a, bob) || !frameOK(a, owners) {
		t.Fatal("signing bob out everywhere: his session's page goes, the root token's stays")
	}
	if _, err := a.RotateOwnerToken(); err != nil {
		t.Fatal(err)
	}
	if frameOK(a, owners) {
		t.Fatal("a page the root token's session minted outlived the owner token")
	}
	if !frameOK(a, a.MintFrameTokenFor(root, "apps/x", time.Minute)) {
		t.Fatal("that session, which runs on, mints nothing that works after the rotation")
	}
	if len(a.termRefs) != len(a.terminals) {
		t.Fatalf("%d references for %d tokens", len(a.termRefs), len(a.terminals))
	}
}

// A reference no session has, or one that says it is somebody else's, is
// nobody's generation.
func TestTerminalGenIsCheckedWhole(t *testing.T) {
	a := bindingAuth(t)
	bobs, roots := principalOf(t, a, "", a.MintTerminal("apps/x", "bob")), principalOf(t, a, "", a.MintTerminal("apps/x", ""))
	owner := a.ownerGen()[len("o."):]
	for _, tc := range []struct {
		gen, user string
		want      bool
	}{
		{"x." + bobs.TermRef, "bob", true},
		{"x." + bobs.TermRef, "alice", false},
		{"x." + bobs.TermRef, "", false},
		{"x." + bobs.TermRef + "." + owner, "bob", false},
		{"x." + roots.TermRef + "." + owner, "", true},
		{"x." + roots.TermRef, "", false},
		{"x." + roots.TermRef + ".0011", "", false},
		{"x." + TerminalRef("no such token"), "bob", false},
		{"x.", "bob", false},
		{"x.." + owner, "", false},
	} {
		if _, live := a.genLive(tc.gen, tc.user); live != tc.want {
			t.Errorf("%q for %q: %v, want %v", tc.gen, tc.user, live, tc.want)
		}
	}
}
