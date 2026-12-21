package acp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// The fixtures in testdata/account are byte for byte what the pinned
// adapters write, built by their own code (the field order is theirs):
//
//	claude-agent-acp 0.117.1, dist/
//	  claude-auth-max.jsonl      auth-status.js:74-96 (toAcpAuthStatus) of :253-266 (a subscription)
//	  claude-auth-token.json     auth-status.js:74-96 of :201-207 (a setup-token: no email)
//	  claude-legacy-max.jsonl    auth-status-reporter.js:76-80 ({authStatus: next}) of :253-266
//	  claude-quota.jsonl         quota-status.js:27-52, :93-117 (meters), :292 (pool), :310-317 (extra usage unavailable)
//	  claude-quota-empty.json    quota-status.js:144 (no pools before a turn)
//	  claude-quota-exceeded.jsonl quota-status.js:189-207 (-32003 data)
//	codex-acp 2.15.0, dist/index.js
//	  codex-auth-plus.json       :37047-37061 (toAcpAuthStatus) of :37098-37112 (chatgpt)
//	  codex-auth-apikey.json     :37047-37061 of :37113-37117 (apiKey)
//	  codex-legacy-plus.jsonl    :58032 ({authStatus: next}) of :37098-37112
//	  codex-quota.json           :40729-40737 (window, label), :40807-40812 (meter), :40835 (pool)
//	  codex-quota-exceeded.jsonl :40897-40912 (QuotaExceededError, bindingMeter)
//
// unknown-fields.json, malformed-*.json are this client's own: fields no
// adapter sends, and shapes that are wrong.

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "account", name))
	if err != nil {
		t.Fatal(err)
	}
	return bytes.TrimSpace(b)
}

// params is a fixture frame's params (or result, or the error).
func params(t *testing.T, name string) json.RawMessage {
	t.Helper()
	b := fixture(t, name)
	if !strings.HasSuffix(name, ".jsonl") {
		return b
	}
	var m struct {
		Params json.RawMessage `json:"params"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m.Params
}

func f64(v float64) *float64 { return &v }

func asJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAccountFixturesParse(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		legacy     bool
	}{
		{"claude-auth-max.jsonl", `{"state":"authenticated","accounts":[{"label":"Claude Max","active":true,"email":"ada@example.com","organization":"Example Org","kind":"account","plan":"max"}]}`, false},
		{"claude-auth-token.json", `{"state":"authenticated","accounts":[{"label":"Claude subscription","description":"OAuth token","active":true,"kind":"account"}]}`, false},
		{"codex-auth-plus.json", `{"state":"authenticated","accounts":[{"label":"ChatGPT Plus","active":true,"email":"ada@example.com","organization":"Example Workspace"}]}`, false},
		{"codex-auth-apikey.json", `{"state":"authenticated","accounts":[{"label":"OpenAI API key","active":true}]}`, false},
		{"claude-legacy-max.jsonl", `{"state":"authenticated","accounts":[{"label":"Claude Max","active":true,"email":"ada@example.com","organization":"Example Org","kind":"account","plan":"max"}]}`, true},
		{"codex-legacy-plus.jsonl", `{"state":"authenticated","accounts":[{"label":"ChatGPT Plus","active":true,"email":"ada@example.com","kind":"account","plan":"plus"}]}`, true},
		// fields no adapter sends stay out — a token in an account, a field
		// beside the accounts; an account without a label is skipped
		{"unknown-fields.json", `{"state":"authenticated","accounts":[{"label":"Claude Max","active":true,"email":"ada@example.com","kind":"account","plan":"max"}]}`, false},
	} {
		parse := ParseAccountStatus
		if tc.legacy {
			parse = ParseLegacyAuthStatus
		}
		st, ok := parse(params(t, tc.name))
		if got := asJSON(t, st); !ok || got != tc.want {
			t.Errorf("%s: %v %s\nwant %s", tc.name, ok, got, tc.want)
		}
	}
	if p := (&AccountStatus{Accounts: []Account{{Label: "a"}, {Label: "b", Active: true}}}).Primary(); p == nil || p.Label != "b" {
		t.Errorf("the primary account is the active one: %+v", p)
	}

	for _, tc := range []struct{ name, want string }{
		{"claude-quota.jsonl", `{"pools":[{"poolId":"plan","label":"Plan usage","state":"available","meters":[{"meterId":"five_hour","label":"5-hour limit","usedPercent":23,"window":"PT5H","resetsAt":"2026-12-17T15:00:00Z","status":"ok"},{"meterId":"seven_day","label":"Weekly limit","usedPercent":41.5,"window":"P7D","resetsAt":"2026-12-21T09:00:00Z"}]},{"poolId":"extra_usage","label":"Extra usage","description":"Extra usage is not set up","state":"unavailable","meters":[]}]}`},
		{"claude-quota-empty.json", `{"pools":[]}`},
		{"codex-quota.json", `{"pools":[{"poolId":"codex","meters":[{"meterId":"primary","label":"5h limit","usedPercent":62,"window":"PT5H","resetsAt":"2026-12-17T15:00:00Z"},{"meterId":"secondary","label":"Weekly limit","usedPercent":100,"window":"P7D","resetsAt":"2026-12-21T09:00:00Z","status":"exceeded"}]}]}`},
		// a meter of the wrong shape is skipped, the rest stands; values that
		// aren't what the field holds (a window, a time, a status) are dropped
		{"malformed-meter.json", `{"pools":[{"poolId":"plan","meters":[{"meterId":"seven_day","usedPercent":12}]}]}`},
	} {
		q, ok := ParseQuotaStatus(params(t, tc.name))
		if got := asJSON(t, q); !ok || got != tc.want {
			t.Errorf("%s: %v %s\nwant %s", tc.name, ok, got, tc.want)
		}
	}
	if _, ok := ParseQuotaStatus(params(t, "malformed-quota.jsonl")); ok {
		t.Error("pools that aren't a list are no snapshot")
	}
	if _, ok := ParseAccountStatus(json.RawMessage(`{"accounts":[]}`)); ok {
		t.Error("a status without a state is no status")
	}

	for _, tc := range []struct {
		name string
		want QuotaExceeded
	}{
		{"claude-quota-exceeded.jsonl", QuotaExceeded{PoolID: "plan", MeterID: "five_hour", ResetsAt: "2026-12-17T15:00:00Z"}},
		{"codex-quota-exceeded.jsonl", QuotaExceeded{PoolID: "codex", MeterID: "secondary", ResetsAt: "2026-12-21T09:00:00Z"}},
	} {
		var m Message
		if err := json.Unmarshal(fixture(t, tc.name), &m); err != nil || m.Error == nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got, ok := QuotaExceededOf(m.Error); !ok || got != tc.want {
			t.Errorf("%s: %v %+v", tc.name, ok, got)
		}
	}
	if _, ok := QuotaExceededOf(&Error{Code: CodeInternal, Message: "rate limited"}); ok {
		t.Error("another error is not a used-up plan")
	}
}

// acctAgent is an agent that writes fixture frames as they are: it answers
// initialize (advertising auth.status and quota when caps), session/new,
// auth/status and quota/status with fixtures, and plays a prompt as the
// test says.
type acctAgent struct {
	t    *testing.T
	out  *stream
	inW  *io.PipeWriter
	conn *Conn
	caps bool
	auth string // the fixture auth/status answers with
	quot string // the fixture quota/status answers with
	turn func(id json.RawMessage)
}

func newAcctAgent(t *testing.T, caps bool) *acctAgent {
	a := &acctAgent{t: t, out: newStream(), caps: caps, auth: "codex-auth-plus.json", quot: "claude-quota-empty.json"}
	inR, inW := io.Pipe()
	a.inW = inW
	a.conn = NewConn(inR, a.out)
	a.conn.OnRequest = a.onRequest
	a.conn.OnNotify = func(*Message) {}
	go func() { _ = a.conn.Serve(); a.out.close() }()
	t.Cleanup(func() { inW.Close(); a.out.close() })
	return a
}

// raw writes one fixture line to the client as it is.
func (a *acctAgent) raw(name string) {
	_, _ = a.out.Write(append(fixture(a.t, name), '\n'))
}

func (a *acctAgent) onRequest(m *Message) (any, *Error) {
	switch m.Method {
	case MInitialize:
		res := map[string]any{"protocolVersion": 1, "agentCapabilities": map[string]any{"loadSession": true}}
		if a.caps {
			res["agentCapabilities"] = map[string]any{"auth": map[string]any{"logout": map[string]any{}, "status": map[string]any{}}, "quota": map[string]any{}}
		}
		return res, nil
	case MSessionNew:
		return SessionNewResult{SessionID: "s-1"}, nil
	case MAuthState:
		return json.RawMessage(fixture(a.t, a.auth)), nil
	case MQuota:
		return json.RawMessage(fixture(a.t, a.quot)), nil
	case MSessionPrompt:
		go a.turn(m.ID)
		return nil, nil
	}
	return nil, &Error{Code: CodeMethodNotFound, Message: m.Method}
}

// reports collects what the client's Account hook heard.
type reports struct {
	mu  sync.Mutex
	got []AccountReport
}

func (r *reports) add(_ Config, rep AccountReport) {
	r.mu.Lock()
	r.got = append(r.got, rep)
	r.mu.Unlock()
}

func (r *reports) wait(t *testing.T, n int) []AccountReport {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		r.mu.Lock()
		got := append([]AccountReport(nil), r.got...)
		r.mu.Unlock()
		if len(got) >= n {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d reports, want %d: %s", len(got), n, asJSON(t, got))
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func startAcct(t *testing.T, a *acctAgent, r *reports) *Client {
	t.Helper()
	c := NewWith(ClientOptions{Account: r.add})
	err := c.Start(context.Background(), Config{Provider: Provider{ID: "peer"}, Cwd: "/w", Perms: NewPermissions(), Version: "test",
		Spawn: func(context.Context, Config) (*Process, error) {
			return &Process{Stdin: nopCloser{a.inW}, Stdout: a.out.follow(0), Kill: func() {}}, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// drain is every event the client emitted until the turn ended n times.
func drain(t *testing.T, c *Client, turns int) []Event {
	t.Helper()
	var out []Event
	timeout := time.After(5 * time.Second)
	for turns > 0 {
		select {
		case e := <-c.Events():
			out = append(out, e)
			if e.Type == EvTurnEnd {
				turns--
			}
		case <-timeout:
			t.Fatalf("no turn.end: %d events", len(out))
		}
	}
	return out
}

// An agent that advertises auth/status and quota is asked for both once
// its session opens; what it pushes mid-turn (the ACP status and the older
// one, a quota update, a malformed update) and the turn its plan refused
// reach the Account hook — and none of it is an event of the session: the
// email, the organisation, the meters and the reset time are nowhere in
// what the client emits, a malformed update breaks nothing, and the
// refused turn says the one sentence everyone may read.
func TestAccountReportsNeverEvents(t *testing.T) {
	a := newAcctAgent(t, true)
	var r reports
	turns := 0
	a.turn = func(id json.RawMessage) {
		turns++
		if turns == 1 {
			a.raw("claude-legacy-max.jsonl") // the older status: an agent with auth/status is not believed on it
			a.raw("claude-auth-max.jsonl")
			a.raw("claude-quota.jsonl")
			a.raw("malformed-quota.jsonl")
			_, _ = a.out.Write([]byte(`{"jsonrpc":"2.0","method":"auth/status_update","params":"broken"}` + "\n"))
			line := bytes.Replace(fixture(t, "claude-quota-exceeded.jsonl"), []byte(`"id":3`), []byte(`"id":`+string(id)), 1)
			_, _ = a.out.Write(append(line, '\n'))
			return
		}
		_ = a.conn.Reply(id, PromptResult{StopReason: "end_turn"}, nil)
	}
	c := startAcct(t, a, &r)
	got := r.wait(t, 2) // the asks after session/new: codex's account, claude's empty snapshot
	if got[0].Status == nil || got[0].Status.Primary().Email != "ada@example.com" || got[1].Quota == nil || len(got[1].Quota.Pools) != 0 {
		t.Fatalf("the asks: %s", asJSON(t, got))
	}
	if err := c.Prompt(context.Background(), Prompt{Text: "go"}); err != nil {
		t.Fatal(err)
	}
	evs := drain(t, c, 1)
	got = r.wait(t, 5)
	if len(got) != 5 || got[2].Status == nil || got[2].Legacy || got[2].Status.Primary().Label != "Claude Max" ||
		got[3].Quota == nil || len(got[3].Quota.Pools) != 2 || got[4].Exceeded == nil || got[4].Exceeded.ResetsAt != "2026-12-17T15:00:00Z" {
		t.Fatalf("the turn's reports: %s", asJSON(t, got))
	}
	var all bytes.Buffer
	var end map[string]any
	for _, e := range evs {
		all.WriteString(e.Type + " " + string(e.Data) + "\n")
		if e.Type == EvTurnEnd {
			_ = json.Unmarshal(e.Data, &end)
		}
	}
	for _, private := range []string{"ada@example.com", "Example Org", "Claude Max", "five_hour", "5-hour", "2026-12-17", "1797519600", "usage limit reached|"} {
		if strings.Contains(all.String(), private) {
			t.Errorf("the session's events carry %q:\n%s", private, all.String())
		}
	}
	if end["errorKind"] != "quota_exceeded" || end["error"] != QuotaExceededText {
		t.Fatalf("the refused turn's end: %v", end)
	}
	// the malformed updates broke nothing: the next turn runs
	if err := c.Prompt(context.Background(), Prompt{Text: "again"}); err != nil {
		t.Fatal(err)
	}
	if evs := drain(t, c, 1); !strings.Contains(string(evs[len(evs)-1].Data), `"end_turn"`) {
		t.Fatalf("the next turn: %s", evs[len(evs)-1].Data)
	}
}

// An agent without auth/status: nothing is asked of it, and the older
// _auth/status_update is its account; one that says nothing at all gives
// no report and no event beyond a session's own.
func TestAccountLegacyAndSilent(t *testing.T) {
	a := newAcctAgent(t, false)
	var r reports
	a.turn = func(id json.RawMessage) {
		a.raw("codex-legacy-plus.jsonl")
		_ = a.conn.Reply(id, PromptResult{StopReason: "end_turn"}, nil)
	}
	c := startAcct(t, a, &r)
	if err := c.Prompt(context.Background(), Prompt{Text: "go"}); err != nil {
		t.Fatal(err)
	}
	drain(t, c, 1)
	got := r.wait(t, 1)
	if len(got) != 1 || !got[0].Legacy || got[0].Status.Primary().Plan != "plus" || got[0].Status.Primary().Email != "ada@example.com" {
		t.Fatalf("the older status: %s", asJSON(t, got))
	}

	silent := newAcctAgent(t, false)
	var none reports
	silent.turn = func(id json.RawMessage) { _ = silent.conn.Reply(id, PromptResult{StopReason: "end_turn"}, nil) }
	c2 := startAcct(t, silent, &none)
	if err := c2.Prompt(context.Background(), Prompt{Text: "go"}); err != nil {
		t.Fatal(err)
	}
	drain(t, c2, 1)
	if len(none.got) != 0 {
		t.Fatalf("an agent that said nothing: %s", asJSON(t, none.got))
	}
}

// covers the flake of 2026-12-21: an ask's answer is reported in the
// stream's order with what the agent pushes. The answers to the open's
// auth/status and quota/status are read before a push the agent sends
// just after each; the ask's goroutine is held, once its call returned,
// until that push is reported — and the answer still comes first, the
// push's the last word. Before, the goroutine reported the answer itself,
// after the push: the older reading replaced the newer one.
func TestAccountAnswersInTheStreamsOrder(t *testing.T) {
	a := newAcctAgent(t, true)
	var r reports
	pushes := map[string][]byte{MAuthState: fixture(t, "claude-auth-max.jsonl"), MQuota: fixture(t, "claude-quota.jsonl")}
	pushed := map[string]func(AccountReport) bool{
		MAuthState: func(rep AccountReport) bool {
			return rep.Status != nil && rep.Status.Primary() != nil && rep.Status.Primary().Label == "Claude Max"
		},
		MQuota: func(rep AccountReport) bool { return rep.Quota != nil && len(rep.Quota.Pools) > 0 },
	}
	hold := func(method string) {
		_, _ = a.out.Write(append(pushes[method], '\n')) // the agent's push, just after its answer
		if !r.has(pushed[method]) {
			t.Errorf("the push after the %s answer was never reported", method)
		}
	}
	testAsked.Store(&hold)
	t.Cleanup(func() { testAsked.Store(nil) })
	startAcct(t, a, &r)
	got := r.wait(t, 4)
	if want := "auth ChatGPT Plus, auth Claude Max, quota 0 pools, quota 2 pools"; inOrder(got) != want {
		t.Fatalf("the reports out of the stream's order (each answer, then the push after it): %s, want %s", inOrder(got), want)
	}
}

// has waits until a report satisfies ok (false: none in 5 s); from any
// goroutine.
func (r *reports) has(ok func(AccountReport) bool) bool {
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		r.mu.Lock()
		for _, rep := range r.got {
			if ok(rep) {
				r.mu.Unlock()
				return true
			}
		}
		r.mu.Unlock()
		time.Sleep(2 * time.Millisecond)
	}
	return false
}

// inOrder is reports in words: each status's account label, each quota's
// pool count.
func inOrder(got []AccountReport) string {
	var out []string
	for _, rep := range got {
		switch {
		case rep.Status != nil && rep.Status.Primary() != nil:
			out = append(out, "auth "+rep.Status.Primary().Label)
		case rep.Quota != nil:
			out = append(out, fmt.Sprintf("quota %d pools", len(rep.Quota.Pools)))
		default:
			out = append(out, "other")
		}
	}
	return strings.Join(out, ", ")
}
