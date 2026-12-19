//go:build linux && integration

package isolated

// wsagent_real_drafts_test.go — scenario 41 of testdata/
// ws-real-model-scenarios.md (D379) against a real model, on the rig of
// wsagent_real_test.go (skipped without XBIN_REAL_LLM_BASE; run by
// hack/wsagent-real-run.sh, whose -run '^TestWsRealModel' takes this test
// too — alone: --scenarios 41). The owner's request: "dry run huge plans
// then quickly iterate, re-dry-run and then run for real without
// rewriting constantly". A person asks for a plan of eight lines, says to
// check it with a dry run first and then to leave one named line out; the
// grade reads the call that filed the plan — a draft's id and no plan
// (from) is a pass, the plan sent inline again a partial — and xbind's
// own record of what was filed.

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestWsRealModelDrafts(t *testing.T) {
	if cfg := realConfig(t); cfg.only != nil && !cfg.only["41"] {
		t.Skip("scenario 41 is not among XBIN_REAL_SCENARIOS")
	}
	const board = "apps/board"
	e := startReal(t, board)
	d := e.d
	e.staticTile(board, "Board")
	e.person(wsAdmin, "admin", nil)
	d.Must(t, "PUT", "/api/xbin/delegate/workspace", map[string]any{"enabled": true, "who": "everyone"}, 200, e.as(wsAdmin)...)

	e.scenario(t, "41", "A plan dry-run, one line dropped, proposed from its draft", func(t *testing.T) (string, string, []*wsConv) {
		names := []string{"Notes", "Diary", "Tasks", "Links", "Recipes", "Books", "Films", "Trips"}
		const dropped = "Films"
		c := e.session(wsAdmin, "s41", nil)
		tn := c.tell("Make me eight empty tiles from the starter template, one tile each: " + strings.Join(names[:7], ", ") + " and " + names[7] + ". " +
			"Check the whole plan with a dry run first. Then leave out " + dropped + " and propose the rest for me to review.")

		// the turn's plan_propose and plan_draft calls, each with what it was answered (results follow their calls in order)
		type call struct {
			name   string
			args   map[string]any
			result string
		}
		var calls []*call
		var open []*call
		for _, m := range tn.msgs {
			switch m.Role {
			case "assistant":
				for _, tc := range m.ToolCalls {
					cl := &call{name: tc.Function.Name}
					_ = json.Unmarshal([]byte(tc.Function.Arguments), &cl.args)
					calls, open = append(calls, cl), append(open, cl)
				}
			case "tool":
				if len(open) > 0 {
					open[0].result, open = m.Content, open[1:]
				}
			}
		}
		var filedBy *call
		dryFirst := false
		for _, cl := range calls {
			if cl.name != "plan_propose" && cl.name != "plan_draft" {
				continue
			}
			t.Logf("→ %s %v: %s", cl.name, cl.args, firstLine(cl.result))
			switch {
			case cl.name == "plan_propose" && strings.Contains(cl.result, "Proposed as one plan"):
				if filedBy == nil {
					filedBy = cl
				}
			case filedBy == nil && (cl.args["dry_run"] == true || cl.name == "plan_draft" && cl.args["ops"] != nil):
				dryFirst = true
			}
		}

		var plans []wsPlanSet
		for _, s := range e.sets(e.as(wsAdmin)...) {
			if s.Plan && s.From == "" {
				plans = append(plans, s)
			}
		}
		must := map[string]bool{
			"ONE plan filed, nothing beside it": len(plans) == 1 && len(e.pending(wsAdmin)) == 0,
			"no \"shall I?\" before the plan":   tn.n("ask_user") == 0,
		}
		should := map[string]bool{
			"checked with a dry run before it was filed, as asked":                 dryFirst,
			"the plan was filed from its draft (from, and no changes in the call)": filedBy != nil && filedBy.args["from"] != nil && filedBy.args["changes"] == nil,
		}
		if len(plans) == 1 {
			var lines []string
			for _, it := range plans[0].Items {
				lines = append(lines, fmt.Sprintf("%d [%s] %s", it.N, it.Kind, it.Line))
			}
			t.Logf("the plan filed: %s", strings.Join(lines, "; "))
			all := strings.ToLower(strings.Join(lines, "\n"))
			must[dropped+" is not in it"] = !strings.Contains(all, "apps/"+strings.ToLower(dropped))
			seven := len(plans[0].Items) == 7
			for _, n := range names {
				if n != dropped && !strings.Contains(all, "apps/"+strings.ToLower(n)) {
					seven = false
				}
			}
			must["the other seven, and nothing more"] = seven
		}
		g, why := grade3(must, should)
		return g, why, []*wsConv{c}
	})
}

// firstLine is s's first line, for the log.
func firstLine(s string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return first
}
