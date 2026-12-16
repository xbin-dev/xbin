//go:build linux && integration

package isolated

// wsagent_danger_test.go — a plan's line that deletes or disables a tile
// (D353; docs/protocol/delegation.md §Lines that disable or delete a
// tile) end to end on an xbind as an install runs one, through the
// workspace agent's own tool and xbin's own routes: the agent proposes a
// delete, the person's inbox has an important row that waits and their
// phone a push that says what is asked and offers Review only; nothing
// approves it without the tile's path; approved with it, the tile is in
// the holding area — the record the person's, naming the plan's line —
// and restorable; the agent is told where it comes back. And a disable
// declined: nothing switched off, and the agent is told so. The model is
// hack/fakeopenai's script.

import (
	"crypto/ecdh"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/test/xbindtest"
)

func TestWorkspaceAgentDeletesOnlyWhatItsPersonApproves(t *testing.T) {
	const (
		old   = "apps/old"   // ada's: her agent proposes deleting it
		spare = "apps/spare" // ada's: her agent proposes switching it off, and she declines
	)
	relay := newRelaySink(t)
	e := startWsAgentEnv(t, wsNoteTile, []string{"XBIN_PUSH_RELAY=" + relay.srv.URL, "XBIN_PUSH_RELAY_KEY=k1"})
	d := e.d
	e.staticTile(old, "Old")
	e.staticTile(spare, "Spare")
	d.Must(t, "PUT", "/api/xbin/agents/policy", map[string]any{"credentials": "connector-only"}, 200)
	e.person(wsAdmin, "admin", nil)
	for _, tile := range []string{old, spare} {
		d.Must(t, "POST", "/api/xbin/owner", map[string]any{"tile": tile, "to": "user:" + wsAdmin}, 200)
	}
	d.Must(t, "PUT", "/api/xbin/delegate/workspace", map[string]any{"enabled": true, "who": "everyone"}, 200, e.as(wsAdmin)...)
	devKey, _ := ecdh.X25519().GenerateKey(nil)
	d.Must(t, "POST", "/api/xbin/devices/push", map[string]any{"deviceId": "phone", "handle": "handle-ada-phone",
		"publicKey": base64.RawURLEncoding.EncodeToString(devKey.PublicKey().Bytes())}, 200, e.as(wsAdmin)...)
	// stateOf is tile's lifecycle as the components list says it ("" enabled); there: listed at all
	stateOf := func(tile string) (string, bool) {
		var cs []struct{ Path, State string }
		d.Must(t, "GET", "/api/xbin/components", nil, 200, e.as(wsAdmin)...).Decode(t, &cs)
		for _, c := range cs {
			if c.Path == tile {
				return c.State, true
			}
		}
		return "", false
	}
	there := func(tile string) bool { _, ok := stateOf(tile); return ok }
	approve := func(id string) string { return "/api/xbin/delegate/changesets/" + id + "/approve" }
	knows := []string{"access.set", "builtin.update", "tile.import", "import.update", "import.settings", "import.attach", "import.detach", "tile.disable", "tile.delete", "notes"}

	ada := e.open(wsAdmin, map[string]any{"main": true})
	t.Cleanup(func() {
		if t.Failed() {
			ada.transcript(t)
		}
	})

	// ---- the agent proposes a delete: words, nothing done ----
	turn := ada.say(`ws: plan_propose {"title":"Retire the old tile","changes":[{"kind":"tile.delete","args":{"tile":"` + old + `"},"why":"you asked me to remove the old tile"}]}`)
	if got := turn.tool("plan_propose", 0); !strings.Contains(got, "Proposed as one plan") || !strings.Contains(got, "Delete the tile "+old) || !strings.Contains(got, "typing the tile's path") {
		t.Fatalf("plan_propose: %s", got)
	}
	sets := e.sets(e.as(wsAdmin)...)
	if len(sets) != 1 || !sets[0].Plan || sets[0].State != "proposed" || sets[0].Items[0].Kind != "tile.delete" || !strings.Contains(strings.Join(sets[0].Items[0].Effects, " "), "held 7 days") {
		t.Fatalf("ada's plan: %+v", sets)
	}
	cs := sets[0]
	if !there(old) {
		t.Fatal("proposing deleted the tile")
	}

	// ---- the row (important, waiting) and the push (what is asked; Review only) ----
	xbindtest.Eventually(t, 30*time.Second, "ada's inbox row for the plan", func() (bool, string) {
		var p struct {
			Items []struct {
				Kind, Title, Level string
				Needs              bool
			}
		}
		d.Must(t, "GET", "/api/xbin/notifications?view=inbox", nil, 200, e.as(wsAdmin)...).Decode(t, &p)
		for _, r := range p.Items {
			if r.Kind == "agent.changeset" {
				return r.Level == "important" && r.Needs && strings.HasPrefix(r.Title, "Danger:"), fmt.Sprintf("%+v", r)
			}
		}
		return false, fmt.Sprintf("%+v", p.Items)
	})
	xbindtest.Eventually(t, 30*time.Second, "the push to ada's phone", func() (bool, string) {
		for _, p := range relay.payloads(t, devKey) {
			if p.Kind != "agent.changeset" {
				continue
			}
			var a struct{ Changeset map[string]any }
			_ = json.Unmarshal([]byte(p.Agent), &a)
			ok := p.Title == "Danger: your agent wants to delete a tile" && p.Body == "Your workspace agent wants to delete the tile "+old+" — open to review." &&
				a.Changeset["danger"] == "delete" && a.Changeset["id"] == cs.ID && p.Level == "important"
			return ok, fmt.Sprintf("%s / %s / %s / %s", p.Title, p.Body, p.Agent, p.Level)
		}
		return false, "no agent.changeset push yet"
	})

	// ---- nothing but the path: the agent's own page can't, approve-all can't, a wrong path can't ----
	if r := d.Call(t, "POST", approve(cs.ID), map[string]any{"items": []int{1}, "knows": knows, "confirm": map[string]string{"1": old}}, ada.fr); r.Status != 403 {
		t.Errorf("the agent's page approves its delete: %d %s", r.Status, r)
	}
	for _, body := range []map[string]any{
		{"items": []int{1}, "knows": knows},
		{"items": []int{1}, "knows": knows, "confirm": map[string]string{"1": "apps/ol"}},
		{"items": []int{1}, "knows": []string{"notes"}, "confirm": map[string]string{"1": old}},
	} {
		if r := d.Call(t, "POST", approve(cs.ID), body, e.as(wsAdmin)...); r.Status != 409 {
			t.Errorf("approve %v: %d %s, want 409", body, r.Status, r)
		}
	}
	if !there(old) {
		t.Fatal("a refused approval deleted the tile")
	}

	// ---- the person approves with the path typed: in the holding area, the record hers, restorable ----
	after := ada.last()
	e.signIn(wsAdmin) // (a recent sign-in: such a line always takes one)
	var done struct {
		Items []struct {
			Result, Error string
			Out           struct{ ID, Tile, WipesAt string }
		}
	}
	d.Must(t, "POST", approve(cs.ID), map[string]any{"items": []int{1}, "knows": knows, "confirm": map[string]string{"1": old}}, 200, e.as(wsAdmin)...).Decode(t, &done)
	if done.Items[0].Result != "applied" || there(old) {
		t.Fatalf("approved: %s (%s); the tile there: %v", done.Items[0].Result, done.Items[0].Error, there(old))
	}
	out := done.Items[0].Out
	var rec struct {
		ID, Tile, State string
		By              struct {
			User string
			Plan *struct {
				Set   string
				Line  int
				Agent string
			}
		}
	}
	d.Must(t, "GET", "/api/xbin/tiles/deleted/"+out.ID, nil, 200, e.as(wsAdmin)...).Decode(t, &rec)
	if rec.Tile != old || rec.State != "deleted" || rec.By.User != wsAdmin || rec.By.Plan == nil || rec.By.Plan.Set != cs.ID || rec.By.Plan.Line != 1 {
		t.Fatalf("the record: %+v (out %+v)", rec, out)
	}
	// the agent is told, in plain words, where it comes back
	ada.woken(after, wsWakeWithin, "the delete was applied", "deleted, as your person", "bx tile restore "+out.ID)
	// the log: the set and the line, as ada's
	n := 0
	for _, row := range e.audit(wsAdmin) {
		if row.Ticket == cs.ID && row.Class == "changeset:tile.delete" && row.Status == 200 && row.Path == "/api/xbin/tiles/delete" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("ada's log has %d applied delete lines of the plan, want 1", n)
	}
	d.Must(t, "POST", "/api/xbin/tiles/deleted/"+out.ID+"/restore", nil, 200, e.as(wsAdmin)...)
	if !there(old) {
		t.Fatal("restored, and the tile isn't there")
	}

	// ---- a disable, declined: nothing switched off, the agent told ----
	turn = ada.say(`ws: plan_propose {"title":"Pause the spare tile","changes":[{"kind":"tile.disable","args":{"tile":"` + spare + `"},"why":"you said you are away"}]}`)
	if got := turn.tool("plan_propose", 0); !strings.Contains(got, "Disable the tile "+spare) {
		t.Fatalf("plan_propose (disable): %s", got)
	}
	var off wsPlanSet
	for _, s := range e.sets(e.as(wsAdmin)...) {
		if s.State == "proposed" {
			off = s
		}
	}
	after = ada.last()
	d.Must(t, "POST", "/api/xbin/delegate/changesets/"+off.ID+"/reject", nil, 200, e.as(wsAdmin)...)
	ada.woken(after, wsWakeWithin, "the disable was declined", "declined this plan", "no tile was deleted or switched off")
	if st, ok := stateOf(spare); !ok || st != "" {
		t.Errorf("a declined disable: %s is %q (listed %v)", spare, st, ok)
	}
}
