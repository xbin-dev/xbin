package acptest

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// acctRun is the fake (--account…) driven through acp.Client with its
// Account hook.
type acctRun struct {
	c    *acp.Client
	mu   sync.Mutex
	reps []acp.AccountReport
	evs  []acp.Event
}

func startAcctFake(t *testing.T, flags []string, env map[string]string) *acctRun {
	t.Helper()
	o := ParseArgs(flags)
	o.Getenv = func(k string) string { return env[k] }
	o.wait = quick
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	go func() { _ = Serve(inR, outW, o); _ = outW.Close() }()
	r := &acctRun{}
	r.c = acp.NewWith(acp.ClientOptions{Account: func(_ acp.Config, rep acp.AccountReport) {
		r.mu.Lock()
		r.reps = append(r.reps, rep)
		r.mu.Unlock()
	}})
	go func() {
		for ev := range r.c.Events() {
			r.mu.Lock()
			r.evs = append(r.evs, ev)
			r.mu.Unlock()
		}
	}()
	t.Cleanup(func() { _ = inW.Close(); _ = inR.Close() })
	if err := r.c.Start(context.Background(), acp.Config{Provider: acp.Fake([]string{"fakeacp"}), Cwd: "/w", Perms: acp.NewPermissions(), Version: "test",
		Spawn: func(context.Context, acp.Config) (*acp.Process, error) {
			return &acp.Process{Stdin: inW, Stdout: outR, Wait: func() error { return nil }, Kill: func() { _ = inW.Close() }}, nil
		}}); err != nil {
		t.Fatal(err)
	}
	return r
}

// until waits for a report pred accepts and returns it.
func (r *acctRun) until(t *testing.T, what string, pred func(acp.AccountReport) bool) acp.AccountReport {
	t.Helper()
	deadline := time.Now().Add(wait)
	for {
		r.mu.Lock()
		for _, rep := range r.reps {
			if pred(rep) {
				r.mu.Unlock()
				return rep
			}
		}
		r.mu.Unlock()
		if time.Now().After(deadline) {
			b, _ := json.Marshal(r.reps)
			t.Fatalf("no report %s: %s", what, b)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func (r *acctRun) turn(t *testing.T, text string) map[string]any {
	t.Helper()
	r.mu.Lock()
	from := len(r.evs)
	r.mu.Unlock()
	if err := r.c.Prompt(context.Background(), acp.Prompt{Text: text}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(wait)
	for {
		r.mu.Lock()
		for _, e := range r.evs[from:] {
			if e.Type == acp.EvTurnEnd {
				r.mu.Unlock()
				var d map[string]any
				_ = json.Unmarshal(e.Data, &d)
				return d
			}
		}
		r.mu.Unlock()
		if time.Now().After(deadline) {
			t.Fatalf("no turn.end for %q", text)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func meter(q *acp.QuotaStatus, id string) *acp.QuotaMeter {
	for _, p := range q.Pools {
		for i := range p.Meters {
			if p.Meters[i].MeterID == id {
				return &p.Meters[i]
			}
		}
	}
	return nil
}

// --account: a home login is the subscription account.json names; a turn
// pushes the usage it moved; `quota N` updates it mid-turn; quota-bad
// breaks nothing; quota-out fails the turn with -32003, its reset kept out
// of the session's events.
func TestFakeAccountHome(t *testing.T) {
	home := t.TempDir()
	_ = os.MkdirAll(filepath.Join(home, ".fakeacp"), 0o755)
	_ = os.WriteFile(filepath.Join(home, ".fakeacp", "account.json"), []byte(`{"label":"Claude Pro","email":"bo@example.test","organization":"Bo's","plan":"pro"}`), 0o644)
	r := startAcctFake(t, []string{"--account"}, map[string]string{"HOME": home})
	st := r.until(t, "of the account", func(rep acp.AccountReport) bool { return rep.Status != nil })
	if a := st.Status.Primary(); a == nil || a.Label != "Claude Pro" || a.Email != "bo@example.test" || a.Plan != "pro" || st.Legacy {
		t.Fatalf("the account: %+v", st)
	}
	r.until(t, "of no usage yet", func(rep acp.AccountReport) bool { return rep.Quota != nil && len(rep.Quota.Pools) == 0 })
	r.turn(t, "hello")
	r.until(t, "of the usage a turn moved", func(rep acp.AccountReport) bool {
		return rep.Quota != nil && meter(rep.Quota, "five_hour") != nil && *meter(rep.Quota, "five_hour").UsedPercent == 23
	})
	r.turn(t, "quota 87")
	r.until(t, "of the mid-turn update", func(rep acp.AccountReport) bool {
		m := rep.Quota != nil && meter(rep.Quota, "five_hour") != nil
		return m && *meter(rep.Quota, "five_hour").UsedPercent == 87 && meter(rep.Quota, "five_hour").Status == "warning"
	})
	if end := r.turn(t, "quota-bad"); end["stopReason"] != "end_turn" {
		t.Fatalf("a malformed update broke the turn: %v", end)
	}
	end := r.turn(t, "quota-out")
	if end["errorKind"] != "quota_exceeded" || end["error"] != acp.QuotaExceededText {
		t.Fatalf("the refused turn: %v", end)
	}
	ex := r.until(t, "of the used-up plan", func(rep acp.AccountReport) bool { return rep.Exceeded != nil })
	if ex.Exceeded.PoolID != "plan" || ex.Exceeded.MeterID != "five_hour" || ex.Exceeded.ResetsAt == "" {
		t.Fatalf("the exceeded report: %+v", ex.Exceeded)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range r.evs {
		if s := string(e.Data); strings.Contains(s, "bo@example.test") || strings.Contains(s, "Claude Pro") || strings.Contains(s, ex.Exceeded.ResetsAt[:13]) {
			t.Errorf("an event carries the account or its usage: %s %s", e.Type, s)
		}
	}
}

// A setup-token is "Claude subscription", no email and no usage before a
// turn; codex's shapes name ChatGPT; a key has no plan usage.
func TestFakeAccountKinds(t *testing.T) {
	tok := startAcctFake(t, []string{"--account", "--require-login"}, map[string]string{"HOME": t.TempDir(), "CLAUDE_CODE_OAUTH_TOKEN": "sk-ant-oat01-x"})
	st := tok.until(t, "of the token", func(rep acp.AccountReport) bool { return rep.Status != nil })
	if a := st.Status.Primary(); a.Label != "Claude subscription" || a.Description != "OAuth token" || a.Email != "" {
		t.Fatalf("a setup-token's account: %+v", a)
	}
	tok.until(t, "of no usage before a turn", func(rep acp.AccountReport) bool { return rep.Quota != nil && len(rep.Quota.Pools) == 0 })

	cx := startAcctFake(t, []string{"--account=codex"}, map[string]string{"HOME": t.TempDir()})
	st = cx.until(t, "of ChatGPT", func(rep acp.AccountReport) bool { return rep.Status != nil })
	if a := st.Status.Primary(); a.Label != "ChatGPT Plus" || a.Email != "you@example.test" {
		t.Fatalf("codex's account: %+v", a)
	}
	q := cx.until(t, "of codex's windows", func(rep acp.AccountReport) bool { return rep.Quota != nil && len(rep.Quota.Pools) > 0 })
	if m := meter(q.Quota, "primary"); m == nil || m.Label != "5h limit" || m.Window != "PT5H" {
		t.Fatalf("codex's 5-hour window: %+v", q.Quota)
	}

	// Codex signed in with ChatGPT (its device code's auth.json): the subscription, as codex-acp says — not a key
	chome := t.TempDir()
	_ = os.MkdirAll(filepath.Join(chome, ".codex"), 0o700)
	_ = os.WriteFile(filepath.Join(chome, ".codex", "auth.json"), []byte(`{"auth_mode":"chatgpt","OPENAI_API_KEY":null}`), 0o600)
	cg := startAcctFake(t, []string{"--account=codex", "--require-login", "--codex-auth"}, map[string]string{"HOME": chome})
	if st := cg.until(t, "of a ChatGPT login", func(rep acp.AccountReport) bool { return rep.Status != nil }); st.Status.Primary().Label != "ChatGPT Plus" {
		t.Fatalf("a ChatGPT login's account: %+v", st.Status.Primary())
	}

	// no flag: a home holding account.json turns it on (a harness's way, per person)
	home := t.TempDir()
	_ = os.MkdirAll(filepath.Join(home, ".fakeacp"), 0o755)
	_ = os.WriteFile(filepath.Join(home, ".fakeacp", "account.json"), []byte(`{"shapes":"codex","label":"ChatGPT Pro"}`), 0o644)
	byHome := startAcctFake(t, nil, map[string]string{"HOME": home})
	if st := byHome.until(t, "from the home's file", func(rep acp.AccountReport) bool { return rep.Status != nil }); st.Status.Primary().Label != "ChatGPT Pro" {
		t.Fatalf("the home's account: %+v", st.Status)
	}
	plain := startAcctFake(t, nil, map[string]string{"HOME": t.TempDir()})
	plain.turn(t, "hello")
	if plain.reps != nil {
		t.Fatalf("a fake without the flag or the file says an account: %+v", plain.reps)
	}

	key := startAcctFake(t, []string{"--account", "--require-login"}, map[string]string{"HOME": t.TempDir(), "ANTHROPIC_API_KEY": "sk-ant-api03-x"})
	st = key.until(t, "of the key", func(rep acp.AccountReport) bool { return rep.Status != nil })
	if a := st.Status.Primary(); a.Label != "Anthropic API key" || a.Kind != "api_key" {
		t.Fatalf("a key's account: %+v", a)
	}
	key.turn(t, "hello")
	key.mu.Lock()
	defer key.mu.Unlock()
	for _, rep := range key.reps {
		if rep.Quota != nil && len(rep.Quota.Pools) > 0 {
			t.Fatalf("a key has no plan usage: %+v", rep.Quota)
		}
	}
}
