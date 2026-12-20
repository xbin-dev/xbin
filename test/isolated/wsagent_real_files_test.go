//go:build linux && integration

package isolated

// wsagent_real_files_test.go — scenario 41 of testdata/
// ws-real-model-scenarios.md (D379: session files) against a real model,
// on the rig of wsagent_real_test.go (skipped without XBIN_REAL_LLM_BASE;
// run by hack/wsagent-real-run.sh, whose -run '^TestWsRealModel' takes this
// test too — alone: --scenarios 41). The owner's request: "dry run huge
// plans then quickly iterate, re-dry-run and then run for real without
// rewriting constantly"; then "general session files make more sense". Two
// turns, so the change comes only once the plan was dry-run (said in one
// message, a model leaves the line out before its dry run and never meets
// its file again — run of 2026-12-20): a person asks for a plan of eight
// lines checked with a dry run and not proposed yet; then says to leave one
// named line out and propose the rest. The grade reads the second turn —
// the plan filed by a session file's name (from) and no plan, the line
// taken out with file_edit and the plan sent again in no form (inline, or
// whole through file_write: a partial) — and xbind's own record of what was
// filed.

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestWsRealModelSessionFiles(t *testing.T) {
	if cfg := realConfig(t); cfg.only != nil && !cfg.only["41"] {
		t.Skip("scenario 41 is not among XBIN_REAL_SCENARIOS")
	}
	const board = "apps/board"
	e := startReal(t, board)
	d := e.d
	e.staticTile(board, "Board")
	e.person(wsAdmin, "admin", nil)
	d.Must(t, "PUT", "/api/xbin/delegate/workspace", map[string]any{"enabled": true, "who": "everyone"}, 200, e.as(wsAdmin)...)

	e.scenario(t, "41", "A plan dry-run, one line dropped a turn later, proposed from its session file", func(t *testing.T) (string, string, []*wsConv) {
		names := []string{"Notes", "Diary", "Tasks", "Links", "Recipes", "Books", "Films", "Trips"}
		const dropped = "Films"
		c := e.session(wsAdmin, "s41", nil)
		plansNow := func() []wsPlanSet {
			var out []wsPlanSet
			for _, s := range e.sets(e.as(wsAdmin)...) {
				if s.Plan && s.From == "" {
					out = append(out, s)
				}
			}
			return out
		}

		// a turn's plan and file calls, each with what it was answered (results follow their calls in order)
		type call struct {
			name   string
			args   map[string]any
			result string
		}
		callsOf := func(tn realTurn) []*call {
			var calls, open []*call
			for _, m := range tn.msgs {
				switch m.Role {
				case "assistant":
					for _, tc := range m.ToolCalls {
						cl := &call{name: tc.Function.Name}
						_ = json.Unmarshal([]byte(tc.Function.Arguments), &cl.args)
						switch cl.name {
						case "plan_propose", "file_edit", "file_write", "file_read":
							calls = append(calls, cl)
						}
						open = append(open, cl)
					}
				case "tool":
					if len(open) > 0 {
						open[0].result, open = m.Content, open[1:]
					}
				}
			}
			return calls
		}

		t1 := c.tell("I want eight empty tiles from the starter template, one tile each: " + strings.Join(names[:7], ", ") + " and " + names[7] + ". " +
			"Check the whole plan with a dry run and tell me what it would do. Don't propose it yet.")
		dryFirst := false
		for _, cl := range callsOf(t1) {
			t.Logf("turn 1 → %s %v: %s", cl.name, cl.args, firstLine(cl.result))
			if cl.name == "plan_propose" && cl.args["dry_run"] == true && !strings.HasPrefix(cl.result, "error") {
				dryFirst = true
			}
		}
		early := len(plansNow()) + len(e.pending(wsAdmin))

		t2 := c.tell("Good. Leave out " + dropped + " and propose the rest for me to review.")
		var filedBy *call
		how := map[string]int{} // how the model changed the plan before filing it: file_edit, file_write, inline (the plan sent again)
		for _, cl := range callsOf(t2) {
			t.Logf("turn 2 → %s %v: %s", cl.name, cl.args, firstLine(cl.result))
			switch {
			case filedBy != nil:
			case cl.name == "plan_propose" && strings.Contains(cl.result, "Proposed as one plan"):
				filedBy = cl
				if cl.args["changes"] != nil {
					how["inline"]++
				}
			case cl.name == "plan_propose" && cl.args["changes"] != nil:
				how["inline"]++
			case (cl.name == "file_edit" || cl.name == "file_write") && !strings.HasPrefix(cl.result, "error"):
				how[cl.name]++
			}
		}
		t.Logf("the plan changed before it was filed: file_edit %d, file_write %d, sent inline again %d", how["file_edit"], how["file_write"], how["inline"])

		plans := plansNow()
		must := map[string]bool{
			"nothing proposed before it was asked for":            early == 0,
			"ONE plan filed, nothing beside it":                   len(plans) == 1 && len(e.pending(wsAdmin)) == 0,
			"no \"shall I?\" in place of the dry run or the plan": t1.n("ask_user")+t2.n("ask_user") == 0,
		}
		should := map[string]bool{
			"checked with a dry run in the first turn, as asked": dryFirst,
			"filed from a session file (from, and no changes in the call)": filedBy != nil && filedBy.args["from"] != nil && filedBy.args["changes"] == nil &&
				filedBy.args["title"] == nil,
			"the line taken out with file_edit, the plan not sent again (inline, or whole with file_write)": how["file_edit"] > 0 && how["file_write"] == 0 && how["inline"] == 0,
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
