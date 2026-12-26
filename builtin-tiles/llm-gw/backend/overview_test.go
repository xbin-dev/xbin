package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type overviewOut struct {
	Backends []struct {
		Name, Host string
		HasToken   bool
		Active     int
		Reqs       int64
		Last       lastCall
	}
	Days      []day
	Problems  []problem
	MayChange bool
}

func overview(t *testing.T, h hdrs) (out overviewOut, raw string) {
	t.Helper()
	w := httptest.NewRecorder()
	handleOverview(w, request(context.Background(), "GET", "/overview", "", h))
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 200 {
		t.Fatalf("GET /overview: %d %s", w.Code, w.Body)
	}
	return out, w.Body.String()
}

// What was used is there by day, the last 60, after a restart too.
func TestOverviewDays(t *testing.T) {
	fresh(t, 0)
	up, _ := wireUpstream(t)
	setConfig(t, `{"backends":{"fake":{"baseURL":"`+up.URL+`"}},"pricing":{"chat-body":{"in":2,"out":10}}}`)
	at := time.Date(2026, 12, 1, 23, 59, 0, 0, time.UTC)
	defer func(f func() time.Time) { now = f }(now)
	now = func() time.Time { return at }
	proxy(context.Background(), chat, "chat-body")
	proxy(context.Background(), alice, "chat-body")
	at = at.Add(2 * time.Minute)
	proxy(context.Background(), chat, "chat-body")
	hist.Lock()
	hist.loaded = false // a restart
	hist.Unlock()
	o, raw := overview(t, owner)
	if len(o.Days) != 2 || o.Days[0].Day != "2026-12-01" || o.Days[0].Reqs != 2 || o.Days[0].TokIn != 2468 || o.Days[1].Day != "2026-12-02" || o.Days[1].Reqs != 1 || o.Days[1].Cost <= 0 {
		t.Fatalf("days: %+v", o.Days)
	}
	if strings.Contains(raw, "alice") || strings.Contains(raw, "apps/") {
		t.Fatalf("it says who called: %s", raw)
	}
	for range 70 {
		at = at.Add(24 * time.Hour)
		proxy(context.Background(), chat, "chat-body")
	}
	if o, _ := overview(t, owner); len(o.Days) != maxDays || o.Days[59].Day != at.Format(time.DateOnly) {
		t.Fatalf("%d days, the last %s", len(o.Days), o.Days[len(o.Days)-1].Day)
	}
}

// A failure is a kind, a code and how often; never the provider's words,
// which may quote what was asked.
func TestOverviewProblems(t *testing.T) {
	fresh(t, 0)
	defer func(f func(context.Context, time.Duration) bool) { sleep = f }(sleep)
	sleep = func(context.Context, time.Duration) bool { return true }
	replies := map[string]struct {
		status int
		body   string
	}{
		"key":   {401, `{"error":{"message":"Incorrect API key provided: sk-abc","code":"invalid_api_key"}}`},
		"quota": {429, `{"error":{"message":"You exceeded your current quota","type":"insufficient_quota","code":"insufficient_quota"}}`},
		"long":  {400, `{"error":{"message":"SECRET PROMPT is too long","code":"the prompt SECRET is too long"}}`},
		"down":  {500, `<html>oops</html>`},
		"gone":  {404, `{"error":{"message":"no such model","code":"model_not_found"}}`},
		"fine":  {200, `{"usage":{"prompt_tokens":1,"completion_tokens":1}}`},
	}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Model string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(replies[body.Model].status)
		_, _ = w.Write([]byte(replies[body.Model].body))
	}))
	setConfig(t, `{"backends":{"fake":{"baseURL":"`+up.URL+`"},"other":{"baseURL":"https://llm.example/v1"}}}`)
	for _, m := range []string{"key", "key", "quota", "long", "down", "gone", "fine", "key"} {
		proxy(context.Background(), chat, "fake/"+m)
	}
	proxy(context.Background(), chat, "other/x") // it has no token
	up.Close()
	proxy(context.Background(), chat, "fake/fine")
	o, raw := overview(t, hdrs{"X-XBin-From": "apps/llm-gw", "X-XBin-User": "bob", "X-XBin-User-Level": "read"})
	var got []string
	for _, p := range o.Problems {
		got = append(got, p.Kind+" "+p.Backend+"/"+p.Model+" "+p.Code+strings.Repeat("+", p.Count-1))
	}
	want := "unreachable fake/fine |key other/x no_key|key fake/key invalid_api_key++|model fake/gone model_not_found|provider fake/down |request fake/long |quota fake/quota insufficient_quota"
	if strings.Join(got, "|") != want {
		t.Fatalf("problems:\n%s\nwant\n%s", strings.Join(got, "|"), want)
	}
	if strings.Contains(raw, "SECRET") || strings.Contains(raw, "sk-abc") || o.MayChange {
		t.Fatalf("it says too much: %s", raw)
	}
	// every call is one of its provider's and one of its day's: also the one nobody answered
	var ofDays, ofBackends int64
	for _, d := range o.Days {
		ofDays += d.Reqs
	}
	for _, x := range o.Backends {
		ofBackends += x.Reqs
	}
	if ofDays != ofBackends || ofDays == 0 {
		t.Fatalf("%d calls by day, %d by provider", ofDays, ofBackends)
	}
	b := o.Backends
	if len(b) != 2 || b[0].Name != "fake" || !b[0].HasToken || b[0].Last.OK == 0 || b[0].Last.Fail == 0 || b[1].Host != "llm.example" || b[1].HasToken || b[1].Last.OK != 0 {
		t.Fatalf("backends: %+v", b)
	}
}
