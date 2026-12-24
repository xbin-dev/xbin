package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A refused model call in a person's words, on both wires, streamed or not:
// what is used up and whose, when it comes back, who changes it and where;
// never the provider's JSON in the open, which is in the details.
func TestRefusedCallWords(t *testing.T) {
	const quota = `"type":"insufficient_quota","code":"xbin_llm_quota_exceeded","message":"x"`
	const usedUp = "The allowance of the account at the model's provider is used up"
	cases := []struct {
		name   string
		status int
		body   string
		header [2]string
		wants  []string
		more   string
	}{
		{"a gateway's 402", 402, `{"error":{"code":"insufficient_quota","message":"the test allowance of 18000000 tokens is used up: 18002965 spent","status":402,"type":"insufficient_quota"}}`, [2]string{},
			[]string{usedUp + ". The provider says: the test allowance of 18000000 tokens is used up: 18002965 spent. It is raised at the provider; an admin can set another provider or key on /xbin/llm", "or pick another model"}, `"status": 402`},
		{"a 402 with no words", 402, ``, [2]string{}, []string{usedUp + ". It is raised"}, "402 Payment Required"},
		{"OpenAI's 429 for a used-up quota", 429, `{"error":{"message":"You exceeded your current quota, please check your plan and billing details.","type":"insufficient_quota","code":"insufficient_quota"}}`, [2]string{"Retry-After", "7200"},
			[]string{usedUp, "You exceeded your current quota", "It comes back in 2h00m"}, "insufficient_quota"},
		{"DeepSeek's balance", 402, `{"error":{"message":"Insufficient Balance","type":"unknown_error","param":null,"code":"invalid_request_error"}}`, [2]string{}, []string{usedUp + ". The provider says: Insufficient Balance"}, "unknown_error"},
		{"the person's quota in xbin", 429, `{"error":{` + quota + `,"quota":"user.tokensPerDay","resets":"2027-01-02T00:00:00Z","limit":2000000,"used":2000100}}`, [2]string{},
			[]string{"Your 2M tokens for today are used up. It resets on 2 Jan at 00:00 UTC. A workspace admin can raise the quota on /xbin/llm"}, "tokensPerDay"},
		{"an organisation's", 429, `{"error":{` + quota + `,"quota":"org:eng.costPerMonth","resets":"2027-02-01T00:00:00Z","limit":50}}`, [2]string{},
			[]string{"Your organisation's $50.00 budget for this month is used up", "An admin of eng, or a workspace admin can raise the quota"}, "costPerMonth"},
		{"the workspace's", 429, `{"error":{` + quota + `,"quota":"workspace.tokensPerMonth","resets":"2027-02-01T00:00:00Z","limit":1000000}}`, [2]string{},
			[]string{"The workspace's 1M tokens for this month are used up"}, "workspace.tokensPerMonth"},
		{"a rule of the connector", 403, `{"error":{"code":"xbin_llm_policy","message":"this model is not allowed for you"}}`, [2]string{},
			[]string{"xbin's model connector refused the call (403: this model is not allowed for you)", "/xbin/llm"}, "xbin_llm_policy"},
		{"a key", 401, `{"error":{"message":"Incorrect API key provided"}}`, [2]string{}, []string{"refused xbin's key or access (401: Incorrect API key provided)", "an admin fixes the provider's key"}, "Incorrect"},
		{"a bad request", 400, `{"error":{"message":"maximum context length is 8192 tokens."}}`, [2]string{}, []string{"refused the request (400: maximum context length is 8192 tokens). Sending it again as it is won't help"}, "maximum"},
		{"a proxy's page", 400, "<html><body>no such page</body></html>", [2]string{}, []string{"refused the request (400 Bad Request)"}, "no such page"},
	}
	for _, c := range cases {
		for _, wire := range []string{"chat", "responses"} {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if c.header[0] != "" {
					w.Header().Set(c.header[0], c.header[1])
				}
				w.WriteHeader(c.status)
				_, _ = w.Write([]byte(c.body))
			}))
			calls := 0
			_, err := testGW(srv).Chat(context.Background(), LLMRequest{Model: "m", Wire: wire, Stream: true}, func(LLMEvent) { calls++ })
			srv.Close()
			checkRefused(t, c.name+", "+wire, err, c.wants, c.more)
		}
	}
	// said inside a stream that had begun: no status, only the error's code
	for wire, line := range map[string]string{
		"chat":      `{"error":{"message":"the account has nothing left","code":"insufficient_quota"}}`,
		"responses": `{"type":"response.failed","response":{"id":"r","status":"failed","error":{"code":"insufficient_quota","message":"the account has nothing left"}}}`,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { sse(w, line) }))
		_, err := testGW(srv).Chat(context.Background(), LLMRequest{Model: "m", Wire: wire, Stream: true}, func(LLMEvent) {})
		srv.Close()
		checkRefused(t, "in a stream, "+wire, err, []string{usedUp + ". The provider says: the account has nothing left"}, "insufficient_quota")
	}
	// a provider that is down: as before, tried again, and said without its JSON
	down := &llmFailed{err: errors.New(`llm-gw 503 Service Unavailable: {"error":{"message":"overloaded"}}`), Status: 503, Transient: true}
	if got := llmStopWords(down, 4, 16); !strings.Contains(got, "kept failing (503: overloaded): 4 tries") || strings.Contains(got, "{") {
		t.Errorf("a provider that is down: %s", got)
	}
	if got := llmStopWords(errors.New("the transcript cannot be sent"), 1, 1); got != "the transcript cannot be sent" {
		t.Errorf("no provider's: %s", got)
	}
}

func checkRefused(t *testing.T, name string, err error, wants []string, more string) {
	t.Helper()
	var f *llmFailed
	if !errors.As(err, &f) {
		t.Errorf("%s: %v", name, err)
		return
	}
	if f.Transient {
		t.Errorf("%s: tried again", name)
	}
	got := llmStopWords(err, 1, 1)
	for _, want := range append(wants, "Nothing is lost: write again") {
		if !strings.Contains(got, want) {
			t.Errorf("%s: %q lacks %q", name, got, want)
		}
	}
	if strings.ContainsAny(got, "{}<>—·\n") {
		t.Errorf("%s: %q", name, got)
	}
	if d := refusalDetails(err, got); !strings.Contains(d, more) {
		t.Errorf("%s: the details %q lack %q", name, d, more)
	}
}

// A 429 that says a quota is used up is not tried again; a rate limit is.
func TestUsedUpIsNotTriedAgain(t *testing.T) {
	for body, want := range map[string]bool{
		`{"error":{"code":"rate_limit_exceeded","message":"Rate limit reached for m"}}`:       true,
		`{"error":{"type":"insufficient_quota","message":"You exceeded your current quota"}}`: false,
		`{"error":{"message":"Your credit balance is too low"}}`:                              false,
	} {
		if got := llmTransient(429, body); got != want {
			t.Errorf("%s: %v", body, got)
		}
	}
	err := &llmFailed{err: errors.New("x"), Status: 402}
	if _, again := turnRetry(err, 0, time.Second); again || llmTransient(402, "") {
		t.Error("a 402 is tried again")
	}
}
