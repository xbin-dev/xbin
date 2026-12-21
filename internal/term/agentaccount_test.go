package term

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/signins"
)

// accountRig is signinRig with the fake saying its account and plan usage
// (acptest --account), and OnAccount recorded.
type accountRig struct {
	*agentRig
	f    *fakeSignins
	mu   sync.Mutex
	told []string // person + " " + key, each change
	// waiting, in a test that holds the session's pump: called as
	// refusedTurn starts to wait for the turn's end
	waiting func()
}

func newAccountRig(t *testing.T) *accountRig {
	t.Helper()
	r, f, _ := signinRig(t, "--require-login --account")
	a := &accountRig{agentRig: r, f: f}
	r.m.OnAccount = func(person string, snap AccountSnapshot) {
		a.mu.Lock()
		a.told = append(a.told, person+" "+snap.Key)
		a.mu.Unlock()
	}
	return a
}

// refusedTurn prompts bob's session id "quota-out", a turn his plan's limit
// refuses, and answers his snapshot that says so once the turn's end is
// in the session's events. The snapshot comes first: the ACP client
// reports the refusal on its read loop as it reads the turn's error, then
// queues the turn.end, which the session's pump logs on its own goroutine
// (sdk/acp prompt.go endTurn) — a read of the events on the snapshot's
// word alone can come before the end.
func (a *accountRig) refusedTurn(t *testing.T, id string) AccountSnapshot {
	t.Helper()
	if _, err := a.m.AgentPrompt(context.Background(), id, "quota-out"); err != nil {
		t.Fatal(err)
	}
	ex := a.waitAccount(t, "bob", "home:fake", func(s AccountSnapshot) bool { return s.Exceeded != nil })
	if a.waiting != nil {
		a.waiting()
	}
	a.until(t, func(e SessionEvent) bool { return e.ID == id && e.Type == agent.EvTurnEnd })
	return ex
}

// waitAccount waits until person's snapshot key satisfies ok.
func (a *accountRig) waitAccount(t *testing.T, person, key string, ok func(AccountSnapshot) bool) AccountSnapshot {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		for _, s := range a.m.AccountsOf(person) {
			if s.Key == key && ok(s) {
				return s
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s's %s never came: %+v", person, key, a.m.AccountsOf(person))
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func five(s AccountSnapshot) float64 {
	if s.Quota == nil {
		return -1
	}
	for _, p := range s.Quota.Pools {
		for _, m := range p.Meters {
			if m.MeterID == "five_hour" && m.UsedPercent != nil {
				return *m.UsedPercent
			}
		}
	}
	return -1
}

// Each person's snapshot is kept per sign-in source — alice's saved
// setup-token, bob's own login in his home — and nobody else's is in it;
// AccountOf answers a session's only to its own person; and nothing of
// either account or its usage is in a session's events or its history.
func TestAccountSnapshotPerPersonAndSource(t *testing.T) {
	a := newAccountRig(t)
	a.f.put("alice", "fake", "Personal", "CLAUDE_CODE_OAUTH_TOKEN", signins.KindSetupToken, fakeSavedToken)
	signIn(t, a.root, "bob")
	if err := os.WriteFile(filepath.Join(HomeDir(a.root, "bob"), ".fakeacp", "account.json"),
		[]byte(`{"label":"Claude Max","email":"bob@example.test","organization":"Bob's Org","plan":"max"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	alice, bob := termAdmin("alice"), termAdmin("bob")
	sa := a.openLLM(t, alice, AgentOpen{})
	sb := a.openLLM(t, bob, AgentOpen{})

	// a setup-token: "Claude subscription", no email, no usage before a turn
	got := a.waitAccount(t, "alice", "saved:si_Personal", func(s AccountSnapshot) bool { return s.Account != nil && s.Quota != nil })
	if got.Account.Label != "Claude subscription" || got.Account.Email != "" || len(got.Quota.Pools) != 0 || got.Source != AccountSaved || got.Signin != "si_Personal" {
		t.Fatalf("alice's saved sign-in: %+v %+v", got, got.Account)
	}
	gb := a.waitAccount(t, "bob", "home:fake", func(s AccountSnapshot) bool { return s.Account != nil })
	if gb.Account.Email != "bob@example.test" || gb.Account.Organization != "Bob's Org" || gb.Source != AccountHome {
		t.Fatalf("bob's home login: %+v", gb.Account)
	}
	for _, s := range a.m.AccountsOf("alice") {
		if s.Account != nil && s.Account.Email == "bob@example.test" {
			t.Fatalf("bob's account is in alice's: %+v", s)
		}
	}
	if key, _ := a.m.AccountOf("alice", sb.ID); key != "" {
		t.Fatalf("alice is answered bob's session: %q", key)
	}
	if key, _ := a.m.AccountOf("bob", sa.ID); key != "" {
		t.Fatalf("bob is answered alice's session: %q", key)
	}

	// usage mid-turn, then a used-up plan
	if _, err := a.m.AgentPrompt(context.Background(), sb.ID, "quota 91"); err != nil {
		t.Fatal(err)
	}
	a.turnSaid(t, sb.ID, "quota: ")
	a.waitAccount(t, "bob", "home:fake", func(s AccountSnapshot) bool { return five(s) == 91 })
	ex := a.refusedTurn(t, sb.ID)
	if key, snap := a.m.AccountOf("bob", sb.ID); key != "home:fake" || snap == nil || snap.Exceeded == nil || snap.Exceeded.ResetsAt != ex.Exceeded.ResetsAt {
		t.Fatalf("bob's session's own snapshot: %q %+v", key, snap)
	}
	a.mu.Lock()
	told := strings.Join(a.told, "\n")
	a.mu.Unlock()
	if !strings.Contains(told, "alice saved:si_Personal") || !strings.Contains(told, "bob home:fake") {
		t.Fatalf("OnAccount: %s", told)
	}

	// the recorded stream: nothing of the account or its usage, live or kept
	private := []string{"bob@example.test", "Bob's Org", "Claude Max", "Claude subscription", "five_hour", "5-hour", ex.Exceeded.ResetsAt[:13]}
	for _, id := range []string{sa.ID, sb.ID} {
		ev := string(seen(t, a.m, id))
		for _, p := range private {
			if strings.Contains(ev, p) {
				t.Errorf("session %s's events carry %q", id, p)
			}
		}
		if id == sb.ID && !strings.Contains(ev, `"errorKind":"quota_exceeded"`) {
			t.Errorf("the refused turn's end doesn't say so: %s", ev)
		}
	}
	a.endSession(t, sb.ID)
	a.m.FlushAgents()
	_, evs, err := a.m.ReadHistory(HistoryScope{Home: "bob"}, sb.ID)
	if err != nil || len(evs) == 0 {
		t.Fatalf("bob's history: %d %v", len(evs), err)
	}
	for _, e := range evs {
		for _, p := range private {
			if strings.Contains(string(e.Data), p) {
				t.Errorf("the history keeps %q: %s %s", p, e.Type, e.Data)
			}
		}
	}
	if log, _ := a.m.AgentLog(sa.ID); strings.Contains(log, "Claude subscription") || strings.Contains(log, "auth/status") {
		t.Errorf("the text log names the account: %q", log)
	}
}

// covers the flake of 2026-12-21 (a whole-machine check): a turn the plan's
// limit refuses is in its person's snapshot before its end is in the
// session's events. The ACP client reports the refusal as it reads the
// turn's error, on its read loop, and only then queues the turn.end; the
// session's pump logs it later, on its own goroutine (sdk/acp prompt.go
// endTurn, agent.go agentPump). Here the pump holds that end until the
// test waits for it: the events read on the snapshot's word alone hold no
// end, every time.
func TestAccountRefusedTurnReadAfterItsEnd(t *testing.T) {
	a := newAccountRig(t)
	signIn(t, a.root, "bob")
	sb := a.openLLM(t, termAdmin("bob"), AgentOpen{})
	// the open's quota/status answered first (before a turn the only usage
	// said): applied after the refusal it would clear it — a race of its
	// own (sdk/acp askAccount applies off the read loop), not this one's
	a.waitAccount(t, "bob", "home:fake", func(s AccountSnapshot) bool { return s.Quota != nil })
	held, release := make(chan struct{}), make(chan struct{})
	var heldOnce, releaseOnce sync.Once
	free := func() { releaseOnce.Do(func() { close(release) }) }
	hold := func(e agent.Event) {
		if e.Type == agent.EvTurnEnd && strings.Contains(string(e.Data), `"errorKind":"quota_exceeded"`) {
			heldOnce.Do(func() { close(held) })
			<-release
		}
	}
	testDetachedEvent.Store(&hold)
	t.Cleanup(func() { testDetachedEvent.Store(nil); free() }) // before the rig's: its sessions end through the pump
	a.waiting = func() {
		select {
		case <-held:
		case <-time.After(10 * time.Second):
			t.Fatal("the refused turn's end never reached the pump")
		}
		if strings.Contains(string(seen(t, a.m, sb.ID)), `"errorKind"`) {
			t.Fatal("the turn's end is in the events while the pump holds it")
		}
		free() // the snapshot says used up and the end is not logged yet: now the pump goes on
	}
	a.refusedTurn(t, sb.ID)
	if ev := string(seen(t, a.m, sb.ID)); !strings.Contains(ev, `"errorKind":"quota_exceeded"`) {
		t.Fatalf("the refused turn's end doesn't say so: %s", ev)
	}
}

// The workspace's LLM connector has no plan: nothing is kept for a
// session it serves, nor before the session's sign-in is settled.
func TestAccountKeyNeverTheConnector(t *testing.T) {
	for _, src := range []string{SigninConnector, ""} {
		s := &Session{kind: KindAgent, homeKey: "dana", agent: &agentState{provider: agent.Provider{ID: "claude"},
			signin: &sessionSignin{view: SessionSignin{Source: src}}}}
		if _, _, ok := s.accountKey(); ok {
			t.Errorf("source %q is kept", src)
		}
	}
	s := &Session{kind: KindAgent, homeKey: "dana", agent: &agentState{provider: agent.Provider{ID: "claude"},
		signin: &sessionSignin{view: SessionSignin{Source: SigninSaved}, id: "si_1", user: "dana"}}}
	if who, at, ok := s.accountKey(); !ok || who != "dana" || at.Key != "saved:si_1" {
		t.Errorf("a saved sign-in's key: %v %q %+v", ok, who, at)
	}
}

// An old adapter that says none of it leaves nothing.
func TestAccountNoneFromSilentAgent(t *testing.T) {
	r, _, _ := signinRig(t, "--require-login") // no --account: an adapter that says none of it
	signIn(t, r.root, "carol")
	told := 0
	r.m.OnAccount = func(string, AccountSnapshot) { told++ }
	s := r.openLLM(t, termAdmin("carol"), AgentOpen{})
	if _, err := r.m.AgentPrompt(context.Background(), s.ID, "hello"); err != nil {
		t.Fatal(err)
	}
	r.turnSaid(t, s.ID, "echo: ")
	if got := r.m.AccountsOf("carol"); len(got) != 0 || told != 0 {
		t.Fatalf("an agent that said nothing: %+v (%d)", got, told)
	}
	if key, snap := r.m.AccountOf("carol", s.ID); key != "home:fake" || snap != nil {
		t.Fatalf("its session's snapshot: %q %+v", key, snap)
	}
}
