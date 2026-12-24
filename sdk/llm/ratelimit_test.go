package llm

import (
	"net/http"
	"strconv"
	"testing"
	"time"
)

// ownerBody is the refusal that started D333, word for word: a relay's
// per-minute token limit, with no header to say when it lifts.
const ownerBody = `{"error":{"code":"tpm","message":"token rate limit (1000000/min) reached","type":"rate_limit_exceeded"}}`

func hdr(kv ...string) http.Header {
	h := http.Header{}
	for i := 0; i+1 < len(kv); i += 2 {
		h.Set(kv[i], kv[i+1])
	}
	return h
}

// covers D333 — which refusals are short-term (held and tried again) and
// which only a person lifts or no later try passes.
func TestThrottled(t *testing.T) {
	cases := []struct {
		name   string
		status int
		h      http.Header
		body   string
		want   bool
	}{
		{"the owner's relay: tpm, no headers", 429, nil, ownerBody, true},
		{"OpenAI's per-minute limit, pointing at the billing page", 429, hdr("Retry-After", "2"),
			`{"error":{"message":"Rate limit reached for gpt-5 in organization org-x on tokens per min (TPM): Limit 30000, Used 29000, Requested 2000. Please try again in 2s. You can increase your rate limit by adding a payment method to your account at https://platform.openai.com/account/billing.","type":"tokens","code":"rate_limit_exceeded"}}`, true},
		{"Gemini's per-minute quota", 429, nil, `{"error":{"code":429,"message":"Quota exceeded for quota metric 'Generate Content API requests per minute'","status":"RESOURCE_EXHAUSTED"}}`, true},
		{"an unknown 429, not even JSON", 429, nil, `<html>slow down</html>`, true},
		{"an empty 429", 429, nil, ``, true},
		{"xbind's own busy refusal", 429, hdr("Retry-After", "1"), `{"error":{"message":"too many LLM calls at once","type":"rate_limit_error","code":"xbin_llm_busy"}}`, true},
		{"OpenAI's used-up quota", 429, nil, `{"error":{"message":"You exceeded your current quota, please check your plan and billing details.","type":"insufficient_quota","code":"insufficient_quota"}}`, false},
		{"OpenAI's hard billing limit", 429, nil, `{"error":{"message":"Billing hard limit has been reached","type":"invalid_request_error","code":"billing_hard_limit_reached"}}`, false},
		{"Anthropic's credit balance", 429, nil, `{"error":{"message":"Your credit balance is too low to access the Anthropic API.","type":"invalid_request_error"}}`, false},
		{"a relay's insufficient credits", 429, nil, `{"error":{"message":"Insufficient credits","code":"insufficient_credits"}}`, false},
		{"xbind's own quota refusal", 429, hdr("Retry-After", "43200"), `{"error":{"message":"LLM quota reached: your daily LLM token quota","type":"insufficient_quota","code":"xbin_llm_quota_exceeded"}}`, false},
		{"one request over the per-minute limit", 429, nil, `{"error":{"message":"Request too large for gpt-4o in organization org-x on tokens per min (TPM): Limit 30000, Requested 45000. The input or output tokens must be reduced in order to run successfully.","type":"tokens","code":"rate_limit_exceeded"}}`, false},
		{"a 503 that says when", 503, hdr("Retry-After", "5"), `{"error":{"message":"overloaded"}}`, true},
		{"a 503 in milliseconds", 503, hdr("Retry-After-Ms", "800"), ``, true},
		{"a 503 that doesn't", 503, nil, `{"error":{"message":"overloaded"}}`, false},
		{"Anthropic's 529 that says when", 529, hdr("Retry-After", "3"), `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`, true},
		{"a 529 that doesn't", 529, nil, `{"type":"error","error":{"type":"overloaded_error"}}`, false},
		{"a 500", 500, hdr("Retry-After", "5"), `{}`, false},
		{"a 400", 400, nil, `{"error":{"message":"bad"}}`, false},
		{"a 200", 200, nil, `{}`, false},
	}
	for _, c := range cases {
		h := c.h
		if h == nil {
			h = http.Header{}
		}
		if got := Throttled(c.status, h, []byte(c.body)); got != c.want {
			t.Errorf("%s: Throttled = %v, want %v", c.name, got, c.want)
		}
	}
}

// covers D333 — the wait an answer states, in the order the rule gives.
func TestRetryAfter(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		h    http.Header
		want time.Duration
		ok   bool
	}{
		{"none", hdr(), 0, false},
		{"seconds", hdr("Retry-After", "2"), 2 * time.Second, true},
		{"decimal seconds", hdr("Retry-After", "1.5"), 1500 * time.Millisecond, true},
		{"zero", hdr("Retry-After", "0"), 0, true},
		{"an HTTP date", hdr("Retry-After", now.Add(90*time.Second).Format(http.TimeFormat)), 90 * time.Second, true},
		{"a date gone by", hdr("Retry-After", now.Add(-time.Minute).Format(http.TimeFormat)), 0, true},
		{"Retry-After before retry-after-ms", hdr("Retry-After", "3", "Retry-After-Ms", "250"), 3 * time.Second, true},
		{"retry-after-ms", hdr("Retry-After-Ms", "250"), 250 * time.Millisecond, true},
		{"garbage Retry-After falls through", hdr("Retry-After", "soon", "Retry-After-Ms", "40"), 40 * time.Millisecond, true},
		{"a negative one states nothing", hdr("Retry-After", "-5"), 0, false},
		{"tokens only", hdr("X-Ratelimit-Reset-Tokens", "6m0s"), 6 * time.Minute, true},
		{"requests only", hdr("X-Ratelimit-Reset-Requests", "250ms"), 250 * time.Millisecond, true},
		{"both, tokens spent", hdr("X-Ratelimit-Reset-Tokens", "1s", "X-Ratelimit-Reset-Requests", "20s",
			"X-Ratelimit-Remaining-Tokens", "0", "X-Ratelimit-Remaining-Requests", "12"), time.Second, true},
		{"both, requests spent", hdr("X-Ratelimit-Reset-Tokens", "40s", "X-Ratelimit-Reset-Requests", "2s",
			"X-Ratelimit-Remaining-Tokens", "900", "X-Ratelimit-Remaining-Requests", "0"), 2 * time.Second, true},
		{"both spent: the larger", hdr("X-Ratelimit-Reset-Tokens", "1s", "X-Ratelimit-Reset-Requests", "20s",
			"X-Ratelimit-Remaining-Tokens", "0", "X-Ratelimit-Remaining-Requests", "0"), 20 * time.Second, true},
		{"counters not said: the larger", hdr("X-Ratelimit-Reset-Tokens", "1m2.5s", "X-Ratelimit-Reset-Requests", "20s"), 62500 * time.Millisecond, true},
		{"a bare number is seconds", hdr("X-Ratelimit-Reset-Tokens", "7"), 7 * time.Second, true},
		{"a Unix time", hdr("X-Ratelimit-Reset-Requests", strconv.FormatInt(now.Unix()+30, 10)), 30 * time.Second, true},
		{"Retry-After wins over resets", hdr("Retry-After", "4", "X-Ratelimit-Reset-Tokens", "6m0s"), 4 * time.Second, true},
		{"absurdly long is clamped", hdr("Retry-After", "99999999999"), maxStatedWait, true},
	}
	for _, c := range cases {
		got, ok := RetryAfter(c.h, now)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: RetryAfter = %v, %v; want %v, %v", c.name, got, ok, c.want, c.ok)
		}
	}
}

// covers D333 — the backoff when nothing is stated: 1, 2, 4, 8, 15, 30, 30…
// s, and jitter only ever shortens a step, by at most a fifth.
func TestBackoff(t *testing.T) {
	want := []time.Duration{1, 2, 4, 8, 15, 30, 30, 30}
	var sum time.Duration
	for i, w := range want {
		if got := Backoff(i, 0); got != w*time.Second {
			t.Errorf("Backoff(%d, 0) = %v, want %v", i, got, w*time.Second)
		}
		sum += Backoff(i, 0)
	}
	if sum != 120*time.Second {
		t.Errorf("the first eight steps add up to %v", sum)
	}
	for _, j := range []float64{0.001, 0.5, 0.999} {
		for i := range want {
			d, step := Backoff(i, j), Backoff(i, 0)
			if d > step || d < step*4/5 {
				t.Errorf("Backoff(%d, %v) = %v: outside [%v, %v]", i, j, d, step*4/5, step)
			}
		}
	}
	if Backoff(-3, 0) != time.Second {
		t.Error("a negative count is the first step")
	}
}

func TestHeldValue(t *testing.T) {
	v := HeldValue(32500*time.Millisecond, 3)
	if v != "32500; tries=3" {
		t.Fatalf("HeldValue = %q", v)
	}
	d, n, ok := ParseHeld(v)
	if !ok || d != 32500*time.Millisecond || n != 3 {
		t.Errorf("ParseHeld(%q) = %v, %d, %v", v, d, n, ok)
	}
	for _, bad := range []string{"", "12", "x; tries=1", "12; tries=x", "-1; tries=2", "12; try=2", "12; tries=-1"} {
		if _, _, ok := ParseHeld(bad); ok {
			t.Errorf("ParseHeld(%q) took it", bad)
		}
	}
}

// A used-up allowance is one a person lifts; a request too large for the
// limit is a hard limit and no used-up allowance; a rate limit is neither.
func TestUsedUp(t *testing.T) {
	for _, c := range []struct {
		status     int
		body       string
		used, hard bool
	}{
		{402, ``, true, false},
		{402, `{"error":{"message":"Insufficient Balance"}}`, true, true},
		{429, `{"error":{"type":"insufficient_quota","message":"You exceeded your current quota"}}`, true, true},
		{400, `{"error":{"message":"Your credit balance is too low to access the API"}}`, true, true},
		{429, `{"error":{"message":"Request too large for m on tokens per min (TPM)"}}`, false, true},
		{429, `{"error":{"message":"Rate limit reached","code":"rate_limit_exceeded"}}`, false, false},
		{200, `the credit balance of the customer`, false, true},
	} {
		if got := UsedUp(c.status, []byte(c.body)); got != c.used {
			t.Errorf("%d %s: used up %v", c.status, c.body, got)
		}
		if got := HardLimit([]byte(c.body)); got != c.hard {
			t.Errorf("%d %s: a hard limit %v", c.status, c.body, got)
		}
	}
}
