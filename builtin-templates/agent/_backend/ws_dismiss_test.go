package main

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// Dismiss on a decided request's card (POST /ws/sessions/{id}/requests/{rid}/dismiss): the person's own, kept by
// this backend (dismissedMs in the cards), once; a request that still waits is decided, not dismissed (409); the model
// is told nothing and xbind is not called.
func TestWsRequestDismiss(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	add := func(kind, ref, state string) int64 {
		t.Helper()
		q := &wsReq{Run: s.Run, Kind: kind, Ref: ref, Title: "a plan of 2 change(s): " + ref, State: state}
		if err := fx.ag.db.wsAddReq(q); err != nil {
			t.Fatal(err)
		}
		return q.ID
	}
	partial := add(wsReqChangeSet, "cs-partial", "partial")
	failed := add(wsReqChangeSet, "cs-failed", "failed")
	pending := add(wsReqCall, "rq-pending", "pending")
	proposed := add(wsReqChangeSet, "cs-proposed", "proposed")
	retry := add(wsReqSession, "rq-retry", wsReqRetry)
	running := add(wsReqCall, "rq-running", "running")
	applying := add(wsReqChangeSet, "cs-applying", "applying")
	dismiss := func(c caller, run, rid int64) map[string]any {
		t.Helper()
		var out map[string]any
		w := fx.call(t, c, "POST", fmt.Sprintf("/ws/sessions/%d/requests/%d/dismiss", run, rid), nil)
		out = map[string]any{"status": float64(w.Code)}
		fx.json(t, w, w.Code, &out)
		out["status"] = float64(w.Code)
		return out
	}
	cards := func() map[int64]map[string]any {
		t.Helper()
		var out struct {
			Requests []map[string]any `json:"requests"`
		}
		fx.json(t, fx.call(t, wsAlice, "GET", fmt.Sprintf("/ws/sessions/%d/cards", s.Run), nil), 200, &out)
		by := map[int64]map[string]any{}
		for _, r := range out.Requests {
			by[int64(r["id"].(float64))] = r
		}
		return by
	}
	msgs := func() (n int) {
		_ = fx.ag.db.q.QueryRow(`SELECT count(*) FROM messages WHERE run_id=?`, s.Run).Scan(&n)
		return
	}
	xcalls := func() int {
		fx.x.mu.Lock()
		defer fx.x.mu.Unlock()
		return len(fx.x.calls)
	}
	if _, has := cards()[partial]["dismissedMs"]; has {
		t.Fatalf("a card nobody dismissed says it was: %v", cards()[partial])
	}
	m0, x0 := msgs(), xcalls()
	before := nowMs()
	out := dismiss(wsAlice, s.Run, partial)
	at, _ := out["dismissedMs"].(float64)
	if out["status"] != 200.0 || int64(out["id"].(float64)) != partial || int64(at) < before {
		t.Fatalf("dismissing a partly applied plan: %v", out)
	}
	if got := cards()[partial]["dismissedMs"]; got != at {
		t.Fatalf("the cards' dismissedMs: %v, the route said %v", got, at)
	}
	// once: a second dismiss (another device, a double click) keeps the first time
	if again := dismiss(wsAlice, s.Run, partial); again["status"] != 200.0 || again["dismissedMs"] != at {
		t.Fatalf("a second dismiss: %v (first %v)", again, at)
	}
	if out := dismiss(wsAlice, s.Run, failed); out["status"] != 200.0 || cards()[failed]["dismissedMs"] == nil {
		t.Fatalf("dismissing a failed plan: %v", out)
	}
	// nothing told: no message in the conversation, nothing owed to it, xbind not asked
	var owed int
	_ = fx.ag.db.q.QueryRow(`SELECT count(*) FROM ws_requests WHERE run_id=? AND owed=1`, s.Run).Scan(&owed)
	if msgs() != m0 || owed != 0 || xcalls() != x0 {
		t.Fatalf("a dismiss told someone: messages %d→%d, owed %d, xbind calls %d→%d", m0, msgs(), owed, x0, xcalls())
	}
	if r, _ := fx.ag.db.wsReq(partial); r.State != "partial" {
		t.Fatalf("a dismiss changed the request's state: %s", r.State)
	}

	// what still waits for the person is decided, not dismissed; what is still carried out has nothing to dismiss
	for rid, want := range map[int64]string{pending: "still waits for you", proposed: "still waits for you", retry: "still waits for you",
		running: "still being carried out", applying: "still being carried out"} {
		out := dismiss(wsAlice, s.Run, rid)
		if out["status"] != 409.0 || !strings.Contains(fmt.Sprint(out["error"]), want) {
			t.Errorf("request %d: %v (want 409, %q)", rid, out, want)
		}
		if _, has := cards()[rid]["dismissedMs"]; has {
			t.Errorf("request %d was dismissed although it was refused", rid)
		}
	}
	// another session's request, one that doesn't exist, another person: none of it is there
	var other struct {
		Session struct{ ID int64 } `json:"session"`
	}
	fx.json(t, fx.call(t, wsAlice, "POST", "/ws/sessions", map[string]any{"name": "second"}), 200, &other)
	if out := dismiss(wsAlice, other.Session.ID, partial); out["status"] != 404.0 {
		t.Fatalf("a request of another session: %v", out)
	}
	if out := dismiss(wsAlice, s.Run, 99999); out["status"] != 404.0 {
		t.Fatalf("no such request: %v", out)
	}
	bob := caller{from: "user:bob", user: "bob", level: "read"}
	if out := dismiss(bob, s.Run, failed); out["status"] != 404.0 {
		t.Fatalf("bob dismissing alice's: %v", out)
	}
}

// A workspace made by an earlier release — ws_requests without dismissed_ms, a decided request in it — opens: the
// column is added, the row reads as never dismissed, and it can be dismissed.
func TestWsRequestDismissOnAnOlderWorkspace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{agentSchemaBeforeHarness, wsRequestsBeforeDismiss,
		`INSERT INTO ws_requests (run_id, kind, ref, title, state, created_ms, decided_ms, result) VALUES (7, 'changeset', 'cs-1', 'a plan', 'partial', 1790000000000, 1790000100000, '1 of 2 changes applied')`} {
		if _, err := raw.Exec(q); err != nil {
			_ = raw.Close()
			t.Fatalf("seeding the old database: %v", err)
		}
	}
	_ = raw.Close()
	db, err := openDB(path)
	if err != nil {
		t.Fatalf("opening it: %v", err)
	}
	defer db.sql.Close()
	reqs := db.wsReqs(`WHERE run_id=7`)
	if len(reqs) != 1 || reqs[0].Dismissed != 0 || reqs[0].State != "partial" || reqs[0].Result != "1 of 2 changes applied" {
		t.Fatalf("the old row: %+v", reqs)
	}
	at, err := db.wsDismissReq(reqs[0].ID)
	if err != nil || at == 0 {
		t.Fatalf("dismissing it: %d %v", at, err)
	}
	if r, _ := db.wsReq(reqs[0].ID); r.Dismissed != at {
		t.Fatalf("after the dismiss: %+v", r)
	}
	// a second open changes nothing
	if err := db.addWsSchema(); err != nil {
		t.Fatal(err)
	}
	if r, _ := db.wsReq(reqs[0].ID); r.Dismissed != at {
		t.Fatalf("after a second open: %+v", r)
	}
}

// ws_requests as the release before Dismiss left it (frozen): the table and the columns added to it since.
const wsRequestsBeforeDismiss = `
CREATE TABLE ws_requests (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  run_id     INTEGER NOT NULL,
  kind       TEXT    NOT NULL,
  ref        TEXT    NOT NULL,
  call_id    TEXT    NOT NULL DEFAULT '',
  tile       TEXT    NOT NULL DEFAULT '',
  title      TEXT    NOT NULL DEFAULT '',
  method     TEXT    NOT NULL DEFAULT '',
  path       TEXT    NOT NULL DEFAULT '',
  body       BLOB,
  ctype      TEXT    NOT NULL DEFAULT '',
  brief_id   INTEGER NOT NULL DEFAULT 0,
  state      TEXT    NOT NULL DEFAULT 'pending',
  outcome    TEXT    NOT NULL DEFAULT '',
  owed       INTEGER NOT NULL DEFAULT 0,
  msg_id     INTEGER NOT NULL DEFAULT 0,
  created_ms INTEGER NOT NULL DEFAULT 0,
  decided_ms INTEGER NOT NULL DEFAULT 0
, grant_scope TEXT NOT NULL DEFAULT '', grant_until_ms INTEGER NOT NULL DEFAULT 0, decided_by TEXT NOT NULL DEFAULT '', decided_via TEXT NOT NULL DEFAULT '',
  result_status INTEGER NOT NULL DEFAULT 0, result TEXT NOT NULL DEFAULT '', expires_ms INTEGER NOT NULL DEFAULT 0, replaces INTEGER NOT NULL DEFAULT 0,
  replaced_by INTEGER NOT NULL DEFAULT 0);
CREATE INDEX idx_ws_requests_run ON ws_requests(run_id, id);
CREATE UNIQUE INDEX idx_ws_requests_ref ON ws_requests(kind, ref);
`
