package broker

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/term"
)

// The plan the dice journey makes now that the tool's tile is BUILT, not
// stamped (D243): an empty tile, its tile agent, the assistant — and the
// binding of the assistant's mcp slot to a tile that provides nothing yet.
const waitPlan = `[
	{"kind":"tile.create","args":{"template":"blank","path":"apps/dice"},"why":"the tool's tile"},
	{"kind":"agent.start","args":{"tile":"apps/dice","brief":"Goal: an MCP server with roll_dice.","harness":"claude"},"why":"build it"},
	{"kind":"tile.create","args":{"template":"assistant","path":"apps/assistant"},"why":"the assistant"},
	{"kind":"binding.set","args":{"component":"apps/assistant","slot":"mcp","provider":"apps/dice"},"why":"the tool"}]`

const (
	diceProvides = `{"runtime":"go","provides":{"mcp":{"kind":"http","service":"mcp","role":"reader"}}}`
	diceMain     = "package main\n\nfunc main() {}\n"
)

// startingWorld is a world whose plans can start tile agents: every check
// of a start runs, and the session is taken as opened (the fixture has no
// sandbox to open one in).
func startingWorld(t *testing.T) *csWorld {
	t.Helper()
	w := changeSetWorld(t)
	planTemplates(t, w)
	w.srv.Term = term.NewManager(w.b.Reg.Root, nil)
	w.srv.Term.AgentPolicy = delegation.OpenPolicy{}
	n := 0
	w.srv.PlanStarter = func(context.Context, auth.Principal, []byte) (string, int, string) {
		n++
		return fmt.Sprintf("sess-%d", n), 200, ""
	}
	return w
}

// waitWorld is startingWorld with waitPlan applied by user — its last line
// waiting.
func waitWorld(t *testing.T, user string) (*csWorld, func(*http.Request), delegation.ChangeSet) {
	t.Helper()
	w := startingWorld(t)
	_, cred := w.session(user)
	cs := w.plan(t, user, waitPlan)
	done := w.approve(t, cs.ID, `{"items":[1,2,3,4]}`, cred)
	if results(done) != "applied,applied,applied,waiting" || done.State != delegation.SetApplied {
		t.Fatalf("the plan applied: %s %s (%s; %s)", done.State, results(done), done.Items[1].Error, done.Items[3].Error)
	}
	return w, cred, w.set(t, user, cs.ID)
}

// writes the dice tile's manifest as its coding agent would, and lets xbind see it.
func (w *csWorld) dice(manifest string) {
	w.write(map[string]string{"apps/dice/xbin.json": manifest, "apps/dice/backend/main.go": diceMain})
	w.rescan()
	w.srv.CheckPlanWaits()
}

func (w *csWorld) waitRows(t *testing.T, user, id string) (ok, refused []delegation.Call) {
	t.Helper()
	rows, _ := w.store.Audit.Read(user, time.Time{}, 0)
	for _, c := range rows {
		if c.Ticket != id || c.Under != "waited" {
			continue
		}
		if c.Status == 200 {
			ok = append(ok, c)
		} else {
			refused = append(refused, c)
		}
	}
	return ok, refused
}

// A binding to a tile that provides nothing yet is approved on the plan's
// one review and applied by xbind itself the moment the tile declares what
// was approved — once, audited as a line of the person's plan.
func TestPlanLineWaitsForItsProvide(t *testing.T) {
	w := startingWorld(t)
	_, bob := w.session("bob")
	cs := w.plan(t, "bob", waitPlan)
	if got := flags(cs); got != "[] D[1] [] D[1 2 3]" {
		t.Fatalf("the lines' flags: %s", got)
	}
	l := cs.Items[3]
	eff := strings.Join(l.Effects, "\n")
	if l.Line != "Bind apps/assistant's mcp to apps/dice" || l.Blocked != "" || l.Admin || l.Wait == nil ||
		l.Wait.PlanWait != (delegation.PlanWait{Component: "apps/assistant", Slot: "mcp", Tile: "apps/dice", Kind: "http", Service: "mcp", Role: "reader"}) ||
		!strings.Contains(eff, "applies once apps/dice provides mcp; nothing is bound until then") || !strings.Contains(eff, "it waits at most 24 hours after you apply this plan, then lapses") ||
		!strings.Contains(eff, "for the role reader — and only that") || l.AfterText != "apps/dice, once it provides mcp" {
		t.Fatalf("the line that waits, in xbind's words: %+v\n%s", l, eff)
	}
	// without a tile agent started in that tile before it, nothing waits: the line can't be applied, as ever
	for name, items := range map[string]string{
		"no start": `[{"kind":"tile.create","args":{"template":"blank","path":"apps/dice"}},{"kind":"tile.create","args":{"template":"assistant","path":"apps/assistant"}},
			{"kind":"binding.set","args":{"component":"apps/assistant","slot":"mcp","provider":"apps/dice"}}]`,
		"the start after the line": `[{"kind":"tile.create","args":{"template":"blank","path":"apps/dice"}},{"kind":"tile.create","args":{"template":"assistant","path":"apps/assistant"}},
			{"kind":"binding.set","args":{"component":"apps/assistant","slot":"mcp","provider":"apps/dice"}},{"kind":"agent.start","args":{"tile":"apps/dice","brief":"b","harness":"claude"}}]`,
		"a start in another tile": `[{"kind":"tile.create","args":{"template":"blank","path":"apps/dice"}},{"kind":"agent.start","args":{"tile":"apps/x","brief":"b","harness":"claude"}},
			{"kind":"tile.create","args":{"template":"assistant","path":"apps/assistant"}},{"kind":"binding.set","args":{"component":"apps/assistant","slot":"mcp","provider":"apps/dice"}}]`,
	} {
		other := w.plan(t, "bob", items)
		for _, it := range other.Items {
			if it.Kind == ChangeBindingSet && (it.Wait != nil || !strings.Contains(it.Blocked, `does not provide the "mcp" service`)) {
				t.Errorf("%s: the binding: wait %v, blocked %q — want it blocked, never waiting", name, it.Wait, it.Blocked)
			}
		}
	}
	// the line is applied only with the lines it needs — the start among them
	if code, body := w.do("POST", "/delegate/changesets/"+cs.ID+"/approve", `{"items":[1,3,4]}`, bob); code != 400 || !strings.Contains(body, "needs line 2") {
		t.Fatalf("the waiting line without its start: %d %s", code, body)
	}
	done := w.approve(t, cs.ID, `{"items":[1,2,3,4]}`, bob)
	wait := done.Items[3].Wait
	if results(done) != "applied,applied,applied,waiting" || done.State != delegation.SetApplied || wait == nil ||
		time.Until(wait.Until) < 23*time.Hour || time.Until(wait.Until) > 25*time.Hour || w.binding("apps/assistant", "mcp") != "" {
		t.Fatalf("after Apply: %s %s, wait %+v, bound %q", done.State, results(done), wait, w.binding("apps/assistant", "mcp"))
	}
	// nothing yet: checks change nothing
	w.srv.CheckPlanWaits()
	w.dice(`{"runtime":"go"}`)
	if got := w.set(t, "bob", cs.ID); got.Items[3].Result != delegation.ItemWaiting || w.binding("apps/assistant", "mcp") != "" {
		t.Fatalf("before the tile provides anything: %s, bound %q", results(got), w.binding("apps/assistant", "mcp"))
	}
	// the tile's coding agent writes the manifest: many scans see it at once — one binding, one row
	w.write(map[string]string{"apps/dice/xbin.json": diceProvides, "apps/dice/backend/main.go": diceMain})
	w.rescan()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); w.srv.CheckPlanWaits() }()
	}
	wg.Wait()
	w.srv.CheckPlanWaits()
	got := w.set(t, "bob", cs.ID)
	if got.Items[3].Result != delegation.ItemApplied || got.Items[3].Inverse == nil || w.binding("apps/assistant", "mcp") != "apps/dice" {
		t.Fatalf("once apps/dice provides mcp: %s (%s), bound %q", results(got), got.Items[3].Error, w.binding("apps/assistant", "mcp"))
	}
	ok, refused := w.waitRows(t, "bob", cs.ID)
	if len(ok) != 1 || len(refused) != 0 || ok[0].Class != "changeset:binding.set" || ok[0].Agent == "" || ok[0].Path != "/api/xbin/bindings" {
		t.Fatalf("the log of the line that waited: applied %+v, refused %+v — want one row, of bob's plan", ok, refused)
	}
	// it can be undone like any applied line
	if code, body := w.do("POST", "/delegate/changesets/"+cs.ID+"/undo", "", bob); code != 200 || !strings.Contains(body, "Unbind apps/assistant's mcp") {
		t.Fatalf("undo after it applied: %d %s", code, body)
	}
}

// A tile that declares something else than was approved — another role,
// another kind, by instance, twice — is not bound: the line stays waiting,
// says why once, and applies when the tile declares what was approved.
func TestWaitingLineBindsOnlyWhatWasApproved(t *testing.T) {
	for name, c := range map[string]struct{ manifest, held string }{
		"a wider role":    {`{"runtime":"go","provides":{"mcp":{"kind":"http","service":"mcp","role":"writer"}}}`, `declares mcp for the role "writer": what you approved is the role reader`},
		"admin":           {`{"runtime":"go","provides":{"mcp":{"kind":"http","service":"mcp","role":"admin"}}}`, `declares mcp for the role "admin"`},
		"no role":         {`{"runtime":"go","provides":{"mcp":{"kind":"http","service":"mcp"}}}`, `declares mcp for the role ""`},
		"another kind":    {`{"runtime":"go","provides":{"mcp":{"kind":"net","role":"reader"}}}`, `what you approved is an http interface of the service mcp`},
		"by instance":     {`{"runtime":"go","provides":{"mcp":{"kind":"http","service":"mcp","role":"reader","instances":true}}}`, `as bound by instance`},
		"declared twice":  {`{"runtime":"go","provides":{"mcp":{"kind":"http","service":"mcp","role":"reader"},"more":{"kind":"http","service":"mcp","role":"admin"}}}`, `declares mcp more than once`},
		"another service": {`{"runtime":"go","provides":{"mcp":{"kind":"http","service":"openai","role":"reader"}}}`, `what you approved is an http interface of the service mcp`},
	} {
		t.Run(name, func(t *testing.T) {
			w, _, cs := waitWorld(t, "bob")
			w.dice(c.manifest)
			w.srv.CheckPlanWaits() // a second look says nothing again
			got := w.set(t, "bob", cs.ID).Items[3]
			if got.Result != delegation.ItemWaiting || !strings.Contains(got.Wait.Held, c.held) || w.binding("apps/assistant", "mcp") != "" {
				t.Fatalf("result %s, held %q (want %q), bound %q", got.Result, got.Wait.Held, c.held, w.binding("apps/assistant", "mcp"))
			}
			if ok, refused := w.waitRows(t, "bob", cs.ID); len(ok) != 0 || len(refused) != 1 || !strings.Contains(refused[0].Refused, c.held) {
				t.Fatalf("the log: applied %+v, refused %+v — want it said once", ok, refused)
			}
			// the person's own session reads the whole mismatch…
			_, bob := w.session("bob")
			var mine delegation.ChangeSet
			if code, body := w.do("GET", "/delegate/changesets/"+cs.ID, "", bob); code != 200 || json.Unmarshal([]byte(body), &mine) != nil ||
				mine.Items[3].Wait == nil || !strings.Contains(mine.Items[3].Wait.Held, c.held) {
				t.Fatalf("the person reads: %d %s", code, body)
			}
			// …their agent that it waits, and of why one fixed sentence: nothing the tile declared, none of xbind's bookkeeping —
			// one set or the list, and an admin who lets their agent read admin state all the same
			const fixed = "the tile declared something other than what was approved"
			agentReads := func(when string) {
				t.Helper()
				for _, path := range []string{"/delegate/changesets/" + cs.ID, "/delegate/changesets"} {
					code, body := w.do("GET", path, "", agentOf("bob"))
					var one delegation.ChangeSet
					var list struct{ Changesets []delegation.ChangeSet }
					if path == "/delegate/changesets" {
						if json.Unmarshal([]byte(body), &list) != nil || len(list.Changesets) == 0 {
							t.Fatalf("%s: the agent's list: %d %s", when, code, body)
						}
						for _, s := range list.Changesets {
							if s.ID == cs.ID {
								one = s
							}
						}
					} else if json.Unmarshal([]byte(body), &one) != nil {
						t.Fatalf("%s: the agent reads: %d %s", when, code, body)
					}
					if code != 200 || len(one.Items) != 4 || one.Items[3].Result != delegation.ItemWaiting || one.Items[3].Wait == nil {
						t.Fatalf("%s: the agent reads %s: %d %s", when, path, code, body)
					}
					if aw := one.Items[3].Wait; aw.Held != fixed || aw.Was != "" || aw.Owners != nil || aw.Tile != "apps/dice" || aw.Until.IsZero() {
						t.Errorf("%s: the agent's view of the held line at %s: %+v — want only %q", when, path, aw, fixed)
					}
					for _, leak := range []string{c.held, "apps/dice declares", `"owners"`, `"was"`} {
						if strings.Contains(strings.ReplaceAll(body, "\\\"", "\""), leak) {
							t.Errorf("%s: the agent's read of %s carries %q: %s", when, path, leak, body)
						}
					}
				}
			}
			agentReads("an agent")
			if _, err := w.store.SetState("bob", func(st *delegation.State) { st.AdminChanges = true }); err != nil {
				t.Fatal(err)
			}
			agentReads("an admin's agent that reads admin state")
			if _, err := w.store.SetState("bob", func(st *delegation.State) { st.AdminChanges = false }); err != nil {
				t.Fatal(err)
			}
			w.dice(diceProvides)
			if got := w.set(t, "bob", cs.ID).Items[3]; got.Result != delegation.ItemApplied || got.Wait.Held != "" || w.binding("apps/assistant", "mcp") != "apps/dice" {
				t.Fatalf("once it declares what was approved: %s held %q bound %q", got.Result, got.Wait.Held, w.binding("apps/assistant", "mcp"))
			}
		})
	}
}

// What ends a wait: its time, the person, their agent's end, a change to
// its tiles or the slot, and every check a line gets at Apply — run again
// at the moment it would apply. Ended, it never applies.
func TestWaitingLineEnds(t *testing.T) {
	type world struct {
		*csWorld
		cred func(*http.Request)
		cs   delegation.ChangeSet
	}
	cases := []struct {
		name string
		user string
		end  func(t *testing.T, w world)
		// want: the result once the tile then declares what was approved, and words of its reason
		want, why string
	}{
		{"it lapses after 24 hours", "bob", func(t *testing.T, w world) {
			if _, err := w.store.UpdateChangeSet("bob", w.cs.ID, func(c *delegation.ChangeSet) error {
				x := *c.Items[3].Wait
				x.Until = time.Now().Add(-time.Minute)
				c.Items[3].Wait = &x
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		}, delegation.ItemLapsed, "did not provide mcp within 24 hours"},
		{"the person takes the plan back", "bob", func(t *testing.T, w world) {
			if code, body := w.do("POST", "/delegate/changesets/"+w.cs.ID+"/reject", "", w.cred); code != 200 {
				t.Fatalf("reject: %d %s", code, body)
			}
		}, delegation.ItemCancelled, "you cancelled it"},
		{"the agent takes the plan back", "bob", func(t *testing.T, w world) {
			if code, body := w.do("DELETE", "/delegate/changesets/"+w.cs.ID, "", agentOf("bob")); code != 200 {
				t.Fatalf("withdraw: %d %s", code, body)
			}
		}, delegation.ItemCancelled, "your agent took the plan back"},
		{"the person undoes the plan", "bob", func(t *testing.T, w world) {
			if code, body := w.do("POST", "/delegate/changesets/"+w.cs.ID+"/undo", "", w.cred); code != 409 && code != 200 {
				t.Fatalf("undo: %d %s", code, body)
			}
		}, delegation.ItemCancelled, "you undid the plan"},
		{"workspace agents are switched off", "bob", func(t *testing.T, w world) {
			if code, body := w.do("PUT", "/delegate/workspace", `{"enabled":false}`, w.cred); code != 200 {
				t.Fatalf("off: %d %s", code, body)
			}
			if code, body := w.do("PUT", "/delegate/workspace", `{"enabled":true}`, w.cred); code != 200 { // and on again: what was ended stays ended
				t.Fatalf("on: %d %s", code, body)
			}
		}, delegation.ItemCancelled, "your workspace agent was stopped"},
		{"the provider is deleted", "bob", func(t *testing.T, w world) {
			if err := os.RemoveAll(filepath.Join(w.b.Reg.Root, "apps", "dice")); err != nil {
				t.Fatal(err)
			}
			w.rescan()
			w.srv.CheckPlanWaits()
			if got := w.set(t, "bob", w.cs.ID).Items[3]; got.Result != delegation.ItemCancelled {
				t.Fatalf("at the deletion already: %s", got.Result)
			}
		}, delegation.ItemCancelled, "apps/dice no longer exists"},
		{"the consumer is deleted", "bob", func(t *testing.T, w world) {
			if err := os.RemoveAll(filepath.Join(w.b.Reg.Root, "apps", "assistant")); err != nil {
				t.Fatal(err)
			}
			w.rescan()
		}, delegation.ItemCancelled, "apps/assistant no longer exists"},
		// made again at the same path, by the same owner, between two scans: xbind never saw the path empty — it is another tile all the same
		{"the provider is deleted and made again", "bob", func(t *testing.T, w world) {
			if err := os.RemoveAll(filepath.Join(w.b.Reg.Root, "apps", "dice")); err != nil {
				t.Fatal(err)
			}
			w.write(map[string]string{"apps/dice/xbin.json": diceProvides, "apps/dice/backend/main.go": diceMain})
			w.rescan()
			if owner := (brokerPolicy{w.b}).OwnerOf("apps/dice"); owner != "user:bob" {
				t.Fatalf("the tile made again is %s's", owner)
			}
		}, delegation.ItemCancelled, "apps/dice was deleted and made again since you approved this — it is another tile"},
		{"the consumer is deleted and made again", "bob", func(t *testing.T, w world) {
			dir := filepath.Join(w.b.Reg.Root, "apps", "assistant")
			manifest, err := os.ReadFile(filepath.Join(dir, "xbin.json"))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.RemoveAll(dir); err != nil {
				t.Fatal(err)
			}
			w.write(map[string]string{"apps/assistant/xbin.json": string(manifest)})
			w.rescan()
		}, delegation.ItemCancelled, "apps/assistant was deleted and made again since you approved this — it is another tile"},
		{"the provider changes owner", "bob", func(t *testing.T, w world) {
			if err := w.b.Users.SetOwner("apps/dice", "user:alice"); err != nil {
				t.Fatal(err)
			}
		}, delegation.ItemCancelled, "changed owner since you approved it"},
		{"the consumer changes owner", "bob", func(t *testing.T, w world) {
			if err := w.b.Users.SetOwner("apps/assistant", "org:fin"); err != nil {
				t.Fatal(err)
			}
		}, delegation.ItemCancelled, "changed owner since you approved it"},
		{"the slot is bound by someone meanwhile", "bob", func(t *testing.T, w world) {
			w.write(map[string]string{"apps/other/xbin.json": diceProvides, "apps/other/backend/main.go": diceMain})
			w.rescan()
			if code, body := w.do("POST", "/bindings", `{"component":"apps/assistant","slot":"mcp","provider":"apps/other"}`, w.cred); code != 200 {
				t.Fatalf("bind: %d %s", code, body)
			}
		}, delegation.ItemCancelled, "was bound by someone since you approved this"},
		{"the account is disabled", "alice", func(t *testing.T, w world) {
			u, _ := w.b.Users.Get("alice")
			u.Disabled = true
			if _, err := w.b.Users.Upsert(*u, ""); err != nil {
				t.Fatal(err)
			}
		}, delegation.ItemCancelled, "can no longer apply changes"},
		{"the tile turns agents away", "bob", func(t *testing.T, w world) {
			w.dice(`{"runtime":"go","agent":"off","provides":{"mcp":{"kind":"http","service":"mcp","role":"reader"}}}`)
		}, delegation.ItemCancelled, ""},
		{"the conversation that proposed it is over", "bob", func(t *testing.T, w world) {
			if ok, err := w.store.DeleteAgentSession("bob", "apps/q", w.cs.Session); err != nil || !ok {
				t.Fatal(ok, err)
			}
		}, delegation.ItemCancelled, "the conversation that proposed this is over"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cw, cred, cs := waitWorld(t, c.user)
			c.end(t, world{cw, cred, cs})
			before := cw.binding("apps/assistant", "mcp")
			if _, err := os.Stat(filepath.Join(cw.b.Reg.Root, "apps", "dice")); err == nil {
				cw.dice(strings.Replace(diceProvides, `{"runtime":"go"`, `{"runtime":"go","agent":"`+agentLevelOf(c.name)+`"`, 1))
			} else {
				cw.srv.CheckPlanWaits()
			}
			got := cw.set(t, c.user, cs.ID).Items[3]
			if got.Result != c.want || !strings.Contains(got.Error, c.why) || cw.binding("apps/assistant", "mcp") != before {
				t.Fatalf("result %s (%q), want %s (%q); the slot: %q, was %q", got.Result, got.Error, c.want, c.why, cw.binding("apps/assistant", "mcp"), before)
			}
			if ok, _ := cw.waitRows(t, c.user, cs.ID); len(ok) != 0 {
				t.Fatalf("an ended line was applied: %+v", ok)
			}
			// ended is ended: nothing brings it back
			cw.srv.CheckPlanWaits()
			if again := cw.set(t, c.user, cs.ID).Items[3]; again.Result != c.want {
				t.Fatalf("after another look: %s", again.Result)
			}
		})
	}
}

func agentLevelOf(name string) string {
	if name == "the tile turns agents away" {
		return "off"
	}
	return "full"
}

// While its person's agent is paused the line neither applies nor ends: it
// applies when they resume — if its time isn't up.
func TestWaitingLineWaitsOutAPause(t *testing.T) {
	w, bob, cs := waitWorld(t, "bob")
	if code, body := w.do("PUT", "/delegate/state", `{"paused":true}`, bob); code != 200 {
		t.Fatalf("pause: %d %s", code, body)
	}
	w.dice(diceProvides)
	if got := w.set(t, "bob", cs.ID).Items[3]; got.Result != delegation.ItemWaiting || w.binding("apps/assistant", "mcp") != "" {
		t.Fatalf("while paused: %s, bound %q", got.Result, w.binding("apps/assistant", "mcp"))
	}
	if code, body := w.do("PUT", "/delegate/state", `{"paused":false}`, bob); code != 200 {
		t.Fatalf("resume: %d %s", code, body)
	}
	w.srv.CheckPlanWaits()
	if got := w.set(t, "bob", cs.ID).Items[3]; got.Result != delegation.ItemApplied || w.binding("apps/assistant", "mcp") != "apps/dice" {
		t.Fatalf("after the resume: %s (%s), bound %q", got.Result, got.Error, w.binding("apps/assistant", "mcp"))
	}
}

// A person's own waiting line is theirs with no admin; one that takes an
// admin's rights is the admin's to approve — and the rights are read again
// when it would apply: an admin who is one no longer gets nothing bound.
func TestWaitingLineIsHeldToItsPersonsRights(t *testing.T) {
	// alice, no admin: her own two tiles
	w, _, cs := waitWorld(t, "alice")
	if cs.Items[3].Admin || cs.Items[3].NeedsAdmin {
		t.Fatalf("a binding between alice's own tiles: %+v", cs.Items[3])
	}
	w.dice(diceProvides)
	if got := w.set(t, "alice", cs.ID).Items[3]; got.Result != delegation.ItemApplied || w.binding("apps/assistant", "mcp") != "apps/dice" {
		t.Fatalf("alice's own line: %s (%s)", got.Result, got.Error)
	}

	// the account is read again when it would apply: alice, disabled meanwhile, gets nothing bound (TestWaitingLineEnds)
}

// A line that takes an admin's rights waits only for a person who can apply
// it themselves (D279 as amended; D243 had it never wait): an admin's own
// line is approved on Apply's recent sign-in and applied, with their rights
// as they are then, once the tile provides it. Anyone else's is blocked,
// with xbind's words for what to do (propose it again once the tile
// provides the interface), which the agent reads too — never offered to
// ask an admin; and no line of a request to the admins waits.
func TestAnAdminsLineWaitsOnlyForWhoCanApplyIt(t *testing.T) {
	const plan = `[{"kind":"tile.create","args":{"template":"blank","path":"apps/dice"}},{"kind":"agent.start","args":{"tile":"apps/dice","brief":"b","harness":"claude"}},
		{"kind":"binding.set","args":{"component":"apps/x","slot":"mcp","provider":"apps/dice"}}]`
	const later = "apps/dice provides no mcp yet, and this binding takes an admin's rights — only a binding you can apply yourself may wait for a tile to be built. Propose it again, in a plan of its own, once apps/dice provides mcp"
	t.Run("an admin", func(t *testing.T) {
		w := startingWorld(t)
		w.write(map[string]string{"apps/x/xbin.json": `{"runtime":"go","interfaces":{"mcp":{"kind":"http","service":"mcp","multi":true}}}`})
		w.rescan()
		sid, bob := w.session("bob")
		w.a.TestAgeSession(sid, 11*time.Minute, 0)
		cs := w.plan(t, "bob", plan)
		l := cs.Items[2]
		if l.Wait == nil || l.Blocked != "" || l.Later != "" || !l.Admin || l.NeedsAdmin || len(l.Effects) != 5 ||
			l.Effects[3] != "it is applied as you, with an admin's rights, only if you still have them then" {
			t.Fatalf("the workspace's tile bound to bob's tile still to be built: %+v\n%s", l, strings.Join(l.Effects, "\n"))
		}
		if code, body := w.do("POST", "/delegate/changesets/"+cs.ID+"/approve", `{"items":[1,2,3]}`, bob); code != 403 || !strings.Contains(body, `"stepUp":"password"`) {
			t.Fatalf("an admin's waiting line on an old sign-in: %d %s", code, body)
		}
		if done := w.approve(t, cs.ID, `{"items":[1,2,3],"password":"password1"}`, bob); results(done) != "applied,applied,waiting" {
			t.Fatalf("the plan: %s (%s)", results(done), done.Items[2].Error)
		}
		w.dice(diceProvides)
		if got := w.set(t, "bob", cs.ID).Items[2]; got.Result != delegation.ItemApplied || w.binding("apps/x", "mcp") != "apps/dice" ||
			w.b.Reg.Workspace().BindingCaps["apps/x"]["mcp"]["apps/dice"] != "reader" {
			t.Fatalf("once the tile provides mcp: %s (%s), bound %q", got.Result, got.Error, w.binding("apps/x", "mcp"))
		}
	})
	t.Run("a person who is none", func(t *testing.T) {
		w := startingWorld(t)
		w.write(map[string]string{"apps/x/xbin.json": `{"runtime":"go","interfaces":{"mcp":{"kind":"http","service":"mcp","multi":true}}}`})
		w.rescan()
		_, cred := w.session("alice")
		_, bob := w.session("bob")
		cs := w.plan(t, "alice", plan)
		l := cs.Items[2]
		if l.Wait != nil || l.Blocked != later || l.Later != later || !l.Admin || l.NeedsAdmin {
			t.Fatalf("the workspace's tile bound to a tile still to be built: %+v — want it blocked with xbind's words, not waiting, not to be asked", l)
		}
		// the agent reads what to do (the words name the line's own tiles and nothing else), not the refusal's own text
		code, body := w.do("GET", "/delegate/changesets/"+cs.ID, "", agentOf("alice"))
		if code != 200 || !strings.Contains(body, `"later":"apps/dice provides no mcp yet`) {
			t.Fatalf("the agent reads: %d %s", code, body)
		}
		done := w.approve(t, cs.ID, `{"items":[1,2]}`, cred)
		if results(done) != "applied,applied,blocked" {
			t.Fatalf("the plan: %s", results(done))
		}
		if code, body := w.do("POST", "/delegate/changesets/"+cs.ID+"/ask", "", cred); code == 200 {
			t.Fatalf("a line xbind can't apply was sent to the admins: %s", body)
		}
		w.dice(diceProvides)
		if got := w.set(t, "alice", cs.ID).Items[2]; got.Result != delegation.ItemBlocked || w.binding("apps/x", "mcp") != "" {
			t.Fatalf("after the tile provides mcp: %s, bound %q — nothing waited", got.Result, w.binding("apps/x", "mcp"))
		}
		// proposed again once the tile provides it: an admin's line she asks for; no line of the admin's copy waits
		again := w.plan(t, "alice", `[{"kind":"binding.set","args":{"component":"apps/x","slot":"mcp","provider":"apps/dice"}}]`)
		if again.Items[0].Wait != nil || again.Items[0].Later != "" || !again.Items[0].NeedsAdmin {
			t.Fatalf("proposed again: %+v", again.Items[0])
		}
		if code, body := w.do("POST", "/delegate/changesets/"+again.ID+"/ask", "", cred); code != 200 {
			t.Fatalf("ask: %d %s", code, body)
		}
		var apply delegation.ChangeSet
		sets, _ := w.store.ChangeSets("bob")
		for _, o := range sets {
			if o.From == "alice" && o.AskOf == again.ID {
				apply = o
			}
		}
		if apply.From != "alice" || apply.Items[0].Wait != nil {
			t.Fatalf("the admin's copy: %+v", apply)
		}
		if out := w.approve(t, apply.ID, `{"items":[1],"password":"password1"}`, bob); results(out) != "applied" || w.binding("apps/x", "mcp") != "apps/dice" {
			t.Fatalf("the admin applies it now: %s, bound %q", results(out), w.binding("apps/x", "mcp"))
		}
	})
	// a waiting line of a request to the admins can't be made — and one found on disk all the same ends, unbound
	w, _, cs := waitWorld(t, "bob")
	if _, err := w.store.UpdateChangeSet("bob", cs.ID, func(c *delegation.ChangeSet) error { c.From = "alice"; return nil }); err != nil {
		t.Fatal(err)
	}
	w.dice(diceProvides)
	if got := w.set(t, "bob", cs.ID).Items[3]; got.Result != delegation.ItemCancelled || got.Error != "a line of a request to the admins doesn't wait: nothing was bound" || w.binding("apps/assistant", "mcp") != "" {
		t.Fatalf("a request's line found waiting: %s (%q), bound %q", got.Result, got.Error, w.binding("apps/assistant", "mcp"))
	}
}

// Nothing but a binding to a tile an earlier line starts a tile agent in —
// or of a slot of a tile an earlier line starts one in (D279), or both
// (D336) — can wait:
// over every kind, with a start before it in every tile it could name, on
// tiles that exist and tiles the plan makes. A line that waits is one its
// person applies themselves: personal, or an admin's line of an admin.
func TestOnlyABindingWaits(t *testing.T) {
	w := changeSetWorld(t)
	planTemplates(t, w)
	w.write(map[string]string{
		"apps/empty/xbin.json":  `{}`,
		"apps/asst/xbin.json":   `{"runtime":"go","interfaces":{"mcp":{"kind":"http","service":"mcp","multi":true},"llm":{"kind":"http","service":"openai","multi":true},"net":{"kind":"net"}}}`,
		"apps/tool/xbin.json":   diceProvides,
		"apps/tool-a/xbin.json": diceProvides,
		"apps/two/xbin.json":    `{"runtime":"go","provides":{"a":{"kind":"http","service":"a"},"b":{"kind":"http","service":"b"}}}`,
		"apps/exp/xbin.json":    `{"runtime":"go","exposes":{"mcp":{"kind":"http","paths":["/*"]}}}`,
	})
	w.rescan()
	for tile, owner := range map[string]string{"apps/tool": "user:bob", "apps/tool-a": "user:alice", "apps/two": "user:bob", "apps/exp": "user:bob"} {
		if err := w.b.Users.SetOwner(tile, owner); err != nil {
			t.Fatal(err)
		}
	}
	plannedFor := func(user string) []delegation.PlannedTile {
		return []delegation.PlannedTile{
			{N: 1, Path: "apps/p-blank", Template: "blank", Owner: "user:" + user, Manifest: []byte(`{}`)},
			{N: 2, Path: "apps/p-asst", Template: "assistant", Owner: "user:" + user, Manifest: []byte(`{"interfaces":{"mcp":{"kind":"http","service":"mcp","multi":true},"llm":{"kind":"http","service":"openai","multi":true},"net":{"kind":"net"}}}`)},
		}
	}
	tiles := []string{"apps/empty", "apps/asst", "apps/tool", "apps/tool-a", "apps/two", "apps/exp", "apps/x", "apps/pg", "apps/p-blank", "apps/p-asst", "apps/nope"}
	var starts []delegation.PlannedStart
	for i, tile := range tiles {
		starts = append(starts, delegation.PlannedStart{N: 3 + i, Tile: tile})
	}
	var ops []delegation.ChangeOp
	op := func(kind string, args map[string]any) {
		ops = append(ops, delegation.ChangeOp{Kind: kind, Args: mustJSON(args)})
	}
	for _, a := range tiles {
		for _, b := range append([]string{"xbin:llm", "internet", "none"}, tiles...) {
			for _, slot := range []string{"mcp", "llm", "net", "nope"} {
				op(ChangeBindingSet, map[string]any{"component": a, "slot": slot, "provider": b})
				op(ChangeBindingSet, map[string]any{"component": a, "slot": slot, "providers": []string{b, "apps/tool"}})
				op(ChangeBindingSet, map[string]any{"component": a, "slot": slot, "provider": b, "add": true})
				op(ChangeBindingSet, map[string]any{"component": a, "slot": slot, "provider": b, "provides": map[string]string{"service": "mcp"}}) // D336
				op(ChangeBindingRemove, map[string]any{"component": a, "slot": slot, "provider": b})
			}
			op(ChangeGrantAdd, map[string]any{"from": a, "target": b, "role": "reader"})
			op(ChangeGrantRevoke, map[string]any{"from": a, "target": b, "role": "reader"})
		}
		op(ChangeBindingRemove, map[string]any{"component": a, "slot": "mcp"})
		op(ChangeOrgShare, map[string]any{"org": "fin", "tile": a, "level": "read"})
		op(ChangeLimitsSet, map[string]any{"tile": a, "kind": "memMiB", "value": 4096})
		op(ChangeTileCreate, map[string]any{"template": "blank", "path": a + "/in"})
		op(ChangeTileCreate, map[string]any{"template": "tool", "path": a})
	}
	slotWaits, provideWaits, adminWaits, bothWaits := 0, 0, 0, 0
	for _, user := range []string{"bob", "alice"} { // an admin; a person who is none
		p := personP(t, w.partWS, user)
		planned := plannedFor(user)
		component := func(path string) *registry.Component {
			if pt, ok := plannedTile(planned, path); ok {
				return plannedComponent(pt)
			}
			c, _ := w.b.Reg.Component(path)
			return c
		}
		for _, o := range ops {
			pv, err := w.b.PreviewPlan(p, o, planned, starts)
			if err != nil || pv.Waits == nil {
				// and with no start before it, nothing waits at all
				continue
			}
			var body bindingBody
			_ = json.Unmarshal(o.Args, &body)
			wt := *pv.Waits
			if pv.Blocked != "" || pv.Admin && user != "bob" {
				t.Errorf("%s: %s waits though it can't be applied, or not by its person (admin %v, blocked %q)", user, o.Args, pv.Admin, pv.Blocked)
			}
			if o.Kind != ChangeBindingSet || body.Provider == "" || body.Add || wt.Tile != body.Provider || wt.Component != body.Component || wt.Slot != body.Slot ||
				wt.Kind != "http" || body.Provider == "xbin:llm" || !pv.Deferred || pv.Pin == "" {
				t.Errorf("%s: %s %s waits (%+v): only a binding of one slot to one tile, pinned, may", user, o.Kind, o.Args, wt)
			}
			if pv.Admin {
				adminWaits++
			}
			if wt.BothWait() {
				// both ends a tile agent's of the plan, each still to declare its end or declaring exactly
				// what the line pins — the provide the line said (D336)
				bothWaits++
				c, pc := component(wt.Component), component(wt.Tile)
				if state, _ := provideSide(pc, wt); !slotSideOpen(c, wt.Slot, wt.Service) || state == delegation.WaitHeld {
					t.Errorf("%s: %s waits for both ends, one of which declares something else (%+v)", user, o.Args, wt)
				}
				if _, _, both := bothStarts(starts, wt.Component, wt.Tile); !both || wt.Service != "mcp" || wt.Role != "reader" || !strings.Contains(string(o.Args), `"provides"`) {
					t.Errorf("%s: %s waits for both ends without a start in each, or pinned to another provide than it said (%+v)", user, o.Args, wt)
				}
				continue
			}
			if wt.SlotWait() {
				slotWaits++
				c, pc := component(wt.Component), component(wt.Tile)
				_, declared := c.Manifest.Interfaces[wt.Slot]
				_, exposed := c.Manifest.Exposes[wt.Slot]
				if declared || exposed {
					t.Errorf("%s: %s waits for a slot %s already declares", user, o.Args, wt.Component)
				}
				if https := httpProvides(pc); len(https) != 1 || pc.Manifest.Provides[https[0]].Service != wt.Service || provideRole(pc.Manifest.Provides[https[0]]) != wt.Role {
					t.Errorf("%s: %s waits for its slot, bound to %s, which doesn't provide one http interface as pinned (%+v)", user, o.Args, wt.Tile, wt)
				}
				continue
			}
			provideWaits++
			if wt.Service == "" || wt.Role != delegation.WaitRole {
				t.Errorf("%s: %s waits for a provide of no service, or not as reader (%+v)", user, o.Args, wt)
			}
			if pc, ok := w.b.Reg.Component(wt.Tile); ok && !providesNone(pc, wt.Service) {
				t.Errorf("%s: %s waits on %s, which provides %s already", user, o.Args, wt.Tile, wt.Service)
			}
		}
		for _, o := range ops { // with no start before it, nothing waits at all
			if pv, err := w.b.PreviewPlan(p, o, planned, nil); err == nil && pv.Waits != nil {
				t.Errorf("%s: %s waits with no start before it", user, o.Args)
			}
		}
	}
	if slotWaits == 0 || provideWaits == 0 || adminWaits == 0 || bothWaits == 0 {
		t.Fatalf("slot waits %d, provide waits %d, both-ends waits %d, an admin's %d: the property is checked on too little", slotWaits, provideWaits, bothWaits, adminWaits)
	}
}

// …and through the API, for every kind in every position after a start, for
// an admin and for a person who is none, proposed and asked of an admin:
// a line that waits is a binding its person applies themselves (an admin's
// only for an admin), and no line of a request waits.
func TestOnlyAPersonsOwnBindingWaits(t *testing.T) {
	// a world for each person and line: a person's agent acts at most 30
	// times a minute, and a plan refused for that says nothing of waits
	world := func() *csWorld {
		w := startingWorld(t)
		w.write(map[string]string{"apps/x/xbin.json": `{"runtime":"go","interfaces":{"mcp":{"kind":"http","service":"mcp","multi":true}}}`,
			"apps/mine/xbin.json": `{"runtime":"go","interfaces":{"mcp":{"kind":"http","service":"mcp","multi":true}}}`, "apps/crm/xbin.json": crmProvides})
		w.rescan()
		for _, tile := range []string{"apps/mine", "apps/crm"} {
			if err := w.b.Users.SetOwner(tile, "user:alice"); err != nil {
				t.Fatal(err)
			}
		}
		return w
	}
	lines := []string{
		`{"kind":"binding.set","args":{"component":"apps/x","slot":"mcp","provider":"apps/dice"}}`,
		`{"kind":"binding.set","args":{"component":"apps/mine","slot":"mcp","provider":"apps/dice"}}`,
		`{"kind":"binding.set","args":{"component":"apps/assistant","slot":"mcp","provider":"apps/dice"}}`,
		`{"kind":"binding.set","args":{"component":"apps/assistant","slot":"llm","provider":"xbin:llm"}}`,
		`{"kind":"grant.add","args":{"from":"apps/assistant","target":"apps/dice","role":"reader"}}`,
		`{"kind":"org.share","args":{"org":"fin","tile":"apps/dice","level":"read"}}`,
		`{"kind":"limits.set","args":{"tile":"apps/dice","kind":"memMiB","value":4096}}`,
		`{"kind":"binding.remove","args":{"component":"apps/mine","slot":"mcp"}}`,
		`{"kind":"binding.set","args":{"component":"apps/dice","slot":"crm","provider":"apps/crm"}}`, // a slot its tile agent is to declare (D279)
	}
	waits, slots := 0, 0
	for _, user := range []string{"bob", "alice"} {
		for i, line := range lines {
			w := world()
			_, cred := w.session(user)
			for _, pos := range []string{"after the start", "before the start"} {
				dice, asst := fmt.Sprintf("apps/dice-%s-%d-%d", user, i, len(pos)), fmt.Sprintf("apps/asst-%s-%d-%d", user, i, len(pos))
				l := strings.NewReplacer("apps/dice", dice, "apps/assistant", asst).Replace(line)
				start := `{"kind":"agent.start","args":{"tile":"` + dice + `","brief":"b","harness":"claude"}}`
				items := `[{"kind":"tile.create","args":{"template":"blank","path":"` + dice + `"}},{"kind":"tile.create","args":{"template":"assistant","path":"` + asst + `"}},` + start + `,` + l + `]`
				if pos == "before the start" {
					items = `[{"kind":"tile.create","args":{"template":"blank","path":"` + dice + `"}},{"kind":"tile.create","args":{"template":"assistant","path":"` + asst + `"}},` + l + `,` + start + `]`
				}
				code, body := w.do("POST", "/delegate/plans", `{"title":"t","items":`+items+`}`, agentOf(user))
				if code == http.StatusTooManyRequests {
					t.Fatalf("%s, %s, %s: refused for acting too fast — the test checks nothing past this: %s", user, pos, l, body)
				}
				if code != 200 {
					continue // (a line a plan can't hold on a tile still to be made: nothing to wait)
				}
				var got delegation.ChangeSet
				_ = json.Unmarshal([]byte(body), &got)
				cs := w.set(t, user, got.ID)
				for _, it := range cs.Items {
					if it.Wait == nil {
						continue
					}
					waits++
					if it.Wait.SlotWait() {
						slots++
					}
					if it.Kind != ChangeBindingSet || it.Admin && user != "bob" || it.NeedsAdmin || it.Blocked != "" || pos != "after the start" ||
						!it.Wait.SlotWait() && it.Wait.Tile != dice || it.Wait.SlotWait() && (it.Wait.Component != dice || it.Wait.Tile != "apps/crm") {
						t.Errorf("%s, %s, %s: waits — %+v", user, pos, l, it)
					}
				}
				// applied, then asked of an admin: whatever reaches an admin's copy does not wait
				var chosen []string
				for _, it := range cs.Items {
					if !it.NeedsAdmin && it.Blocked == "" && !it.Admin {
						chosen = append(chosen, fmt.Sprint(it.N))
					}
				}
				if len(chosen) > 0 {
					w.do("POST", "/delegate/changesets/"+cs.ID+"/approve", `{"items":[`+strings.Join(chosen, ",")+`]}`, cred)
				}
				w.do("POST", "/delegate/changesets/"+cs.ID+"/ask", "", cred)
				for _, adm := range []string{"bob"} {
					sets, _ := w.store.ChangeSets(adm)
					for _, o := range sets {
						for _, it := range o.Items {
							if o.From != "" && (it.Wait != nil || it.Result == delegation.ItemWaiting) {
								t.Errorf("%s, %s, %s: a line of a request to the admins waits — %+v", user, pos, l, it)
							}
							if it.Result == delegation.ItemWaiting && it.Kind != ChangeBindingSet {
								t.Errorf("%s, %s, %s: an admin's line is waiting — %+v", user, pos, l, it)
							}
						}
					}
				}
				// keep the store's open sets under its cap
				for _, u := range []string{"alice", "bob"} {
					sets, _ := w.store.ChangeSets(u)
					for _, o := range sets {
						if o.Open() {
							_, _ = w.store.UpdateChangeSet(u, o.ID, func(c *delegation.ChangeSet) error { c.State = delegation.SetRejected; return nil })
						}
					}
				}
			}
		}
	}
	if waits == 0 || slots == 0 {
		t.Fatalf("%d lines waited, %d for a slot: the property is checked on too little", waits, slots)
	}
}

// A tile agent that acts without asking (D251) can provide what a waiting
// line binds before the apply reaches that line: the line is judged as it
// was approved — a line that waits — and bound at once, if the tile
// provides exactly that; never stale for being early.
func TestWaitingLineTheTileAlreadyProvides(t *testing.T) {
	w := startingWorld(t)
	_, bob := w.session("bob")
	w.srv.PlanStarter = func(context.Context, auth.Principal, []byte) (string, int, string) {
		// the tile's coding agent writes the manifest before the apply reaches the binding
		w.write(map[string]string{"apps/dice/xbin.json": diceProvides, "apps/dice/backend/main.go": diceMain})
		w.rescan()
		return "sess-1", 200, ""
	}
	cs := w.plan(t, "bob", waitPlan)
	done := w.approve(t, cs.ID, `{"items":[1,2,3,4]}`, bob)
	w.srv.CheckPlanWaits()
	got := w.set(t, "bob", cs.ID)
	if results(got) != "applied,applied,applied,applied" || w.binding("apps/assistant", "mcp") != "apps/dice" {
		t.Fatalf("a binding whose tile provided early: %s (%s; apply answered %s), bound %q", results(got), got.Items[3].Error, results(done), w.binding("apps/assistant", "mcp"))
	}
	if ok, refused := w.waitRows(t, "bob", cs.ID); len(ok) != 1 || len(refused) != 0 {
		t.Fatalf("the log: applied %+v, refused %+v — want one row, of bob's plan", ok, refused)
	}
	// …and one that provides something else than was approved is not bound: it waits, as any waiting line does
	w2 := startingWorld(t)
	_, bob2 := w2.session("bob")
	w2.srv.PlanStarter = func(context.Context, auth.Principal, []byte) (string, int, string) {
		w2.write(map[string]string{"apps/dice/xbin.json": strings.Replace(diceProvides, `"role":"reader"`, `"role":"writer"`, 1), "apps/dice/backend/main.go": diceMain})
		w2.rescan()
		return "sess-1", 200, ""
	}
	cs2 := w2.plan(t, "bob", waitPlan)
	w2.approve(t, cs2.ID, `{"items":[1,2,3,4]}`, bob2)
	w2.srv.CheckPlanWaits()
	if got := w2.set(t, "bob", cs2.ID); got.Items[3].Result == delegation.ItemApplied || w2.binding("apps/assistant", "mcp") != "" {
		t.Fatalf("a binding whose tile provided another role early: %s, bound %q", results(got), w2.binding("apps/assistant", "mcp"))
	}
}

// …but early is not changed: a line whose tile provided before Apply
// reached it goes stale where it isn't the line proposed any more — the
// slot bound to another tile since the review, or a warning it didn't
// carry — never binding over what changed (D251 review M1).
func TestWaitingLineProvidedEarlyIsHeldToTheProposal(t *testing.T) {
	const later = `[
	{"kind":"tile.create","args":{"template":"blank","path":"apps/dice"},"why":"the tool's tile"},
	{"kind":"agent.start","args":{"tile":"apps/dice","brief":"Goal: an MCP server with roll_dice.","harness":"claude"},"why":"build it"},
	{"kind":"binding.set","args":{"component":"apps/assistant","slot":"mcp","provider":"apps/dice"},"why":"the tool"}]`
	setup := func(t *testing.T, manifest string) (*csWorld, func(*http.Request), delegation.ChangeSet) {
		t.Helper()
		w := startingWorld(t)
		_, bob := w.session("bob")
		first := w.plan(t, "bob", `[{"kind":"tile.create","args":{"template":"assistant","path":"apps/assistant"},"why":"the assistant"},
			{"kind":"tile.create","args":{"template":"tool","path":"apps/other"},"why":"another tool"}]`)
		if done := w.approve(t, first.ID, `{"items":[1,2]}`, bob); results(done) != "applied,applied" {
			t.Fatalf("the tiles before: %s", results(done))
		}
		w.srv.PlanStarter = func(context.Context, auth.Principal, []byte) (string, int, string) {
			w.write(map[string]string{"apps/dice/xbin.json": manifest, "apps/dice/backend/main.go": diceMain}) // the coding agent, quick
			w.rescan()
			return "sess-1", 200, ""
		}
		cs := w.plan(t, "bob", later)
		if l := cs.Items[2]; l.Wait == nil || len(l.Warnings) != 0 {
			t.Fatalf("the binding as proposed: %+v", l)
		}
		return w, bob, cs
	}
	// the slot bound to another tile between the review and Apply
	w, bob, cs := setup(t, diceProvides)
	if code, body := w.do("POST", "/bindings", `{"component":"apps/assistant","slot":"mcp","provider":"apps/other"}`, bob); code != 200 {
		t.Fatalf("bob binds the slot by hand: %d %s", code, body)
	}
	w.approve(t, cs.ID, `{"items":[1,2,3]}`, bob)
	w.srv.CheckPlanWaits()
	if got := w.set(t, "bob", cs.ID); got.Items[2].Result != delegation.ItemStale || w.binding("apps/assistant", "mcp") != "apps/other" {
		t.Fatalf("a slot rebound since the review: %s (%s), bound %q", results(got), got.Items[2].Error, w.binding("apps/assistant", "mcp"))
	}
	// a warning the line didn't carry: the tile came up keeping each person's data apart, as the assistant does
	w2, bob2, cs2 := setup(t, `{"runtime":"go","partition":["user"],"provides":{"mcp":{"kind":"http","service":"mcp","role":"reader"}}}`)
	w2.write(map[string]string{"apps/assistant/xbin.json": `{"runtime":"go","partition":["user"],"interfaces":{"mcp":{"kind":"http","service":"mcp","multi":true}}}`})
	w2.rescan()
	w2.approve(t, cs2.ID, `{"items":[1,2,3]}`, bob2)
	w2.srv.CheckPlanWaits()
	if got := w2.set(t, "bob", cs2.ID); got.Items[2].Result != delegation.ItemStale || w2.binding("apps/assistant", "mcp") != "" {
		t.Fatalf("a binding that gained a warning: %s (%s), bound %q", results(got), got.Items[2].Error, w2.binding("apps/assistant", "mcp"))
	}
}

// covers the D251 re-review's M1 (D252) — a waiting line is held to the
// warnings its person saw whichever way the build goes: a tile that
// provides only after Apply (the usual, slow build) and comes up with a
// warning the line didn't carry ends, nothing bound — as one that provided
// before Apply reached it is stale.
func TestAWaitingLineThatGainsAWarningIsNeverBound(t *testing.T) {
	const later = `[
	{"kind":"tile.create","args":{"template":"blank","path":"apps/dice"},"why":"the tool's tile"},
	{"kind":"agent.start","args":{"tile":"apps/dice","brief":"Goal: an MCP server with roll_dice.","harness":"claude"},"why":"build it"},
	{"kind":"binding.set","args":{"component":"apps/assistant","slot":"mcp","provider":"apps/dice"},"why":"the tool"}]`
	const partitioned = `{"runtime":"go","partition":["user"],"provides":{"mcp":{"kind":"http","service":"mcp","role":"reader"}}}`
	for _, early := range []bool{true, false} {
		w := startingWorld(t)
		_, bob := w.session("bob")
		first := w.plan(t, "bob", `[{"kind":"tile.create","args":{"template":"assistant","path":"apps/assistant"},"why":"the assistant"}]`)
		if done := w.approve(t, first.ID, `{"items":[1]}`, bob); results(done) != "applied" {
			t.Fatalf("the assistant: %s", results(done))
		}
		build := func() { // the coding agent's work: the tool, and the assistant now keeping each person's data apart
			w.write(map[string]string{"apps/dice/xbin.json": partitioned, "apps/dice/backend/main.go": diceMain,
				"apps/assistant/xbin.json": `{"runtime":"go","partition":["user"],"interfaces":{"mcp":{"kind":"http","service":"mcp","multi":true}}}`})
			w.rescan()
		}
		w.srv.PlanStarter = func(context.Context, auth.Principal, []byte) (string, int, string) {
			if early {
				build()
			}
			return "sess-1", 200, ""
		}
		cs := w.plan(t, "bob", later)
		if l := cs.Items[2]; l.Wait == nil || len(l.Warnings) != 0 {
			t.Fatalf("the binding as proposed: %+v", l)
		}
		w.approve(t, cs.ID, `{"items":[1,2,3]}`, bob)
		if !early {
			if got := w.set(t, "bob", cs.ID); got.Items[2].Result != delegation.ItemWaiting {
				t.Fatalf("a slow build: the binding should wait, it is %s (%s)", got.Items[2].Result, got.Items[2].Error)
			}
			build()
		}
		w.srv.CheckPlanWaits()
		got := w.set(t, "bob", cs.ID)
		if r := got.Items[2].Result; r == delegation.ItemApplied || r == delegation.ItemWaiting || w.binding("apps/assistant", "mcp") != "" {
			t.Fatalf("early %v: a binding that gained a warning: %s (%s), bound %q", early, results(got), got.Items[2].Error, w.binding("apps/assistant", "mcp"))
		}
		if !early && !strings.Contains(got.Items[2].Error, "warning") {
			t.Errorf("why it ended: %q", got.Items[2].Error)
		}
	}
}
