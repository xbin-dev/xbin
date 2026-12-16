package server

import (
	"net/http"
	"testing"

	"github.com/xbin-dev/xbin/internal/delegation"
)

// TestNativeActionCredentialDecidesNothing (D350, native/spec/tree.md §14):
// a card's declarative action is sent by the app with the tile's own
// credential — its frame token, minted under the person's own login as the
// app's FrameTokenCache gets it. The app never sends one anywhere but the
// tile's own API (XbinCore NativeAction and web/xb/actions.js refuse every
// /api/xbin/… path, action-vectors.json); this is the second wall: were
// such a credential to reach a route that decides — an approval, a standing
// approval, the agent's switches, a change set, a tile agent's question —
// it is refused there, and nothing is decided. The agent's own page (the
// holder's frame under the login) is refused the same.
func TestNativeActionCredentialDecidesNothing(t *testing.T) {
	w := delegateWorld(t)
	req := w.ask(delegateCred("d-bob"), "POST", "/api/apps/x/thing", `{"n":1}`)
	grant := `{"grant":"always"}`
	deciding := []struct{ method, path, body string }{
		{"POST", "/api/xbin/delegate/requests/" + req.ID + "/approve", grant},
		{"POST", "/api/xbin/delegate/requests/" + req.ID + "/deny", grant},
		{"POST", "/api/xbin/delegate/approvals", grant},
		{"DELETE", "/api/xbin/delegate/approvals/ap1", grant},
		// resuming the agent and letting it change what admins change (the
		// agent's page may only pause it)
		{"PUT", "/api/xbin/delegate/state", `{"paused":false,"adminChanges":true}`},
		{"PUT", "/api/xbin/delegate/workspace", `{"enabled":true}`},
		{"POST", "/api/xbin/delegate/changesets/cs1/approve", grant},
		{"POST", "/api/xbin/delegate/changesets/cs1/reject", grant},
		{"POST", "/api/xbin/delegate/changesets/cs1/undo", grant},
	}
	creds := []struct {
		name string
		cred cred
	}{
		{"a card's action: apps/x's frame under bob's login", w.loginFrame("apps/x", "bob")},
		{"apps/x's frame (no login behind it)", w.frame("apps/x", "bob")},
		{"the agent's own page (its frame under bob's login)", w.loginFrame(dHolder, "bob")},
	}
	for _, c := range creds {
		for _, d := range deciding {
			rec := w.do(w.full, d.method, d.path, d.body, c.cred)
			if rec.Code != http.StatusForbidden {
				t.Errorf("%s: %s %s → %d %s, want 403", c.name, d.method, d.path, rec.Code, rec.Body.String())
			}
		}
	}
	got, ok := w.store.Request("bob", req.ID)
	if !ok || got.State != delegation.Pending {
		t.Fatalf("the request was decided: %+v", got)
	}
	if as, _ := w.store.Approvals("bob"); len(as) != 0 {
		t.Fatalf("a standing approval appeared: %+v", as)
	}
	// the person's own session still decides (the wall is the credential, not the route)
	if rec := w.do(w.full, "POST", "/api/xbin/delegate/requests/"+req.ID+"/deny", `{}`, w.cookie("bob")); rec.Code != http.StatusOK {
		t.Fatalf("bob's own deny: %d %s", rec.Code, rec.Body.String())
	}
}
