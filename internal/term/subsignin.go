package term

// subsignin.go — what a sub-agent of xbin Agent runs on (D345): its
// person's saved sign-in, the workspace's models (the LLM connector), or
// nothing — then it doesn't start, and the parent is told why in one
// sentence. THE RULE in signin.go governs every saved sign-in; its
// amendment for sub-agents is written there, and decided here, in
// decideSubSignin — the one place — from facts gathered by subSigninFacts:
//
// The child carries the person's saved sign-in ONLY when all hold:
//
//  1. the person switched sub-agents on and chose "my sign-in" for this
//     harness — and has a saved sign-in for it that would sign a session
//     in (offerable: neither refused nor expired);
//  2. the PARENT session was opened by the person themselves: their own
//     signed-in session, app or device (signinPerson, and Via one of
//     those) — not one their workspace agent started, not a scheduled run
//     or anything else opened with nobody's own act, not view-as, not a
//     terminal's token (`bx agent run`), not the root token;
//  3. the existing rule would let that same sign-in into a session of that
//     harness the person opened themselves on this tile right now
//     (signinJudge: sandboxes on, the workspace's switch, the connector not
//     forced, the tile's source their own or trusted).
//
// Otherwise the child runs on the connector where it can serve that
// harness for the person (llmGate's judgement, the one POST /term/sessions
// {llm:"connector"} makes), or the start is refused.
//
// The person's switch is their standing acceptance for their own
// sessions' sub-agents; it never extends to a start by their workspace
// agent or a schedule, which keep their own rules (D268, D346). A child
// that carries a sign-in is an ordinary such session afterwards: its
// person's alone, ended when the basis changes (SigninSweep,
// EndSigninSessions — and SubagentsChanged: the person switched
// sub-agents off, or chose the workspace's models for its harness).

import (
	"strings"

	"github.com/xbin-dev/xbin/internal/agent"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// What a sub-agent runs on (SubView.RunsOn, the person's per-harness
// choice) — and the decision's refusal.
const (
	SubUseSignin    = "signin"    // the person's saved sign-in goes into the child
	SubUseConnector = "connector" // the workspace's LLM connector serves the child (the default choice)
	SubRefused      = "refused"   // neither: the start is refused
)

// subSigninIn is everything decideSubSignin reads.
type subSigninIn struct {
	Harness      string // the harness's name, for the words
	On           bool   // (1) the person switched sub-agents on
	Choice       string // (1) their choice for the harness: SubUseSignin, else the workspace's models
	Saved        bool   // (1) they have a saved sign-in of it that would sign a session in
	ParentWhy    string // (2) "" the parent was opened by the person themselves; else why not
	JudgeWhy     string // (3) signinJudge for a session of theirs of it on this tile now: "" it would go in
	ConnectorWhy string // "" the connector can serve the harness for them here; else why not
}

// subSigninOut is the decision: Use, and Why — with SubUseConnector after
// "my sign-in" was chosen, why the sign-in isn't used; with SubRefused,
// the one sentence the parent is answered with (why, and what the person
// can change).
type subSigninOut struct {
	Use string
	Why string
}

// decideSubSignin is the rule's amendment for sub-agents (above), whole.
func decideSubSignin(in subSigninIn) subSigninOut {
	if !in.On { // (never asked in practice: the tools are offered only to a person who switched them on)
		return subSigninOut{SubRefused, "sub-agents are switched off for you: switch on \"Let xbin Agent start other coding agents\" in Settings, Coding agents"}
	}
	why := "" // why the saved sign-in doesn't go in ("" when it wasn't chosen)
	switch {
	case in.Choice != SubUseSignin: // the workspace's models, as chosen (the default)
	case !in.Saved: // (1)
		why = "you have no saved " + in.Harness + " sign-in that would sign it in"
	case in.ParentWhy != "": // (2)
		why = in.ParentWhy
	case in.JudgeWhy != "": // (3)
		why = in.JudgeWhy
	default:
		return subSigninOut{Use: SubUseSignin} // (1), (2) and (3) all hold
	}
	if in.ConnectorWhy == "" {
		return subSigninOut{Use: SubUseConnector, Why: why}
	}
	if why == "" { // the workspace's models were chosen, and they can't serve it
		return subSigninOut{SubRefused, in.Harness + " can't start as a sub-agent here: you chose the workspace's models for it, and " +
			in.ConnectorWhy + ". Choose \"my sign-in\" for " + in.Harness + " sub-agents in Settings, Coding agents, or start another coding agent."}
	}
	return subSigninOut{SubRefused, in.Harness + " can't start as a sub-agent here: your saved sign-in isn't used for it (" + why +
		"), and the workspace's models can't serve it (" + in.ConnectorWhy + "). " + subSigninFix(in)}
}

// subSigninFix is what the person can change, for a refusal.
func subSigninFix(in subSigninIn) string {
	switch {
	case !in.Saved:
		return "Save a " + in.Harness + " sign-in in Settings, Coding agents, or start another coding agent."
	case in.ParentWhy != "":
		return "Open xbin Agent yourself for its sub-agents to use your sign-in, or start another coding agent."
	case strings.Contains(in.JudgeWhy, "trust"):
		return "Say you trust this tile's source in its Agent tab, or start another coding agent."
	}
	return "Start another coding agent, or ask a workspace admin."
}

// subParentWhy is (2): "" when parent was opened by its person themselves,
// else why not, in the words a refusal quotes.
func subParentWhy(parent *Session) string {
	op := parent.target.opener // who opened it (pickTarget): restarts by its person reopen it as them
	switch {
	case parent.origin != "":
		return "your workspace agent started the session that starts it"
	case parent.byToken != "":
		return "the session that starts it was started from a terminal (bx agent run)"
	case !signinPerson(op) || op.Agent != "":
		return "the session that starts it wasn't opened by you yourself"
	}
	switch op.Via {
	case "session", "device", "app": // a person's own signed-in session, app or device (auth.Principal.Via)
		return ""
	}
	return "the session that starts it wasn't opened from your own signed-in session" // a scheduled run, a script: nobody's own act
}

// subSigninFacts gathers decideSubSignin's facts for a child of parent of
// harness prov, its person's switch on and choice what it is. user is the
// parent's person (an account id).
func (m *Manager) subSigninFacts(parent *Session, prov agent.Provider, on bool, choice string) subSigninIn {
	if prov.ConnectorOnly || len(prov.Keys) == 0 { // a harness with no saved sign-in to carry (xbin Agent): the workspace's models
		choice = SubUseConnector
	}
	in := subSigninIn{Harness: prov.Name, On: on, Choice: choice}
	user, rel, others := parent.homeKey, m.tileOf(parent), m.setOf(parent).fresh() // (a sub-agent has its parent's tiles)
	in.ConnectorWhy = m.subConnectorWhy(user, rel, others, prov, parent.Net)
	if choice != SubUseSignin { // nothing of the sign-in's is looked up for a child that isn't to carry one
		return in
	}
	if m.Signins != nil && len(prov.Keys) > 0 {
		if sg, err := m.Signins.Peek(user, prov.ID, ""); err == nil && sg != nil && offerable(sg) {
			in.Saved = true
		}
	}
	if in.ParentWhy = subParentWhy(parent); in.ParentWhy != "" || !in.Saved {
		return in
	}
	op := parent.target.opener
	forced := m.credentialRule(openOpts{userID: op.UserID, others: others}, rel, prov.ID, "").Forced
	in.JudgeWhy, _ = m.signinJudge(op, openOpts{userID: op.UserID, others: others}, rel, prov, forced, false)
	return in
}

// subConnectorWhy is why the connector can't serve a session of prov of
// user's on rel with network scope net ("" it can): llmGate's judgement
// for a session that asks for the connector, on a scratch copy.
func (m *Manager) subConnectorWhy(user, rel string, others []otherTile, prov agent.Provider, net string) string {
	o := openOpts{userID: user, net: net, others: others}
	if _, err := m.llmGate(&o, rel, prov, sdkacp.UseConnector, nil); err != nil {
		return strings.TrimSuffix(err.Error(), ".")
	}
	return ""
}

// subSigninPlan is the child's saved-sign-in plan for signinPlanFor: the
// person's default sign-in, to go in, where the decision said so (and it
// is still the one there); none otherwise — then, where they have one,
// the row says why it isn't used, without naming it.
func (m *Manager) subSigninPlan(user string, prov agent.Provider, use, why string) signinPlan {
	pl := signinPlan{choice: SigninNone, user: user, origin: FromSubagent}
	if use != SubUseSignin || m.Signins == nil {
		pl.agentWhy = why
		return pl
	}
	sg, err := m.Signins.Peek(user, prov.ID, "")
	if err != nil || sg == nil || !offerable(sg) {
		pl.agentWhy = "your saved " + prov.Name + " sign-in is no longer there to use"
		return pl
	}
	pl.choice, pl.saved = sg.ID, sg
	return pl
}

// SubagentsChanged judges user's running sub-agents that carry their
// saved sign-in again, after their sub-agent preferences changed: one
// whose basis is gone — they switched sub-agents off, or chose the
// workspace's models for its harness — is ended, saying why, as a removed
// sign-in ends the sessions on it. It answers how many it ended.
func (m *Manager) SubagentsChanged(user string, p SubPrefs) int {
	n := 0
	for _, s := range m.sorted() {
		if s.agent == nil || s.homeKey != HomeKeyOf(user) {
			continue
		}
		subMu.Lock()
		c := nodeOf(s)
		harness, child := "", c != nil && c.parent != nil
		if child {
			harness = c.harness
		}
		subMu.Unlock()
		if !child || p.On && p.Use[harness] == SubUseSignin {
			continue
		}
		s.mu.Lock()
		ss := s.sig()
		hit := ss.carries() && ss.endClaim()
		s.mu.Unlock()
		if hit {
			why := "This sub-agent ran on your saved sign-in, and you switched off sub-agents or chose the workspace's models for them, so it was ended."
			m.endForSignin(s, why)
			n++
		}
	}
	return n
}
