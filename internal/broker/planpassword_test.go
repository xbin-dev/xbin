package broker

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/delegation"
)

// D470: by itself a person's tick and Apply are all an admin's change takes,
// whenever they signed in. An admin turns the password on and off, in their own
// session. Whose approval counts, and a deletion's own confirmation, don't
// depend on it.
func TestAdminChangesAskForNoPassword(t *testing.T) {
	w := dangerWorld(t)
	aged := func(user string) func(*http.Request) {
		sid, cred := w.session(user)
		w.a.TestAgeSession(sid, 20*time.Hour, 0)
		return cred
	}
	bob, alice := aged("bob"), aged("alice")
	terminal := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+w.a.MintTerminal("apps/x", "bob")) }
	set := func(on string, c func(*http.Request)) (int, string) {
		return w.do("PUT", "/delegate/workspace", `{"planPassword":`+on+`}`, c)
	}
	for name, c := range map[string]func(*http.Request){"no admin": alice, "an admin's agent": agentOf("bob"), "a program in an admin's terminal": terminal} {
		if code, body := set("false", c); code != 403 || !w.store.Workspace().PlanPassword {
			t.Errorf("%s turned the password off: %d %s", name, code, body)
		}
	}
	if code, body := set("false", bob); code != 200 || !strings.Contains(body, `"planPassword":false`) {
		t.Fatalf("an admin turns it off: %d %s", code, body)
	}

	if code, body := w.do("PUT", "/delegate/state", `{"adminChanges":true}`, bob); code != 200 {
		t.Fatalf("opt in: %d %s", code, body)
	}
	grant := func(target string) string {
		return `[{"kind":"grant.add","args":{"from":"apps/x","target":"` + target + `","role":"reader"}}]`
	}
	approve := func(id, body string, c func(*http.Request)) (int, string) {
		return w.do("POST", "/delegate/changesets/"+id+"/approve", body, c)
	}
	cs := w.propose(t, grant("users/alice/mcp"))
	for name, c := range map[string]func(*http.Request){"the agent": agentOf("bob"), "another person": alice, "a program in his terminal": terminal} {
		if code, _ := approve(cs.ID, `{"items":[1]}`, c); code == 200 || w.set(t, "bob", cs.ID).State != delegation.SetProposed {
			t.Fatalf("%s approved it: %d", name, code)
		}
	}
	if code, body := approve(cs.ID, `{"items":[1]}`, bob); code != 200 || !slices.Contains(w.grants(), "apps/x→users/alice/mcp:reader") {
		t.Fatalf("the admin's own approval: %d %s", code, body)
	}

	// a deletion: still line by line, by its path
	_, _, del := w.dangerPlan(t, "alice", `[{"kind":"tile.delete","args":{"tile":"apps/old"},"why":"it is unused"}]`)
	if code, body := approve(del.ID, `{"items":[1],`+knowsDanger+`}`, alice); code != 409 || !strings.Contains(body, `"confirm"`) {
		t.Fatalf("a deletion without its path: %d %s", code, body)
	}
	if code, body := approve(del.ID, `{"items":[1],`+knowsDanger+`,"confirm":{"1":"apps/old"}}`, alice); code != 200 {
		t.Fatalf("a confirmed deletion: %d %s", code, body)
	}

	// turned on, the next one asks
	if code, body := set("true", bob); code != 200 || !strings.Contains(body, `"planPassword":true`) {
		t.Fatalf("an admin turns it on: %d %s", code, body)
	}
	cs = w.propose(t, grant("users/alice/other"))
	if code, body := approve(cs.ID, `{"items":[1]}`, bob); code != 403 || !strings.Contains(body, `"stepUp":"password"`) {
		t.Fatalf("with the password on: %d %s", code, body)
	}
}
