package server

// covers D266 — a row of Waiting for you offers Allow only where it showed
// everything the approval binds; a client that says so (knows "seen-text")
// tells xbind how much of the text was on screen for every kind that has
// one — a tile call's or a new tile's body, a web page's address, an MCP
// tool's arguments — and xbind allows only all of it, as for a brief or a
// message (D252). A client without the word is decided as before.

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/delegation"
)

// heldToText: approving req with the word and no length is 400, with a
// part of text 409 {changed: text, reload}, nothing decided either way;
// with all of it, allowed.
func heldToText(t *testing.T, w *dWorld, person cred, req delegation.Request, text string) {
	t.Helper()
	approve := func(body string) (int, string) {
		rec := w.do(w.full, "POST", "/api/xbin/delegate/requests/"+req.ID+"/approve", body, person)
		return rec.Code, rec.Body.String()
	}
	for body, want := range map[string]int{
		`{"grant":"once","knows":["seen-text"]}`:                                                      400,
		`{"grant":"once","knows":["seen-text"],"seen":{"textLen":` + strconv.Itoa(len(text)-1) + `}}`: 409,
		`{"grant":"once","knows":["seen-text"],"seen":{"textLen":` + strconv.Itoa(len(text)+1) + `}}`: 409,
	} {
		code, b := approve(body)
		if code != want || (want == 409 && (!strings.Contains(b, `"changed":"text"`) || !strings.Contains(b, `"reload":true`))) {
			t.Errorf("%s %s: %d %s, want %d", req.Kind, body, code, b, want)
		}
		if got, _ := w.store.Request(req.User, req.ID); got.State != delegation.Pending {
			t.Fatalf("%s decided by %s: %s", req.Kind, body, got.State)
		}
	}
	if code, b := approve(`{"grant":"once","knows":["seen-text"],"seen":{"textLen":` + strconv.Itoa(len(text)) + `}}`); code != 200 {
		t.Fatalf("%s with all of it on screen: %d %s", req.Kind, code, b)
	}
}

func TestATileCallsBodyIsAllowedOnlyWhole(t *testing.T) {
	w := delegateWorld(t)
	bob, person := delegateCred("d-bob"), w.cookie("bob")
	body := `{"to":"ana","text":"Lunch at one? é😀"}`
	heldToText(t, w, person, w.ask(bob, "POST", "/api/apps/mail/send", body), body)
	// an older client, or one that says nothing of the text: as before
	if rec := w.do(w.full, "POST", "/api/xbin/delegate/requests/"+w.ask(bob, "POST", "/api/apps/mail/send", body).ID+"/approve", `{"grant":"once"}`, person); rec.Code != 200 {
		t.Fatalf("without the word: %d %s", rec.Code, rec.Body.String())
	}
	// a call without a body has no text: the word asks for nothing
	if rec := w.do(w.full, "POST", "/api/xbin/delegate/requests/"+w.ask(bob, "POST", "/api/apps/mail/send", "").ID+"/approve", `{"grant":"once","knows":["seen-text"]}`, person); rec.Code != 200 {
		t.Fatalf("a call with no body: %d %s", rec.Code, rec.Body.String())
	}
}

func TestAToolsArgumentsAndAPagesAddressAreAllowedOnlyWhole(t *testing.T) {
	w := newMCPRig(t)
	w.mcpOn(false)
	body, _ := json.Marshal(map[string]any{"server": "apps/dice", "tool": "wipe", "arguments": map[string]any{"table": "main", "keep": []string{"a", "b"}}})
	req := w.ask(w.bob, "POST", "/api/xbin/delegate/mcp/call", string(body))
	args, _ := req.Preview["arguments"].(string)
	if !strings.Contains(args, `"table": "main"`) {
		t.Fatalf("the tool's arguments as shown: %q", args)
	}
	heldToText(t, w.dWorld, w.cookie("bob"), req, args)

	web := newWebRig(t)
	web.on()
	_ = web.do(web.full, "GET", "/api/apps/mail/inbox", "", web.bob) // the conversation holds an org's data: a page is asked for
	page := web.url("site.test", "/report?q=lunch")
	wreq := web.ask(web.bob, "POST", "/api/xbin/delegate/web/fetch", `{"url":"`+page+`"}`)
	if wreq.Preview["url"] != page {
		t.Fatalf("the page as shown: %v", wreq.Preview["url"])
	}
	heldToText(t, web.dWorld, web.cookie("bob"), wreq, page)
}

// What each kind binds as text, as a client shows it: a body nobody can
// read has none (it is approved unseen, never from a row), nor has a start
// or a message here (approvalText holds those, with the older clients' rule).
func TestBoundText(t *testing.T) {
	for _, c := range []struct {
		req  delegation.Request
		want string
	}{
		{delegation.Request{Kind: delegation.KindCall, Body: `{"a":1}`, BodyShown: true}, `{"a":1}`},
		{delegation.Request{Kind: delegation.KindCall, BodyShown: false, BodyBinary: true, BodySize: 9}, ""},
		{delegation.Request{Kind: delegation.KindTemplate, Body: `{"source":"blank","path":"apps/made"}`, BodyShown: true}, `{"source":"blank","path":"apps/made"}`},
		{delegation.Request{Kind: delegation.KindWeb, Body: `{"url":"https://a.example/x"}`, BodyShown: true, Preview: map[string]any{"url": "https://a.example/x"}}, "https://a.example/x"},
		{delegation.Request{Kind: delegation.KindMCP, Body: `{"server":"apps/d","tool":"t","arguments":{}}`, BodyShown: true, Preview: map[string]any{"arguments": "{}"}}, "{}"},
		{delegation.Request{Kind: delegation.KindSession, Body: `{"cwd":"apps/x","kind":"agent","prompt":"go"}`, BodyShown: true}, ""},
		{delegation.Request{Kind: delegation.KindMessage, Body: `{"text":"go"}`, BodyShown: true}, ""},
	} {
		if got := boundText(c.req); got != c.want {
			t.Errorf("%s %+v: %q, want %q", c.req.Kind, c.req, got, c.want)
		}
	}
	// a template's text is held as a call's: through the same rule
	tpl := delegation.Request{Kind: delegation.KindTemplate, Body: `{"source":"blank"}`, BodyShown: true}
	short, all := 3, len(tpl.Body)
	if code, why := approveTextRefusal(tpl, &seenBasis{TextLen: &short}, []string{knowsSeenText}, false); code != 409 || !strings.HasPrefix(why, seenChanged+"text\x00") {
		t.Errorf("a new tile's body, a part of it on screen: %d %q", code, why)
	}
	if _, why := approveTextRefusal(tpl, &seenBasis{TextLen: &all}, []string{knowsSeenText}, false); why != "" {
		t.Errorf("a new tile's body, all of it on screen: %q", why)
	}
	if _, why := approveTextRefusal(tpl, nil, nil, true); why != "" {
		t.Errorf("an older client's: %q", why)
	}
}
