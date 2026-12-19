package server

// startchoice.go — what a tile agent start opens with, and who said so
// (D250; plans/wsagent/approvals-ux.md §2, §3). A start's ticket binds what
// the AGENT chose — the tile, the brief, the kind of act — and the coding
// agent, its model and its mode are the PERSON's: picked on xbin's sheet
// when they approve, among exactly what they could pick by hand there.
// Until they pick, the sheet preselects by one chain, per field:
//
//	coding agent, mode: this tile's remembered choice > the person's
//	                    preference > the agent's suggestion > the default
//	model (D380):       the agent's suggestion, where it can be picked for
//	                    the coding agent selected > this tile's remembered
//	                    choice > the person's preference > the default
//
// and says which step each came from (a suggestion that is the person's
// own model too is said as theirs). A suggested model that can't be taken —
// not in the connector's list, or named with another coding agent than the
// one selected — leaves the chain's result and is said (ModelNotTaken).
// Two rules hold whatever the chain says: a mode the agent suggests that
// doesn't ask before acting is never
// preselected (the asking default is, and the suggestion is shown beside
// it), and nothing here ever names a saved sign-in (D230: what the start's
// sheet names, which approving the start accepts — D268). A start nobody approves — the person's "start without
// asking" — takes the chain without the agent's step (startsUnasked).

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/agentprefs"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/term"
)

// Where a start's choice came from (preview.session.from's values).
const (
	fromTile       = "tile"       // remembered for this tile
	fromPreference = "preference" // the person's preference
	fromAgent      = "agent"      // suggested by the agent
	fromDefault    = "default"    // the workspace's default
	fromPerson     = "you"        // picked on the approval
)

// startSuggestion is what a start's body names of its session: the agent's
// suggestion, never binding on what opens.
type startSuggestion struct{ Harness, Model, Mode string }

func (g startSuggestion) any() bool { return g.Harness != "" || g.Model != "" || g.Mode != "" }

// modeChoice is one mode a coding agent may start in.
type modeChoice struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Asks     bool   `json:"asks"`               // it asks before every edit and command (acp.Provider.Asks)
	Explicit bool   `json:"explicit,omitempty"` // a bypass mode: picked by name, never a default
}

// modelChoice is one model a start may name ("" its default).
type modelChoice struct {
	ID string `json:"id"`
	// From: whose it is — connector | tile | preference | agent; one of the
	// connector's that the person keeps or the agent suggests is said as
	// theirs (D380: their own model, one click from the agent's)
	From string `json:"from,omitempty"`
}

// harnessChoice is one coding agent the approval offers, with what may be
// picked for it on that tile.
type harnessChoice struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	DefaultMode string        `json:"defaultMode"` // its work mode (D251): what it opens in when nothing else says
	Modes       []modeChoice  `json:"modes"`
	Models      []modelChoice `json:"models"`
	// ModelsKnown: the list is the connector's, whole. Otherwise its own
	// list shows once a session runs (said beside the picker).
	ModelsKnown bool `json:"modelsKnown"`
	// Model, ModelFrom: the model the chain preselects for it and where
	// that came from (D380) — what the sheet selects when the person
	// switches to it, as DefaultMode is its mode: the agent's suggestion
	// where it can be picked for it, else theirs, else its default ("").
	// Absent from an xbind before them: such a sheet resets to "".
	Model     string `json:"model"`
	ModelFrom string `json:"modelFrom"`
	NoSignIn  bool   `json:"noSignIn,omitempty"`
	// Net is the network a session of it starts on here (start-defaults): what the sheet shows for it
	Net    string `json:"net"`
	SignIn string `json:"signIn,omitempty"`
	// SignInID, SignInTrust: the saved sign-in the approval OFFERS for a
	// session of it (unticked, D230) and the trust line that goes with it.
	SignInID    string `json:"signInId,omitempty"`
	SignInTrust any    `json:"signInTrust,omitempty"`
}

// startPick is what a start opens with as things stand, and where each
// part came from.
type startPick struct {
	Harness, Model, Mode string
	From                 map[string]string // harness | model | mode → from…
	// ModeNotTaken: a bypass (Explicit) mode the agent suggested — shown
	// beside the picker, never picked for the person: one is named by them.
	ModeNotTaken string
	// ModelNotTaken: xbind's line for a model the agent suggested that the
	// start isn't preselected on, and why ("" none): not offered for the
	// coding agent selected, or named with another one (D380).
	ModelNotTaken string
	Harnesses     []harnessChoice
}

// workMode is the mode prov opens in when nothing says otherwise: the one
// in which it works through a task in its sandbox without stopping to ask
// (acp.Provider.WorkMode: the one source; D251) — "" for one that opens as
// it opens itself (OpenCode).
func workMode(prov agent.Provider) string {
	return prov.WorkMode()
}

// modesOf are the modes prov may start in, as the Agent tab offers them:
// the catalog's own list, or — a coding agent that keeps its modes to its
// own configuration (OpenCode) — the ones the catalog knows of it; and,
// where its entry names no default mode and nothing else is known, "its
// own default".
func modesOf(prov agent.Provider) []modeChoice {
	var out []modeChoice
	for _, m := range prov.Modes {
		out = append(out, modeChoice{ID: m.ID, Name: cmp.Or(m.Name, m.ID), Asks: prov.Asks(m.ID), Explicit: m.Explicit})
	}
	if len(out) == 0 {
		for _, id := range append(append([]string{}, prov.AskModes...), prov.SafeModes...) {
			if id != "" && !slices.ContainsFunc(out, func(m modeChoice) bool { return m.ID == id }) {
				out = append(out, modeChoice{ID: id, Name: id, Asks: prov.Asks(id)})
			}
		}
	}
	if len(prov.Modes) == 0 && prov.DefaultMode == "" && !hasMode(out, "") {
		// the catalog lists no modes of its own and names no default: it opens as it opens itself
		out = append([]modeChoice{{ID: "", Name: "its own default", Asks: false}}, out...)
	}
	return out // (in the catalog's order: the default is the work mode, whichever, D251)
}

func hasMode(modes []modeChoice, id string) bool {
	return slices.ContainsFunc(modes, func(m modeChoice) bool { return m.ID == id })
}

func explicitMode(modes []modeChoice, id string) bool {
	return slices.ContainsFunc(modes, func(m modeChoice) bool { return m.ID == id && m.Explicit })
}

func hasModel(models []modelChoice, id string) bool {
	return slices.ContainsFunc(models, func(m modelChoice) bool { return m.ID == id })
}

// startPrefsOf is p's agent preferences (the zero value without a store).
func (s *Server) startPrefsOf(user string) agentprefs.Prefs {
	if s.AgentPrefs == nil {
		return agentprefs.Prefs{}
	}
	return s.AgentPrefs.Get(user)
}

// startPick resolves the start p's agent would make on tile — sug being
// what its body names, person what the person picked on the approval (nil:
// nothing yet). why is set when no coding agent may run there.
func (s *Server) startPick(p auth.Principal, tile string, sug startSuggestion, person *delegation.StartChoice) (startPick, string) {
	def := s.startDefaults(p, tile)
	if len(def.Harnesses) == 0 {
		return startPick{}, cmp.Or(def.Why, "no coding agent may run on "+tile)
	}
	prefs := s.startPrefsOf(p.UserID)
	var tileChoice *agentprefs.TileStart
	if ts, ok := prefs.AgentSessions.Tiles[tile]; ok {
		tileChoice = &ts
	}
	allowed := func(id string) bool { _, ok := def.of(id); return id != "" && ok }
	// a suggestion is of something that exists and may run there, or the start is refused as before D250
	if sug.Harness != "" {
		prov, ok := agent.Lookup(sug.Harness)
		switch {
		case !ok:
			return startPick{}, "unknown coding agent \"" + sug.Harness + "\" (GET /api/xbin/agent/providers lists them)"
		case !allowed(sug.Harness):
			return startPick{}, prov.Name + " may not run on " + tile + ": " + cmp.Or(def.Why, "the tile's rules don't allow it")
		case sug.Mode != "" && !hasMode(modesOf(prov), sug.Mode):
			if _, err := prov.ResolveMode(sug.Mode); err != nil {
				return startPick{}, err.Error()
			}
		}
	}
	out := startPick{From: map[string]string{}}
	// the coding agents, with what may be picked of each
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for _, h := range def.Harnesses {
		prov, ok := agent.Lookup(h.ID)
		if !ok {
			continue
		}
		c := harnessChoice{ID: h.ID, Name: h.Name, DefaultMode: workMode(prov), Modes: modesOf(prov), NoSignIn: h.NoSignIn, Net: def.netFor(h.ID)}
		c.Models = []modelChoice{{ID: ""}}
		if s.Term != nil && h.NoSignIn {
			if ms, _, ok := s.Term.ConnectorModels(ctx, personOf(p).UserID, tile, prov); ok {
				c.ModelsKnown = true
				for _, m := range ms {
					if modelIDOK(m) { // (as a CLI's configuration takes them: sdkacp.ValidConnectorModel)
						c.Models = append(c.Models, modelChoice{ID: m, From: "connector"})
					}
				}
			}
		}
		// what the person keeps, and what the agent suggests: listed where nothing narrower is known, and said as
		// theirs where the connector's list has it (the first to name a model keeps it)
		add := func(id, from string) {
			i := slices.IndexFunc(c.Models, func(m modelChoice) bool { return m.ID == id })
			switch {
			case id == "" || !modelIDOK(id): // (a stored model that isn't a model id: never offered, never echoed)
			case i >= 0 && c.Models[i].From == "connector":
				c.Models[i].From = from
			case i < 0 && !c.ModelsKnown:
				c.Models = append(c.Models, modelChoice{ID: id, From: from})
			}
		}
		if tileChoice != nil && tileChoice.Harness == h.ID {
			add(tileChoice.Model, fromTile)
		}
		add(prefs.Harnesses[h.ID].Model, fromPreference)
		if sug.Harness == "" || sug.Harness == h.ID {
			add(sug.Model, fromAgent)
		}
		c.Model, c.ModelFrom = modelFor(c, sug, tileChoice, prefs)
		if s.Term != nil {
			signIn, offer, trust := s.approvalSignIn(p, tile, prov)
			c.SignIn, c.SignInID = signIn, offer
			if tl := trustLine(trust); tl != nil {
				c.SignInTrust = tl
			}
		}
		out.Harnesses = append(out.Harnesses, c)
	}
	// the coding agent
	switch {
	case person != nil && allowed(person.Provider):
		out.Harness, out.From["harness"] = person.Provider, fromPerson
	case tileChoice != nil && allowed(tileChoice.Harness):
		out.Harness, out.From["harness"] = tileChoice.Harness, fromTile
	case allowed(prefs.AgentSessions.Harness):
		out.Harness, out.From["harness"] = prefs.AgentSessions.Harness, fromPreference
	case allowed(sug.Harness):
		out.Harness, out.From["harness"] = sug.Harness, fromAgent
	default:
		out.Harness, out.From["harness"] = def.Harness, fromDefault
	}
	hc := out.Harnesses[slices.IndexFunc(out.Harnesses, func(c harnessChoice) bool { return c.ID == out.Harness })]
	prov, _ := agent.Lookup(out.Harness)
	sameSug := sug.Harness == "" || sug.Harness == out.Harness
	// its mode: any of its modes is a choice (D251) — a bypass one only by the person's own pick on the sheet
	choice := func(m string) bool { return m != "" && hasMode(hc.Modes, m) && !explicitMode(hc.Modes, m) }
	switch {
	case person != nil && person.Provider == out.Harness && hasMode(hc.Modes, person.Mode):
		out.Mode, out.From["mode"] = person.Mode, fromPerson
	case tileChoice != nil && tileChoice.Harness == out.Harness && choice(tileChoice.Mode):
		out.Mode, out.From["mode"] = tileChoice.Mode, fromTile
	case choice(prefs.AgentSessions.Modes[out.Harness]):
		out.Mode, out.From["mode"] = prefs.AgentSessions.Modes[out.Harness], fromPreference
	case sameSug && choice(sug.Mode):
		out.Mode, out.From["mode"] = sug.Mode, fromAgent
	default:
		out.Mode, out.From["mode"] = hc.DefaultMode, fromDefault
	}
	if sameSug && sug.Mode != "" && explicitMode(hc.Modes, sug.Mode) && out.From["mode"] != fromPerson {
		out.ModeNotTaken = sug.Mode
	}
	_ = prov
	// its model (D380): the person's pick on the approval; else what the chain preselects for this coding agent
	// (modelFor). Their own stays in the list, said as theirs
	if person != nil && person.Provider == out.Harness && hasModel(hc.Models, person.Model) {
		out.Model, out.From["model"] = person.Model, fromPerson
	} else {
		out.Model, out.From["model"] = hc.Model, hc.ModelFrom
	}
	out.ModelNotTaken = modelNotTaken(sug, out, hc)
	return out, ""
}

// modelFor is the model the chain preselects for coding agent c and where it
// came from (D380): the model the start names, where it can be picked for c —
// named with c or with none, and in c's list — else the person's own for c
// (this tile's remembered model when the tile's choice is c, their
// preference), else c's default (""). A suggestion that is their own model
// too is said as theirs. A stored model that isn't a model id counts as none
// (modelIDOK; add never lists it either).
func modelFor(c harnessChoice, sug startSuggestion, tileChoice *agentprefs.TileStart, prefs agentprefs.Prefs) (string, string) {
	own, ownFrom := "", fromDefault
	switch {
	case tileChoice != nil && tileChoice.Harness == c.ID && tileChoice.Model != "" && hasModel(c.Models, tileChoice.Model):
		own, ownFrom = tileChoice.Model, fromTile
	case prefs.Harnesses[c.ID].Model != "" && hasModel(c.Models, prefs.Harnesses[c.ID].Model):
		own, ownFrom = prefs.Harnesses[c.ID].Model, fromPreference
	}
	if (sug.Harness == "" || sug.Harness == c.ID) && sug.Model != "" && sug.Model != own && hasModel(c.Models, sug.Model) {
		return sug.Model, fromAgent
	}
	return own, ownFrom
}

// modelNotTaken is xbind's line for the model sug names when pick isn't
// preselected on it ("" when it is, or the person picked): it isn't offered
// for the coding agent selected (hc: a list xbind knows that lacks it), or
// it was named with another coding agent (D380). The sheet shows it beside
// the model; a plan's line says it.
func modelNotTaken(sug startSuggestion, pick startPick, hc harnessChoice) string {
	switch {
	case sug.Model == "" || pick.Model == sug.Model || pick.From["model"] == fromPerson:
		return ""
	case sug.Harness != "" && sug.Harness != pick.Harness:
		prov, _ := agent.Lookup(sug.Harness)
		return "Your agent suggested " + sug.Model + " with " + cmp.Or(prov.Name, sug.Harness) + ", not " + hc.Name + "."
	}
	return "Your agent suggested " + sug.Model + ", which isn't offered for " + hc.Name + " here."
}

// pickRefusal is why the person's pick on an approval isn't one they may
// make by hand on tile ("" it is): a coding agent the tile's orgs allow
// and they may start there, one of its modes, one of the models offered.
func pickRefusal(pick startPick, c delegation.StartChoice, tile string) string {
	i := slices.IndexFunc(pick.Harnesses, func(h harnessChoice) bool { return h.ID == c.Provider })
	if i < 0 {
		return "harness: " + c.Provider + " isn't a coding agent you may start on " + tile + " (the approval lists them)"
	}
	h := pick.Harnesses[i]
	if !hasMode(h.Modes, c.Mode) {
		return "mode: " + h.Name + " has no mode " + quoteOr(c.Mode, "(none)") + " here (the approval lists its modes)"
	}
	if !hasModel(h.Models, c.Model) {
		return "model: " + quoteOr(c.Model, "(none)") + " isn't a model offered for " + h.Name + " on " + tile + " (the approval lists them)"
	}
	return ""
}

// bodyOfPreview is a start's body as its card shows it — for a request
// whose body xbind no longer keeps (used: its hash is what the ticket binds)
// — with the agent's suggestion where the card says what it was.
func bodyOfPreview(shown map[string]any) []byte {
	m := map[string]any{"cwd": shown["tile"], "kind": term.KindAgent, "prompt": shown["prompt"]}
	for _, k := range []string{"net", "api", "vm", "gpu", "name"} {
		if v, ok := shown[k]; ok && v != "" && v != nil {
			m[k] = v
		}
	}
	if sg, _ := shown["suggested"].(map[string]any); sg != nil {
		m["provider"], m["model"], m["mode"] = sg["harness"], sg["model"], sg["mode"]
	}
	b, _ := json.Marshal(m)
	return b
}

// ownFields is what of pick c the person changed on the sheet that showed
// them shown: a coding agent other than the one shown, and a model or mode
// other than what came with it — the one shown, or for a coding agent they
// switched to, the model the chain preselects for it (D380; its default
// counts as come with it too) and its default mode (D250 review M1: a
// field left at its preselection — the agent's suggestion included — is
// not theirs to have remembered).
func ownFields(shown map[string]any, harnesses []harnessChoice, c delegation.StartChoice) []string {
	sp, _ := shown["provider"].(string)
	baseMode, _ := shown["mode"].(string)
	baseModel, _ := shown["model"].(string)
	var own []string
	switched := c.Provider != sp
	if switched {
		own = append(own, "harness")
		baseModel, baseMode = "", ""
		if i := slices.IndexFunc(harnesses, func(h harnessChoice) bool { return h.ID == c.Provider }); i >= 0 {
			// what came with it: its default mode, and the model the chain preselects for it (D380) — the agent's
			// suggestion left as it came isn't theirs; its default, the model a sheet before D380 reset to, isn't either
			baseModel, baseMode = harnesses[i].Model, harnesses[i].DefaultMode
		}
	}
	if c.Model != baseModel && !(switched && c.Model == "") {
		own = append(own, "model")
	}
	if c.Mode != baseMode {
		own = append(own, "mode")
	}
	return own
}

// rememberedOf is what "Remember for this tile" keeps of c on top of prev
// (D250 review M1): only the fields the person changed (c.Own) — a model or
// a mode with the coding agent it is of; any mode but a bypass one, which
// is named on each approval (D251; the store drops it again). ok false:
// nothing of theirs is left to keep.
func rememberedOf(prev *agentprefs.TileStart, c delegation.StartChoice) (agentprefs.TileStart, bool) {
	prov, _ := agent.Lookup(c.Provider)
	own := slices.DeleteFunc(slices.Clone(c.Own), func(f string) bool { return f == "mode" && !prov.Safe(c.Mode) })
	if len(own) == 0 {
		return agentprefs.TileStart{}, false
	}
	ts := agentprefs.TileStart{Harness: c.Provider}
	if prev != nil && prev.Harness == c.Provider {
		ts = *prev
	}
	if slices.Contains(own, "model") {
		ts.Model = c.Model
	}
	if slices.Contains(own, "mode") {
		ts.Mode = c.Mode
	}
	return ts, true
}

func quoteOr(v, none string) string {
	if v == "" {
		return none
	}
	return `"` + v + `"`
}

// continuable is session sid as a start of p's agent on tile may continue
// it (D250) — what the approval shows of it — or why it may not: only a
// live session of the person's that this agent started, on that tile,
// idle (not working, not waiting for its person).
func (s *Server) continuable(p auth.Principal, sid, tile string) (map[string]any, string) {
	if s.Term == nil || p.Agent == "" {
		return nil, "there is no session to continue here"
	}
	info, live := s.Term.Info(sid)
	if !live {
		return nil, "that session ended"
	}
	mine := false
	for _, si := range s.Term.ListFor(term.HomeKey(personOf(p)), "", nil) {
		mine = mine || si.ID == sid
	}
	switch {
	case !mine || s.Term.AgentOrigin(sid) != p.Agent:
		return nil, "that session isn't one this agent started for its person"
	case s.sessionTile(info.Cwd) != tile:
		return nil, "that session is on another tile"
	case info.Kind != "agent" || info.Status != "idle" || info.Pending > 0 || info.Questions > 0:
		return nil, "that session is busy (working, or waiting for its person)"
	}
	// what the follow-up tells it goes to THAT session's model: judged on its live source, as a message to it is
	// (D250 review M3), never on what a new start there would run on
	if why := s.sendRefusal(p, s.liveTarget(sid, info)); why != "" {
		return nil, why
	}
	prov, _ := agent.Lookup(info.Provider)
	out := map[string]any{"session": sid, "provider": info.Provider, "providerName": cmp.Or(prov.Name, info.Provider), "mode": info.Mode, "asks": prov.Asks(info.Mode),
		"model": info.Model, "name": info.Name, "started": info.Created, "since": info.LastActive, "signIn": "",
		// its own reach, as xbind runs it: the network scope (id and label) and whether it holds a tile-API token —
		// facts of the session the sheet shows in place of a new one's Network and Other tiles rows (D253 re-review 3)
		"net": info.Net, "netLabel": info.Label, "api": info.API}
	if id := s.Term.SigninIDOf(sid); id != "" {
		// it carries the person's saved sign-in: a fact the sheet shows — they ticked it when the session started, and a
		// follow-up is the same session doing more of what they approved (D251: no tick again). By id, as a start's
		// offer is: the label is drawn from the person's own list (the session's view doesn't name it to its agent)
		out["signIn"], out["signInId"] = "saved", id
	}
	return out, ""
}

// continueSigninStill is why an approved follow-up can't go into live
// session as approved ("" it can): it carries another saved sign-in than
// the one its approval showed (approved: the approval's session preview) —
// no tick is asked for one it carried then (D251), but the session must
// still be the one shown.
func continueSigninStill(live, approved map[string]any) string {
	id, _ := live["signInId"].(string)
	if shown, _ := approved["signInId"].(string); id != shown {
		return "the session your person chose to continue carries another sign-in than the one they were shown: file the start again"
	}
	return ""
}

// pickBody is what an approval's body says of a start's choices (D250).
type pickBody struct {
	Harness, Model, Mode *string
	Remember             bool
	Continue             *bool
	Knows                []string
	Seen                 *seenBasis
}

// seenBasis is what the sheet showed of what xbind resolves again when the
// approval is decided (D250 review L2): the saved sign-in it offered ("" none)
// and the network. A client that sends it is held to it.
type seenBasis struct {
	SignInID *string `json:"signInId"`
	Net      *string `json:"net"`
	// Harness and Mode: for a continue, the session's own as the sheet
	// showed them (D251) — it must still be that session
	Harness *string `json:"harness,omitempty"`
	Mode    *string `json:"mode,omitempty"`
	// TextLen: how much of the text — a start's brief, a follow-up's, a
	// message's — was on screen when the person clicked, in bytes (UTF-8):
	// the part their client showed, the first lines of a clipped one (D251
	// review H1, D252). Allowed only when that is all of it; another length
	// is refused, nothing decided. Required with knows "seen-text"
	// (seenTextRefusal); absent from a client without it (an older one):
	// then only a text that fits what such a client showed before Show all
	// (oldClip) is decided.
	TextLen *int `json:"textLen,omitempty"`
}

// knowsSeenText is the approve's word that its seen.textLen says how much
// of the text was on screen when its person clicked (D252): with it the
// length is required wherever there is a text.
const knowsSeenText = "seen-text"

// basis: seen says something of what is resolved again (a sign-in, the
// network, a continued session) — not only how much text was on screen.
func (b *seenBasis) basis() bool {
	return b != nil && (b.SignInID != nil || b.Net != nil || b.Harness != nil || b.Mode != nil)
}

// approvalText is the text approving req sends ("" none): a start's brief,
// a message — as xbind read them when the request was filed.
func approvalText(req delegation.Request) string {
	switch req.Kind {
	case delegation.KindSession:
		s, _ := req.Preview["session"].(map[string]any)
		t, _ := s["prompt"].(string)
		return t
	case delegation.KindMessage:
		m, _ := req.Preview["message"].(map[string]any)
		t, _ := m["text"].(string)
		return t
	}
	return ""
}

// seenTextRefusal is why an approve or a Try again of req can't be
// decided for what its client said of the text ("" it can) — a message's,
// or what a start or a continue tells its session first (approvalText):
//
//   - a client that knows "seen-text" says how much of it was on screen
//     (400 without), and it must have been all of it (409, seenChanged
//     "text": nothing decided; D252);
//   - a client that doesn't — every one up to v0.3.84 — showed the first
//     oldClip characters of a text (code points, as it clipped them) until
//     its person pressed Show all, and says nothing of it: a longer text is
//     refused from it (409, seenChanged "text": nothing decided), a text
//     that fits decided as before (D253, the re-review's 2);
//   - the app up to v0.3.84 shows no message to a tile agent at all (it
//     didn't know the kind): its Allow of one without the word is refused,
//     whatever its length (409: decide it on the web; D252).
//
// The rule is the same for every client; what the words tell its person to
// do keys on the session type: app — a bearer session, which only the xbin
// app holds (heldByApp) — updates the app or decides on the web; a cookie
// session is a browser's, whose page reloads into one that says the word.
//
// approveTakes is what this xbind takes of an approve's and a Try again's
// body beyond v0.3.84's — said in GET /delegate/state (`takes`), so a
// client newer than its xbind sends only what it takes and declines what
// it can't have honoured, rather than send and strip (D253): seen-text
// (seen.textLen, D252), seen-session (a continue's seen.harness and mode,
// D251), retry-continue (a Try again's continue), device-message (an app
// that says seen-text decides a message), seen-text-kinds (seen.textLen is
// held for a tile call's, a new tile's, a web page's and an MCP tool's
// text too: boundText, D266), signin-with-start (approving a start accepts
// the saved sign-in its sheet named, unless it says signin: false — D268,
// signinUse), deny-note (a deny or a reject takes {note}: the person's words
// for their agent — D269, delegatenote.go; an xbind before it refuses the
// field, so an app sends one only where this is listed), plan-seen (a
// plan's apply takes seen {"<n>": {signInId}}: the sign-in each start line
// whose sign-in it accepts showed on its review — D268, planTicks; an xbind
// before it refuses the field).
var approveTakes = []string{knowsSeenText, "seen-session", "retry-continue", "device-message", "seen-text-kinds", knowsSigninStart, "deny-note", "plan-seen"}

// oldClip is how much of a text a client up to v0.3.84 showed before Show
// all: its CLIP, in characters (code points).
const oldClip = 4000

// heldByApp: p is a session the xbin app holds — a bearer session, its
// device's ("device") or its password/SSO one before a device is enrolled
// ("app"); a browser's is a cookie session ("session", auth sessions.go).
func heldByApp(p auth.Principal) bool { return p.Via == "device" || p.Via == "app" }

// olderClient is a refusal's words for a client older than this xbind,
// what being what it couldn't say: a browser's page reloads into this
// xbind's; the app is updated, or the request decided on the web.
func olderClient(app bool, what string) string {
	if app {
		return what + ": update the app, or decide this one on the web — nothing was decided"
	}
	return what + ": reload this page, then decide — nothing was decided"
}

func seenTextRefusal(req delegation.Request, seen *seenBasis, knows []string, app bool) (int, string) {
	text := approvalText(req)
	says := slices.Contains(knows, knowsSeenText)
	switch {
	case text == "":
		return 0, ""
	case says && (seen == nil || seen.TextLen == nil):
		return http.StatusBadRequest, `an approval that knows "seen-text" says how much of the text was on screen when its person allowed it: seen {textLen}`
	case app && req.Kind == delegation.KindMessage && !says:
		return http.StatusConflict, "this app can't show a message to a tile agent: decide this one on the web — nothing was decided"
	case !says && utf8.RuneCountInString(text) > oldClip:
		return http.StatusConflict, seenChanged + "text\x00" + olderClient(app, fmt.Sprintf("this sheet doesn't say whether all of this text's %d characters were on screen (it shows the first %d until Show all)", utf8.RuneCountInString(text), oldClip))
	}
	return http.StatusConflict, textSeenRefusal(seen, text)
}

// textSeenRefusal is why seen's text isn't all of text ("" it is, or the
// client said nothing of it).
func textSeenRefusal(seen *seenBasis, text string) string {
	if seen == nil || seen.TextLen == nil || *seen.TextLen == len(text) {
		return ""
	}
	return seenChanged + "text\x00" + fmt.Sprintf("not all of the text this would send was on screen (%d of its %d bytes): show all of it, then allow — nothing was decided", *seen.TextLen, len(text))
}

// boundText is the text a person reads of a request whose approval sends
// no brief and no message but binds a text all the same, as xbind shows it
// ("" none): a tile call's body and a new tile's body when they are text,
// a web page's address, an MCP tool's arguments (preview.arguments). A
// client that knows "seen-text" says how much of it was on screen — a
// sheet's Allow, and a row of Waiting for you that offers Allow once
// (D266) — and is held to all of it (boundTextRefusal). Unlike
// approvalText it holds no client that doesn't say the word: such a
// client's Allow of these kinds is decided as before.
func boundText(req delegation.Request) string {
	switch req.Kind {
	case delegation.KindCall, delegation.KindTemplate:
		if req.BodyBinary || !req.BodyShown {
			return ""
		}
		return req.Body
	case delegation.KindWeb:
		u, _ := req.Preview["url"].(string)
		return u
	case delegation.KindMCP:
		a, _ := req.Preview["arguments"].(string)
		return a
	}
	return ""
}

// approveTextRefusal is why an approve of req can't be decided for what
// its client said of the text ("" it can): a message's (seenTextRefusal),
// and the other kinds' bound text (boundTextRefusal). A start's brief is
// its pick's to judge (startPickFor).
func approveTextRefusal(req delegation.Request, seen *seenBasis, knows []string, app bool) (int, string) {
	switch req.Kind {
	case delegation.KindMessage:
		return seenTextRefusal(req, seen, knows, app)
	case delegation.KindSession:
		return 0, ""
	}
	return boundTextRefusal(req, seen, knows)
}

// boundTextRefusal: with knows "seen-text", the length of req's bound text
// on screen is required (400 without) and must be all of it (409, seenChanged
// "text": nothing decided — D266); without the word, nothing is asked.
func boundTextRefusal(req delegation.Request, seen *seenBasis, knows []string) (int, string) {
	text := boundText(req)
	switch {
	case text == "" || !slices.Contains(knows, knowsSeenText):
		return 0, ""
	case seen == nil || seen.TextLen == nil:
		return http.StatusBadRequest, `an approval that knows "seen-text" says how much of the text was on screen when its person allowed it: seen {textLen}`
	}
	return http.StatusConflict, textSeenRefusal(seen, text)
}

// seenChanged is the refusal of an approval whose sheet showed something
// else than xbind resolves now: "seen\x00<what>\x00<words>" — the handler
// answers 409 {error, changed: <what>, reload: true}, nothing decided.
const seenChanged = "seen\x00"

// refuseSeen answers a refusal of an approve or a Try again: a seenChanged
// one as 409 {error, changed: <what>, reload: true} — nothing decided, the
// sheet reads the request again — any other as an error.
func refuseSeen(w http.ResponseWriter, status int, why string) {
	if what, words, ok := strings.Cut(strings.TrimPrefix(why, seenChanged), "\x00"); ok && strings.HasPrefix(why, seenChanged) {
		WriteJSON(w, status, map[string]any{"error": words, "changed": what, "reload": true, "docs": delegationDocs})
		return
	}
	WriteError(w, status, why, delegationDocs)
}

// seenRefusal is why seen isn't what preview (the session preview of what
// the approval opens) says now ("" it is, or the client sent no basis).
func seenRefusal(seen *seenBasis, preview map[string]any) string {
	if seen == nil {
		return ""
	}
	id, _ := preview["signInId"].(string)
	net, _ := preview["net"].(string)
	harness, _ := preview["provider"].(string)
	mode, _ := preview["mode"].(string)
	switch {
	case seen.SignInID != nil && *seen.SignInID != id:
		return seenChanged + "signin\x00the saved sign-in this start offers changed since your sheet showed it: look again — nothing was decided"
	case seen.Net != nil && *seen.Net != net:
		return seenChanged + "net\x00the network this start would have changed since your sheet showed it: look again — nothing was decided"
	case seen.Harness != nil && *seen.Harness != harness, seen.Mode != nil && *seen.Mode != mode:
		return seenChanged + "session\x00the session this would continue is no longer as your sheet showed it (its coding agent or mode changed): look again — nothing was decided"
	}
	return ""
}

func (b pickBody) picks() bool {
	return b.Harness != nil || b.Model != nil || b.Mode != nil || b.Remember || b.Seen.basis()
}

// choices: the body picks something of a start's (seen alone isn't a pick:
// a message's approval carries its text's length in it).
func (b pickBody) choices() bool {
	return b.Harness != nil || b.Model != nil || b.Mode != nil || b.Remember
}

// startPickOf is the person's pick on the approval of their pending start
// id, validated as theirs by hand, and the request's preview redrawn for
// it — under the conversation that filed it (its scope, taint, model and
// the org rules for its agent), never under the person's own principal,
// which no org rule for agents holds. nil, nil: nothing to pick (not a
// pending start; or an older client that sent nothing — what was shown is
// what opens). why: refused, with status.
func (s *Server) startPickOf(a delegateActor, id string, b pickBody) (*delegation.StartChoice, map[string]any, int, string) {
	req, found := s.Delegation.Request(a.user, id)
	if !found || req.State != delegation.Pending || req.Kind != delegation.KindSession {
		if b.choices() && found && req.Kind != delegation.KindSession {
			return nil, nil, http.StatusBadRequest, "harness, model, mode and remember are a tile agent start's"
		}
		return nil, nil, 0, ""
	}
	return s.startPickFor(a, req, b)
}

// startPickFor is startPickOf for request req as it stands (a pending one;
// a failed one its person tries again, D250 review L3).
func (s *Server) startPickFor(a delegateActor, req delegation.Request, b pickBody) (*delegation.StartChoice, map[string]any, int, string) {
	if req.Kind != delegation.KindSession {
		return nil, nil, http.StatusBadRequest, "harness, model, mode and remember are a tile agent start's"
	}
	shown, _ := req.Preview["session"].(map[string]any)
	offered, _ := shown["continue"].(map[string]any)
	knows := slices.Contains(b.Knows, "continue")
	if status, why := seenTextRefusal(req, b.Seen, b.Knows, heldByApp(a.p)); why != "" { // all of the brief on screen, or nothing (D252)
		return nil, nil, status, why
	}
	if b.Continue != nil && *b.Continue && (offered == nil || !knows) {
		// continuing where xbind offers no session, or from a client that doesn't know the word: its sheet showed
		// something else than this request — never a new session opened quietly instead (D253, the re-review's 1)
		return nil, nil, http.StatusConflict, seenChanged + "session\x00this start offers no session to continue as your sheet showed it: look again — nothing was decided"
	}
	if !b.picks() && !(offered != nil && knows) {
		return nil, nil, 0, "" // an older client, or one that picks nothing: the start as it was shown
	}
	if b.Seen == nil || b.Seen.SignInID == nil || b.Seen.Net == nil {
		// picks, and continuing, are new with D250: every client that makes them draws a sheet, and says what it
		// showed of what is resolved again now (D250 re-review item 5) — without it, what is decided isn't held to it
		return nil, nil, http.StatusBadRequest, `an approval that picks the coding agent, model or mode, or continues a session, says what its sheet showed: seen {signInId, net} — "" for none`
	}
	if resume, _ := shown["resume"].(bool); resume {
		return resumePick(req, shown, b)
	}
	pp := a.p
	pp.Agent, pp.AgentSession = req.Agent, req.Session
	if h, ok := s.Delegation.AgentSession(a.user, req.Agent, req.Session); ok {
		pp.AgentModel = h.Model
	}
	var body struct {
		Cwd, Provider, Mode, Model string
		Options                    map[string]string
	}
	raw := []byte(req.Body)
	if len(raw) == 0 { // a used request keeps its body's hash only (a failed start its person tries again): from its card
		raw = bodyOfPreview(shown)
	}
	_ = json.Unmarshal(raw, &body)
	sug := startSuggestion{Harness: body.Provider, Model: cmp.Or(body.Model, body.Options["model"]), Mode: body.Mode}
	tile := strings.Trim(body.Cwd, "/")
	now, why := s.startPick(pp, tile, sug, nil) // what may be picked now, by the rules as they stand
	if why != "" {
		return nil, nil, http.StatusConflict, "this start can't open as things stand: " + why + " — deny it, and your agent asks again"
	}
	// continuing the agent's own idle session there — the first choice of a client that shows it — unless the
	// person starts a new one, or picks another coding agent: the session keeps its own coding agent, model, mode
	if offered != nil && knows && (b.Continue == nil || *b.Continue) && (b.Harness == nil || *b.Harness == offered["provider"]) {
		sid, _ := offered["session"].(string)
		prov, _ := offered["provider"].(string)
		if _, why := s.continuable(pp, sid, tile); why != "" {
			return nil, nil, http.StatusConflict, "the session this would continue can't be continued now (" + why + "): start a new session instead"
		}
		if !slices.ContainsFunc(now.Harnesses, func(h harnessChoice) bool { return h.ID == prov }) {
			return nil, nil, http.StatusConflict, "the session this would continue runs " + prov + ", which may no longer run on " + tile + ": start a new session instead"
		}
		live, _ := s.continuable(pp, sid, tile)
		mode, _ := offered["mode"].(string)
		model, _ := offered["model"].(string)
		c := delegation.StartChoice{Provider: prov, Mode: mode, Model: model, Continue: sid}
		out := maps.Clone(req.Preview)
		cont := maps.Clone(shown)
		cont["continuing"] = true
		// the sign-in the tick is held to is the session's own (no trust line: it was asked when the session began)
		cont["signInId"], cont["signIn"] = live["signInId"], live["signIn"]
		delete(cont, "signInTrust")
		if why := seenRefusal(b.Seen, map[string]any{"signInId": live["signInId"], "net": shown["net"], "provider": live["provider"], "mode": live["mode"]}); why != "" {
			return nil, nil, http.StatusConflict, why
		}
		out["session"] = cont
		return &c, out, 0, ""
	}
	c := delegation.StartChoice{Provider: now.Harness, Model: now.Model, Mode: now.Mode, Remember: b.Remember}
	if b.Harness != nil && *b.Harness != now.Harness {
		c.Provider, c.Model, c.Mode = *b.Harness, "", ""
		if i := slices.IndexFunc(now.Harnesses, func(h harnessChoice) bool { return h.ID == c.Provider }); i >= 0 {
			c.Mode = now.Harnesses[i].DefaultMode
		}
	}
	if b.Model != nil {
		c.Model = *b.Model
	}
	if b.Mode != nil {
		c.Mode = *b.Mode
	}
	if why := pickRefusal(now, c, tile); why != "" {
		return nil, nil, http.StatusBadRequest, why
	}
	c.Own = ownFields(shown, now.Harnesses, c)
	redrawn, why := s.sessionPreviewFor(pp, raw, &c)
	if why != "" {
		return nil, nil, http.StatusConflict, "this start can't open as you picked it: " + why
	}
	keepBriefLabel(redrawn, shown)
	if why := seenRefusal(b.Seen, redrawn); why != "" {
		return nil, nil, http.StatusConflict, why
	}
	out := maps.Clone(req.Preview)
	out["session"] = redrawn
	return &c, out, 0, ""
}
