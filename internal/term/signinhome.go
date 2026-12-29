package term

// signinhome.go — what xbind remembers of a CLI's own login, per home
// (the hint "own": the tile's own login, as a session last saw it — GET
// /delegate/start-defaults, a launcher, a sign-in card). A hint is never a
// decision. It is kept per home a session MOUNTS: since D255 a person has
// their real home and, on each tile whose source they haven't trusted, a
// fresh home of that tile's — a login in one is no login in the other, so
// keyed by the person alone the hint said "signed in" for a tile whose
// sessions find none (and the other way round).

import (
	"sync"

	"github.com/xbin-dev/xbin/internal/auth"
)

// homeLogins remembers, per home and provider, whether an agent host last
// found the CLI's own login there. In memory: a hint for a launcher and a
// brief's card, never a decision.
type homeLogins struct {
	mu sync.Mutex
	by map[string]bool // login key \x00 provider
	// how (via: "chatgpt" — its device code on a session's card,
	// signindevice.go) and on which tile xbin saw the login made, by the
	// same key: what Settings names and where its Sign out runs
	made map[string]ownMade
}

// ownMade is a CLI's own login xbin saw made in a home.
type ownMade struct{ via, tile string }

// OwnLogin is a CLI's own login in a home, as xbind last saw it (Settings →
// Coding agents): Via says how it was made when xbin made it ("chatgpt": a
// device code on a session's card; "" unknown), Tile a tile of the person's
// whose sessions mount that home (where a Sign out runs; "" none known).
type OwnLogin struct {
	Via  string
	Tile string
}

// OwnLoginOf is provider's own login in the home key names, when a session
// last found one there (nil: none, or none looked yet).
func (m *Manager) OwnLoginOf(key, provider string) *OwnLogin {
	if in, known := m.HomeLogin(key, provider); !known || !in {
		return nil
	}
	m.homeSeen.mu.Lock()
	defer m.homeSeen.mu.Unlock()
	mk := m.homeSeen.made[key+"\x00"+provider]
	return &OwnLogin{Via: mk.via, Tile: mk.tile}
}

// noteMade records a login xbin saw made in a home (signedIn with it).
func (m *Manager) noteMade(key, provider, via, tile string) {
	m.noteHome(key, provider, true)
	m.homeSeen.mu.Lock()
	defer m.homeSeen.mu.Unlock()
	if m.homeSeen.made == nil {
		m.homeSeen.made = map[string]ownMade{}
	}
	m.homeSeen.made[key+"\x00"+provider] = ownMade{via: via, tile: tile}
}

// loginKey is the key a home's login hints are kept under: the person's
// home key for their real home, and — on a tile's fresh home — that home's,
// by the tile's identity (a fresh home is the tile's by its identity, not
// its path: homefresh.go).
func loginKey(homeKey string, pl homePlan) string {
	if pl.guarded && pl.mode == HomeFresh && pl.src.ID != "" {
		return homeKey + "\x00tile\x00" + pl.src.ID
	}
	return homeKey
}

// loginKey is the key of the home s mounts.
func (s *Session) loginKey() string { return loginKey(s.homeKey, s.home.plan) }

// LoginKey is the key of the home a new session of p's on tile, and on
// others beside it, would mount now (homePlanOn): what HomeLogin and
// AgentLLM are asked with.
func (m *Manager) LoginKey(p auth.Principal, tile string, others ...string) string {
	return loginKey(HomeKey(p), m.homePlanOn(p, tile, others, false))
}

// HomeLogin reports whether an agent session last found provider's own
// login in the home key names (LoginKey; known false: none looked yet).
func (m *Manager) HomeLogin(key, provider string) (signedIn, known bool) {
	if in, ok := m.knownLogin(key, provider); ok { // the connector's hook-up looked (llmhook.go)
		return in, true
	}
	m.homeSeen.mu.Lock()
	defer m.homeSeen.mu.Unlock()
	signedIn, known = m.homeSeen.by[key+"\x00"+provider]
	return
}

// NoteHomeLogin records what an agent session found (tests set it too).
func (m *Manager) NoteHomeLogin(key, provider string, signedIn bool) {
	m.noteHome(key, provider, signedIn)
}

func (m *Manager) noteHome(key, provider string, signedIn bool) {
	m.homeSeen.mu.Lock()
	defer m.homeSeen.mu.Unlock()
	if m.homeSeen.by == nil {
		m.homeSeen.by = map[string]bool{}
	}
	m.homeSeen.by[key+"\x00"+provider] = signedIn
	if !signedIn {
		delete(m.homeSeen.made, key+"\x00"+provider)
	}
}
