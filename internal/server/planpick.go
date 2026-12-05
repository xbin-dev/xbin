package server

// planpick.go — the person's pick of a binding's provider (D280;
// docs/protocol/delegation.md §Plans → The person's pick of a provider).
//
// The owner's rule for a plan's review: it comes ready to accept, and the
// person can still change what their agent proposed — with the agent told
// what they approved instead. On the review of their own plan, a binding of
// ONE provider tile to an http slot (declared, or a slot wait) carries
// Change…: the tiles the slot could be bound to instead (…/choices), the
// line as xbind would describe it with one of them (…/describe), and the
// pick goes with Apply (…/approve's picks). Nothing is stored before Apply,
// and nothing reaches the agent until the plan is decided.
//
//   - Only what the conversation could have named. A candidate is a tile
//     the proposing conversation could name on a line (lineAgentRefusal:
//     the person reads it, it is in the conversation's scope, its orgs'
//     agent rules let the agent in), not the consumer, and one that
//     provides http the slot takes (the broker's PickProviders). A pick is
//     no way past the scope a person gave a conversation; while that
//     conversation is over, nothing is offered (409).
//   - Pinned. …/describe answers a pin, a hash of everything the line shows
//     (pickPin); at Apply xbind describes the picked line again and refuses
//     the whole Apply — 409 {error, changed: [n]}, nothing applied — where
//     the pin differs, the line is blocked or is not the person's to apply,
//     or the tile is no longer a candidate.
//   - Applied as picked. The item is rewritten once, before anything runs
//     (args the binding as applied, proposed the agent's own, picked): the
//     step-up, the lines it needs, the stale check, a slot wait's pin, the
//     undo and the audit are the picked line's, as for any line of its kind.
//   - The person's own session only — never the agent's credential, its
//     conversation or its page (403) — and never an admin's copy of a
//     request (from: 400): a request is applied as it was asked, or not.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
)

// maxPickChoices bounds the tiles …/choices lists (more: true beyond).
const maxPickChoices = 50

const kindBindingSet = "binding.set"

// PickSlotter is the broker's side of a pick (plan_pick.go): the slot a
// binding line binds, and the tiles that provide what it takes.
type PickSlotter interface {
	PickSlot(op delegation.ChangeOp, planned []delegation.PlannedTile, slotWait bool) (service, why string)
	PickProviders(consumer, service string) []string
}

func (s *Server) registerPickAPI() {
	s.RegisterAPI("GET /delegate/changesets/{id}/choices", s.apiPlanChoices)
	s.RegisterAPI("POST /delegate/changesets/{id}/describe", s.apiPlanDescribe)
}

// planPick is one line's pick in an approve's body: the provider, and the
// pin …/describe answered for the line with it.
type planPick struct {
	Provider string `json:"provider"`
	Pin      string `json:"pin"`
}

// pickChoice is one tile …/choices offers: xbind's sentence for the line
// with it, and whether that line would be an admin's, wait, or be blocked.
type pickChoice struct {
	Provider   string `json:"provider"`
	Line       string `json:"line"`
	Admin      bool   `json:"admin,omitempty"`
	NeedsAdmin bool   `json:"needsAdmin,omitempty"`
	Waits      bool   `json:"waits,omitempty"`
	Blocked    string `json:"blocked,omitempty"`
}

// pickLine is a line that takes a pick, in its plan's own context.
type pickLine struct {
	ps       PickSlotter
	item     delegation.ChangeItem // as proposed
	d        *planLines            // the lines before it, described as they are now
	consumer string
	proposed string // the provider the agent named
	service  string // what the slot takes ("" none, or a slot still to be declared)
}

// pickLineOf reads line n of cs as one whose provider person may pick, after
// the lines before it — or the answer's status and words.
func (s *Server) pickLineOf(person auth.Principal, cs delegation.ChangeSet, n int) (*pickLine, int, string) {
	ps, ok := s.ChangeSets.(PickSlotter)
	if !ok {
		return nil, http.StatusNotImplemented, "this xbind takes no pick of a provider"
	}
	switch {
	case cs.From != "":
		return nil, http.StatusBadRequest, "this is a request from " + cs.From + ": it is applied as it was asked, or not at all — its lines take no pick"
	case !cs.Plan || cs.Agent == "":
		return nil, http.StatusBadRequest, "only a line of a plan your agent proposed takes a pick"
	case n < 1 || n > len(cs.Items):
		return nil, http.StatusBadRequest, fmt.Sprintf("the plan has no line %d", n)
	case cs.Items[n-1].Result != "":
		return nil, http.StatusBadRequest, fmt.Sprintf("line %d is already decided (%s)", n, cs.Items[n-1].Result)
	}
	agent := s.agentOf(cs, person)
	if agent.gone != "" {
		return nil, http.StatusConflict, agent.gone
	}
	d := s.planDescriber(person, agent)
	for _, it := range cs.Items[:n-1] {
		if err := d.add(it.ChangeOp, it.Why); err != nil {
			return nil, http.StatusConflict, err.Error()
		}
	}
	it := cs.Items[n-1]
	service, why := ps.PickSlot(it.ChangeOp, d.planned, it.Wait != nil && it.Wait.SlotWait())
	if why != "" {
		return nil, http.StatusBadRequest, fmt.Sprintf("line %d takes no pick: %s", n, why)
	}
	var a struct {
		Component string   `json:"component"`
		Provider  string   `json:"provider"`
		Providers []string `json:"providers"`
	}
	_ = json.Unmarshal(it.Args, &a)
	proposed := a.Provider
	if proposed == "" && len(a.Providers) == 1 {
		proposed = a.Providers[0]
	}
	return &pickLine{ps: ps, item: it, d: d, consumer: strings.Trim(a.Component, "/"), proposed: strings.Trim(proposed, "/"), service: service}, 0, ""
}

// candidate reports whether provider is one the line's slot may be bound to
// instead: the proposed one, or a tile the conversation could name on a
// line that provides what the slot takes — never the consumer.
func (s *Server) pickCandidate(pl *pickLine, provider string) bool {
	provider = strings.Trim(provider, "/")
	switch {
	case provider == pl.proposed:
		return true
	case provider == "" || provider == pl.consumer || !slices.Contains(pl.ps.PickProviders(pl.consumer, pl.service), provider):
		return false
	}
	return s.lineAgentRefusal(pl.d.a, []string{provider}) == ""
}

// pickChoices are the line's candidates: the proposed one first, then by
// path, at most maxPickChoices (more: there were others).
func (s *Server) pickChoices(pl *pickLine) (list []string, more bool) {
	list = []string{pl.proposed}
	for _, t := range pl.ps.PickProviders(pl.consumer, pl.service) {
		if t == pl.proposed || s.lineAgentRefusal(pl.d.a, []string{t}) != "" {
			continue
		}
		if len(list) == maxPickChoices {
			return list, true
		}
		list = append(list, t)
	}
	return list, false
}

// describe is the line as xbind describes it with provider, in its plan's
// own context (the earlier lines' creations and starts).
func (pl *pickLine) describe(provider string) (delegation.ChangeItem, error) {
	it, _, err := pl.d.line(withProvider(pl.item.ChangeOp, strings.Trim(provider, "/")), pl.item.Why)
	return it, err
}

// withProvider is binding op with its one provider replaced, in the shape
// the agent wrote it (provider, or providers of one).
func withProvider(op delegation.ChangeOp, provider string) delegation.ChangeOp {
	var args map[string]json.RawMessage
	if json.Unmarshal(op.Args, &args) != nil {
		return op
	}
	if _, many := args["providers"]; many {
		args["providers"], _ = json.Marshal([]string{provider})
	} else {
		args["provider"], _ = json.Marshal(provider)
	}
	op.Args, _ = json.Marshal(args)
	return op
}

// pickPin is everything a line shows its person, hashed: a pick is applied
// only while xbind still describes the line exactly so (D280).
func pickPin(it delegation.ChangeItem) string {
	var wait *delegation.PlanWait
	if it.Wait != nil {
		w := it.Wait.PlanWait
		wait = &w
	}
	b, _ := json.Marshal([]any{it.Line, it.Before, it.After, it.BeforeText, it.AfterText, it.Effects, it.Warnings, it.Admin, it.NeedsAdmin, it.Blocked, it.Later, wait, it.Needs, it.Pin})
	return delegation.BodyHash(b)
}

// proposedProvider is the provider a picked line's agent proposed ("" for
// a line that was not picked): what its log row names.
func proposedProvider(it delegation.ChangeItem) string {
	if !it.Picked {
		return ""
	}
	var a struct {
		Provider  string   `json:"provider"`
		Providers []string `json:"providers"`
	}
	_ = json.Unmarshal(it.Proposed, &a)
	if a.Provider == "" && len(a.Providers) == 1 {
		return a.Providers[0]
	}
	return a.Provider
}

// allowPick takes one of the person's reads of a set's choices or of a
// picked line: as a conversation's dry runs are limited (allowDry).
func (d *delegateRuntime) allowPick(user, set string) (ok bool, wait time.Duration) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.net == nil {
		d.net = map[string]*actBucket{}
	}
	key := "pick\x00" + user + "\x00" + set
	share := d.net[key]
	if share == nil {
		share = &actBucket{}
		d.net[key] = share
	}
	return share.take(d.clock(), planDryShareBurst, planDryShareRefill)
}

// pickOpen is the line a person's read of a pick is about: their own open
// plan's line n, within the reads' limit — or false, answered.
func (s *Server) pickOpen(w http.ResponseWriter, r *http.Request, n int) (*pickLine, bool) {
	a, ok := s.delegateCaller(w, r, true, false, false)
	if !ok {
		return nil, false
	}
	cs, found := s.Delegation.ChangeSet(a.user, r.PathValue("id"))
	if !found || !cs.Open() {
		WriteError(w, http.StatusNotFound, "no such change set waiting for you", delegationDocs)
		return nil, false
	}
	if ok, wait := s.delegateRT.allowPick(a.user, cs.ID); !ok {
		secs := int(wait/time.Second) + 1
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		WriteError(w, http.StatusTooManyRequests, fmt.Sprintf("too many looks at this plan's choices (%d at once, one more every %d s): try again in %d s",
			planDryShareBurst, int(planDryShareRefill/time.Second), secs), delegationDocs)
		return nil, false
	}
	pl, status, msg := s.pickLineOf(a.p, cs, n)
	if pl == nil {
		WriteError(w, status, msg, delegationDocs)
		return nil, false
	}
	return pl, true
}

// apiPlanChoices — GET /delegate/changesets/{id}/choices?n=<n>: the person,
// in their own session. The tiles line n's slot could be bound to instead —
// {n, proposed, choices: [{provider, line, admin?, needsAdmin?, waits?,
// blocked?}], more?}: the proposed one first, then by path; each with
// xbind's sentence for the line with it. 404 for a set that is not open,
// 400 for a line that takes no pick, 409 while the conversation that
// proposed it is over.
func (s *Server) apiPlanChoices(w http.ResponseWriter, r *http.Request) {
	n, _ := strconv.Atoi(r.URL.Query().Get("n"))
	pl, ok := s.pickOpen(w, r, n)
	if !ok {
		return
	}
	list, more := s.pickChoices(pl)
	choices := make([]pickChoice, 0, len(list))
	for _, t := range list {
		it, err := pl.describe(t)
		if err != nil { // (a provider the line can't name at all: said as its refusal)
			choices = append(choices, pickChoice{Provider: t, Blocked: err.Error()})
			continue
		}
		choices = append(choices, pickChoice{Provider: t, Line: it.Line, Admin: it.Admin, NeedsAdmin: it.NeedsAdmin, Waits: it.Wait != nil, Blocked: it.Blocked})
	}
	out := map[string]any{"n": n, "proposed": pl.proposed, "choices": choices}
	if more {
		out["more"] = true
	}
	WriteJSON(w, http.StatusOK, out)
}

// apiPlanDescribe — POST /delegate/changesets/{id}/describe {n, provider}:
// the person, in their own session. Line n exactly as xbind would describe
// it with that provider, in the plan's own context — {n, provider, item,
// pin}; nothing is stored. A provider …/choices would not list is 400.
func (s *Server) apiPlanDescribe(w http.ResponseWriter, r *http.Request) {
	var body struct {
		N        int    `json:"n"`
		Provider string `json:"provider"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if err := DecodeJSON(r, &body); err != nil {
		WriteError(w, http.StatusBadRequest, "need {n, provider}", delegationDocs)
		return
	}
	pl, ok := s.pickOpen(w, r, body.N)
	if !ok {
		return
	}
	if !s.pickCandidate(pl, body.Provider) {
		WriteError(w, http.StatusBadRequest, fmt.Sprintf("%q is not a tile line %d's slot can be bound to here: …/choices lists those", body.Provider, body.N), delegationDocs)
		return
	}
	it, err := pl.describe(body.Provider)
	if err != nil {
		WriteError(w, http.StatusBadRequest, err.Error(), delegationDocs)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"n": body.N, "provider": strings.Trim(body.Provider, "/"), "item": it, "pin": pickPin(it)})
}

// planPicks judges an approve's picks (D280) before anything is decided:
// for each picked line that is chosen, the line as it will be applied —
// rewritten as picked. A pick of the proposed provider, or on a line that
// is not chosen, is no pick. False: refused, and answered — 400 for an
// admin's copy of a request or a line that takes no pick, 409 {error,
// changed: [n]} where a picked line is not as its review showed it, can't
// be applied as picked, or its tile is no longer one it could be bound to.
func (s *Server) planPicks(w http.ResponseWriter, person auth.Principal, cs delegation.ChangeSet, chosen []int, picks map[int]planPick) (map[int]delegation.ChangeItem, bool) {
	if len(picks) == 0 {
		return nil, true
	}
	if cs.From != "" {
		WriteError(w, http.StatusBadRequest, "picks: this is a request from "+cs.From+" — it is applied as it was asked, or not at all", delegationDocs)
		return nil, false
	}
	ns := make([]int, 0, len(picks))
	for n := range picks {
		ns = append(ns, n)
	}
	slices.Sort(ns)
	out := map[int]delegation.ChangeItem{}
	var changed []int
	for _, n := range ns {
		p := picks[n]
		if !slices.Contains(chosen, n) {
			continue // a pick on a line that is not ticked is ignored
		}
		pl, status, msg := s.pickLineOf(person, cs, n)
		switch {
		case pl == nil && status == http.StatusConflict:
			changed = append(changed, n)
			continue
		case pl == nil:
			WriteError(w, status, "picks: "+msg, delegationDocs)
			return nil, false
		case strings.Trim(p.Provider, "/") == pl.proposed:
			continue // the proposed one: the line as it was proposed
		case !s.pickCandidate(pl, p.Provider):
			changed = append(changed, n)
			continue
		}
		it, err := pl.describe(p.Provider)
		if err != nil || it.Blocked != "" || it.NeedsAdmin || pickPin(it) != p.Pin {
			changed = append(changed, n)
			continue
		}
		it.Picked, it.Proposed = true, slices.Clone(pl.item.Args)
		out[n] = it
	}
	if len(changed) > 0 {
		words := make([]string, len(changed))
		for i, n := range changed {
			words[i] = strconv.Itoa(n)
		}
		WriteJSON(w, http.StatusConflict, map[string]any{"error": "line " + strings.Join(words, ", ") + " is not as your review showed it with the tile you picked, or can't be applied with it now: nothing was applied — look at it again",
			"changed": changed, "docs": delegationDocs})
		return nil, false
	}
	return out, true
}
