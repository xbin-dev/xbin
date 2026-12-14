package main

// hold_test.go — the gateway holds a call the upstream refuses with a
// short-term rate limit and makes it again, by the rule xbind's LLM
// connector holds calls by (D333): the shared classifier and wait reading,
// a hold of 180 s in all, a stated wait past it answered at once; a 5xx is
// retried as before. The clock is the test's: nothing sleeps.

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/sdk/llm"
)

// fakeTime replaces the retries' clock: a sleep moves it and is recorded.
func fakeTime(t *testing.T) func() []time.Duration {
	t.Helper()
	var mu sync.Mutex
	at := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	var slept []time.Duration
	oldNow, oldSleep, oldJitter := now, sleep, jitter
	now = func() time.Time { mu.Lock(); defer mu.Unlock(); return at }
	sleep = func(ctx context.Context, d time.Duration) bool {
		mu.Lock()
		defer mu.Unlock()
		slept = append(slept, d)
		at = at.Add(d)
		return ctx.Err() == nil
	}
	jitter = func() float64 { return 0 }
	t.Cleanup(func() { now, sleep, jitter = oldNow, oldSleep, oldJitter })
	return func() []time.Duration { mu.Lock(); defer mu.Unlock(); return slices.Clone(slept) }
}

// scriptedUp answers its n'th call (from 0) with f, until f says false — then
// a plain chat completion.
func scriptedUp(t *testing.T, f func(n int, w http.ResponseWriter) bool) func() int {
	t.Helper()
	var mu sync.Mutex
	n := 0
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		mu.Lock()
		i := n
		n++
		mu.Unlock()
		if f(i, w) {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[],"usage":{"prompt_tokens":12,"completion_tokens":34}}`)
	}))
	t.Cleanup(up.Close)
	cfg, _ := json.Marshal(map[string]any{"backends": map[string]any{"fake": map[string]string{"baseURL": up.URL}}})
	setConfig(t, string(cfg))
	return func() int { mu.Lock(); defer mu.Unlock(); return n }
}

func refuse(w http.ResponseWriter, status int, ra, body string) {
	if ra != "" {
		w.Header().Set("Retry-After", ra)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

const rateBody = `{"error":{"message":"Rate limit reached","type":"rate_limit_error","code":"rate_limit_exceeded"}}`

func secs(s ...int) []time.Duration {
	out := make([]time.Duration, len(s))
	for i, v := range s {
		out[i] = time.Duration(v) * time.Second
	}
	return out
}

// covers D333 — held for what the refusal states, else the backoff; the
// answer says so; the owner's body with no header at all is held too.
func TestGatewayHolds(t *testing.T) {
	for _, c := range []struct {
		name  string
		first func(w http.ResponseWriter)
		slept []time.Duration
	}{
		{"Retry-After 2", func(w http.ResponseWriter) { refuse(w, 429, "2", rateBody) }, secs(2)},
		{"the owner's relay, no headers", func(w http.ResponseWriter) {
			refuse(w, 429, "", `{"error":{"code":"tpm","message":"token rate limit (1000000/min) reached","type":"rate_limit_exceeded"}}`)
		}, secs(1)},
		{"a 503 that says when", func(w http.ResponseWriter) { refuse(w, 503, "5", `{"error":{"message":"overloaded"}}`) }, secs(5)},
	} {
		t.Run(c.name, func(t *testing.T) {
			fresh(t, 0)
			slept := fakeTime(t)
			calls := scriptedUp(t, func(n int, w http.ResponseWriter) bool {
				if n == 0 {
					c.first(w)
					return true
				}
				return false
			})
			w := proxy(context.Background(), chat, "fake/m")
			if w.Code != 200 || calls() != 2 || !slices.Equal(slept(), c.slept) {
				t.Errorf("%d after %d calls, slept %v (want %v)", w.Code, calls(), slept(), c.slept)
			}
			d, n, ok := llm.ParseHeld(w.Header().Get(llm.HeldHeader))
			if !ok || d != c.slept[0] || n != 2 {
				t.Errorf("%s: %q", llm.HeldHeader, w.Header().Get(llm.HeldHeader))
			}
		})
	}
}

// covers D333 — what is not held: a wait past the hold, a used-up quota.
func TestGatewayAnswersAtOnce(t *testing.T) {
	for _, c := range []struct {
		name, ra, body string
	}{
		{"Retry-After 600", "600", rateBody},
		{"a used-up quota", "", `{"error":{"message":"You exceeded your current quota, please check your plan and billing details.","type":"insufficient_quota","code":"insufficient_quota"}}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			fresh(t, 0)
			slept := fakeTime(t)
			calls := scriptedUp(t, func(_ int, w http.ResponseWriter) bool { refuse(w, 429, c.ra, c.body); return true })
			w := proxy(context.Background(), chat, "fake/m")
			if w.Code != 429 || w.Body.String() != c.body || w.Header().Get("Retry-After") != c.ra || calls() != 1 || len(slept()) != 0 || w.Header().Get(llm.HeldHeader) != "" {
				t.Errorf("%d %q (Retry-After %q) after %d calls, slept %v", w.Code, w.Body, w.Header().Get("Retry-After"), calls(), slept())
			}
		})
	}
}

// covers D333 — a refusal that states no wait is made again after 1, 2, 4,
// 8, 15, then 30 s each time, for 180 s in all; then the last refusal is
// answered, as it came.
func TestGatewayHoldBudget(t *testing.T) {
	fresh(t, 0)
	slept := fakeTime(t)
	calls := scriptedUp(t, func(_ int, w http.ResponseWriter) bool { refuse(w, 429, "", rateBody); return true })
	w := proxy(context.Background(), chat, "fake/m")
	if want := secs(1, 2, 4, 8, 15, 30, 30, 30, 30, 30); w.Code != 429 || w.Body.String() != rateBody || calls() != 11 || !slices.Equal(slept(), want) {
		t.Errorf("%d after %d calls, slept %v (want %v)", w.Code, calls(), slept(), want)
	}
	if v := w.Header().Get(llm.HeldHeader); v != "180000; tries=11" {
		t.Errorf("%s: %q", llm.HeldHeader, v)
	}
}

// covers D333 — a 5xx keeps its retries: three, at the old spacing (which
// is random: only the count is checked), or the wait a Retry-After states.
func TestGatewayServerErrors(t *testing.T) {
	fresh(t, 0)
	slept := fakeTime(t)
	calls := scriptedUp(t, func(_ int, w http.ResponseWriter) bool {
		refuse(w, 502, "", `{"error":{"message":"bad gateway"}}`)
		return true
	})
	if w := proxy(context.Background(), chat, "fake/m"); w.Code != 502 || calls() != 4 || len(slept()) != 3 {
		t.Errorf("a 502: %d after %d calls, slept %v", w.Code, calls(), slept())
	}
	for i, d := range slept() {
		if base := 400 * time.Millisecond << i; d < base || d > base*3/2 {
			t.Errorf("retry %d waited %v, outside [%v, %v]", i+1, d, base, base*3/2)
		}
	}

	fresh(t, 0)
	slept = fakeTime(t)
	calls = scriptedUp(t, func(n int, w http.ResponseWriter) bool {
		if n == 0 {
			refuse(w, 500, "7", `{"error":{"message":"oops"}}`)
			return true
		}
		return false
	})
	if w := proxy(context.Background(), chat, "fake/m"); w.Code != 200 || calls() != 2 || !slices.Equal(slept(), secs(7)) {
		t.Errorf("a 500 with Retry-After 7: %d after %d calls, slept %v", w.Code, calls(), slept())
	}
}
