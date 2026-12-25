package inbox

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"

	"github.com/xbin-dev/xbin/internal/events"
)

func buttons() []Button {
	return []Button{
		{Action: Action{ID: "archive", Label: "Archive", Icon: "archive"}, Call: &ActionCall{Method: "POST", Path: "/api/apps/cal/archive", Body: json.RawMessage(`{"secret":"m-1"}`)}},
		{Action: Action{ID: "reply", Label: "Reply…", Input: &ActionInput{Placeholder: "Your words", Button: "Send"}}, Call: &ActionCall{Method: "POST", Path: "/api/apps/cal/reply"}},
		{Action: Action{ID: "see", Label: "Open", Open: "c/apps/cal/#m-1"}},
	}
}

func (r *rig) refused(err error, code string) *ActError {
	r.t.Helper()
	e, ok := IsActError(err)
	if !ok || e.Code != code {
		r.t.Fatalf("err %v (%+v), want %s", err, e, code)
	}
	return e
}

// covers D423 — a notification's buttons: the row shows what they are called
// and never what they do; one press of a send runs; done, the row is
// resolved by who pressed it, and the phones that hold it are told.
func TestActOnce(t *testing.T) {
	r := newStore(t, nil)
	var cleared []Cleared
	r.s.OnCleared(func(c Cleared) { cleared = append(cleared, c) })
	res := r.add(Note{User: "ann", Ref: "m1", Title: "Mail", Actions: buttons(), TileIs: "i1", Push: &Push{State: PushPushed, Devices: 1, Delivered: 1}})
	row, _ := r.s.Get("ann", res.ID)
	raw, _ := json.Marshal(row)
	for _, private := range []string{"/api/", "secret", "POST"} {
		if strings.Contains(string(raw), private) {
			t.Fatalf("the row says what a button does (%s): %s", private, raw)
		}
	}
	if len(row.Actions) != 3 || row.Actions[1].Input.Button != "Send" || row.Actions[2].Open != "c/apps/cal/#m-1" || row.Acted != nil {
		t.Fatalf("row: %s", raw)
	}
	look, err := r.s.LookAct("ann", res.ID, "archive", 1)
	if err != nil || look.Of != "i1" || look.Call.Path != "/api/apps/cal/archive" || string(look.Call.Body) != `{"secret":"m-1"}` {
		t.Fatalf("look: %+v %v", look, err)
	}
	// refused, and nothing marked: someone else's row, an unknown one, no
	// such button, one that opens, another send's count
	for _, c := range []struct {
		user, id, action string
		count            int
		code             string
	}{
		{"bob", res.ID, "archive", 1, "gone"}, {"ann", "n_00000000000000000000", "archive", 1, "gone"}, {"ann", "../x", "archive", 1, "gone"},
		{"ann", res.ID, "delete", 1, "action"}, {"ann", res.ID, "", 1, "action"}, {"ann", res.ID, "see", 1, "action"},
		{"ann", res.ID, "archive", 0, "stale"}, {"ann", res.ID, "archive", 2, "stale"},
	} {
		_, err := r.s.BeginAct(c.user, c.id, c.action, c.count, ViaWeb)
		r.refused(err, c.code)
	}
	if row, _ := r.s.Get("ann", res.ID); row.Acted != nil {
		t.Fatalf("a refused press marked the row: %+v", row.Acted)
	}

	act, err := r.s.BeginAct("ann", res.ID, "archive", 1, "device:ph")
	if err != nil {
		t.Fatal(err)
	}
	row, _ = r.s.Get("ann", res.ID)
	if row.Acted == nil || *row.Acted != (Acted{Action: "archive", State: ActRunning, Via: "device:ph", At: r.c.now().Unix()}) || row.State != Unread {
		t.Fatalf("running: %+v", row)
	}
	_, err = r.s.BeginAct("ann", res.ID, "reply", 1, ViaWeb)
	if e := r.refused(err, "acted"); e.Row.Acted.State != ActRunning || !strings.Contains(e.Msg, "Archive") {
		t.Fatalf("a second press while one runs: %+v", e)
	}
	row, counts, seq, err := r.s.FinishAct("ann", act, "", false)
	if err != nil || row.State != Resolved || row.Via != "device:ph" || row.Acted.State != ActDone || row.Acted.Why != "" || counts.Unread != 0 || seq == 0 {
		t.Fatalf("done: %+v %+v %v", row, counts, err)
	}
	if len(cleared) != 1 || cleared[0].Rows[0] != (ClearedRow{ID: res.ID, Via: "device:ph"}) {
		t.Fatalf("cleared: %+v", cleared)
	}
	// one whose press was answered before it ended: its own device is told too
	late := r.add(Note{User: "ann", Ref: "m2", Title: "Mail 2", Actions: buttons(), Push: &Push{State: PushPushed, Devices: 1, Delivered: 1}})
	act, err = r.s.BeginAct("ann", late.ID, "archive", 1, "device:ph")
	if err != nil {
		t.Fatal(err)
	}
	if row, _, _, err := r.s.FinishAct("ann", act, "", true); err != nil || row.Via != "device:ph" || len(cleared) != 2 || cleared[1].Rows[0] != (ClearedRow{ID: late.ID}) {
		t.Fatalf("late: %+v %+v %v", row, cleared, err)
	}
	// answered: again is refused with what the first did, restored to the
	// inbox too — its calls are gone
	_, err = r.s.BeginAct("ann", res.ID, "archive", 1, ViaWeb)
	if e := r.refused(err, "acted"); e.Row.Acted.State != ActDone || e.Row.Acted.Via != "device:ph" {
		t.Fatalf("a second press: %+v", e.Row.Acted)
	}
	if _, _, _, err := r.s.SetState("ann", Selector{IDs: []string{res.ID}}, OpRestore, ViaWeb); err != nil {
		t.Fatal(err)
	}
	_, err = r.s.BeginAct("ann", res.ID, "archive", 1, ViaWeb)
	r.refused(err, "acted")
}

// A failure leaves the row as it was, unread, with the reason; the person
// may press again. A send taken over meanwhile is another notification: the
// earlier press's end isn't written on it, and its old count is stale.
func TestActFailedAndTakenOver(t *testing.T) {
	r := newStore(t, nil)
	res := r.add(Note{User: "ann", Ref: "m1", Title: "Mail", Actions: buttons()})
	act, err := r.s.BeginAct("ann", res.ID, "archive", 1, ViaWeb)
	if err != nil {
		t.Fatal(err)
	}
	row, counts, _, err := r.s.FinishAct("ann", act, "cal answered 500.", false)
	if err != nil || row.State != Unread || counts.Unread != 1 || *row.Acted != (Acted{"archive", ActFailed, ViaWeb, r.c.now().Unix(), "cal answered 500."}) {
		t.Fatalf("failed: %+v %v", row, err)
	}
	// finished twice (a late answer): nothing more
	if again, _, _, _ := r.s.FinishAct("ann", act, "", false); again.State != Unread || again.Acted.State != ActFailed {
		t.Fatalf("finished twice: %+v", again)
	}
	act, err = r.s.BeginAct("ann", res.ID, "reply", 1, ViaWeb)
	if err != nil {
		t.Fatalf("again after a failure: %v", err)
	}
	r.add(Note{User: "ann", Ref: "m1", Title: "Mail 2", Actions: buttons()[:1]})
	row, _, _, err = r.s.FinishAct("ann", act, "", false)
	if err != nil || row.State != Unread || row.Acted != nil || row.Count != 2 || len(row.Actions) != 1 {
		t.Fatalf("a send took the row over: %+v %v", row, err)
	}
	_, err = r.s.BeginAct("ann", res.ID, "archive", 1, ViaWeb)
	r.refused(err, "stale")
	if _, err = r.s.BeginAct("ann", res.ID, "archive", 2, ViaWeb); err != nil {
		t.Fatal(err)
	}
	// …and a send without buttons leaves none, nor their calls
	r.add(Note{User: "ann", Ref: "m1", Title: "Mail 3"})
	_, err = r.s.BeginAct("ann", res.ID, "archive", 3, ViaWeb)
	r.refused(err, "action")
}

// A notification put away can't be acted on; its source resolving it while
// the call runs (an archive that takes its own notification back) keeps the
// source's word and the act's end.
func TestActAndState(t *testing.T) {
	r := newStore(t, nil)
	a := r.add(Note{User: "ann", Ref: "a", Title: "A", Actions: buttons()})
	b := r.add(Note{User: "ann", Ref: "b", Title: "B", Actions: buttons()})
	if _, _, _, err := r.s.SetState("ann", Selector{IDs: []string{a.ID}}, OpDismiss, ViaWeb); err != nil {
		t.Fatal(err)
	}
	_, err := r.s.LookAct("ann", a.ID, "archive", 1)
	r.refused(err, "live")
	// one whose time passed, before anything touched the inbox
	late := r.add(Note{User: "ann", Ref: "c", Title: "C", Actions: buttons(), Expires: r.c.now().Add(time.Minute)})
	r.c.add(2 * time.Minute)
	_, err = r.s.LookAct("ann", late.ID, "archive", 1)
	r.refused(err, "live")
	act, err := r.s.BeginAct("ann", b.ID, "archive", 1, ViaWeb)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.Resolve("ann", SenderTile, "apps/cal", []string{"b"}, Resolved); err != nil {
		t.Fatal(err)
	}
	row, _, _, err := r.s.FinishAct("ann", act, "", false)
	if err != nil || row.State != Resolved || row.Via != ViaSource || row.Acted.State != ActDone {
		t.Fatalf("resolved by its source meanwhile: %+v %v", row, err)
	}
}

// Of many presses at once one runs.
func TestActRace(t *testing.T) {
	r := newStore(t, nil)
	res := r.add(Note{User: "ann", Title: "Mail", Actions: buttons()})
	var wg sync.WaitGroup
	var mu sync.Mutex
	won := 0
	for range 16 {
		wg.Go(func() {
			if _, err := r.s.BeginAct("ann", res.ID, "archive", 1, ViaWeb); err == nil {
				mu.Lock()
				won++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if won != 1 {
		t.Fatalf("%d presses ran", won)
	}
}

// An act a restart cut off reads as failed once no xbind can still be
// running it, and may be pressed again; the calls survive a restart in a
// bucket of their own, and go with the row.
func TestActRestartAndPrune(t *testing.T) {
	r := newStore(t, func(o *Options) { o.Limits = Limits{Live: 2, History: 2, ReadTTL: time.Hour, HistoryTTL: time.Hour} })
	res := r.add(Note{User: "ann", Ref: "m", Title: "Mail", Actions: buttons(), TileIs: "i1"})
	if _, err := r.s.BeginAct("ann", res.ID, "archive", 1, ViaWeb); err != nil {
		t.Fatal(err)
	}
	r.s.Close()
	s, err := Open(Options{Dir: r.dir, Now: r.c.now, Hub: events.NewHub(), Limits: Limits{Live: 2, History: 2, ReadTTL: time.Hour, HistoryTTL: time.Hour}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	r.s = s
	_, err = s.BeginAct("ann", res.ID, "archive", 1, ViaWeb)
	r.refused(err, "acted")
	r.c.add(ActLimit + time.Minute)
	if row, _ := s.Get("ann", res.ID); row.Acted.State != ActFailed || !strings.Contains(row.Acted.Why, "restarted") {
		t.Fatalf("cut off: %+v", row.Acted)
	}
	if act, err := s.LookAct("ann", res.ID, "archive", 1); err != nil || act.Of != "i1" {
		t.Fatalf("again after a restart: %+v %v", act, err)
	}
	for i := range 12 {
		r.add(Note{User: "ann", Ref: "x" + string(rune('a'+i)), Title: "x"})
	}
	if _, ok := s.Get("ann", res.ID); ok {
		t.Fatal("the row wasn't pruned")
	}
	if n := r.callsHeld("ann"); n != 0 {
		t.Fatalf("%d calls outlived their rows", n)
	}
}

// Rows past the quiet budget stand for several notifications: no buttons.
func TestActionsNotOnMore(t *testing.T) {
	r := newStore(t, nil)
	var last Result
	for range 140 {
		last = r.add(Note{User: "ann", Title: "Mail", Level: Quiet, Actions: buttons()})
	}
	row, _ := r.s.Get("ann", last.ID)
	if !strings.Contains(row.Title, "more from") || row.Actions != nil || last.Actions != nil {
		t.Fatalf("row %+v", row)
	}
}

// callsHeld is how many rows of user's have calls kept.
func (r *rig) callsHeld(user string) (n int) {
	r.t.Helper()
	err := r.s.viewDB(func(tx *bolt.Tx) error {
		if b := r.s.personR(tx, user).b.Bucket(bCalls); b != nil {
			n = b.Stats().KeyN
		}
		return nil
	})
	if err != nil {
		r.t.Fatal(err)
	}
	return n
}
