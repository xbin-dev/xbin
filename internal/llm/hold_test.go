package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	sdkllm "github.com/xbin-dev/xbin/sdk/llm"
)

// ---- a clock the test moves ---------------------------------------------------

// fakeHoldClock is the holds' clock in these tests: its timers fire when
// the test moves it past their time, never on their own.
type fakeHoldClock struct {
	mu     sync.Mutex
	t      time.Time
	timers []*fakeTimer
}

type fakeTimer struct {
	at time.Time
	ch chan time.Time
}

func (c *fakeHoldClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }

func (c *fakeHoldClock) After(d time.Duration) (<-chan time.Time, func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ft := &fakeTimer{at: c.t.Add(d), ch: make(chan time.Time, 1)}
	if d <= 0 {
		ft.ch <- c.t
		return ft.ch, func() {}
	}
	c.timers = append(c.timers, ft)
	return ft.ch, func() {
		c.mu.Lock()
		c.timers = slices.DeleteFunc(c.timers, func(x *fakeTimer) bool { return x == ft })
		c.mu.Unlock()
	}
}

// advance moves the clock by d, firing every timer that is due.
func (c *fakeHoldClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
	c.fireLocked()
}

func (c *fakeHoldClock) fireLocked() {
	keep := c.timers[:0]
	for _, ft := range c.timers {
		if ft.at.After(c.t) {
			keep = append(keep, ft)
			continue
		}
		ft.ch <- c.t
	}
	c.timers = keep
}

// next moves the clock to its earliest timer; false when none is armed.
func (c *fakeHoldClock) next() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.timers) == 0 {
		return false
	}
	at := c.timers[0].at
	for _, ft := range c.timers {
		if ft.at.Before(at) {
			at = ft.at
		}
	}
	if at.After(c.t) {
		c.t = at
	}
	c.fireLocked()
	return true
}

func (c *fakeHoldClock) armed() int { c.mu.Lock(); defer c.mu.Unlock(); return len(c.timers) }

// fakeHold puts the rig's holds on a clock the test moves, without jitter.
func (r *rig) fakeHold() *fakeHoldClock {
	c := &fakeHoldClock{t: time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)}
	r.s.clock = c
	p := r.s.plane.(*Proxy)
	p.Clock, p.Jitter = c, func() float64 { return 0 }
	return c
}

// until polls cond (real time, a millisecond apart) for up to 10 s.
func until(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("never: %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

// drive makes one call on a goroutine and moves the clock from timer to
// timer until it is answered; it answers the call's answer and how far the
// clock moved.
func drive(t *testing.T, c *fakeHoldClock, call func() answer) (answer, time.Duration) {
	t.Helper()
	start := c.Now()
	done := make(chan answer, 1)
	go func() { done <- call() }()
	deadline := time.Now().Add(10 * time.Second)
	for {
		select {
		case a := <-done:
			return a, c.Now().Sub(start)
		default:
		}
		if !c.next() {
			time.Sleep(100 * time.Microsecond) // nothing armed: the call is at the upstream
		}
		if time.Now().After(deadline) {
			t.Fatal("the call was never answered")
		}
	}
}

// ---- a scripted upstream ---------------------------------------------------------

// refuse429 answers an OpenAI-shaped 429, with Retry-After when ra isn't "".
func refuse429(w http.ResponseWriter, ra string) {
	if ra != "" {
		w.Header().Set("Retry-After", ra)
	}
	writeJSON(w, 429, map[string]any{"error": map[string]any{"message": "Rate limit reached for gpt-5", "type": "rate_limit_error", "code": "rate_limit_exceeded"}})
}

// script makes the upstream answer its n'th call (from 0) with f, until f
// says false — then as usual.
func script(up *fakeUpstream, f func(n int, w http.ResponseWriter, r *http.Request) bool) *atomic.Int64 {
	var n atomic.Int64
	up.mu.Lock()
	up.fail = func(w http.ResponseWriter, r *http.Request) bool { return f(int(n.Add(1)-1), w, r) }
	up.mu.Unlock()
	return &n
}

func heldOf(t *testing.T, a answer) (time.Duration, int) {
	t.Helper()
	v := a.h.Get(sdkllm.HeldHeader)
	if v == "" {
		return 0, 0
	}
	d, n, ok := sdkllm.ParseHeld(v)
	if !ok {
		t.Fatalf("%s: %q doesn't parse", sdkllm.HeldHeader, v)
	}
	return d, n
}

// only the one row, and what it says
func oneRow(t *testing.T, r *rig) UsageRow {
	t.Helper()
	rows := r.usageRows("")
	if len(rows) != 1 {
		t.Fatalf("usage rows: %+v", rows)
	}
	return rows[0]
}

// ---- the rule -----------------------------------------------------------------------

// covers D333 — a 429 with Retry-After 2 is held for those 2 s and the call
// made again: one answer relayed, saying it was held, metered once — on
// either wire, streamed or not, translated or not.
func TestHoldRetryAfterThenOK(t *testing.T) {
	for _, c := range []struct {
		name, path string
		stream     bool
		via        string
	}{
		{"chat", "/llm/v1/chat/completions", false, ""},
		{"chat streamed", "/llm/v1/chat/completions", true, ""},
		{"responses", "/llm/v1/responses", false, "upstream"},
		{"responses streamed", "/llm/v1/responses", true, "upstream"},
		{"responses translated to chat, streamed", "/llm/v1/responses", true, "chat"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, "")
			clock := r.fakeHold()
			up := newUpstream(t)
			r.addUpstream("main", up, map[string]any{"responsesVia": c.via})
			calls := script(up, func(n int, w http.ResponseWriter, _ *http.Request) bool {
				if n == 0 {
					refuse429(w, "2")
					return true
				}
				return false
			})
			body := chatBody("main/gpt-5", c.stream)
			if c.path == "/llm/v1/responses" {
				body = map[string]any{"model": "main/gpt-5", "input": "hi", "stream": c.stream}
			}
			a, moved := drive(t, clock, func() answer { return r.do(pOwner, "POST", c.path, body) })
			if a.code != 200 {
				t.Fatalf("held call: %d %s", a.code, a.body)
			}
			if held, tries := heldOf(t, a); held != 2*time.Second || tries != 2 || moved != 2*time.Second {
				t.Errorf("held %v over %d tries (header %q), the clock moved %v; want 2s, 2, 2s", held, tries, a.h.Get(sdkllm.HeldHeader), moved)
			}
			if calls.Load() != 2 {
				t.Errorf("the upstream was asked %d times", calls.Load())
			}
			if c.stream { // the stream is relayed whole, once, after the hold
				s := string(a.body)
				end := `"type":"response.completed"`
				if c.path == "/llm/v1/chat/completions" {
					end = "data: [DONE]"
				}
				if strings.Count(s, `"first"`) != 1 || strings.Count(s, end) != 1 {
					t.Errorf("the stream after a hold: %s", s)
				}
			}
			row := oneRow(t, r)
			if row.Requests != 1 || row.Failed != 0 || row.InputTokens != 100 || row.OutputTokens != 20 {
				t.Errorf("metered: %+v", row.Counters)
			}
			if logs := r.logs.String(); !strings.Contains(logs, "heldMs=2000 tries=2") {
				t.Errorf("the call's log line doesn't say it was held:\n%s", logs)
			}
		})
	}
}

// covers D333 — the owner's refusal, word for word and with no header at
// all, is held (the backoff's first step) and the call made again.
func TestHoldOwnerBody(t *testing.T) {
	r := newRig(t, "")
	clock := r.fakeHold()
	up := newUpstream(t)
	r.addUpstream("main", up, nil)
	calls := script(up, func(n int, w http.ResponseWriter, _ *http.Request) bool {
		if n == 0 {
			w.WriteHeader(429)
			_, _ = io.WriteString(w, `{"error":{"code":"tpm","message":"token rate limit (1000000/min) reached","type":"rate_limit_exceeded"}}`)
			return true
		}
		return false
	})
	a, moved := drive(t, clock, func() answer { return r.do(pOwner, "POST", "/llm/v1/chat/completions", chatBody("main/gpt-5", false)) })
	if held, tries := heldOf(t, a); a.code != 200 || held != time.Second || tries != 2 || moved != time.Second || calls.Load() != 2 {
		t.Errorf("the owner's 429: %d, held %v over %d tries, clock %v, %d upstream calls", a.code, held, tries, moved, calls.Load())
	}
}

// covers D333 — what is not held: a wait past the budget (answered at once,
// its Retry-After passed on), a hard quota, a 503 that says nothing of when.
func TestHoldNotHeld(t *testing.T) {
	for _, c := range []struct {
		name   string
		answer func(w http.ResponseWriter)
		status int
		ra     string
	}{
		{"Retry-After 600", func(w http.ResponseWriter) { refuse429(w, "600") }, 429, "600"},
		{"an HTTP date an hour away", func(w http.ResponseWriter) { refuse429(w, "Mon, 14 Dec 2026 13:00:00 GMT") }, 429, "Mon, 14 Dec 2026 13:00:00 GMT"},
		{"a used-up quota", func(w http.ResponseWriter) {
			writeJSON(w, 429, map[string]any{"error": map[string]any{"message": "You exceeded your current quota, please check your plan and billing details.", "type": "insufficient_quota", "code": "insufficient_quota"}})
		}, 429, ""},
		{"a 503 without Retry-After", func(w http.ResponseWriter) {
			writeJSON(w, 503, map[string]any{"error": map[string]any{"message": "overloaded", "type": "server_error"}})
		}, 503, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, "")
			clock := r.fakeHold()
			up := newUpstream(t)
			r.addUpstream("main", up, nil)
			calls := script(up, func(_ int, w http.ResponseWriter, _ *http.Request) bool { c.answer(w); return true })
			a, moved := drive(t, clock, func() answer { return r.do(pOwner, "POST", "/llm/v1/chat/completions", chatBody("main/gpt-5", false)) })
			if a.code != c.status || a.h.Get("Retry-After") != c.ra || a.h.Get(sdkllm.HeldHeader) != "" || moved != 0 || calls.Load() != 1 {
				t.Errorf("%d (Retry-After %q, held %q), the clock moved %v, %d upstream calls", a.code, a.h.Get("Retry-After"), a.h.Get(sdkllm.HeldHeader), moved, calls.Load())
			}
			if row := oneRow(t, r); row.Requests != 1 || row.Failed != 1 {
				t.Errorf("metered: %+v", row.Counters)
			}
		})
	}
}

// covers D333 — a refusal that states no wait is tried again after 1, 2,
// 4, 8, 15, then 30 s each time, until the next wait would end past the
// budget: then the last refusal is answered — 3 minutes and 11 tries.
func TestHoldBackoffThenBudget(t *testing.T) {
	r := newRig(t, "")
	clock := r.fakeHold()
	up := newUpstream(t)
	r.addUpstream("main", up, nil)
	var at []time.Duration
	var mu sync.Mutex
	start := clock.Now()
	script(up, func(_ int, w http.ResponseWriter, _ *http.Request) bool {
		mu.Lock()
		at = append(at, clock.Now().Sub(start))
		mu.Unlock()
		refuse429(w, "")
		return true
	})
	a, moved := drive(t, clock, func() answer { return r.do(pOwner, "POST", "/llm/v1/chat/completions", chatBody("main/gpt-5", false)) })
	want := []time.Duration{0, 1, 3, 7, 15, 30, 60, 90, 120, 150, 180}
	for i := range want {
		want[i] *= time.Second
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(at, want) {
		t.Errorf("the upstream was asked at %v, want %v", at, want)
	}
	if held, tries := heldOf(t, a); a.code != 429 || a.errCode(t) != "rate_limit_exceeded" || held != 180*time.Second || tries != 11 || moved != 180*time.Second {
		t.Errorf("after the budget: %d, held %v over %d tries, the clock moved %v", a.code, held, tries, moved)
	}
	if row := oneRow(t, r); row.Requests != 1 || row.Failed != 1 {
		t.Errorf("metered: %+v", row.Counters)
	}
}

// covers D333 — a client that goes away while its call is held: the wait
// ends at once, its slot is free, and nothing more is sent for it.
func TestHoldClientGoes(t *testing.T) {
	r := newRig(t, "")
	clock := r.fakeHold()
	up := newUpstream(t)
	r.addUpstream("main", up, nil)
	r.must(200, pOwner, "PUT", "/llm/config", map[string]any{"concurrency": 1})
	calls := script(up, func(n int, w http.ResponseWriter, _ *http.Request) bool {
		if n == 0 {
			refuse429(w, "30")
			return true
		}
		return false
	})
	req := r.req(pOwner, "POST", "/llm/v1/chat/completions", chatBody("main/gpt-5", false))
	ctx, cancel := context.WithCancel(req.Context())
	done := make(chan answer, 1)
	go func() {
		rec := httptest.NewRecorder()
		r.mux.ServeHTTP(rec, req.WithContext(ctx))
		done <- answer{rec.Code, rec.Header(), rec.Body.Bytes()}
	}()
	until(t, "the call waits at its gate", func() bool { return clock.armed() == 1 })
	cancel()
	select {
	case a := <-done:
		if a.code != 499 {
			t.Errorf("a call whose client went away: %d %s", a.code, a.body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the held call went on waiting after its client left")
	}
	r.s.flightMu.Lock()
	inFlight := r.s.flight[callerKey(Caller{User: OwnerUser})]
	r.s.flightMu.Unlock()
	if inFlight != 0 {
		t.Errorf("its slot wasn't given back: %d in flight", inFlight)
	}
	clock.advance(time.Minute)
	a, _ := drive(t, clock, func() answer { return r.do(pOwner, "POST", "/llm/v1/chat/completions", chatBody("main/gpt-5", false)) })
	if a.code != 200 || calls.Load() != 2 {
		t.Errorf("the next call: %d, upstream asked %d times (want the refused one and this one)", a.code, calls.Load())
	}
	if row := oneRow(t, r); row.Requests != 2 || row.Failed != 1 || row.Estimated != 0 {
		t.Errorf("metered: %+v (the call that left is a failed request with nothing to estimate)", row.Counters)
	}
}

// covers D333 — one gate per upstream and model, no thundering herd: ten
// calls that come while the gate is shut wait at it; when it opens the
// upstream sees one call, the earliest, and only once that one passed the
// ten follow. The admin's view shows them waiting.
func TestHoldGateNoHerd(t *testing.T) {
	r := newRig(t, "")
	clock := r.fakeHold()
	up := newUpstream(t)
	r.addUpstream("main", up, map[string]any{"models": []string{"gpt-5", "gpt-5-mini"}})
	probe := make(chan struct{})
	release := sync.OnceFunc(func() { close(probe) })
	t.Cleanup(release)   // before the upstream closes: a failed test doesn't leave its handler waiting
	var big atomic.Int64 // gpt-5's calls
	calls := script(up, func(_ int, w http.ResponseWriter, req *http.Request) bool {
		if reqModel(req) != "gpt-5" {
			return false
		}
		switch big.Add(1) {
		case 1:
			refuse429(w, "2")
			return true
		case 2:
			<-probe // the probe's answer waits for the test
		}
		return false
	})
	do := func(model string) answer {
		return r.do(pOwner, "POST", "/llm/v1/chat/completions", chatBody(model, false))
	}
	first, results := make(chan answer, 1), make(chan answer, 10)
	go func() { first <- do("main/gpt-5") }()
	until(t, "the first call is held", func() bool { return clock.armed() == 1 && calls.Load() == 1 })
	for i := 0; i < 10; i++ {
		go func() { results <- do("main/gpt-5") }()
	}
	until(t, "eleven calls wait at the gate", func() bool { return clock.armed() == 11 })
	if calls.Load() != 1 {
		t.Fatalf("calls that came while the gate was shut reached the upstream: %d", calls.Load())
	}
	// another model's calls are not held by this one's limit
	if a := do("main/gpt-5-mini"); a.code != 200 || a.h.Get(sdkllm.HeldHeader) != "" {
		t.Errorf("another model's call: %d, held %q", a.code, a.h.Get(sdkllm.HeldHeader))
	}
	v := r.must(200, pOwner, "GET", "/llm/config", nil).json(t)
	holds := v["upstreams"].([]any)[0].(map[string]any)["holds"]
	if b, _ := json.Marshal(holds); string(b) != `[{"model":"gpt-5","until":"2026-12-14T12:00:02Z","waiting":11}]` {
		t.Errorf("the admin's view of the gate: %s", b)
	}
	clock.advance(2 * time.Second)
	until(t, "the probe reaches the upstream", func() bool { return calls.Load() == 3 }) // the refusal, the other model's call, the probe
	until(t, "the other ten wait for the probe", func() bool {
		h := r.s.plane.(*Proxy).Holds()
		return len(h) == 1 && h[0].Probing && h[0].Waiting == 10
	})
	if calls.Load() != 3 {
		t.Errorf("the gate let %d calls through at once", calls.Load()-2)
	}
	release()
	// the probe was the earliest call: refused, then let through first
	if a := <-first; a.code != 200 || a.h.Get(sdkllm.HeldHeader) != "2000; tries=2" {
		t.Errorf("the first call: %d, held %q", a.code, a.h.Get(sdkllm.HeldHeader))
	}
	for i := 0; i < 10; i++ {
		select {
		case a := <-results:
			if a.code != 200 || a.h.Get(sdkllm.HeldHeader) != "2000; tries=1" {
				t.Errorf("a call that waited at the gate: %d, held %q", a.code, a.h.Get(sdkllm.HeldHeader))
			}
		case <-time.After(10 * time.Second):
			t.Fatal("the calls behind the probe never followed")
		}
	}
	if calls.Load() != 13 {
		t.Errorf("the upstream was asked %d times, want 13: one refusal, one other model's, eleven", calls.Load())
	}
	if h := r.s.plane.(*Proxy).Holds(); len(h) != 0 {
		t.Errorf("the gate is still shut: %+v", h)
	}
}

// covers D333 — a probe that is refused moves the gate on: nobody else goes,
// and the earliest call probes again when the new wait is over.
func TestHoldProbeRefused(t *testing.T) {
	r := newRig(t, "")
	clock := r.fakeHold()
	up := newUpstream(t)
	r.addUpstream("main", up, nil)
	calls := script(up, func(n int, w http.ResponseWriter, _ *http.Request) bool {
		if n < 2 {
			refuse429(w, "2")
			return true
		}
		return false
	})
	results := make(chan answer, 4)
	call := func() { results <- r.do(pOwner, "POST", "/llm/v1/chat/completions", chatBody("main/gpt-5", false)) }
	go call()
	until(t, "the first call is held", func() bool { return clock.armed() == 1 })
	go call()
	go call()
	until(t, "three wait", func() bool { return clock.armed() == 3 })
	clock.advance(2 * time.Second) // the probe goes, and is refused again
	until(t, "the probe is refused and back at the gate", func() bool {
		h := r.s.plane.(*Proxy).Holds()
		return calls.Load() == 2 && clock.armed() == 3 && len(h) == 1 && !h[0].Probing && h[0].Waiting == 3
	})
	clock.advance(2 * time.Second)
	for i := 0; i < 3; i++ {
		a := <-results
		held, tries := heldOf(t, a)
		if a.code != 200 || held != 4*time.Second || (tries != 1 && tries != 3) {
			t.Errorf("a held call: %d, held %v over %d tries", a.code, held, tries)
		}
	}
	if calls.Load() != 5 {
		t.Errorf("the upstream was asked %d times, want 5", calls.Load())
	}
}

// covers D333 — a probe refused with a wait past its budget is answered at
// once, and its place passes to the next waiting call: the gate doesn't
// open for the rest on a refusal.
func TestHoldProbeRefusedPastBudget(t *testing.T) {
	r := newRig(t, "")
	clock := r.fakeHold()
	up := newUpstream(t)
	r.addUpstream("main", up, nil)
	next := make(chan struct{})
	release := sync.OnceFunc(func() { close(next) })
	t.Cleanup(release) // before the upstream closes: a failed test doesn't leave its handler waiting
	calls := script(up, func(n int, w http.ResponseWriter, _ *http.Request) bool {
		switch n {
		case 0:
			refuse429(w, "2")
			return true
		case 1:
			refuse429(w, "600")
			return true
		case 2:
			<-next // the next probe's answer waits for the test
		}
		return false
	})
	first, rest := make(chan answer, 1), make(chan answer, 2)
	call := func(to chan answer) {
		to <- r.do(pOwner, "POST", "/llm/v1/chat/completions", chatBody("main/gpt-5", false))
	}
	go call(first)
	until(t, "the first call is held", func() bool { return clock.armed() == 1 })
	go call(rest)
	go call(rest)
	until(t, "three wait", func() bool { return clock.armed() == 3 })
	clock.advance(2 * time.Second)
	a := <-first
	if a.code != 429 || a.h.Get("Retry-After") != "600" || a.h.Get(sdkllm.HeldHeader) != "2000; tries=2" {
		t.Errorf("the probe refused past its budget: %d, Retry-After %q, held %q", a.code, a.h.Get("Retry-After"), a.h.Get(sdkllm.HeldHeader))
	}
	until(t, "the next call probes, alone", func() bool {
		h := r.s.plane.(*Proxy).Holds()
		return calls.Load() == 3 && len(h) == 1 && h[0].Probing && h[0].Waiting == 1
	})
	release()
	for i := 0; i < 2; i++ {
		if a := <-rest; a.code != 200 || a.h.Get(sdkllm.HeldHeader) != "2000; tries=1" {
			t.Errorf("a call behind it: %d, held %q", a.code, a.h.Get(sdkllm.HeldHeader))
		}
	}
	if calls.Load() != 4 {
		t.Errorf("the upstream was asked %d times, want 4: two refusals, the next probe, the last call after it", calls.Load())
	}
}

// covers D333 — a caller at its cap waits for a slot, in arrival order,
// instead of being refused busy at once; after the whole budget it is.
func TestBusyWaitsForSlot(t *testing.T) {
	r := newRig(t, "")
	clock := r.fakeHold()
	up := newUpstream(t)
	r.addUpstream("main", up, nil)
	r.must(200, pOwner, "PUT", "/llm/config", map[string]any{"concurrency": 1})
	var mu sync.Mutex
	var seen []string
	hold1 := make(chan struct{})
	up.mu.Lock()
	up.fail = func(w http.ResponseWriter, req *http.Request) bool {
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, textOf(req))
		return false
	}
	up.hold = hold1
	up.mu.Unlock()
	body := func(text string) map[string]any {
		b := chatBody("main/gpt-5", true)
		b["messages"] = []any{map[string]any{"role": "user", "content": text}}
		return b
	}
	first := make(chan answer, 1)
	go func() { first <- r.do(pOwner, "POST", "/llm/v1/chat/completions", body("one")) }()
	until(t, "the first call streams", func() bool { return up.calls() == 1 })
	second, third := make(chan answer, 1), make(chan answer, 1)
	go func() { second <- r.do(pOwner, "POST", "/llm/v1/chat/completions", body("two")) }()
	until(t, "the second waits for a slot", func() bool { return clock.armed() == 1 })
	go func() { third <- r.do(pOwner, "POST", "/llm/v1/chat/completions", body("three")) }()
	until(t, "the third waits behind it", func() bool { return clock.armed() == 2 })
	clock.advance(5 * time.Second)
	up.mu.Lock()
	up.hold = nil // the next streams don't wait
	up.mu.Unlock()
	close(hold1)
	if a := <-first; a.code != 200 {
		t.Fatalf("the first call: %d", a.code)
	}
	a := <-second
	if held, tries := heldOf(t, a); a.code != 200 || held != 5*time.Second || tries != 1 {
		t.Errorf("the call that waited for a slot: %d, held %v over %d tries", a.code, held, tries)
	}
	if a := <-third; a.code != 200 {
		t.Errorf("the third: %d", a.code)
	}
	mu.Lock()
	if !slices.Equal(seen, []string{"one", "two", "three"}) {
		t.Errorf("the slots went in the order %v", seen)
	}
	mu.Unlock()

	// held for the whole budget: then refused busy, saying so
	hold2 := make(chan struct{})
	up.mu.Lock()
	up.fail, up.hold = nil, hold2
	up.mu.Unlock()
	go func() { first <- r.do(pOwner, "POST", "/llm/v1/chat/completions", body("long")) }()
	until(t, "a call streams", func() bool { return up.calls() == 4 })
	go func() { second <- r.do(pOwner, "POST", "/llm/v1/chat/completions", body("waits")) }()
	until(t, "a call waits for a slot", func() bool { return clock.armed() == 1 })
	clock.advance(DefaultRateLimitHold * time.Second)
	a = <-second
	if held, tries := heldOf(t, a); a.code != 429 || a.errCode(t) != "xbin_llm_busy" || a.h.Get("Retry-After") != "1" || held != 3*time.Minute || tries != 0 ||
		!strings.Contains(string(a.body), "for the 3m0s this call waited") {
		t.Errorf("after the budget: %d %s, held %v over %d tries", a.code, a.body, held, tries)
	}
	close(hold2)
	<-first
}

// bodyOf is an upstream request's body, read again.
func bodyOf(req *http.Request) map[string]any {
	var b map[string]any
	_ = json.NewDecoder(req.Body).Decode(&b)
	return b
}

func reqModel(req *http.Request) string { m, _ := bodyOf(req)["model"].(string); return m }

// textOf is a chat request's first message.
func textOf(req *http.Request) string {
	msgs, _ := bodyOf(req)["messages"].([]any)
	if len(msgs) == 0 {
		return ""
	}
	m, _ := msgs[0].(map[string]any)
	s, _ := m["content"].(string)
	return s
}

// covers D333 — switched off (a negative rateLimitHold), a rate limit and a
// caller at its cap are answered exactly as before: at once, the upstream's
// refusal byte for byte.
func TestHoldOff(t *testing.T) {
	r := newRig(t, "")
	clock := r.fakeHold()
	up := newUpstream(t)
	r.addUpstream("main", up, nil)
	v := r.must(200, pOwner, "PUT", "/llm/config", map[string]any{"rateLimitHold": -1}).json(t)
	if v["rateLimitHold"] != 0.0 {
		t.Fatalf("the view of holding off: %v", v["rateLimitHold"])
	}
	const refusal = `{"error":{"message":"slow down","type":"rate_limit_error","code":"rate_limit_exceeded"}}`
	calls := script(up, func(_ int, w http.ResponseWriter, _ *http.Request) bool {
		w.Header().Set("Retry-After", "2")
		w.Header().Set("X-Ratelimit-Remaining-Tokens", "0")
		w.Header().Set("Set-Cookie", "no=1")
		w.WriteHeader(429)
		_, _ = io.WriteString(w, refusal)
		return true
	})
	a := r.do(pOwner, "POST", "/llm/v1/chat/completions", chatBody("main/gpt-5", false))
	var keys []string
	for k := range a.h {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if a.code != 429 || string(a.body) != refusal || calls.Load() != 1 || clock.armed() != 0 ||
		!slices.Equal(keys, []string{"Content-Type", "Retry-After", "X-Ratelimit-Remaining-Tokens", http.CanonicalHeaderKey(ModelHeader)}) {
		t.Errorf("held while off: %d %q %v, %d upstream calls", a.code, a.body, a.h, calls.Load())
	}
	// the busy refusal is at once too
	hold := make(chan struct{})
	up.mu.Lock()
	up.fail, up.hold = nil, hold
	up.mu.Unlock()
	r.must(200, pOwner, "PUT", "/llm/config", map[string]any{"concurrency": 1})
	first := make(chan answer, 1)
	go func() { first <- r.do(pOwner, "POST", "/llm/v1/chat/completions", chatBody("main/gpt-5", true)) }()
	until(t, "a call streams", func() bool { return up.calls() == 2 })
	b := r.do(pOwner, "POST", "/llm/v1/chat/completions", chatBody("main/gpt-5", false))
	if b.code != 429 || b.errCode(t) != "xbin_llm_busy" || b.h.Get(sdkllm.HeldHeader) != "" || clock.armed() != 0 {
		t.Errorf("busy while off: %d %s %v", b.code, b.body, b.h)
	}
	close(hold)
	<-first
}

// covers D333 — the setting: 0 is the default (180 s), negative is off, at
// most 600; the host's file locks it.
func TestHoldSetting(t *testing.T) {
	r := newRig(t, "")
	if v := r.must(200, pOwner, "GET", "/llm/config", nil).json(t); v["rateLimitHold"] != 180.0 {
		t.Errorf("the default: %v", v["rateLimitHold"])
	}
	for _, c := range []struct {
		set  int
		want float64
	}{{30, 30}, {600, 600}, {-1, 0}, {-50, 0}, {0, 180}} {
		if v := r.must(200, pOwner, "PUT", "/llm/config", map[string]any{"rateLimitHold": c.set}).json(t); v["rateLimitHold"] != c.want {
			t.Errorf("rateLimitHold %d: in force %v, want %v", c.set, v["rateLimitHold"], c.want)
		}
	}
	if a := r.do(pOwner, "PUT", "/llm/config", map[string]any{"rateLimitHold": 601}); a.code != 400 || !strings.Contains(string(a.body), "rateLimitHold") {
		t.Errorf("past the maximum: %d %s", a.code, a.body)
	}
	dir := t.TempDir()
	host := writeHost(t, dir, `{"rateLimitHold": 45}`, "")
	h := newRigAt(t, t.TempDir(), host, &fakeVault{inited: true})
	v := h.must(200, pOwner, "GET", "/llm/config", nil).json(t)
	if v["rateLimitHold"] != 45.0 || v["locks"].(map[string]any)["rateLimitHold"] == nil {
		t.Errorf("the host's: %v, locks %v", v["rateLimitHold"], v["locks"])
	}
	if a := h.do(pOwner, "PUT", "/llm/config", map[string]any{"rateLimitHold": 60}); a.code != 409 {
		t.Errorf("changing the host's: %d", a.code)
	}
	h.must(200, pOwner, "PUT", "/llm/config", map[string]any{"rateLimitHold": 45}) // sent back as it is
}

// panicWriter is a client whose answer can't be written: WriteHeader panics,
// as a handler's writer may (net/http recovers a handler's panic per request).
type panicWriter struct{ h http.Header }

func (w *panicWriter) Header() http.Header       { return w.h }
func (w *panicWriter) Write([]byte) (int, error) { panic("the client's writer broke") }
func (w *panicWriter) WriteHeader(int)           { panic("the client's writer broke") }

// covers D333 — a probe that never says what it met (its relay panicked)
// does not leave the gate shut on it: its place passes to the next waiting
// call. Without that every later call of the model waited out its whole
// budget, for good.
func TestHoldProbeThatNeverReports(t *testing.T) {
	clock := &fakeHoldClock{t: time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)}
	var asked atomic.Int64
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if asked.Add(1) == 1 {
			refuse429(w, "2")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"x","choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`))
	}))
	t.Cleanup(up.Close)
	p := NewProxy(nil)
	p.Clock, p.Jitter = clock, func() float64 { return 0 }
	call := func(w http.ResponseWriter) Outcome {
		return p.Relay(context.Background(), w, Call{Target: Target{Name: "main", BaseURL: up.URL}, Path: "/v1/chat/completions", Body: []byte(`{"model":"gpt-5"}`),
			Sink: usageSink, Hold: &Hold{Budget: 180 * time.Second, Model: "gpt-5"}})
	}
	panicked := make(chan any, 1)
	go func() { // the earliest call: refused, held, then the probe — whose answer can't be written
		defer func() { panicked <- recover() }()
		call(&panicWriter{h: http.Header{}})
	}()
	until(t, "the first call is held", func() bool { return clock.armed() == 1 })
	second := make(chan Outcome, 1)
	rec := httptest.NewRecorder()
	go func() { second <- call(rec) }()
	until(t, "the second call waits at the gate", func() bool { return clock.armed() == 2 })
	clock.advance(2 * time.Second)
	if r := <-panicked; r == nil {
		t.Fatal("the probe's relay didn't panic: the test proves nothing")
	}
	select {
	case out := <-second:
		if out.Status != 200 || rec.Code != 200 || out.Held != 2*time.Second {
			t.Fatalf("the next call after a probe that never reported: %+v (answer %d)", out, rec.Code)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("the gate stayed shut on a probe that never reported: %+v", p.Holds())
	}
	if h := p.Holds(); len(h) != 0 {
		t.Fatalf("the gate after it: %+v", h)
	}
}
