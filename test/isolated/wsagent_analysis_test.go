//go:build linux && integration

package isolated

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/test/xbindtest"
)

// covers D365 — "Why" and "Summarise" (Diagnose context) on a workspace
// agent's conversation, on a release-style xbind whose LLM connector judges
// the agent's model calls by its real holder rule (internal/boot/
// delegation.go holderCallPolicy: served only under a live agent session of
// its person, on that session's model, while every org whose data the
// session holds allows it), with the agent's real backend and
// hack/fakeopenai's scripted analyst as the model:
//
//   - a "why" on the person's message and an overview end done with the
//     scripted answer: their calls reached the model, which the connector
//     serves the agent under the conversation's session only (v0.3.100's
//     were refused: no session);
//   - the offer is the conversation's model alone, and another is refused;
//   - the person paused their agent: the start is refused in the switch's
//     words, and nothing starts;
//   - an org whose data the conversation holds no longer allows its model:
//     the connector refuses the analysis's call, and the analysis fails
//     with the connector's reason and to start it again — no chat's words.
func TestWorkspaceAgentAnalysis(t *testing.T) {
	e := startWsAgent(t)
	d := e.d
	e.staticTile(wsLedgerTile, "Ledger")
	e.org("finance", "Finance", wsLedgerTile, map[string]any{"models": []string{wsModelA}})
	e.person(wsAdmin, "admin", nil)
	e.person("alice", "user", map[string]string{wsLedgerTile: "write"})
	d.Must(t, "PUT", "/api/xbin/delegate/workspace", map[string]any{"enabled": true, "who": "everyone"}, 200, e.as(wsAdmin)...)
	alice := e.open("alice", map[string]any{"main": true})
	t.Cleanup(func() { alice.transcript(t) })
	if alice.model != wsModelA {
		t.Fatalf("alice's Main is on %q, want %s", alice.model, wsModelA)
	}
	const asked = "Find out what the ledger holds."
	turn := alice.say(asked + "\nws: tile_api_doc {\"tile\":\"" + wsLedgerTile + "\"}")
	if got := turn.tool("tile_api_doc", 0); !strings.Contains(got, "no API of its own") {
		t.Fatalf("tile_api_doc of %s: %q", wsLedgerTile, got)
	}
	if it := alice.item(); !slices.Contains(it.Tainted, "finance") {
		t.Fatalf("the session after reading %s holds %v, want finance", wsLedgerTile, it.Tainted)
	}
	var msg string
	for _, m := range alice.messages() {
		if m.Role == "user" && strings.Contains(m.Content, asked) {
			msg = fmt.Sprint(m.ID)
		}
	}
	if msg == "" {
		t.Fatalf("no message of alice's says %q", asked)
	}

	base := wsAPI + "/runs/" + alice.run + "/trace"
	var head struct{ Caps struct{ Analyse bool } }
	d.Must(t, "GET", base+"/head", nil, 200, alice.fr).Decode(t, &head)
	var page struct {
		Offer struct {
			Model  string
			Models []string
		}
	}
	d.Must(t, "GET", base+"/analyses", nil, 200, alice.fr).Decode(t, &page)
	if !head.Caps.Analyse || page.Offer.Model != wsModelA || !slices.Equal(page.Offer.Models, []string{wsModelA}) {
		t.Fatalf("what alice may start: caps.analyse %v, offer %+v — want the conversation's model alone", head.Caps.Analyse, page.Offer)
	}

	type analysis struct {
		ID, Status, Error string
		Answer            *struct {
			Claims []struct {
				Supported bool
				Cites     []struct{ Quote string }
			}
		}
		Overview *struct{ Phases []any }
	}
	analyse := func(req map[string]any) (xbindtest.Resp, analysis) {
		t.Helper()
		var an analysis
		r := d.Call(t, "POST", base+"/analyses", req, alice.fr)
		if r.Status != 200 {
			return r, an
		}
		r.Decode(t, &an)
		id := an.ID
		xbindtest.Eventually(t, 2*time.Minute, "the analysis "+fmt.Sprint(req["kind"]), func() (bool, string) {
			d.Must(t, "GET", base+"/analyses/"+id, nil, 200, alice.fr).Decode(t, &an)
			return an.Status != "running", an.Status
		})
		return r, an
	}
	analystCalls := func() int {
		r, err := http.Get(e.fake + "/debug/requests")
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		var recs []struct{ System string }
		if err := json.NewDecoder(r.Body).Decode(&recs); err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, c := range recs {
			if strings.HasPrefix(c.System, "You are the analyst") {
				n++
			}
		}
		return n
	}

	why := map[string]any{"kind": "why", "target": map[string]any{"msg": msg}, "question": "Why did it read the ledger?"}
	if r, an := analyse(why); r.Status != 200 || an.Status != "done" || an.Answer == nil || len(an.Answer.Claims) == 0 ||
		!an.Answer.Claims[0].Supported || len(an.Answer.Claims[0].Cites) == 0 || !strings.Contains(an.Answer.Claims[0].Cites[0].Quote, asked) {
		t.Fatalf("a why on alice's message: %d %s → %+v", r.Status, r, an)
	}
	if r, an := analyse(map[string]any{"kind": "overview", "target": map[string]any{}}); r.Status != 200 || an.Status != "done" || an.Overview == nil || len(an.Overview.Phases) == 0 {
		t.Fatalf("an overview: %d %s → %+v", r.Status, r, an)
	}
	served := analystCalls()
	if served < 2 {
		t.Fatalf("the scripted model served %d of the analyst's calls", served)
	}

	other := map[string]any{"kind": "why", "target": map[string]any{"msg": msg}, "question": "q", "model": wsModelB}
	if r, _ := analyse(other); r.Status != 400 || !strings.Contains(r.String(), "runs on its own model, "+wsModelA) {
		t.Errorf("an analysis on %s: %d %s, want it refused: the conversation's model only", wsModelB, r.Status, r)
	}

	d.Must(t, "PUT", "/api/xbin/delegate/state", map[string]any{"paused": true}, 200, e.as("alice")...)
	if r, _ := analyse(why); r.Status != 403 || !strings.Contains(r.String(), "Your agent is paused") {
		t.Errorf("an analysis while alice's agent is paused: %d %s, want it refused in the switch's words", r.Status, r)
	}
	d.Must(t, "PUT", "/api/xbin/delegate/state", map[string]any{"paused": false}, 200, e.as("alice")...)
	if n := analystCalls(); n != served {
		t.Errorf("refused starts reached the model: %d analyst calls, were %d", n, served)
	}

	// Finance no longer allows the model the conversation (which holds its data) is on
	d.Must(t, "PUT", "/api/xbin/orgs/finance/agents", map[string]any{"models": []string{wsModelB}}, 200)
	r, an := analyse(why)
	if r.Status != 200 || an.Status != "error" || !strings.Contains(an.Error, "xbin's model connector refused the analysis's call: this agent session has seen data of finance") ||
		!strings.Contains(an.Error, "start it again") {
		t.Fatalf("an analysis once Finance no longer allows %s: %d %s → %+v", wsModelA, r.Status, r, an)
	}
	for _, chat := range []string{"Nothing is lost", "write again", "/xbin/llm", "xbin_llm_policy"} {
		if strings.Contains(an.Error, chat) {
			t.Errorf("the analysis's failure says %q: %s", chat, an.Error)
		}
	}
}
