// ws_tools_draft.go — plan drafts as the model uses them (D379; the store
// and its rules: ws_drafts.go): plan_propose keeps every plan it is sent as
// a draft and says so in one closing sentence; plan_propose {from} proposes
// a draft; plan_draft reads one back, or changes a part of it and describes
// it again in the same call — the checks and xbind's dry run of
// plan_propose {from, dry_run: true} — so "change a part, dry-run again" is
// one small call, and proposing it for real costs nothing more.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync/atomic"

	xbin "github.com/xbin-dev/xbin/sdk"
)

func wsDraftTools() []coordTool {
	line := map[string]any{"type": "object", "properties": map[string]any{
		"kind": strProp("the line's kind"), "args": map[string]any{"type": "object"}, "why": strProp("its reason"),
	}}
	return []coordTool{
		{Spec: toolSpec{Type: "function", Function: funcDef{Name: "plan_draft",
			Description: "Read or change a plan draft of this conversation: plan_propose keeps each plan you send as one (p1, p2…), so you never send a plan twice. " +
				"Without ops: the draft as kept, its lines numbered. With ops: changes those lines and describes the plan again, as plan_propose's dry run does — then plan_propose {from} proposes it. " +
				"Nothing is proposed or applied here.",
			Parameters: obj([]string{"draft"}, map[string]any{
				"draft": strProp("the draft's id (p1)"),
				"ops": map[string]any{"type": "array", "minItems": 1, "maxItems": 40,
					"description": "applied in order, to the lines as numbered before this call (adds and drops take effect after the rest): {line, set: {…}} merges into its args (null removes one); {line, args: {…}} replaces them; {line, why}; {line, kind}; {line, drop: true}; {add: {kind, args, why}, after: n} (0: first; none: last); {title}",
					"items": map[string]any{"type": "object", "properties": map[string]any{
						"line": intProp("a line's number"), "set": map[string]any{"type": "object"}, "args": map[string]any{"type": "object"},
						"why": strProp("the line's new reason"), "kind": strProp("the line's new kind"), "drop": boolProp("true: leave the line out"),
						"add": line, "after": intProp("where an added line goes: after this line (0: first)"), "title": strProp("the plan's new title"),
					}}},
			})}},
			Run: wsTool(wsPlanDraftTool)},
	}
}

// --- plan_propose's drafts ----------------------------------------------------------

// wsDraftUse is the draft a plan_propose call keeps or proposes from, and
// what came of it.
type wsDraftUse struct {
	d        *wsDraft
	kept     bool  // this call kept it (the plan was sent inline)
	req      int64 // the request proposed from it (0: none)
	dead     bool  // xbin can't apply a line of it as it stands
	restored bool  // its request ended during the call, which proposed nothing: kept again, unbound
}

type wsDraftKey struct{}

// wsDraftSeamKey carries a test's seam (func(at string)) into a call: "read"
// once {from}'s draft is read, before the plan is checked and proposed;
// "bind" once a proposal is answered and its row added, before its draft
// is bound — where a settle arriving at the wrong moment is forced
// (ws_drafts_test.go). Never set outside the tests.
type wsDraftSeamKey struct{}

func wsDraftSeam(ctx context.Context, at string) {
	if f, _ := ctx.Value(wsDraftSeamKey{}).(func(string)); f != nil {
		f(at)
	}
}

// wsDraftKeepWarned: keeping a draft failed and was logged (once a process).
var wsDraftKeepWarned atomic.Bool

// wsDraftIn is the draft the plan_propose running in ctx keeps or uses (nil none).
func wsDraftIn(ctx context.Context) *wsDraftUse {
	u, _ := ctx.Value(wsDraftKey{}).(*wsDraftUse)
	return u
}

// wsDraftBlocked marks the call's draft as one xbin can't apply a line of.
func wsDraftBlocked(ctx context.Context, blocked bool) {
	if u := wsDraftIn(ctx); u != nil && u.d != nil && blocked {
		u.dead = true
	}
}

// wsDraftProposed binds the call's draft to the request proposed from it
// (before it replaces anything, so a draft that replaces its own request is
// kept) and is the sentence the proposal ends with ("": none was kept).
func (ag *Agent) wsDraftProposed(ctx context.Context, s *wsSession, requestID int64) string {
	u := wsDraftIn(ctx)
	if u == nil || u.d == nil {
		return ""
	}
	wsDraftSeam(ctx, "bind")
	u.req = requestID
	if !ag.db.wsBindDraft(s, u.d, requestID) { // (the request was decided that fast: its draft went with it)
		u.d = nil
		return ""
	}
	n := u.d.Name()
	return fmt.Sprintf("It is request %d, kept as draft %s: to change it, plan_draft {draft: %q, ops: […]}, then plan_propose {from: %q, replaces: %d}.", requestID, n, n, n, requestID)
}

// wsDrafting is plan_propose with drafts: an inline plan is kept as one
// first; {from} proposes a kept one — refused when it is a plan that waits
// and replaces names anything but its request (the same plan filed twice).
func wsDrafting(f func(ctx context.Context, ag *Agent, s *wsSession, c coordCall) (string, error)) func(context.Context, *Agent, *wsSession, coordCall) (string, error) {
	return func(ctx context.Context, ag *Agent, s *wsSession, c coordCall) (string, error) {
		from := ""
		if v := c.Args["from"]; v != nil {
			from = strings.TrimSpace(fmt.Sprint(v))
		}
		if from == "" {
			u, note := &wsDraftUse{}, ""
			if p, ok := wsDraftPlanOf(c.Args); ok {
				// keeping a draft never makes a proposal fail: on an error the call goes on as before drafts, unsaid
				if d, why, err := ag.db.wsKeepDraft(s, p); err != nil {
					if wsDraftKeepWarned.CompareAndSwap(false, true) {
						log.Printf("warn: workspace agent: a plan draft could not be kept, so plan_propose goes on without one (logged once): %v", err)
					}
				} else {
					u.d, u.kept, note = d, d != nil, why
				}
			} else if c.Args["title"] == nil && c.Args["changes"] == nil {
				return "", errors.New("plan_propose takes from (a draft's id, p1) or title and changes")
			}
			out, err := f(context.WithValue(ctx, wsDraftKey{}, u), ag, s, c)
			return wsDraftSaid(ag.db.wsDraftStill(s, u), note, out, err)
		}
		if c.Args["title"] != nil || c.Args["changes"] != nil {
			return "", fmt.Errorf("with from, leave title and changes out: change the draft with plan_draft {draft: %q, ops: […]} first", from)
		}
		d, err := ag.db.wsDraftOf(s, from)
		if err != nil {
			return "", err
		}
		wsDraftSeam(ctx, "read")
		dry := c.Args["dry_run"] == true
		if rep := strings.TrimSpace(fmt.Sprint(orAny(c.Args["replaces"], ""))); d.Request != 0 && !dry {
			if old := ag.db.wsFindReq(s.Run, rep); rep == "" || rep == "0" || old == nil || old.ID != d.Request {
				return "", fmt.Errorf("draft %s is request %d, which waits for your person: proposing it again would file the same plan twice. To change that plan, plan_propose {from: %q, replaces: %d}", d.Name(), d.Request, d.Name(), d.Request)
			}
		}
		args := make(map[string]any, len(c.Args)+1)
		for k, v := range c.Args {
			if k != "from" {
				args[k] = v
			}
		}
		args["title"], args["changes"] = d.Plan.Title, d.Plan.Changes
		u := &wsDraftUse{d: d}
		c.Args = args
		out, err := f(context.WithValue(ctx, wsDraftKey{}, u), ag, s, c)
		return wsDraftSaid(ag.db.wsDraftStill(s, u), "", out, err)
	}
}

// wsDraftStill is u once the call is over. A draft the call used and
// didn't propose, whose row went meanwhile — the request it was bound to
// was decided or withdrawn between the call's read of it and its end (the
// settle deletes the draft bound to it) — is kept again, unbound, as the
// call holds it: the model was using it. (A proposal's draft is written
// whole by its bind, wsBindDraft.)
func (d *DB) wsDraftStill(s *wsSession, u *wsDraftUse) *wsDraftUse {
	if u.d == nil || u.req != 0 || d.wsOne(`SELECT 1 FROM ws_drafts WHERE run_id=? AND owner=? AND n=?`, s.Run, s.Owner, u.d.N) == 1 {
		return u
	}
	if d.wsRestoreDraft(s, u.d) {
		u.restored = true
	} else {
		u.d = nil
	}
	return u
}

// wsDraftSaid ends a plan_propose answer with ONE sentence on its draft:
// where the model learns it can reuse it. A proposal says it itself
// (wsDraftProposed), in place of its own last sentence.
func wsDraftSaid(u *wsDraftUse, note, out string, err error) (string, error) {
	var line string
	switch d := u.d; {
	case d == nil:
		line = note
	case u.req != 0:
	case u.restored:
		line = fmt.Sprintf("Draft %s is kept, no longer that request's: plan_propose {from: %q} files it as a new plan, if it is still wanted.", d.Name(), d.Name())
	case err != nil && !wsPlanRefused(err): // xbind's refusal, a halt: nothing to mend
		if u.kept {
			line = fmt.Sprintf("Kept as draft %s: plan_propose {from: %q} proposes it as it is.", d.Name(), d.Name())
		}
	case err != nil || u.dead:
		if u.kept {
			line = fmt.Sprintf("Kept as draft %s: mend it with plan_draft {draft: %q, ops: […]}, which describes it again; then plan_propose {from: %q}.", d.Name(), d.Name(), d.Name())
		} else {
			line = fmt.Sprintf("Draft %s is unchanged: mend it with plan_draft {draft: %q, ops: […]}.", d.Name(), d.Name())
		}
	case d.Request != 0:
		line = fmt.Sprintf("Draft %s is request %d: plan_propose {from: %q, replaces: %d} files this in its place.", d.Name(), d.Request, d.Name(), d.Request)
	case u.kept:
		line = fmt.Sprintf("Kept as draft %s: plan_propose {from: %q} proposes exactly this; plan_draft {draft: %q, ops: […]} changes a part and describes it again.", d.Name(), d.Name(), d.Name())
	default:
		line = fmt.Sprintf("Draft %s: plan_propose {from: %q} proposes exactly this.", d.Name(), d.Name())
	}
	if line == "" {
		return out, err
	}
	if err != nil {
		return "", &wsWords{msg: wsSentence(wsRefusal(err)) + " " + line, err: err}
	}
	return strings.TrimRight(out, " \n") + " " + line, nil
}

// errWsPlanHalted is plan_propose's refusal while the agent is halted: it
// proposes nothing, though it may still dry-run and change its drafts.
var errWsPlanHalted = errors.New("this agent is halted: nothing is proposed until it is resumed")

// wsPlanRefused: err is plan_propose refusing the plan itself — one of its
// own checks (a line with no why, an unknown kind or template, a tile it
// can't find) — and not xbind refusing the call, the agent halted, or a
// replaces that names no plan of its own (wsReplacing: the plan is fine).
func wsPlanRefused(err error) bool {
	var de *xbin.DelegateError
	var held *wsHeldError
	return !errors.As(err, &de) && !errors.As(err, &held) && !errors.Is(err, errWsPlanHalted) && !errors.Is(err, errWsUnavailable) &&
		!strings.HasPrefix(err.Error(), "replaces: ")
}

// wsSentence is s ended as a sentence.
func wsSentence(s string) string {
	s = strings.TrimRight(s, " \n")
	if strings.HasSuffix(s, ".") {
		return s
	}
	return s + "."
}

// --- plan_draft ---------------------------------------------------------------------

func wsPlanDraftTool(ctx context.Context, ag *Agent, s *wsSession, c coordCall) (string, error) {
	name := ""
	if v := c.Args["draft"]; v != nil {
		name = strings.TrimSpace(fmt.Sprint(v))
	}
	if name == "" {
		return "", errors.New("draft: its id (p1) — plan_propose names it when it keeps one")
	}
	d, err := ag.db.wsDraftOf(s, name)
	if err != nil {
		return "", err
	}
	var ops []map[string]any
	if raw, ok := c.Args["ops"]; ok && raw != nil {
		if coordArgs(map[string]any{"ops": raw}, &struct {
			Ops *[]map[string]any `json:"ops"`
		}{&ops}) != nil {
			return "", errors.New("ops: a list of objects — {line, set}, {line, drop: true}, {add, after}, {title}…")
		}
	}
	if len(ops) == 0 {
		return wsDraftShown(d), nil
	}
	plan, from, err := wsDraftApply(d.Plan, ops)
	if err != nil {
		return "", err
	}
	d.Plan = plan
	if err := ag.db.wsPutDraft(s, d); err != nil {
		return "", err
	}
	// described again, as plan_propose {from, dry_run: true} describes it
	u := &wsDraftUse{d: d}
	args := map[string]any{"title": plan.Title, "changes": plan.Changes, "dry_run": true}
	out, derr := wsScreensOff(wsPlanProposeTool)(context.WithValue(ctx, wsDraftKey{}, u), ag, s, coordCall{Run: c.Run, Cfg: c.Cfg, Scope: c.Scope, Args: args})
	head := fmt.Sprintf("Draft %s changed — %s.\n", d.Name(), wsDraftNumbering(plan, from))
	n := d.Name()
	switch {
	case derr != nil:
		if kind, reason := wsRefusalKind(derr); kind != "" {
			ag.wsNoteRefusal(ctx, s, kind, reason, "")
		}
		if !wsPlanRefused(derr) {
			return head + "It could not be described: " + wsSentence(wsRefusal(derr)), nil
		}
		return head + "As plan_propose would answer it: " + wsSentence(wsRefusal(derr)) + " Mend that with more ops; nothing was proposed.", nil
	case u.dead:
		return head + strings.TrimRight(out, " \n") + " Mend that line with more ops.", nil
	case d.Request != 0:
		return head + strings.TrimRight(out, " \n") + fmt.Sprintf(" plan_propose {from: %q, replaces: %d} files this in place of request %d.", n, d.Request, d.Request), nil
	}
	return head + strings.TrimRight(out, " \n") + fmt.Sprintf(" plan_propose {from: %q} proposes exactly this.", n), nil
}

// wsDraftShown is a draft as kept: its title, then each line's number and
// its kind, args and why as compact JSON.
func wsDraftShown(d *wsDraft) string {
	var b strings.Builder
	state := "unproposed: kept 24 h from its last use"
	if d.Request != 0 {
		state = fmt.Sprintf("request %d, kept while that waits", d.Request)
	}
	fmt.Fprintf(&b, "Draft %s (%s), %d line(s). Title: %s\n", d.Name(), state, len(d.Plan.Changes), wsCompact(d.Plan.Title))
	for i, l := range d.Plan.Changes {
		fmt.Fprintf(&b, "%d %s\n", i+1, wsCompact(l))
	}
	fmt.Fprintf(&b, "Change it with plan_draft {draft: %q, ops: […]}; plan_propose {from: %q} proposes it.", d.Name(), d.Name())
	return b.String()
}

// wsCompact is v as compact JSON, as the model wrote it (no HTML escapes).
func wsCompact(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if enc.Encode(v) != nil {
		return "?"
	}
	return strings.TrimRight(buf.String(), "\n")
}

// wsDraftNumbering is a changed draft's lines in their new numbers: each
// kind, with the number it had when it moved ("was 3") or "new".
func wsDraftNumbering(p wsDraftPlan, from []int) string {
	parts := make([]string, len(p.Changes))
	for i, l := range p.Changes {
		parts[i] = fmt.Sprintf("%d %s", i+1, orStr(clip(l.Kind, 40), "?"))
		switch {
		case from[i] == 0:
			parts[i] += " (new)"
		case from[i] != i+1:
			parts[i] += fmt.Sprintf(" (was %d)", from[i])
		}
	}
	return fmt.Sprintf("now %d line(s): %s", len(p.Changes), strings.Join(parts, ", "))
}

// wsDraftOpKeys are the fields an op may carry.
var wsDraftOpKeys = []string{"line", "set", "args", "why", "kind", "drop", "add", "after", "title"}

// wsDraftApply applies ops to p — to its lines as numbered before them,
// adds and drops after the rest — and is the new plan with, for each of its
// lines, the number it had (0: added). An op that can't apply changes
// nothing: the error names it and why.
func wsDraftApply(p wsDraftPlan, ops []map[string]any) (wsDraftPlan, []int, error) {
	n := len(p.Changes)
	lines := make([]wsDraftLine, n)
	copy(lines, p.Changes)
	title := p.Title
	dropped := map[int]int{} // line → the op that dropped it
	type add struct {
		after int // -1: last
		l     wsDraftLine
	}
	var adds []add
	obj := func(v any) (map[string]any, bool) { m, ok := v.(map[string]any); return m, ok }
	for i, op := range ops {
		at := i + 1
		bad := func(format string, a ...any) error {
			return fmt.Errorf("op %d: "+format+" — nothing was changed", append([]any{at}, a...)...)
		}
		for k := range op {
			if !hasStr(wsDraftOpKeys, k) {
				return p, nil, bad("no field %q (an op has line, set, args, why, kind, drop, add, after or title)", clip(k, 40))
			}
		}
		switch {
		case op["title"] != nil:
			t, ok := op["title"].(string)
			if !ok || len(op) != 1 {
				return p, nil, bad("{title: \"…\"} stands alone")
			}
			title = t
		case op["add"] != nil:
			a, ok := obj(op["add"])
			var l wsDraftLine
			if !ok || coordArgs(a, &l) != nil || len(op) > 2 || len(op) == 2 && op["after"] == nil {
				return p, nil, bad("{add: {kind, args, why}, after: n} — after is the only field beside add")
			}
			after := -1
			if v, has := op["after"]; has && v != nil {
				after = toInt(v)
				if fmt.Sprint(after) != strings.TrimSuffix(fmt.Sprint(v), ".0") || after < 0 || after > n {
					return p, nil, bad("after %v: a line's number, 1 to %d, or 0 for first", v, n)
				}
			}
			adds = append(adds, add{after, l})
		case op["line"] != nil:
			ln := toInt(op["line"])
			if ln < 1 || ln > n || fmt.Sprint(ln) != strings.TrimSuffix(fmt.Sprint(op["line"]), ".0") {
				return p, nil, bad("there is no line %v (the draft has %d)", op["line"], n)
			}
			if by, gone := dropped[ln]; gone {
				return p, nil, bad("line %d is dropped by op %d", ln, by)
			}
			if op["after"] != nil {
				return p, nil, bad("after goes with add")
			}
			l := &lines[ln-1]
			if v, has := op["drop"]; has {
				if v != true || len(op) != 2 {
					return p, nil, bad("{line: %d, drop: true} stands alone", ln)
				}
				dropped[ln] = at
				continue
			}
			if op["set"] != nil && op["args"] != nil {
				return p, nil, bad("set merges and args replaces: one of them")
			}
			if len(op) == 1 {
				return p, nil, bad("says nothing to change on line %d (set, args, why, kind or drop)", ln)
			}
			if v, has := op["args"]; has {
				m, ok := obj(v)
				if !ok {
					return p, nil, bad("args: an object")
				}
				l.Args = m
			}
			if v, has := op["set"]; has {
				m, ok := obj(v)
				if !ok {
					return p, nil, bad("set: an object of the arguments to change")
				}
				merged := map[string]any{}
				for k, x := range l.Args {
					merged[k] = x
				}
				for k, x := range m {
					if x == nil {
						delete(merged, k)
					} else {
						merged[k] = x
					}
				}
				l.Args = merged
			}
			for _, k := range []string{"why", "kind"} {
				if v, has := op[k]; has {
					s, ok := v.(string)
					if !ok {
						return p, nil, bad("%s: a string", k)
					}
					if k == "why" {
						l.Why = s
					} else {
						l.Kind = s
					}
				}
			}
		default:
			return p, nil, bad("nothing to do: give line, add or title")
		}
	}
	// the new order: adds after 0 first, each kept line followed by what is added after it, then what goes last
	var out []wsDraftLine
	var from []int
	put := func(after int) {
		for _, a := range adds {
			if a.after == after {
				out, from = append(out, a.l), append(from, 0)
			}
		}
	}
	put(0)
	for i, l := range lines {
		if _, gone := dropped[i+1]; !gone {
			out, from = append(out, l), append(from, i+1)
		}
		put(i + 1)
	}
	put(-1)
	if len(out) < 1 || len(out) > 20 {
		return p, nil, fmt.Errorf("the draft would have %d line(s), and a plan has 1 to 20 — nothing was changed", len(out))
	}
	return wsDraftPlan{Title: title, Changes: out}, from, nil
}
