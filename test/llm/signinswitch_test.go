//go:build linux && integration

package llm

// signinswitch_test.go — switching the sign-in of an open session (D361),
// end to end: an `xbind --isolate` from this tree with auth on, the
// scripted agent (--require-login --persist: it signs in the way Claude
// Code does and keeps its conversations in the home) in a real tile
// sandbox. Alice has two saved sign-ins; her session on Personal is
// switched to Work over the API: its options say so first, the restart
// resumes the conversation in a new sandbox on Work's token, her default
// and her other session are untouched, and nobody else — an admin
// included — learns anything of the session from the switch's routes.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/test/prebuilt"
	"github.com/xbin-dev/xbin/test/xbindtest"
)

const e2eWorkToken = "sk-ant-oat01-FAKEFAKEFAKEFAKEFAKEFAKE-e2e-77c2"

func TestSigninSwitchInSandbox(t *testing.T) {
	a := xbindtest.Require(t)
	dir, err := os.MkdirTemp("", "xbindtest-switch-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { xbindtest.RemoveTree(dir) })
	ws := filepath.Join(dir, "ws")
	const tile = "apps/switch"
	agentBin := filepath.Join(ws, tile, ".bin", "fakeacp")
	d := xbindtest.Start(t, a, xbindtest.Options{Auth: true, WS: ws, Env: []string{"XBIN_AGENT_FAKE=" + agentBin + " --require-login --persist"}})
	d.WriteTile(t, tile, map[string]string{"xbin.json": `{"title": "Switch"}`, "index.html": `<!doctype html><title>switch</title>`})
	if err := prebuilt.Build(a.Repo, agentBin, "./hack/fakeacp", true); err != nil {
		t.Fatalf("building hack/fakeacp: %v", err)
	}
	d.AddUser(t, "alice", pw, "user", map[string]string{tile: "terminal"}, map[string]any{"termNet": true, "termApi": true})
	d.AddUser(t, "root2", pw, "admin", nil)
	alice, admin := bearer(d.Login(t, "alice", pw)), bearer(d.Login(t, "root2", pw))
	must := func(want int, who xbindtest.Header, method, path string, body any) xbindtest.Resp {
		t.Helper()
		r := d.Call(t, method, path, body, who)
		if r.Status != want {
			t.Fatalf("%s %s = %d, want %d: %s", method, path, r.Status, want, r)
		}
		return r
	}
	must(200, admin, "POST", "/api/xbin/owner", map[string]any{"tile": tile, "to": "user:alice"})
	events := func(id string, since uint64) []sessionEvent {
		t.Helper()
		var out struct{ Events []sessionEvent }
		must(200, alice, "GET", fmt.Sprintf("/api/xbin/term/sessions/%s/events?since=%d", id, since), nil).Decode(t, &out)
		return out.Events
	}
	idle := func(id string) {
		t.Helper()
		xbindtest.Eventually(t, 90*time.Second, "the session idle", func() (bool, string) {
			for _, e := range events(id, 0) {
				if e.Type == "status" && e.Data["status"] == "idle" {
					return true, ""
				}
			}
			return false, ""
		})
	}
	open := func() string {
		t.Helper()
		var info struct{ ID string }
		must(200, alice, "POST", "/api/xbin/term/sessions", map[string]any{"cwd": tile, "kind": "agent", "provider": "fake"}).Decode(t, &info)
		idle(info.ID)
		return info.ID
	}
	say := func(id, text string) string {
		t.Helper()
		evs := events(id, 0)
		since := evs[len(evs)-1].Seq
		must(200, alice, "POST", "/api/xbin/term/sessions/"+id+"/prompt", map[string]any{"text": text})
		var reply strings.Builder
		xbindtest.Eventually(t, 90*time.Second, "the turn's end after "+text, func() (bool, string) {
			done := false
			for _, e := range events(id, since) {
				since = e.Seq
				if s, _ := e.Data["text"].(string); e.Type == "message.delta" && e.Data["role"] == "agent" {
					reply.WriteString(s)
				}
				done = done || e.Type == "turn.end"
			}
			return done, reply.String()
		})
		return reply.String()
	}
	var personal, work struct{ Signin struct{ ID string } }
	must(201, alice, "POST", "/api/xbin/agent/signins", map[string]any{"harness": "fake", "secret": e2eSavedToken, "name": "Personal"}).Decode(t, &personal)
	must(201, alice, "POST", "/api/xbin/agent/signins", map[string]any{"harness": "fake", "secret": e2eWorkToken, "name": "Work"}).Decode(t, &work)

	id, other := open(), open()
	t.Cleanup(func() { _ = d.Call(t, "DELETE", "/api/xbin/term/sessions/"+other, nil, alice) })
	if got := say(id, "whoami"); got != "account: token …4b7a" {
		t.Fatalf("started on %q", got)
	}
	// what it may switch to, its person's alone
	var view struct {
		Switch struct {
			Current, Conversation string
			Options               []struct {
				Use, Source, Name string
				OK                bool
			}
		}
	}
	must(200, alice, "GET", "/api/xbin/agent/signins?session="+id, nil).Decode(t, &view)
	okWork := false
	for _, o := range view.Switch.Options {
		okWork = okWork || (o.Use == work.Signin.ID && o.OK)
	}
	if view.Switch.Current != personal.Signin.ID || view.Switch.Conversation != "resumes" || !okWork {
		t.Fatalf("her session's switch: %+v", view.Switch)
	}
	for _, path := range []string{"/api/xbin/agent/signins?session=" + id, "/api/xbin/agent/signins?session=0123456789abcdef"} {
		if r := d.Call(t, "GET", path, nil, admin); r.Status != 404 || strings.Contains(string(r.Body), "Personal") {
			t.Fatalf("an admin asking %s: %d %s", path, r.Status, r)
		}
	}
	if r := d.Call(t, "POST", "/api/xbin/term/sessions/"+id+"/restart", map[string]any{"signin": work.Signin.ID}, admin); r.Status != 404 {
		t.Fatalf("an admin switching her session: %d %s", r.Status, r)
	}
	// her switch: in place, resumed, on Work
	var res struct {
		Session struct{ ID string }
		Resumed bool
	}
	must(200, alice, "POST", "/api/xbin/term/sessions/"+id+"/restart", map[string]any{"signin": work.Signin.ID}).Decode(t, &res)
	t.Cleanup(func() { _ = d.Call(t, "DELETE", "/api/xbin/term/sessions/"+res.Session.ID, nil, alice) })
	if !res.Resumed {
		t.Fatal("the switch didn't resume the conversation")
	}
	idle(res.Session.ID)
	if got := say(res.Session.ID, "whoami"); got != "account: token …77c2" {
		t.Fatalf("switched, the agent signed in with %q", got)
	}
	var all strings.Builder
	for _, e := range events(res.Session.ID, 0) {
		fmt.Fprintf(&all, "%s %v\n", e.Type, e.Data)
	}
	if s := all.String(); !strings.Contains(s, "Now signed in with Work.") || strings.Contains(s, "FAKEFAKE") {
		t.Fatalf("the switched session's events:\n%s", s)
	}
	var list struct {
		Harnesses []struct {
			ID      string
			Signins []struct {
				Name    string
				Default bool
			}
		}
	}
	must(200, alice, "GET", "/api/xbin/agent/signins", nil).Decode(t, &list)
	for _, h := range list.Harnesses {
		for _, s := range h.Signins {
			if h.ID == "fake" && s.Default && s.Name != "Personal" {
				t.Fatalf("the switch changed her default to %s", s.Name)
			}
		}
	}
	if got := say(other, "whoami"); got != "account: token …4b7a" {
		t.Fatalf("her other session moved to %q", got)
	}
	if r := d.Call(t, "GET", "/api/xbin/term/sessions/"+id, nil, alice); r.Status == 200 {
		t.Fatal("the switched-from session still runs")
	}
}
