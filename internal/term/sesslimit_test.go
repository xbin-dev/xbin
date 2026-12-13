package term

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/sesslimits"
)

// fakeLimits stands in for the broker (term.SessionLimits): the settings,
// the accounts' creation times and which org owns which tile — all of
// which a test may change between opens.
type fakeLimits struct {
	mu       sync.Mutex
	f        *sesslimits.File
	accounts map[string]int64
	owner    map[string]string // tile → org
}

func newFakeLimits() *fakeLimits {
	return &fakeLimits{f: &sesslimits.File{Schema: sesslimits.Schema},
		accounts: map[string]int64{"alice": 1, "bob": 2}, owner: map[string]string{}}
}

func (l *fakeLimits) SessionCaps(userID, tile string) sesslimits.Caps {
	l.mu.Lock()
	defer l.mu.Unlock()
	a := sesslimits.Account{}
	if c, ok := l.accounts[userID]; ok {
		a = sesslimits.Account{ID: userID, Created: c}
	}
	o := sesslimits.OrgRef{}
	if id := l.owner[tile]; id != "" {
		o = sesslimits.OrgRef{ID: id, Name: strings.ToUpper(id[:1]) + id[1:], Created: 7}
	}
	return l.f.Caps(a, o)
}

func (l *fakeLimits) TileOrg(tile string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.owner[tile]
}

func (l *fakeLimits) change(fn func(f *sesslimits.File)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	fn(l.f)
}

func own(n int, created int64) *sesslimits.Person {
	return &sesslimits.Person{Value: n, Created: created}
}

// admitAs is admitSession for a new session of user (homeKey user, or
// "owner" for the root token's "") on tile.
func admitAs(m *Manager, user, tile string) error {
	return m.admitSession(&openOpts{homeKey: HomeKeyOf(user), userID: user, tile: tile}, tile)
}

func wantCap(t *testing.T, what string, err error, cap string) {
	t.Helper()
	var r *sesslimits.Refusal
	switch {
	case cap == "" && err != nil:
		t.Fatalf("%s: refused: %v", what, err)
	case cap == "":
	case err == nil:
		t.Fatalf("%s: not refused (want the %s limit)", what, cap)
	case !errors.Is(err, errLimit) || !errors.As(err, &r) || r.Cap != cap:
		t.Fatalf("%s: %v — want the %s limit, as errLimit", what, err, cap)
	}
}

// covers D320 at open: every cap that applies holds — a person's own
// limit, the workspace's for each person, an org's on its tiles (counted
// on the org that owns each session's tile NOW), the workspace's total; a
// limit lowered below what is open ends nothing and refuses the next; the
// root token is a person like any other; a session on a tile no org owns
// counts for the workspace only.
func TestSessionLimitsAtOpen(t *testing.T) {
	m := NewManager(t.TempDir(), nil)
	lim := newFakeLimits()
	m.SessionLimits = lim
	lim.owner["apps/sales"], lim.owner["apps/sales-2"], lim.owner["apps/moving"] = "sales", "sales", "ops"
	t0 := time.Unix(1000, 0)
	n := 0
	open := func(user, tile string) *Session {
		n++
		return stub(m, fmt.Sprintf("s%d", n), HomeKeyOf(user), tile, t0.Add(time.Duration(n)*time.Second))
	}

	// her own limit in the workspace
	lim.change(func(f *sesslimits.File) { f.Workspace.People = map[string]*sesslimits.Person{"alice": own(2, 1)} })
	open("alice", "apps/x")
	wantCap(t, "alice, 1 of 2", admitAs(m, "alice", "apps/x"), "")
	open("alice", "apps/x")
	wantCap(t, "alice, 2 of 2", admitAs(m, "alice", "apps/x"), sesslimits.CapPerson)
	wantCap(t, "bob beside her", admitAs(m, "bob", "apps/x"), "")
	// a rule set for another account of her id holds for her no more
	lim.change(func(f *sesslimits.File) { f.Workspace.People["alice"].Created = 99 })
	wantCap(t, "alice under the default again", admitAs(m, "alice", "apps/x"), "")
	// lowering the workspace's default below what she has: refused, nothing ends
	lim.change(func(f *sesslimits.File) { f.Workspace.PerPerson = &sesslimits.Setting{Value: 1} })
	wantCap(t, "alice past a lowered default", admitAs(m, "alice", "apps/x"), sesslimits.CapPerson)
	if got := len(m.OpenSessions()); got != 2 {
		t.Fatalf("a lowered limit changed what is open: %d sessions", got)
	}
	lim.change(func(f *sesslimits.File) { f.Workspace.PerPerson, f.Workspace.People = nil, nil })

	// an org's limit for each person on its tiles: only there, on every one of its tiles
	lim.change(func(f *sesslimits.File) {
		f.Orgs = map[string]*sesslimits.Org{"sales": {Created: 7, PerPerson: &sesslimits.Setting{Value: 1}}}
	})
	wantCap(t, "bob, nothing on sales's tiles", admitAs(m, "bob", "apps/sales"), "")
	open("bob", "apps/sales")
	wantCap(t, "bob at sales's limit", admitAs(m, "bob", "apps/sales"), sesslimits.CapOrg)
	wantCap(t, "bob on another of sales's tiles", admitAs(m, "bob", "apps/sales-2"), sesslimits.CapOrg)
	wantCap(t, "bob on a tile no org owns", admitAs(m, "bob", "apps/x"), "")
	wantCap(t, "alice on sales's tiles (her 2 elsewhere don't count there)", admitAs(m, "alice", "apps/sales"), "")
	// his own limit there replaces the org's for him — and only narrows: the workspace's still holds
	lim.change(func(f *sesslimits.File) { f.Orgs["sales"].People = map[string]*sesslimits.Person{"bob": own(3, 2)} })
	wantCap(t, "bob under his own limit on sales's tiles", admitAs(m, "bob", "apps/sales"), "")
	lim.change(func(f *sesslimits.File) { f.Workspace.People = map[string]*sesslimits.Person{"bob": own(1, 2)} })
	wantCap(t, "bob at his workspace limit, under the org's", admitAs(m, "bob", "apps/sales"), sesslimits.CapPerson)
	lim.change(func(f *sesslimits.File) { f.Workspace.People = nil; f.Orgs["sales"].People = nil })

	// a tile moving to another org: its open session counts where it is now
	open("bob", "apps/moving")
	lim.change(func(f *sesslimits.File) { f.Orgs["sales"].PerPerson.Value = 2 })
	wantCap(t, "bob, 1 of 2 on sales's tiles", admitAs(m, "bob", "apps/sales"), "")
	lim.mu.Lock()
	lim.owner["apps/moving"] = "sales"
	lim.mu.Unlock()
	wantCap(t, "bob after apps/moving went to sales", admitAs(m, "bob", "apps/sales"), sesslimits.CapOrg)
	if got := len(m.OpenSessions()); got != 4 {
		t.Fatalf("the move ended a session: %d open", got)
	}

	// the root token: a person like any other (the default for each person), no rule names it
	lim.change(func(f *sesslimits.File) { f.Workspace.PerPerson = &sesslimits.Setting{Value: 1} })
	wantCap(t, "the root token, none open", admitAs(m, "", "apps/x"), "")
	open("", "apps/x")
	wantCap(t, "the root token at the default", admitAs(m, "", "apps/x"), sesslimits.CapPerson)
	lim.change(func(f *sesslimits.File) { f.Workspace.PerPerson = nil })

	// a session on no org's tile (the workspace's root files) counts for the workspace alone
	open("alice", "")
	lim.change(func(f *sesslimits.File) { f.Orgs["sales"].PerPerson.Value = 1 })
	wantCap(t, "alice, 3 open but none on sales's tiles", admitAs(m, "alice", "apps/sales"), "")

	// the workspace's total: everyone's sessions together (6 open now)
	lim.change(func(f *sesslimits.File) { f.Workspace.Total = &sesslimits.Setting{Value: 6} })
	err := admitAs(m, "bob", "apps/x")
	wantCap(t, "at the total", err, sesslimits.CapTotal)
	if !strings.Contains(err.Error(), "this workspace has 6 terminals and agent sessions open") {
		t.Fatalf("the total's words: %v", err)
	}
	lim.change(func(f *sesslimits.File) { f.Workspace.Total = nil })
	wantCap(t, "the default total again", admitAs(m, "bob", "apps/x"), "")
}

// With no limits wired the built-in ones hold, as before D320: 32 per
// person, 64 together.
func TestSessionLimitsBuiltIn(t *testing.T) {
	m := NewManager(t.TempDir(), nil)
	t0 := time.Unix(1000, 0)
	for i := range 32 {
		stub(m, fmt.Sprintf("a%d", i), "alice", "apps/x", t0)
	}
	err := admitAs(m, "alice", "apps/x")
	wantCap(t, "alice's 33rd", err, sesslimits.CapPerson)
	if !strings.Contains(err.Error(), "you have 32 terminals and agent sessions open, the limit for each person in this workspace (xbin's default)") {
		t.Fatalf("words: %v", err)
	}
	for i := range 32 {
		stub(m, fmt.Sprintf("b%d", i), "bob", "apps/x", t0)
	}
	wantCap(t, "carol's, at 64 together", admitAs(m, "carol", "apps/x"), sesslimits.CapTotal)
}

// prepare — every open's first step, a terminal's and an agent session's
// — refuses at a limit before anything is made for the session (no home),
// with the refusal as errLimit; and the agent API answers it 409 with the
// words.
func TestSessionLimitsRefuseBeforeHome(t *testing.T) {
	r := newAgentRig(t)
	m := r.m
	lim := newFakeLimits()
	m.SessionLimits = lim
	lim.change(func(f *sesslimits.File) { f.Workspace.People = map[string]*sesslimits.Person{"alice": own(1, 1)} })
	stub(m, "held", "alice", "apps/x", time.Unix(1000, 0))
	t.Cleanup(func() { m.remove("held") })
	o := openOpts{cwd: "apps/x", tile: "apps/x", homeKey: "alice", userID: "alice"}
	_, _, _, _, _, err := m.prepare(&o)
	wantCap(t, "prepare", err, sesslimits.CapPerson)
	if _, serr := os.Stat(filepath.Join(r.root, "homes", "alice")); serr == nil {
		t.Fatal("a home was made for a refused session")
	}
	acc, _ := tokenAccess(t)
	alice := auth.Principal{UserID: "alice", Via: "session", Access: acc}
	_, code, err := m.OpenAgentWith(alice, AgentOpen{Cwd: "apps/x", Provider: "fake"})
	if code != 409 || err == nil || !strings.Contains(err.Error(), "you have 1 terminal or agent session open, your own limit in this workspace") {
		t.Fatalf("the agent API: %d %v", code, err)
	}
}

// D311 follows the person's limit: the agent sessions a terminal's token
// opens — limit−1 live, limit a minute — rise when their limit is raised
// and fall when it is lowered, and say the number that holds.
func TestTokenLimitsFollowPerson(t *testing.T) {
	r := newAgentRig(t)
	m := r.m
	lim := newFakeLimits()
	m.SessionLimits = lim
	setAlice := func(n int) {
		lim.change(func(f *sesslimits.File) { f.Workspace.People = map[string]*sesslimits.Person{"alice": own(n, 1)} })
	}
	alice, _ := tokenAccess(t)
	shell := fakeSession(t, m, "alice", "apps/x")
	shell.token, shell.Net = "tok-follow", NetNone
	tok := tokenOf(shell, alice)
	now := time.Unix(2_000_000, 0)
	m.opens.now = func() time.Time { return now }
	failing := AgentOpen{Cwd: "apps/x", Provider: "fake", Deployment: "nope"} // counts, then fails before a sandbox (or the session limits)

	setAlice(5)
	for i := range 5 {
		if _, code, err := m.OpenAgentWith(tok, failing); code != 404 {
			t.Fatalf("open %d under 5 a minute: %d %v", i+1, code, err)
		}
	}
	_, code, err := m.OpenAgentWith(tok, failing)
	if code != 429 || !strings.Contains(err.Error(), "5 agent sessions in the last minute") {
		t.Fatalf("the 6th at 5: %d %v", code, err)
	}
	setAlice(8) // raised: her scripts may open more
	if _, code, err := m.OpenAgentWith(tok, failing); code != 404 {
		t.Fatalf("the 6th once raised to 8: %d %v", code, err)
	}
	setAlice(2) // lowered: fewer
	if _, code, err := m.OpenAgentWith(tok, failing); code != 429 || !strings.Contains(err.Error(), "2 agent sessions in the last minute") {
		t.Fatalf("lowered to 2: %d %v", code, err)
	}

	// the live cap: limit − 1 (her terminal is one of her sessions)
	now = now.Add(time.Hour)
	setAlice(3)
	for i := range 2 {
		st := stub(m, fmt.Sprintf("follow-live-%d", i), "alice", "apps/x", now)
		st.byToken = tok.TermRef
		t.Cleanup(func() { m.remove(st.ID) })
	}
	var le *TokenLimitError
	if _, code, err := m.OpenAgentWith(tok, failing); code != 429 || !errors.As(err, &le) || !le.Live || le.Max != 2 ||
		!strings.Contains(err.Error(), "2 agent sessions open") {
		t.Fatalf("live at 3: %d %v", code, err)
	}
	setAlice(4)
	if _, code, err := m.OpenAgentWith(tok, failing); code != 404 {
		t.Fatalf("live once raised to 4: %d %v", code, err)
	}
}

// covers D320 with D321: what a workspace agent is told before it starts a
// tile agent is the open's own judgement — the person's own limit (not the
// built-in 32), an org's on its tiles, the workspace's total — for the
// person the call is made for, and nil while a session may still open.
func TestSessionRefusalIsTheOpensAnswer(t *testing.T) {
	m := NewManager(t.TempDir(), nil)
	lim := newFakeLimits()
	m.SessionLimits = lim
	lim.owner["apps/sales"] = "sales"
	alice := auth.Principal{UserID: "alice"}
	t0 := time.Unix(1000, 0)
	if r := m.SessionRefusal(alice, "apps/x"); r != nil {
		t.Fatalf("nothing open: %v", r)
	}
	if got := m.PerUserLimit(alice); got != sesslimits.DefaultPerPerson {
		t.Fatalf("PerUserLimit under the default = %d", got)
	}
	lim.change(func(f *sesslimits.File) { f.Workspace.People = map[string]*sesslimits.Person{"alice": own(2, 1)} })
	if got := m.PerUserLimit(alice); got != 2 {
		t.Fatalf("PerUserLimit with her own limit = %d, want 2", got)
	}
	stub(m, "a1", HomeKey(alice), "apps/x", t0)
	if r := m.SessionRefusal(alice, "apps/x"); r != nil {
		t.Fatalf("1 of 2: %v", r)
	}
	stub(m, "a2", HomeKey(alice), "apps/x", t0)
	if r := m.SessionRefusal(alice, "apps/x"); r == nil || r.Cap != sesslimits.CapPerson || r.Open != 2 || r.Limit.Value != 2 {
		t.Fatalf("2 of 2: %+v, want her own limit", r)
	}
	if r := m.SessionRefusal(auth.Principal{UserID: "bob"}, "apps/x"); r != nil {
		t.Fatalf("bob beside her: %v", r)
	}
	// an org's limit on its tiles is met sooner than the workspace's
	lim.change(func(f *sesslimits.File) {
		f.Workspace.People = nil
		f.Orgs = map[string]*sesslimits.Org{"sales": {Created: 7, PerPerson: &sesslimits.Setting{Value: 1}}}
	})
	stub(m, "a3", HomeKey(alice), "apps/sales", t0)
	if r := m.SessionRefusal(alice, "apps/sales"); r == nil || r.Cap != sesslimits.CapOrg || r.Org.ID != "sales" {
		t.Fatalf("at sales's limit: %+v, want the org's", r)
	}
	if r := m.SessionRefusal(alice, "apps/x"); r != nil {
		t.Fatalf("on a tile no org owns: %v", r)
	}
}
