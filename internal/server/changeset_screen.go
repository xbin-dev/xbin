package server

// changeset_screen.go — a plan's screen lines (D362, D363; the broker's
// screenline.go describes them, delegation/screenline.go has the kinds;
// docs/protocol/delegation.md §Screens).
//
//   - Each line is described with the tiles the proposing conversation
//     may see and use (screenSees: the per-tile rules of lineAgentRefusal):
//     the others on the screen stay where they are and are never named.
//   - A line on the person's OWN screens is applied by xbind into the
//     approving person's own layout pref — only when that person is the
//     plan's own person (screenCallOut): never an admin's copy of a request,
//     never another person's bucket. Such a line is never an admin's, so it
//     is never sent to the admins; one that needs an admin's earlier line is
//     blocked instead (plan.go line()).
//   - An org's screen or the workspace default is written through PUT
//     /screens/org and PUT /screens/default as the approving person: the
//     route's own rights.
//   - A line on the person's own screens is refused at proposal while they
//     have switched off "Let my agent see and arrange my screens"
//     (agentprefs screens).

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
)

// ScreenLiner describes and applies screen lines (the broker).
type ScreenLiner interface {
	PreviewScreen(p auth.Principal, op delegation.ChangeOp, planned []delegation.PlannedTile, sees func(string) bool) (delegation.ChangePreview, error)
	ApplyOwnScreen(p auth.Principal, op delegation.ChangeOp, sees func(string) bool, pin string) (json.RawMessage, error)
}

// screensOffWords is the refusal of a line on the person's own screens
// while they keep their agent out of them — words the agent passes on.
const screensOffWords = `your person switched off "Let my agent see and arrange my screens" in the workspace agent's preferences: their own screens are not yours to change (an org's screen or the workspace default still can be)`

// screenSees is whether the conversation of a may see — and so arrange — a
// tile on a screen: one that exists, the person may read, and that a line
// of the conversation's may name (lineAgentRefusal's rules, per tile).
// For a set xbind makes (no agent) every tile the person reads.
func (s *Server) screenSees(person auth.Principal, a planAgent) func(string) bool {
	return func(t string) bool {
		t = strings.Trim(t, "/")
		return s.tileExists(t) && person.CanReadTile(t) && s.lineAgentRefusal(a, []string{t}) == ""
	}
}

// previewScreen describes a screen line of a plan for a's conversation.
func (s *Server) previewScreen(person auth.Principal, a planAgent, op delegation.ChangeOp, planned []delegation.PlannedTile) (delegation.ChangePreview, error) {
	sl, ok := s.ChangeSets.(ScreenLiner)
	if !ok {
		return delegation.ChangePreview{}, errors.New("this xbind applies no screen lines")
	}
	if a.p.Agent != "" && delegation.ScreenOwn(op) && !s.AgentPrefs.ScreensAllowed(person.UserID) {
		return delegation.ChangePreview{}, errors.New(screensOffWords)
	}
	return sl.PreviewScreen(person, op, planned, s.screenSees(person, a))
}

// screenStaleWords is what a line on a screen that moved under it says.
const screenStaleWords = "the screen changed since the plan was proposed: nothing was applied — ask your agent to propose it again"

// screenCallOut applies an approved screen line as approver: a line on
// the person's own screens into their own layout — only the plan's own
// person, on their own approve —, any other through its route.
func (s *Server) screenCallOut(ctx context.Context, approver auth.Principal, a planAgent, cs *delegation.ChangeSet, it *delegation.ChangeItem, pv delegation.ChangePreview) (int, string, json.RawMessage) {
	sl, ok := s.ChangeSets.(ScreenLiner)
	if !ok {
		return http.StatusNotImplemented, "this xbind applies no screen lines", nil
	}
	if delegation.ScreenOwn(it.ChangeOp) {
		if cs.From != "" || !(approver.UserID != "" && approver.UserID == cs.User || approver.UserID == "" && s.devOwner(approver)) {
			return http.StatusForbidden, "a line on a person's own screens is applied by that person, from their own plan", nil
		}
		out, err := sl.ApplyOwnScreen(approver, it.ChangeOp, s.screenSees(approver, a), pv.Pin)
		if err != nil {
			return http.StatusConflict, err.Error(), nil
		}
		return http.StatusOK, "", out
	}
	// a shared screen's line is its route's call and no other: what names a
	// person's own layout (ownCall: PUT /prefs/layout, the audit's name for
	// xbind's own write) must never be sent — as a call it would replace
	// their whole layout with its body
	if pv.Call.Method != http.MethodPut || pv.Call.Path != "/screens/org" && pv.Call.Path != "/screens/default" {
		return http.StatusInternalServerError, "this screen line names no route of a shared screen: nothing was applied", nil
	}
	status, msg, out := s.adminCallOut(ctx, approver, pv.Call)
	switch {
	case status == http.StatusConflict:
		return status, screenStaleWords, nil
	case status >= 300:
		return status, msg, nil
	}
	return status, "", screenOut(it.ChangeOp, out)
}

// screenOut is what an applied line on a shared screen made: {screen: ref}.
func screenOut(op delegation.ChangeOp, routeOut json.RawMessage) json.RawMessage {
	var a struct {
		For    string `json:"for"`
		Screen string `json:"screen"`
	}
	_ = json.Unmarshal(op.Args, &a)
	ref := a.Screen
	if op.Kind == delegation.KindScreenNew {
		ref = "default"
		if org, ok := strings.CutPrefix(a.For, "org:"); ok {
			var made struct {
				ID string `json:"id"`
			}
			_ = json.Unmarshal(routeOut, &made)
			ref = "org/" + org + "/" + made.ID
		}
	}
	b, _ := json.Marshal(map[string]string{"screen": ref})
	return b
}

// screenForAgent is a screen line of a set xbind made (an undo) as a
// person's agent reads it: its arguments' line, whose it is and its
// outcome — never the screen's tiles, which the set was described with
// every tile the person reads.
func screenForAgent(it delegation.ChangeItem) delegation.ChangeItem {
	red := delegation.ChangeItem{N: it.N, ChangeOp: it.ChangeOp, Why: it.Why, Line: delegation.ScreenArgsLine(it.ChangeOp), Admin: it.Admin, NeedsAdmin: it.NeedsAdmin,
		Needs: it.Needs, Deferred: it.Deferred, Result: it.Result, Out: it.Out, Of: it.Of}
	if it.Blocked != "" {
		red.Blocked = lineBlockedForAgent
	}
	if it.Error != "" {
		red.Error = "it was not applied"
	}
	return red
}
