package inbox

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
)

func (r *rig) mux() *http.ServeMux {
	m := http.NewServeMux()
	m.HandleFunc("GET /notifications", r.s.APIList)
	m.HandleFunc("GET /notifications/counts", r.s.APICounts)
	m.HandleFunc("POST /notifications/read", r.s.APIState(OpRead))
	m.HandleFunc("POST /notifications/dismiss", r.s.APIState(OpDismiss))
	m.HandleFunc("POST /notifications/restore", r.s.APIState(OpRestore))
	m.HandleFunc("POST /notifications/{id}/read", r.s.APIReadOne)
	m.HandleFunc("GET /notifications/prefs", r.s.APIPrefs)
	m.HandleFunc("PUT /notifications/prefs", r.s.APISetPrefs)
	return m
}

func call(m http.Handler, p auth.Principal, method, path string, body any) (int, map[string]any) {
	var b []byte
	if body != nil {
		b, _ = json.Marshal(body)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(b))
	req = req.WithContext(auth.WithPrincipal(req.Context(), p))
	rec := httptest.NewRecorder()
	m.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

var (
	pAlice      = auth.Principal{UserID: "alice", Via: "session"}
	pAlicePhone = auth.Principal{UserID: "alice", Via: "device", DeviceID: "ph-1"}
	pBob        = auth.Principal{UserID: "bob", Via: "session"}
	pAdmin      = auth.Principal{UserID: "root-admin", Via: "session", Role: "admin"}
	pRoot       = auth.Principal{Owner: true, Via: "bearer"}
)

// Who may read and change whose rows: only the person — in their own
// session, app or device, or the root token for its own ("owner"). A tile's
// credential (even one acting for the person), an admin, view-as and the
// person's workspace agent can't, and an admin has no route into anyone's.
func TestRoutesOnlyThePerson(t *testing.T) {
	r := newStore(t, nil)
	m := r.mux()
	a := r.add(Note{User: "alice", Title: "for alice"})
	r.add(Note{User: OwnerUser, Title: "for the root token"})
	refused := map[string]auth.Principal{
		"alice's tile frame":        {UserID: "alice", Component: "apps/cal", Via: "frame"},
		"alice's terminal":          {UserID: "alice", Component: "apps/cal", Via: "terminal"},
		"a tile backend":            {Component: "apps/cal", Via: "instance"},
		"an admin viewing as alice": {UserID: "alice", Impersonator: "root-admin", Via: "session"},
		"a preview of alice":        {UserID: "alice", Impersonator: auth.PreviewViewer, Via: "session"},
		"alice's workspace agent":   {UserID: "alice", Agent: "xbin/agent", Via: "delegate"},
		"nobody":                    {},
	}
	routes := []struct{ method, path string }{
		{"GET", "/notifications"}, {"GET", "/notifications/counts"}, {"POST", "/notifications/read"},
		{"POST", "/notifications/" + a.ID + "/read"}, {"GET", "/notifications/prefs"}, {"PUT", "/notifications/prefs"},
	}
	for name, p := range refused {
		for _, rt := range routes {
			if code, out := call(m, p, rt.method, rt.path, map[string]any{"all": true}); code != 403 {
				t.Errorf("%s %s %s: %d %v", name, rt.method, rt.path, code, out)
			}
		}
	}
	// bob and an admin see their own (empty) inbox, and can't touch alice's row
	for _, p := range []auth.Principal{pBob, pAdmin} {
		if code, out := call(m, p, "GET", "/notifications?view=all", nil); code != 200 || len(out["items"].([]any)) != 0 {
			t.Fatalf("%s's list: %d %v", p.UserID, code, out)
		}
		if code, _ := call(m, p, "POST", "/notifications/"+a.ID+"/read", nil); code != 404 {
			t.Fatalf("%s opened alice's row: %d", p.UserID, code)
		}
		if code, out := call(m, p, "POST", "/notifications/dismiss", map[string]any{"ids": []string{a.ID}}); code != 200 || out["changed"].(float64) != 0 {
			t.Fatalf("%s dismissed alice's row: %d %v", p.UserID, code, out)
		}
	}
	if got := r.row("alice", a.ID); got.State != Unread {
		t.Fatalf("alice's row changed: %+v", got)
	}
	// alice reads hers; the root token its own
	if code, out := call(m, pAlice, "GET", "/notifications", nil); code != 200 || len(out["items"].([]any)) != 1 {
		t.Fatalf("alice's list: %d %v", code, out)
	}
	if code, out := call(m, pRoot, "GET", "/notifications", nil); code != 200 || len(out["items"].([]any)) != 1 ||
		out["items"].([]any)[0].(map[string]any)["title"] != "for the root token" {
		t.Fatalf("root's list: %d %v", code, out)
	}
	// opened on the phone: it says so, and stands
	code, out := call(m, pAlicePhone, "POST", "/notifications/"+a.ID+"/read", nil)
	if row := out["row"].(map[string]any); code != 200 || row["state"] != "unread" || row["opened"] == nil || out["counts"].(map[string]any)["unread"].(float64) != 1 {
		t.Fatalf("open: %d %v", code, out)
	}
	// a quiet one opened there is read, by that device
	q := r.add(Note{User: "alice", Title: "done", Level: Quiet})
	code, out = call(m, pAlicePhone, "POST", "/notifications/"+q.ID+"/read", nil)
	if code != 200 || out["row"].(map[string]any)["state"] != "read" || out["row"].(map[string]any)["via"] != "device:ph-1" {
		t.Fatalf("open a quiet one: %d %v", code, out)
	}
}

func TestRoutesShapes(t *testing.T) {
	r := newStore(t, nil)
	m := r.mux()
	for i := range 3 {
		r.add(Note{User: "alice", Title: "t", Group: &Group{Key: "g"}, Ref: string(rune('a' + i))})
	}
	code, out := call(m, pAlice, "GET", "/notifications?limit=2", nil)
	if code != 200 || len(out["items"].([]any)) != 2 || out["cursor"] == nil || out["counts"].(map[string]any)["unread"].(float64) != 3 {
		t.Fatalf("page 1: %d %v", code, out)
	}
	code, out = call(m, pAlice, "GET", "/notifications?limit=2&cursor="+out["cursor"].(string), nil)
	if code != 200 || len(out["items"].([]any)) != 1 || out["cursor"] != nil {
		t.Fatalf("page 2: %d %v", code, out)
	}
	code, out = call(m, pAlice, "GET", "/notifications/counts", nil)
	if code != 200 || out["unread"].(float64) != 3 || out["badge"].(float64) != 3 || out["seq"].(float64) == 0 {
		t.Fatalf("counts: %d %v", code, out)
	}
	if code, out := call(m, pAlice, "POST", "/notifications/read", map[string]any{"group": "g"}); code != 200 || out["changed"].(float64) != 3 {
		t.Fatalf("read group: %d %v", code, out)
	}
	code, out = call(m, pAlice, "GET", "/notifications?since=0", nil)
	if code != 200 || len(out["items"].([]any)) != 3 || out["items"].([]any)[0].(map[string]any)["opened"] == nil {
		t.Fatalf("since: %d %v", code, out)
	}
	for _, bad := range []string{"?view=trash", "?level=loud", "?since=x", "?limit=0", "?cursor=zzz"} {
		if code, _ := call(m, pAlice, "GET", "/notifications"+bad, nil); code != 400 {
			t.Errorf("%s: %d", bad, code)
		}
	}
	if code, _ := call(m, pAlice, "POST", "/notifications/read", map[string]any{}); code != 400 {
		t.Error("empty selector accepted")
	}
	// who never chose how a phone shows quiet ones has it silent; none stays none
	if _, out = call(m, pAlice, "GET", "/notifications/prefs", nil); out["phoneQuiet"] != "silent" {
		t.Fatalf("phoneQuiet unset: %v", out)
	}
	if _, out = call(m, pAlice, "PUT", "/notifications/prefs", map[string]any{"phoneQuiet": "none"}); out["phoneQuiet"] != "none" {
		t.Fatalf("phoneQuiet none: %v", out)
	}
	code, out = call(m, pAlice, "PUT", "/notifications/prefs", map[string]any{"sources": map[string]string{"apps/cal": "quiet"}, "phoneQuiet": "silent"})
	if code != 200 || out["sources"].(map[string]any)["apps/cal"] != "quiet" || out["phoneQuiet"] != "silent" || len(out["known"].([]any)) != 1 {
		t.Fatalf("prefs: %d %v", code, out)
	}
	if code, _ := call(m, pAlice, "PUT", "/notifications/prefs", map[string]any{"sources": map[string]string{"apps/cal": "loud"}}); code != 400 {
		t.Error("bad cap accepted")
	}
	// a nil store answers 503
	var off *Store
	m2 := http.NewServeMux()
	m2.HandleFunc("GET /notifications", off.APIList)
	if code, _ := call(m2, pAlice, "GET", "/notifications", nil); code != 503 {
		t.Fatalf("off: %d", code)
	}
}
