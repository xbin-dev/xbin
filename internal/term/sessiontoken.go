package term

// sessiontoken.go — what a session's own terminal token may open (`bx
// agent` in a terminal: POST /term/sessions, …/restart with the shell's
// XBIN_TOKEN). Such a token opens agent sessions on its own tile while its
// person has terminal level there (auth.CanTerminalTileVia), never as an
// admin (the token is the tile's element principal: the session is
// restricted, host networking is not offered, only the tile owner's network
// sets are), never with its person's saved sign-in (signinPerson), and an
// agent session's own token opens nothing (the server's agentDriven). What
// is decided here: the new session has no more than the session the token
// was minted for — its minter — has:
//
//   - its home: the person's real home only when the minter has it
//     (homePlanFor, D255);
//   - its network: the minter's scope is the default (not the person's,
//     which may be wider), and a scope the minter doesn't reach is not
//     given — the minter's own instead (minterNet);
//   - its GPUs: none the minter doesn't have (capToMinter);
//
// and one minter has at most TokenLiveMax sessions open through its token
// at a time, opening at most TokenOpensPerMinute a minute (admitTokenOpen)
// — both of its person's limit in the workspace (D320, sesslimit.go).
// A person's own credential (a browser or app session, the root token)
// opens with the person's own pickers and none of these limits; nor do
// xbind's own restarts (a protected primary's, target.go).
//
// Not decided here, and so not the minter's: the target deployment (the
// default, or the one named — `bx agent run --deployment`, D127p), VM or
// not (vm.go), the directory within the tile, the LLM connector's key (one
// of the session's own, llmhook.go).

import (
	"cmp"
	"crypto/subtle"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
)

// The limits on the agent sessions one session's token opens: live at a
// time, and opened a minute — both of limit, its person's limit in the
// workspace (D320: their own, else the workspace's for each person; 32 by
// default), so raising a person's limit raises what their scripts may
// open and lowering it lowers it. Neither refuses what the person's limit
// allows: the terminal whose token it is counts among their sessions, so
// the live cap is every other one — the limit is the token's own, said in
// the token's terms, not a smaller share. The per-minute limit lets a
// script start all of those at once and no more, so sessions cannot be
// opened and ended in a loop, each a sandbox to build. `bx agent run`
// opens one session per command.
func TokenLiveMax(limit int) int        { return max(limit-1, 0) }
func TokenOpensPerMinute(limit int) int { return max(limit, 1) }

// TokenLimitError is an open refused at a session token's limits (429).
// Retry is when one more open would pass the per-minute limit (0 for the
// live cap: that waits on a session ending); Max is the limit it met.
type TokenLimitError struct {
	Live  bool
	Retry time.Duration
	Max   int
}

func (e *TokenLimitError) Error() string {
	if e.Live {
		return fmt.Sprintf("this terminal has %d agent sessions open that it started, the most one terminal may have at a time: end one first (bx agent ls, bx agent stop <id>) — sessions started from xbin on the web or the app don't count", e.Max)
	}
	return fmt.Sprintf("this terminal started %d agent sessions in the last minute, the most one terminal may start a minute: try again in %d s", e.Max, e.RetrySeconds())
}

// RetrySeconds is Retry in whole seconds, rounded up (at least 1): the
// answer's Retry-After.
func (e *TokenLimitError) RetrySeconds() int {
	return max(1, int((e.Retry+time.Second-1)/time.Second))
}

// errMinterGone is an open with a session token whose session is gone (it
// ended a moment ago: its token is revoked right after).
var errMinterGone = errors.New("the terminal this token belongs to has ended: open the session from a live terminal, or from xbin on the web")

// tokenLimitCode is the HTTP status of admitTokenOpen's refusal.
func tokenLimitCode(err error) int {
	var lim *TokenLimitError
	if errors.As(err, &lim) {
		return 429
	}
	return 403
}

// sessionToken reports a session's own terminal token: a terminal's (or an
// agent sandbox's) XBIN_TOKEN, on its tile.
func sessionToken(p auth.Principal) bool { return p.Via == "terminal" && p.Component != "" }

// minterOf is the live session whose terminal token p carries (p.TermRef):
// the terminal `bx agent` runs in. nil for anyone but a session's token,
// and for a token whose session is gone.
func (m *Manager) minterOf(p auth.Principal) *Session {
	if !sessionToken(p) || p.TermRef == "" {
		return nil
	}
	for _, s := range m.sorted() {
		if s.hasRef(p.TermRef) {
			return s
		}
	}
	return nil
}

// AgentToken reports whether tok is a live agent session's own terminal
// token — the XBIN_TOKEN its sandbox holds, or one of them, where the
// session is on several tiles. The server keeps such a token from opening
// or driving any agent session: per session only, an agent would open a
// sibling (in a bypass mode, with wider pickers) and have the two answer
// each other's permission requests and restart each other. A shell's token
// is not an agent's.
func (m *Manager) AgentToken(tok string) bool {
	if tok == "" {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.sessions {
		if s.kind == KindAgent && slices.ContainsFunc(s.tokens(), func(t string) bool {
			return subtle.ConstantTimeCompare([]byte(t), []byte(tok)) == 1
		}) {
			return true
		}
	}
	return false
}

// tokenCeiling is what a new session p opens may have at most (nil: p is
// no session's token — a person's own pickers). A session's token: its
// minter; a restart of replaces, when the minter is gone (xbind's own
// restart, as the person who opened it, target.go), that session — it was
// capped so when it opened. Otherwise errMinterGone (403).
func (m *Manager) tokenCeiling(p auth.Principal, replaces *Session) (*Session, error) {
	if !sessionToken(p) {
		return nil, nil
	}
	if s := m.minterOf(p); s != nil {
		return s, nil
	}
	if replaces != nil {
		return replaces, nil
	}
	return nil, errMinterGone
}

// capToMinter narrows o — the options a session's token asked for, already
// clamped to its person's grants (openOptsFor) — to what ceil, the session
// it was minted for, has. asked is the network scope the request named ("":
// none).
func (m *Manager) capToMinter(p auth.Principal, o *openOpts, asked string, ceil *Session) {
	got := minterNet(p, o, asked, ceil)
	if ceil.several() {
		got = m.minterNetSeveral(p, o, asked, ceil) // a scope's id may mean another network on another tile (severalopen.go)
	}
	if got != o.net {
		o.net = got
		o.netHost, o.netRules, o.label = resolveNet(got, o.netGrant)
		o.netNote = ""
		if asked != "" && asked != got {
			o.netNote = "a session opened from a terminal gets no wider network than that terminal's (" + ceil.Label + ") — running as " + o.label
		}
	}
	if !gpuWithin(o.gpu, ceil.gpu) {
		o.gpu = "" // no GPU the minter doesn't have
	}
}

// minterNet is the network scope of a session a session's token opens:
// the scope asked for, as its person's grants clamp it, when that is within
// the minter's; else the minter's own scope — the default, not the
// person's, which may be wider — while its person may still have it; else
// the person's default where the minter's reaches it (an admin's shell on
// the host's network: a token is never given that one); else offline.
func minterNet(p auth.Principal, o *openOpts, asked string, ceil *Session) string {
	pick := func(scope string) (string, bool) {
		_, got := clampTermScopes(p, o.api, scope, o.netGrant)
		return got, netWithin(got, ceil.Net, o.netGrant)
	}
	if asked != "" {
		if got, ok := pick(asked); ok {
			return got
		}
	}
	if got, ok := pick(ceil.Net); ok && got == ceil.Net {
		return got
	}
	if got, ok := pick(""); ok {
		return got
	}
	return NetNone
}

// netWithin reports whether network scope got reaches nothing ceil
// doesn't: the same scope, offline, anything under the host's own network
// stack — or one of the tile owner's network sets under the owner's scope
// (for anyone but a workspace admin, and a session's token is never one,
// the pickable sets are the owner's, each a narrowing of its scope:
// broker.termNetSets).
func netWithin(got, ceil string, g TermNet) bool {
	switch {
	case got == ceil, got == NetNone, ceil == NetHost:
		return true
	case g.OrgOK && ceil == g.ownerScope():
		n, ok := strings.CutPrefix(got, ScopeSetPrefix)
		return ok && g.findSet(n) != nil
	}
	return false
}

// gpuWithin reports whether GPU pick got binds nothing ceil doesn't: none,
// the same pick, or anything under "all".
func gpuWithin(got, ceil string) bool {
	return got == "" || got == "none" || got == ceil || ceil == "all"
}

// tokenOpens is the state of the limits on what session tokens open: the
// opens in flight and the last minute's open times, per token (its TermRef).
type tokenOpens struct {
	mu       sync.Mutex
	inflight map[string]int
	recent   map[string][]time.Time
	now      func() time.Time // tests; nil: time.Now
}

// admitTokenOpen counts one more open by p against its token's limits —
// replaces: the session a restart ends first (it doesn't count as open). →
// the release to call once the open is done (it then counts as live, or
// not at all); a *TokenLimitError past a limit. Anyone but a session's
// token passes.
func (m *Manager) admitTokenOpen(p auth.Principal, replaces *Session) (release func(), err error) {
	if !sessionToken(p) {
		return func() {}, nil
	}
	ref := p.TermRef
	if ref == "" {
		return nil, errMinterGone
	}
	if s := m.minterOf(p); s != nil {
		ref = s.openRef() // a session on several tiles has several tokens, and one share of the limits
	}
	limit := m.personLimit(p) // (before any lock: the broker's answer takes the users store's)
	liveMax, perMinute := TokenLiveMax(limit), TokenOpensPerMinute(limit)
	t := &m.opens
	t.mu.Lock() // (before m.mu, never after: release takes only this one)
	defer t.mu.Unlock()
	live := 0
	m.mu.Lock()
	for _, s := range m.sessions {
		if s.byToken == ref && s != replaces {
			live++
		}
	}
	m.mu.Unlock()
	if live+t.inflight[ref] >= liveMax {
		return nil, &TokenLimitError{Live: true, Max: liveMax}
	}
	now := time.Now()
	if t.now != nil {
		now = t.now()
	}
	for k, at := range t.recent { // the last minute's, of every token: a token whose session ended goes
		i := 0
		for i < len(at) && now.Sub(at[i]) >= time.Minute {
			i++
		}
		if i == len(at) {
			delete(t.recent, k)
		} else {
			t.recent[k] = at[i:]
		}
	}
	if at := t.recent[ref]; len(at) >= perMinute {
		return nil, &TokenLimitError{Retry: at[0].Add(time.Minute).Sub(now), Max: perMinute}
	}
	if t.recent == nil {
		t.recent, t.inflight = map[string][]time.Time{}, map[string]int{}
	}
	t.recent[ref] = append(t.recent[ref], now)
	t.inflight[ref]++
	var once sync.Once
	return func() {
		once.Do(func() {
			t.mu.Lock()
			if t.inflight[ref]--; t.inflight[ref] <= 0 {
				delete(t.inflight, ref)
			}
			t.mu.Unlock()
		})
	}, nil
}

// agentOpts is the sandbox of an agent session p opens on tile: its
// person's pickers, clamped to their grants (openOptsFor), its home — kept
// on the tile's fresh home when it restarts or resumes a session that ran
// on it (resumedFresh) — and, opened with a session's own token, no more
// than ceil, the session the token was minted for, has (sessiontoken.go).
func (m *Manager) agentOpts(p auth.Principal, tile string, a AgentOpen, resumedFresh bool, ceil *Session, others ...string) openOpts {
	o := m.openOptsFor(p, tile, a.Cwd, normalizeNet(a.Net), a.GPU, !a.NoAPI, others...)
	o.kind, o.vm, o.sub = KindAgent, a.VM, a.sub
	o.origin = cmp.Or(p.Agent, a.origin) // a delegate's open; a restart keeps its session's (delegate.go)
	if keepsHome(a.home) || resumedFresh {
		// it restarts, or resumes, a session that ran on this tile's fresh
		// home (or D245's copy, which became it): it stays there (its
		// agent's own session files are there), whatever the rule says now
		// — never the other way (home.go)
		m.setHome(p, &o, m.homePlanOn(p, tile, others, true))
	}
	if ceil != nil {
		m.capToMinter(p, &o, normalizeNet(a.Net), ceil)
		if o.byToken = p.TermRef; ceil.hasRef(p.TermRef) {
			o.byToken = ceil.openRef() // one for the session, whichever of its tokens opened this one
		}
	}
	return o
}
