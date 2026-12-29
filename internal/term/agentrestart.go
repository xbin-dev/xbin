package term

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
)

// RestartAgent ends an agent session and opens it again with other sandbox
// pickers — network scope, tile-API access, GPU are fixed when a sandbox
// starts, exactly as for a shell. Unlike a shell's, the conversation is worth
// keeping: where the agent can reopen its own session (loadSession, D75) the
// new one resumes it — the agent replays the turns, then continues — else it
// starts fresh and the old transcript stays under Recent sessions. The same
// tile, provider, current mode, current settings (model, effort, …) and name
// carry over. Only the session's creator may: the new one mounts the
// caller's $HOME and resumes from the caller's history. resumed reports
// which it was. The new session takes the default target (D127p).
func (m *Manager) RestartAgent(p auth.Principal, id, net, gpu string, api bool, vm *bool) (SessionInfo, bool, int, error) {
	return m.RestartAgentOnto(p, id, net, gpu, api, vm, "")
}

// RestartAgentOnto is RestartAgent onto a requested target (D127p):
// deployment names a deployment of the tile, "" takes the default
// (11-contract §7.4). The target is chosen before the session ends, so a
// refused one (403 a protected primary, 404 unknown, 400 not a name) leaves
// the session running.
func (m *Manager) RestartAgentOnto(p auth.Principal, id, net, gpu string, api bool, vm *bool, deployment string) (info SessionInfo, resumed bool, code int, err error) {
	return m.restartAgent(p, id, AgentRestart{Net: net, GPU: gpu, API: api, VM: vm, Deployment: deployment}, false)
}

// AgentRestart is what a restart opens the session again with.
type AgentRestart struct {
	Net, GPU   string
	API        bool
	VM         *bool // nil keeps the session's sandbox kind
	Deployment string
	Signin     string // the saved sign-in its person chose for this session ("": it keeps what it was opened with)
	// Tiles: every tile of the session from here on (several.go), its own
	// first among them or not; nil keeps the ones it has — without those no
	// longer there, which the new session says.
	Tiles []string
	// HomeAsk: as AgentOpen's — a tile it is given may need the question
	// which home first; the session keeps running then.
	HomeAsk bool
	// Delegate: the restart is a start its person approved on the sheet — a
	// session their workspace agent started, continued on more tiles
	// (ContinueAgent, severaldelegate.go). nil for everyone else, and a
	// workspace agent's restart without it is refused.
	Delegate *DelegateStart
}

// RestartAgentWith is a restart a client asked for (RestartAgentSignin says
// of which checks).
func (m *Manager) RestartAgentWith(p auth.Principal, id string, r AgentRestart) (info SessionInfo, resumed bool, code int, err error) {
	return m.restartAgent(p, id, r, true)
}

// RestartAgentSignin is RestartAgentOnto naming use, the saved sign-in its
// person chose for this session on its own sign-in card ("": none named —
// it keeps what it was opened with, signinRestart). Refused before the
// session ends for anyone but the person themselves, and where the rule
// keeps that sign-in out (signinbind.go, D267). It is the API's restart: a
// session token's counts against its limits (sessiontoken.go) — refused
// before the session ends too — where xbind's own (RestartAgent, a
// protected primary's: target.go) doesn't.
func (m *Manager) RestartAgentSignin(p auth.Principal, id, net, gpu string, api bool, vm *bool, deployment, use string) (info SessionInfo, resumed bool, code int, err error) {
	return m.restartAgent(p, id, AgentRestart{Net: net, GPU: gpu, API: api, VM: vm, Deployment: deployment, Signin: use}, true)
}

func (m *Manager) restartAgent(p auth.Principal, id string, r AgentRestart, asked bool) (info SessionInfo, resumed bool, code int, err error) {
	net, gpu, api, vm, deployment, use := r.Net, r.GPU, r.API, r.VM, r.Deployment, r.Signin
	if use != "" { // a switch (D361) or the card's choice (D267): the person themselves FIRST, another's session reads as none
		if _, _, code, err := m.switchWho(p, id); err != nil {
			return SessionInfo{}, false, code, err
		}
	}
	s, st, err := m.agentOf(id)
	if err != nil {
		return SessionInfo{}, false, 404, err
	}
	if s.homeKey != HomeKey(p) {
		return SessionInfo{}, false, 403, fmt.Errorf("%w: only the session's creator can restart it", ErrForbidden)
	}
	st.mu.Lock()
	mode, provider, reopened := st.mode, st.provider.ID, st.resumed
	st.mu.Unlock()
	set, gone, code, err := m.restartSet(p, s, r) // its tiles from here on, each asked before it ends (several.go)
	if err != nil {
		return SessionInfo{}, false, code, err
	}
	llm := m.llmRestart(p, s, st, net, gpu, api, deployment, set.others...) // its choice of who serves it, while that can still be had (llmhook.go)
	s.mu.Lock()
	name, inVM := s.name, s.vm
	s.mu.Unlock()
	// a harness the tile's orgs no longer allow can't open again: refused
	// before the session ends, so it keeps running as it is (D229)
	tile := m.tileOf(s) // the rules are its tile's; the new session opens in the same directory
	if err := m.harnessesAllowed(p, set, provider); err != nil {
		return SessionInfo{}, false, 403, fmt.Errorf("this session keeps running, but can't restart: %w", err)
	}
	if vm != nil {
		inVM = *vm // nil keeps the session's sandbox kind
	}
	from := ""
	if use != "" { // its person's switch (D361) or choice on its card (D267): judged now, refused with the session running
		if why := switchFixed(s, st); why != "" {
			return SessionInfo{}, false, 409, fmt.Errorf("this session keeps running: %s", why)
		}
		prov, _ := agent.Lookup(provider)
		_, want, c, err := m.switchTo(p, s, set, prov, use, net, gpu, api)
		if err != nil {
			return SessionInfo{}, false, c, fmt.Errorf("this session keeps running: %w", err)
		}
		llm, from = want, s.signinNow()
	}
	options := currentOptions(st.log)
	signin, by := m.signinRestart(s, provider, use) // what it was opened with, never more — or its person's choice (signin.go)
	masks := s.redactor().clone()                   // what the old process printed stays masked in the new session (D361)
	probe := openOpts{api: api, others: set.fresh()}
	if c, err := m.pickTarget(p, &probe, tile, deployment); err != nil {
		return SessionInfo{}, false, c, err
	}
	if c, err := m.pickPartition(p, &probe, tile); err != nil { // a refusal leaves the session running too
		return SessionInfo{}, false, c, err
	}
	m.partOpened(&probe) // only a probe: the open below counts again
	if asked {
		release, err := m.admitTokenOpen(p, s) // a session token's limits: the session keeps running when they refuse (sessiontoken.go)
		if err != nil {
			return SessionInfo{}, false, tokenLimitCode(err), fmt.Errorf("this session keeps running: %w", err)
		}
		defer release()
	}
	brief := s.heldBrief() // the brief it holds for its person's sign-in goes with it (signinwait.go)

	s.kill()
	select { // history saved, the tile's layer released, the row gone
	case <-st.gone:
	case <-time.After(15 * time.Second):
		return SessionInfo{}, false, 500, errors.New("the agent session did not end in time — try again")
	}
	// what to resume: this session's own transcript — or, when it took no
	// prompt (never saved), the past session it had itself reopened — from
	// the store the new session saves to (resumeHere: a partition's history
	// continues in the partition, a person's own outside it), where its
	// coding agent's own copy is in the home the new one gets (resumehome.go:
	// else it starts fresh, its transcript kept)
	resume := ""
	for _, cand := range []string{id, reopened} {
		if meta, fromPart, err := m.historyMetaFrom(AgentOpen{replaces: s}.history(p), cand); cand != "" && err == nil && meta.Loadable && meta.ACPSessionID != "" && probe.continues(fromPart) &&
			m.ResumeGone(p, meta.on(set)) == "" {
			resume = cand
			break
		}
	}
	open := AgentOpen{Delegate: r.Delegate, Cwd: s.Cwd, Net: net, GPU: gpu, NoAPI: !api, VM: inVM,
		Provider: provider, Mode: mode, Name: name, Resume: resume, Options: options, Deployment: deployment, LLM: llm, Signin: signin, signinBy: by, masks: masks,
		origin:   s.origin,         // still the session the person's agent started (delegate.go)
		home:     s.home.plan.mode, // on the tile's fresh home it stays on it (home.go)
		replaces: s}                // admitted above, or xbind's own; a session token's ceiling when its terminal is gone (sessiontoken.go)
	if s.several() || set.several() {
		open.Tiles, open.gone = set.all(), gone
	}
	info, code, err = m.OpenAgentWith(p, open)
	if err == nil && brief != nil {
		m.carryBrief(info.ID, *brief)
	}
	if err == nil && use != "" {
		m.auditSwitch(p, id, info.ID, provider, switchWords(from, m.switchName(p.UserID, provider, from)), switchWords(use, m.switchName(p.UserID, provider, use)))
	}
	return info, resume != "", code, err
}

// currentOptions is the agent's settings as its last status reported them
// (id → current value) — re-applied after the restart's session/new or load.
func currentOptions(log *agent.Log) map[string]string {
	evs, _ := log.Since(0)
	for i := len(evs) - 1; i >= 0; i-- {
		if evs[i].Type != agent.EvStatus {
			continue
		}
		var d struct {
			Options []struct {
				ID           string `json:"id"`
				CurrentValue string `json:"currentValue"`
			} `json:"options"`
		}
		if json.Unmarshal(evs[i].Data, &d) != nil || len(d.Options) == 0 {
			continue
		}
		out := map[string]string{}
		for _, o := range d.Options {
			if o.ID != "" && o.CurrentValue != "" && o.ID != "mode" {
				out[o.ID] = o.CurrentValue
			}
		}
		return out
	}
	return nil
}
