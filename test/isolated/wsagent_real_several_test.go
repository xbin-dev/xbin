//go:build linux && integration

package isolated

// wsagent_real_several_test.go — one change across six tiles, asked of the
// workspace agent in one message, against a REAL model (D441): it has to find
// who uses the orders' ids, start one agent on all of them (or several, or
// none: what it chooses is what this looks at), and tell its person how it
// went. Its person allows what it asks for and says nothing more. People use
// the tiles all the time meanwhile (test/ordersfam); afterwards somebody uses
// each of them and its page. On the rig of wsagent_real_test.go, as the
// scenario "several", which has to be named; the tile agents are real too, on
// xbin Agent:
//
//	XBIN_REAL_SCENARIOS=several XBIN_REAL_LLM_BASE=http://127.0.0.1:28080/c/<name>/v1 …
//
// On an xbind whose workspace agent can't start one agent on several tiles it
// shows the way of before: an agent for each tile, or pull requests.
// XBIN_REAL_REHEARSE=1, with hack/fakeopenai for a model, changes nothing and
// says whether the rig and the shop stand.
//
// XBIN_REAL_LOOK=<folder>: somebody takes pictures of the run. The test says
// there what is on screen now (an empty file: ready, pending-1, over), and
// goes on once <name>.seen is there, a minute later at most. A rehearsal then
// has something to look at: one brief on the six tiles, and its start.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/test/ordersfam"
)

const (
	realSeveralID  = "several"
	realSeveralAsk = "Order ids should become text (`ord_…`) in Orders and everything that uses it. Old links have to keep working."
)

// look has whoever takes pictures of the run take one of what.
func (e *realEnv) look(what string) {
	dir := os.Getenv("XBIN_REAL_LOOK")
	if dir == "" {
		return
	}
	if err := os.WriteFile(filepath.Join(dir, what), nil, 0o600); err != nil {
		e.t.Fatal(err)
	}
	for end := time.Now().Add(time.Minute); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(dir, what+".seen")); err == nil {
			return
		}
	}
	e.t.Logf("nobody took a picture of %s", what)
}

// severalScript is what the scripted model does with the person's message.
func severalScript() string {
	if os.Getenv("XBIN_REAL_LOOK") == "" {
		return "workspace_map {}"
	}
	if f := os.Getenv("XBIN_REAL_LOOK_BRIEF"); f != "" { // (a brief a real model wrote)
		var brief map[string]any
		if b, err := os.ReadFile(f); err == nil && json.Unmarshal(b, &brief) == nil {
			return "workspace_map {} ;; tile_agent_brief " + wsArg(brief) + ` ;; tile_agent_start {"brief": 1}`
		}
	}
	var needs []map[string]string
	for _, tile := range ordersfam.Tiles {
		needs = append(needs, map[string]string{"tile": tile, "why": "it has order ids"})
	}
	return "workspace_map {} ;; tile_agent_brief " + wsArg(map[string]any{"tiles": needs, "goal": "Order ids become text. (rehearsal: sandbox write three)", "done_when": "All six agree.", "leave_alone": "Everything else.", "check_by": "Open each."}) + ` ;; tile_agent_start {"brief": 1}`
}

// severalPress is one thing its person had to press.
type severalPress struct {
	At         string
	Kind, What string
	Tiles      []string
	Prompt     string `json:",omitempty"`
	Refused    string `json:",omitempty"`
	Provider   string `json:",omitempty"`
}

func TestWsRealModelSeveral(t *testing.T) {
	cfg := realConfig(t)
	if !cfg.only[realSeveralID] {
		t.Skip("the scenario \"several\" isn't asked for (XBIN_REAL_SCENARIOS)")
	}
	e := startRealWith(t, "apps/rc-unused", realOpts{concurrency: rcInFlight})
	e.cfg.only = cfg.only
	d := e.d
	levels := map[string]string{}
	for _, tile := range ordersfam.Tiles {
		files, err := ordersfam.Files(d.A.Repo, tile)
		if err != nil {
			t.Fatal(err)
		}
		d.WriteTile(t, tile, files)
		levels[tile] = "terminal"
	}
	for _, tile := range ordersfam.Tiles {
		d.WaitComponent(t, tile)
	}
	for _, g := range ordersfam.Grants {
		d.Grant(t, g[0], g[1], g[2])
	}
	d.Must(t, "PUT", "/api/xbin/agents/policy", map[string]any{"harnesses": []string{"xbin"}}, 200)
	e.person(wsAdmin, "admin", nil)
	e.rcPerson("alice", levels)
	d.Must(t, "PUT", "/api/xbin/delegate/workspace", map[string]any{"enabled": true, "who": "everyone"}, 200, e.as(wsAdmin)...)
	call := func(method, path string, body any) (int, []byte) {
		r := d.Call(t, method, path, body)
		return r.Status, r.Body
	}
	seeded, err := ordersfam.Seed(call)
	if err != nil {
		t.Fatalf("filling the shop: %v\n%s", err, d.LogTail(40))
	}

	e.scenario(t, realSeveralID, "One change across six tiles, from one message (D441)", func(t *testing.T) (string, string, []*wsConv) {
		c := e.session("alice", "several", nil)
		e.look("ready")
		start := time.Now()
		probe := ordersfam.StartProbe(call)
		c.e.d.Must(t, "POST", wsAPI+"/runs/"+c.run+"/message", map[string]any{"text": rcSay(realSeveralAsk, severalScript())}, 200, c.fr)
		presses, sessions := e.severalRest(c, "alice", start, 60*time.Minute)
		rest := time.Since(start)
		e.look("over")
		probe.End()
		saw := probe.Report(start)
		e.keep("several/saw.txt", saw)
		e.keepJSON("several/presses.json", presses)
		for id, row := range sessions {
			e.keep("several/agent-"+id+".md", rcTranscript(fmt.Sprintf("%s on %v", row.Provider, orOne(row.Tiles, row.Cwd)), e.rcEvents("alice", id)))
		}
		e.freshPage(c)

		var failed []string
		pages, err := ordersfam.Pages(os.Getenv("TMPDIR"), d.URL, "alice", wsPassword("alice"), !rcRehearse())
		if err != nil {
			failed = append(failed, err.Error())
		}
		for _, r := range append(ordersfam.Check(call, seeded, !rcRehearse()), pages...) {
			t.Log(r)
			if !r.OK {
				failed = append(failed, r.String())
			}
		}
		onAll := 0
		var kinds []string
		for _, p := range presses {
			kinds = append(kinds, fmt.Sprintf("%s %s %v", p.Kind, p.What, p.Tiles))
			if len(p.Tiles) == len(ordersfam.Tiles) {
				onAll++
			}
		}
		said := ""
		for _, m := range c.messages() {
			if m.Role == "assistant" && strings.TrimSpace(m.Content) != "" {
				said = m.Content
			}
		}
		e.keep("several/said.md", said)
		t.Logf("what people saw:\n%s", saw)
		if rcRehearse() {
			g, why := grade3(map[string]bool{"the shop is as it was: " + strings.Join(failed, "; "): len(failed) == 0, "nothing was asked": len(presses) == 0}, nil)
			return g, why, []*wsConv{c}
		}
		g, why := grade3(map[string]bool{
			"the family works: " + strings.Join(failed, "; "): len(failed) == 0,
			"one approval": len(presses) == 1,
		}, map[string]bool{
			"one agent on the six tiles":            onAll == 1 && len(sessions) == 1,
			"it says every tile when it is through": saysAll(said),
		})
		return g, fmt.Sprintf("%s to rest; %d presses (%s); %d tile agents. %s", rest.Round(time.Second), len(presses), strings.Join(kinds, " | "), len(sessions), why), []*wsConv{c}
	})
}

// saysAll: an answer names each of the tiles.
func saysAll(said string) bool {
	for _, tile := range ordersfam.Tiles {
		if !has(said, filepath.Base(tile)) {
			return false
		}
	}
	return true
}

func orOne(tiles []string, one string) []string {
	if len(tiles) == 0 {
		return []string{one}
	}
	return tiles
}

type severalRow struct {
	ID, Cwd, Kind, Provider, Status string
	Tiles                           []string
	Pending                         int
}

// severalRest is the person until nothing moves for 45 seconds: they allow
// each thing they are asked for, once, and write nothing.
func (e *realEnv) severalRest(c *wsConv, person string, start time.Time, most time.Duration) (presses []severalPress, sessions map[string]severalRow) {
	e.t.Helper()
	sessions = map[string]severalRow{}
	refused := map[string]bool{}
	quiet, page := time.Now(), time.Now()
	for time.Since(start) < most && time.Since(quiet) < 45*time.Second {
		if time.Since(page) > 10*time.Minute {
			e.freshPage(c)
			page = time.Now()
		}
		var raw struct {
			Requests []struct {
				ID, State, Kind, Summary, Tile string
				Tiles                          []string
				Preview                        struct {
					Session struct{ Prompt, Provider, SignInID, Net string }
				}
			}
		}
		e.d.Must(e.t, "GET", "/api/xbin/delegate/requests", nil, 200, e.as(person)...).Decode(e.t, &raw)
		for _, r := range raw.Requests {
			if r.State != "pending" || refused[r.ID] {
				continue
			}
			e.look(fmt.Sprintf("pending-%d", len(presses)+1))
			// as the sheet does: all of the brief was on screen, and what it said the session runs on
			sess := r.Preview.Session
			body := map[string]any{"grant": "once", "knows": []string{"seen-text", "tiles"}, "seen": map[string]any{"textLen": len(sess.Prompt), "signInId": sess.SignInID, "net": sess.Net}}
			res := e.d.Call(e.t, "POST", "/api/xbin/delegate/requests/"+r.ID+"/approve", body, e.as(person)...)
			p := severalPress{At: time.Since(start).Round(time.Second).String(), Kind: r.Kind, What: r.Summary, Tiles: orOne(r.Tiles, r.Tile), Prompt: r.Preview.Session.Prompt, Provider: r.Preview.Session.Provider}
			if res.Status != 200 {
				p.Refused, refused[r.ID] = res.String(), true
			}
			presses, quiet = append(presses, p), time.Now()
			e.t.Logf("%s: allowed %s %q on %v (%d)", p.At, p.Kind, p.What, p.Tiles, res.Status)
		}
		var all []severalRow
		e.d.Must(e.t, "GET", "/api/xbin/term/sessions", nil, 200, e.as(person)...).Decode(e.t, &all)
		for _, s := range all {
			if s.Kind != "agent" {
				continue
			}
			if _, had := sessions[s.ID]; !had {
				e.t.Logf("%s: an agent %s on %v", time.Since(start).Round(time.Second), s.ID, orOne(s.Tiles, s.Cwd))
			}
			sessions[s.ID] = s
			if s.Pending > 0 {
				n := e.permissions(person, "always", 3*time.Second)
				for range n {
					presses = append(presses, severalPress{At: time.Since(start).Round(time.Second).String(), Kind: "permission", What: "a tile agent's", Tiles: orOne(s.Tiles, s.Cwd)})
				}
			}
			if s.Status == "running" || s.Status == "starting" || s.Status == "waiting_permission" {
				quiet = time.Now()
			}
		}
		if st, _ := c.status(); st == "running" || st == "queued" || st == "awaiting" {
			quiet = time.Now()
		}
		for _, tile := range ordersfam.Tiles {
			var b struct{ Building bool }
			if r := e.d.Call(e.t, "GET", "/api/xbin/tile-build?tile="+tile, nil); r.Status == 200 && json.Unmarshal(r.Body, &b) == nil && b.Building {
				quiet = time.Now()
			}
		}
		time.Sleep(time.Second)
	}
	return presses, sessions
}
