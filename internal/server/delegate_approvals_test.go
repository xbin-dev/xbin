package server

// D250 — one approval, one place (plans/wsagent/approvals-ux.md): the
// person's pick on the approval is the approval; the ticket binds what the
// agent chose; a refusal says what differed; a follow-up continues the
// session that is there; a message to a session that acts without asking
// is an approval. Each safety rule of the spec has a test here, shown red
// without its rule (the run log is in the commit).

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/agentprefs"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/term"
	"github.com/xbin-dev/xbin/internal/users"
	"github.com/xbin-dev/xbin/internal/util"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// startBody is a start the agent files for tile with brief, and whatever
// else it names (its suggestion).
func startBody(tile, brief string, kv ...string) string {
	m := map[string]any{"cwd": tile, "kind": "agent", "prompt": brief}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func sessOf(r delegation.Request) map[string]any {
	s, _ := r.Preview["session"].(map[string]any)
	return s
}

// The retro's root cause: a coding agent whose catalog names no default
// mode (OpenCode; the scripted fake with --no-default-mode plays it) was
// refused on its own ticket, after the ticket was spent — "the approval no
// longer covered the call". Now it opens, by default, in its work mode
// (D251: the one it works through a task in without stopping to ask); and a
// ticket whose mode is its own default (an approval of before) opens too.
func TestNoDefaultModeStartsOnItsTicket(t *testing.T) {
	t.Setenv(agent.FakeEnv, "/nonexistent/fakeacp --no-default-mode")
	w := delegateWorld(t)
	alice, person := delegateCred("d-alice"), w.cookie("alice")
	body := startBody("apps/x", "Goal: a tic tac toe game.", "provider", "fake")
	req := w.ask(alice, "POST", "/api/xbin/term/sessions", body)
	if s := sessOf(req); s["provider"] != "fake" || s["mode"] != "auto" || s["asks"] != false {
		t.Fatalf("the card of a start of a coding agent with no default mode: %v", s)
	}
	// start-defaults says so too: what the agent's backend reads to know whether a session in that mode asks
	sd := w.do(w.full, "GET", "/api/xbin/delegate/start-defaults?tile=apps/x", "", alice)
	var d struct {
		Harnesses []struct {
			ID, Mode string
			Asks     bool
		}
	}
	_ = json.Unmarshal(sd.Body.Bytes(), &d)
	for _, h := range d.Harnesses {
		if h.ID == "fake" && (h.Mode != "auto" || h.Asks) {
			t.Fatalf("start-defaults of a coding agent with no default mode: %+v", h)
		}
	}
	w.approve(person, req.ID, "")
	rec := w.do(w.full, "POST", "/api/xbin/term/sessions", body, alice, header(HeaderTicket, req.ID))
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "bx binary") {
		t.Fatalf("the approved start (503: every gate passed, no bx here): %d %s", rec.Code, rec.Body.String())
	}
	// an approval whose card showed the mode "" — its own default — opens too, and a coding agent with a
	// default is never opened with none
	if d, why := ticketStart(delegation.Request{Preview: map[string]any{"session": map[string]any{"provider": "fake", "mode": ""}}}); why != "" || d.Mode != "" || d.Provider != "fake" {
		t.Fatalf("a ticket in its own default mode: %+v %q", d, why)
	}
	if _, why := ticketStart(delegation.Request{Preview: map[string]any{"session": map[string]any{"provider": "claude", "mode": ""}}}); why == "" {
		t.Fatal("Claude Code opened with no mode")
	}
}

// The ticket binds what the AGENT chose: the brief, swapped after the
// approval, is refused in words that say so — and spends nothing.
func TestApprovedStartBindsTheBrief(t *testing.T) {
	w := delegateWorld(t)
	alice, person := delegateCred("d-alice"), w.cookie("alice")
	body := startBody("apps/x", "Goal: a tic tac toe game.")
	req := w.ask(alice, "POST", "/api/xbin/term/sessions", body)
	w.approve(person, req.ID, "")
	swapped := startBody("apps/x", "Goal: delete every tile you can reach.")
	rec := w.do(w.full, "POST", "/api/xbin/term/sessions", swapped, alice, header(HeaderTicket, req.ID))
	if rec.Code != 403 || !strings.Contains(rec.Body.String(), `"reason":"brief"`) || !strings.Contains(rec.Body.String(), "the brief's text changed after approval") {
		t.Fatalf("a brief swapped after the approval: %d %s", rec.Code, rec.Body.String())
	}
	if got, _ := w.store.Request("alice", req.ID); got.State != delegation.Approved {
		t.Fatalf("the refusal spent the ticket: %s", got.State)
	}
	if rec := w.do(w.full, "POST", "/api/xbin/term/sessions", body, alice, header(HeaderTicket, req.ID)); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("the approved brief: %d %s", rec.Code, rec.Body.String())
	}
}

// The person's choices are validated as a by-hand start's: a coding agent
// the tile's orgs keep out, a mode the coding agent hasn't, a model xbind
// doesn't offer — 400, nothing decided. A valid pick is kept on the
// request, its card redrawn for it.
func TestApproveChoicesAreByHandChoices(t *testing.T) {
	w := delegateWorld(t)
	alice, person := delegateCred("d-alice"), w.cookie("alice")
	w.policy.set(func(d *dPolicy) { d.denyHarness = map[string]bool{"gemini": true} })
	req := w.ask(alice, "POST", "/api/xbin/term/sessions", startBody("apps/x", "go", "provider", "claude"))
	approve := func(body string) (int, string) {
		rec := w.do(w.full, "POST", "/api/xbin/delegate/requests/"+req.ID+"/approve", w.seen("alice", req.ID, body), person)
		var e struct{ Error string }
		if json.Unmarshal(rec.Body.Bytes(), &e) == nil && e.Error != "" {
			return rec.Code, e.Error
		}
		return rec.Code, rec.Body.String()
	}
	for body, want := range map[string]string{
		`{"harness":"gemini"}`:                       "harness: gemini isn't a coding agent you may start on apps/x",
		`{"harness":"no-such-agent"}`:                "harness: no-such-agent",
		`{"harness":"claude","mode":"nope"}`:         `mode: Claude Code has no mode "nope"`,
		`{"harness":"codex","mode":"default"}`:       `mode: Codex has no mode "default"`,
		`{"harness":"claude","model":"evil-1"}`:      `model: "evil-1" isn't a model offered for Claude Code`,
		`{"model":"evil-2"}`:                         `model: "evil-2" isn't a model offered`,
		`{"harness":"claude","remember":true,"x":1}`: "need {grant?",
	} {
		if c, b := approve(body); c != 400 || !strings.Contains(b, want) {
			t.Errorf("%s: %d %s", body, c, b)
		}
	}
	if got, _ := w.store.Request("alice", req.ID); got.State != delegation.Pending {
		t.Fatalf("a refused pick decided the request: %s", got.State)
	}
	// the agent's own credential can't pick for its person
	if rec := w.do(w.full, "POST", "/api/xbin/delegate/requests/"+req.ID+"/approve", w.seen("alice", req.ID, `{"harness":"codex"}`), alice); rec.Code != 403 && rec.Code != 404 {
		t.Fatalf("the agent approved with a pick: %d", rec.Code)
	}
	if c, b := approve(`{"harness":"codex","mode":"read-only","remember":true}`); c != 200 {
		t.Fatalf("a valid pick: %d %s", c, b)
	}
	got, _ := w.store.Request("alice", req.ID)
	s := sessOf(got)
	// (asks: false — codex's read-only edits and runs in its directory unasked; no mode of Codex asks before every
	// edit and command, D312)
	if got.Chosen == nil || got.Chosen.Provider != "codex" || got.Chosen.Mode != "read-only" || s["provider"] != "codex" || s["asks"] != false || fmt.Sprint(s["from"]) != "map[harness:you mode:you model:you]" {
		t.Fatalf("the approved pick: %+v, card %v", got.Chosen, s)
	}
	// (remembered: what the person changed — the coding agent, and read-only: Codex's default is its work mode, D251)
	if ts := w.s.AgentPrefs.Get("alice").AgentSessions.Tiles["apps/x"]; ts.Harness != "codex" || ts.Mode != "read-only" {
		t.Fatalf("remember for this tile: %+v", ts)
	}
	if d, _ := ticketStart(got); d == nil || d.Provider != "codex" || d.Mode != "read-only" || !d.Picked {
		t.Fatalf("the ticket's start: %+v", d)
	}
}

// The agent's suggestion of a mode is a preselection the person sees —
// any mode but a bypass one, which only the person names (D251) — never a
// sign-in; the person's preference for the tile outranks the suggestion.
func TestSuggestionNeverPicksABypassModeOrSignin(t *testing.T) {
	w := delegateWorld(t)
	alice := delegateCred("d-alice")
	for mode, want := range map[string]string{"acceptEdits": "acceptEdits", "auto": "auto", "default": "default", "bypassPermissions": "auto"} {
		r := w.ask(alice, "POST", "/api/xbin/term/sessions", startBody("apps/x", "go", "provider", "claude", "mode", mode))
		notTaken := map[bool]any{true: mode, false: nil}[want != mode]
		if s := sessOf(r); s["mode"] != want || s["modeNotTaken"] != notTaken || fmt.Sprint(s["suggested"]) != "map[harness:claude mode:"+mode+"]" {
			t.Errorf("suggested %s: the card %v", mode, s)
		}
		// approved as shown (an older client: no pick), it opens as preselected
		w.approve(w.cookie("alice"), r.ID, "")
		got, _ := w.store.Request("alice", r.ID)
		if d, _ := ticketStart(got); d == nil || d.Mode != want {
			t.Errorf("suggested %s: the ticket's start %+v", mode, d)
		}
	}
	// an asking suggestion is taken, below the person's own choice for the tile
	if s := sessOf(w.ask(alice, "POST", "/api/xbin/term/sessions", startBody("apps/x", "go", "provider", "claude", "mode", "plan"))); s["mode"] != "plan" || fmt.Sprint(s["from"]) != "map[harness:agent mode:agent model:default]" {
		t.Errorf("an asking suggestion: %v", s)
	}
	if err := w.s.AgentPrefs.RememberTile("alice", "apps/x", agentprefs.TileStart{Harness: "codex", Mode: "read-only"}, 1); err != nil {
		t.Fatal(err)
	}
	if s := sessOf(w.ask(alice, "POST", "/api/xbin/term/sessions", startBody("apps/x", "go", "provider", "claude", "mode", "plan"))); s["provider"] != "codex" || s["mode"] != "read-only" || fmt.Sprint(s["from"]) != "map[harness:tile mode:tile model:default]" {
		t.Errorf("the person's choice for the tile outranks the suggestion: %v", s)
	}
	// a sign-in is never the agent's to name: whatever its person approved, the start is refused before its ticket
	// is spent (D250 review: this used to be asserted only where the filing happened to succeed)
	named := startBody("apps/x", "go", "signin", "si_1")
	r := w.ask(alice, "POST", "/api/xbin/term/sessions", named)
	w.approve(w.cookie("alice"), r.ID, "")
	if rec := w.do(w.full, "POST", "/api/xbin/term/sessions", named, alice, header(HeaderTicket, r.ID)); rec.Code != 403 || !strings.Contains(rec.Body.String(), "doesn't pick a saved sign-in") {
		t.Fatalf("a start naming a sign-in: %d %s", rec.Code, rec.Body.String())
	}
	if got, _ := w.store.Request("alice", r.ID); got.State != delegation.Approved {
		t.Fatalf("a start naming a sign-in spent its ticket: %s", got.State)
	}
}

// The model a start opens with, the whole table (D380):
//
//	the person's pick on the approval
//	> the model the agent's start names, where it can be picked
//	> this tile's remembered model > the person's preference > the default
//
// "Can be picked": for the coding agent that ends up selected — named with
// it, or with none — and in its list where xbind knows the list (the
// connector's: OpenCode here), anything where it doesn't (Claude Code,
// Codex). One that can't be taken leaves the rest of the chain's result,
// and the sheet says why (modelNotTaken). The coding agent itself is the
// person's preference in every row: its own order is unchanged.
func TestModelPrecedence(t *testing.T) {
	w := delegateWorld(t)
	minuteApart(w)
	w.s.Term.LLM = offerLLM{term.LLMOffer{Agents: true, Wires: []string{sdkacp.WireChat}, Model: "m1", Models: []sdkacp.ConnectorModel{{ID: "m1"}, {ID: "m2"}}}, true}
	w.s.Term.Credentials = func(user, tile, harness, choice string) term.CredentialRule {
		return term.CredentialRule{Use: "connector"}
	}
	alice, person := delegateCred("d-alice"), w.cookie("alice")
	const (
		notOffered = "Your agent suggested zz, which isn't offered for OpenCode here."
		toCodex    = "Your agent suggested sonnet with Claude Code, not Codex."
		toOpenCode = "Your agent suggested sonnet with Claude Code, not OpenCode."
	)
	type row struct {
		name        string
		harness     string // selected: the person's preference for these sessions
		tile, pref  string // their model remembered for the tile, their preference's for that coding agent
		sugH, sugM  string // what the agent's start names
		pick        string // the person's pick of a model on the approval ("" none)
		model, from string // what it opens with, and where that came from
		notTaken    string // xbind's line beside the model ("" none)
	}
	for _, c := range []row{
		// a list xbind doesn't know (Claude Code): whatever is named is offered
		{"nothing named", "claude", "", "", "", "", "", "", "default", ""},
		{"their preference", "claude", "", "opus", "", "", "", "opus", "preference", ""},
		{"the tile's over their preference", "claude", "haiku", "opus", "", "", "", "haiku", "tile", ""},
		{"the suggestion over their preference (the owner's case)", "claude", "", "opus", "claude", "sonnet", "", "sonnet", "agent", ""},
		{"the suggestion over the tile's", "claude", "haiku", "opus", "claude", "sonnet", "", "sonnet", "agent", ""},
		{"a suggestion that names no coding agent", "claude", "", "opus", "", "sonnet", "", "sonnet", "agent", ""},
		{"a suggestion of their own model, said as theirs", "claude", "", "opus", "claude", "opus", "", "opus", "preference", ""},
		{"the person's pick over the suggestion", "claude", "", "opus", "claude", "sonnet", "opus", "opus", "you", ""},
		// named with another coding agent than the one selected: today's result, and said
		{"another coding agent's, nothing of theirs", "codex", "", "", "claude", "sonnet", "", "", "default", toCodex},
		{"another coding agent's, their preference", "codex", "", "gpt-5", "claude", "sonnet", "", "gpt-5", "preference", toCodex},
		// the connector's list (OpenCode): only a model in it
		{"in the list, over their preference", "opencode", "", "xbin/m1", "opencode", "xbin/m2", "", "xbin/m2", "agent", ""},
		{"in the list, over the tile's", "opencode", "xbin/m1", "", "", "xbin/m2", "", "xbin/m2", "agent", ""},
		{"not in the list: their preference, said", "opencode", "", "xbin/m1", "opencode", "zz", "", "xbin/m1", "preference", notOffered},
		{"not in the list, nothing of theirs: the default, said", "opencode", "", "", "", "zz", "", "", "default", notOffered},
		{"another coding agent's, in the list's coding agent", "opencode", "", "xbin/m1", "claude", "sonnet", "", "xbin/m1", "preference", toOpenCode},
		{"the person's pick over a suggestion in the list", "opencode", "", "xbin/m1", "opencode", "xbin/m2", "xbin/m1", "xbin/m1", "you", ""},
		{"the person's pick over one not taken: nothing said", "opencode", "", "xbin/m1", "opencode", "zz", "xbin/m2", "xbin/m2", "you", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			if _, err := w.s.AgentPrefs.Update("alice", []byte(`{"agentSessions":{"harness":"`+c.harness+`","tiles":{"apps/x":null}},"harnesses":{"claude":null,"codex":null,"opencode":null}}`)); err != nil {
				t.Fatal(err)
			}
			if c.pref != "" {
				if _, err := w.s.AgentPrefs.Update("alice", []byte(`{"harnesses":{"`+c.harness+`":{"model":"`+c.pref+`"}}}`)); err != nil {
					t.Fatal(err)
				}
			}
			if c.tile != "" {
				if err := w.s.AgentPrefs.RememberTile("alice", "apps/x", agentprefs.TileStart{Harness: c.harness, Model: c.tile}, 1); err != nil {
					t.Fatal(err)
				}
			}
			var kv []string
			if c.sugH != "" {
				kv = append(kv, "provider", c.sugH)
			}
			if c.sugM != "" {
				kv = append(kv, "model", c.sugM)
			}
			r := w.ask(alice, "POST", "/api/xbin/term/sessions", startBody("apps/x", "go", kv...))
			s := sessOf(r)
			if c.pick != "" { // the person's pick, on the approval: the request redrawn for it
				body := fmt.Sprintf(`{"harness":%q,"model":%q,"mode":%q,"knows":["continue"]}`, c.harness, c.pick, s["mode"])
				if rec := w.do(w.full, "POST", "/api/xbin/delegate/requests/"+r.ID+"/approve", w.seen("alice", r.ID, body), person); rec.Code != 200 {
					t.Fatalf("the person's pick: %d %s", rec.Code, rec.Body.String())
				}
				got, _ := w.store.Request("alice", r.ID)
				s = sessOf(got)
			}
			var from struct{ Model string }
			fb, _ := json.Marshal(s["from"]) // (as a client reads it: the request kept in memory holds xbind's own map)
			_ = json.Unmarshal(fb, &from)
			nt, _ := s["modelNotTaken"].(string)
			if s["provider"] != c.harness || s["model"] != c.model || from.Model != c.from || nt != c.notTaken {
				t.Fatalf("on %s: model %q from %q, modelNotTaken %q — want %q from %s, %q (the card: %v)", s["provider"], s["model"], from.Model, nt, c.model, c.from, c.notTaken, s)
			}
		})
	}
	// the person's own model stays in the list, one click away, said as theirs — in a list xbind doesn't know and in
	// the connector's
	modelsOf := func(s map[string]any, id string) string {
		ch, _ := s["choices"].(map[string]any)
		hs, _ := ch["harnesses"].([]any)
		for _, x := range hs {
			if h, _ := x.(map[string]any); h["id"] == id {
				return fmt.Sprint(h["models"], " known:", h["modelsKnown"])
			}
		}
		return ""
	}
	for _, c := range []struct{ harness, pref, sug, want string }{
		{"claude", "opus", "sonnet", "[map[id:] map[from:preference id:opus] map[from:agent id:sonnet]] known:false"},
		{"opencode", "xbin/m1", "xbin/m2", "[map[id:] map[from:preference id:xbin/m1] map[from:agent id:xbin/m2]] known:true"},
	} {
		if _, err := w.s.AgentPrefs.Update("alice", []byte(`{"agentSessions":{"harness":"`+c.harness+`"},"harnesses":{"`+c.harness+`":{"model":"`+c.pref+`"}}}`)); err != nil {
			t.Fatal(err)
		}
		s := sessOf(w.ask(alice, "POST", "/api/xbin/term/sessions", startBody("apps/x", "go", "provider", c.harness, "model", c.sug)))
		if got := modelsOf(s, c.harness); got != c.want {
			t.Errorf("%s's models on the sheet: %s, want %s", c.harness, got, c.want)
		}
	}
	// the mode's rule stands beside it: the suggested model is taken, a suggested bypass mode never (D251)
	s := sessOf(w.ask(alice, "POST", "/api/xbin/term/sessions", startBody("apps/x", "go", "provider", "opencode", "model", "xbin/m2", "mode", "build")))
	if _, err := w.s.AgentPrefs.Update("alice", []byte(`{"agentSessions":{"harness":"claude"}}`)); err != nil {
		t.Fatal(err)
	}
	b := sessOf(w.ask(alice, "POST", "/api/xbin/term/sessions", startBody("apps/x", "go", "provider", "claude", "model", "sonnet", "mode", "bypassPermissions")))
	if s["model"] != "xbin/m2" || s["mode"] != "build" || b["model"] != "sonnet" || b["mode"] != "auto" || b["modeNotTaken"] != "bypassPermissions" || fmt.Sprint(b["from"]) != "map[harness:preference mode:default model:agent]" {
		t.Fatalf("a suggested model with a suggested mode: %v / a bypass one: %v", s, b)
	}

	for _, r := range func() []delegation.Request { rs, _ := w.store.Requests("alice", true); return rs }() { // (at most 20 wait)
		w.do(w.full, "DELETE", "/api/xbin/delegate/requests/"+r.ID, "", alice)
	}
	// what the chain preselects for EACH coding agent, where it came from: what the sheet selects when the person
	// switches to one — the suggestion for the coding agent it was named with (every one, named with none) where it
	// can be picked, else theirs, else its default
	perAgent := func(s map[string]any) string {
		ch, _ := s["choices"].(map[string]any)
		hs, _ := ch["harnesses"].([]any)
		var out []string
		for _, x := range hs {
			h, _ := x.(map[string]any)
			out = append(out, fmt.Sprintf("%v=%v/%v", h["id"], h["model"], h["modelFrom"]))
		}
		return strings.Join(out, " ")
	}
	if _, err := w.s.AgentPrefs.Update("alice", []byte(`{"agentSessions":{"harness":"codex","tiles":{"apps/x":null}},"harnesses":{"claude":{"model":"opus"},"codex":null,"opencode":{"model":"xbin/m1"}}}`)); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, sugH, sugM, want string }{
		{"named with Claude Code", "claude", "sonnet", "claude=sonnet/agent codex=/default gemini=/default opencode=xbin/m1/preference"},
		{"named with none", "", "xbin/m2", "claude=xbin/m2/agent codex=xbin/m2/agent gemini=xbin/m2/agent opencode=xbin/m2/agent"},
		{"named with none, not in the connector's list", "", "zz", "claude=zz/agent codex=zz/agent gemini=zz/agent opencode=xbin/m1/preference"},
		{"none named", "", "", "claude=opus/preference codex=/default gemini=/default opencode=xbin/m1/preference"},
	} {
		var kv []string
		if c.sugH != "" {
			kv = append(kv, "provider", c.sugH)
		}
		if c.sugM != "" {
			kv = append(kv, "model", c.sugM)
		}
		if got := perAgent(sessOf(w.ask(alice, "POST", "/api/xbin/term/sessions", startBody("apps/x", "go", kv...)))); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	// the person switches to the coding agent the suggestion was named with, the model as it came with it, Remember
	// ticked: the coding agent is theirs, the agent's model isn't; their own model picked there instead is
	remembered := func() *agentprefs.TileStart { r, _ := w.s.AgentPrefs.TileChoice("alice", "apps/x"); return r }
	for _, pick := range []struct{ model, kept string }{{"sonnet", ""}, {"opus", "opus"}, {"", ""}} {
		r := w.ask(alice, "POST", "/api/xbin/term/sessions", startBody("apps/x", "go", "provider", "claude", "model", "sonnet"))
		body := fmt.Sprintf(`{"harness":"claude","model":%q,"mode":"auto","remember":true,"knows":["continue"]}`, pick.model)
		if rec := w.do(w.full, "POST", "/api/xbin/delegate/requests/"+r.ID+"/approve", w.seen("alice", r.ID, body), person); rec.Code != 200 {
			t.Fatalf("the switch to Claude Code on %q: %d %s", pick.model, rec.Code, rec.Body.String())
		}
		if ts := remembered(); ts == nil || ts.Harness != "claude" || ts.Model != pick.kept {
			t.Fatalf("switched to Claude Code on %q, Remember ticked: kept %+v, want the model %q", pick.model, ts, pick.kept)
		}
		if _, err := w.s.AgentPrefs.Update("alice", []byte(`{"agentSessions":{"tiles":{"apps/x":null}}}`)); err != nil {
			t.Fatal(err)
		}
	}
}

// minuteApart puts a minute between the agent's acts on w's clock: a table
// of starts files more than the 30 a minute an agent may, and the rate
// limit isn't what it holds.
func minuteApart(w *dWorld) {
	var mu sync.Mutex
	tick := time.Unix(1_800_000_000, 0)
	w.s.delegateRT.now = func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		tick = tick.Add(time.Minute)
		return tick
	}
}

// A start's model is the agent's text, and since D380 the sheet's
// preselection, sent to the coding agent with one click and said in xbind's
// own words when it can't be taken: nothing but a model id
// (sdkacp.ValidConnectorModel) is filed, opened or put on a plan's line — a
// start that names anything else, as its model or its options' model, a
// resume's too, is refused in words that never repeat it. A stored choice of
// the person's that isn't one is never preselected nor listed.
func TestModelIsAModelID(t *testing.T) {
	w := delegateWorld(t)
	w.s.AgentWorld = fakeWorld{}
	w.s.ChangeSets = planStub{}
	minuteApart(w)
	alice := delegateCred("d-alice")
	echoes := func(body, m string) bool {
		esc, _ := json.Marshal(m)
		return strings.Contains(body, m) || strings.Contains(body, strings.Trim(string(esc), `"`))
	}
	for _, m := range []string{"son net", `son"net`, "{env:HOME}", "son\nnet", strings.Repeat("m", 201), "$(id)", "a\\b"} {
		model, _ := json.Marshal(m)
		for what, body := range map[string]string{
			"its model":          startBody("apps/x", "go", "provider", "claude", "model", m),
			"its options' model": `{"cwd":"apps/x","kind":"agent","prompt":"go","options":{"model":` + string(model) + `}}`,
			"a resume's model":   `{"cwd":"apps/x","kind":"agent","resume":"s-1","model":` + string(model) + `}`,
		} {
			in, _ := json.Marshal(map[string]string{"method": "POST", "path": "/api/xbin/term/sessions", "body": body})
			if rec := w.do(w.full, "POST", "/api/xbin/delegate/requests", string(in), alice); rec.Code != 403 || !strings.Contains(rec.Body.String(), "a model id is 1 to 200 letters") || echoes(rec.Body.String(), m) {
				t.Errorf("a start naming %q as %s, filed: %d %s", m, what, rec.Code, rec.Body.String())
			}
			if rec := w.do(w.full, "POST", "/api/xbin/term/sessions", body, alice); rec.Code != 403 || !strings.Contains(rec.Body.String(), `"refusal":"model"`) || echoes(rec.Body.String(), m) {
				t.Errorf("a start naming %q as %s, opened: %d %s", m, what, rec.Code, rec.Body.String())
			}
		}
		rec := w.do(w.full, "POST", "/api/xbin/delegate/plans", `{"title":"t","items":[{"kind":"agent.start","args":{"tile":"apps/x","brief":"go","harness":"claude","model":`+string(model)+`}}]}`, alice)
		if rec.Code == 200 || !strings.Contains(rec.Body.String(), "a model id is 1 to 200 letters") || echoes(rec.Body.String(), m) {
			t.Errorf("a plan line naming %q: %d %s", m, rec.Code, rec.Body.String())
		}
	}
	if all, _ := w.store.Requests("alice", false); len(all) != 0 {
		t.Fatalf("a refused start was filed: %+v", all)
	}
	// a valid one is filed as it is
	if s := sessOf(w.ask(alice, "POST", "/api/xbin/term/sessions", startBody("apps/x", "go", "provider", "claude", "model", "anthropic/claude-sonnet-4.5@2025:x+y~z=1,2"))); s["model"] != "anthropic/claude-sonnet-4.5@2025:x+y~z=1,2" {
		t.Fatalf("a model id of every allowed character: %v", s["model"])
	}
	// the person's stored choices (the store takes any text): one that isn't a model id is never preselected, listed
	// or said — not on the sheet, not in what the agent reads of its person's choice
	if _, err := w.s.AgentPrefs.Update("alice", []byte(`{"agentSessions":{"harness":"claude"},"harnesses":{"claude":{"model":"{env:HOME}"}}}`)); err != nil {
		t.Fatal(err)
	}
	r := w.ask(alice, "POST", "/api/xbin/term/sessions", startBody("apps/x", "go"))
	shown, _ := json.Marshal(r.Preview)
	if s := sessOf(r); s["model"] != "" || fmt.Sprint(s["from"]) != "map[harness:preference mode:default model:default]" || strings.Contains(string(shown), "{env:HOME}") {
		t.Fatalf("a stored preference that isn't a model id: %s", shown)
	}
	if err := w.s.AgentPrefs.RememberTile("alice", "apps/x", agentprefs.TileStart{Harness: "claude", Model: "son net"}, 1); err != nil {
		t.Fatal(err)
	}
	r = w.ask(alice, "POST", "/api/xbin/term/sessions", startBody("apps/x", "go"))
	shown, _ = json.Marshal(r.Preview)
	sd := w.do(w.full, "GET", "/api/xbin/delegate/start-defaults?tile=apps/x", "", alice)
	if s := sessOf(r); s["model"] != "" || strings.Contains(string(shown), "son net") || strings.Contains(sd.Body.String(), "son net") || strings.Contains(sd.Body.String(), "{env:HOME}") {
		t.Fatalf("a remembered model that isn't a model id: %s / start-defaults %s", shown, sd.Body.String())
	}
}

// Starting without asking is unchanged: the person's preference — and now
// their choice for the tile — picks the coding agent; a start that names
// another needs their approval; the mode is only ever the preference's,
// one that asks; never a sign-in.
func TestUnaskedStartIgnoresSuggestion(t *testing.T) {
	w := delegateWorld(t)
	alice := delegateCred("d-alice")
	w.policy.set(func(d *dPolicy) { d.prefs["alice"] = delegation.StartPrefs{Mode: "default", API: true} })
	if err := w.s.AgentPrefs.RememberTile("alice", "apps/x", agentprefs.TileStart{Harness: "claude", Mode: "auto"}, 1); err != nil { // a mode that doesn't ask: the sheet's preselection only
		t.Fatal(err)
	}
	create := func(body string) (int, string) {
		rec := w.do(w.full, "POST", "/api/xbin/term/sessions", body, alice)
		return rec.Code, rec.Body.String()
	}
	if c, b := create(startBody("apps/x", "go", "provider", "codex")); c != 403 || !strings.Contains(b, "your person's choice for apps/x is claude") {
		t.Fatalf("an unasked start naming another coding agent than the person's: %d %s", c, b)
	}
	if c, b := create(startBody("apps/x", "go")); c != http.StatusServiceUnavailable {
		t.Fatalf("an unasked start naming none (the person's claude): %d %s", c, b)
	}
	if c, b := create(startBody("apps/x", "go", "mode", "auto")); c != 403 {
		t.Fatalf("an unasked start naming a mode: %d %s", c, b)
	}
	rows, _ := w.store.Audit.Read("alice", time.Time{}, 0)
	if len(rows) == 0 || rows[0].Under != "preference" {
		t.Fatalf("audit: %+v", rows[0])
	}
	// the dry run agrees with the start
	rec := w.do(w.full, "POST", "/api/xbin/term/sessions", startBody("apps/x", "go", "provider", "codex"), alice, header(HeaderDryRun, "1"))
	if !strings.Contains(rec.Body.String(), `"needsApproval":true`) {
		t.Fatalf("the dry run of a start naming another coding agent: %s", rec.Body.String())
	}
	// Codex has no mode that asks before every edit and command (D312): the person's codex never starts unasked
	if err := w.s.AgentPrefs.RememberTile("alice", "apps/x", agentprefs.TileStart{Harness: "codex", Mode: "read-only"}, 2); err != nil {
		t.Fatal(err)
	}
	w.policy.set(func(d *dPolicy) { d.prefs["alice"] = delegation.StartPrefs{Mode: "read-only", API: true} })
	if c, b := create(startBody("apps/x", "go")); c != 403 || !strings.Contains(b, "needs its person's approval") {
		t.Fatalf("an unasked start of the person's codex: %d %s", c, b)
	}
}

// What the person keeps for the tile is theirs: another person sees none of
// it, the agent reads its own person's chosen line and writes nothing.
func TestStartPrefsArePersonal(t *testing.T) {
	w := delegateWorld(t)
	if err := w.s.AgentPrefs.RememberTile("alice", "apps/x", agentprefs.TileStart{Harness: "codex"}, 1); err != nil {
		t.Fatal(err)
	}
	read := func(c cred) map[string]any {
		rec := w.do(w.full, "GET", "/api/xbin/delegate/start-defaults?tile=apps/x", "", c)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		ch, _ := out["chosen"].(map[string]any)
		return ch
	}
	if ch := read(delegateCred("d-alice")); ch["harness"] != "codex" || fmt.Sprint(ch["from"]) != "map[harness:tile mode:default model:default]" {
		t.Fatalf("alice's agent reads her choice for apps/x: %v", ch)
	}
	if _, err := w.s.Auth.Users.Upsert(users.User{ID: "dave", Role: users.RoleUser, Tiles: map[string]string{"apps/x": users.LevelTerminal}}, ""); err != nil {
		t.Fatal(err)
	}
	if ch := read(delegateCred("d-dave")); ch["harness"] == "codex" {
		t.Fatalf("dave's agent reads alice's choice: %v", ch)
	}
	// the agent can't write it: /agent/prefs is its person's own
	if rec := w.do(w.full, "PUT", "/api/xbin/agent/prefs", `{"agentSessions":{"harness":"claude"}}`, delegateCred("d-alice")); rec.Code != 403 {
		t.Fatalf("the agent set its person's preference: %d %s", rec.Code, rec.Body.String())
	}
	if w.s.AgentPrefs.Get("alice").AgentSessions.Harness != "" {
		t.Fatal("the agent's write landed")
	}
}

// A start that failed to open for a reason that isn't the agent's is said
// so, and the person tries it again — the agent files nothing new.
func TestFailedStartRetryRoute(t *testing.T) {
	w := delegateWorld(t)
	alice, person := delegateCred("d-alice"), w.cookie("alice")
	body := startBody("apps/x", "go")
	req := w.askKnows(alice, "POST", "/api/xbin/term/sessions", body, "retry") // (a backend that knows Failed: D250 review L3)
	w.approve(person, req.ID, "")
	rec := w.do(w.full, "POST", "/api/xbin/term/sessions", body, alice, header(HeaderTicket, req.ID))
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"refusal":"start-failed"`) || !strings.Contains(rec.Body.String(), `"retry":true`) ||
		!strings.Contains(rec.Body.String(), "didn't start: agent sessions need the bx binary") {
		t.Fatalf("a start that failed to open: %d %s", rec.Code, rec.Body.String())
	}
	if got, _ := w.store.Request("alice", req.ID); got.State != delegation.Failed || got.Failure == nil || !got.Failure.Retry {
		t.Fatalf("the request: %+v", got)
	}
	// the agent can't use it again, nor try it again itself
	if rec := w.do(w.full, "POST", "/api/xbin/term/sessions", body, alice, header(HeaderTicket, req.ID)); rec.Code != 403 || !strings.Contains(rec.Body.String(), `"reason":"failed"`) {
		t.Fatalf("the agent's second use: %d %s", rec.Code, rec.Body.String())
	}
	if rec := w.do(w.full, "POST", "/api/xbin/delegate/requests/"+req.ID+"/retry", "", alice); rec.Code != 403 {
		t.Fatalf("the agent tried it again: %d", rec.Code)
	}
	// listed for the person (?failed=1), and tried again by them
	if rec := w.do(w.full, "GET", "/api/xbin/delegate/requests?failed=1", "", person); !strings.Contains(rec.Body.String(), req.ID) {
		t.Fatalf("the failed start isn't listed: %s", rec.Body.String())
	}
	if rec := w.do(w.full, "GET", "/api/xbin/delegate/requests", "", person); strings.Contains(rec.Body.String(), req.ID) {
		t.Fatalf("an older client's list holds a failed start: %s", rec.Body.String())
	}
	if rec := w.do(w.full, "POST", "/api/xbin/delegate/requests/"+req.ID+"/retry", "", person); rec.Code != 200 {
		t.Fatalf("Try again: %d %s", rec.Code, rec.Body.String())
	}
	if rec := w.do(w.full, "POST", "/api/xbin/term/sessions", body, alice, header(HeaderTicket, req.ID)); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("the start, tried again: %d %s", rec.Code, rec.Body.String())
	}
}

// An older client approving a start sends no choices: today's defaults,
// as shown; one that doesn't know "continue" approves a new session.
func TestOlderClientApprovals(t *testing.T) {
	w := delegateWorld(t)
	alice, person := delegateCred("d-alice"), w.cookie("alice")
	req := w.ask(alice, "POST", "/api/xbin/term/sessions", startBody("apps/x", "go"))
	before := sessOf(req)
	w.approve(person, req.ID, "once")
	got, _ := w.store.Request("alice", req.ID)
	if got.Chosen != nil || sessOf(got)["provider"] != before["provider"] || sessOf(got)["mode"] != before["mode"] {
		t.Fatalf("an approval with no pick: %+v %v", got.Chosen, sessOf(got))
	}
	// (one that doesn't know "continue": through the route, in TestContinueOnlyOwnSessionSameTile)
}

// ---- with real sessions: bx and the scripted coding agent -------------------------------------

// realDelegateWorld is delegateWorld with bx and the scripted coding agent:
// sessions open for real on apps/x (unsandboxed, as the term tests run
// them). A stand-in leads PATH for every real coding agent's CLI.
func realDelegateWorld(t *testing.T, fakeArgs ...string) *dWorld {
	t.Helper()
	bx, fake := realAgentBins(t)
	t.Setenv(agent.FakeEnv, strings.Join(append([]string{fake}, fakeArgs...), " "))
	stand, _ := filepath.Abs("../../hack/ui-harness/fakebin")
	t.Setenv("PATH", stand+string(os.PathListSeparator)+os.Getenv("PATH")) // never a real coding agent on this host
	w := delegateWorld(t)
	w.s.Term.BxPath = bx
	w.s.Term.Tokens = &recTokens{a: w.s.Auth}
	if err := os.MkdirAll(filepath.Join(w.s.Term.Root, "apps", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// every session ended AND torn down (its history saved) before the test's temp dirs go: a kill alone
		// raced the removal under load ("directory not empty")
		tiles := map[string]bool{}
		for _, si := range w.s.Term.ListFor("alice", "", nil) {
			tiles[strings.Trim(si.Cwd, "/")] = true
		}
		for tile := range tiles {
			if err := w.s.Term.StopTileSessions(tile); err != nil {
				t.Errorf("the test's sessions on %s didn't end: %v", tile, err)
			}
		}
	})
	return w
}

// waitMode waits for session id to run in mode — a switch the person makes
// is the coding agent's to take, and xbind's record follows it.
func waitMode(t *testing.T, w *dWorld, id, mode string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if info, ok := w.s.Term.Info(id); ok && info.Mode == mode {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	info, _ := w.s.Term.Info(id)
	t.Fatalf("session %s never in mode %s: %+v", id, mode, info)
}

// waitIdle waits for a session to end its turn: every prompt it took (its
// brief too) answered, and idle after that. An idle read alone isn't it:
// the session's row follows its event log, where a prompt's "running" can
// land after the start or prompt that handed it over has answered — the
// idle read then comes before that turn began, and the session is busy a
// moment later.
func waitIdle(t *testing.T, w *dWorld, id string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		took, _, _ := w.s.Term.AgentGlance(id) // counted as each prompt is handed over
		// the turns' ends read before the status: one logged means its idle is the status after it
		if turnsEnded(w, id) >= took {
			if info, ok := w.s.Term.Info(id); ok && info.Status == "idle" {
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	info, _ := w.s.Term.Info(id)
	took, _, _ := w.s.Term.AgentGlance(id)
	t.Fatalf("session %s never idle after its %d prompts (%d ended): %+v", id, took, turnsEnded(w, id), info)
}

// turnsEnded is the last of session id's prompted turns whose end is
// logged (a turn of the agent's own has no number).
func turnsEnded(w *dWorld, id string) uint64 {
	evs, _, _, _ := w.s.Term.AgentEvents(id, 0)
	var last uint64
	for _, e := range evs {
		var d struct{ Turn uint64 }
		if e.Type == agent.EvTurnEnd && json.Unmarshal(e.Data, &d) == nil {
			last = max(last, d.Turn)
		}
	}
	return last
}

// The person's pick is what opens: their coding agent, mode and model,
// whatever the agent suggested — and what ran is what the agent is told
// (the session's row).
func TestPersonsPickIsTheStart(t *testing.T) {
	w := realDelegateWorld(t, "--auto-mode")
	alice, person := delegateCred("d-alice"), w.cookie("alice")
	if _, err := w.s.AgentPrefs.Update("alice", []byte(`{"harnesses":{"fake":{"model":"fake-fast"}}}`)); err != nil {
		t.Fatal(err)
	}
	body := startBody("apps/x", "Goal: a tic tac toe game.", "provider", "claude", "mode", "acceptEdits")
	req := w.ask(alice, "POST", "/api/xbin/term/sessions", body)
	if rec := w.do(w.full, "POST", "/api/xbin/delegate/requests/"+req.ID+"/approve", w.seen("alice", req.ID, `{"harness":"fake","mode":"auto","model":"fake-fast"}`), person); rec.Code != 200 {
		t.Fatalf("the person's pick: %d %s", rec.Code, rec.Body.String())
	}
	rec := w.do(w.full, "POST", "/api/xbin/term/sessions", body, alice, header(HeaderTicket, req.ID))
	var info struct{ ID, Provider, Mode, Model, Origin string }
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &info) != nil {
		t.Fatalf("the approved start: %d %s", rec.Code, rec.Body.String())
	}
	if info.Provider != "fake" || info.Mode != "auto" || info.Origin != "agent" {
		t.Fatalf("what opened: %+v (the agent suggested claude in acceptEdits; the person picked fake, auto, fake-fast)", info)
	}
	waitIdle(t, w, info.ID)
	if got, _ := w.s.Term.Info(info.ID); got.Model != "fake-fast" {
		t.Fatalf("the model: %+v", got)
	}
}

// A message to a session that acts without asking is an approval: the
// person's approval sends exactly that text, once, to that session — and
// is refused when the session's mode changed since.
func TestMessageApproval(t *testing.T) {
	w := realDelegateWorld(t, "--auto-mode")
	alice, person := delegateCred("d-alice"), w.cookie("alice")
	body := startBody("apps/x", "Goal: a game.", "provider", "fake")
	req := w.ask(alice, "POST", "/api/xbin/term/sessions", body)
	w.do(w.full, "POST", "/api/xbin/delegate/requests/"+req.ID+"/approve", w.seen("alice", req.ID, `{"harness":"fake","mode":"ask"}`), person)
	rec := w.do(w.full, "POST", "/api/xbin/term/sessions", body, alice, header(HeaderTicket, req.ID))
	var info struct{ ID string }
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &info) != nil {
		t.Fatalf("the start: %d %s", rec.Code, rec.Body.String())
	}
	waitIdle(t, w, info.ID)
	// the retro's case: the person switches the session to a mode that doesn't ask
	if rec := w.do(w.full, "POST", "/api/xbin/term/sessions/"+info.ID+"/options", `{"id":"mode","value":"auto"}`, person); rec.Code != 200 {
		t.Fatalf("the person's mode switch: %d %s", rec.Code, rec.Body.String())
	}
	waitMode(t, w, info.ID, "auto")
	path := "/api/xbin/term/sessions/" + info.ID + "/queue"
	msg := `{"text":"Fix the stray O after a Reset."}`
	// unapproved: refused, as ever
	if rec := w.do(w.full, "POST", path, msg, alice); rec.Code != 403 || !strings.Contains(rec.Body.String(), `"refusal":"mode"`) {
		t.Fatalf("an unapproved message to a session that doesn't ask: %d %s", rec.Code, rec.Body.String())
	}
	in, _ := json.Marshal(map[string]string{"method": "POST", "path": path, "body": msg, "summary": "the fix"})
	rec = w.do(w.full, "POST", "/api/xbin/delegate/requests", string(in), alice)
	m := decode[delegation.Request](t, rec)
	shown, _ := m.Preview["message"].(map[string]any)
	if rec.Code != 200 || m.Kind != delegation.KindMessage || shown["text"] != "Fix the stray O after a Reset." || shown["asks"] != false || shown["provider"] != "fake" || shown["mode"] != "auto" {
		t.Fatalf("the message request: %d %+v", rec.Code, m)
	}
	w.approve(person, m.ID, "")
	// another text under the ticket: refused, nothing spent
	if rec := w.do(w.full, "POST", path, `{"text":"rm -rf everything"}`, alice, header(HeaderTicket, m.ID)); rec.Code != 403 || !strings.Contains(rec.Body.String(), "the message's text changed after approval") {
		t.Fatalf("another text: %d %s", rec.Code, rec.Body.String())
	}
	if rec := w.do(w.full, "POST", path, msg, alice, header(HeaderTicket, m.ID)); rec.Code != 200 {
		t.Fatalf("the approved message: %d %s", rec.Code, rec.Body.String())
	}
	if rec := w.do(w.full, "POST", path, msg, alice, header(HeaderTicket, m.ID)); rec.Code != 403 || !strings.Contains(rec.Body.String(), "an approval runs once") {
		t.Fatalf("the approved message again: %d %s", rec.Code, rec.Body.String())
	}
	waitIdle(t, w, info.ID)
	// approved, then the person switches the session's mode: not what they approved
	m2 := decode[delegation.Request](t, w.do(w.full, "POST", "/api/xbin/delegate/requests", string(in), alice))
	w.approve(person, m2.ID, "")
	if rec := w.do(w.full, "POST", "/api/xbin/term/sessions/"+info.ID+"/options", `{"id":"mode","value":"yolo"}`, person); rec.Code != 200 {
		t.Fatalf("the person's mode switch: %d %s", rec.Code, rec.Body.String())
	}
	waitMode(t, w, info.ID, "yolo")
	if rec := w.do(w.full, "POST", path, msg, alice, header(HeaderTicket, m2.ID)); rec.Code != 403 || !strings.Contains(rec.Body.String(), `"reason":"session"`) || !strings.Contains(rec.Body.String(), `not fake in mode \"auto\" as approved`) {
		t.Fatalf("a message approved before the mode changed: %d %s", rec.Code, rec.Body.String())
	}
	// a session that asks needs no approval: the request is refused
	in2, _ := json.Marshal(map[string]string{"method": "POST", "path": path, "body": msg})
	w.do(w.full, "POST", "/api/xbin/term/sessions/"+info.ID+"/options", `{"id":"mode","value":"ask"}`, person)
	waitMode(t, w, info.ID, "ask")
	if rec := w.do(w.full, "POST", "/api/xbin/delegate/requests", string(in2), alice); rec.Code != 400 || !strings.Contains(rec.Body.String(), "needs no approval") {
		t.Fatalf("a message request to a session that asks: %d %s", rec.Code, rec.Body.String())
	}
}

// "Continue the session that is there" reaches only a live session of the
// person's that this agent started, on the same tile; approved, the start
// sends its brief there instead of opening another.
func TestContinueOnlyOwnSessionSameTile(t *testing.T) {
	w := realDelegateWorld(t)
	alice, person := delegateCred("d-alice"), w.cookie("alice")
	first := startBody("apps/x", "Goal: a game.", "provider", "fake")
	req := w.ask(alice, "POST", "/api/xbin/term/sessions", first)
	w.do(w.full, "POST", "/api/xbin/delegate/requests/"+req.ID+"/approve", w.seen("alice", req.ID, `{"harness":"fake","mode":"ask"}`), person)
	rec := w.do(w.full, "POST", "/api/xbin/term/sessions", first, alice, header(HeaderTicket, req.ID))
	var a struct{ ID string }
	_ = json.Unmarshal(rec.Body.Bytes(), &a)
	waitIdle(t, w, a.ID)
	// the person's own session there: never offered
	own := w.do(w.full, "POST", "/api/xbin/term/sessions", `{"cwd":"apps/x","kind":"agent","provider":"fake","mode":"ask"}`, person)
	var o struct{ ID string }
	_ = json.Unmarshal(own.Body.Bytes(), &o)
	waitIdle(t, w, o.ID)
	// the agent's own session on another tile, and another agent's (of the same person) on this one: never offered
	startAs := func(c cred, tile string) string {
		t.Helper()
		b := startBody(tile, "Goal: mail.", "provider", "fake")
		r := w.ask(c, "POST", "/api/xbin/term/sessions", b)
		w.do(w.full, "POST", "/api/xbin/delegate/requests/"+r.ID+"/approve", w.seen("alice", r.ID, `{"harness":"fake","mode":"ask"}`), person)
		rec := w.do(w.full, "POST", "/api/xbin/term/sessions", b, c, header(HeaderTicket, r.ID))
		var x struct{ ID string }
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &x) != nil || x.ID == "" {
			t.Fatalf("a start on %s: %d %s", tile, rec.Code, rec.Body.String())
		}
		waitIdle(t, w, x.ID)
		return x.ID
	}
	if err := os.MkdirAll(filepath.Join(w.s.Term.Root, "apps", "mail"), 0o755); err != nil {
		t.Fatal(err)
	}
	onMail := startAs(alice, "apps/mail")
	t.Cleanup(auth.TestSealDelegate("xbin/other"))
	w.s.Auth.RegisterInstancePartition("d-alice-other", "xbin/other", "", util.UserPartition("alice"), "uid-alice")
	h, err := w.store.NewAgentSession("alice", "xbin/other", nil, "local/test")
	if err != nil {
		t.Fatal(err)
	}
	testHandles.Store("d-alice-other", h.ID)
	t.Cleanup(func() { testHandles.Delete("d-alice-other") })
	byOther := startAs(delegateCred("d-alice-other"), "apps/x")
	for name, sid := range map[string]string{"the person's own": o.ID, "no such": "nope", "its own on another tile": onMail, "another agent's": byOther} {
		if s := sessOf(w.ask(alice, "POST", "/api/xbin/term/sessions", startBody("apps/x", "next", "provider", "fake", "continue", sid))); s["continue"] != nil {
			t.Errorf("%s session offered to continue: %v", name, s["continue"])
		}
	}
	sessions := len(w.s.Term.ListFor("alice", "", nil))
	// its own session on the tile: offered — even where the person's choice for the tile is another coding agent,
	// which a NEW session would run — and approved by a client that knows it, continued on its own coding agent
	if err := w.s.AgentPrefs.RememberTile("alice", "apps/x", agentprefs.TileStart{Harness: "codex"}, 1); err != nil {
		t.Fatal(err)
	}
	next := startBody("apps/x", "Goal: add a computer player.", "continue", a.ID)
	r2 := w.ask(alice, "POST", "/api/xbin/term/sessions", next)
	if c, _ := sessOf(r2)["continue"].(map[string]any); c == nil || c["session"] != a.ID || c["provider"] != "fake" || sessOf(r2)["provider"] != "codex" {
		t.Fatalf("the agent's own idle session isn't offered: %v", sessOf(r2))
	}
	if rec := w.do(w.full, "POST", "/api/xbin/delegate/requests/"+r2.ID+"/approve", w.seen("alice", r2.ID, `{"knows":["continue"]}`), person); rec.Code != 200 {
		t.Fatalf("approve continue: %d %s", rec.Code, rec.Body.String())
	}
	rec = w.do(w.full, "POST", "/api/xbin/term/sessions", next, alice, header(HeaderTicket, r2.ID))
	var c struct {
		ID        string
		Continued bool
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &c) != nil || !c.Continued || c.ID != a.ID {
		t.Fatalf("the continued start: %d %s", rec.Code, rec.Body.String())
	}
	if n := len(w.s.Term.ListFor("alice", "", nil)); n != sessions {
		t.Fatalf("a second session of the agent's opened: %d sessions, %d before", n, sessions)
	}
	// a client that doesn't know "continue" approves a start offering it (no picks): through the route, a NEW
	// session opens — never a follow-up into one the person wasn't shown (on the scripted agent: codex has no stand-in)
	if err := w.s.AgentPrefs.RememberTile("alice", "apps/x", agentprefs.TileStart{Harness: "fake"}, 1); err != nil {
		t.Fatal(err)
	}
	var older delegation.Request
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		waitIdle(t, w, a.ID)
		older = w.ask(alice, "POST", "/api/xbin/term/sessions", startBody("apps/x", "Goal: older.", "provider", "fake", "continue", a.ID))
		if sessOf(older)["continue"] != nil {
			break
		}
		w.do(w.full, "DELETE", "/api/xbin/delegate/requests/"+older.ID, "", alice)
		if time.Now().After(deadline) {
			t.Fatalf("the idle session never offered to continue: %v", sessOf(older))
		}
	}
	if rec := w.do(w.full, "POST", "/api/xbin/delegate/requests/"+older.ID+"/approve", `{"grant":"once"}`, person); rec.Code != 200 {
		t.Fatalf("an older client's approval: %d %s", rec.Code, rec.Body.String())
	}
	rec = w.do(w.full, "POST", "/api/xbin/term/sessions", startBody("apps/x", "Goal: older.", "provider", "fake", "continue", a.ID), alice, header(HeaderTicket, older.ID))
	var fresh struct {
		ID        string
		Continued bool
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &fresh) != nil || fresh.Continued || fresh.ID == a.ID || fresh.ID == "" {
		t.Fatalf("an older client's approval of a start offering to continue: %d %s", rec.Code, rec.Body.String())
	}
	// approved, and the session ends before it is used: refused, nothing spent
	// (idle again after the follow-up's turn: an idle read can come before that turn began, so the offer — or the
	// approval, which checks again and refuses a busy session, nothing decided — is tried until the turn is over)
	var r3 delegation.Request
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		waitIdle(t, w, a.ID)
		r3 = w.ask(alice, "POST", "/api/xbin/term/sessions", startBody("apps/x", "Goal: polish.", "provider", "fake", "continue", a.ID))
		rec := httptest.NewRecorder()
		if sessOf(r3)["continue"] != nil {
			if rec = w.do(w.full, "POST", "/api/xbin/delegate/requests/"+r3.ID+"/approve", w.seen("alice", r3.ID, `{"knows":["continue"]}`), person); rec.Code == 200 {
				break
			}
			if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "is busy") {
				t.Fatalf("approve the continue: %d %s", rec.Code, rec.Body.String())
			}
		}
		w.do(w.full, "DELETE", "/api/xbin/delegate/requests/"+r3.ID, "", alice)
		if time.Now().After(deadline) {
			t.Fatalf("the idle session never offered to continue: %v %d %s", sessOf(r3), rec.Code, rec.Body.String())
		}
	}
	// busy (waiting for its person's answer): not offered, and the approved follow-up refused, nothing spent
	if rec := w.do(w.full, "POST", "/api/xbin/term/sessions/"+a.ID+"/prompt", `{"text":"ask"}`, person); rec.Code != 200 {
		t.Fatalf("the person's question turn: %d %s", rec.Code, rec.Body.String())
	}
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if info, _ := w.s.Term.Info(a.ID); info.Questions > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the session never asked its person")
		}
	}
	if s := sessOf(w.ask(alice, "POST", "/api/xbin/term/sessions", startBody("apps/x", "next", "provider", "fake", "continue", a.ID))); s["continue"] != nil {
		t.Errorf("a busy session offered to continue: %v", s["continue"])
	}
	if rec := w.do(w.full, "POST", "/api/xbin/term/sessions", startBody("apps/x", "Goal: polish.", "provider", "fake", "continue", a.ID), alice, header(HeaderTicket, r3.ID)); rec.Code != 403 || !strings.Contains(rec.Body.String(), `"reason":"session"`) {
		t.Fatalf("continuing a busy session: %d %s", rec.Code, rec.Body.String())
	}
	if got, _ := w.store.Request("alice", r3.ID); got.State != delegation.Approved {
		t.Fatalf("the busy refusal spent the ticket: %s", got.State)
	}
	w.s.Term.Kill(a.ID)
	deadline := time.Now().Add(10 * time.Second)
	for _, live := w.s.Term.Info(a.ID); live && time.Now().Before(deadline); _, live = w.s.Term.Info(a.ID) {
		time.Sleep(50 * time.Millisecond)
	}
	if rec := w.do(w.full, "POST", "/api/xbin/term/sessions", startBody("apps/x", "Goal: polish.", "provider", "fake", "continue", a.ID), alice, header(HeaderTicket, r3.ID)); rec.Code != 403 || !strings.Contains(rec.Body.String(), `"reason":"session"`) {
		t.Fatalf("continuing a session that ended: %d %s", rec.Code, rec.Body.String())
	}
	if got, _ := w.store.Request("alice", r3.ID); got.State != delegation.Approved {
		t.Fatalf("the refusal spent the ticket: %s", got.State)
	}
}
