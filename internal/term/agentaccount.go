package term

// agentaccount.go — the account a person's coding agent runs on and that
// account's plan usage, as the running adapter reports them over ACP
// (sdk/acp accountclient.go: auth/status, quota/status, their updates, a
// turn's -32003). xbind calls no provider and reads no credential file to
// learn either: it keeps what its sessions' adapters already say (D360).
//
// What is kept: per person and per sign-in source — a saved sign-in (by
// its id) or the CLI's own login in a home (per harness; a tile's fresh
// home apart from the real one) — the last snapshot: the account (label,
// name, email, organisation, plan, as the adapter said), the meters, a
// used-up plan, and when each was seen. Never for the workspace's LLM
// connector (no plan). In memory only — gone at a restart; never logged,
// never an event of a session (whose events others may read): the
// Manager hands each change to OnAccount, which the server sends to the
// person's own sockets alone, and AccountsOf/AccountOf answer the
// person's own route (server/agentusage.go).

import (
	"sort"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// Where an AccountSnapshot's account comes from (AccountSnapshot.Source).
const (
	AccountSaved = "saved" // a saved sign-in of the person's
	AccountHome  = "home"  // the CLI's own login in a home of theirs
)

// AccountSnapshot is the last a person's coding agents said of one sign-in
// source's account and plan usage. Times are Unix milliseconds.
type AccountSnapshot struct {
	Key     string `json:"key"`              // "saved:<id>" | "home:<harness>" | "home:<harness>:tile:<id>"
	Harness string `json:"harness"`          // the coding agent
	Source  string `json:"source"`           // saved | home
	Signin  string `json:"signin,omitempty"` // saved: the sign-in's id
	Tile    string `json:"tile,omitempty"`   // a tile's fresh home: the tile its session ran on
	// State and Account: the agent's sign-in state and the account it uses
	// (nil: it named none — signed out, or nothing said yet).
	State     string          `json:"state,omitempty"`
	Account   *sdkacp.Account `json:"account,omitempty"`
	AccountAt int64           `json:"accountAt,omitempty"`
	// Quota: the last snapshot of its plan usage (no pools: none known —
	// a key has none; claude-agent-acp says none before a turn ran).
	Quota   *sdkacp.QuotaStatus `json:"quota,omitempty"`
	QuotaAt int64               `json:"quotaAt,omitempty"`
	// Exceeded: a turn the plan's limit refused, until a later snapshot
	// shows nothing used up or its reset time has passed.
	Exceeded   *sdkacp.QuotaExceeded `json:"exceeded,omitempty"`
	ExceededAt int64                 `json:"exceededAt,omitempty"`
}

// maxAccountKeys bounds one person's snapshots (eight saved sign-ins per
// harness, a home login per harness and per fresh home).
const maxAccountKeys = 64

// accountBook is the Manager's: person (home key) → source key → snapshot.
type accountBook struct {
	mu sync.Mutex
	by map[string]map[string]*AccountSnapshot
}

// accountKey is where a report of s's goes: the person (their home key)
// and the snapshot it updates (its key, harness, source). ok false: kept
// nowhere — the connector serves the session, or its sign-in isn't
// settled yet (the host's hello names it before the agent can answer
// initialize), or this manager keeps no sign-ins.
func (s *Session) accountKey() (person string, snap AccountSnapshot, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ss := s.sig()
	if ss == nil || s.agent == nil {
		return "", AccountSnapshot{}, false
	}
	harness := s.agent.provider.ID
	switch ss.view.Source {
	case "", SigninConnector:
		return "", AccountSnapshot{}, false
	case SigninSaved:
		if ss.id == "" {
			return "", AccountSnapshot{}, false
		}
		return HomeKeyOf(ss.user), AccountSnapshot{Key: AccountSaved + ":" + ss.id, Harness: harness, Source: AccountSaved, Signin: ss.id}, true
	}
	return s.homeKey, s.homeAccount(harness), true
}

// homeAccount is the snapshot the CLI's own login in the home s mounts
// reports into. s.mu held.
func (s *Session) homeAccount(harness string) AccountSnapshot {
	snap := AccountSnapshot{Key: AccountHome + ":" + harness, Harness: harness, Source: AccountHome}
	if pl := s.home.plan; pl.guarded && pl.mode == HomeFresh && pl.src.ID != "" { // a tile's fresh home: another login (signinhome.go)
		snap.Key += ":tile:" + pl.src.ID
		snap.Tile = s.tile
	}
	return snap
}

// accountReport is the session's driver's Account hook: the report goes
// into its person's snapshot, and the change to OnAccount.
func (s *Session) accountReport(m *Manager, r sdkacp.AccountReport) {
	person, at, ok := s.accountKey()
	if !ok {
		return
	}
	m.NoteAccount(person, at, r)
}

// apply puts r into person's snapshot at's key and answers a copy of it.
func (b *accountBook) apply(person string, at AccountSnapshot, r sdkacp.AccountReport, now time.Time) AccountSnapshot {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.by == nil {
		b.by = map[string]map[string]*AccountSnapshot{}
	}
	mine := b.by[person]
	if mine == nil {
		mine = map[string]*AccountSnapshot{}
		b.by[person] = mine
	}
	snap := mine[at.Key]
	if snap == nil {
		if len(mine) >= maxAccountKeys {
			evictOldest(mine)
		}
		snap = &at
		mine[at.Key] = snap
	}
	snap.Tile = at.Tile
	ms := now.UnixMilli()
	switch {
	case r.Status != nil:
		snap.State, snap.Account, snap.AccountAt = r.Status.State, nil, ms
		if a := r.Status.Primary(); a != nil && r.Status.State != "unauthenticated" {
			cp := *a
			snap.Account = &cp
		}
	case r.Quota != nil:
		q := *r.Quota
		snap.Quota, snap.QuotaAt = &q, ms
		if snap.Exceeded != nil && !usedUp(q) {
			snap.Exceeded, snap.ExceededAt = nil, 0 // the limit reset: the next turn ran
		}
	case r.Exceeded != nil:
		e := *r.Exceeded
		snap.Exceeded, snap.ExceededAt = &e, ms
	}
	return copySnapshot(snap, now)
}

// usedUp: a pool of q is exhausted or a meter exceeded.
func usedUp(q sdkacp.QuotaStatus) bool {
	for _, p := range q.Pools {
		if p.State == "exhausted" {
			return true
		}
		for _, m := range p.Meters {
			if m.Status == "exceeded" {
				return true
			}
		}
	}
	return false
}

func evictOldest(mine map[string]*AccountSnapshot) {
	oldest, at := "", int64(-1)
	for k, s := range mine {
		seen := max(s.AccountAt, s.QuotaAt, s.ExceededAt)
		if at < 0 || seen < at {
			oldest, at = k, seen
		}
	}
	delete(mine, oldest)
}

// copySnapshot is s as a reader gets it: a used-up plan whose reset time
// has passed is no longer said.
func copySnapshot(s *AccountSnapshot, now time.Time) AccountSnapshot {
	out := *s
	if out.Exceeded != nil && out.Exceeded.ResetsAt != "" {
		if t, err := time.Parse(time.RFC3339, out.Exceeded.ResetsAt); err == nil && !now.Before(t) {
			out.Exceeded, out.ExceededAt = nil, 0
		}
	}
	return out
}

// AccountsOf is every snapshot person (a home key) has, by key.
func (m *Manager) AccountsOf(person string) []AccountSnapshot {
	m.accounts.mu.Lock()
	defer m.accounts.mu.Unlock()
	out := []AccountSnapshot{}
	now := time.Now()
	for _, s := range m.accounts.by[person] {
		out = append(out, copySnapshot(s, now))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// AccountOf is the snapshot live session id reports into, when it is
// person's own session: its key (key "" — not theirs, no such session, or
// none kept for it, as for the connector) and the snapshot (nil: nothing
// said yet).
func (m *Manager) AccountOf(person, id string) (key string, snap *AccountSnapshot) {
	m.mu.Lock()
	s := m.sessions[id]
	m.mu.Unlock()
	if s == nil || s.kind != KindAgent {
		return "", nil
	}
	who, at, ok := s.accountKey()
	if !ok || who != person {
		return "", nil
	}
	m.accounts.mu.Lock()
	defer m.accounts.mu.Unlock()
	if got := m.accounts.by[person][at.Key]; got != nil {
		cp := copySnapshot(got, time.Now())
		return at.Key, &cp
	}
	return at.Key, nil
}

// accountHook is the Account option of a session's driver.
func (s *Session) accountHook(m *Manager) func(agent.Config, sdkacp.AccountReport) {
	return func(_ agent.Config, r sdkacp.AccountReport) { s.accountReport(m, r) }
}

// NoteAccount puts a report into person's snapshot at at.Key and tells
// OnAccount, as a session's driver does (tests set it too).
func (m *Manager) NoteAccount(person string, at AccountSnapshot, r sdkacp.AccountReport) AccountSnapshot {
	snap := m.accounts.apply(person, at, r, time.Now())
	if m.OnAccount != nil {
		m.OnAccount(person, snap)
	}
	return snap
}
