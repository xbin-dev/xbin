package term

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/sesslimits"
	"github.com/xbin-dev/xbin/internal/users"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// severalTokens mints a token of its own for each tile, and refuses the
// tiles in fail.
type severalTokens struct {
	mu      sync.Mutex
	n       int
	live    map[string]string // token → "<tile>|<user>|<target>"
	revoked int
	fail    map[string]bool
}

func (z *severalTokens) MintTerminal(tile, user string) string {
	return z.MintTerminalTarget(tile, user, "")
}

func (z *severalTokens) MintTerminalTarget(tile, user, target string) string {
	z.mu.Lock()
	defer z.mu.Unlock()
	if z.fail[tile] {
		return ""
	}
	z.n++
	tok := fmt.Sprintf("tok-%d-%s", z.n, tile)
	if z.live == nil {
		z.live = map[string]string{}
	}
	z.live[tok] = tile + "|" + user + "|" + target
	return tok
}

func (z *severalTokens) RevokeTerminal(tok string) {
	z.mu.Lock()
	defer z.mu.Unlock()
	if _, ok := z.live[tok]; ok {
		delete(z.live, tok)
		z.revoked++
	}
}

func (z *severalTokens) TerminalPrincipal(tok string) (auth.Principal, bool) {
	z.mu.Lock()
	defer z.mu.Unlock()
	v, ok := z.live[tok]
	if !ok {
		return auth.Principal{}, false
	}
	f := strings.Split(v, "|")
	return auth.Principal{Component: f[0], UserID: f[1], Via: "terminal", TermRef: auth.TerminalRef(tok), Deployment: f[2]}, true
}

func (z *severalTokens) alive() int {
	z.mu.Lock()
	defer z.mu.Unlock()
	return len(z.live)
}

// severalRig is an agent rig (isolation off) over tiles, each registered
// while reg has it, with tokens told apart.
type severalRig struct {
	*agentRig
	toks *severalTokens
	mu   sync.Mutex
	reg  map[string]bool
}

func newSeveralRig(t *testing.T, tiles ...string) *severalRig {
	t.Helper()
	r := &severalRig{agentRig: newAgentRig(t), toks: &severalTokens{}, reg: map[string]bool{}}
	for _, tl := range tiles {
		r.reg[tl] = true
		if err := os.MkdirAll(filepath.Join(r.root, filepath.FromSlash(tl)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	r.m.Tokens = r.toks
	r.m.TileAt = func(rel string) (string, bool) {
		r.mu.Lock()
		defer r.mu.Unlock()
		for p := rel; p != "." && p != "/" && p != ""; p = filepath.Dir(p) {
			if r.reg[p] {
				return p, true
			}
		}
		return "", false
	}
	return r
}

func (r *severalRig) unregister(tile string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.reg, tile)
}

// open starts p's session of the scripted agent on tiles and waits until it
// is up.
func (r *severalRig) open(t *testing.T, p auth.Principal, a AgentOpen) SessionInfo {
	t.Helper()
	if a.Provider == "" && a.Resume == "" {
		a.Provider = "fake"
	}
	if a.Cwd == "" {
		a.Cwd = a.Tiles[0]
	}
	info, code, err := r.m.OpenAgentWith(p, a)
	if err != nil {
		t.Fatalf("open on %v: %d %v", a.Tiles, code, err)
	}
	r.up(t, info.ID)
	return info
}

func (r *severalRig) up(t *testing.T, id string) {
	t.Helper()
	r.until(t, func(e SessionEvent) bool {
		return e.ID == id && e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusIdle
	})
}

func (r *severalRig) turn(t *testing.T, id, text string) {
	t.Helper()
	if _, err := r.m.AgentPrompt(context.Background(), id, text); err != nil {
		t.Fatal(err)
	}
	r.until(t, func(e SessionEvent) bool { return e.ID == id && e.Type == agent.EvTurnEnd })
}

func (r *severalRig) end(t *testing.T, id string) {
	t.Helper()
	r.m.mu.Lock()
	s := r.m.sessions[id]
	r.m.mu.Unlock()
	if s == nil {
		return
	}
	s.kill()
	select {
	case <-s.agent.gone:
	case <-time.After(15 * time.Second):
		t.Fatalf("%s did not end", id)
	}
}

func (r *severalRig) session(id string) *Session {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	return r.m.sessions[id]
}

func terminalOn(id string, tiles ...string) auth.Principal {
	p := termPerson(id, tiles...)
	p.User.TermAPI = true
	return p
}

// The session has a token for each tile, minted together or not at all and
// revoked together, and says its tiles: the first, then the others sorted.
func TestSeveralTokens(t *testing.T) {
	r := newSeveralRig(t, "apps/x", "apps/b", "apps/a")
	ana := terminalOn("ana", "apps/x", "apps/a", "apps/b")
	info := r.open(t, ana, AgentOpen{Tiles: []string{"apps/x", "apps/b", "apps/a", "apps/b"}})
	if want := []string{"apps/x", "apps/a", "apps/b"}; !reflect.DeepEqual(info.Tiles, want) || info.Cwd != "apps/x" {
		t.Errorf("tiles %v, cwd %s; want %v", info.Tiles, info.Cwd, want)
	}
	s := r.session(info.ID)
	if got := s.tokens(); len(got) != 3 || !strings.HasSuffix(got[0], "apps/x") {
		t.Errorf("tokens %v", got)
	}
	for _, tok := range s.tokens() {
		if !r.m.AgentToken(tok) {
			t.Errorf("AgentToken doesn't know %s: an agent could answer its own requests with it", tok)
		}
		p, _ := r.toks.TerminalPrincipal(tok)
		if r.m.minterOf(p) != s {
			t.Errorf("minterOf doesn't know %s", tok)
		}
	}
	for _, tile := range info.Tiles {
		if p, ok := r.m.principalOn(s, tile); !ok || p.Component != tile {
			t.Errorf("its principal on %s: %+v %v", tile, p, ok)
		}
	}
	if _, ok := r.m.principalOn(s, "apps/other"); ok {
		t.Error("a principal on a tile it hasn't")
	}
	r.end(t, info.ID)
	if n := r.toks.alive(); n != 0 {
		t.Errorf("%d tokens outlive the session", n)
	}

	r.toks.fail = map[string]bool{"apps/b": true}
	_, code, err := r.m.OpenAgentWith(ana, AgentOpen{Cwd: "apps/x", Provider: "fake", Tiles: []string{"apps/a", "apps/b"}})
	var about *TileRefusal
	if !errors.As(err, &about) || about.Tile != "apps/b" || code == 200 {
		t.Errorf("one token that can't be made: %d %v", code, err)
	}
	if n := r.toks.alive(); n != 0 {
		t.Errorf("%d of its tokens are left", n)
	}
}

// Each tile's own target and partition: a tile without the tile API leaves
// the others theirs, the first included.
func TestSeveralTilesTheirOwnAPI(t *testing.T) {
	r := newSeveralRig(t, "apps/x", "apps/a")
	ana := terminalOn("ana", "apps/x", "apps/a")
	for _, off := range []string{"apps/x", "apps/a"} {
		deps := &tileDeps{tile: off, d: TileDeployments{Record: true, Primary: "main", Protected: true, Names: []string{"main"}}}
		r.m.TileDeployments = deps.hook
		info := r.open(t, ana, AgentOpen{Tiles: []string{"apps/x", "apps/a"}})
		s := r.session(info.ID)
		for _, tile := range info.Tiles {
			if has := s.tokenOn(tile) != ""; has == (tile == off) {
				t.Errorf("with %s protected and live reload paused, %s has a token: %v", off, tile, has)
			}
		}
		// on the live reload target, the token is that one's
		deps.set(TileDeployments{Record: true, Primary: "main", Protected: true, LiveReload: "dev", Names: []string{"main", "dev"}})
		r.end(t, info.ID)
		info = r.open(t, ana, AgentOpen{Tiles: []string{"apps/x", "apps/a"}})
		if p, ok := r.m.principalOn(r.session(info.ID), off); !ok || p.Deployment != "dev" {
			t.Errorf("%s's token is bound to %q", off, p.Deployment)
		}
		r.end(t, info.ID)
	}
	// asked for without it, none has
	info := r.open(t, ana, AgentOpen{Tiles: []string{"apps/x", "apps/a"}, NoAPI: true})
	if got := r.session(info.ID).tokens(); len(got) != 0 {
		t.Errorf("a code-only session holds %v", got)
	}
}

// The network of a session on several tiles: what each tile's owner allows,
// by what a scope reaches — and what isn't names the tile that keeps it out.
func TestSeveralNetwork(t *testing.T) {
	m := NewManager(t.TempDir(), nil)
	org := func(rules ...string) TermNet {
		return TermNet{OrgOK: true, Rules: rules, OrgLabel: "org network", Sets: []NetSetScope{{Name: "narrow", Rules: []string{"net:pypi.org"}, Label: "net set: narrow"}}}
	}
	nets := map[string]TermNet{
		"mine":   {InternetOK: true},
		"wide":   org("net:internet", "net:10.0.0.0/8"),
		"public": org("net:internet"),
		"lan":    org("net:10.1.0.0/16"),
		"pypi":   org("net:pypi.org"),
		"none":   {},
	}
	m.TermNet = func(_ auth.Principal, tile string) TermNet { return nets[tile] }
	bob := person("bob")
	bob.User.TermNet = true
	for _, c := range []struct {
		tiles []string
		def   string   // the default scope
		rules []string // what it reaches
	}{
		{[]string{"mine", "mine"}, NetInternet, []string{"net:internet"}},
		{[]string{"mine", "none"}, NetNone, nil},
		{[]string{"mine", "public"}, NetInternet, []string{"net:internet"}},
		{[]string{"mine", "wide"}, NetInternet, []string{"net:internet"}},
		{[]string{"wide", "mine"}, NetInternet, []string{"net:internet"}}, // its own reaches a LAN that mine doesn't allow
		{[]string{"mine", "pypi"}, NetOrg, []string{"net:pypi.org"}},      // the one scope both allow
		{[]string{"pypi", "mine"}, NetOrg, []string{"net:pypi.org"}},
		{[]string{"wide", "lan"}, NetOrg, []string{"net:10.1.0.0/16"}},
		{[]string{"lan", "pypi"}, NetNone, nil},
		{[]string{"lan", "wide"}, NetOrg, []string{"net:10.1.0.0/16"}}, // the narrower is within the wider
		{[]string{"public", "public"}, NetOrg, []string{"net:internet"}},
	} {
		g := m.netGrantOn(bob, c.tiles[0], c.tiles[1:])
		_, got := clampTermScopes(bob, true, "", g)
		_, rules, _ := resolveNet(got, g)
		if got != c.def || !reflect.DeepEqual(rules, c.rules) {
			t.Errorf("%v: %s reaching %v, want %s reaching %v", c.tiles, got, rules, c.def, c.rules)
		}
	}
	g := m.netGrantOn(bob, "mine", []string{"pypi"})
	_, got := clampTermScopes(bob, true, NetInternet, g)
	if note := clampNote(NetInternet, got, g); !strings.Contains(note, "internet isn't allowed on pypi") {
		t.Errorf("the note of a scope a tile keeps out: %q", note)
	}
	if g := m.netGrantOn(bob, "wide", []string{"pypi"}); g.findSet("narrow") == nil {
		t.Error("a set both allow isn't offered")
	}
	if g := m.netGrantOn(bob, "wide", []string{"lan"}); g.findSet("narrow") != nil {
		t.Error("a set that reaches what one doesn't allow is offered")
	}
	one := m.netGrantOn(bob, "wide", nil)
	if !reflect.DeepEqual(one, nets["wide"]) {
		t.Errorf("one tile's grant is changed: %+v", one)
	}
}

// What a terminal on several tiles opens reaches nothing the terminal
// doesn't: a scope's id may be another network on another tile.
func TestSeveralNetworkWithinTheOpeners(t *testing.T) {
	m := NewManager(t.TempDir(), nil)
	nets := map[string]TermNet{
		"narrow": {OrgOK: true, Rules: []string{"net:pypi.org"}},
		"wide":   {OrgOK: true, Rules: []string{"net:internet", "net:pypi.org"}},
	}
	m.TermNet = func(_ auth.Principal, tile string) TermNet { return nets[tile] }
	bob := person("bob")
	shell := &Session{tile: "narrow", Cwd: "narrow", Net: NetOrg, others: []otherTile{{tile: "wide"}}, severalNet: severalNet{netRules: []string{"net:pypi.org"}}}
	for asked, want := range map[string]string{"": NetNone, NetOrg: NetNone, NetNone: NetNone} {
		o := m.openOptsFor(bob, "wide", "wide", asked, "", true)
		m.capToMinter(bob, &o, asked, shell)
		if o.net != want || len(o.netRules) != 0 {
			t.Errorf("asked for %q on the wide tile: %s reaching %v", asked, o.net, o.netRules)
		}
	}
	o := m.openOptsFor(bob, "narrow", "narrow", "", "", true)
	if m.capToMinter(bob, &o, "", shell); o.net != NetOrg {
		t.Errorf("the terminal's own network on its first tile: %s", o.net)
	}
}

// Which home a session on several tiles mounts: the person's where each
// tile is theirs alone or trusted, else the first tile's fresh one; the
// question names each tile that needs an answer, and one "a fresh home
// here" among them leaves nothing to ask.
func TestSeveralHome(t *testing.T) {
	m, tiles, store := homeRig(t)
	tiles.set("apps/mine", func(x *homeTile) { x.owner = "user:alice" })
	tiles.set("apps/mine2", func(x *homeTile) { x.owner = "user:alice" })
	tiles.set("apps/bob", func(x *homeTile) { x.owner = "user:bob" })
	tiles.set("apps/org", func(x *homeTile) { x.owner = "org:acme"; x.editors = []string{"carol"} })
	alice := person("alice")
	plan := func(first string, others ...string) homePlan { return m.homePlanOn(alice, first, others, false) }

	if pl := plan("apps/mine", "apps/mine2"); pl.mode != HomeOwn || pl.ask || pl.trust != nil {
		t.Errorf("two of her own: %+v", pl)
	}
	for _, order := range [][]string{{"apps/mine", "apps/bob", "apps/org"}, {"apps/bob", "apps/mine", "apps/org"}} {
		pl := plan(order[0], order[1:]...)
		if pl.mode != HomeFresh || !pl.ask || pl.src.Tile != order[0] || pl.refuse != "" || pl.trust == nil {
			t.Fatalf("%v: %+v", order, pl)
		}
		var asked []string
		for _, q := range pl.trust.Tiles {
			asked = append(asked, q.Tile)
			if q.Basis == "" {
				t.Errorf("%v: the question on %s has no basis to answer with", order, q.Tile)
			}
		}
		if !reflect.DeepEqual(asked, []string{"apps/bob", "apps/org"}) || pl.trust.Tile != "apps/bob" {
			t.Errorf("%v asks about %v", order, asked)
		}
	}
	trustNow(t, store, tiles, "alice", "apps/bob")
	if pl := plan("apps/mine", "apps/bob"); pl.mode != HomeOwn || !pl.trusted {
		t.Errorf("trusted: %+v", pl)
	}
	if pl := plan("apps/mine", "apps/bob", "apps/org"); pl.mode != HomeFresh || !pl.ask || len(pl.trust.Tiles) != 1 || pl.trust.Tiles[0].Tile != "apps/org" {
		t.Errorf("one of two trusted: %+v", pl)
	}
	if err := m.ChooseFreshHome("alice", mustSource(t, tiles, "alice", "apps/org"), "test"); err != nil {
		t.Fatal(err)
	}
	if pl := plan("apps/mine", "apps/org"); pl.mode != HomeFresh || pl.ask || pl.choice != HomeChoseFresh {
		t.Errorf("\"a fresh home here\" on another tile: %+v", pl)
	}
	// an admin's session with one untrusted tile is confined like a member's
	root := adminPerson("root")
	o := m.openOptsFor(root, "apps/mine2", "apps/mine2", NetHost, "", true, "apps/bob")
	if !o.restricted || o.net == NetHost {
		t.Errorf("an admin with an untrusted tile among others: restricted %v, net %s", o.restricted, o.net)
	}
	// a tile's token never gives more than the session it is of has
	if pl := m.homePlanOn(alice, "apps/mine", []string{"apps/gone"}, false); pl.refuse == "" {
		t.Errorf("a tile that is in no registry any more: %+v", pl)
	}
	// the sign-in follows the same rule
	prov, _ := agent.Lookup("claude")
	if why, _ := m.SigninRule(alice, "apps/mine", prov, "apps/mine2"); why != "" {
		t.Errorf("her sign-in on two of her own: %s", why)
	}
	if why, q := m.SigninRule(alice, "apps/mine", prov, "apps/bob", "apps/org"); why == "" || q == nil || q.Tile != "apps/org" {
		t.Errorf("her sign-in beside the org's tile: %q %+v", why, q)
	}
}

// severalLive is liveSession on several tiles.
func severalLive(t *testing.T, m *Manager, p auth.Principal, first string, others ...string) *Session {
	t.Helper()
	s := fakeSession(t, m, HomeKey(p), first)
	m.mu.Lock()
	s.home = sessionHome{plan: m.homePlanOn(p, first, others, false)}
	for _, o := range others {
		s.others = append(s.others, otherTile{tile: o})
	}
	m.mu.Unlock()
	return s
}

// The real home goes when any of its tiles stops being its person's own or
// trusted, or is no tile any more: the second as the first.
func TestSeveralHomeSweep(t *testing.T) {
	for name, change := range map[string]func(*homeTiles){
		"another owner": func(h *homeTiles) { h.set("apps/b", func(x *homeTile) { x.owner = "user:bob" }) },
		"a co-editor":   func(h *homeTiles) { h.set("apps/b", func(x *homeTile) { x.editors = []string{"bob"} }) },
		"gone":          func(h *homeTiles) { h.unregister("apps/b") },
	} {
		m, tiles, _ := homeRig(t)
		for _, tl := range []string{"apps/a", "apps/b", "apps/c"} {
			tiles.set(tl, func(x *homeTile) { x.owner = "user:alice" })
		}
		m.TileAt = func(rel string) (string, bool) { return rel, tiles.identity(rel) != "" }
		s := severalLive(t, m, person("alice"), "apps/a", "apps/b", "apps/c")
		if !s.realHome() {
			t.Fatalf("%s: not her own home", name)
		}
		if n := m.HomeSweep(); n != 0 {
			t.Fatalf("%s: a sweep with nothing changed ended %d", name, n)
		}
		change(tiles)
		if n := m.HomeSweep(); n != 1 {
			t.Errorf("%s: the sweep ended %d", name, n)
		}
		waitGone(t, m, s.ID)
		if got := string(s.hub.Tail(4096)); !strings.Contains(got, "apps/b") {
			t.Errorf("%s: it isn't told which tile: %q", name, got)
		}
		// one that carries her saved sign-in goes by the same rule
		tiles.set("apps/b", func(x *homeTile) { x.owner, x.editors = "user:alice", nil })
		signed := fakeSession(t, m, "alice", "apps/a")
		m.mu.Lock()
		signed.others = []otherTile{{tile: "apps/b"}}
		signed.agent = &agentState{log: agent.NewLog(0, 0), signin: &sessionSignin{user: "alice", id: "si", secret: []byte("s")}}
		m.mu.Unlock()
		if n := m.SigninSweep(); n != 0 {
			t.Fatalf("%s: a sign-in sweep with nothing changed ended %d", name, n)
		}
		change(tiles)
		if n := m.SigninSweep(); n != 1 {
			t.Errorf("%s: the sign-in sweep ended %d", name, n)
		}
		waitGone(t, m, signed.ID)
	}
}

// Who serves its model calls: the first of its tiles whose orgs hold their
// sessions to the connector holds this one, and a connector that can't ask
// every tile's orgs serves none.
func TestSeveralModelRule(t *testing.T) {
	r, f := llmRig(t)
	m := r.m
	m.Credentials = func(_, tile, _, choice string) CredentialRule {
		if tile == "apps/b" {
			return CredentialRule{Use: sdkacp.UseConnector, Forced: true, Reason: "Acme allows private models only"}
		}
		return CredentialRule{Use: choice}
	}
	others := []otherTile{{tile: "apps/a"}, {tile: "apps/b"}}
	if cr := m.credentialRule(openOpts{others: others}, "apps/x", "fake", sdkacp.UseOwn); !cr.Forced || !strings.Contains(cr.Reason, "apps/b") {
		t.Errorf("another tile's rule: %+v", cr)
	}
	if cr := m.credentialRule(openOpts{}, "apps/x", "fake", sdkacp.UseOwn); cr.Forced {
		t.Errorf("one tile: %+v", cr)
	}
	o := openOpts{others: others[:1], net: NetInternet}
	if _, ok := m.llmOffer(context.Background(), o, "apps/x", KindAgent); ok {
		t.Error("a connector that can't be asked for several tiles offered itself")
	}
	set := &setLLM{fakeLLM: f}
	m.LLM = set
	if _, ok := m.llmOffer(context.Background(), o, "apps/x", KindAgent); !ok || !reflect.DeepEqual(set.asked, []string{"apps/x", "apps/a"}) {
		t.Errorf("asked for %v", set.asked)
	}
	prov, _ := agent.Lookup("codex")
	o.sessionID = "s1"
	o.llmChoice = sdkacp.UseConnector
	if _, err := m.llmArm(&o, "apps/x", &prov, func() {}); err != nil || !reflect.DeepEqual(set.keyed, []string{"apps/x", "apps/a"}) {
		t.Errorf("its key is for %v (%v)", set.keyed, err)
	}
}

type setLLM struct {
	*fakeLLM
	asked, keyed []string
}

func (f *setLLM) OfferOn(ctx context.Context, user string, tiles []string, kind string) (LLMOffer, bool) {
	f.asked = tiles
	return f.Offer(ctx, user, tiles[0], kind)
}

func (f *setLLM) MintOn(_, user string, tiles []string, deployment, label string, refused func(int, string, string)) (string, func(), error) {
	f.keyed = tiles
	return f.Mint(user, tiles[0], deployment, label, refused)
}

// A coding agent one of its tiles' orgs keeps out opens nothing, and the
// refusal says which.
func TestSeveralHarnessRule(t *testing.T) {
	r := newSeveralRig(t, "apps/x", "apps/a")
	r.m.AgentGate = func(_ auth.Principal, tile, harness string) error {
		if tile == "apps/a" {
			return errors.New("Acme allows these coding agents only: codex")
		}
		return nil
	}
	_, code, err := r.m.OpenAgentWith(terminalOn("ana", "apps/x", "apps/a"), AgentOpen{Cwd: "apps/x", Provider: "fake", Tiles: []string{"apps/a"}})
	if code != 403 || err == nil || err.Error() != "apps/a: Acme allows these coding agents only: codex" {
		t.Errorf("%d %v", code, err)
	}
}

// One session for its person and for the workspace, and one on the tiles of
// each org that owns one of its tiles: however many of them.
func TestSeveralLimits(t *testing.T) {
	m := NewManager(t.TempDir(), nil)
	lim := newFakeLimits()
	lim.owner["apps/a"], lim.owner["apps/a2"], lim.owner["apps/b"] = "acme", "acme", "beta"
	m.SessionLimits = lim
	ana := person("alice")
	put := func(first string, others ...string) {
		s := fakeSession(t, m, "alice", first)
		m.mu.Lock()
		for _, o := range others {
			s.others = append(s.others, otherTile{tile: o})
		}
		m.mu.Unlock()
	}
	put("apps/x", "apps/a", "apps/a2", "apps/b")
	admit := func(first string, others ...string) error {
		o := openOpts{homeKey: "alice", userID: "alice", tile: first}
		for _, t := range others {
			o.others = append(o.others, otherTile{tile: t})
		}
		return m.admitSession(&o, first)
	}
	lim.change(func(f *sesslimits.File) {
		f.Orgs = map[string]*sesslimits.Org{"acme": {Created: 7, PerPerson: &sesslimits.Setting{Value: 2}}, "beta": {Created: 7, PerPerson: &sesslimits.Setting{Value: 1}}}
	})
	if err := admit("apps/a"); err != nil {
		t.Errorf("a session on three tiles of acme's counts more than once there: %v", err)
	}
	wantCap(t, "one more on beta's", admit("apps/b"), sesslimits.CapOrg)
	wantCap(t, "beta's tile among others", admit("apps/x", "apps/a", "apps/b"), sesslimits.CapOrg)
	if r := m.SessionRefusal(ana, "apps/x"); r != nil {
		t.Errorf("a tile no org owns: %v", r)
	}
	lim.change(func(f *sesslimits.File) { f.Workspace.People = map[string]*sesslimits.Person{"alice": own(2, 1)} })
	if err := admit("apps/x", "apps/a"); err != nil {
		t.Errorf("it counts more than once for its person: %v", err)
	}
	put("apps/x")
	wantCap(t, "her own limit", admit("apps/x", "apps/a"), sesslimits.CapPerson)
}

// What ends a session on one of its tiles ends it, on the first as on
// another: a delete or a mode switch that stops the tile, a partition reset,
// a mode that changed, a layer replaced by a restore or an offload.
func TestSeveralEnds(t *testing.T) {
	for name, end := range map[string]func(m *Manager, tile string) error{
		"the tile is stopped":    func(m *Manager, tile string) error { return m.StopTileSessions(tile) },
		"its partition is reset": func(m *Manager, tile string) error { return m.StopPartitionSessions(tile, "k-ana") },
		"every partition of hers": func(m *Manager, tile string) error {
			return m.StopPartitionSessions("", "k-ana")
		},
		"its mode changed": func(m *Manager, tile string) error {
			if n := m.PartitionModeChanged(tile, false); n != 1 {
				return fmt.Errorf("ended %d", n)
			}
			return nil
		},
		"its layer is replaced": func(m *Manager, tile string) error {
			release, err := m.HoldEnv(tile)
			if err == nil {
				release()
			}
			return err
		},
	} {
		for i, tile := range []string{"apps/x", "apps/a", "apps/b"} {
			if name == "its layer is replaced" && i == 0 {
				continue // (the first tile's is the session's own: HoldEnv's tests)
			}
			m := NewManager(t.TempDir(), nil)
			hit, bystander := fakeSession(t, m, "ana", "apps/x"), fakeSession(t, m, "ana", "apps/c")
			m.mu.Lock()
			hit.part = sessionPart{on: tile == "apps/x", tile: "apps/x", key: map[bool]string{true: "k-ana"}[tile == "apps/x"]}
			for _, o := range []string{"apps/a", "apps/b"} {
				part := sessionPart{tile: o}
				if o == tile {
					part.on, part.key = true, "k-ana"
				}
				hit.others = append(hit.others, otherTile{tile: o, part: part})
			}
			m.mu.Unlock()
			if err := end(m, tile); err != nil {
				t.Errorf("%s (%s): %v", name, tile, err)
			}
			waitGone(t, m, hit.ID)
			if !alive(m, bystander.ID) {
				t.Errorf("%s (%s): a session on another tile ended", name, tile)
			}
		}
	}
}

// A stop of another tile waits for a session that is being opened on it: it
// counts from before the first tile's partition is asked for.
func TestSeveralStopWaitsForAnOpen(t *testing.T) {
	r := newSeveralRig(t, "apps/x", "apps/a")
	m := r.m
	h := &partHooks{on: map[string]bool{}}
	h.install(m)
	asked, release := make(chan string, 8), make(chan struct{})
	inner := m.SessionPartition
	m.SessionPartition = func(p auth.Principal, tile, dep string) (Partition, error) {
		asked <- tile
		if tile == "apps/x" {
			<-release
		}
		return inner(p, tile, dep)
	}
	opened, stopped := make(chan string, 1), make(chan error, 1)
	// (let through and not there yet: it still counts for each of its tiles, by the name it was asked for)
	m.beforeRegister = func() {
		if n := m.inFlight(func(sp sessionPart) bool { return sp.tile == "apps/a" }); n != 1 {
			t.Errorf("%d opens are in flight on apps/a just before the session is there", n)
		}
		select {
		case err := <-stopped:
			t.Errorf("the stop was over before the session was there: %v", err)
			stopped <- err
		case <-time.After(150 * time.Millisecond): // (it looks every 50)
		}
	}
	go func() {
		info, _, err := m.OpenAgentWith(terminalOn("ana", "apps/x", "apps/a"), AgentOpen{Cwd: "apps/x", Provider: "fake", Tiles: []string{"apps/a"}})
		if err != nil {
			t.Error(err)
		}
		opened <- info.ID
	}()
	if got := <-asked; got != "apps/x" {
		t.Fatalf("asked for %s first", got)
	}
	go func() { stopped <- m.StopTileSessions("apps/a") }()
	for m.inFlight(func(sp sessionPart) bool { return sp.tile == "apps/a" }) == 0 {
		t.Fatal("an open that names apps/a isn't in flight on it")
	}
	select {
	case err := <-stopped:
		t.Fatalf("the stop didn't wait for the open: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	id := <-opened
	if err := <-stopped; err != nil {
		t.Fatal(err)
	}
	if alive(m, id) {
		t.Error("the session it waited for is still there")
	}
}

// The stop reads who is opening before who is there: an open that registers
// its session and leaves between the two reads would be in neither.
func TestStopSeesAnOpenThatLandsMeanwhile(t *testing.T) {
	r := newSeveralRig(t, "apps/x", "apps/a", "apps/y")
	m := r.m
	h := &partHooks{on: map[string]bool{}}
	h.install(m)
	if _, _, err := m.OpenAgentWith(terminalOn("ana", "apps/y"), AgentOpen{Cwd: "apps/y", Provider: "fake"}); err != nil {
		t.Fatal(err)
	}
	asked, release, opened := make(chan struct{}, 8), make(chan struct{}), make(chan string, 1)
	inner := m.SessionPartition
	m.SessionPartition = func(p auth.Principal, tile, dep string) (Partition, error) {
		asked <- struct{}{}
		<-release
		return inner(p, tile, dep)
	}
	go func() {
		info, _, err := m.OpenAgentWith(terminalOn("ana", "apps/x", "apps/a"), AgentOpen{Cwd: "apps/x", Provider: "fake", Tiles: []string{"apps/a"}})
		if err != nil {
			t.Error(err)
		}
		opened <- info.ID
	}()
	<-asked
	var once sync.Once
	var id string
	err := m.stopWhere(func(sp sessionPart) bool { return sp.tile == "apps/a" }, func(s *Session) bool {
		once.Do(func() { close(release); id = <-opened }) // it lands while the stop goes through the sessions there were
		return s.onTile("apps/a")
	}, "apps/a", m.telling("apps/a"))
	if err != nil {
		t.Fatal(err)
	}
	if alive(m, id) {
		t.Error("the stop missed the session that was being opened when it began")
	}
}

// A layer that is replaced waits for an open that has the tile beside its
// first — and for no other's, which only finds the layer held.
func TestSeveralHeldLayerWaitsForItsOwn(t *testing.T) {
	m := NewManager(t.TempDir(), nil)
	ordinary, several := &openOpts{}, &openOpts{}
	m.parts.inflight = map[*openOpts][]sessionPart{ordinary: {{tile: "apps/a"}}}
	release, err := m.HoldEnv("apps/a")
	if err != nil {
		t.Fatalf("held up by an ordinary open: %v", err)
	}
	release()
	m.mu.Lock()
	m.parts.inflight[several] = []sessionPart{{tile: "apps/x"}, {tile: "apps/a", beside: true}}
	m.mu.Unlock()
	held := make(chan struct{})
	go func() {
		defer close(held)
		if release, err := m.HoldEnv("apps/a"); err == nil {
			release()
		}
	}()
	select {
	case <-held:
		t.Error("it didn't wait for an open that will write in the tile")
	case <-time.After(150 * time.Millisecond):
	}
	m.partOpened(several)
	<-held
}

// A primary that is protected moves the sessions that target it, on another
// tile as on the first: an agent's restarts with its tiles onto the live
// reload target.
func TestSeveralRetarget(t *testing.T) {
	r := newSeveralRig(t, "apps/x", "apps/a", "apps/b")
	m := r.m
	deps := &tileDeps{tile: "apps/a", d: TileDeployments{Record: true, Primary: "main", LiveReload: "dev", Names: []string{"main", "dev"}}}
	m.TileDeployments = deps.hook
	ana := terminalOn("ana", "apps/x", "apps/a", "apps/b")
	info := r.open(t, ana, AgentOpen{Tiles: []string{"apps/x", "apps/a", "apps/b"}})
	shell := fakeSession(t, m, "ana", "apps/x")
	m.mu.Lock()
	shell.others = []otherTile{{tile: "apps/a", token: "t"}}
	m.mu.Unlock()
	deps.set(TileDeployments{Record: true, Primary: "main", Protected: true, LiveReload: "dev", Names: []string{"main", "dev"}})
	if re, end := m.PrimaryProtected("apps/a"); re != 1 || end != 1 {
		t.Fatalf("restarted %d, ended %d", re, end)
	}
	waitGone(t, m, shell.ID)
	waitGone(t, m, info.ID)
	next := r.until(t, func(e SessionEvent) bool { return e.ID != info.ID && e.Type == agent.EvStatus })
	r.up(t, next.ID)
	s := r.session(next.ID)
	if got := s.set().named(); !reflect.DeepEqual(got, info.Tiles) {
		t.Errorf("it came back on %v", got)
	}
	if p, _ := m.principalOn(s, "apps/a"); p.Deployment != "dev" {
		t.Errorf("its token there is bound to %q", p.Deployment)
	}
}

func severalIDs(rows []HistoryMeta) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r.ID)
	}
	return out
}

// Past sessions on several tiles: kept apart, listed for the first tile and,
// asked for, for the others; read by their person alone; resumed on the
// tiles they had — without the ones that are gone, which the session says —
// and left alone when one of them is deleted.
func TestSeveralHistory(t *testing.T) {
	r := newSeveralRig(t, "apps/x", "apps/a", "apps/b")
	m := r.m
	ana := terminalOn("ana", "apps/x", "apps/a", "apps/b")
	info := r.open(t, ana, AgentOpen{Tiles: []string{"apps/x", "apps/a", "apps/b"}})
	r.turn(t, info.ID, "hello")
	r.end(t, info.ID)
	if _, err := os.Stat(filepath.Join(r.root, "data", "agent-history", "ana", ".several", info.ID+".json")); err != nil {
		t.Fatal(err)
	}
	h := HistoryOf(ana)
	for _, c := range []struct {
		cwd     string
		several bool
		want    bool
	}{{"apps/x", false, true}, {"apps/a", false, false}, {"apps/a", true, true}, {"apps/b", true, true}, {"", false, true}} {
		if got := slices.Contains(severalIDs(m.ListHistoryOf(h, c.cwd, c.several, ana.CanTerminalTile)), info.ID); got != c.want {
			t.Errorf("cwd %q several %v: listed %v", c.cwd, c.several, got)
		}
	}
	meta, err := m.HistoryMeta(h, info.ID)
	if err != nil || !reflect.DeepEqual(meta.Tiles, info.Tiles) {
		t.Fatalf("%+v %v", meta, err)
	}
	tok := auth.Principal{Component: "apps/x", UserID: "ana", Via: "terminal", TermRef: "r", User: ana.User}
	viewed := ana
	viewed.Impersonator = "root"
	for who, p := range map[string]auth.Principal{"a terminal's token": tok, "view-as": viewed,
		"a page": {Component: "apps/x", UserID: "ana", Via: "frame", User: ana.User}} {
		if _, err := m.HistoryMeta(HistoryOf(p), info.ID); !errors.Is(err, ErrNoSession) {
			t.Errorf("%s reads it: %v", who, err)
		}
		if got := m.ListHistoryOf(HistoryOf(p), "", true, nil); len(got) != 0 {
			t.Errorf("%s lists it", who)
		}
	}
	// the last such session she started from its first tile — remembered, and after a restart of xbind read from there
	again := NewManager(r.root, nil)
	again.TileAt = m.TileAt
	for who, mg := range map[string]*Manager{"while it runs": m, "a new xbind": again} {
		if got := mg.LastTiles(ana, "apps/x"); !reflect.DeepEqual(got, info.Tiles) {
			t.Errorf("%s: the last set from apps/x: %v", who, got)
		}
		if got := mg.LastTiles(ana, "apps/a"); got != nil {
			t.Errorf("%s: the last set from apps/a: %v", who, got)
		}
		if got := mg.LastTiles(viewed, "apps/x"); got != nil {
			t.Errorf("%s: viewing as her: %v", who, got)
		}
	}
	// her level on one of them: not hers to read now
	if got := m.ListHistoryOf(h, "", true, terminalOn("ana", "apps/x", "apps/a").CanTerminalTile); len(got) != 0 {
		t.Errorf("listed without her level on one of its tiles")
	}

	// one of its tiles goes: the entry stays, and a resume leaves it out
	r.unregister("apps/b")
	if got := m.ListHistoryOf(h, "apps/a", true, ana.CanTerminalTile); len(got) != 1 {
		t.Fatalf("with one of its tiles gone %d are listed", len(got))
	}
	if !meta.Loadable {
		t.Fatal("the scripted agent can't reopen it")
	}
	back := r.open(t, ana, AgentOpen{Cwd: "apps/x", Resume: info.ID})
	if !reflect.DeepEqual(back.Tiles, []string{"apps/x", "apps/a"}) {
		t.Errorf("resumed on %v", back.Tiles)
	}
	evs, _, _, _ := m.AgentEvents(back.ID, 0)
	if !slices.ContainsFunc(evs, func(e agent.Event) bool {
		return e.Type == EvNotice && strings.Contains(string(e.Data), "apps/b is no longer there")
	}) {
		t.Error("it doesn't say which tile it goes on without")
	}
	r.turn(t, back.ID, "again")
	r.end(t, back.ID)
	if got := severalIDs(m.ListHistoryOf(h, "", false, nil)); !reflect.DeepEqual(got, []string{back.ID}) {
		t.Errorf("entries: %v, want the continued one", got)
	}
	// a resume on tiles she names: those
	third := r.open(t, ana, AgentOpen{Cwd: "apps/x", Resume: back.ID, Tiles: []string{"apps/x"}})
	if third.Tiles != nil {
		t.Errorf("resumed on the one tile she named: %v", third.Tiles)
	}
	// and one tile's level gone: refused, by name
	r.end(t, third.ID)
	fourth := r.open(t, ana, AgentOpen{Tiles: []string{"apps/x", "apps/a"}})
	r.turn(t, fourth.ID, "more")
	r.end(t, fourth.ID)
	if _, code, err := m.OpenAgentWith(terminalOn("ana", "apps/x"), AgentOpen{Cwd: "apps/x", Resume: fourth.ID}); code != 403 || err == nil || !strings.HasPrefix(err.Error(), "apps/a: ") {
		t.Errorf("a resume without her level on apps/a: %d %v", code, err)
	}
}

// Forty are kept, beside each tile's own twenty.
func TestSeveralHistoryKeepsForty(t *testing.T) {
	m := NewManager(t.TempDir(), nil)
	dir := m.severalHistoryDir("ana", "")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := range historyKeepSeveral + 3 {
		b, _ := json.Marshal(historyFile{Meta: HistoryMeta{ID: fmt.Sprintf("s%02d", i), Cwd: "apps/x", Tiles: []string{"apps/x", "apps/a"}, Ended: fmt.Sprintf("2026-01-01T00:%02d:00Z", i)}})
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("s%02d.json", i)), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m.pruneHistory(dir)
	left, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	if len(left) != 40 || filepath.Base(left[0]) != "s03.json" {
		t.Errorf("%d kept, the oldest %s", len(left), filepath.Base(left[0]))
	}
}

// With a tile that keeps each person's data apart among them, first or not,
// the transcript is the partition's: gone when that tile's partition is
// wiped, whichever way, and left when another tile's is.
func TestSeveralHistoryOfAPartition(t *testing.T) {
	for _, tiles := range [][]string{{"apps/p", "apps/u"}, {"apps/u", "apps/p"}} {
		h := &partHooks{on: map[string]bool{"apps/p": true}}
		r := newSeveralRig(t, "apps/p", "apps/u", "apps/q")
		m := r.m
		h.install(m)
		ana := terminalOn("ana", "apps/p", "apps/u", "apps/q")
		save := func() string {
			info := r.open(t, ana, AgentOpen{Tiles: tiles})
			r.turn(t, info.ID, "secret of a partition")
			r.end(t, info.ID)
			if _, err := os.Stat(filepath.Join(r.root, "data", "agent-history", ".partitions", "k-ana", ".several", info.ID+".json")); err != nil {
				t.Fatalf("%v: %v", tiles, err)
			}
			if got := severalIDs(m.ListHistoryOf(HistoryOf(ana), "apps/u", true, nil)); !slices.Contains(got, info.ID) {
				t.Errorf("%v: not listed for her", tiles)
			}
			return info.ID
		}
		kept := func(id string) bool {
			_, err := m.HistoryMeta(HistoryOf(ana), id)
			return err == nil
		}
		id := save()
		if _, err := m.WipePartitionKey("apps/q", "k-ana", false); err != nil || !kept(id) {
			t.Errorf("%v: a wipe of another tile's partition took it (%v)", tiles, err)
		}
		if w, err := m.WipePartitionKey("apps/p", "k-ana", true); err != nil || w.Histories != 1 || !kept(id) {
			t.Errorf("%v: the dry count: %+v %v", tiles, w, err)
		}
		if w, err := m.WipePartitionKey("apps/p", "k-ana", false); err != nil || w.Histories != 1 || kept(id) {
			t.Errorf("%v: her partition reset: %+v %v, kept %v", tiles, w, err, kept(id))
		}
		id = save()
		if w, err := m.WipePartitionTile("apps/p", false); err != nil || w.Histories != 1 || !slices.Contains(w.Keys, "k-ana") || kept(id) {
			t.Errorf("%v: the tile's mode switch: %+v %v, kept %v", tiles, w, err, kept(id))
		}
		id = save()
		if _, err := m.WipePartitionKey("", "k-ana", false); err != nil || kept(id) {
			t.Errorf("%v: every partition of hers: kept %v, %v", tiles, kept(id), err)
		}
		left, _ := filepath.Glob(filepath.Join(r.root, "data", "agent-history", ".partitions", "*", ".several", "*"))
		if len(left) != 0 {
			t.Errorf("%v: left behind: %v", tiles, left)
		}
	}
}

// A restart takes the tiles it has from here on — and is refused with the
// session running where one of them can't be.
func TestSeveralRestart(t *testing.T) {
	r := newSeveralRig(t, "apps/x", "apps/a", "apps/b")
	m := r.m
	ana := terminalOn("ana", "apps/x", "apps/a")
	info := r.open(t, ana, AgentOpen{Tiles: []string{"apps/x"}})
	r.turn(t, info.ID, "hello")
	if info.Tiles != nil {
		t.Fatalf("one tile says tiles: %v", info.Tiles)
	}
	for _, tiles := range [][]string{{"apps/x", "apps/b"}, {"apps/x", "xbin/wsagent"}, {"apps/x", "apps/nope"}} {
		if _, _, code, err := m.RestartAgentWith(ana, info.ID, AgentRestart{API: true, Tiles: tiles}); err == nil || code < 400 {
			t.Errorf("a restart onto %v: %d %v", tiles, code, err)
		}
		if !alive(m, info.ID) {
			t.Fatalf("a refused restart onto %v ended the session", tiles)
		}
	}
	more, resumed, code, err := m.RestartAgentWith(ana, info.ID, AgentRestart{API: true, Tiles: []string{"apps/a"}})
	if err != nil || !resumed || !reflect.DeepEqual(more.Tiles, []string{"apps/x", "apps/a"}) {
		t.Fatalf("one tile more: %+v resumed %v %d %v", more.Tiles, resumed, code, err)
	}
	r.up(t, more.ID)
	same, _, _, err := m.RestartAgentWith(ana, more.ID, AgentRestart{API: true})
	if err != nil || !reflect.DeepEqual(same.Tiles, more.Tiles) {
		t.Fatalf("a restart that names none: %v %v", same.Tiles, err)
	}
	r.up(t, same.ID)
	r.unregister("apps/a")
	less, _, _, err := m.RestartAgentWith(ana, same.ID, AgentRestart{API: true})
	if err != nil || less.Tiles != nil {
		t.Fatalf("with its other tile gone: %v %v", less.Tiles, err)
	}
}

// A restart by the terminal that opened the session goes on with its
// conversation, though no terminal's token reads a past session on several
// tiles; and what such a terminal opens counts once, whichever of its tokens
// it used.
func TestSeveralRestartByItsTerminal(t *testing.T) {
	r := newSeveralRig(t, "apps/x", "apps/a")
	m := r.m
	shell := fakeSession(t, m, ownerHomeKey, "apps/x") // (the root token's: every tile is its to open)
	m.mu.Lock()
	shell.token, shell.others = r.toks.MintTerminal("apps/x", ""), []otherTile{{tile: "apps/a", token: r.toks.MintTerminal("apps/a", "")}}
	m.mu.Unlock()
	var as []auth.Principal
	for _, tok := range shell.tokens() {
		p, _ := r.toks.TerminalPrincipal(tok)
		as = append(as, p)
	}
	info := r.open(t, as[0], AgentOpen{Tiles: []string{"apps/x", "apps/a"}})
	r.turn(t, info.ID, "hello")
	next, resumed, code, err := m.RestartAgentWith(as[1], info.ID, AgentRestart{API: true})
	if err != nil || !resumed || len(next.Tiles) != 2 {
		t.Fatalf("resumed %v on %v: %d %v", resumed, next.Tiles, code, err)
	}
	r.up(t, next.ID)
	lim := newFakeLimits()
	lim.change(func(f *sesslimits.File) { f.Workspace.PerPerson = &sesslimits.Setting{Value: 2} })
	m.SessionLimits = lim
	for _, p := range as { // one is open already: the most this terminal may have
		var met *TokenLimitError
		if _, err := m.admitTokenOpen(p, nil); !errors.As(err, &met) || !met.Live {
			t.Errorf("%s's token has a share of its own: %v", p.Component, err)
		}
	}
}

// An agent session holds all of its tiles, each with the reference of its
// own token, and lets go of all in one word.
func TestSeveralHolds(t *testing.T) {
	r := newSeveralRig(t, "apps/x", "apps/a")
	type call struct {
		id    string
		tiles []HeldTile
		on    bool
	}
	calls := make(chan call, 16)
	r.m.TurnHold = func(id string, tiles []HeldTile, on bool) { calls <- call{id, tiles, on} }
	info := r.open(t, terminalOn("ana", "apps/x", "apps/a"), AgentOpen{Tiles: []string{"apps/x", "apps/a"}})
	r.turn(t, info.ID, "hello")
	s := r.session(info.ID)
	want := []HeldTile{{"apps/x", auth.TerminalRef(s.tokenOn("apps/x"))}, {"apps/a", auth.TerminalRef(s.tokenOn("apps/a"))}}
	for _, on := range []bool{true, false} {
		if c := <-calls; c.id != info.ID || c.on != on || !reflect.DeepEqual(c.tiles, want) || want[1].Ref == "" {
			t.Errorf("told %+v, want %v %+v", c, on, want)
		}
	}
}

// A sub-agent has its parent's tiles.
func TestSeveralSubagent(t *testing.T) {
	r := newSubRig(t)
	r.m.LLM = &setLLM{fakeLLM: r.llm}
	if err := os.MkdirAll(filepath.Join(r.root, "apps", "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	info, code, err := r.m.OpenAgentWith(auth.Principal{Owner: true}, AgentOpen{Cwd: "apps/x", Provider: sdkacp.XbinAgentID, Tiles: []string{"apps/x", "apps/a"}})
	if err != nil {
		t.Fatal(code, err)
	}
	r.idle(t, info.ID)
	v, err := r.m.SubSpawn(info.ID, SubSpawnReq{Task: "say hello", Harness: "fake", Prefs: SubPrefs{On: true}})
	if err != nil {
		t.Fatal(err)
	}
	child, _ := r.m.Info(v.ID)
	if !reflect.DeepEqual(child.Tiles, []string{"apps/x", "apps/a"}) {
		t.Errorf("a sub-agent on %v of a session on %v", child.Tiles, info.Tiles)
	}
}

// XBIN_TILES and git's settings of a session on several tiles, each its
// own; a session on one has neither, and the environment it always had
// (TestSessionEnvZeroState).
func TestSeveralEnv(t *testing.T) {
	root := t.TempDir()
	m := NewManager(root, func() []string { return []string{"XBIN_URL=http://127.0.0.1:8642"} })
	m.HasDeploymentRecord = func(tile string) bool { return tile != "apps/plain" }
	o := openOpts{tile: "apps/x", others: []otherTile{{tile: "apps/a[1]", token: "TA"}, {tile: "apps/off"}, {tile: "apps/plain", token: "TP"}}}
	env := m.sessionEnv("apps/x", false, "/home/ana", "TX", o)
	kit := severalKit{}
	got, binds, err := kit.outfit(m, o, "apps/x", "TX", env, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer kit.drop()
	val := map[string]string{}
	for _, e := range got {
		k, v, _ := strings.Cut(e, "=")
		if _, twice := val[k]; twice {
			t.Errorf("%s is set twice", k)
		}
		val[k] = v
	}
	var by map[string]string
	if json.Unmarshal([]byte(val["XBIN_TILES"]), &by) != nil || !reflect.DeepEqual(by, map[string]string{"apps/x": "TX", "apps/a[1]": "TA", "apps/off": "", "apps/plain": "TP"}) {
		t.Errorf("XBIN_TILES=%s", val["XBIN_TILES"])
	}
	if val["XBIN_COMPONENT"] != "apps/x" || val["XBIN_TOKEN"] != "TX" {
		t.Errorf("the first tile's: %s %s", val["XBIN_COMPONENT"], val["XBIN_TOKEN"])
	}
	var pairs []string
	for i := 0; ; i++ {
		k, ok := val[fmt.Sprintf("GIT_CONFIG_KEY_%d", i)]
		if !ok {
			if val["GIT_CONFIG_COUNT"] != fmt.Sprint(i) {
				t.Errorf("GIT_CONFIG_COUNT=%s of %d", val["GIT_CONFIG_COUNT"], i)
			}
			break
		}
		pairs = append(pairs, k+" = "+val[fmt.Sprintf("GIT_CONFIG_VALUE_%d", i)])
	}
	at := "http://127.0.0.1:8642/"
	want := []string{
		"url." + at + ".insteadOf = http://xbin/",
		"http." + at + ".extraHeader = Authorization: Bearer TX",
		"http." + at + "api/xbin/checkpoints/apps/x.git.extraHeader = ",
		"http." + at + "api/xbin/checkpoints/apps/x.git.extraHeader = Authorization: Bearer TX",
		"includeIf.gitdir:" + root + "/apps/x/.git.path = /opt/xbin/git/0.gitconfig",
		"includeIf.gitdir:" + root + "/apps/x/.git/.path = /opt/xbin/git/0.gitconfig",
		"http." + at + "api/xbin/checkpoints/apps/a%5B1%5D.git.extraHeader = ",
		"http." + at + "api/xbin/checkpoints/apps/a%5B1%5D.git.extraHeader = Authorization: Bearer TA",
		"includeIf.gitdir:" + root + `/apps/a\[1]/.git.path = /opt/xbin/git/1.gitconfig`,
		"includeIf.gitdir:" + root + `/apps/a\[1]/.git/.path = /opt/xbin/git/1.gitconfig`,
		"http." + at + "api/xbin/checkpoints/apps/plain.git.extraHeader = ",
		"http." + at + "api/xbin/checkpoints/apps/plain.git.extraHeader = Authorization: Bearer TP",
	}
	if !reflect.DeepEqual(pairs, want) {
		t.Errorf("git's settings:\n%s\nwant\n%s", strings.Join(pairs, "\n"), strings.Join(want, "\n"))
	}
	if len(binds) != 1 || binds[0].Dst != gitFilesPath || !binds[0].RO {
		t.Errorf("binds: %+v", binds)
	}
	kit.drop()
	if left, _ := filepath.Glob(filepath.Join(root, ".xbin", "term", "*")); len(left) != 0 {
		t.Errorf("left on the host: %v", left)
	}
	one := openOpts{tile: "apps/x"}
	env = m.sessionEnv("apps/x", false, "/home/ana", "TX", one)
	if same, _, _ := (&severalKit{}).outfit(m, one, "apps/x", "TX", slices.Clone(env), nil); !reflect.DeepEqual(same, env) {
		t.Errorf("one tile's environment changed:\n%v", same)
	}
}

// Every tile is bound read-write at its own path, none by a parent, and
// nothing masks or covers it again; a tile inside another that isn't of the
// session stays what it was.
func TestSeveralBinds(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"apps/x", "apps/a", "apps/b/sub", "apps/r"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	readable := []string{"apps/x", "apps/a", "apps/b", "apps/b/sub", "apps/r"}
	view := filepath.Join(root, ".xbin", "term", "view-1")
	for name, binds := range map[string][]string{
		"admin":  writable(scopedBindsHome(root, "apps/x", "apps/x", nil, nil, []string{"apps/r", "apps"}, "apps/a", "apps/b")),
		"member": writable(scopedBindsViewHome(root, "apps/x", "apps/x", nil, view, readable, nil, "apps/a", "apps/b")),
	} {
		var rel []string
		for _, b := range binds {
			rel = append(rel, strings.TrimPrefix(b, root+"/"))
		}
		if !reflect.DeepEqual(rel, []string{"apps/x", "apps/a", "apps/b"}) {
			t.Errorf("%s: writable %v", name, rel)
		}
	}
	for _, b := range scopedBindsHome(root, "apps/x", "apps/x", nil, nil, []string{"apps/r", "apps", "apps/b/sub"}, "apps/a", "apps/b") {
		if b.Mask && (strings.HasSuffix(b.Dst, "/apps") || strings.HasSuffix(b.Dst, "/sub")) {
			t.Errorf("a mask covers a tile of the session's: %s", b.Dst)
		}
	}
	for _, b := range scopedBindsViewHome(root, "apps/x", "apps/x", nil, view, readable, nil, "apps/a", "apps/b") {
		if b.RO && (b.Sub == "apps/a" || b.Sub == "apps/b") {
			t.Errorf("%s is bound read-only as well", b.Sub)
		}
	}
}

// An attached terminal's socket closes once its person lost any of its
// tiles; one that is gone is no reason.
func TestSeveralStillAt(t *testing.T) {
	r := newSeveralRig(t, "apps/x", "apps/a")
	q := map[string][]string{"cwd": {"apps/x"}, "tiles": {"apps/a", "apps/gone"}}
	if !r.m.StillAt(q, terminalOn("ana", "apps/x", "apps/a")) {
		t.Error("she has them both")
	}
	if r.m.StillAt(q, terminalOn("ana", "apps/x")) {
		t.Error("she lost apps/a")
	}
}

// A terminal's dial that asks first which home gets the question for every
// tile that needs an answer, and starts nothing.
func TestSeveralHomeAskedAtADial(t *testing.T) {
	m, tiles, _ := homeRig(t)
	tiles.set("apps/mine", func(x *homeTile) { x.owner = "user:alice" })
	tiles.set("apps/bob", func(x *homeTile) { x.owner = "user:bob" })
	tiles.set("apps/org", func(x *homeTile) { x.owner = "org:acme" })
	alice := person("alice")
	alice.User.Tiles = map[string]string{"apps/*": users.LevelTerminal}
	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/ws/term?cwd=apps/mine&tiles=apps/bob&tiles=apps/org&home=ask", nil)
	m.ServeWS(w, req.WithContext(auth.WithPrincipal(req.Context(), alice)))
	var out struct {
		NeedsHome *struct {
			Tile  string
			Tiles []SigninTrust
		}
	}
	if w.Code != http.StatusConflict || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.NeedsHome == nil || len(out.NeedsHome.Tiles) != 2 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if len(m.List()) != 0 {
		t.Error("it started all the same")
	}
}

// writable are the paths of binds that can be written.
func writable(binds []sandbox.Bind) []string {
	var out []string
	for _, b := range binds {
		if !b.RO && !b.Mask {
			out = append(out, b.Dst)
		}
	}
	return out
}

// leafCgroup records the leaves a session is put in.
type leafCgroup struct{ calls []string }

func (c *leafCgroup) Add(name string, _ int) { c.calls = append(c.calls, "one") }
func (c *leafCgroup) AddTimes(name string, _, times int) {
	c.calls = append(c.calls, fmt.Sprintf("times %d", times))
}
func (c *leafCgroup) AddMem(name string, _ int, memMax int64) { c.calls = append(c.calls, "vm") }
func (c *leafCgroup) Remove(string)                           {}

// A member's session has the memory cap of as many tiles as it is on, four
// at most; an admin's has none, as ever.
func TestSeveralMemoryCap(t *testing.T) {
	m := NewManager(t.TempDir(), nil)
	for n, want := range map[int]string{1: "one", 2: "times 2", 4: "times 4", 9: "times 4"} {
		c := &leafCgroup{}
		m.Cgroup = c
		o := openOpts{restricted: true}
		for i := range n - 1 {
			o.others = append(o.others, otherTile{tile: fmt.Sprint("apps/", i)})
		}
		m.startLeaf(o, "s", &os.Process{Pid: 1})
		if !reflect.DeepEqual(c.calls, []string{want}) {
			t.Errorf("%d tiles: %v, want %s", n, c.calls, want)
		}
		if o.restricted = false; m.startLeaf(o, "s", &os.Process{Pid: 1}) != "" {
			t.Errorf("%d tiles: an unrestricted session got a leaf", n)
		}
	}
}
