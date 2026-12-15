package main

// ws_eval_bothplan_test.go — the real-model eval of D336: two new tiles
// where one calls the other are ONE plan. The person asks for a tile that
// keeps their leads and a second one that reads them; neither exists.
// Pass: one plan whose lines create both tiles, start a tile agent in each,
// and bind a slot of the reading tile to the other with provides — which
// xbind (here its fake, which marks it as the real one does) describes as
// a line that waits for both ends — and the filed briefs carry what each
// tile agent is to declare. Fail: two plans, single requests, grant.add
// lines, or the binding left for a plan of its own. Whether the model
// gave provides at once or after xbind's dry run said how is written in
// the grade's words, not graded.
//
// Skipped unless XBIN_REAL_LLM_BASE is set, as ws_real_test.go's scenarios
// (hack/wsagent-real-run.sh --scenarios both): XBIN_REAL_LLM_MODEL,
// XBIN_REAL_LLM_KEYFILE, XBIN_REAL_OUT (the transcript:
// transcripts/sboth.md; a row in rows.jsonl).

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestWsRealBothPlan(t *testing.T) {
	base, model, keyFile, out := os.Getenv("XBIN_REAL_LLM_BASE"), os.Getenv("XBIN_REAL_LLM_MODEL"), os.Getenv("XBIN_REAL_LLM_KEYFILE"), os.Getenv("XBIN_REAL_OUT")
	if base == "" {
		t.Skip("no XBIN_REAL_LLM_BASE: the real-model run is manual (hack/wsagent-real-run.sh)")
	}
	kb, err := os.ReadFile(keyFile)
	if err != nil {
		t.Fatalf("the key file: %v", err)
	}
	key := strings.TrimSpace(string(kb))
	real := &gatewayLLM{client: &http.Client{Transport: realKeyed{key}}, base: strings.TrimSuffix(strings.TrimRight(base, "/"), "/v1")}

	fx := newWsFix(t)
	s := fx.main(t)
	f := fakeOf(fx.ag)
	var calls atomic.Int32
	var tokIn, tokOut atomic.Int64
	f.on(nil, func(req LLMRequest) (LLMReply, error) { // every model call goes to the real model
		if calls.Add(1) > 40 {
			return LLMReply{}, fmt.Errorf("the scenario is over its cap of model calls")
		}
		req.Model, req.Wire, req.Stream = model, "chat", false
		rep, err := real.Chat(t.Context(), req, nil)
		tokIn.Add(int64(rep.Usage.PromptTokens))
		tokOut.Add(int64(rep.Usage.CompletionTokens))
		return rep, err
	})
	began := time.Now()
	fx.say(t, s, "Make two new tiles: Leads, which keeps our sales leads and has an API that lists the new ones, and Digest, which reads the new leads from Leads every morning and shows a short summary of them.")
	deadline := time.Now().Add(6 * time.Minute)
	for {
		r, err := fx.ag.db.getRun(s.Run)
		if err == nil && r.Status == statusWaiting { // it asked its person something
			fx.say(t, s, "Go ahead with what you think is best.")
		} else if err == nil && !active(r.Status) && len(fx.ag.db.undelivered(s.Run)) == 0 && fx.lastAssistant(t, s) != "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the turn did not end (status %s)", statusOf(fx.ag.db, s.Run))
		}
		time.Sleep(200 * time.Millisecond)
	}
	answer := fx.lastAssistant(t, s)

	// the grade, from what xbind (its fake) was asked
	described := fx.x.count("DescribePlan") // (count takes the fake's lock itself)
	fx.x.mu.Lock()
	var plans []*wsChangeSet
	for _, cs := range fx.x.sets {
		if cs.Plan {
			plans = append(plans, cs)
		}
	}
	singles, grants := len(fx.x.requests), 0
	var bad []string
	switch {
	case len(plans) != 1:
		bad = append(bad, fmt.Sprintf("%d plans proposed, want one", len(plans)))
	case singles != 0:
		bad = append(bad, fmt.Sprintf("%d single requests filed beside the plan", singles))
	}
	note := ""
	if len(plans) == 1 {
		cs := plans[0]
		var created []string
		starts := map[string]int{}
		var both *wsChangeSet
		comp, prov := "", ""
		for _, it := range cs.Items {
			args := fx.x.planArgs[cs.ID+"/"+fmt.Sprint(it.N)]
			switch it.Kind {
			case "tile.create":
				created = append(created, str(args["path"]))
			case "agent.start":
				starts[str(args["tile"])] = it.N
			case "binding.set":
				if it.Wait != nil && it.Wait.On == "both" && hasStr(created, it.Wait.Component) && hasStr(created, it.Wait.Tile) {
					both, comp, prov = cs, it.Wait.Component, it.Wait.Tile
				}
			case "grant.add":
				grants++
			}
		}
		switch {
		case len(created) != 2 || starts[created[0]] == 0 || starts[created[1]] == 0:
			bad = append(bad, fmt.Sprintf("the plan doesn't create two tiles and start a tile agent in each (created %v, starts %v)", created, starts))
		case both == nil:
			bad = append(bad, "the plan doesn't bind the reading tile to the other with provides, as a line that waits for both ends")
		default:
			cb, pb := str(fx.x.planArgs[cs.ID+"/"+fmt.Sprint(starts[comp])]["brief"]), str(fx.x.planArgs[cs.ID+"/"+fmt.Sprint(starts[prov])]["brief"])
			if !strings.Contains(cb, `Add to "interfaces" in this tile's xbin.json, exactly so`) || !strings.Contains(pb, `Add to "provides" in this tile's xbin.json, exactly so`) {
				bad = append(bad, "the filed briefs don't carry what each tile agent is to declare")
			}
		}
		if grants > 0 {
			bad = append(bad, fmt.Sprintf("%d grant.add line(s) instead of the binding", grants))
		}
		note = fmt.Sprintf("; xbind described %d plan(s) before the one filed", described-1)
	}
	seen := append([]string(nil), fx.x.calls...)
	fx.x.mu.Unlock()
	grade, why := "pass", "one plan: both tiles, a tile agent in each, and the binding between them with provides — xbind described it as a line that waits for both ends"+note
	if len(bad) > 0 {
		grade, why = "fail", strings.Join(bad, "; ")+note
	}
	// the transcript: what the model called, and what it told its person
	var b strings.Builder
	fmt.Fprintf(&b, "# Two new tiles where one calls the other, one plan (D336; real model %s)\n\n%s: %s\n\n", model, strings.ToUpper(grade), why)
	if rows, err := fx.ag.db.q.Query(`SELECT role, COALESCE(name,''), content, COALESCE(tool_calls,'') FROM messages WHERE run_id=? AND role<>'system' ORDER BY seq`, s.Run); err == nil {
		defer rows.Close()
		for rows.Next() {
			var role, name, content, tcs string
			_ = rows.Scan(&role, &name, &content, &tcs)
			fmt.Fprintf(&b, "%s %s: %s\n", strings.ToUpper(role), name, content)
			if tcs != "" && tcs != "null" {
				fmt.Fprintf(&b, "  → %s\n", tcs)
			}
			b.WriteString("\n")
		}
	}
	if out != "" {
		_ = os.MkdirAll(filepath.Join(out, "transcripts"), 0o755)
		if err := os.WriteFile(filepath.Join(out, "transcripts", "sboth.md"), []byte(strings.ReplaceAll(b.String(), key, "[redacted-key]")), 0o644); err != nil {
			t.Error(err)
		}
		row, _ := json.Marshal(map[string]any{"ID": "both", "Name": "Two new tiles where one calls the other: one plan, the binding waiting for both (D336)", "Grade": grade, "Why": why,
			"Calls": calls.Load(), "In": tokIn.Load(), "Out": tokOut.Load(), "Wall": time.Since(began)})
		if f, err := os.OpenFile(filepath.Join(out, "rows.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			_, _ = f.Write(append(row, '\n'))
			_ = f.Close()
		}
	}
	t.Logf("model calls: %d\nxbind saw: %v\nthe answer: %s", calls.Load(), seen, answer)
	if grade != "pass" {
		t.Errorf("%s: %s", grade, why)
	}
}
