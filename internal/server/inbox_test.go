package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/inbox"
	"github.com/xbin-dev/xbin/internal/term"
)

// The notification inbox's server side (D347): the workspace agent's rows,
// who watches a session, the event's audience.

func openInbox(t *testing.T, hub *events.Hub) *inbox.Store {
	t.Helper()
	ib, err := inbox.Open(inbox.Options{Dir: t.TempDir(), Hub: hub})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ib.Close() })
	return ib
}

func wsRows(t *testing.T, ib *inbox.Store, view string) []inbox.Row {
	t.Helper()
	p, err := ib.List("bob", inbox.Query{View: view, Limit: inbox.MaxLimit})
	if err != nil {
		t.Fatal(err)
	}
	return p.Items
}

// Every request and change set that waits is a row of its person's —
// whatever the push budget, and with no push at all — in xbind's words,
// waiting (needs) and expiring with the thing; it is resolved where the
// take-back was: decided, withdrawn, everything withdrawn by a switch.
func TestDelegateInboxRows(t *testing.T) {
	w, l := pushWorld(t)
	ib := openInbox(t, w.s.Hub)
	w.s.Inbox = ib
	bob, person := delegateCred("d-bob"), w.cookie("bob")
	var reqs []string
	for i := 0; i < delegatePushBurst+3; i++ {
		reqs = append(reqs, w.ask(bob, "POST", "/api/apps/mail/send", `{"n":`+string(rune('a'+i))+`}`).ID)
	}
	rows := wsRows(t, ib, inbox.ViewInbox)
	if len(rows) != delegatePushBurst+3 {
		t.Fatalf("%d rows for %d requests (past the push budget too)", len(rows), len(reqs))
	}
	byRef := map[string]inbox.Row{}
	for _, r := range rows {
		byRef[r.Ref] = r
		if r.Level == inbox.Quiet { // however many there are: each waits for them (D438)
			t.Fatalf("a request that waits is quiet: %+v", r)
		}
	}
	first := byRef["agent-approval:"+reqs[0]]
	if first.Level != inbox.Important || first.Sender != inbox.SenderWSAgent || first.Tile != "" || !first.Needs || first.Link != "xbin/agent#r="+reqs[0] ||
		first.Kind != "agent.approval" || first.Title != "Approval needed" || first.Expires == 0 || first.Group == nil || first.Group.Key != "xbin/agent" {
		t.Fatalf("request row: %+v", first)
	}
	pushes, _ := l.snapshot()
	if pushes[0].Row == nil || pushes[0].Row.ID != first.ID {
		t.Fatalf("the push doesn't carry its row: %+v", pushes[0].Row)
	}
	// read again by a later op: no second row, no new send
	w.s.delegatePushFollow("bob", "request", reqs[0])
	if got := wsRows(t, ib, inbox.ViewInbox); len(got) != len(rows) || byRef["agent-approval:"+reqs[0]].Count != 1 {
		t.Fatal("a re-read request made another row")
	}
	// put away by its person: the same request isn't told again, whatever
	// reads it (D438)
	if n, _, _, err := ib.SetState("bob", inbox.Selector{IDs: []string{byRef["agent-approval:"+reqs[1]].ID}}, inbox.OpDismiss, inbox.ViaWeb); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	w.s.dpush.mu.Lock()
	delete(w.s.dpush.pushed, pushKey("bob", "agent-approval:"+reqs[1])) // (as after a restart, or with no phone)
	w.s.dpush.mu.Unlock()
	n := len(pushes)
	w.s.delegatePushFollow("bob", "request", reqs[1])
	if got, _ := l.snapshot(); len(got) != n || len(wsRows(t, ib, inbox.ViewInbox)) != len(rows)-1 {
		t.Fatal("a request its person put away was told again")
	}
	if _, _, _, err := ib.SetState("bob", inbox.Selector{IDs: []string{byRef["agent-approval:"+reqs[1]].ID}}, inbox.OpRestore, inbox.ViaWeb); err != nil {
		t.Fatal(err)
	}
	// decided: resolved
	w.approve(person, reqs[0], "once")
	hist := wsRows(t, ib, inbox.ViewHistory)
	if len(hist) != 1 || hist[0].ID != first.ID || hist[0].State != inbox.Resolved || hist[0].Via != inbox.ViaSource {
		t.Fatalf("after the decision: %+v", hist)
	}
	// everything withdrawn by the switch: every row resolved, pushed or not
	alice := w.cookie("alice")
	if rec := w.do(w.full, "PUT", "/api/xbin/delegate/workspace", `{"enabled":false}`, alice); rec.Code != 200 {
		t.Fatalf("off: %d %s", rec.Code, rec.Body.String())
	}
	if live := wsRows(t, ib, inbox.ViewInbox); len(live) != 0 {
		t.Fatalf("%d rows stand after everything was withdrawn", len(live))
	}
}

// With no push plane at all, the rows are kept (the web sees them).
func TestDelegateInboxRowsWithoutPush(t *testing.T) {
	w := delegateWorld(t)
	w.s.dpush.grace = -1
	ib := openInbox(t, w.s.Hub)
	w.s.Inbox = ib
	req := w.ask(delegateCred("d-bob"), "POST", "/api/apps/mail/send", `{"n":1}`)
	rows := wsRows(t, ib, inbox.ViewInbox)
	if len(rows) != 1 || rows[0].Ref != "agent-approval:"+req.ID {
		t.Fatalf("rows: %+v", rows)
	}
	if rec := w.do(w.full, "DELETE", "/api/xbin/delegate/requests/"+req.ID, "", delegateCred("d-bob")); rec.Code != 200 {
		t.Fatalf("withdraw: %d", rec.Code)
	}
	if live := wsRows(t, ib, inbox.ViewInbox); len(live) != 0 {
		t.Fatalf("withdrawn, still standing: %+v", live)
	}
}

// The notifications event reaches the person's own sockets and nobody
// else's, through the server's event filter.
func TestNotificationsEventAudience(t *testing.T) {
	_, s := termServer(t)
	ib := openInbox(t, s.Hub)
	type sub struct {
		name string
		p    auth.Principal
		want bool
		ch   <-chan events.Event
	}
	subs := []*sub{
		{name: "alice", p: auth.Principal{UserID: "alice", Via: "session"}, want: true},
		{name: "alice's app", p: auth.Principal{UserID: "alice", Via: "device", DeviceID: "d1"}, want: true},
		{name: "bob", p: auth.Principal{UserID: "bob", Via: "session"}},
		{name: "dave (an admin)", p: auth.Principal{UserID: "dave", Via: "session"}},
		{name: "the root token", p: auth.Principal{Owner: true, Via: "bearer"}},
		{name: "alice's frame", p: auth.Principal{UserID: "alice", Component: "apps/x", Via: "frame"}},
		{name: "a backend", p: auth.Principal{Component: "apps/x", Via: "instance"}},
		{name: "view-as alice", p: auth.Principal{UserID: "alice", Impersonator: "dave", Via: "session"}},
	}
	for _, sb := range subs {
		ch, cancel := s.Hub.Subscribe(s.eventFilter(sb.p))
		defer cancel()
		sb.ch = ch
	}
	if _, err := ib.Add(inbox.Note{User: "alice", Sender: inbox.SenderTile, Tile: "apps/x", Kind: "tile", Title: "x"}); err != nil {
		t.Fatal(err)
	}
	for _, sb := range subs {
		select {
		case e := <-sb.ch:
			if !sb.want {
				t.Errorf("%s got %s %+v", sb.name, e.Type, e.Data)
			} else if e.Type != inbox.EventType {
				t.Errorf("%s: %s", sb.name, e.Type)
			}
		case <-time.After(60 * time.Millisecond):
			if sb.want {
				t.Errorf("%s got nothing", sb.name)
			}
		}
	}
}

// Watching is one of the person's own clients following the session's
// events; an admin following someone's session watches nothing of theirs.
func TestWatchingFollowStream(t *testing.T) {
	bx, fake := realAgentBins(t)
	t.Setenv(agent.FakeEnv, fake)
	h, s := impServer(t)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "apps", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := term.NewManager(root, nil)
	m.BxPath = bx
	m.Tokens = s.Auth
	s.Term, s.Hub = m, events.NewHub()
	srv := httptest.NewServer(h)
	defer srv.Close()
	do := func(ctx context.Context, sid, method, path, body string) (*http.Response, error) {
		r, err := http.NewRequestWithContext(ctx, method, srv.URL+"/api/xbin"+path, strings.NewReader(body))
		if err != nil {
			return nil, err
		}
		r.Header.Set("Content-Type", "application/json")
		r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: sid})
		return http.DefaultClient.Do(r)
	}
	alice, dave := s.Auth.NewSession("alice", ""), s.Auth.NewSession("dave", "")
	resp, err := do(context.Background(), alice, "POST", "/term/sessions", `{"cwd":"apps/x","kind":"agent","provider":"fake"}`)
	if err != nil {
		t.Fatal(err)
	}
	var info struct{ ID string }
	_ = json.NewDecoder(resp.Body).Decode(&info)
	resp.Body.Close()
	if resp.StatusCode != 200 || info.ID == "" {
		t.Fatalf("open: %d", resp.StatusCode)
	}
	defer func() {
		if err := m.StopTileSessions("apps/x"); err != nil {
			t.Error(err)
		}
	}()
	follow := func(sid string) (func(), bool) {
		ctx, cancel := context.WithCancel(context.Background())
		resp, err := do(ctx, sid, "GET", "/term/sessions/"+info.ID+"/events?follow=1", "")
		if err != nil || resp.StatusCode != 200 {
			cancel()
			return func() {}, false
		}
		return func() { cancel(); resp.Body.Close() }, true
	}
	waitFor := func(user string, want bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for s.Watching(user, info.ID) != want {
			if time.Now().After(deadline) {
				t.Fatalf("Watching(%s) never became %v", user, want)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	if s.Watching("alice", info.ID) {
		t.Fatal("watching before any follow")
	}
	stopDave, ok := follow(dave) // an admin may follow it…
	if !ok {
		t.Fatal("an admin's follow was refused: the case below isn't exercised")
	}
	{
		waitFor("dave", true)
		if s.Watching("alice", info.ID) { // …which is no watching of alice's
			t.Fatal("another admin's follow counted as alice's")
		}
	}
	stop, ok := follow(alice)
	if !ok {
		t.Fatal("alice's follow refused")
	}
	waitFor("alice", true)
	stop()
	waitFor("alice", false)
	stopDave()
}
