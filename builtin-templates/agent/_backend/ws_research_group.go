// ws_research_group.go — research_tiles: one research question over a list
// of tiles (D270). A request that spans tiles ("restyle these six") wants
// the same audit of each; asked one after another, that is six waits and
// six calls the model has to remember to make. Here the question is given
// once and the tiles as a list: each tile gets its own research subagent —
// exactly the one `research` would start (ws_research.go: the same binding
// built from xbind's map, the same reader, the same bounds and queue) — and
// the answers come back together, per tile, in one result.
//
// What a tile can't be researched for (not connected, refused by xbind) is
// said by name in the result's head, never dropped. Past the session's
// limit the rest wait their turn (wsResearchPlace); the call waits for all
// of them, or (wait false) answers at once and each answer arrives later.
package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// wsResearchGroupMax is how many tiles one research_tiles call takes.
const wsResearchGroupMax = 16

// wsResearchGroupBudget is the bytes a group's answers share in its result:
// under a tool result's cap (maxToolResult) with room for the head.
const wsResearchGroupBudget = 14 << 10

func wsResearchGroupTools() []coordTool {
	return []coordTool{{Spec: toolSpec{Type: "function", Function: funcDef{Name: "research_tiles",
		Description: "Ask one research question about several tiles at once: each tile gets its own research subagent (read-only, through xbin, as your person — as research), all asked the same question, side by side; their answers come back together, one per tile. " +
			"Use it whenever a request spans tiles — an audit, a comparison, the same change in several places — instead of research one tile after another. Write the question for one tile and ask for a short answer: each answer in the result is cut to its share (subagent_result <id> reads one whole). " +
			"8 run at once and the rest wait their turn; a tile that can't be researched is named with why. Waits for every answer (up to 10 minutes each) unless wait is false.",
		Parameters: obj([]string{"tiles", "question"}, map[string]any{
			"tiles":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": fmt.Sprintf("the tiles' paths, as workspace_map lists them (at most %d)", wsResearchGroupMax)},
			"question": strProp("what to find out in each tile, with the context it needs — it sees nothing of this conversation"),
			"wait":     map[string]any{"type": "boolean", "description": "wait for every answer (default true)"},
		})}},
		Engine: researchTool(wsResearchTiles)}}
}

// wsGroupTiles is the call's list of tiles: an array of names (a string of
// names separated by commas or lines, as a model sometimes writes it).
func wsGroupTiles(v any) []string {
	var raw []string
	switch x := v.(type) {
	case []any:
		for _, it := range x {
			raw = append(raw, fmt.Sprint(it))
		}
	case []string:
		raw = x
	case string:
		raw = strings.FieldsFunc(x, func(r rune) bool { return r == ',' || r == '\n' })
	}
	var out []string
	for _, name := range raw {
		if name = strings.TrimSpace(name); name != "" && !hasStr(out, name) {
			out = append(out, name)
		}
	}
	return out
}

func wsResearchTiles(e *Engine, ctx context.Context, ts *turnState, tc toolCall, scope any, args map[string]any) (string, error) {
	s, ok := scope.(*wsSession)
	if !ok {
		return "", errors.New("research is a workspace agent's own")
	}
	if e.halted() {
		return "", errors.New("this agent is halted: no research until it is resumed")
	}
	q, err := researchQuestion(str(args["question"]))
	if err != nil {
		return "", err
	}
	names := wsGroupTiles(args["tiles"])
	switch {
	case len(names) == 0:
		return "", errors.New("tiles: the tiles to research, as workspace_map lists them")
	case len(names) > wsResearchGroupMax:
		return "", fmt.Errorf("tiles: at most %d a call — split the list, or narrow it to the tiles the request is about", wsResearchGroupMax)
	}
	wait := args["wait"] != false
	type started struct {
		tile         string
		child, after int64
		link         int64
	}
	var runs []started
	var notDone []string
	seen := map[string]bool{}
	for _, name := range names {
		t, err := wsFindTile(ctx, e.ag, s, name)
		if err != nil {
			err = e.ag.wsToolErr(ctx, s, err, strings.Trim(name, "/"))
			notDone = append(notDone, fmt.Sprintf("- %s: %s", clip(wsPlain(name), 80), clip(wsPlain(err.Error()), 400)))
			continue
		}
		if seen[t.Path] {
			continue // named twice (by path and by name): researched once
		}
		seen[t.Path] = true
		start, err := wsResearchStart(ctx, e.ag, s, t, q, "")
		if err == nil {
			start.Wait, start.Link = false, t.Path
			var r started
			r.child, r.link, r.after, err = e.researchMake(ts, tc, start, false)
			if err == nil {
				r.tile = t.Path
				runs = append(runs, r)
				continue
			}
		}
		notDone = append(notDone, fmt.Sprintf("- %s: %s", t.Path, clip(wsPlain(err.Error()), 400)))
	}
	head := fmt.Sprintf("Research on %d tile(s): %s", len(runs), clip(oneLineTitle(q), 160))
	if len(notDone) > 0 {
		head += fmt.Sprintf("\nNot researched (%d):\n%s", len(notDone), strings.Join(notDone, "\n"))
	}
	if len(runs) == 0 {
		return head, nil
	}
	var ids []string
	queued := 0
	for _, r := range runs {
		id := fmt.Sprintf("#%d %s", r.child, r.tile)
		if r.after != 0 {
			id += fmt.Sprintf(" (queued behind #%d)", r.after)
			queued++
		}
		ids = append(ids, id)
	}
	if !wait {
		return head + "\nStarted in the background: " + strings.Join(ids, ", ") + ". Each answer arrives as a message when it is done.", nil
	}
	links := make([]int64, len(runs))
	for i, r := range runs {
		links[i] = r.link
	}
	limit := max(coordWorkspace.Limits.Research, 1)
	rounds := 1 + (queued+limit-1)/limit
	timeout := int64(coordWorkspace.Limits.ResearchTimeout / time.Second)
	w := waitEntry{TC: tc.ID, Links: links, Need: "all", Deadline: e.unix() + min(int64(rounds)*timeout+30, 3600),
		Head: head, Budget: wsResearchGroupBudget}
	if err := e.fenced(func(t *DB) error {
		if ok, _ := t.setToolPlaceholder(ts.run.ID, tc.ID, "(waiting for research on "+strings.Join(ids, ", ")+"…)"); ok {
			if id, _, err := t.toolResultRow(ts.run.ID, tc.ID); err == nil {
				e.emitMessageID(t, ts.root, ts.run.ID, id)
			}
		}
		return nil
	}); err != nil {
		return "", err
	}
	ts.waits = append(ts.waits, w)
	return "", nil // the placeholder waits; resolveAwait answers it with every tile's answer
}
