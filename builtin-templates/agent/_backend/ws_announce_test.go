package main

// What a turn files is announced when the turn ends (xbin D383;
// ws_announce.go): a turn's tool call files with the mark, xbind's answer
// says it holds the notification, and the turn's end — however it ends —
// names it in one announcement. What the person's own click files carries
// no mark; an xbind before D383 reads none, and nothing is announced.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
)

const wsAnnounceCall = `{"tile":"apps/invoices","method":"POST","path":"/invoices/paid","body":"{\"ids\":[1]}","why":"Mark invoice 1 as paid"}`

func (fx *wsFix) marked(t *testing.T, run int64) []int64 {
	t.Helper()
	return scanIDs(fx.ag.db.q.Query(`SELECT id FROM ws_requests WHERE run_id=? AND announce=1 ORDER BY id`, run))
}

// filed is run's request rows, marked or not: once a filing is there it
// stays (its mark goes with the announcement).
func (fx *wsFix) filed(t *testing.T, run int64) []int64 {
	t.Helper()
	return scanIDs(fx.ag.db.q.Query(`SELECT id FROM ws_requests WHERE run_id=? ORDER BY id`, run))
}

// A turn that files and then answers: held while it runs — xbind holds it,
// the row is marked, nothing is announced — and announced at its end.
func TestWsAnnounceAtTheTurnsEnd(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	f := fakeOf(fx.ag)
	var mid []string
	var midMarked []int64
	f.on(forRun(s.Run, lastUser("mark it paid")), callTools(tc("a1", "tile_call", wsAnnounceCall))).once()
	f.on(forRun(s.Run, lastTool("tile_call")), func(r LLMRequest) (LLMReply, error) {
		mid, midMarked = fx.x.announcedIDs(), fx.marked(t, s.Run) // the turn still runs
		return say("It waits for your approval.")(r)
	}).once()
	fx.say(t, s, "mark it paid")
	fx.idle(t, s)
	req := fx.x.pending(t)
	if len(mid) != 0 || len(midMarked) != 1 {
		t.Fatalf("mid-turn: announced %v, marked %v", mid, midMarked)
	}
	waitFor(t, "the announcement", func() bool { return slices.Equal(fx.x.announcedIDs(), []string{req.ID}) })
	waitFor(t, "the row unmarked", func() bool { return len(fx.marked(t, s.Run)) == 0 })
	// the next turn files nothing: nothing more is announced
	f.on(forRun(s.Run, lastUser("thanks")), say("You're welcome.")).once()
	fx.say(t, s, "thanks")
	fx.idle(t, s)
	if got := fx.x.announcedIDs(); len(got) != 1 {
		t.Fatalf("announced again: %v", got)
	}
}

// Every way a turn ends announces what it filed: an error, an interrupt and
// a cancel mid-turn (a halt cancels the run), and a park on its person.
// The test waits for the filing's row, not its mark: a turn that errs
// right after filing announces and unmarks it at once, and on a loaded
// machine that was over before the test first looked (it waited for a
// mark already gone: TestWsAnnounceAnErrorEndingBeforeTheLook). Where the
// turn is held mid-call, the mark is there to see until its end.
func TestWsAnnounceEveryEnding(t *testing.T) {
	for _, end := range []string{"error", "interrupt", "cancel", "park"} {
		t.Run(end, func(t *testing.T) {
			fx := newWsFix(t)
			s := fx.main(t)
			f := fakeOf(fx.ag)
			gate := "announce-" + end
			f.on(forRun(s.Run, lastUser("go")), callTools(tc("a1", "tile_call", wsAnnounceCall))).once()
			switch end {
			case "error":
				f.on(forRun(s.Run, lastTool("tile_call")), fail("the model broke")).once()
			default:
				f.on(forRun(s.Run, lastTool("tile_call")), say("never")).block(gate)
			}
			fx.say(t, s, "go")
			waitFor(t, "the filing", func() bool { return len(fx.filed(t, s.Run)) == 1 })
			req := fx.x.pending(t)
			if end != "error" {
				waitFor(t, "the call in flight", func() bool { return f.inFlight() > 0 })
				if n := len(fx.marked(t, s.Run)); n != 1 {
					t.Fatalf("mid-turn, the filing's row: %d marked", n)
				}
			}
			switch end {
			case "interrupt":
				waitFor(t, "the call in flight", func() bool { return f.inFlight() > 0 })
				_, _, _ = fx.ag.queue(s.Run, inboxInterrupt, inboxBody{Reason: "stop"}, "")
				fx.ag.eng.Signal(s.Run, errInterrupt)
			case "cancel":
				waitFor(t, "the call in flight", func() bool { return f.inFlight() > 0 })
				_, _, _ = fx.ag.queue(s.Run, inboxCancel, inboxBody{Reason: "stop"}, "")
				fx.ag.eng.Signal(s.Run, errCancel)
			case "park":
				waitFor(t, "the call in flight", func() bool { return f.inFlight() > 0 })
				if len(fx.x.announcedIDs()) != 0 {
					t.Fatal("announced mid-turn")
				}
				if err := fx.ag.db.setStatus(s.Run, statusWaiting, 0, "", ""); err != nil { // as an ask parks it
					t.Fatal(err)
				}
			}
			waitFor(t, "the announcement", func() bool { return slices.Equal(fx.x.announcedIDs(), []string{req.ID}) })
			waitFor(t, "the row unmarked", func() bool { return len(fx.marked(t, s.Run)) == 0 })
			if end != "error" {
				f.release(gate)
			}
			fx.idle(t, s)
			if got := fx.x.announcedIDs(); len(got) != 1 {
				t.Fatalf("announced %v", got)
			}
		})
	}
}

// A turn that errs right after it files: the test looks only once the
// announcement is made — the order a loaded machine gave
// TestWsAnnounceEveryEnding/error, whose wait for the row's mark then
// never saw one. The filing is there, unmarked: its mark was read inside
// the turn's end and went with the announcement, which names it. (The
// mark can't come late: the row is written, marked, inside the tool call,
// and the batch waits for its calls before the turn calls the model
// again or ends.)
func TestWsAnnounceAnErrorEndingBeforeTheLook(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	f := fakeOf(fx.ag)
	f.on(forRun(s.Run, lastUser("go")), callTools(tc("a1", "tile_call", wsAnnounceCall))).once()
	f.on(forRun(s.Run, lastTool("tile_call")), fail("the model broke")).once()
	fx.say(t, s, "go")
	waitFor(t, "an announcement", func() bool { return len(fx.x.announcedIDs()) > 0 })
	fx.idle(t, s)
	req := fx.x.pending(t)
	if got := fx.x.announcedIDs(); !slices.Equal(got, []string{req.ID}) {
		t.Fatalf("announced %v, filed %s", got, req.ID)
	}
	if rows := fx.filed(t, s.Run); len(rows) != 1 {
		t.Fatalf("the filing's rows: %v", rows)
	}
	waitFor(t, "the row unmarked", func() bool { return len(fx.marked(t, s.Run)) == 0 })
	if r, _ := fx.ag.db.getRun(s.Run); r.Status != statusError {
		t.Fatalf("the turn ended %s, not in an error", r.Status)
	}
}

// A plan a turn proposed is announced as a change set.
func TestWsAnnounceProposals(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	ctx := withToolCall(context.Background(), "c1")
	cs, err := fx.x.ProposePlan(ctx, s.Handle, "a plan", nil)
	if err != nil || cs.AnnounceBy == "" {
		t.Fatalf("the plan: %+v %v", cs, err)
	}
	row := &wsReq{Run: s.Run, Kind: wsReqChangeSet, Ref: cs.ID, State: "proposed", Announce: cs.AnnounceBy != ""}
	if err := fx.ag.db.wsAddReq(row); err != nil {
		t.Fatal(err)
	}
	runTurnEnd(fx.ag.db, &Run{ID: s.Run}, turnAnswered, outcomeAnswered, "")
	waitFor(t, "the plan announced", func() bool { return slices.Equal(fx.x.announcedIDs(), []string{cs.ID}) })
}

// What a click files carries no mark: nothing to announce at any turn's end.
func TestWsAnnounceNotForAClick(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	r, err := fx.x.Ask(context.Background(), s.Handle, wsCall{Method: "POST", Path: "/api/apps/invoices/x"}, "")
	if err != nil || r.AnnounceBy != 0 {
		t.Fatalf("a click's filing: %+v %v", r, err)
	}
}

// An xbind before D383: no announceBy in its answer — the row isn't marked,
// and the turn's end announces nothing.
func TestWsAnnounceOlderXbind(t *testing.T) {
	fx := newWsFix(t)
	fx.x.noAnnounce = true
	s := fx.main(t)
	f := fakeOf(fx.ag)
	f.on(forRun(s.Run, lastUser("mark it paid")), callTools(tc("a1", "tile_call", wsAnnounceCall))).once()
	f.on(forRun(s.Run, lastTool("tile_call")), say("It waits.")).once()
	fx.say(t, s, "mark it paid")
	fx.idle(t, s)
	fx.x.pending(t)
	if m := fx.marked(t, s.Run); len(m) != 0 || fx.x.count("Announce") != 0 {
		t.Fatalf("marked %v, calls %v", m, fx.x.calls)
	}
}

// The word didn't reach xbind: the row stays marked, and goes at the next
// turn's end — or from the next backend at its start, for a turn that has
// ended (a turn still running is left to its own end).
func TestWsAnnounceNotReachedGoesLater(t *testing.T) {
	fx := newWsFix(t)
	s := fx.main(t)
	f := fakeOf(fx.ag)
	fx.x.mu.Lock()
	fx.x.announceDown = true
	fx.x.mu.Unlock()
	f.on(forRun(s.Run, lastUser("mark it paid")), callTools(tc("a1", "tile_call", wsAnnounceCall))).once()
	f.on(forRun(s.Run, lastTool("tile_call")), say("It waits.")).once()
	fx.say(t, s, "mark it paid")
	fx.idle(t, s)
	req := fx.x.pending(t)
	waitFor(t, "the attempt", func() bool {
		fx.x.mu.Lock()
		defer fx.x.mu.Unlock()
		return fx.x.announceTries > 0
	})
	if m := fx.marked(t, s.Run); len(m) != 1 {
		t.Fatalf("not reached, unmarked: %v", m)
	}
	fx.x.mu.Lock()
	fx.x.announceDown = false
	fx.x.mu.Unlock()
	// the next backend's start: the turn has ended, so its rows go
	fx.ag.wsAnnounceLeft()
	if got := fx.x.announcedIDs(); !slices.Equal(got, []string{req.ID}) || len(fx.marked(t, s.Run)) != 0 {
		t.Fatalf("at the next start: announced %v, marked %v", got, fx.marked(t, s.Run))
	}
	// a running turn's rows wait for its own end
	_, _ = fx.ag.db.q.Exec(`UPDATE ws_requests SET announce=1 WHERE ref=?`, req.ID)
	_, _ = fx.ag.db.q.Exec(`UPDATE runs SET status='running' WHERE id=?`, s.Run)
	fx.ag.wsAnnounceLeft()
	_, _ = fx.ag.db.q.Exec(`UPDATE runs SET status='idle' WHERE id=?`, s.Run)
	if got := fx.x.announcedIDs(); len(got) != 1 {
		t.Fatalf("a running turn's filing announced at the start: %v", got)
	}
}

// On the wire: a turn's filing — a request, a plan, admin changes — carries
// ?announce=turn and its answer's announceBy is read; a click's carries
// none; the announcement is one POST of both lists.
func TestWsAnnounceOnTheWire(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	xbind := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.RequestURI()+" "+string(body))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/xbin/delegate/announce":
			fmt.Fprint(w, `{"requests":["r1"],"changesets":["cs1"],"unknown":[]}`)
		case r.URL.Query().Get("announce") == "turn":
			fmt.Fprint(w, `{"id":"r1","state":"pending","expires":"2026-12-21T10:00:00Z","announceBy":"2026-12-20T10:10:00Z"}`)
		default:
			fmt.Fprint(w, `{"id":"r2","state":"pending","expires":"2026-12-21T10:00:00Z"}`)
		}
	})
	h := wsHTTP{via: &http.Client{Transport: rtFunc(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		xbind.ServeHTTP(rec, r)
		resp := rec.Result()
		resp.Request = r
		return resp, nil
	})}}
	turn := withToolCall(context.Background(), "c1")
	r1, err := h.Ask(turn, "h1", wsCall{Method: "POST", Path: "/api/apps/x/y", Body: []byte(`{}`)}, "")
	if err != nil || r1.AnnounceBy == 0 {
		t.Fatalf("a turn's filing: %+v %v", r1, err)
	}
	r2, err := h.Ask(context.Background(), "h1", wsCall{Method: "POST", Path: "/api/apps/x/y", Body: []byte(`{}`)}, "")
	if err != nil || r2.AnnounceBy != 0 {
		t.Fatalf("a click's filing: %+v %v", r2, err)
	}
	if _, err := h.ProposePlan(turn, "h1", "p", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Propose(turn, "h1", "p", nil); err != nil {
		t.Fatal(err)
	}
	got, err := h.Announce(context.Background(), "h1", []string{"r1"}, []string{"cs1"})
	if err != nil || !slices.Equal(got.Requests, []string{"r1"}) || !slices.Equal(got.Changesets, []string{"cs1"}) {
		t.Fatalf("the announcement: %+v %v", got, err)
	}
	mu.Lock()
	defer mu.Unlock()
	want := []string{"POST /api/xbin/delegate/requests?announce=turn ", "POST /api/xbin/delegate/requests ", "POST /api/xbin/delegate/plans?announce=turn ",
		"POST /api/xbin/delegate/changesets?announce=turn ", `POST /api/xbin/delegate/announce {"changesets":["cs1"],"requests":["r1"]}`}
	if len(seen) != len(want) {
		t.Fatalf("calls: %q", seen)
	}
	for i, w := range want {
		if !strings.HasPrefix(seen[i], w) {
			t.Fatalf("call %d: %q, want %q…", i, seen[i], w)
		}
	}
	var in map[string]any
	_ = json.Unmarshal([]byte(strings.TrimPrefix(seen[0], want[0])), &in)
	if _, ok := in["announce"]; ok {
		t.Fatalf("the mark rides the body: %s", seen[0])
	}
}
