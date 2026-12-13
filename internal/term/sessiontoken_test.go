package term

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/sesslimits"
	"github.com/xbin-dev/xbin/internal/users"
)

// tokenAccess is a users store's access for alice — a member with terminal
// level on the test's tiles and both terminal grants — and root, an admin:
// what a terminal token's principal carries (auth.terminalPrincipal: the
// person's Access, no User — so never an admin).
func tokenAccess(t *testing.T) (alice, root *users.Access) {
	t.Helper()
	st, err := users.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tiles := map[string]string{"apps/alice": users.LevelTerminal, "apps/org": users.LevelTerminal, "apps/bob": users.LevelTerminal, "apps/x": users.LevelTerminal}
	for _, u := range []users.User{
		{ID: "alice", Role: users.RoleUser, TermAPI: true, TermNet: true, Tiles: tiles},
		{ID: "root", Role: users.RoleAdmin},
	} {
		if _, err := st.Upsert(u, "pw-"+u.ID+"-1"); err != nil {
			t.Fatal(err)
		}
	}
	alice, _ = st.Access("alice")
	root, _ = st.Access("root")
	return alice, root
}

// tokenNet is the broker's TermNetFor as it answers for the test's tiles
// (internal/broker/termnet.go): host for admins, internet with termNet;
// apps/org is an org's tile whose network sets replace plain internet for
// members, and its sets are what a member may pick there; an admin may
// pick every workspace set anywhere.
func tokenNet(p auth.Principal, tile string) TermNet {
	admin := p.IsAdmin()
	g := TermNet{HostOK: admin, InternetOK: admin || p.CanTermNet()}
	owner := []NetSetScope{
		{Name: "pypi", Rules: []string{"net:internet:pypi.org"}, Label: "net set: pypi"},
		{Name: "lan", Rules: []string{"net:lan:10.0.0.0/8"}, Label: "net set: lan"},
	}
	if tile == "apps/org" {
		g.OrgOK, g.OrgLabel, g.Rules, g.Sets = true, "org network (pypi + lan)", []string{"net:internet:pypi.org", "net:lan:10.0.0.0/8"}, owner
		g.InternetOK = admin
	}
	if admin {
		g.Sets = append(slices.Clone(owner), NetSetScope{Name: "wide", Rules: []string{"net:internet"}, Label: "net set: wide"})
	}
	return g
}

// minterStub is a live shell session of user's on tile as the token test
// needs it: its token, network scope, GPUs and home (nothing runs).
func minterStub(m *Manager, id, user, tile, net, gpu, home string) *Session {
	s := stub(m, id, user, tile, time.Now())
	s.tile, s.token, s.Net, s.gpu = tile, "tok-"+id, net, gpu
	_, _, s.Label = resolveNet(net, TermNet{})
	s.home.plan = homePlan{mode: home, guarded: true}
	return s
}

func tokenOf(s *Session, acc *users.Access) auth.Principal {
	return auth.Principal{Component: s.tile, UserID: s.homeKey, Via: "terminal", TermRef: auth.TerminalRef(s.token), Access: acc}
}

// A session opened with a session's own token (bx agent in a terminal)
// never gets more than that session has, whatever the request asks: no
// wider network scope, no API its person isn't granted, no GPU the session
// hasn't, the person's real home only where the session has it, and always
// the restricted tier — for an admin's token too. Every request option,
// against every kind of minter, through the options pipeline OpenAgentWith
// runs (agentOpts).
func TestTokenOpenNeverWider(t *testing.T) {
	m, tiles, _ := homeRig(t)
	tiles.set("apps/alice", func(x *homeTile) { x.owner = "user:alice" })
	tiles.set("apps/bob", func(x *homeTile) { x.owner = "user:bob" })
	tiles.set("apps/org", func(x *homeTile) { x.owner = "org:acme" })
	m.TermNet = tokenNet
	alice, root := tokenAccess(t)
	accOf := map[string]*users.Access{"alice": alice, "root": root}

	minters := []*Session{
		minterStub(m, "m-internet", "alice", "apps/alice", NetInternet, "none", HomeOwn),
		minterStub(m, "m-offline", "alice", "apps/alice", NetNone, "", HomeOwn),
		minterStub(m, "m-pypi", "alice", "apps/org", "set:pypi", "0", HomeFresh),
		minterStub(m, "m-org", "alice", "apps/org", NetOrg, "all", HomeFresh),
		minterStub(m, "m-lan", "alice", "apps/org", "set:lan", "", HomeFresh),
		minterStub(m, "m-bob", "alice", "apps/bob", NetInternet, "", HomeFresh),
		minterStub(m, "m-admin-host", "root", "apps/alice", NetHost, "all", HomeOwn), // an admin's shell, unrestricted, on the host's network
	}
	nets := []string{"", NetInternet, NetHost, NetOrg, NetPersonal, NetNone, "set:pypi", "set:lan", "set:wide", "set:nope", "bogus"}
	gpus := []string{"", "none", "all", "0", "1"}
	for _, mt := range minters {
		p := tokenOf(mt, accOf[mt.homeKey])
		if p.IsAdmin() {
			t.Fatalf("%s: a terminal token's principal is an admin", mt.ID)
		}
		for _, net := range nets {
			for _, gpu := range gpus {
				for _, api := range []bool{true, false} {
					name := fmt.Sprintf("%s ← net %q gpu %q api %v", mt.ID, net, gpu, api)
					o := m.agentOpts(p, mt.tile, AgentOpen{Cwd: mt.tile, Net: net, GPU: gpu, NoAPI: !api}, false, mt)
					if !netWithin(o.net, mt.Net, o.netGrant) {
						t.Errorf("%s: network %q is wider than its terminal's %q", name, o.net, mt.Net)
					}
					if pickable := slices.ContainsFunc(o.scopes, func(s Scope) bool { return s.ID == o.net }); !pickable {
						t.Errorf("%s: network %q is none its person may pick there (%v)", name, o.net, o.scopes)
					}
					if host, rules, _ := resolveNet(o.net, o.netGrant); o.netHost != host || !slices.Equal(o.netRules, rules) || o.netHost {
						t.Errorf("%s: the sandbox's network (host %v, rules %v) isn't scope %q's — or is the host's", name, o.netHost, o.netRules, o.net)
					}
					if !gpuWithin(o.gpu, mt.gpu) {
						t.Errorf("%s: GPU %q its terminal hasn't (%q)", name, o.gpu, mt.gpu)
					}
					if o.api && !api {
						t.Errorf("%s: a tile-API token it didn't ask for", name)
					}
					if !o.restricted {
						t.Errorf("%s: not restricted — a terminal token's session is a member's, whoever its person", name)
					}
					if o.home.mode == HomeOwn && mt.home.plan.mode != HomeOwn {
						t.Errorf("%s: the real home, which its terminal hasn't", name)
					}
					if o.tile != mt.tile || o.byToken != p.TermRef || o.userID != mt.homeKey {
						t.Errorf("%s: tile %q byToken %q user %q", name, o.tile, o.byToken, o.userID)
					}
				}
			}
		}
	}

	// what the request gets, case by case
	minter := func(id string) *Session {
		for _, s := range minters {
			if s.ID == id {
				return s
			}
		}
		t.Fatal(id)
		return nil
	}
	for _, c := range []struct {
		name, minter, net, gpu string
		wantNet, wantGPU       string
		note                   bool
	}{
		{"no scope named: the terminal's, not the person's default (org)", "m-pypi", "", "", "set:pypi", "", false},
		{"no scope named, the terminal on internet", "m-internet", "", "", NetInternet, "", false},
		{"the person's default named, wider than the terminal's", "m-pypi", NetOrg, "", "set:pypi", "", true},
		{"internet, which the org network replaces here", "m-pypi", NetInternet, "", "set:pypi", "", true},
		{"another of the org's sets: the terminal's own instead", "m-lan", "set:pypi", "", "set:lan", "", true},
		{"one of the org's sets under the org network: as asked", "m-org", "set:lan", "", "set:lan", "", false},
		{"offline is always within", "m-org", NetNone, "", NetNone, "", false},
		{"an offline terminal opens an offline session", "m-offline", NetInternet, "", NetNone, "", true},
		{"host, never a token's: as the person's grants clamp it", "m-internet", NetHost, "", NetNone, "", true},
		{"an admin's host shell, no scope named: the default its host network reaches", "m-admin-host", "", "", NetInternet, "", false},
		{"an admin's shell asking for any workspace set: not a token's", "m-admin-host", "set:wide", "", NetInternet, "", true},
		{"a GPU its terminal hasn't", "m-internet", "", "all", NetInternet, "", false},
		{"its terminal's GPU", "m-pypi", "", "0", "set:pypi", "0", false},
		{"another GPU than its terminal's", "m-pypi", "", "1", "set:pypi", "", false},
		{"one GPU under its terminal's all", "m-org", "", "1", NetOrg, "1", false},
	} {
		mt := minter(c.minter)
		o := m.agentOpts(tokenOf(mt, accOf[mt.homeKey]), mt.tile, AgentOpen{Cwd: mt.tile, Net: c.net, GPU: c.gpu}, false, mt)
		if o.net != c.wantNet || o.gpu != c.wantGPU || (o.netNote != "") != c.note {
			t.Errorf("%s: net %q gpu %q note %q — want net %q gpu %q note %v", c.name, o.net, o.gpu, o.netNote, c.wantNet, c.wantGPU, c.note)
		}
	}

	// the person themselves, from the browser: their own pickers, as before
	person := auth.Principal{UserID: "alice", Via: "session", Access: alice}
	if o := m.agentOpts(person, "apps/org", AgentOpen{Cwd: "apps/org", GPU: "all"}, false, nil); o.net != NetOrg || o.gpu != "all" || o.byToken != "" {
		t.Errorf("alice's own open: net %q gpu %q byToken %q", o.net, o.gpu, o.byToken)
	}
}

// Through OpenAgentWith itself: the session a terminal's token opens runs
// as its terminal's ceiling says and is counted as that token's; another
// tile is refused, and so is a token whose terminal is gone; xbind's own
// restart of such a session — once its terminal is gone — keeps it within
// what it had.
func TestTokenOpenEndToEnd(t *testing.T) {
	r := newAgentRig(t)
	m := r.m
	alice, _ := tokenAccess(t)
	shell := fakeSession(t, m, "alice", "apps/x")
	shell.token, shell.Net, shell.Label, shell.gpu = "tok-shell", NetNone, "offline", "none"
	tok := tokenOf(shell, alice)

	info, code, err := m.OpenAgentWith(tok, AgentOpen{Cwd: "apps/x", Provider: "fake", Net: NetInternet, GPU: "all"})
	if err != nil || code != 200 {
		t.Fatalf("open from the terminal: %d %v", code, err)
	}
	if info.Net != NetNone || info.GPU != "" || !info.API {
		t.Fatalf("its session: net %q gpu %q api %v — want its terminal's offline, no GPU, the API", info.Net, info.GPU, info.API)
	}
	s := sessionOf(m, info.ID)
	if s == nil || s.byToken != tok.TermRef {
		t.Fatalf("the session isn't counted as the token's: %+v", s)
	}

	other := tok
	other.Component = "apps/y"
	if _, code, err := m.OpenAgentWith(other, AgentOpen{Cwd: "apps/y", Provider: "fake"}); code != 403 || err == nil {
		t.Fatalf("another tile: %d %v", code, err)
	}
	gone := tok
	gone.TermRef = auth.TerminalRef("tok-ended")
	if _, code, err := m.OpenAgentWith(gone, AgentOpen{Cwd: "apps/x", Provider: "fake"}); code != 403 || !errors.Is(err, errMinterGone) {
		t.Fatalf("a token whose terminal is gone: %d %v", code, err)
	}

	// the terminal ends; xbind restarts the session as its opener (a
	// protected primary's, target.go): within what the session had
	shell.kill()
	waitGone(t, m, shell.ID)
	next, _, code, err := m.RestartAgent(tok, info.ID, NetInternet, "all", true, nil)
	if err != nil || code != 200 {
		t.Fatalf("xbind's restart: %d %v", code, err)
	}
	if next.Net != NetNone || next.GPU != "" {
		t.Fatalf("restarted: net %q gpu %q — want what it had", next.Net, next.GPU)
	}
}

// One terminal's token has at most TokenLiveMax sessions open at a time
// and opens at most TokenOpensPerMinute a minute — every open that got
// past the request's own checks counts, started or not. Past either: 429,
// saying the limit; a restart refused so leaves its session running. A
// person's own credential has neither limit. (Both of the person's limit
// in the workspace, here xbin's default: TestTokenLimitsFollowPerson.)
func TestTokenOpenLimits(t *testing.T) {
	r := newAgentRig(t)
	m := r.m
	TokenOpensPerMinute, TokenLiveMax := TokenOpensPerMinute(sesslimits.DefaultPerPerson), TokenLiveMax(sesslimits.DefaultPerPerson)
	alice, _ := tokenAccess(t)
	shell := fakeSession(t, m, "alice", "apps/x")
	shell.token, shell.Net, shell.Label = "tok-shell", NetNone, "offline"
	tok := tokenOf(shell, alice)
	now := time.Unix(1_000_000, 0)
	m.opens.now = func() time.Time { return now }
	// an open that counts, then fails before any sandbox: no such deployment
	failing := AgentOpen{Cwd: "apps/x", Provider: "fake", Deployment: "nope"}

	info, code, err := m.OpenAgentWith(tok, AgentOpen{Cwd: "apps/x", Provider: "fake"})
	if err != nil || code != 200 {
		t.Fatalf("open: %d %v", code, err)
	}
	for i := 1; i < TokenOpensPerMinute; i++ {
		if _, code, _ := m.OpenAgentWith(tok, failing); code != 404 {
			t.Fatalf("open %d: %d", i+1, code)
		}
	}
	_, code, err = m.OpenAgentWith(tok, failing)
	var lim *TokenLimitError
	if code != 429 || !errors.As(err, &lim) || lim.Live || lim.RetrySeconds() != 60 ||
		!strings.Contains(err.Error(), fmt.Sprintf("%d agent sessions in the last minute", TokenOpensPerMinute)) {
		t.Fatalf("one past the minute's limit: %d %v", code, err)
	}
	// the API's restart counts too — refused before the session ends
	if _, _, code, err := m.RestartAgentSignin(tok, info.ID, "", "", true, nil, "", ""); code != 429 || !strings.Contains(err.Error(), "keeps running") {
		t.Fatalf("a restart past the limit: %d %v", code, err)
	}
	if !alive(m, info.ID) {
		t.Fatal("the refused restart ended its session")
	}
	// a person's own credential: not this limit
	person := auth.Principal{UserID: "alice", Via: "session", Access: alice}
	for i := 0; i < TokenOpensPerMinute+5; i++ {
		if _, code, _ := m.OpenAgentWith(person, failing); code != 404 {
			t.Fatalf("alice's own open %d: %d", i+1, code)
		}
	}
	// a minute on, opens pass again: the oldest left the window
	now = now.Add(59 * time.Second)
	if _, code, _ := m.OpenAgentWith(tok, failing); code != 429 {
		t.Fatalf("59 s on: %d", code)
	}
	now = now.Add(time.Second)
	if _, code, _ := m.OpenAgentWith(tok, failing); code != 404 {
		t.Fatalf("a minute on: %d", code)
	}
	if n := m.opens.inflight[tok.TermRef]; n != 0 {
		t.Fatalf("%d opens left in flight", n)
	}

	// the live cap: the token's sessions that are open now
	now = now.Add(time.Hour)
	for i := 1; i < TokenLiveMax; i++ { // (info is one)
		st := stub(m, fmt.Sprintf("live-%d", i), "alice", "apps/x", now)
		st.byToken = tok.TermRef
		t.Cleanup(func() { m.remove(st.ID) }) // (stubs run nothing; the rig ends what does)
	}
	_, code, err = m.OpenAgentWith(tok, failing)
	if code != 429 || !errors.As(err, &lim) || !lim.Live || !strings.Contains(err.Error(), fmt.Sprintf("%d agent sessions open", TokenLiveMax)) {
		t.Fatalf("one past the live cap: %d %v", code, err)
	}
	// …a restart doesn't add one: the session it replaces ends first
	next, _, code, err := m.RestartAgentSignin(tok, info.ID, "", "", true, nil, "", "")
	if err != nil || code != 200 {
		t.Fatalf("a restart at the live cap: %d %v", code, err)
	}
	// another terminal of hers has limits of its own
	shell2 := fakeSession(t, m, "alice", "apps/x")
	shell2.token, shell2.Net = "tok-shell-2", NetNone
	if _, code, _ := m.OpenAgentWith(tokenOf(shell2, alice), failing); code != 404 {
		t.Fatalf("another terminal: %d", code)
	}
	m.Kill(next.ID)
	waitClose(t, r.change, "close:"+next.ID)
	if _, code, _ := m.OpenAgentWith(tok, failing); code != 404 {
		t.Fatalf("a session of the token's ended: %d", code)
	}
}

// The limits' error says what the limit is, and when to try again.
func TestTokenLimitError(t *testing.T) {
	live := (&TokenLimitError{Live: true, Max: 31}).Error()
	if !strings.Contains(live, "31 agent sessions open") || !strings.Contains(live, "bx agent stop") {
		t.Fatalf("live: %q", live)
	}
	for retry, secs := range map[time.Duration]int{0: 1, 300 * time.Millisecond: 1, time.Second: 1, 1500 * time.Millisecond: 2, 59 * time.Second: 59} {
		e := &TokenLimitError{Retry: retry, Max: 32}
		if e.RetrySeconds() != secs || !strings.Contains(e.Error(), fmt.Sprintf("try again in %d s", secs)) ||
			!strings.Contains(e.Error(), "32 agent sessions in the last minute") {
			t.Errorf("retry %v: %d %q", retry, e.RetrySeconds(), e.Error())
		}
	}
}
