package main

// covers D317 — a conversation idle past its mark is compacted before it
// goes on, in a normal instance of the template: off unless the config says
// a time; with one, nothing at 5 h 59 min, the compaction before the next
// turn's call at the mark, and — while the process is up — at the mark by a
// timer that holds nothing up. The clock is the engine's, moved by the test.

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// idleClock makes e's clock the test's: now plus the offset it returns. Set
// before e runs anything (its readers are the actors, started after).
func idleClock(e *Engine) *atomic.Int64 {
	var skew atomic.Int64
	e.now = func() time.Time { return time.Now().Add(time.Duration(skew.Load())) }
	return &skew
}

// idleAnswer is an answer of about tokens tokens.
func idleAnswer(tokens int) string {
	return strings.Repeat("lorem ipsum dolor sit amet ", tokens*4/27+1)
}

// stepsOf is run's journal lines of kind, their details decoded, oldest first.
func stepsOf(t *testing.T, db *DB, run int64, kind string) []map[string]any {
	t.Helper()
	rows, err := db.q.Query(`SELECT detail FROM steps WHERE run_id=? AND kind=? ORDER BY seq`, run, kind)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var raw string
		var d map[string]any
		if rows.Scan(&raw) == nil && json.Unmarshal([]byte(raw), &d) == nil {
			out = append(out, d)
		}
	}
	return out
}

// purposeCalls counts run's model calls of purpose.
func purposeCalls(f *fakeLLM, run int64, purpose string) int {
	n := 0
	for _, c := range f.callsFor(run) {
		if c.Purpose == purpose {
			n++
		}
	}
	return n
}

// callIndex is the place among every model call of the first one match
// takes (-1: none).
func callIndex(f *fakeLLM, match func(LLMRequest) bool) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, c := range f.calls {
		if match(c) {
			return i
		}
	}
	return -1
}

// idleRun is a normal instance's conversation of n turns, each answered with
// about tokens tokens; the compaction budget is out of the way.
func idleRun(t *testing.T, ag *Agent, n, tokens int) int64 {
	t.Helper()
	f := fakeOf(ag)
	f.on(func(r LLMRequest) bool { return r.Purpose == "compact" }, say("SUMMARY: the questions so far were answered at length."))
	f.on(func(r LLMRequest) bool { return r.Purpose == "turn" && lastUser("question ")(r) }, say(idleAnswer(tokens)))
	id := newRun(t, ag, Config{TokenBudget: 400000}, "question 0")
	waitStatus(t, ag.db, id, statusIdle)
	for i := 1; i < n; i++ {
		send(t, ag, id, fmt.Sprintf("question %d", i))
		want := i + 1
		waitFor(t, "an answer", func() bool { return purposeCalls(f, id, "turn") >= want && statusOf(ag.db, id) == statusIdle })
		waitQuiet(t, ag)
	}
	return id
}

func putConfig(t *testing.T, body string) int {
	t.Helper()
	return serve(handlePutConfig, "PUT", "/config", 0, []byte(body), "application/json").Code
}

func idleTimerOf(e *Engine, id int64) *idleTimer {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.idle[id]
}

func TestIdleCompactAfterParses(t *testing.T) {
	for _, c := range []struct {
		in   string
		d    time.Duration
		set  bool
		fail bool
	}{
		{"", 0, false, false}, {"off", 0, true, false}, {"0", 0, true, false}, {" OFF ", 0, true, false},
		{"6h", 6 * time.Hour, true, false}, {"90m", 90 * time.Minute, true, false}, {"1h30m", 90 * time.Minute, true, false},
		{"2d", 48 * time.Hour, true, false}, {"1.5d", 36 * time.Hour, true, false},
		{"30s", 0, false, true}, {"soon", 0, false, true}, {"-6h", 0, false, true}, {"400d", 0, false, true}, {"xd", 0, false, true},
	} {
		d, set, err := parseIdleAfter(c.in)
		if d != c.d || set != c.set || (err != nil) != c.fail {
			t.Errorf("parseIdleAfter(%q) = %v %v %v", c.in, d, set, err)
		}
	}
}

// A normal instance: off unless its config says a time — a long
// conversation resumed after seven hours goes on uncompacted, no timer.
func TestIdleCompactOffInANormalInstance(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	useGlobalAgent(t, ag)
	skew := idleClock(ag.eng)
	f := fakeOf(ag)
	id := idleRun(t, ag, 12, 3000)
	if idleTimerOf(ag.eng, id) != nil {
		t.Fatal("an idle timer while the setting is off")
	}
	skew.Store(int64(7 * time.Hour))
	f.on(lastUser("after the break"), say("welcome back")).once()
	send(t, ag, id, "after the break")
	waitFor(t, "the answer", func() bool { return strings.Contains(transcript(db, id), "welcome back") })
	waitQuiet(t, ag)
	if n := purposeCalls(f, id, "compact"); n != 0 || len(stepsOf(t, db, id, "compaction")) != 0 || len(stepsOf(t, db, id, idleStepKind)) != 0 {
		t.Fatalf("off by default, yet %d compaction call(s)", n)
	}
}

// Configured (PUT /config {idleCompactAfter}): 5 h 59 min after the last
// activity a message goes on uncompacted; past six hours its turn's call
// is preceded by the compaction — its step says why and for how long — and
// the call carries the summary instead of the folded turns.
func TestIdleCompactConfiguredPrecedesTheTurn(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	useGlobalAgent(t, ag)
	skew := idleClock(ag.eng)
	f := fakeOf(ag)
	for _, bad := range []string{`{"idleCompactAfter":"30s"}`, `{"idleCompactAfter":"soon"}`} {
		if code := putConfig(t, bad); code != 400 {
			t.Fatalf("PUT /config %s = %d, want 400", bad, code)
		}
	}
	if code := putConfig(t, `{"idleCompactAfter":"6h"}`); code != 200 || ag.eng.idleAfter() != 6*time.Hour {
		t.Fatalf("PUT /config: %d, threshold %v", code, ag.eng.idleAfter())
	}
	id := idleRun(t, ag, 12, 3000)

	skew.Store(int64(6*time.Hour - time.Minute))
	f.on(lastUser("early"), say("still here")).once()
	send(t, ag, id, "early")
	waitFor(t, "the early answer", func() bool { return strings.Contains(transcript(db, id), "still here") })
	waitQuiet(t, ag)
	if n := purposeCalls(f, id, "compact"); n != 0 {
		t.Fatalf("5 h 59 min idle: %d compaction call(s)", n)
	}

	skew.Store(int64(12*time.Hour + time.Minute)) // six hours after "early"
	before := len(f.callsFor(id))
	f.on(lastUser("after the break"), say("welcome back")).once()
	send(t, ag, id, "after the break")
	waitFor(t, "the answer", func() bool { return strings.Contains(transcript(db, id), "welcome back") })
	waitQuiet(t, ag)
	compact := callIndex(f, func(r LLMRequest) bool { return r.Run == id && r.Purpose == "compact" })
	turn := callIndex(f, func(r LLMRequest) bool { return r.Run == id && r.Purpose == "turn" && lastUser("after the break")(r) })
	if compact < 0 || turn < 0 || compact > turn || len(f.callsFor(id))-before != 2 {
		t.Fatalf("the compaction (call %d) must precede the turn's (call %d), one each: %d calls", compact, turn, len(f.callsFor(id))-before)
	}
	steps := stepsOf(t, db, id, "compaction")
	if len(steps) != 1 || steps[0]["reason"] != idleReason || steps[0]["idleMs"].(float64) < float64((6*time.Hour).Milliseconds()) || steps[0]["messages"].(float64) < 6 {
		t.Fatalf("the compaction step: %v", steps)
	}
	f.mu.Lock()
	call := f.calls[turn]
	f.mu.Unlock()
	answers := 0
	for _, m := range call.Msgs {
		if m.Role == "assistant" && strings.Contains(asText(m.Content), "lorem ipsum") {
			answers++
		}
	}
	if !strings.Contains(sysOf(call), "SUMMARY: the questions so far") || answers > 3 {
		t.Fatalf("the call after it: %d long answers still sent, the summary in its system prompt: %v", answers, strings.Contains(sysOf(call), "SUMMARY"))
	}
	assertTranscriptValid(t, db, id)
}

// While the process is up at the mark, the timer armed when the run went
// quiet does it — without a message, without holding the process up — and
// once: the next mark it reaches finds the spell judged.
func TestIdleCompactTimerAtTheMark(t *testing.T) {
	db := newTestDB(t)
	ag := newTestAgent(t, db)
	useGlobalAgent(t, ag)
	skew := idleClock(ag.eng)
	f := fakeOf(ag)
	if code := putConfig(t, `{"idleCompactAfter":"6h"}`); code != 200 {
		t.Fatal(code)
	}
	id := idleRun(t, ag, 12, 3000)
	// the timer the last turn's actor arms as it goes quiet — after it has left the engine's actors, so waitQuiet can
	// return while the timer the turn before armed is still the one in place (a second earlier when the two turns' last
	// messages fall in different seconds: 5 runs in 30 under -race). Wait for the one at the mark.
	var it *idleTimer
	mark := func() int64 {
		run, _ := db.getRun(id)
		return db.idleMarkOf(run).last + int64((6*time.Hour)/time.Second)
	}
	waitFor(t, "the idle timer at the mark", func() bool { it = idleTimerOf(ag.eng, id); return it != nil && it.at == mark() })
	ag.eng.mu.Lock()
	holds := len(ag.eng.timers)
	ag.eng.mu.Unlock()
	if holds != 0 {
		t.Fatal("the idle timer must hold nothing up (it is no wake timer)")
	}
	turns := purposeCalls(f, id, "turn")
	skew.Store(int64(6 * time.Hour))
	it.t.Stop()
	ag.eng.idleFire(id, it) // what its timer runs at the mark (its real six hours not waited for)
	waitFor(t, "the compaction at the mark", func() bool { return len(stepsOf(t, db, id, "compaction")) == 1 })
	waitQuiet(t, ag)
	if purposeCalls(f, id, "compact") != 1 || purposeCalls(f, id, "turn") != turns || statusOf(db, id) != statusIdle || len(db.undelivered(id)) != 0 {
		t.Fatalf("at the mark: %d compaction(s), %d turn call(s) more, %s", purposeCalls(f, id, "compact"), purposeCalls(f, id, "turn")-turns, statusOf(db, id))
	}
	if idleTimerOf(ag.eng, id) != nil {
		t.Fatal("re-armed for a spell already judged")
	}
	if ag.idleOpened(id) {
		t.Fatal("queued again for a spell already judged")
	}
}
