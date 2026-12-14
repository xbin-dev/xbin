//go:build linux && integration

package llm

// hold_test.go — a short-term rate limit through a real xbind (D333,
// docs/llm.md "When the provider rate-limits"): hack/fakeopenai refuses
// the next calls as a relay's per-minute token limit does (POST
// /debug/refuse), and the connector holds the call and makes it again
// instead of passing the refusal on — the answer is the model's, saying how
// long it was held and how many times the provider was asked; with holding
// switched off the refusal passes as before.

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	sdkllm "github.com/xbin-dev/xbin/sdk/llm"
	"github.com/xbin-dev/xbin/test/xbindtest"
)

func TestConnectorHoldsRateLimits(t *testing.T) {
	a := xbindtest.Require(t)
	fake := xbindtest.FakeOpenAI(t, a)
	d := xbindtest.Start(t, a, xbindtest.Options{Auth: true})
	must := func(want int, method, path string, body any, hdrs ...xbindtest.Header) xbindtest.Resp {
		t.Helper()
		r := d.Call(t, method, path, body, hdrs...)
		if r.Status != want {
			t.Fatalf("%s %s = %d, want %d: %s", method, path, r.Status, want, r)
		}
		return r
	}
	refuse := func(n int, retryAfter string) {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"n": n, "retryAfter": retryAfter})
		resp, err := http.Post(fake+"/debug/refuse", "application/json", bytes.NewReader(b))
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("POST /debug/refuse: %v %v", resp, err)
		}
		resp.Body.Close()
	}
	must(200, "PUT", "/api/xbin/llm/upstreams/house", map[string]any{"baseURL": fake + "/v1", "key": "sk-fake-HOLD-house-0000", "models": []string{"fake-chat"}})

	// two refusals a second apart, then the answer: one call, held about 2 s
	refuse(2, "1")
	start := time.Now()
	r := must(200, "POST", "/api/xbin/llm/v1/chat/completions", chat("house/fake-chat", "hello", false))
	took := time.Since(start)
	held, tries, ok := sdkllm.ParseHeld(r.Header.Get(sdkllm.HeldHeader))
	if !ok || tries != 3 || held < 2*time.Second || held > 4*time.Second || took < 2*time.Second || !strings.Contains(string(r.Body), `"choices"`) {
		t.Errorf("a held call: %q after %v: %s", r.Header.Get(sdkllm.HeldHeader), took, r)
	}
	var usage struct{ Rows []usageRow }
	must(200, "GET", "/api/xbin/llm/usage", nil).Decode(t, &usage)
	if len(usage.Rows) != 1 || usage.Rows[0].Requests != 1 || usage.Rows[0].Failed != 0 {
		t.Errorf("a held call is metered once: %+v", usage.Rows)
	}

	// switched off: the refusal passes as it came, at once
	must(200, "PUT", "/api/xbin/llm/config", map[string]any{"rateLimitHold": -1})
	refuse(1, "1")
	r = d.Call(t, "POST", "/api/xbin/llm/v1/chat/completions", chat("house/fake-chat", "hello", false))
	if r.Status != 429 || r.Header.Get("Retry-After") != "1" || r.Header.Get(sdkllm.HeldHeader) != "" || !strings.Contains(string(r.Body), "token rate limit") {
		t.Errorf("holding off: %d %v %s", r.Status, r.Header, r)
	}
	refuse(0, "")
}
