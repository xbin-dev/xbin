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
//   - import.update and import.settings are held to the conversation in an
//     admin_propose set too, as a plan's lines are (holdAccessLines,
//     applyChangeSet);
//   - applied, the route's answer is the line's out: {path, pendingGrants}
//     for an import, {tile, deploy, version, held?} for an update, {tile}
//     for settings.

import (
	"encoding/json"
	"strings"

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
// imported tile's update or settings.
func heldInAnySet(kind string) bool {
	switch kind {
	case delegation.KindAccessSet, delegation.KindBuiltinUpdate, delegation.KindImportUpdate, delegation.KindImportSettings:
		return true
	}
	return false
}

// importTileOf is an import.update or import.settings line's tile ("" for
// another kind).
func importTileOf(op delegation.ChangeOp) string {
	if op.Kind != delegation.KindImportUpdate && op.Kind != delegation.KindImportSettings {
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
	default:
		out.Tile = importTileOf(op)
	}
	raw, _ := json.Marshal(out)
	return raw
}
