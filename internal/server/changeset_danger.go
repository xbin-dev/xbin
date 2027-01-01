package server

// changeset_danger.go — a plan's lines that disable or delete a tile (D353;
// docs/protocol/delegation.md §Lines that disable or delete a tile; the
// kinds: internal/delegation/tileline.go, their description: the broker's
// tileline.go). A person's workspace agent may PROPOSE such a line; it is
// words until that person approves it, and this file holds the approval to
// what makes it safe:
//
//   - PROPOSED: at most one tile.delete line a plan; never a tile the same
//     plan creates or imports, nor one inside or around it; never one tile
//     twice (dangerPlan). Such a line is never a line to ask an admin for:
//     a person who may not do it reads why, and it can't be applied.
//   - APPROVED one line at a time: each chosen line carries its tile's path
//     in the approve's confirm — typed by the person for a delete, given by
//     their explicit confirmation for a disable —, always after a recent
//     sign-in, only from a client that says it draws such lines (knows),
//     and never as part of a request to the admins. Nothing approves one
//     for the person: no standing approval, rule or preference reaches a
//     change set, and an approve without the confirmation is refused whole.
//   - FRESH: the line is described again as the person would make the act
//     now; when that isn't what they were shown (a binding came or went,
//     it is no longer theirs to do), the stored line becomes the fresh
//     description and the approve is refused, nothing applied: the review
//     shows it again and asks again.
//   - MADE AS THE PERSON: through the route their own click goes through
//     (adminCallOut — POST /lifecycle, POST /tiles/delete with what they
//     typed), with the plan's line on the call: the deleted tile's record
//     and the audit line name it beside the person.
//   - TOLD: the agent reads the line, its outcome, and how to undo it by
//     hand (where a deleted tile is restored), never xbind's facts of the
//     tile (dangerForAgent).

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
)

// PlanTargeter tells where a tile.create or tile.import line would make its
// tile, whether or not it can be applied (the broker's PlanTargetOf).
type PlanTargeter interface {
	PlanTargetOf(op delegation.ChangeOp) string
}

// dangerVerb is what a danger line of kind does to its tile, in words.
func dangerVerb(kind string) string {
	if kind == delegation.KindTileDelete {
		return "deletes"
	}
	return "disables"
}

// near reports two tile paths that are the same, or one inside the other.
func near(a, b string) bool {
	return a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}

// dangerPlan holds the plan's next line op (its number n) to the rules of
// a plan that disables or deletes a tile; d is the plan so far. The error
// refuses the proposal: nothing is stored.
func (d *planLines) dangerPlan(n int, op delegation.ChangeOp) error {
	made := ""
	if pt, ok := d.s.ChangeSets.(PlanTargeter); ok && (op.Kind == delegation.KindTileCreate || op.Kind == delegation.KindTileImport) {
		made = pt.PlanTargetOf(op)
	}
	tile := delegation.TileOf(op)
	switch {
	case delegation.DangerKind(op.Kind):
		if op.Kind == delegation.KindTileDelete && d.deletes >= delegation.MaxDeletesPerPlan {
			return fmt.Errorf("line %d (%s): a plan deletes at most %d tile — propose each delete as a plan of its own", n, op.Kind, delegation.MaxDeletesPerPlan)
		}
		for _, l := range d.dangers {
			if tile != "" && l.tile == tile {
				return fmt.Errorf("line %d (%s): line %d already %s %s — a tile is named once", n, op.Kind, l.n, dangerVerb(l.kind), tile)
			}
		}
		for _, m := range d.makes {
			if tile != "" && near(m.tile, tile) {
				return fmt.Errorf("line %d (%s): line %d makes a tile at %s — a plan never %s a tile where it makes one", n, op.Kind, m.n, m.tile, strings.TrimSuffix(dangerVerb(op.Kind), "s"))
			}
		}
	case made != "":
		for _, l := range d.dangers {
			if near(l.tile, made) {
				return fmt.Errorf("line %d (%s): line %d %s %s — a plan never makes a tile where it disables or deletes one", n, op.Kind, l.n, dangerVerb(l.kind), l.tile)
			}
		}
	}
	return nil
}

// dangerKept records the plan's line n once it is described.
func (d *planLines) dangerKept(n int, op delegation.ChangeOp) {
	if delegation.DangerKind(op.Kind) {
		if op.Kind == delegation.KindTileDelete {
			d.deletes++
		}
		d.dangers = append(d.dangers, planTile{n: n, kind: op.Kind, tile: delegation.TileOf(op)})
	}
	if pt, ok := d.s.ChangeSets.(PlanTargeter); ok && (op.Kind == delegation.KindTileCreate || op.Kind == delegation.KindTileImport) {
		if made := pt.PlanTargetOf(op); made != "" {
			d.makes = append(d.makes, planTile{n: n, kind: op.Kind, tile: made})
		}
	}
}

// planTile is a line of the plan so far that names a tile: one it disables
// or deletes, or one it makes.
type planTile struct {
	n          int
	kind, tile string
}

// dangerHidden is a danger line's refusal when its tile is not there or
// not the person's to see: one answer for both (as lineAgentRefusal's) —
// the broker marks it by naming no tile.
func dangerHidden(op delegation.ChangeOp, pv *delegation.ChangePreview, user string) {
	if delegation.DangerKind(op.Kind) && len(pv.Tiles) == 0 && pv.Blocked != "" {
		pv.Blocked, pv.Forbidden = noTileFor(user), false
	}
}

// dangerForAgent is a danger line as its agent reads it: the line, its
// reason, whose it is, its outcome and — once applied — what it made and
// where it is undone. Never xbind's facts of the tile (its bindings, its
// people, what goes with it): the person reads those on their review.
func dangerForAgent(it delegation.ChangeItem) delegation.ChangeItem {
	red := delegation.ChangeItem{N: it.N, ChangeOp: it.ChangeOp, Why: it.Why, Line: delegation.TileArgsLine(it.ChangeOp), Admin: it.Admin, NeedsAdmin: it.NeedsAdmin,
		Result: it.Result, Error: it.Error, Out: it.Out, UndoByHand: it.UndoByHand}
	if it.Blocked != "" {
		red.Blocked = lineBlockedForAgent
	}
	return red
}

// dangerApprove holds an approve of the chosen lines of cs (and the
// person's confirm of each) to the rules of lines that disable or delete a
// tile (the file comment). danger: a chosen line is one — the approve then
// takes the step-up where the workspace asks for it, whatever else it holds. ok false: the refusal is
// written, nothing was applied, and the set waits as it was — or, when a
// line's facts moved, as xbind describes that line now.
func (s *Server) dangerApprove(w http.ResponseWriter, a delegateActor, cs delegation.ChangeSet, chosen []int, confirm map[int]string, knows []string) (danger, ok bool) {
	// a set that holds such a line is approved only where it is drawn for
	// what it is: whatever was chosen of it (an older app shows it as a kind
	// it doesn't know, can't tick it — and would apply the rest past it)
	var unknown []string
	for _, it := range cs.Danger() {
		if !slices.Contains(knows, it.Kind) && !slices.Contains(unknown, it.Kind) {
			unknown = append(unknown, it.Kind)
		}
	}
	if len(unknown) > 0 {
		WriteJSON(w, http.StatusConflict, map[string]any{"error": "this plan holds a line that disables or deletes a tile, which this app or page can't show (" + strings.Join(unknown, ", ") +
			"): review it on xbin's web review, or update the app — nothing was applied", "kinds": unknown, "docs": delegationDocs})
		return false, false
	}
	var lines []int
	for _, n := range chosen {
		if delegation.DangerKind(cs.Items[n-1].Kind) {
			lines = append(lines, n)
		}
	}
	for n := range confirm {
		if !slices.Contains(lines, n) {
			WriteError(w, http.StatusBadRequest, fmt.Sprintf("confirm names line %d, which is no line you chose that disables or deletes a tile", n), delegationDocs)
			return false, false
		}
	}
	if len(lines) == 0 {
		return false, true
	}
	if cs.From != "" || !cs.Plan {
		WriteError(w, http.StatusBadRequest, "a line that disables or deletes a tile is approved by the person whose agent proposed it, on their own plan", delegationDocs)
		return true, false
	}
	// each one confirmed on its own: the tile's path, as the person typed it
	// (a delete) or confirmed it (a disable) — never implied by Apply
	want := map[string]string{}
	for _, n := range lines {
		it := cs.Items[n-1]
		if tile := delegation.TileOf(it.ChangeOp); confirm[n] != tile || tile == "" {
			want[fmt.Sprint(n)] = tile
		}
	}
	if len(want) > 0 {
		WriteJSON(w, http.StatusConflict, map[string]any{"error": "a line that disables or deletes a tile is approved with its tile's path: type it on the line to confirm — nothing was applied",
			"confirm": want, "docs": delegationDocs})
		return true, false
	}
	// what the person was shown must be what the act would do now
	if changed := s.dangerFresh(a, cs, lines); len(changed) > 0 {
		WriteJSON(w, http.StatusConflict, map[string]any{"error": fmt.Sprintf("what line %s does changed since your agent proposed it: read it again, and confirm it again — nothing was applied", joinInts(changed)),
			"changed": changed, "danger": true, "docs": delegationDocs})
		return true, false
	}
	return true, true
}

// dangerFresh describes the chosen danger lines of cs again, as the
// approving person would make the act now, and answers the ones whose
// description moved — stored as described now, for the review to show
// again (a set no longer open is left as it is).
func (s *Server) dangerFresh(a delegateActor, cs delegation.ChangeSet, lines []int) []int {
	person, live := s.currentPerson(a.p)
	agent := s.agentOf(cs, person)
	fresh := map[int]delegation.ChangeItem{}
	for _, n := range lines {
		it := cs.Items[n-1]
		var f delegation.ChangeItem
		var err error
		if live {
			f, _, err = s.planDescriber(person, agent).line(it.ChangeOp, it.Why)
		}
		switch {
		case !live:
			f = it
			f.Blocked = "this account can no longer apply changes"
		case err != nil: // its arguments were fine when it was proposed: the rules of a line moved (an upgrade)
			f = it
			f.Blocked = err.Error()
		}
		f.N = n
		if f.Basis != it.Basis || f.Blocked != it.Blocked || f.Line != it.Line || f.Admin != it.Admin {
			fresh[n] = f
		}
	}
	if len(fresh) == 0 {
		return nil
	}
	_, _ = s.Delegation.UpdateChangeSet(cs.User, cs.ID, func(c *delegation.ChangeSet) error {
		if !c.Open() {
			return delegation.ErrSetNotOpen
		}
		c.Items = slices.Clone(c.Items) // (the store's copy changes when this is written, not under its readers)
		for n, f := range fresh {
			if n <= len(c.Items) && c.Items[n-1].Kind == f.Kind && c.Items[n-1].Result == "" {
				c.Items[n-1] = f
			}
		}
		return nil
	})
	s.delegateEvent(cs.User, "changeset", cs.ID)
	out := make([]int, 0, len(fresh))
	for n := range fresh {
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

// dangerCallOut makes a danger line's act as approver, through the route
// their own click goes through, with the plan's line on the call (the
// record and the audit line name it): a delete with the path they typed —
// the route checks it once more — and its answer kept (the record's id and
// when it is wiped: where it is restored).
func (s *Server) dangerCallOut(ctx context.Context, approver auth.Principal, cs *delegation.ChangeSet, it *delegation.ChangeItem, c delegation.AdminCall, typed string) (int, string, json.RawMessage) {
	ctx = delegation.WithPlanLine(ctx, delegation.PlanLine{Set: cs.ID, Line: it.N, Agent: cs.Agent})
	if it.Kind == delegation.KindTileDelete {
		var body map[string]string
		if json.Unmarshal(c.Body, &body) != nil || body["tile"] == "" {
			return http.StatusBadRequest, "the line's call can't be read", nil
		}
		body["confirm"] = typed
		delete(body, "wipe") // (never there: the line has no field for it)
		delete(body, "confirmWipe")
		c.Body, _ = json.Marshal(body)
	}
	status, msg, out := s.adminCallOut(ctx, approver, c)
	if status >= 300 || it.Kind != delegation.KindTileDelete {
		return status, msg, nil
	}
	var made struct {
		ID      string `json:"id"`
		Tile    string `json:"tile"`
		WipesAt string `json:"wipesAt"`
	}
	_ = json.Unmarshal(out, &made)
	kept, _ := json.Marshal(delegation.DangerOut(made))
	return status, msg, kept
}
