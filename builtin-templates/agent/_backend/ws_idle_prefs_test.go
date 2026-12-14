package main

// covers D327 — when a workspace agent compacts a session that has rested
// is its person's preference in xbin (their /agent/prefs idleCompact),
// read in the state this backend already reads (GET /delegate/state): it
// wins over this backend's own /ws/prefs idleCompact, which holds where
// the preference is unset (v0.3.95 set it through the API), over the six
// hours; a change is seen at the next state read — at most a second old —
// with no restart and no notice; "off" (Never) turns it off; and /ws/prefs
// is made to agree with it. The engine's rule (D317) is unchanged: only
// where the number comes from.

import (
	"strings"
	"testing"
	"time"
)

// TestWsIdleParseVectors: the table internal/agentprefs holds xbind's check
// to (idle_test.go idleVectors) — change one, change both.
func TestWsIdleParseVectors(t *testing.T) {
	for _, v := range []struct {
		in string
		d  time.Duration
		ok bool
	}{
		{"1h", time.Hour, true}, {"6h", 6 * time.Hour, true}, {"1d", 24 * time.Hour, true}, {"7d", 7 * 24 * time.Hour, true},
		{"off", 0, true}, {"0", 0, true}, {"never", 0, true}, {" 90M ", 90 * time.Minute, true}, {"1h30m", 90 * time.Minute, true},
		{"1.5d", 36 * time.Hour, true}, {"1m", time.Minute, true}, {"366d", 366 * 24 * time.Hour, true},
		{"30s", 0, false}, {"367d", 0, false}, {"1w", 0, false}, {"soon", 0, false}, {"-1h", 0, false}, {"d", 0, false},
	} {
		d, set, err := parseIdleAfter(v.in)
		if (err == nil && set) != v.ok || (v.ok && d != v.d) {
			t.Errorf("parseIdleAfter(%q) = %v %v %v, want %v %v", v.in, d, set, err, v.d, v.ok)
		}
	}
}

// stateClock moves the state cache's clock (ws_off.go) by hand: a second
// passes when the test says so.
func stateClock(t *testing.T) func(time.Duration) {
	t.Helper()
	t.Cleanup(func() { wsOffSkew.Store(0) })
	return func(d time.Duration) { wsOffSkew.Add(int64(d)) }
}

// prefer is the person's preference as xbind says it in their state from
// now on ("" unset).
func (fx *wsFix) prefer(v string) {
	fx.x.mu.Lock()
	fx.x.state.IdleCompact = v
	fx.x.mu.Unlock()
}

type wsIdleView struct {
	After   string `json:"after"`
	AfterMs int64  `json:"afterMs"`
	From    string `json:"from"`
}

func (fx *wsFix) idleState(t *testing.T) wsIdleView {
	t.Helper()
	var st struct {
		IdleCompact wsIdleView `json:"idleCompact"`
		Delegation  wsState    `json:"delegation"`
	}
	fx.json(t, fx.call(t, wsAlice, "GET", "/ws/state", nil), 200, &st)
	return st.IdleCompact
}

func TestWsIdleFollowsTheXbinPreference(t *testing.T) {
	fx := newWsFix(t)
	tick := stateClock(t)
	e := fx.ag.eng
	setting := func() string { d, said, from := e.idleSetting(); return d.String() + " " + said + " " + from }

	if got := setting(); got != "6h0m0s 6h default" {
		t.Fatalf("nothing set: %s", got)
	}
	// a value set through this backend's API (v0.3.95) holds while the preference is unset
	fx.json(t, fx.call(t, wsAlice, "PUT", "/ws/prefs", map[string]any{"idleCompact": "12h"}), 200, nil)
	if got := setting(); got != "12h0m0s 12h agent" {
		t.Fatalf("the backend's own: %s", got)
	}
	// the person picks an hour in xbin's Preferences: seen at the next state read — not before the cache's second
	fx.prefer("1h")
	if got := setting(); got != "12h0m0s 12h agent" {
		t.Fatalf("within the second the state was read: %s", got)
	}
	tick(1100 * time.Millisecond)
	if got := setting(); got != "1h0m0s 1h xbin" {
		t.Fatalf("xbind's wins: %s", got)
	}
	// …and /ws/prefs agrees: an older backend after a downgrade holds what the person picked
	if p := wsPrefs(fx.ag.db); p.IdleCompact != "1h" || p.IdleFrom != wsIdleFromXbin {
		t.Fatalf("/ws/prefs after it: %+v", p)
	}
	if v := fx.idleState(t); v != (wsIdleView{After: "1h", AfterMs: time.Hour.Milliseconds(), From: "xbin"}) {
		t.Fatalf("GET /ws/state says: %+v", v)
	}
	// the backend's API can't say otherwise than the person's preference
	w := fx.call(t, wsAlice, "PUT", "/ws/prefs", map[string]any{"idleCompact": "2h"})
	if w.Code != 409 || !strings.Contains(w.Body.String(), `"code":"set-in-xbin"`) || !strings.Contains(w.Body.String(), "Preferences") {
		t.Fatalf("a PUT that would say otherwise: %d %s", w.Code, w.Body)
	}
	fx.json(t, fx.call(t, wsAlice, "PUT", "/ws/prefs", map[string]any{"idleCompact": "1H", "lastSession": 0}), 200, nil)
	if p := wsPrefs(fx.ag.db); p.IdleCompact != "1h" || p.IdleFrom != wsIdleFromXbin {
		t.Fatalf("a PUT that agrees: %+v", p)
	}
	// Never
	fx.prefer("off")
	tick(1100 * time.Millisecond)
	if e.idleAfter() != 0 || fx.idleState(t).From != "xbin" {
		t.Fatalf("off: %s", setting())
	}
	// xbind can't be reached for a while: what it last said holds
	fx.x.mu.Lock()
	fx.x.paused = true
	fx.x.mu.Unlock()
	tick(1100 * time.Millisecond)
	if got := setting(); got != "0s off xbin" {
		t.Fatalf("xbind not answering: %s", got)
	}
	fx.x.mu.Lock()
	fx.x.paused = false
	fx.x.mu.Unlock()
	// taken back at xbind (an API's null): what was kept of it goes too — the default again, not the hour before
	fx.prefer("")
	tick(1100 * time.Millisecond)
	if got := setting(); got != "6h0m0s 6h default" {
		t.Fatalf("taken back: %s", got)
	}
	if p := wsPrefs(fx.ag.db); p.IdleCompact != "" || p.IdleFrom != "" {
		t.Fatalf("/ws/prefs after it was taken back: %+v", p)
	}
	// a value the backend's API set is the person's own, and stays when xbind says nothing
	fx.json(t, fx.call(t, wsAlice, "PUT", "/ws/prefs", map[string]any{"idleCompact": "3h"}), 200, nil)
	tick(1100 * time.Millisecond)
	if got := setting(); got != "3h0m0s 3h agent" {
		t.Fatalf("set through the API again: %s", got)
	}
}

// The engine's rule through the new path: the person's six hours, said by
// xbind, hold to the minute (D317's boundary), with nothing restarted when
// they pick an hour instead; Never leaves a long session resumed after
// seven hours uncompacted.
func TestWsIdleBoundaryThroughTheXbinPreference(t *testing.T) {
	fx := newWsFix(t)
	tick := stateClock(t)
	skew := idleClock(fx.ag.eng)
	f := fakeOf(fx.ag)
	wsSummarizer(f)
	s := fx.main(t)
	fx.prefer("6h")
	tick(1100 * time.Millisecond)
	fx.talk(t, s, 12, 3000)
	skew.Store(int64(6*time.Hour - time.Minute))
	fx.open(t, s)
	fx.idle(t, s)
	if n := purposeCalls(f, s.Run, "compact"); n != 0 {
		t.Fatalf("xbind's six hours, opened at 5 h 59 min: %d compaction call(s)", n)
	}
	skew.Store(int64(6 * time.Hour))
	fx.open(t, s)
	waitFor(t, "the compaction at six hours", func() bool { return len(stepsOf(t, fx.ag.db, s.Run, "compaction")) == 1 })
	fx.idle(t, s)
	if st := stepsOf(t, fx.ag.db, s.Run, "compaction")[0]; st["reason"] != idleReason || purposeCalls(f, s.Run, "compact") != 1 {
		t.Fatalf("the step: %v", st)
	}

	// another session, the person picks an hour meanwhile — the same process
	var out struct {
		Session struct{ ID int64 } `json:"session"`
	}
	fx.json(t, fx.call(t, wsAlice, "POST", "/ws/sessions", map[string]any{"name": "Two"}), 200, &out)
	s2, err := fx.ag.db.wsSession(out.Session.ID)
	if err != nil {
		t.Fatal(err)
	}
	fx.talk(t, s2, 12, 3000)
	fx.prefer("1h")
	tick(1100 * time.Millisecond)
	skew.Add(int64(59 * time.Minute))
	fx.open(t, s2)
	fx.idle(t, s2)
	if n := purposeCalls(f, s2.Run, "compact"); n != 0 {
		t.Fatalf("an hour, opened at 59 min: %d compaction call(s)", n)
	}
	skew.Add(int64(time.Minute))
	fx.open(t, s2)
	waitFor(t, "the compaction at an hour", func() bool { return purposeCalls(f, s2.Run, "compact") == 1 })
	fx.idle(t, s2)

	// Never: a third session resumed after seven hours goes on uncompacted — nothing judged, nothing journaled
	fx.prefer("off")
	tick(1100 * time.Millisecond)
	fx.json(t, fx.call(t, wsAlice, "POST", "/ws/sessions", map[string]any{"name": "Three"}), 200, &out)
	s3, err := fx.ag.db.wsSession(out.Session.ID)
	if err != nil {
		t.Fatal(err)
	}
	fx.talk(t, s3, 12, 3000)
	skew.Add(int64(7 * time.Hour))
	fx.open(t, s3)
	f.on(forRun(s3.Run, lastUser("after the break")), say("Welcome back.")).once()
	fx.say(t, s3, "after the break")
	fx.idle(t, s3)
	if n := purposeCalls(f, s3.Run, "compact"); n != 0 || len(stepsOf(t, fx.ag.db, s3.Run, idleStepKind)) != 0 {
		t.Fatalf("Never: %d compaction call(s), %v", n, stepsOf(t, fx.ag.db, s3.Run, idleStepKind))
	}
	assertTranscriptValid(t, fx.ag.db, s.Run)
}
