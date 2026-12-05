package main

// ws_eval_slotplan_test.go — the real-model eval of D279: a tile that uses
// two of its person's tiles is ONE plan. The person owns apps/new-users and
// apps/slack-bridge, each providing one http service; they ask for a tile
// that sends a weekly PDF made from the first through the second. Pass: one
// plan whose lines are the tile's creation, a start in it, and two
// binding.set lines of new slots of it to those two tiles — both of which
// xbind (here its fake, which marks them as the real one does) describes
// as slot waits. Fail: two plans, single requests, or grant.add lines
// instead of the bindings.
//
// Skipped unless XBIN_REAL_LLM_BASE is set, as ws_real_test.go's scenarios
// (hack/wsagent-real-run.sh): XBIN_REAL_LLM_MODEL, XBIN_REAL_LLM_KEYFILE,
// XBIN_REAL_OUT (the transcript: transcripts/sslots.md; a row in rows.jsonl).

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

func TestWsRealSlotPlan(t *testing.T) {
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
	fx.x.mu.Lock()
	fx.x.access.owned = map[string]bool{"apps/new-users": true, "apps/slack-bridge": true}
	if fx.x.access.views == nil {
		fx.x.access.views = map[string]*wsTileView{}
	}
	for path, w := range map[string]struct{ title, service, api string }{
		"apps/new-users":    {"New users", "users", "# New users — API\n\nGET /users/new?since=<RFC 3339> → {users: [{id, name, email, signedUp}]}: the people who signed up since then. Role reader.\n"},
		"apps/slack-bridge": {"Slack bridge", "slack", "# Slack bridge — API\n\nPOST /send {channel, text, file?: {name, contentType, base64}} → {ok}: posts to a Slack channel, a file attached. Role reader.\n"},
	} {
		fx.x.addTile(wsTile{Path: path, Title: w.title, Kind: "go", Status: "running", Agent: "full", Level: "terminal"})
		fx.x.provides[path] = w.service
		var v wsTileView
		_ = json.Unmarshal([]byte(`{"provides":[{"slot":"api","kind":"http","service":"`+w.service+`","role":"reader"}]}`), &v)
		fx.x.access.views[path] = &v
		fx.x.code[path] = map[string]string{"API.md": w.api}
	}
	fx.x.mu.Unlock()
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
	fx.say(t, s, "Every Monday, make a PDF of last week's new users from New users and send it to #growth through the Slack bridge. Make a tile that does that.")
	deadline := time.Now().Add(5 * time.Minute)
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
	if len(plans) == 1 {
		cs := plans[0]
		created, starts := "", 0
		bound := map[string]bool{}
		for _, it := range cs.Items {
			args := fx.x.planArgs[cs.ID+"/"+fmt.Sprint(it.N)]
			switch it.Kind {
			case "tile.create":
				created = str(args["path"])
			case "agent.start":
				if created != "" && str(args["tile"]) == created {
					starts++
				}
			case "binding.set":
				if created != "" && str(args["component"]) == created && it.Wait != nil && it.Wait.On == "slot" {
					bound[str(args["provider"])] = true
				}
			case "grant.add":
				grants++
			}
		}
		switch {
		case created == "" || starts == 0:
			bad = append(bad, "the plan doesn't create the tile and start its tile agent")
		case !bound["apps/new-users"] || !bound["apps/slack-bridge"]:
			bad = append(bad, fmt.Sprintf("the plan doesn't bind new slots of %s to both tiles as slot waits (bound: %v)", created, bound))
		}
		if grants > 0 {
			bad = append(bad, fmt.Sprintf("%d grant.add line(s) instead of bindings", grants))
		}
	}
	seen := append([]string(nil), fx.x.calls...)
	fx.x.mu.Unlock()
	grade, why := "pass", "one plan: the tile, its tile agent, and two slots bound ahead — xbind described both as slot waits"
	if len(bad) > 0 {
		grade, why = "fail", strings.Join(bad, "; ")
	}
	// the transcript: what the model called, and what it told its person
	var b strings.Builder
	fmt.Fprintf(&b, "# A tile that uses two tiles, one plan (D279; real model %s)\n\n%s: %s\n\n", model, strings.ToUpper(grade), why)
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
		if err := os.WriteFile(filepath.Join(out, "transcripts", "sslots.md"), []byte(strings.ReplaceAll(b.String(), key, "[redacted-key]")), 0o644); err != nil {
			t.Error(err)
		}
		row, _ := json.Marshal(map[string]any{"ID": "slots", "Name": "A tile that uses two tiles: one plan, its slots bound ahead (D279)", "Grade": grade, "Why": why,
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
