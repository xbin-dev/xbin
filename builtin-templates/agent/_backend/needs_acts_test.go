package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	xbin "github.com/xbin-dev/xbin/sdk"
	"github.com/xbin-dev/xbin/sdk/acp"
)

func callOf(name, args string) toolCall {
	c := toolCall{ID: "c-" + name}
	c.Function.Name, c.Function.Arguments = name, args
	return c
}

// An approval is offered from a notification only where its words say all of
// what would run (D428): the rule, by what it lets through and what it holds.
func TestApprovalSays(t *testing.T) {
	long := strings.Repeat("x", saysMax)
	for _, c := range []struct {
		name  string
		calls []toolCall
		want  string // "" it isn't said: Open alone
	}{
		{"a short command", []toolCall{callOf("bash", `{"command":"go test ./...","summary":"Run the tests"}`)}, "$ go test ./..."},
		{"…where, how long, how", []toolCall{callOf("bash", `{"command":"make clean","cwd":"/work/api","timeout_s":600,"background":true}`)},
			"$ make clean, background true, cwd /work/api, timeout_s 600"},
		{"a named call", []toolCall{callOf("xbin_call", `{"method":"GET","path":"/api/apps/x/y"}`)}, "GET /api/apps/x/y"},
		{"…with its body", []toolCall{callOf("xbin_call", `{"method":"POST","path":"/api/apps/mail/send","body":{"to":"ann@x.org","text":"See <b>you</b>"}}`)},
			`POST /api/apps/mail/send, body {"text":"See <b>you</b>","to":"ann@x.org"}`},
		{"a tool it doesn't know, every argument by its name", []toolCall{callOf("mcp:mail:send", `{"to":"ann@x.org","urgent":false,"cc":null}`)},
			"mcp:mail:send: cc, to ann@x.org, urgent false"},
		{"no arguments", []toolCall{callOf("mcp:deploy:now", `{}`)}, "mcp:deploy:now"},
		{"…none at all", []toolCall{callOf("mcp:deploy:now", ``)}, "mcp:deploy:now"},
		{"a tool's own summary is one of its arguments", []toolCall{callOf("mcp:jira:create", `{"summary":"Drop the table"}`)}, "mcp:jira:create: summary Drop the table"},
		{"a number as it was written", []toolCall{callOf("mcp:pay:send", `{"amount":10000000000000001}`)}, "mcp:pay:send: amount 10000000000000001"},
		{"two calls, a line each", []toolCall{callOf("bash", `{"command":"ls"}`), callOf("xbin_call", `{"method":"DELETE","path":"/api/apps/x/7"}`)},
			"$ ls\nDELETE /api/apps/x/7"},

		{"four calls", []toolCall{callOf("a", "{}"), callOf("b", "{}"), callOf("c", "{}"), callOf("d", "{}")}, ""},
		{"none", nil, ""},
		{"too long", []toolCall{callOf("bash", `{"command":"`+long+`"}`)}, ""},
		{"a file's content", []toolCall{callOf("write", `{"path":"a.go","content":"package a\n\nfunc A() {}"}`)}, ""},
		{"a command of two lines", []toolCall{callOf("bash", `{"command":"echo hi\nrm -rf /work"}`)}, ""},
		{"…pushed out of sight", []toolCall{callOf("bash", `{"command":"echo hi      ; rm -rf /work"}`)}, ""},
		{"…turned round", []toolCall{callOf("bash", `{"command":"echo \u202egnihton"}`)}, ""},
		{"…with a space that isn't one", []toolCall{callOf("bash", `{"command":"rm -rf\u00a0/work"}`)}, ""},
		{"…with something no one sees", []toolCall{callOf("bash", `{"command":"cat\u200b x"}`)}, ""},
		{"something no one sees, in an object", []toolCall{callOf("mcp:x:y", `{"a":{"b":"c\u200b"}}`)}, ""},
		{"a line break in one is written out", []toolCall{callOf("mcp:x:y", `{"a":{"b":"c\nd"}}`)}, `mcp:x:y: a {"b":"c\nd"}`},
		{"a secret", []toolCall{callOf("bash", `{"command":"curl -H 'x-api-key: sk-ant-api03-`+strings.Repeat("a", 24)+`' https://x"}`)}, ""},
		{"arguments that aren't", []toolCall{callOf("bash", `{"command":"ls"`)}, ""},
		{"…or are more than one", []toolCall{callOf("bash", `{"command":"ls"} {"command":"rm"}`)}, ""},
		{"one of two that can't be said", []toolCall{callOf("bash", `{"command":"ls"}`), callOf("bash", `{"command":"a\nb"}`)}, ""},
	} {
		says, ok := approvalSays(pendingState{Kind: "approval", ToolCalls: c.calls})
		if says != c.want && (ok || c.want != "") || ok != (c.want != "") {
			t.Errorf("%s: %q %v, want %q", c.name, says, ok, c.want)
		}
	}
	one := []toolCall{callOf("bash", `{"command":"ls"}`)}
	if _, ok := approvalSays(pendingState{Kind: "approval", ToolCalls: one, Grant: "read-chats"}); ok {
		t.Error("a grant is given where one reads what it opens")
	}
	if _, ok := approvalSays(pendingState{Kind: "deploy", ToolCalls: one}); ok {
		t.Error("a park of a kind of its own is no approval of its calls")
	}
}

// What an approval is about, in plain words: the same the app's dock says of
// it (hack/agent-template-waits.test.mjs reads the same cases). It never stands
// for the call, and says nothing it can't say plainly.
func TestApprovalTitle(t *testing.T) {
	var cases []struct {
		Name  string
		Calls []struct {
			Name string
			Args json.RawMessage
		}
		Title string
	}
	raw, err := os.ReadFile("testdata/approval_words.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &cases); err != nil || len(cases) == 0 {
		t.Fatal(len(cases), err)
	}
	for _, c := range cases {
		var calls []toolCall
		for _, x := range c.Calls {
			calls = append(calls, callOf(x.Name, string(x.Args)))
		}
		if got := approvalTitle(calls); got != c.Title {
			t.Errorf("%s: %q, want %q", c.Name, got, c.Title)
		}
	}
	for _, c := range []struct{ name, summary string }{
		{"a second line that looks like the call", `Look\nGET /api/apps/x/safe`},
		{"something no one sees", `Look\u202e`},
		{"a secret", "Send sk-ant-api03-" + strings.Repeat("a", 24)},
	} {
		if got := approvalTitle([]toolCall{callOf("bash", `{"command":"make","summary":"`+c.summary+`"}`)}); got != "Run a command" {
			t.Errorf("%s: %q", c.name, got)
		}
	}
	for title, want := range map[string]string{"Run the tests": "Run the tests", "npm test": "Run a command", "`npm test`": "Run a command", "": "Check it"} {
		h := &hPark{Tool: &hParkTool{Title: title, Kind: "execute", Command: "npm test"}}
		if title == "" {
			h.Tool.RawInput = json.RawMessage(`{"command":"npm test","description":"Check it"}`)
		}
		if got := harnessTitle(h); got != want {
			t.Errorf("a coding agent's %q: %q, want %q", title, got, want)
		}
	}
}

// A coding agent's permission: a command said whole, approved once — nothing
// that raises its mode, holds for later, or that the words leave out.
func TestHarnessSays(t *testing.T) {
	once := []hOption{{OptionID: "y", Kind: acp.AllowOnce}, {OptionID: "a", Kind: acp.AllowAlways}, {OptionID: "n", Kind: acp.RejectOnce}}
	bash := func(raw string) *hPark {
		var v struct {
			Command string `json:"command"`
		}
		_ = json.Unmarshal([]byte(raw), &v)
		return &hPark{Options: once, Tool: &hParkTool{Title: "Run it", Kind: "execute", Command: v.Command, RawInput: json.RawMessage(raw)}}
	}
	with := func(h *hPark, f func(*hPark)) *hPark { f(h); return h }
	const ls = `{"command":"ls -la","description":"List the files"}`
	for _, c := range []struct {
		name string
		h    *hPark
		want string
	}{
		{"a command", bash(ls), "$ ls -la"},
		{"…where", bash(`{"command":"rm -r build","cwd":"/work/api","timeout":60000}`), "$ rm -r build\nin /work/api"},
		{"what isn't asked for is nothing", bash(`{"command":"ls","run_in_background":false,"env":null}`), "$ ls"},
		{"outside its sandbox", bash(`{"command":"ls","dangerouslyDisableSandbox":true}`), ""},
		{"with an environment", bash(`{"command":"ls","env":{"PATH":"/tmp"}}`), ""},
		{"two lines", bash(`{"command":"ls\nrm x"}`), ""},
		{"a title alone", with(bash(ls), func(h *hPark) { h.Tool.Command, h.Tool.RawInput = "", nil }), ""},
		{"a command nothing gave", with(bash(ls), func(h *hPark) { h.Tool.RawInput = nil }), ""},
		{"an edit", with(bash(ls), func(h *hPark) { h.Tool.Kind = "edit" }), ""},
		{"a kind to come", with(bash(ls), func(h *hPark) { h.Tool.Kind = "teleport" }), ""},
		{"a plan", with(bash(ls), func(h *hPark) { h.PlanApproval = true }), ""},
		{"one its agent would refuse", with(bash(ls), func(h *hPark) { h.DefaultToNo = true }), ""},
		{"always, or not at all", with(bash(ls), func(h *hPark) { h.Options = once[1:] }), ""},
		{"once raises its mode", with(bash(ls), func(h *hPark) { h.Options = []hOption{{OptionID: "y", Kind: acp.AllowOnce, Explicit: true}, once[2]} }), ""},
		{"nothing to allow", with(bash(ls), func(h *hPark) { h.Options = once[2:] }), ""},
		{"none", nil, ""},
	} {
		if says, ok := harnessSays(c.h); ok != (c.want != "") || ok && says != c.want {
			t.Errorf("%s: %q %v, want %q", c.name, says, ok, c.want)
		}
	}
}

// labels are a notification's buttons as a person reads them.
func labels(acts []xbin.NotificationAction) string {
	var out []string
	for _, a := range acts {
		l := a.Label
		if a.Destructive || !a.Unlock || a.Path == "" || a.Open != "" {
			l += "(!)" // each answers for its person: the phone unlocked, none of them red
		}
		out = append(out, l)
	}
	return strings.Join(out, " | ")
}

// The buttons of each kind; a kind nobody gave any has none.
func TestNeedActions(t *testing.T) {
	const other = `,"q_custom":{"type":"string","_meta":{"_askUserQuestionCustomAnswer":{"questionId":"q"}}}`
	form := func(props string) needActs {
		return needActs{kind: needQuestion, run: 7, pend: pendingState{Kind: "question", Park: "p1",
			Harness: &hPark{Schema: json.RawMessage(`{"type":"object","properties":{` + props + `}}`)}}}
	}
	approval := func(whole bool, grant string) needActs {
		return needActs{kind: needApproval, run: 7, whole: whole, pend: pendingState{Kind: "approval", Park: "p1", Grant: grant}}
	}
	for _, c := range []struct {
		name string
		n    needActs
		want string
	}{
		{"an approval said whole", approval(true, ""), "Approve | Deny"},
		{"…not said whole", approval(false, ""), ""},
		{"a grant", approval(true, "read-chats"), ""},
		{"a question", needActs{kind: needQuestion, run: 7, asked: "Which day?"}, "Reply…"},
		{"two choices", form(`"q":{"type":"string","oneOf":[{"const":"a","title":"Staging"},{"const":"b","title":"Production"}]}`), "Staging | Production"},
		{"…and an Other box", form(`"q":{"type":"string","enum":["a","b"],"enumNames":["Now","Later"]}` + other), "Now | Later | Reply…"},
		{"three", form(`"q":{"type":"string","enum":["a","b","c"]}`), "a | b | c"},
		{"four, with an Other box", form(`"q":{"type":"string","enum":["a","b","c","d"]}` + other), "Reply…"},
		{"four", form(`"q":{"type":"string","enum":["a","b","c","d"]}`), ""},
		{"a long one", form(`"q":{"type":"string","enum":["a","Rewrite the whole thing from the start"]}` + other), "Reply…"},
		{"two alike", form(`"q":{"type":"string","enum":["a","b"],"enumNames":["Yes","Yes"]}`), ""},
		{"one that hides something", form(`"q":{"type":"string","enum":["a","b\u200b"]}`), ""},
		{"yes or no", form(`"q":{"type":"boolean"}`), "Yes | No"},
		{"words", form(`"q":{"type":"string","title":"The name"}`), "Reply…"},
		{"a number", form(`"q":{"type":"integer"}`), ""},
		{"several at once", form(`"q":{"type":"array","items":{"enum":["a","b"]}}`), ""},
		{"two questions", form(`"q":{"type":"string","enum":["a","b"]},"r":{"type":"string","enum":["c","d"]}`), ""},
		{"no form", needActs{kind: needQuestion, run: 7, pend: pendingState{Kind: "question", Harness: &hPark{Message: "?"}}}, ""},
		{"stopped before the end", needActs{kind: needUnfinished, run: 7, mark: 5}, "Go on"},
		{"a sign-in", needActs{kind: needLogin, run: 7}, ""},
		{"a failure", needActs{kind: needFailed, run: 7}, ""},
		{"a task handed over", needActs{kind: needHanded, run: 7}, ""},
		{"a kind to come", needActs{kind: "teleport", run: 7, whole: true}, ""},
	} {
		if got := labels(c.n.actions()); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	yes := form(`"q":{"type":"boolean"}`).actions()[0]
	if b, _ := json.Marshal(yes.Body); string(b) != `{"action":"accept","content":{"q":true},"park":"p1"}` || yes.Path != "/runs/7/harness/answer" {
		t.Errorf("a choice sends the form's own value: %s %s", yes.Path, b)
	}
}

// press is what xbind does with a button (internal/push/act.go): its call,
// the person's words in the body's text, as them.
func press(t *testing.T, mux *http.ServeMux, c caller, a xbin.NotificationAction, words string) (int, string) {
	t.Helper()
	body := map[string]any{}
	raw, _ := json.Marshal(a.Body)
	_ = json.Unmarshal(raw, &body)
	if a.Input != nil {
		body["text"] = words
	}
	w := callAs(t, mux, c, "POST", a.Path, body)
	return w.Code, w.Body.String()
}

// takenBack: ref was resolved for everyone it reached.
func takenBack(l *wireLog, ref string) bool {
	return slices.Contains(l.resolved(), "|"+ref+"|"+xbin.NotificationResolved)
}

func actMsgs(t *testing.T, d *DB, run int64) []*Message {
	t.Helper()
	ms, err := d.messages(run, false)
	if err != nil {
		t.Fatal(err)
	}
	return ms
}

func actOf(t *testing.T, n xbin.UserNotification, label string) xbin.NotificationAction {
	t.Helper()
	for _, a := range n.Actions {
		if a.Label == label {
			return a
		}
	}
	t.Fatalf("no %q on %q: %s", label, n.Body, labels(n.Actions))
	return xbin.NotificationAction{}
}

// An approval from the phone: owner and participant get what would run and
// both buttons, a viewer nothing. One of them approves, the other's press is
// too late and says so, and the notification goes from everyone's.
func TestNoticeApprove(t *testing.T) {
	ag, mux := accessFixture(t)
	l := withWire(ag, 0)
	f := fakeOf(ag)
	f.on(lastUser("call it"), callTools(tc("x", "xbin_call", `{"method":"GET","path":"/api/apps/x/y","summary":"Look"}`))).once()
	f.on(lastIs("tool", ""), say("Called."))
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, true)
	cfg := defaultConfig()
	cfg.Approve = true
	raw, _ := json.Marshal(cfg)
	if _, err := ag.db.q.Exec(`UPDATE runs SET config=? WHERE id=?`, string(raw), id); err != nil {
		t.Fatal(err)
	}
	send(t, ag, id, "call it")
	waitStatus(t, ag.db, id, statusWaiting)
	waitFor(t, "two pushes", func() bool { return len(l.all()) == 2 })
	for _, n := range l.all() {
		if n.User == "dave" || labels(n.Actions) != "Approve | Deny" || n.Body != "Needs your approval: Look\nGET /api/apps/x/y" {
			t.Fatalf("%s gets %q, %s", n.User, n.Body, labels(n.Actions))
		}
	}
	n := l.all()[0]
	if code, _ := press(t, mux, asDave, actOf(t, n, "Approve"), ""); code != 403 {
		t.Fatalf("a viewer's press, had they one: %d", code)
	}
	if code, body := press(t, mux, asCarol, actOf(t, n, "Approve"), ""); code != 200 {
		t.Fatalf("carol approves: %d %s", code, body)
	}
	waitAnswer(t, ag.db, id, "Called.")
	waitFor(t, "it is taken back for everyone", func() bool { return takenBack(l, fmt.Sprintf("needs:%d", id)) })
	for _, label := range []string{"Deny", "Approve"} {
		if code, _ := press(t, mux, asAlice, actOf(t, n, label), ""); code != 409 {
			t.Fatalf("alice's %s, too late: %d", label, code)
		}
	}
}

// A question from the phone: the words are the answer to that question, as
// the person who wrote them, and never a message of their own once it was
// answered.
func TestNoticeReply(t *testing.T) {
	ag, mux := accessFixture(t)
	l := withWire(ag, 0)
	f := fakeOf(ag)
	f.on(lastUser("book it"), callTools(tc("q1", "ask_user", `{"question":"Which day?"}`))).once()
	f.on(lastUser("Friday"), say("Booked for Friday."))
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, true)
	send(t, ag, id, "book it")
	waitStatus(t, ag.db, id, statusWaiting)
	waitFor(t, "two pushes", func() bool { return len(l.all()) == 2 })
	n := l.all()[0]
	if labels(n.Actions) != "Reply…" || n.Actions[0].Input == nil {
		t.Fatalf("buttons: %s", labels(n.Actions))
	}
	if code, body := press(t, mux, asCarol, n.Actions[0], "Friday"); code != 200 {
		t.Fatalf("carol answers: %d %s", code, body)
	}
	waitAnswer(t, ag.db, id, "Booked for Friday.")
	waitQuiet(t, ag)
	before := len(actMsgs(t, ag.db, id))
	if code, body := press(t, mux, asAlice, n.Actions[0], "Monday"); code != 409 || !strings.Contains(body, "no longer asked") {
		t.Fatalf("alice, too late: %d %s", code, body)
	}
	if after := len(actMsgs(t, ag.db, id)); after != before {
		t.Fatalf("the late words became a message: %d, then %d", before, after)
	}
	var who string
	for _, m := range actMsgs(t, ag.db, id) {
		if m.Content == "Friday" {
			var meta msgMeta
			_ = json.Unmarshal(m.Meta, &meta)
			who = meta.Sender
		}
	}
	if who != "carol" {
		t.Fatalf("the answer is %q's, not carol's", who)
	}
}

// A turn that stopped part-way goes on from the phone; the offer goes from
// everyone's once it has, or once someone marks it finished.
func TestNoticeGoOn(t *testing.T) {
	ag, mux := accessFixture(t)
	l := withWire(ag, 0)
	f := fakeOf(ag)
	f.on(lastUser("Go on"), say("Finished it."))
	stop := func(mark int64) int64 {
		t.Helper()
		id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, true)
		if err := ag.db.setStatus(id, statusIdle, 0, "", ""); err != nil {
			t.Fatal(err)
		}
		if _, err := ag.db.q.Exec(`INSERT INTO run_verdicts (run_id, delivered, reason, judged_ms) VALUES (?, 0, 'it made a plan', ?)`, id, mark); err != nil {
			t.Fatal(err)
		}
		ag.needs.check(ag, id)
		return id
	}
	of := func(id int64) xbin.UserNotification {
		t.Helper()
		for _, n := range l.all() {
			if n.CollapseID == fmt.Sprintf("needs:%d", id) && n.User == "alice" {
				return n
			}
		}
		t.Fatalf("no push for %d", id)
		return xbin.UserNotification{}
	}
	id := stop(5)
	n := of(id)
	if labels(n.Actions) != "Go on" || n.Body != "The agent stopped before finishing: it made a plan" {
		t.Fatalf("%q: %s", n.Body, labels(n.Actions))
	}
	if code, body := press(t, mux, asCarol, n.Actions[0], ""); code != 200 {
		t.Fatalf("carol: %d %s", code, body)
	}
	waitAnswer(t, ag.db, id, "Finished it.")
	waitFor(t, "the offer is taken back for everyone", func() bool { return takenBack(l, n.CollapseID) })
	if ag.db.verdictOf(id) != nil {
		t.Fatal("a turn began, and the last one is still marked not finished")
	}
	if code, _ := press(t, mux, asAlice, n.Actions[0], ""); code != 409 {
		t.Fatalf("alice, once it went on: %d", code)
	}

	id = stop(6)
	n = of(id)
	if w := callAs(t, mux, asAlice, "POST", fmt.Sprintf("/runs/%d/unfinished/dismiss", id), nil); w.Code != 200 {
		t.Fatalf("mark as finished: %d %s", w.Code, w.Body)
	}
	waitFor(t, "…and when it is marked finished", func() bool { return takenBack(l, n.CollapseID) })
	if code, _ := press(t, mux, asCarol, n.Actions[0], ""); code != 409 {
		t.Fatalf("carol, once it is finished: %d", code)
	}
	if w := callAs(t, mux, asDave, "POST", fmt.Sprintf("/runs/%d/unfinished/continue", id), nil); w.Code != 403 {
		t.Fatalf("a viewer goes on: %d", w.Code)
	}
}

// A coding agent's question and its permission, answered from the phone with
// what its own form and options say.
func TestNoticeHarnessAnswers(t *testing.T) {
	ag, mux := accessFixture(t)
	id := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, true)
	if _, err := ag.db.q.Exec(`UPDATE runs SET engine=?, config=? WHERE id=?`, engineHarness, `{"engine":"harness","harness":{"provider":"claude","ref":"apps/cs|b"}}`, id); err != nil {
		t.Fatal(err)
	}
	parkQuestion(t, ag.db, id, 5)
	ps := ag.needsPushes(id)
	if len(ps) != 2 || ps[0].body != "Deploy the fix to staging now?" || labels(ps[0].acts) != "Yes | No | Reply…" {
		t.Fatalf("%+v", ps)
	}
	rows := func() []*InboxRow { return ag.db.inboxRows(`WHERE run_id=? ORDER BY id`, id) } // taken up or not: no agent runs behind it
	if code, body := press(t, mux, asCarol, ps[0].acts[1], ""); code != 200 {
		t.Fatalf("No: %d %s", code, body)
	}
	if code, body := press(t, mux, asCarol, ps[0].acts[2], "After the freeze"); code != 200 {
		t.Fatalf("Reply…: %d %s", code, body)
	}
	got := rows()
	if len(got) != 2 || string(got[0].Body.Content) != `{"question_0":"No"}` || string(got[1].Body.Content) != `{"question_0_custom":"After the freeze"}` || got[1].Body.Action != "accept" {
		t.Fatalf("what the agent is answered: %+v", got)
	}
	perm := pendingState{Kind: "approval", Park: newPark(), Harness: &hPark{Options: []hOption{{OptionID: "y", Kind: acp.AllowOnce}, {OptionID: "a", Kind: acp.AllowAlways}, {OptionID: "n", Kind: acp.RejectOnce}},
		Tool: &hParkTool{Title: "Run the tests", Kind: "execute", Command: "go test ./...", RawInput: json.RawMessage(`{"command":"go test ./..."}`)}}}
	raw, _ := json.Marshal(perm)
	if err := ag.db.setStatus(id, statusWaiting, 0, "", string(raw)); err != nil {
		t.Fatal(err)
	}
	if code, _ := press(t, mux, asAlice, ps[0].acts[0], ""); code != 409 {
		t.Fatalf("the question's Yes, now that it asks something else: %d", code)
	}
	ps = ag.needsPushes(id)
	if len(ps) != 2 || !strings.HasSuffix(ps[0].body, " needs your approval: Run the tests\n$ go test ./...") || labels(ps[0].acts) != "Approve | Deny" {
		t.Fatalf("%+v", ps)
	}
	if code, body := press(t, mux, asCarol, ps[0].acts[0], ""); code != 200 {
		t.Fatalf("Approve: %d %s", code, body)
	}
	if got = rows(); got[len(got)-1].Body.Option != "y" || !got[len(got)-1].Body.Approve {
		t.Fatalf("Approve is once: %+v", got[len(got)-1].Body)
	}
}

// At a partitioned agent's global instance a shared conversation's buttons
// name it: a press comes from the person's own partition.
func TestNoticeActsAtGlobal(t *testing.T) {
	was := runMode
	runMode = modeGlobal
	defer func() { runMode = was }()
	a := needActs{kind: needUnfinished, run: 7, mark: 5}.actions()[0]
	if a.Path != "/runs/7/unfinished/continue?xbin-partition=global" {
		t.Fatal(a.Path)
	}
}
