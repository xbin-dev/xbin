package term

// signinswitch.go — switching the sign-in of an open coding-agent session
// (D361, completing D230's "multiple logins per harness": "ideally switch
// within one session — adapter restart with the other credential +
// session/load resume").
//
// A switch is the restart in place (agentrestart.go) naming what the
// session runs on next: one of its person's saved sign-ins for its coding
// agent (its id, as D267's card always could), the CLI's own login in the
// home the session mounts (SwitchHome), or the workspace's models through
// the LLM connector (SwitchConnector). Nothing else changes — not the
// person's default, not their other sessions. The conversation resumes
// where the coding agent can reopen it: the restart keeps the session's
// home, and Claude Code and Codex keep their conversations there whatever
// account they run on (Codex's private key home links its sessions/).
//
// Who: the session's own person, as themselves (SigninOwnAct) — never an
// admin, view-as, a tile's or a session's token, the root token, or their
// workspace agent. That is checked FIRST, before anything about the
// session or a sign-in is looked at, so a caller who isn't the person
// learns nothing from the answer; then a session that isn't theirs is the
// same 404 as one that doesn't exist. What may be switched to is judged by
// the rule every session is (signinChoice → SigninRule → signinJudge, the
// connector's llmGate), refused before the session ends. A session their
// workspace agent started keeps D267's bound — what it was opened with,
// never more — unless its person chooses here, which only they can.
//
// The old credential leaves with the old session: its adapter process and
// sandbox end before the new one opens (a Codex key file lived in that
// sandbox's private key home), and its secret is zeroed (dropSignin). Its
// MASKS move on: the new session's redactor also masks the old secret
// (redactor.with), so a resumed replay of what the old process printed is
// masked as before. The audit log says who switched which session from
// what to what — ids and names, never a secret.

import (
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/signins"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// What a restart's signin may name besides a saved sign-in's id (si_…,
// signins.Store's ids — never one of these words):
const (
	SwitchHome      = "home"      // the CLI's own login in the session's $HOME
	SwitchConnector = "connector" // the workspace's models, through the LLM connector
)

// SigninOwnAct reports p acting as themselves, in their own signed-in
// session, app or device: the one who may choose what a session of theirs
// signs in with (D267's card, D361's switch). It is signinPerson — the
// openers a saved sign-in serves — without their workspace agent, which
// directs the sessions it starts and so may never choose for them.
func SigninOwnAct(p auth.Principal) bool { return signinPerson(p) && p.Agent == "" }

// errSwitchWho is the refusal for anyone but the person themselves: it
// names nothing of the session or of any sign-in.
var errSwitchWho = fmt.Errorf("%w: a session's sign-in is chosen by its person themselves, in their own signed-in session — not by a workspace agent, a session's or a tile's token, view-as or the root token", ErrForbidden)

// errSwitchNone answers a session that doesn't exist and one that isn't
// the caller's alike.
var errSwitchNone = errors.New("no agent session of yours with that id")

// switchWho is a switch's first gate, in every route (D361): the person
// themselves FIRST — nothing of the session is looked at for anyone else,
// so all of them get the same words — then a live agent session of their
// own, another's reading as none at all. The int is the HTTP status.
func (m *Manager) switchWho(p auth.Principal, id string) (*Session, *agentState, int, error) {
	if !SigninOwnAct(p) {
		return nil, nil, 403, errSwitchWho
	}
	s, st, err := m.agentOf(id)
	if err != nil || s.homeKey != HomeKey(p) || s.several() && m.severalBar(s, p) != "" {
		return nil, nil, 404, errSwitchNone
	}
	return s, st, 0, nil
}

// SigninSwitchWho is switchWho for a route that names a sign-in before it
// does anything else (POST …/restart {signin}): 0 and nil when p may.
func (m *Manager) SigninSwitchWho(p auth.Principal, id string) (int, error) {
	_, _, code, err := m.switchWho(p, id)
	return code, err
}

// SigninSwitch is, for one live session of its person's, what it runs on
// now and what it may switch to (GET /agent/signins?session=): a client's
// menu draws it and decides nothing.
type SigninSwitch struct {
	Session string `json:"session"`
	Harness string `json:"harness"`
	// Current: what it runs on — a saved sign-in's id, "home",
	// "connector", or "none" (signed out, or not settled yet).
	Current string `json:"current"`
	// Busy: a turn is at work. A switch ends it (a client may wait for it).
	Busy bool `json:"busy,omitempty"`
	// Conversation: what a switch does to it — "resumes" (the coding agent
	// reopens it on the new sign-in), "new" (it can't: a new conversation
	// starts, this one stays in Recent sessions; Why says so), "none"
	// (nothing said yet: nothing to keep).
	Conversation string `json:"conversation"`
	Why          string `json:"why,omitempty"`
	// Fixed: why this session's sign-in isn't switched here (no options) —
	// a sub-agent's follows its person's sub-agent setting (D345), a
	// scheduled job's run its job's rules (D346).
	Fixed   string         `json:"fixed,omitempty"`
	Options []SwitchOption `json:"options"`
}

// switchFixed is why s's sign-in can't be switched ("" it can): a session
// whose sign-in another rule decides is never widened by a path that skips
// that rule.
func switchFixed(s *Session, st *agentState) string {
	st.mu.Lock()
	job := st.job
	st.mu.Unlock()
	switch {
	case s.parentID() != "":
		return "a sub-agent runs on what your sub-agent setting gives it (Settings, Coding agents), not a sign-in chosen for it"
	case job != "":
		return "a scheduled job's run signs in by its job's rules, not a sign-in chosen for one run"
	}
	return ""
}

// SwitchOption is one thing a session may run on.
type SwitchOption struct {
	// Use is what the restart's signin names: a saved sign-in's id, "home"
	// or "connector".
	Use    string `json:"use"`
	Source string `json:"source"` // saved | home | connector
	// Name and Kind: a saved sign-in's (setup-token | api-key | access-token).
	Name    string `json:"name,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Default bool   `json:"default,omitempty"`
	Current bool   `json:"current,omitempty"`
	// OK: a client may offer it — the restart judges it again. State, when
	// not: refused | expired (sign in again), trust (the tile's source
	// needs the person's trust first: Trust is the question), home-first
	// (the CLI's own login in this home outranks a saved key), unavailable
	// (the rule or the workspace keeps it out: Why says which).
	OK    bool         `json:"ok"`
	State string       `json:"state,omitempty"`
	Why   string       `json:"why,omitempty"`
	Trust *SigninTrust `json:"trust,omitempty"`
	// Usage: what its coding agent last said of the account and its plan
	// (D360's snapshot; absent: nothing said since xbind started).
	Usage *AccountSnapshot `json:"usage,omitempty"`
}

// SigninSwitchOf answers what p's live session id runs on and may switch
// to. The int is the HTTP status of a refusal.
func (m *Manager) SigninSwitchOf(p auth.Principal, id string) (*SigninSwitch, int, error) {
	s, st, code, err := m.switchWho(p, id)
	if err != nil {
		return nil, code, err
	}
	if m.Signins == nil {
		return nil, 501, errors.New("this xbind keeps no saved sign-ins")
	}
	st.mu.Lock()
	prov, status, turns, reopened, loadable, acpID := st.provider, st.status, st.turn, st.resumed, st.loadable, st.acpID
	st.mu.Unlock()
	tile := m.tileOf(s)
	out := &SigninSwitch{Session: id, Harness: prov.ID, Current: s.signinNow(),
		Busy: status == agent.StatusRunning || status == agent.StatusWaiting || status == agent.StatusCancelling, Options: []SwitchOption{}}
	if out.Fixed = switchFixed(s, st); out.Fixed != "" {
		return out, 0, nil
	}
	switch {
	case turns == 0 && reopened == "":
		out.Conversation = "none"
	case loadable && acpID != "":
		out.Conversation = "resumes"
	default:
		out.Conversation, out.Why = "new", prov.Name+" can't reopen this conversation: switching starts a new one, and this one stays in Recent sessions"
	}
	person := HomeKey(p)
	all, _, err := m.Signins.List(p.UserID)
	if err != nil {
		return nil, 409, err
	}
	homeWins := false
	if prov.KeyHome != nil {
		homeWins, _ = m.HomeLogin(s.loginKey(), prov.ID)
	}
	for _, sg := range all {
		if sg.Harness != prov.ID {
			continue
		}
		o := SwitchOption{Use: sg.ID, Source: SigninSaved, Name: sg.Name, Kind: sg.Kind, Default: sg.Default,
			Current: out.Current == sg.ID, Usage: m.snapshotAt(person, AccountSaved+":"+sg.ID)}
		if !o.Current {
			o.OK, o.State, o.Why, o.Trust = m.switchSaved(p, tile, prov, sg, homeWins, otherNames(s.others)...)
		}
		out.Options = append(out.Options, o)
	}
	if prov.Login != "" || len(prov.LoginFiles) > 0 { // a CLI with a login of its own
		in, _ := m.HomeLogin(s.loginKey(), prov.ID)
		if in || out.Current == SwitchHome {
			snap := s.homeSnap(prov.ID)
			o := SwitchOption{Use: SwitchHome, Source: SigninHome, Current: out.Current == SwitchHome, Usage: m.snapshotAt(snap.person, snap.key)}
			if !o.Current {
				o.OK, o.State, o.Why = m.switchGate(p, s, tile, prov, sdkacp.UseOwn)
			}
			out.Options = append(out.Options, o)
		}
	}
	if prov.Connector != nil {
		o := SwitchOption{Use: SwitchConnector, Source: SigninConnector, Current: out.Current == SwitchConnector}
		if !o.Current {
			o.OK, o.State, o.Why = m.switchGate(p, s, tile, prov, sdkacp.UseConnector)
		}
		out.Options = append(out.Options, o)
	}
	return out, 0, nil
}

// switchSaved judges a switch to saved sign-in sg as the restart will
// (signinChoice), saying why not in the menu's terms.
func (m *Manager) switchSaved(p auth.Principal, tile string, prov agent.Provider, sg signins.Signin, homeWins bool, others ...string) (bool, string, string, *SigninTrust) {
	switch {
	case sg.RefusedAt != 0:
		return false, "refused", prov.Name + " refused it when a session last used it — sign in again", nil
	case sg.Expired(time.Now()):
		return false, "expired", "it expired on " + time.UnixMilli(sg.ExpiresAt).UTC().Format("2006-01-02") + " — sign in again", nil
	}
	if why, trust := m.SigninRule(p, tile, prov, others...); why != "" {
		if trust != nil && trust.Allowed {
			return false, "trust", why, trust
		}
		return false, "unavailable", why, nil
	}
	if homeWins && (sg.Kind == signins.KindAPIKey || sg.Kind == signins.KindAccessToken) {
		return false, "home-first", prov.Name + " is signed in on its own in this home and starts on that login — sign out of it to use a saved key", nil
	}
	return true, "", "", nil
}

// switchGate judges a switch to the CLI's own login (UseOwn) or the
// connector (UseConnector) as the restart will: the connector's gate,
// with the session's pickers.
func (m *Manager) switchGate(p auth.Principal, s *Session, tile string, prov agent.Provider, use string) (bool, string, string) {
	s.mu.Lock()
	net, gpu, api := s.Net, s.gpu, s.api
	s.mu.Unlock()
	return m.switchGateWith(p, s, tile, prov, use, net, gpu, api, otherNames(s.others)...)
}

// switchGateWith is switchGate with the restart's own pickers.
func (m *Manager) switchGateWith(p auth.Principal, s *Session, tile string, prov agent.Provider, use, net, gpu string, api bool, others ...string) (bool, string, string) {
	o := m.openOptsFor(p, tile, s.Cwd, normalizeNet(net), gpu, api, others...)
	if _, err := m.llmGate(&o, tile, prov, use, nil); err != nil {
		return false, "unavailable", err.Error()
	}
	return true, "", ""
}

// signinNow is what s runs on, as a switch names it.
func (s *Session) signinNow() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	ss := s.sig()
	switch {
	case ss == nil:
		return SigninNoneYet
	case ss.view.Source == SigninSaved && ss.carries():
		return ss.id
	case ss.view.Source == SigninHome:
		return SwitchHome
	case ss.view.Source == SigninConnector:
		return SwitchConnector
	}
	return SigninNoneYet
}

// switchTo checks a restart's switch (use) on the tiles the session will
// have before it ends and
// answers the sign-in and the LLM choice the new session opens with. The
// int is the HTTP status of a refusal.
func (m *Manager) switchTo(p auth.Principal, s *Session, set tileSet, prov agent.Provider, use, net, gpu string, api bool) (signin, llm string, code int, err error) {
	switch use {
	case SwitchHome, SwitchConnector:
		llm = sdkacp.UseOwn
		if use == SwitchConnector {
			llm = sdkacp.UseConnector
		}
		if ok, _, why := m.switchGateWith(p, s, set.first, prov, llm, net, gpu, api, set.others...); !ok {
			return "", "", 409, errors.New(why)
		}
		return SigninNone, llm, 0, nil
	}
	if code, err := m.signinChoice(p, set.first, prov, use, set.others...); err != nil {
		return "", "", code, err
	}
	return use, sdkacp.UseOwn, 0, nil // its own sign-in, whatever the person's standing choice for new sessions
}

// switchWords names a sign-in source for the audit log: ids and names,
// never a secret.
func switchWords(use, name string) string {
	switch use {
	case SwitchHome, SwitchConnector, SigninNoneYet, "":
		if use == "" {
			return SigninNoneYet
		}
		return use
	}
	return "saved:" + use + " (" + name + ")"
}

// auditSwitch logs a switch.
func (m *Manager) auditSwitch(p auth.Principal, old, now, provider, from, to string) {
	slog.Info("audit", "event", "signin.switch", "user", p.UserID, "session", old, "new", now, "harness", provider, "from", from, "to", to)
}

// switchName is the name of saved sign-in id of user's ("" none).
func (m *Manager) switchName(user, provider, id string) string {
	if sg, err := m.Signins.Peek(user, provider, id); err == nil && sg != nil {
		return sg.Name
	}
	return ""
}

// snapshotAt is person's snapshot at key, as a reader gets it (nil: none).
func (m *Manager) snapshotAt(person, key string) *AccountSnapshot {
	if key == "" {
		return nil
	}
	m.accounts.mu.Lock()
	defer m.accounts.mu.Unlock()
	if got := m.accounts.by[person][key]; got != nil {
		cp := copySnapshot(got, time.Now())
		return &cp
	}
	return nil
}

// homeSnap is where the CLI's own login in the home s mounts reports.
type homeSnapKey struct{ person, key string }

func (s *Session) homeSnap(harness string) homeSnapKey {
	s.mu.Lock()
	defer s.mu.Unlock()
	snap := s.homeAccount(harness)
	return homeSnapKey{person: s.homeKey, key: snap.Key}
}

// switchedWords is the one quiet line a session says after its person
// switched it (v: what it runs on now). No secret, no account's email: a
// saved sign-in's name only where the session's row names it (a session
// its workspace agent started names none).
func switchedWords(v SessionSignin, provider string) string {
	switch v.Source {
	case SigninSaved:
		if v.Name == "" {
			return "Now signed in with your saved sign-in, as you chose for this session."
		}
		return "Now signed in with " + v.Name + "."
	case SigninHome:
		return "Now signed in with " + provider + "'s own login in this home."
	case SigninConnector:
		return "Now running on the workspace's models."
	}
	return ""
}

// clone is a copy of r's masks for the session that replaces r's (nil:
// none). The copy is the new session's to drop; r's own are dropped with
// its session as before.
func (r *redactor) clone() *redactor {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.needles) == 0 {
		return nil
	}
	out := &redactor{held: map[string]*heldText{}}
	for _, n := range r.needles {
		out.needles = append(out.needles, needle{core: append([]byte(nil), n.core...), fold: n.fold, pad: n.pad})
	}
	return out
}

// with adds o's masks to r's and answers r (o nil: r as it was).
func (r *redactor) with(o *redactor) *redactor {
	if o == nil || r == nil {
		return r
	}
	o.mu.Lock()
	more := o.needles
	o.mu.Unlock()
	r.mu.Lock()
	r.needles = append(r.needles, more...)
	r.mu.Unlock()
	return r
}
