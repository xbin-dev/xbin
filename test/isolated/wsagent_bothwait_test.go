//go:build linux && integration

package isolated

// wsagent_bothwait_test.go — "make two new tiles where one calls the other"
// as ONE plan (D336): both tiles, both tile agents, and a binding between
// them that says what the provider is to provide, while neither has
// declared its end. On an xbind as an install runs one, through the
// workspace agent's own plan_propose and xbin's own routes:
//
//   - one plan, one approval: four lines applied, the binding waiting for
//     both ends, nothing bound — and each start's brief says what its tile
//     agent is to declare (the slot; the provide, with its service and role);
//   - the scripted coding agents (hack/fakeacp) write the manifests, one
//     command each time their person allows one: the slot first — it waits
//     on, unheld —, then a provide of another role — held, said, not bound
//     —, then the provide as approved: xbind binds it by itself, as the
//     person, once; the conversation is told.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/test/prebuilt"
	"github.com/xbin-dev/xbin/test/xbindtest"
)

// startWsAgentIn is startWsAgentAt with the scripted coding agent planted
// in each of tiles' directories (none need be a tile yet): each tile's
// sandbox mounts only its own directory, so the "fake" provider's command
// is /bin/sh running the copy in the session's own tile (its working
// directory) — one command for every tile.
func startWsAgentIn(t *testing.T, tiles ...string) *wsEnv {
	t.Helper()
	a := xbindtest.Require(t)
	if a.Gocryptfs == "" {
		xbindtest.Skip(t, "no gocryptfs: people's partitions keep their data in encrypted volumes")
	}
	a = a.WithSealedBuilds(t)
	dir, err := os.MkdirTemp("", "xbindtest-wsboth-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { xbindtest.RemoveTree(dir) })
	ws := filepath.Join(dir, "ws")
	built := filepath.Join(dir, "fakeacp")
	if err := prebuilt.Build(a.Repo, built, "./hack/fakeacp", true); err != nil {
		t.Fatalf("building hack/fakeacp: %v", err)
	}
	bin, err := os.ReadFile(built)
	if err != nil {
		t.Fatal(err)
	}
	for _, tile := range tiles {
		d := filepath.Join(ws, filepath.FromSlash(tile), ".bin")
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "fakeacp"), bin, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "run"), []byte("exec \"$(dirname \"$0\")/fakeacp\" \"$@\"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	d := xbindtest.Start(t, a, xbindtest.Options{Auth: true, Production: true, WS: ws,
		Env: []string{"XBIN_VAULT_PASSPHRASE=xbindtest-vault", "XBIN_AGENT_FAKE=/bin/sh .bin/run"}})
	e := &wsEnv{sealedEnv: &sealedEnv{d: d, sess: map[string]string{}, frames: map[string]xbindtest.Header{}}, t: t, signedIn: map[string]time.Time{}}
	e.fake = xbindtest.FakeOpenAI(t, a)
	d.Must(t, "PUT", "/api/xbin/llm/upstreams/fake", map[string]any{"baseURL": e.fake + "/v1", "key": "sk-fake-WSAGENT-0000"}, 200)
	d.Must(t, "PUT", "/api/xbin/llm/config", map[string]any{"defaults": map[string]any{"model": wsModelA}}, 200)
	return e
}

func TestWorkspaceAgentBindsTwoNewTiles(t *testing.T) {
	const bot, crm = "apps/bot", "apps/crm"
	const (
		botManifest  = `{"title":"Bot","interfaces":{"crm":{"kind":"http"}}}`
		crmAs        = `{"title":"CRM","expose":{"roles":{"reader":"read the leads","writer":"change them"}},"provides":{"crm":{"kind":"http","service":"crm","role":"%s"}}}`
		writeOne     = `printf '%%s\n' '%s' > xbin.json && echo xbin.json`
		approvedRole = "reader"
	)
	e := startWsAgentIn(t, bot, crm)
	d := e.d
	d.Must(t, "PUT", "/api/xbin/agents/policy", map[string]any{"credentials": "connector-only"}, 200)
	e.person(wsAdmin, "admin", nil)
	d.Must(t, "PUT", "/api/xbin/delegate/workspace", map[string]any{"enabled": true, "who": "everyone"}, 200, e.as(wsAdmin)...)
	ada := e.open(wsAdmin, map[string]any{"main": true})
	t.Cleanup(func() {
		if t.Failed() {
			ada.transcript(t)
		}
	})

	// in the mode that asks before each command, so each manifest is written when the test allows it
	botSteps := fmt.Sprintf(writeOne, botManifest)
	crmSteps := fmt.Sprintf(writeOne, fmt.Sprintf(crmAs, "writer")) + " ||| " + fmt.Sprintf(writeOne, fmt.Sprintf(crmAs, approvedRole))
	plan, _ := json.Marshal(map[string]any{"title": "A CRM and a bot that reads it", "changes": []any{
		map[string]any{"kind": "tile.create", "args": map[string]any{"template": "starter", "name": "Bot"}, "why": "The bot lives in a tile of its own"},
		map[string]any{"kind": "agent.start", "args": map[string]any{"tile": "Bot", "harness": "fake", "mode": "ask", "goal": "fakeacp-steps: " + botSteps, "done_when": "its manifest declares the crm slot"}, "why": "A coding agent builds the bot"},
		map[string]any{"kind": "tile.create", "args": map[string]any{"template": "starter", "name": "CRM"}, "why": "The CRM lives in a tile of its own"},
		map[string]any{"kind": "agent.start", "args": map[string]any{"tile": "CRM", "harness": "fake", "mode": "ask", "goal": "fakeacp-steps: " + crmSteps, "done_when": "its manifest provides crm"}, "why": "A coding agent builds the CRM"},
		map[string]any{"kind": "binding.set", "args": map[string]any{"component": "Bot", "slot": "crm", "provider": "CRM", "provides": map[string]any{"service": "crm"}}, "why": "The bot reads the CRM"},
	}})
	turn := ada.say("ws: plan_propose " + string(plan))
	if got := turn.tool("plan_propose", 0); !strings.Contains(got, "Proposed as one plan") || !strings.Contains(got, "Line 5 waits by design") || !strings.Contains(got, "and "+crm+" provides crm for the role reader") {
		t.Fatalf("plan_propose: %s", got)
	}
	all := e.sets(e.as(wsAdmin)...)
	if len(all) != 1 || len(all[0].Items) != 5 {
		t.Fatalf("ada's change sets: %+v, want one plan of five lines", all)
	}
	cs := all[0]
	type waitOf struct {
		Wait *struct {
			On, Component, Slot, Tile, Service, Role, Held string
		}
		Result string
	}
	items := func() (out []waitOf) {
		var set struct{ Items []waitOf }
		d.Must(t, "GET", "/api/xbin/delegate/changesets/"+cs.ID, nil, 200, e.as(wsAdmin)...).Decode(t, &set)
		return set.Items
	}
	if w := items()[4].Wait; w == nil || w.On != "both" || w.Component != bot || w.Slot != "crm" || w.Tile != crm || w.Service != "crm" || w.Role != "reader" ||
		cs.Items[4].Blocked != "" || cs.Items[4].Admin || fmt.Sprint(cs.Items[4].Needs) != "[1 2 3 4]" ||
		!strings.Contains(strings.Join(cs.Items[4].Effects, "\n"), "applies once "+bot+" declares the slot crm and "+crm+" provides crm for the role reader; nothing is bound until then") {
		t.Fatalf("the plan as xbind describes it: line 5 %+v (wait %+v)", cs.Items[4], w)
	}
	// each start's brief says what its tile agent is to declare — before xbin's standing lines
	if p := cs.Items[1].Start.Prompt; !strings.Contains(p, `Add to "interfaces" in this tile's xbin.json, exactly so and keeping what is there: "crm": {"kind": "http"}`) {
		t.Fatalf("the bot's brief:\n%s", p)
	}
	if p := cs.Items[3].Start.Prompt; !strings.Contains(p, `Add to "provides" in this tile's xbin.json, exactly so and keeping what is there: "crm": {"kind": "http", "service": "crm", "role": "reader"} — this tile's one http interface, which your person's plan binds apps/bot to.`) {
		t.Fatalf("the CRM's brief:\n%s", p)
	}

	// one approval
	var done wsPlanSet
	d.Must(t, "POST", "/api/xbin/delegate/changesets/"+cs.ID+"/approve", map[string]any{"items": []int{1, 2, 3, 4, 5}}, 200, e.as(wsAdmin)...).Decode(t, &done)
	results := func(cs wsPlanSet) string {
		var out []string
		for _, it := range cs.Items {
			out = append(out, fmt.Sprintf("%d:%s", it.N, it.Result))
		}
		return strings.Join(out, " ")
	}
	if results(done) != "1:applied 2:applied 3:applied 4:applied 5:waiting" {
		t.Fatalf("the plan applied: %s (%s; %s; %s)", results(done), done.Items[1].Error, done.Items[3].Error, done.Items[4].Error)
	}
	bound := func() string {
		var b struct {
			Bindings map[string]map[string]json.RawMessage `json:"bindings"`
		}
		d.Must(t, "GET", "/api/xbin/bindings", nil, 200, e.as(wsAdmin)...).Decode(t, &b)
		return string(b.Bindings[bot]["crm"])
	}
	if got := bound(); strings.Contains(got, crm) {
		t.Fatalf("the bot's crm slot is bound before either tile declared its end: %s", got)
	}

	// allow: ada answers the session's one waiting permission request — one command of its coding agent
	allow := func(line int) {
		t.Helper()
		api := "/api/xbin/term/sessions/" + done.Items[line].Out.Session
		xbindtest.Eventually(t, 4*time.Minute, fmt.Sprintf("line %d's tile agent asks before its next command, and is allowed", line+1), func() (bool, string) {
			var detail struct{ Permissions []struct{ Pid string } }
			r := d.Call(t, "GET", api, nil, e.as(wsAdmin)...)
			if r.Status != 200 || json.Unmarshal(r.Body, &detail) != nil {
				return false, r.String()
			}
			if len(detail.Permissions) == 0 {
				return false, "no permission request yet"
			}
			return d.Call(t, "POST", api+"/permissions/"+detail.Permissions[0].Pid, map[string]any{"optionId": "once"}, e.as(wsAdmin)...).Status == 200, "the answer was refused"
		})
	}
	manifest := func(tile, want string) {
		t.Helper()
		xbindtest.Eventually(t, 2*time.Minute, tile+"'s manifest as its coding agent wrote it", func() (bool, string) {
			b, _ := os.ReadFile(filepath.Join(d.WS, filepath.FromSlash(tile), "xbin.json"))
			return strings.Contains(string(b), want), clipLine(string(b))
		})
	}

	// the slot first: xbind reads it (an unbound slot of apps/bot's) — and the line waits on, unheld, nothing bound
	allow(1)
	manifest(bot, `"crm":{"kind":"http"}`)
	xbindtest.Eventually(t, 2*time.Minute, "xbind reads the bot's slot", func() (bool, string) {
		r := d.Call(t, "GET", "/api/xbin/bindings", nil, e.as(wsAdmin)...)
		return strings.Contains(r.String(), `"component":"`+bot+`","slot":"crm","kind":"http"`), clipLine(r.String())
	})
	if w := items()[4]; w.Result != "waiting" || w.Wait == nil || w.Wait.Held != "" || strings.Contains(bound(), crm) {
		t.Fatalf("the slot declared, nothing provided: %+v (bound %s)", w, bound())
	}
	// a provide of another role: held, said to ada, nothing bound
	allow(3)
	manifest(crm, `"role":"writer"`)
	xbindtest.Eventually(t, 2*time.Minute, "the line is held: the CRM grants another role than was approved", func() (bool, string) {
		w := items()[4]
		return w.Result == "waiting" && w.Wait != nil && strings.Contains(w.Wait.Held, `it grants the role "writer"`), fmt.Sprintf("%+v", w)
	})
	if got := bound(); strings.Contains(got, crm) {
		t.Fatalf("bound to a provide of another role than was approved: %s", got)
	}
	// the provide as approved: xbind binds it by itself, as ada, once
	allow(3)
	xbindtest.Eventually(t, 2*time.Minute, "the waiting line was applied", func() (bool, string) {
		w := items()[4]
		return w.Result == "applied", fmt.Sprintf("%+v", w)
	})
	if got := bound(); !strings.Contains(got, crm) {
		t.Fatalf("the bot's crm slot after the line applied: %s", got)
	}
	waited, held := 0, 0
	for _, row := range e.audit(wsAdmin) {
		if row.Ticket == cs.ID && row.Under == "waited" && row.Class == "changeset:binding.set" {
			switch row.Status {
			case 200:
				waited++
			default:
				held++
			}
		}
	}
	if waited != 1 || held != 1 {
		t.Errorf("ada's log of the line that waited: %d applied, %d held — want one each", waited, held)
	}
	xbindtest.Eventually(t, 2*time.Minute, "the conversation is told the waiting line applied", func() (bool, string) {
		for _, m := range ada.messages() {
			if m.Role == "user" && strings.Contains(m.Content, "Line 5 of the plan, which waited for "+bot+" to declare its crm slot and "+crm+" to provide crm, was applied by xbin now") {
				return true, ""
			}
		}
		return false, wsTail(ada.messages(), 6)
	})
}
