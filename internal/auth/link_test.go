package auth

import (
	"net/http/httptest"
	"testing"
	"time"
)

func cookieOK(a *Auth, sid string) bool {
	r := httptest.NewRequest("GET", "/x", nil)
	r.AddCookie(cookieFor(sid))
	_, ok := a.FromRequest(r)
	return ok
}

// A session the sign-in link opened is the link's own: rotating the owner
// token ends it at once, with the frame tokens of the tiles it opened — a
// tile's frame never shows the cookie, so nothing but ending the session
// itself would stop it. A session of the same account opened another way
// is not touched.
func TestLinkSessionEndsWithTheToken(t *testing.T) {
	a := bindingAuth(t)
	linked := a.NewLinkSession("alice", "10.0.0.1")
	own := a.NewSession("alice", "10.0.0.2") // her password, SSO, a device
	p := principalOf(t, a, linked, "")
	if p.UserID != "alice" || p.Via != "session" || p.Owner {
		t.Fatalf("a link session is the account's session: %+v", p)
	}
	if !a.OpenedByLink(p) || a.OpenedByLink(principalOf(t, a, own, "")) {
		t.Fatal("OpenedByLink: the link's session, and only it")
	}
	frame := a.MintFrameTokenFor(p, "apps/x", 15*time.Minute)
	if fp := framePrincipalOf(t, a, frame); !a.OpenedByLink(fp) {
		t.Fatalf("a tile's frame under a link session is the link's too: %+v", fp)
	}
	ownFrame := a.MintFrameTokenFor(principalOf(t, a, own, ""), "apps/x", 15*time.Minute)
	if !a.LinkSessionOf(linked, "alice") || a.LinkSessionOf(own, "alice") || a.LinkSessionOf(linked, "bob") || a.LinkSessionOf("nope", "alice") {
		t.Fatal("LinkSessionOf: a live link session of that account, nothing else")
	}

	if _, err := a.RotateOwnerToken(); err != nil {
		t.Fatal(err)
	}
	if cookieOK(a, linked) {
		t.Fatal("a link session outlived the token it came from")
	}
	if frameOK(a, frame) {
		t.Fatal("a tile's frame token outlived the link session it was opened under — without ever showing the cookie")
	}
	if a.LinkSessionOf(linked, "alice") {
		t.Fatal("LinkSessionOf answers for an ended session")
	}
	if !cookieOK(a, own) || !frameOK(a, ownFrame) {
		t.Fatal("a session the account opened itself ended with the token")
	}
	// a link session opened under the new token lives
	if again := a.NewLinkSession("alice", ""); !cookieOK(a, again) {
		t.Fatal("a link session of the new token is refused")
	}
}

// Turning token sign-in off ends them too: where it is switched
// (DropLinkSessions), and for a cookie that is shown after.
func TestLinkSessionEndsWithTokenSignIn(t *testing.T) {
	a := bindingAuth(t)
	linked := a.NewLinkSession("alice", "")
	own := a.NewSession("alice", "")
	frame := a.MintFrameTokenFor(principalOf(t, a, linked, ""), "apps/x", 15*time.Minute)
	if err := a.Users.SetTokenLoginDisabled(true); err != nil {
		t.Fatal(err)
	}
	// shown after the switch: refused, even before anything dropped it
	if a.LinkSessionOf(linked, "alice") {
		t.Fatal("LinkSessionOf answers with token sign-in off")
	}
	if n := a.DropLinkSessions(); n != 1 {
		t.Fatalf("DropLinkSessions ended %d sessions, want the one", n)
	}
	if cookieOK(a, linked) || frameOK(a, frame) {
		t.Fatal("a link session or its tile's frame outlived token sign-in")
	}
	if !cookieOK(a, own) {
		t.Fatal("the account's own session ended with token sign-in")
	}

	// the cookie alone, where nothing dropped the session first
	b := bindingAuth(t)
	late := b.NewLinkSession("alice", "")
	if err := b.Users.SetTokenLoginDisabled(true); err != nil {
		t.Fatal(err)
	}
	if cookieOK(b, late) {
		t.Fatal("a link session's cookie authenticates with token sign-in off")
	}
	if err := b.Users.SetTokenLoginDisabled(false); err != nil {
		t.Fatal(err)
	}
	if cookieOK(b, late) {
		t.Fatal("a refused link session came back when token sign-in was turned on again")
	}
}
