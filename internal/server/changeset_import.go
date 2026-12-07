package server

// changeset_import.go — what the server holds the import lines to, beside
// the broker's description of them (D291; spec of 2026-12-07 §7; the
// broker's importline.go):
//
//   - its AGENT reads of a line it could not apply — an admin's, one that
//     needs an admin, a blocked or a failed one — only what its arguments
//     say, the flags, the result and its out, and of a refusal only the
//     import's own (delegation.ImportRefusal): never xbind's line, which
//     names versions the repository published, nor a route's error, which
//     may carry the repository's or a build's words. Whoever the person is
//     (an admin who lets their agent read admin state too);
//   - a tile.import line STANDS ALONE in its plan: a later line that names
//     the tile it makes, or a path under it, is refused at the proposal —
//     what the tile is (its manifest, its slots) is known only once xbind
//     fetched it, and no line is written by dialing;
//   - import.update, import.settings, import.attach and import.detach are
//     held to the conversation in an admin_propose set too, as a plan's
//     lines are (holdAccessLines, applyChangeSet);
//   - an import.attach line is applied as the route's dry run and then its
//     act, both as the approver, the act naming the commit, the checkpoint
//     and the record's seq the dry run answered (commit, expect, seq): what
//     a protected main requires, and on any tile what keeps a repository that moved in
//     between from putting anything else on main (the act is refused, and
//     nothing changes). The line was written without fetching anything; the
//     dry run is the approver's own look, made as they apply it;
//   - a tile.import and an import.attach line are applied exact
//     (exactCall): the look-up must end on the repository the line showed,
//     or nothing is applied;
//   - applied, the route's answer is the line's out: {path, pendingGrants}
//     for an import, {tile, deploy, version, held?} for an update, {tile,
//     deploy} for an attach, {tile} for settings and a detach.

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
)

// importFailedForAgent is all an agent reads of why an import line failed
// that isn't one of the import's own refusals.
const importFailedForAgent = "xbin couldn't apply it: your person sees why on xbin's review"

// importForAgent is an import line as a person's agent reads it.
func importForAgent(it delegation.ChangeItem) delegation.ChangeItem {
	if !it.Admin && !it.NeedsAdmin && it.Blocked == "" && it.Result != delegation.ItemFailed {
		return it // a line its agent could apply, as xbind wrote it
	}
	red := delegation.ChangeItem{N: it.N, ChangeOp: it.ChangeOp, Why: it.Why, Line: delegation.ImportArgsLine(it.Kind, it.Args),
		Admin: it.Admin, NeedsAdmin: it.NeedsAdmin, Needs: it.Needs, Result: it.Result, Out: it.Out, Of: it.Of}
	switch {
	case it.Blocked == "":
	case delegation.ImportRefusal(it.Blocked):
		red.Blocked = it.Blocked
	default:
		red.Blocked = lineBlockedForAgent
	}
	if it.Result == delegation.ItemFailed {
		red.Error = importFailedForAgent
		if delegation.ImportRefusal(it.Error) {
			red.Error = it.Error
		}
	}
	return red
}

// heldInAnySet: a kind held to its conversation in an admin_propose set
// too, as a plan's line is — a person's access, a builtin's update, an
// imported tile's update, settings, following or stopping.
func heldInAnySet(kind string) bool {
	return kind == delegation.KindAccessSet || kind == delegation.KindBuiltinUpdate || delegation.ImportTileKind(kind)
}

// importTileOf is the tile an import line about a tile that exists names
// (import.update, import.settings, import.attach, import.detach); "" for
// another kind.
func importTileOf(op delegation.ChangeOp) string {
	if !delegation.ImportTileKind(op.Kind) {
		return ""
	}
	var a struct {
		Tile string `json:"tile"`
	}
	_ = json.Unmarshal(op.Args, &a)
	return strings.Trim(strings.TrimSpace(a.Tile), "/")
}

// importNamed is the tile an earlier tile.import line of the plan makes
// (imports) that op names anywhere in its arguments — that path, a path
// under it, or a ref to it (code:…, res:…, …#instance) — or "".
func importNamed(op delegation.ChangeOp, imports []string) string {
	if len(imports) == 0 {
		return ""
	}
	var v any
	if json.Unmarshal(op.Args, &v) != nil {
		return ""
	}
	hit := ""
	var walk func(any)
	walk = func(x any) {
		switch t := x.(type) {
		case string:
			s := strings.TrimSpace(t)
			s = strings.TrimPrefix(strings.TrimPrefix(s, "code:"), "res:")
			s, _, _ = strings.Cut(strings.Trim(s, "/"), "#")
			for _, p := range imports {
				if s == p || strings.HasPrefix(s, p+"/") {
					hit = p
				}
			}
		case []any:
			for _, e := range t {
				walk(e)
			}
		case map[string]any:
			for _, e := range t {
				walk(e)
			}
		}
	}
	walk(v)
	return hit
}

// importOut is what the route answered for an applied import line (pv: the
// line as it was applied), as the line's out.
func importOut(op delegation.ChangeOp, pv delegation.ChangePreview, answer json.RawMessage) json.RawMessage {
	var out delegation.ImportOut
	switch op.Kind {
	case delegation.KindTileImport:
		var a struct {
			Path          string                   `json:"path"`
			PendingGrants []delegation.ImportGrant `json:"pendingGrants"`
		}
		_ = json.Unmarshal(answer, &a)
		out.Path, out.PendingGrants = a.Path, a.PendingGrants
	case delegation.KindImportUpdate:
		var a struct {
			Deploy int64 `json:"deploy"`
		}
		var shown struct {
			Version string `json:"version"`
			Held    bool   `json:"held"`
		}
		_ = json.Unmarshal(answer, &a)
		_ = json.Unmarshal(pv.After, &shown)
		out.Tile, out.Deploy, out.Version, out.Held = importTileOf(op), a.Deploy, shown.Version, shown.Held
	case delegation.KindImportAttach:
		var a struct {
			Deploy int64 `json:"deploy"`
		}
		_ = json.Unmarshal(answer, &a)
		out.Tile, out.Deploy = importTileOf(op), a.Deploy
	default:
		out.Tile = importTileOf(op)
	}
	raw, _ := json.Marshal(out)
	return raw
}

// exactCall is a line's call with exact set: the route's look-up must end
// on the repository the line showed — a move followed, or a go-import page
// naming a repository on another host, is refused (409 elsewhere) and
// nothing is applied; the person sees where it comes from in the create
// dialog, or Follow a git repository… (the review of 2026-12-07, finding 4:
// the line was written without dialing, and named one host).
func exactCall(c delegation.AdminCall) (delegation.AdminCall, map[string]any, error) {
	var body map[string]any
	if err := json.Unmarshal(c.Body, &body); err != nil {
		return c, nil, err
	}
	body["exact"] = true
	c.Body, _ = json.Marshal(body)
	return c, body, nil
}

// importCallOut applies a tile.import line's call as p: POST /imports,
// exact (exactCall).
func (s *Server) importCallOut(ctx context.Context, p auth.Principal, c delegation.AdminCall) (int, string, json.RawMessage) {
	c, _, err := exactCall(c)
	if err != nil {
		return http.StatusBadRequest, "the line's call doesn't parse: " + err.Error(), nil
	}
	return s.adminCallOut(ctx, p, c)
}

// attachCallOut applies an import.attach line's call as p (the file
// comment): POST /imports/attach's dry run, then the act with the commit,
// the checkpoint and the seq it answered — the act installs that commit or
// nothing (D293). Both are exact (exactCall).
func (s *Server) attachCallOut(ctx context.Context, p auth.Principal, c delegation.AdminCall) (int, string, json.RawMessage) {
	c, body, err := exactCall(c)
	if err != nil {
		return http.StatusBadRequest, "the line's call doesn't parse: " + err.Error(), nil
	}
	body["dryRun"] = true
	dry := c
	dry.Body, _ = json.Marshal(body)
	status, msg, answer := s.adminCallOut(ctx, p, dry)
	if status >= 300 {
		return status, msg, answer
	}
	var looked struct {
		Commit     string `json:"commit"`
		Checkpoint string `json:"checkpoint"`
		Seq        *int64 `json:"seq"`
	}
	if err := json.Unmarshal(answer, &looked); err != nil || looked.Commit == "" || looked.Checkpoint == "" || looked.Seq == nil {
		return http.StatusBadGateway, "xbin's look at the repository answered no version to deploy: nothing was changed", nil
	}
	delete(body, "dryRun")
	body["commit"], body["expect"], body["seq"] = looked.Commit, looked.Checkpoint, *looked.Seq
	act := c
	act.Body, _ = json.Marshal(body)
	return s.adminCallOut(ctx, p, act)
}
