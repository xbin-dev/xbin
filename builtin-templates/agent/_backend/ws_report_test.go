package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The feedback run (2026-11-17): of a Codex tile agent that ran thirty
// commands and changed two files, tile_agent_result said "Files changed:
// none reported. Commands it ran to check: none recorded — nothing here
// shows the work was verified", and the workspace agent told its person
// the work was unverified. Two causes, both in how the report reads the
// session's log: a command's title and kind are on its tool.call and its
// exit code on the tool.update that ends it (the scripted agent sends one
// event with both; Codex two), and only the log's last 400 events were
// read — which an agent that streams its answer fills with the answer.
func TestWsAgentReportReadsTheWholeTurn(t *testing.T) {
	type ev struct {
		Seq  int            `json:"seq"`
		Type string         `json:"type"`
		Data map[string]any `json:"data"`
	}
	var log []ev
	add := func(typ string, data map[string]any) { log = append(log, ev{len(log) + 1, typ, data}) }
	// an earlier turn, whose command and file are not this report's
	add("message.delta", map[string]any{"role": "user", "text": "first brief"})
	add("tool.call", map[string]any{"id": "c0", "title": "rm -rf old", "kind": "execute", "status": "in_progress"})
	add("tool.update", map[string]any{"id": "c0", "status": "completed", "exitCode": 0})
	add("files.changed", map[string]any{"changes": []any{map[string]any{"path": "old.go", "add": 9, "del": 9}}})
	add("turn.end", map[string]any{"turn": 1, "stopReason": "end_turn"})
	// the turn: a prompt, a steered message, commands as Codex logs them, an edit, then a long streamed answer
	add("message.delta", map[string]any{"role": "user", "text": "the brief"})
	add("message.delta", map[string]any{"role": "user", "text": "also the header", "steered": true})
	for i := range 25 {
		id := fmt.Sprintf("c%d", i+1)
		add("tool.call", map[string]any{"id": id, "title": fmt.Sprintf("ls dir%d", i+1), "kind": "execute", "status": "in_progress"})
		add("tool.update", map[string]any{"id": id, "status": "completed", "exitCode": 0})
	}
	add("tool.call", map[string]any{"id": "e1", "title": "Editing files", "kind": "edit", "status": "in_progress"})
	add("tool.update", map[string]any{"id": "e1", "status": "completed"})
	add("files.changed", map[string]any{"toolCallId": "e1", "changes": []any{map[string]any{"path": "index.html", "add": 12, "del": 1}}})
	add("tool.call", map[string]any{"id": "t1", "title": "go test ./...", "kind": "execute", "status": "in_progress"})
	add("tool.update", map[string]any{"id": "t1", "status": "failed", "exitCode": 1})
	add("tool.update", map[string]any{"id": "t1", "status": "failed", "exitCode": 1}) // said twice: listed once
	for i := range 900 {
		add("message.delta", map[string]any{"role": "agent", "text": fmt.Sprintf("w%d ", i)})
	}
	add("turn.end", map[string]any{"turn": 2, "stopReason": "end_turn"})
	reads := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reads++
		var before, limit int
		fmt.Sscan(r.URL.Query().Get("before"), &before)
		fmt.Sscan(r.URL.Query().Get("limit"), &limit)
		end := len(log)
		if before > 0 {
			end = before - 1
		}
		start := max(0, end-limit)
		next := 0
		if start < end {
			next = log[start].Seq
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"events": log[start:end], "hasOlder": start > 0, "nextBefore": next})
	}))
	defer srv.Close()
	h := wsHTTP{via: &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", srv.Listener.Addr().String())
	}}}}
	rep, err := h.AgentReport(context.Background(), "h1", "s1")
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Files) != 1 || rep.Files[0] != (wsFileStat{Path: "index.html", Add: 12, Del: 1}) {
		t.Errorf("the turn's files: %+v — want index.html alone (the earlier turn's old.go is not this turn's)", rep.Files)
	}
	last := ""
	if n := len(rep.Verified); n > 0 {
		last = rep.Verified[n-1]
	}
	if len(rep.Verified) != wsReportCommands+1 || rep.Verified[0] != "(6 earlier commands not shown)" || last != "go test ./... → exit 1" || strings.Contains(strings.Join(rep.Verified, " "), "rm -rf old") {
		t.Errorf("the turn's commands (%d): first %q, last %q — want the last %d of 26, the failed test run last and once", len(rep.Verified), rep.Verified[0], last, wsReportCommands)
	}
	if rep.Turn != 2 || rep.Status != "end_turn" || !strings.HasPrefix(rep.Answer, "w0 w1 ") || !strings.HasSuffix(rep.Answer, "w899") {
		t.Errorf("the answer: turn %d, %s, %q…", rep.Turn, rep.Status, clip(rep.Answer, 40))
	}
	if reads != 3 {
		t.Errorf("%d reads of the log, want the tail and the two pages before it back to the prompt", reads)
	}
}

// wsReportXbind is a made-up xbind that serves a session's log as pages
// (the events route, live — or, with history, only the history route, a
// page of it carrying the past session's meta); h reads it.
func wsReportXbind(t *testing.T, log []map[string]any, history bool, meta map[string]any) (h wsHTTP, reads *[]string) {
	t.Helper()
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.URL.Path+"?"+r.URL.RawQuery)
		if strings.HasPrefix(r.URL.Path, "/api/xbin/term/sessions/") == history {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"no such session"}`))
			return
		}
		var before, limit int
		fmt.Sscan(r.URL.Query().Get("before"), &before)
		fmt.Sscan(r.URL.Query().Get("limit"), &limit)
		end := len(log)
		if before > 0 {
			end = before - 1
		}
		start := max(0, end-limit)
		next := 0
		if start < end {
			next = start + 1
		}
		page := map[string]any{"events": log[start:end], "hasOlder": start > 0, "nextBefore": next}
		if history {
			page["meta"] = meta
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(page)
	}))
	t.Cleanup(srv.Close)
	return wsHTTP{via: &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", srv.Listener.Addr().String())
	}}}}, &got
}

// The restyle run (2026-11-30, v0.3.87): of six tile agents, the reports
// of the two that took screenshots of their tiles (bx preview, then a look
// at the picture) wouldn't open — four tries, the same error each time.
// xbind's log keeps what a coding agent's tool returned as it came, and a
// picture comes as an image content block, its bytes in base64: a page of
// 400 such events is megabytes, and the report read at most 1 MiB of a page
// and decoded it as one document — "unexpected EOF", every time. The report
// needs none of it: a page is read event by event, what it carries past the
// report's few fields is skipped, and a page may be as big as xbind's log.
func TestWsAgentReportReadsPastPictures(t *testing.T) {
	shot := strings.Repeat("iVBORw0KGgoAAAANSUhEUgAA", 400<<10/24) // ~400 KiB of a PNG's base64, as a 300 KiB screenshot is
	var log []map[string]any
	add := func(typ string, data map[string]any) {
		log = append(log, map[string]any{"seq": len(log) + 1, "ts": 1, "type": typ, "data": data})
	}
	add("message.delta", map[string]any{"role": "user", "text": "restyle the tile"})
	for i := range 6 {
		id := fmt.Sprintf("p%d", i)
		add("tool.call", map[string]any{"id": id + "x", "title": "bx preview apps/epd-tile-llm --out shot.png", "kind": "execute", "status": "in_progress"})
		add("tool.update", map[string]any{"id": id + "x", "status": "completed", "exitCode": 0,
			"rawOutput": map[string]any{"output": "wrote shot.png"}, "terminalOutput": strings.Repeat("log line\n", 2000)})
		add("tool.call", map[string]any{"id": id, "title": "Read shot.png", "kind": "read", "status": "in_progress", "locations": []any{map[string]any{"path": "shot.png"}}})
		add("tool.update", map[string]any{"id": id, "status": "completed",
			"content": []any{map[string]any{"type": "content", "content": map[string]any{"type": "image", "data": shot, "mimeType": "image/png"}}}})
	}
	add("tool.call", map[string]any{"id": "e1", "title": "Edit style.css", "kind": "edit", "status": "completed"})
	add("files.changed", map[string]any{"toolCallId": "e1", "changes": []any{map[string]any{"path": "style.css", "add": 40, "del": 12, "patch": strings.Repeat("+x\n", 5000)}}})
	// an event whose fields aren't the shapes the report knows: read past, never the read's end
	add("tool.update", map[string]any{"id": map[string]any{"odd": true}, "status": 7, "exitCode": "zero"})
	add("message.delta", map[string]any{"role": "agent", "text": "Restyled: the header is the dark theme now."})
	add("turn.end", map[string]any{"turn": 1, "stopReason": "end_turn"})
	if raw, _ := json.Marshal(log); len(raw) < 2*wsReadMax {
		t.Fatalf("the page is %d bytes: the test wants one well past the old 1 MiB read", len(raw))
	}
	h, _ := wsReportXbind(t, log, false, nil)
	rep, err := h.AgentReport(context.Background(), "h1", "s1")
	if err != nil {
		t.Fatalf("the report of a session that looked at its screenshots: %v", err)
	}
	if rep.Answer != "Restyled: the header is the dark theme now." || rep.Turn != 1 || rep.Status != "end_turn" {
		t.Errorf("the answer: %q (turn %d, %s)", rep.Answer, rep.Turn, rep.Status)
	}
	if len(rep.Files) != 1 || rep.Files[0] != (wsFileStat{Path: "style.css", Add: 40, Del: 12}) {
		t.Errorf("the files: %+v", rep.Files)
	}
	if len(rep.Verified) != 6 || rep.Verified[0] != "bx preview apps/epd-tile-llm --out shot.png → exit 0" {
		t.Errorf("the commands: %q", rep.Verified)
	}
	if rep.Ended {
		t.Error("a live session's report says it was read from history")
	}
}

// Every way the report's read fails says why, in words the model can act
// on — never a decoder's bare "unexpected EOF". An ended session is read
// from xbind's history, with what that record says of continuing it.
func TestWsAgentReportNamesWhyItCantRead(t *testing.T) {
	log := []map[string]any{
		{"seq": 1, "type": "message.delta", "data": map[string]any{"role": "user", "text": "go"}},
		{"seq": 2, "type": "message.delta", "data": map[string]any{"role": "agent", "text": "done"}},
		{"seq": 3, "type": "turn.end", "data": map[string]any{"turn": 1, "stopReason": "end_turn"}},
	}
	// ended: the history route answers, with its meta
	h, reads := wsReportXbind(t, log, true, map[string]any{"id": "s1", "loadable": true, "resumeGone": "its transcript was in the home that was replaced"})
	rep, err := h.AgentReport(context.Background(), "h1", "s1")
	if err != nil || !rep.Ended || rep.Resume == nil || !rep.Resume.Loadable || rep.Resume.Gone != "its transcript was in the home that was replaced" || rep.Answer != "done" {
		t.Fatalf("an ended session's report: %+v %v (reads %q)", rep, err, *reads)
	}
	// neither live nor kept: no transcript
	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"no such past session"}`))
	}))
	defer empty.Close()
	via := func(srv *httptest.Server) wsHTTP {
		return wsHTTP{via: &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", srv.Listener.Addr().String())
		}}}}
	}
	_, err = via(empty).AgentReport(context.Background(), "h1", "s1")
	if !errors.Is(err, errWsNoTranscript) {
		t.Fatalf("a session xbind keeps nothing of: %v", err)
	}
	row := &wsAgentRow{ID: 3, Tile: "apps/epd-tile-lotus", Status: "ended"}
	if said, err := wsReportUnread(row, err); err != nil || !strings.Contains(said, "no transcript") || !strings.Contains(said, "can't be continued") {
		t.Fatalf("the words for it: %q %v", said, err)
	}
	// an answer cut in the middle of a page
	cut := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"events":[{"seq":1,"type":"message.delta","data":{"role":"user","text":"go"}},{"seq":2,"type":"tool.update","data":{"content":"iVBORw0KGgo`))
	}))
	defer cut.Close()
	_, err = via(cut).AgentReport(context.Background(), "h1", "s1")
	if !errors.Is(err, errWsLogCut) || !strings.Contains(err.Error(), "ended in the middle (1 events in)") {
		t.Fatalf("a cut page: %v", err)
	}
	if said, err := wsReportUnread(row, err); err != nil || !strings.Contains(said, "Its report couldn't be read: the log could not be read: xbin's answer ended in the middle") || !strings.Contains(said, "once more") {
		t.Fatalf("the words for a cut page: %q %v", said, err)
	}
	// a refusal: xbind's status, code and words, verbatim and quoted, beside what to do
	refused := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"terminal access to this tile was revoked","refusal":"policy"}`))
	}))
	defer refused.Close()
	_, err = via(refused).AgentReport(context.Background(), "h1", "s1")
	_, err = wsReportUnread(row, err)
	if err == nil || !strings.Contains(err.Error(), "403 policy «terminal access to this tile was revoked»") || !strings.Contains(err.Error(), "tile agent #3's log") {
		t.Fatalf("a refused read: %v", err)
	}
	// a page whose body isn't one
	html := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("<html>bad gateway</html>")) }))
	defer html.Close()
	if _, err = via(html).AgentReport(context.Background(), "h1", "s1"); !errors.Is(err, errWsLogCut) || !strings.Contains(err.Error(), "isn't a page of events") {
		t.Fatalf("a body that isn't JSON: %v", err)
	}
}
