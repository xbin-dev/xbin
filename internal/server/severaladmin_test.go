package server

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
)

// consolePolicy is the broker's answer for a tile granted xbin:admin.
type consolePolicy struct{ NoopPolicy }

func (consolePolicy) IsAdmin(p auth.Principal) bool { return p.Component == "tiles/admin" }

// Stop in the admin console: its page, which an admin has open, ends
// anybody's session, on one tile or on several, and does nothing else with
// it. Its person is told what they are told of any end of it: the same event
// for both, and the session is among their past ones. Another tile's page
// ends none.
func TestConsoleEndsASession(t *testing.T) {
	w := newSeveralWorld(t)
	w.s.InstallPolicy(consolePolicy{})
	one, _ := w.open("apps/x")
	several, _ := w.open("apps/x", "apps/y", "apps/z")
	pc, _ := w.s.Auth.FromRequest(withCookie("GET", "/", "", w.carol))
	pa, _ := w.s.Auth.FromRequest(withCookie("GET", "/", "", w.alice))
	hers, stop := w.s.Hub.Subscribe(w.s.eventFilter(pc))
	t.Cleanup(stop)
	console := asCaller{page: w.s.Auth.MintFrameTokenFor(pa, "tiles/admin", time.Hour)}
	other := asCaller{page: w.s.Auth.MintFrameTokenFor(pa, "apps/x", time.Hour)}
	ends := map[string]map[string]any{}
	for _, id := range []string{one, several} {
		if code, _, body := w.call(asCaller{cookie: w.carol}, "POST", "/term/sessions/"+id+"/prompt", `{"text":"say hello"}`); code != 200 {
			t.Fatalf("prompt: %d %s", code, body)
		}
		waitTurn(t, w, id)
		if code, _, body := w.call(other, "DELETE", "/term/sessions/"+id, ""); code != 403 {
			t.Errorf("another tile's page, open for an admin, ends it: %d %s", code, body)
		}
		for _, rt := range sessionRoutes(id) {
			if code, _, body := w.call(console, rt[0], rt[1], rt[2]); code != 403 && code != 404 {
				t.Errorf("the console's page: %s %s: %d %s", rt[0], rt[1], code, body)
			}
		}
		if code, _, body := w.call(console, "DELETE", "/term/sessions/"+id, ""); code != 204 {
			t.Fatalf("the console's page ends it: %d %s", code, body)
		}
		for deadline := time.After(15 * time.Second); ends[id] == nil; {
			select {
			case e := <-hers:
				b, _ := json.Marshal(e)
				var got struct {
					Type string
					Data map[string]any
				}
				_ = json.Unmarshal(b, &got)
				if got.Type == "term" && got.Data["id"] == id && got.Data["op"] == "close" {
					ends[id] = got.Data
				}
			case <-deadline:
				t.Fatalf("its person isn't told that %s ended", id)
			}
		}
		if !slices.Contains(ids(w.rows(asCaller{cookie: w.carol}, "/agent/history?cwd=apps/x")), id) {
			t.Errorf("%s is not among her past sessions", id)
		}
	}
	keys := func(m map[string]any) (out []string) {
		for k := range m {
			if k != "tiles" {
				out = append(out, k)
			}
		}
		slices.Sort(out)
		return out
	}
	if a, b := keys(ends[one]), keys(ends[several]); !slices.Equal(a, b) || ends[one]["tiles"] != nil || len(ends[several]["tiles"].([]any)) != 3 {
		t.Errorf("what she is told: %v of the one, %v of the other", ends[one], ends[several])
	}
	if code, _, _ := w.call(console, "DELETE", "/term/sessions/none", ""); code != 404 {
		t.Errorf("a session that isn't there: %d", code)
	}
}
