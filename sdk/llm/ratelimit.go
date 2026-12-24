package llm

import (
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ratelimit.go — reading a refusal that may be gone in a moment (D333):
// whether a provider's answer is a short-term rate limit, worth holding the
// call and asking again, or a limit only a person lifts; how long the
// answer says to wait; and the backoff when it says nothing. xbind's LLM
// connector and the llm-gw tile hold calls by the same rule.

// HeldHeader, on an answer, says the call was held instead of refused: how
// long it waited (for a short-term rate limit to pass, for its caller's
// slot) and how many times the provider was asked. Its value is
// "<milliseconds>; tries=<n>" (HeldValue, ParseHeld); a call that was not
// held has none.
const HeldHeader = "X-XBin-LLM-Held"

// Throttled reports whether an answer of status, with headers h and body,
// is a short-term rate limit: a 429, or a 503 or 529 that says when to come
// back (Retry-After, retry-after-ms) — unless the body says it is a limit
// that a later try won't pass (HardLimit). An unknown 429 is short-term.
func Throttled(status int, h http.Header, body []byte) bool {
	switch status {
	case http.StatusTooManyRequests:
	case http.StatusServiceUnavailable, 529: // 529: Anthropic's "overloaded"
		if strings.TrimSpace(h.Get("Retry-After")) == "" && strings.TrimSpace(h.Get("Retry-After-Ms")) == "" {
			return false
		}
	default:
		return false
	}
	return !HardLimit(body)
}

// usedUpMarks are what a refusal's body says when a quota or a balance only
// a person lifts is used up. Matched in lower case anywhere in the body —
// the error's type, code or message. Never a bare "billing" or "quota":
// OpenAI's per-minute limits point at the billing page to raise them, and
// Gemini's say "quota exceeded" for a per-minute quota.
var usedUpMarks = []string{
	"insufficient_quota",                  // OpenAI's type and code for a used-up quota (and xbind's own quota refusal)
	"billing_hard_limit_reached",          // OpenAI
	"billing_not_active",                  // OpenAI
	"exceeded your current quota",         // OpenAI's message
	"check your plan and billing details", // …and its other half
	"credit balance",                      // Anthropic: "Your credit balance is too low"
	"insufficient credit",                 // OpenRouter and relays
	"insufficient_credit",
	"insufficient balance", // DeepSeek and others
	"insufficient_balance",
}

// tooLargeMarks are what it says when the request itself is larger than the
// limit: it never passes.
var tooLargeMarks = []string{
	"request too large", // OpenAI: one request over the per-minute limit
	"must be reduced",
}

// HardLimit reports whether a refusal's body says a later try won't pass: a
// quota or a balance used up, or a request too large for the limit itself.
func HardLimit(body []byte) bool { return marked(body, usedUpMarks) || marked(body, tooLargeMarks) }

// UsedUp reports whether an answer of status with body refuses the call
// because an allowance is used up — the account's quota or its balance (a
// 402 always) — which only a person lifts, or its reset.
func UsedUp(status int, body []byte) bool {
	return status == http.StatusPaymentRequired || status >= 400 && marked(body, usedUpMarks)
}

func marked(body []byte, marks []string) bool {
	if len(body) > 64<<10 {
		body = body[:64<<10]
	}
	low := strings.ToLower(string(body))
	for _, m := range marks {
		if strings.Contains(low, m) {
			return true
		}
	}
	return false
}

// maxStatedWait bounds what RetryAfter answers: anything longer is beyond
// every hold, and arithmetic past it would overflow.
const maxStatedWait = 30 * 24 * time.Hour

// RetryAfter is the wait an answer's headers state before another try, and
// whether they state one at all. In this order: Retry-After (seconds, or an
// HTTP date — against now); retry-after-ms; OpenAI's
// x-ratelimit-reset-tokens and x-ratelimit-reset-requests (durations such as
// "1s", "250ms", "6m0s") — the one whose remaining counter is the one at 0
// when the other's isn't, else the larger. A value that doesn't parse
// states nothing.
func RetryAfter(h http.Header, now time.Time) (time.Duration, bool) {
	if v := strings.TrimSpace(h.Get("Retry-After")); v != "" {
		if d, ok := seconds(v); ok {
			return d, true
		}
		if t, err := http.ParseTime(v); err == nil {
			return clampWait(t.Sub(now)), true
		}
	}
	if v := strings.TrimSpace(h.Get("Retry-After-Ms")); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f >= 0 && !math.IsInf(f, 0) && !math.IsNaN(f) {
			return clampWait(time.Duration(math.Min(f, float64(maxStatedWait/time.Millisecond)) * float64(time.Millisecond))), true
		}
	}
	tok, okT := resetIn(h.Get("X-Ratelimit-Reset-Tokens"), now)
	req, okR := resetIn(h.Get("X-Ratelimit-Reset-Requests"), now)
	switch {
	case okT && okR:
		remT, hasT := counter(h.Get("X-Ratelimit-Remaining-Tokens"))
		remR, hasR := counter(h.Get("X-Ratelimit-Remaining-Requests"))
		switch {
		case hasT && hasR && remT == 0 && remR > 0:
			return tok, true
		case hasT && hasR && remR == 0 && remT > 0:
			return req, true
		}
		return max(tok, req), true // both spent, or not said: the larger is the safe reading
	case okT:
		return tok, true
	case okR:
		return req, true
	}
	return 0, false
}

// seconds reads a whole or decimal number of seconds.
func seconds(v string) (time.Duration, bool) {
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || f < 0 || math.IsInf(f, 0) || math.IsNaN(f) || strings.ContainsAny(v, "eExXpP") {
		return 0, false
	}
	return clampWait(time.Duration(math.Min(f, maxStatedWait.Seconds()) * float64(time.Second))), true
}

// resetIn reads an x-ratelimit-reset-* value: a Go-style duration ("6m0s",
// "250ms"), or a bare number — seconds, or past 1e9 a Unix time.
func resetIn(v string, now time.Time) (time.Duration, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, false
	}
	if d, err := time.ParseDuration(v); err == nil {
		if d < 0 {
			return 0, false
		}
		return clampWait(d), true
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || f < 0 || math.IsInf(f, 0) || math.IsNaN(f) {
		return 0, false
	}
	if f > 1e9 {
		return clampWait(time.Unix(int64(f), 0).Sub(now)), true
	}
	return seconds(v)
}

func counter(v string) (int64, bool) {
	n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	return n, err == nil
}

func clampWait(d time.Duration) time.Duration {
	return min(max(d, 0), maxStatedWait)
}

// backoffSteps are the waits before another try when a refusal states
// none: 1, 2, 4, 8, 15, then 30 s each time.
var backoffSteps = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 15 * time.Second, 30 * time.Second}

// Backoff is the wait before the try that follows the n'th refusal in a row
// (from 0) that stated no wait (backoffSteps), less up to a fifth of it by
// jitter — a random number in [0, 1); 0 is the whole step — so callers that
// met the same refusal don't come back together. Never longer than its step.
func Backoff(n int, jitter float64) time.Duration {
	d := backoffSteps[min(max(n, 0), len(backoffSteps)-1)]
	if jitter > 0 && jitter < 1 {
		d -= time.Duration(float64(d) / 5 * jitter)
	}
	return d
}

// HeldValue is HeldHeader's value: held, in whole milliseconds, and tries.
func HeldValue(held time.Duration, tries int) string {
	return fmt.Sprintf("%d; tries=%d", max(held, 0).Milliseconds(), max(tries, 0))
}

// ParseHeld reads HeldHeader's value; ok is false when v isn't one.
func ParseHeld(v string) (held time.Duration, tries int, ok bool) {
	ms, rest, found := strings.Cut(strings.TrimSpace(v), ";")
	if !found {
		return 0, 0, false
	}
	n, err := strconv.ParseInt(strings.TrimSpace(ms), 10, 64)
	if err != nil || n < 0 || n > int64(maxStatedWait/time.Millisecond) {
		return 0, 0, false
	}
	t, ok := strings.CutPrefix(strings.TrimSpace(rest), "tries=")
	if !ok {
		return 0, 0, false
	}
	k, err := strconv.Atoi(strings.TrimSpace(t))
	if err != nil || k < 0 {
		return 0, 0, false
	}
	return time.Duration(n) * time.Millisecond, k, true
}
