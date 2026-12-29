// ws_plan_slots.go — a plan's slots bound ahead (D279; xbind's
// docs/protocol/delegation.md §Lines that wait). A binding of a slot the
// tile's own agent is still to declare waits, and xbind binds it the moment
// the manifest declares exactly that slot — so the tile agent must be told
// exactly what to declare. Before a plan is filed, xbind's dry run says
// which of its lines are such slot waits, and this backend — not the model
// — appends one paragraph to the brief of the agent.start line in each such
// tile, before xbin's standing lines (D270): which slots, declared how. It
// names no provider and no service, so it stays true whatever the person
// ticks on the review; what each slot is for is the agent's own text.
//
// A both-ends wait (D336: the line says what its provider is to provide,
// and neither tile has declared its end) gets that paragraph in the
// consumer's start and its mirror in the provider's: the provide to add,
// exactly as the line pins it — its service and role. That one names
// both, because they are what the person approves: the line takes no pick.
package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// wsSlotParagraph is the paragraph a start's brief gains for the slots a
// plan binds ahead in its tile (in the order the plan binds them).
func wsSlotParagraph(slots []string) string {
	entries := make([]string, len(slots))
	for i, s := range slots {
		entries[i] = fmt.Sprintf("%q: {\"kind\": \"http\"}", s)
	}
	// ("add … keeping what is there": on a tile that exists, "declare interfaces: {…}" read as the whole map would drop its other slots)
	return "Add to \"interfaces\" in this tile's xbin.json, exactly so and keeping what is there: " + strings.Join(entries, ", ") + " — these are the slots your person's plan binds. " +
		"xbin binds each one they approved by itself once the manifest declares it exactly so; until a slot is bound, calls through it fail: show that on the page instead of crashing."
}

// wsProvideParagraph is the paragraph a start's brief gains for what a
// plan's both-ends waits (D336) bind its tile to, as each line pins it:
// the http provide to add, exactly so — each provide once, however many
// lines name it (several consumers of one provider: xbind blocks lines of
// one plan that pin it otherwise), and every tile bound to it.
func wsProvideParagraph(waits []xbin.ChangeSetWait) string {
	var entries, to []string
	for _, w := range waits {
		if e := fmt.Sprintf("%q: {\"kind\": \"http\", \"service\": %q, \"role\": %q}", w.Service, w.Service, w.Role); !slices.Contains(entries, e) {
			entries = append(entries, e)
		}
		if !slices.Contains(to, w.Component) {
			to = append(to, w.Component)
		}
	}
	tiles := strings.Join(to, " and ")
	if len(to) > 2 {
		tiles = strings.Join(to[:len(to)-1], ", ") + " and " + to[len(to)-1]
	}
	return "Add to \"provides\" in this tile's xbin.json, exactly so and keeping what is there: " + strings.Join(entries, ", ") + " — this tile's one http interface, which your person's plan binds " + tiles + " to. " +
		"xbin binds it by itself once both tiles declare their ends exactly so: serve that interface from this tile's backend; another service or role, or a second http interface, is not what was approved, and nothing is bound."
}

// wsIconParagraph is the paragraph the brief of a tile agent a plan starts
// on a tile the same plan makes gains (D369): every tile has an icon, and
// its agent has a sub-agent draw it — the words every place that teaches
// building a tile says (docs/tile-icons.md). This backend adds it, not the
// model, so no new tile's brief lacks it.
const wsIconParagraph = "Every tile has an icon. A tile is not finished without icon.svg at its root. When the tile has none, start with it, before you build: start a sub-agent of your own in the background, which draws while you work — hand it the text of /docs/tile-icon-brief.md, the tile's title and one line on what the tile does. Then check its work with bx icon <tile> until it exits 0, and look at the picture it writes (look-16.png). Only when you have no tool that starts a sub-agent, say so and do the brief yourself as a separate, focused step, first. A sub-agent given another job leaves the icon alone."

// wsIconFor is the icon paragraph when a start line's brief carries it.
func wsIconFor(line map[string]any) string {
	if b, ok := line["brief"].(string); ok && strings.Contains(b, wsIconParagraph) {
		return wsIconParagraph
	}
	return ""
}

// wsWithSlots is brief with the slot paragraph before xbin's standing
// lines, which stay its end (D270: xbind recognises them only there).
func wsWithSlots(brief, para string) string {
	for _, standing := range []string{xbin.BriefStanding, xbin.BriefStandingSeveral} {
		if body, ok := strings.CutSuffix(brief, "\n\n"+standing); ok {
			return body + "\n\n" + para + "\n\n" + standing
		}
	}
	return strings.TrimRight(brief, "\n") + "\n\n" + para
}

// wsLineTile is one tile of an agent.start line: what a paragraph is about.
type wsLineTile struct {
	n    int
	tile string
}

// wsLinesOf are starts' lines, in order.
func wsLinesOf(starts map[int][]string) []int {
	lines := make([]int, 0, len(starts))
	for n := range starts {
		lines = append(lines, n)
	}
	sort.Ints(lines)
	return lines
}

// wsForTile is a paragraph written of "this tile's" for a brief on several
// tiles: it names the one it is about.
func wsForTile(para, tile string, several bool) string {
	if !several {
		return para
	}
	return strings.ReplaceAll(para, "this tile's", tile+"'s")
}

// wsSlotWaits are the slots each agent.start line of a described plan (cs)
// is to declare, a tile at a time: for every line xbind marks as a slot
// wait, the start line in its tile that comes before it (starts: line → its
// tiles), as xbind's own rule picks it — the first.
func wsSlotWaits(cs wsChangeSet, starts map[int][]string) map[wsLineTile][]string {
	out := map[wsLineTile][]string{}
	lines := wsLinesOf(starts)
	for _, it := range cs.Items {
		if it.Kind != "binding.set" || it.Blocked != "" || it.Wait == nil || it.Wait.On != "slot" && it.Wait.On != "both" || it.Wait.Slot == "" {
			continue
		}
		for _, n := range lines {
			if n < it.N && slices.Contains(starts[n], it.Wait.Component) {
				at := wsLineTile{n, it.Wait.Component}
				if !slices.Contains(out[at], it.Wait.Slot) {
					out[at] = append(out[at], it.Wait.Slot)
				}
				break
			}
		}
	}
	return out
}

// wsProvideWaits are the provides each agent.start line of a described plan
// (cs) is to declare: for every line xbind marks as a both-ends wait (D336),
// the start line in its provider that comes before it — the first, as for
// a slot. (wsProvideParagraph says each provide once.)
func wsProvideWaits(cs wsChangeSet, starts map[int][]string) map[wsLineTile][]xbin.ChangeSetWait {
	out := map[wsLineTile][]xbin.ChangeSetWait{}
	lines := wsLinesOf(starts)
	for _, it := range cs.Items {
		if it.Kind != "binding.set" || it.Blocked != "" || it.Wait == nil || it.Wait.On != "both" || it.Wait.Service == "" {
			continue
		}
		for _, n := range lines {
			if n < it.N && slices.Contains(starts[n], it.Wait.Tile) {
				at := wsLineTile{n, it.Wait.Tile}
				out[at] = append(out[at], *it.Wait)
				break
			}
		}
	}
	return out
}

// wsPlanBlocked: a line of the described plan xbind can't apply.
func wsPlanBlocked(cs wsChangeSet) bool {
	return slices.ContainsFunc(cs.Items, func(it xbin.ChangeSetItem) bool { return it.Blocked != "" })
}

// wsPlanSlots describes the plan with xbind's dry run before it is filed
// and amends, in items, the brief of each start whose tile a line binds a
// slot of ahead — or, for a both-ends wait (D336), binds to ahead. It
// answers the dry run (the plan as xbind would describe it, for an answer
// when a line of it is blocked — then nothing is filed) and the lines
// whose brief it amended, with the paragraph. An xbind with
// no dry run describes nothing: the plan is filed as it is (it binds
// nothing ahead).
func (ag *Agent) wsPlanSlots(ctx context.Context, s *wsSession, title string, items []xbin.Change, starts map[int][]string) (*wsChangeSet, map[int]string, error) {
	var cs wsChangeSet
	if err := ag.wsWith(ctx, s, func(sid string) (err error) { cs, err = wsX.DescribePlan(ctx, sid, title, items); return }); err != nil {
		if errors.Is(err, errWsUnavailable) {
			return nil, nil, nil
		}
		return nil, nil, err
	}
	if wsPlanBlocked(cs) {
		return &cs, nil, nil
	}
	paras := map[int][]string{} // a start's paragraphs: the slots its tile is to declare, then what it is to provide (D336)
	slots, waits := wsSlotWaits(cs, starts), wsProvideWaits(cs, starts)
	for _, n := range wsLinesOf(starts) {
		several := len(starts[n]) > 1
		for _, tile := range starts[n] { // its tiles in their order
			if s := slots[wsLineTile{n, tile}]; len(s) > 0 {
				paras[n] = append(paras[n], wsForTile(wsSlotParagraph(s), tile, several))
			}
			if w := waits[wsLineTile{n, tile}]; len(w) > 0 {
				paras[n] = append(paras[n], wsForTile(wsProvideParagraph(w), tile, several))
			}
		}
	}
	amended := map[int]string{}
	for n, ps := range paras {
		if n < 1 || n > len(items) {
			continue
		}
		args, ok := items[n-1].Args.(map[string]any)
		brief, isText := args["brief"].(string)
		if !ok || !isText { // xbind's own brief (an update's): not this backend's to write in
			continue
		}
		para := strings.Join(ps, "\n\n")
		args["brief"] = wsWithSlots(brief, para)
		amended[n] = para
	}
	return &cs, amended, nil
}

// wsBriefShown is a brief as the model is shown it after this backend
// added the slot paragraph: clipped as a template's brief is, and the
// paragraph always in view.
func wsBriefShown(brief, para string) string {
	shown := clip(brief, 2400)
	if para != "" && !strings.Contains(shown, para) {
		shown += "\n[…]\n" + para
	}
	return shown
}
