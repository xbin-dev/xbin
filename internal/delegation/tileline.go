package delegation

// tileline.go — a plan's two lines that switch a tile off or delete it
// (D353; docs/protocol/delegation.md §Lines that disable or delete a tile;
// plans/tile-delete.md). A person's workspace agent never disables or
// deletes anything: it may PROPOSE either as a plan's line, which is words
// until the person approves that line, on xbin's own full review, typing
// the tile's path (a delete) or confirming it explicitly (a disable), after
// a recent sign-in. xbind then makes the act AS THAT PERSON, through the
// route their own click makes it through (POST /lifecycle, POST
// /tiles/delete): the checks of who may are the route's. Such a line is
// never preticked, never covered by a standing approval or anything that
// approves for the person, never asked of an admin, and never approved
// from a notification, a lock screen or an app's quick allow (the
// server's changeset_danger.go).

import (
	"context"
	"encoding/json"
	"strings"
)

// The kinds: tile.disable {tile} applies as POST /lifecycle {component,
// state: "disabled"}; tile.delete {tile} as POST /tiles/delete {tile,
// confirm} — never with wipe: a line has no field for it, and the agent can
// propose nothing that shortens the 7 days a deleted tile is held.
const (
	KindTileDisable = "tile.disable"
	KindTileDelete  = "tile.delete"
)

// DangerKind reports a line that disables or deletes a tile.
func DangerKind(kind string) bool { return kind == KindTileDisable || kind == KindTileDelete }

// MaxDeletesPerPlan: a plan deletes at most one tile (D353; the
// coordinator's default, not the owner's) — each delete is its own review
// line, its path typed, and a plan that empties a workspace takes as many
// reviews as tiles.
const MaxDeletesPerPlan = 1

// TileArgs are a tile.disable or tile.delete line's arguments: the tile,
// and nothing else.
type TileArgs struct {
	Tile string `json:"tile"`
}

// TileOf is a danger line's tile ("" for another kind, or arguments that
// don't parse).
func TileOf(op ChangeOp) string {
	if !DangerKind(op.Kind) {
		return ""
	}
	var a TileArgs
	if json.Unmarshal(op.Args, &a) != nil {
		return ""
	}
	return strings.Trim(strings.TrimSpace(a.Tile), "/")
}

// TileArgsLine is a danger line written from its argument alone — what its
// agent reads of the line (the server's dangerForAgent).
func TileArgsLine(op ChangeOp) string {
	tile := TileOf(op)
	switch {
	case op.Kind == KindTileDelete && tile != "":
		return "Delete the tile " + tile
	case op.Kind == KindTileDelete:
		return "Delete a tile"
	case tile != "":
		return "Disable the tile " + tile
	}
	return "Disable a tile"
}

// DangerOut is what an applied tile.delete line made (ChangeItem.Out): the
// deleted tile's record in the holding area and when its data is wiped —
// until then a workspace admin or its managers restore it.
type DangerOut struct {
	ID      string `json:"id"`
	Tile    string `json:"tile"`
	WipesAt string `json:"wipesAt"`
}

// Danger lists the set's lines that disable or delete a tile and are not
// decided yet (their result empty).
func (c ChangeSet) Danger() []ChangeItem {
	var out []ChangeItem
	for _, it := range c.Items {
		if DangerKind(it.Kind) && it.Result == "" {
			out = append(out, it)
		}
	}
	return out
}

// PlanLine names the plan's line an admin call is made for: the set, the
// line's number and the agent that proposed it. xbind's own apply puts it
// on the call's context (WithPlanLine); a request from outside never
// carries one. The act's record and the audit line name it beside the
// person who approved it.
type PlanLine struct {
	Set   string `json:"set"`
	Line  int    `json:"line"`
	Agent string `json:"agent,omitempty"`
}

type planLineKey struct{}

// WithPlanLine marks ctx as the apply of plan line l.
func WithPlanLine(ctx context.Context, l PlanLine) context.Context {
	return context.WithValue(ctx, planLineKey{}, l)
}

// PlanLineOf is the plan line ctx's call applies (false: none).
func PlanLineOf(ctx context.Context) (PlanLine, bool) {
	l, ok := ctx.Value(planLineKey{}).(PlanLine)
	return l, ok && l.Set != ""
}
