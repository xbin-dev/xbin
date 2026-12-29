package term

// delegate.go — tile agent sessions a person's workspace agent opens for
// them (a delegate principal, auth/delegate.go; docs/auth.md §Delegation).
//
// A delegate's open passes the person's own gates first — terminal level on
// the tile, the target and partition rules — because the principal is the
// person's. Then it is narrowed, since POST /term/sessions mixes route
// classes: the same body opens a session that asks its person before
// acting, or one that never asks, and a delegate can never answer a tile
// agent's permission request (internal/server/delegateclass.go). So mode,
// network and API pickers come from one of two places and never from the
// agent's say-so:
//
//   - a TICKET (DelegateStart.Approved): the person approved exactly this
//     start, having been shown the harness, mode, options, network and API
//     access it AMOUNTS TO (DelegateEffective: a resumed session's harness
//     and mode come from its history entry). Any value they could pick
//     themselves — and the open is refused if it would be anything else;
//   - their PREFERENCES (DelegateStart.Prefs): they let their agent start
//     sessions without asking. The pickers are the preference's; the mode
//     is the preference's or the provider's default, asking, mode.
//
// In both cases no option moves the mode (acp.Config.SkipModeOptions: an
// agent's config option of category mode is applied after the mode), a
// resumed session is one this agent started, the tile is no sealed
// component, the session targets the tile's default deployment, the
// tile's org must allow the workspace agent and this harness there
// (Manager.AgentPolicy), and the session is marked: SessionInfo.Origin
// "agent". A delegate drives — prompts, cancels, ends — only the sessions
// it opened (AgentOrigin); the person drives them too, and answers
// everything they ask.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/util"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// OriginAgent is SessionInfo.Origin of a session a person's workspace agent
// opened for them.
const OriginAgent = "agent"

func originOf(holder string) string {
	if holder != "" {
		return OriginAgent
	}
	return ""
}

// DelegateStart is how a delegate's open was authorised: the server's
// delegate gate decides it and nothing a caller sends does.
type DelegateStart struct {
	// Approved: the person approved this start (a ticket bound to this
	// request's body). Provider and Mode are the EFFECTIVE harness and mode
	// they were shown (DelegateEffective: what the body and the history
	// entry it resumes add up to); the open is refused if it would be
	// anything else.
	Approved       bool
	Provider, Mode string
	// Signin is the saved sign-in the person was shown the start would use
	// ("uses your saved … sign-in", the request's preview) and approved: its
	// id, "" when the approval named none. Only an approved start that
	// names one gets one, and exactly that one (signin.go).
	Signin string
	// TrustAsked: the approval's sheet carried the trust line for the
	// tile's source (its preview's signInTrust). The person ticking it is
	// recorded as their trust before the open; approved without it, the
	// session starts without the sign-in — the start they approved. Where
	// the sheet carried none and the tile asks for trust by the time of the
	// open, the open is refused (ask again).
	TrustAsked bool
	// Net is the network the person was shown, used when the request names
	// none (xbind resolved it from their preferences: the request's preview).
	Net string
	// Prefs: the person's preferences for sessions their agent starts
	// without asking; nil when they allow none.
	Prefs *delegation.StartPrefs
	// Model is the model the session starts on — the person's pick on the
	// approval, or their preference's (D250); "" the harness's own default.
	// With Picked the open takes Provider, Mode and Model as these say,
	// whatever the request's body named (the agent's suggestion).
	Model  string
	Picked bool
	// Continue is a live session of the agent's on the same tile that the
	// person chose to continue instead of opening one (D250): the start's
	// first prompt goes to it.
	Continue string
	// Tiles is every tile the person approved the session on, where that is
	// more than one (several.go): what they left ticked, whatever the body
	// named. The open is refused on any other set (delegateSet).
	Tiles []string
	// Brief is the first prompt the person approved — the text their sheet
	// showed, xbind's own reading of the body when it was filed — sent
	// whatever the body says (D252). nil: the body's (a start xbind built
	// itself, or one its person's preference let go unasked).
	Brief *string
}

// EffectiveStart is what a delegate's session start amounts to once the
// history entry it resumes is counted: what its person is shown and
// approves.
type EffectiveStart struct {
	Tile     string
	Tiles    []string // every tile, where it is more than one, the first first (several.go)
	Provider agent.Provider
	// Mode is resolved. It is "" only for a harness whose catalog entry
	// names no default mode (OpenCode), started with none: it opens as it
	// opens itself, nothing says it asks — its person is shown it warned,
	// and a preference never starts it unasked (delegateOpen).
	Mode    string
	Resumes bool
}

// DelegateEffective computes it for delegate p's open a, with the refusals
// a start would meet anyway: no terminal level, an unknown harness or mode,
// a history entry that isn't this tile's, can't be reopened, or wasn't a
// session this agent started. The int is the HTTP status of a refusal.
func (m *Manager) DelegateEffective(p auth.Principal, a AgentOpen) (EffectiveStart, int, error) {
	_, rel, err := util.SafeJoin(m.Root, a.Cwd)
	tile := ""
	if err == nil && rel != "" {
		tile, _ = m.sessionTile(rel) // the level is the tile's (sessiondir.go); "" for no tile: refused
	}
	if a.Cwd == "" || err != nil || tile == "" || !p.CanTerminalTileVia(tile) {
		return EffectiveStart{}, 403, fmt.Errorf("%s doesn't have terminal access to %s: their agent can't start a tile agent there", p.UserID, strings.Trim(a.Cwd, "/"))
	}
	if auth.HoldsDelegation(tile) || auth.HoldsDelegation(rel) {
		return EffectiveStart{}, 403, errors.New("a workspace agent starts no tile agent on a system component")
	}
	providerID, mode := a.Provider, a.Mode
	var meta HistoryMeta
	if a.Resume != "" {
		if meta, _, err = m.historyMetaFrom(HistoryOf(p), a.Resume); err != nil {
			return EffectiveStart{}, 404, fmt.Errorf("no such past session %q", a.Resume)
		}
		a.recorded(m, meta) // the tiles it had, when the start names none
	}
	set, err := m.effectiveSet(p, tile, a.Tiles)
	if err != nil {
		return EffectiveStart{}, 403, err
	}
	if a.Resume != "" {
		switch {
		case meta.Cwd != rel:
			return EffectiveStart{}, 400, errors.New("a past session resumes on the tile it ran on")
		case !m.resumesOn(meta, set):
			return EffectiveStart{}, 400, errors.New("a past session resumes on the tiles it had, or on more of them")
		case meta.Agent != p.Agent:
			return EffectiveStart{}, 403, errors.New(resumeOwn)
		case !meta.Loadable || meta.ACPSessionID == "":
			return EffectiveStart{}, 409, agent.ErrResumeUnsupported
		}
		if why := m.ResumeGone(p, meta.on(set)); why != "" { // its coding agent's own copy isn't where it would run (resumehome.go)
			return EffectiveStart{}, 409, resumeGoneErr(why)
		}
		providerID = meta.Provider
		if mode == "" {
			mode = meta.Mode
		}
	}
	prov, ok := agent.Lookup(providerID)
	if !ok {
		return EffectiveStart{}, 400, fmt.Errorf("unknown provider %q", providerID)
	}
	if mode, err = prov.ResolveMode(mode); err != nil {
		return EffectiveStart{}, 400, err
	}
	return EffectiveStart{Tile: tile, Tiles: set.named(), Provider: prov, Mode: mode, Resumes: a.Resume != ""}, 0, nil
}

// resumeOwn: a delegate reopens only what it opened — a past session of
// the person's own may have run in a mode that asks nothing, and its
// transcript is theirs.
const resumeOwn = "a workspace agent resumes only the sessions it started: this one is its person's own"

// AgentOrigin is the sealed component that opened live session id for its
// person; "" when the person opened it themselves, and for an unknown id.
func (m *Manager) AgentOrigin(id string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.sessions[id]; s != nil {
		return s.origin
	}
	return ""
}

// AgentStarter is the holder whose person's agent started live session id,
// and that person's home key ("" both: nobody's agent did).
func (m *Manager) AgentStarter(id string) (holder, user string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.sessions[id]; s != nil && s.origin != "" {
		return s.origin, s.homeKey
	}
	return "", ""
}

// DelegateStartSource is who would serve the model calls of an agent
// session of harness started for userID on tile rel, as far as xbind can
// vouch for it before it exists: held reports that the agents policy gives
// the session the LLM connector alone (CredentialRule.Forced — the
// workspace's connector-only mode, or a model rule on the tile), and
// models are the ones it may start on: the model the start asks for
// (asked; checked against the connector's when the session opens) and the
// connector's default for a harness, which it runs on when the start names
// none or the harness doesn't take the one named. Not held: nothing says
// which model it will call (the person's own sign-in, or a choice).
//
// On several tiles (others) the first that holds its sessions so holds it,
// and the models are the ones each tile's orgs allow.
func (m *Manager) DelegateStartSource(userID, rel, harness, asked string, others ...string) (held bool, models []string) {
	o := openOpts{userID: userID, others: tileSet{others: others}.fresh()}
	rule := m.credentialRule(o, rel, harness, "")
	if !rule.Forced {
		return false, nil
	}
	if asked = connectorModelID(harness, asked); asked != "" {
		models = append(models, asked)
	}
	if m.LLM != nil {
		if offer, ok := m.llmOffer(context.Background(), o, rel, KindAgent); ok && offer.Model != "" && offer.Model != asked {
			models = append(models, offer.Model)
		}
	}
	return true, models
}

// connectorModelID is model as the connector names it: a harness writes
// the connector's models with its own prefix (OpenCode: "xbin/<id>",
// acp.Connector.ModelPrefix), which is no part of the model an org's rule
// is asked about (D250 review M3).
func connectorModelID(harness, model string) string {
	if prov, ok := agent.Lookup(harness); ok && prov.Connector != nil && prov.Connector.ModelPrefix != "" {
		return strings.TrimPrefix(model, prov.Connector.ModelPrefix)
	}
	return model
}

// AgentConnectorModel is the connector's model that live agent session id
// calls, as far as xbind knows: the one its model setting names, when that
// is one of the connector's as the harness writes it (ModelPrefix + id),
// else the connector's default, which the CLI was started on — a harness's
// own name for its default ("fake-default") is no model of the
// connector's. "" for a session the connector doesn't serve, and for an
// unknown id.
func (m *Manager) AgentConnectorModel(id string) string {
	_, st, err := m.agentOf(id)
	if err != nil || st.llm == nil || st.llmServes() != sdkacp.ServeConnector {
		return ""
	}
	st.mu.Lock()
	cur, k := st.model, st.provider.Connector
	st.mu.Unlock()
	if k != nil && cur != "" {
		for _, cm := range st.llm.offer.Models {
			if cur == k.ModelPrefix+cm.ID {
				return cm.ID
			}
		}
	}
	return st.llm.offer.Model
}

// delegateOpen applies the file comment's rules to delegate p's open a on
// the tiles of set: the mode and network the session opens with (a.NoAPI is
// set in place), or why it is refused. resumed is the past session being
// reopened, if any.
func (m *Manager) delegateOpen(p auth.Principal, a *AgentOpen, set tileSet, prov agent.Provider, mode, net string, resumed *HistoryMeta) (string, string, string) {
	const who = "a workspace agent "
	d := a.Delegate
	switch {
	case a.Deployment != "":
		return "", "", who + "opens a tile agent on the tile's default deployment: another target is the person's to pick"
	case d == nil || !d.Approved && d.Prefs == nil:
		return "", "", who + "starts a tile agent with its person's approval: ask for one (POST /api/xbin/delegate/requests), or the person allows starts without asking in their agent preferences"
	}
	if err := m.delegateSet(p, d, set, prov.ID); err != nil {
		return "", "", err.Error()
	}
	if resumed != nil && resumed.Agent != p.Agent {
		return "", "", resumeOwn
	}
	if d.Approved {
		if mode == "" && resumed != nil {
			mode = resumed.Mode
		}
		// what the person saw and approved: the caller checks the provider
		// and the resolved mode against it; their own gates decide the rest.
		// What the request left out is what the card showed in its place.
		return cmp.Or(mode, d.Mode), cmp.Or(net, d.Net), ""
	}
	// the person's preferences: nothing the agent sent picks the sandbox
	switch {
	case a.VM || a.GPU != "":
		return "", "", who + "starting without asking opens the tile's ordinary sandbox: a VM or GPU sandbox needs the person's approval"
	case len(a.Options) > 1 || len(a.Options) == 1 && a.Options["model"] == "":
		// an agent's settings can carry its permission mode under another id
		return "", "", who + "starting without asking may choose the tile agent's model: every other option needs the person's approval"
	}
	if d.Provider != prov.ID {
		// the preference was read for the harness the request named; what
		// opens (a resumed session's harness, say) is another
		return "", "", who + "starts without asking only the harness its person's preference is for: that preference is for " + cmp.Or(d.Provider, "none") + ", and this would open " + prov.ID
	}
	mode = cmp.Or(d.Prefs.Mode, prov.AskingMode()) // (the one asking mode start-defaults says too: D250 review M2)
	if !prov.Asks(mode) {                          // whatever the store handed over: unasked, only a mode that asks before every edit and command
		return "", "", who + "starting without asking needs a mode known to ask its person: choose one for " + prov.ID + " in the agent preferences"
	}
	a.NoAPI = !d.Prefs.API
	return mode, d.Prefs.Net, ""
}

// DelegateProvider is the harness a delegate's start opens when its
// request names none: the one the gate resolved for it (the approved
// card's, or the person's preference's).
func DelegateProvider(a AgentOpen) string {
	if a.Provider == "" && a.Resume == "" && a.Delegate != nil {
		return a.Delegate.Provider
	}
	return a.Provider
}

// ConnectorModels are the models a new agent session of prov that userID
// opens on tile may be started on through the workspace's LLM connector,
// as its CLI writes them (the harness's ModelPrefix + the connector's id),
// and the default among them; ok false where the connector doesn't serve
// prov there — its models are then the CLI's own, known once a session
// runs (D250: the approval's Model picker).
// On several tiles (others) they are the ones each tile's orgs allow.
func (m *Manager) ConnectorModels(ctx context.Context, userID, tile string, prov agent.Provider, others ...string) (models []string, def string, ok bool) {
	if m.LLM == nil || prov.Connector == nil || prov.Connector.ModelOption == "" {
		return nil, "", false
	}
	offer, ok := m.llmOffer(ctx, openOpts{userID: userID, others: tileSet{others: others}.fresh()}, tile, KindAgent)
	if !ok || !offer.Agents || llmWhyNot(prov, offer) != "" {
		return nil, "", false
	}
	k := prov.Connector
	for _, cm := range offer.Models {
		models = append(models, k.ModelPrefix+cm.ID)
	}
	if offer.Model != "" {
		def = k.ModelPrefix + offer.Model
	}
	return models, def, len(models) > 0
}

// AgentEnded says how an agent session of p that is no longer live ended:
// its history entry's end time and true — or, for one that ended this boot
// leaving no transcript (it never took a prompt: its start failed, or it
// was closed unused; agentended.go), when, and the last line it said (its
// error) — or false when xbind has no record of an end: the session was
// running when an earlier xbind stopped without saving it.
func (m *Manager) AgentEnded(p auth.Principal, id string) (ended, last string, recorded bool) {
	meta, _, err := m.historyMetaFrom(HistoryOf(p), id)
	if err == nil && meta.ID != "" {
		return meta.Ended, "", true
	}
	if r, ok := m.ended.of(id, HomeKey(p)); ok {
		return r.at, r.last, true
	}
	return "", "", false
}

// OpenAgentPrompted is OpenAgentWith for a start that carries its first
// prompt — the brief a person approved with a workspace agent's start: the
// session is opened and xbind itself hands it prompt (prompted at once, or
// held until the session is up). A session that can't take the brief it
// was approved with doesn't run: it is ended and the start fails.
func (m *Manager) OpenAgentPrompted(ctx context.Context, p auth.Principal, a AgentOpen, prompt string) (SessionInfo, QueueResult, int, error) {
	info, code, err := m.OpenAgentWith(p, a)
	if err != nil {
		return info, QueueResult{}, code, err
	}
	return m.brief(ctx, info, prompt, code)
}

// brief hands the session info, which just opened, the prompt it was
// approved with ("": none).
func (m *Manager) brief(ctx context.Context, info SessionInfo, prompt string, code int) (SessionInfo, QueueResult, int, error) {
	if prompt == "" {
		return info, QueueResult{}, code, nil
	}
	brief := agent.Prompt{Text: prompt, From: FromAgent} // the transcript says whose words they are (D334)
	m.holdBrief(info.ID, brief)                          // refused signed out, it waits for the person's sign-in (signinwait.go)
	res, err := m.AgentQueue(ctx, info.ID, brief, false)
	if err != nil {
		m.Kill(info.ID)
		if sdkacp.IsAuthRequired(err) || sdkacp.IsAuthRefused(err) { // it wouldn't open its session signed out (codex, gemini)
			return SessionInfo{}, QueueResult{}, 502, fmt.Errorf("the session started signed out, and only its person can sign it in — ask them to sign in to it first (on the start's approval, or in the tile's Agent tab), then start it again; the session was ended: %w", err)
		}
		var se *startError
		if errors.As(err, &se) { // its coding agent was gone before it answered: how, and what it wrote — not the pipe that closed (D329)
			return SessionInfo{}, QueueResult{}, 502, &saidError{msg: se.msg, err: err}
		}
		return SessionInfo{}, QueueResult{}, 502, fmt.Errorf("the session started but its first prompt couldn't be handed over, so it was ended: %w", err)
	}
	return info, res, code, nil
}

// DropAgentQueues takes back every message held for a session of user that
// a workspace agent started (holder "": any agent's): what the agent
// queued for a tile agent is not delivered once the agent is stopped. It
// answers how many were dropped.
func (m *Manager) DropAgentQueues(user, holder string) int {
	n := 0
	for _, si := range m.ListFor(user, "", nil) {
		if origin := m.AgentOrigin(si.ID); origin == "" || holder != "" && origin != holder {
			continue
		}
		held, err := m.AgentQueued(si.ID)
		if err != nil {
			continue
		}
		for _, q := range held {
			if _, err := m.AgentUnqueue(si.ID, q.ID); err == nil {
				n++
			}
		}
	}
	return n
}
