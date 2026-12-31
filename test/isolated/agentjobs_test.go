//go:build linux && integration

package isolated

// agentjobs_test.go — scheduled tile-agent jobs end to end (D346): an
// `xbind --isolate` built from this tree with auth on, the scripted ACP
// agent (hack/fakeacp) behind xbin Agent (XBIN_AGENT_PROGRAM), the LLM
// connector on hack/fakeopenai (what xbin Agent's availability asks for),
// a push relay of the test's own (the xbin app's device registered as the
// person) and the shortest gap between runs lowered to 5 s
// (XBIN_AGENT_JOBS_MIN_EVERY). Nobody is connected while the runs run.

import (
	"crypto/ecdh"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/push"
	"github.com/xbin-dev/xbin/test/prebuilt"
	"github.com/xbin-dev/xbin/test/xbindtest"
)

// relaySink is a push relay that keeps what it is sent (relay/README.md:
// GET /v1/workspace for the key check, POST /v1/push).
type relaySink struct {
	srv *httptest.Server
	mu  sync.Mutex
	got []push.Envelope
}

func newRelaySink(t *testing.T) *relaySink {
	r := &relaySink{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/workspace", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"workspaceId": "k1"})
	})
	mux.HandleFunc("POST /v1/push", func(w http.ResponseWriter, req *http.Request) {
		var body struct{ Envelope push.Envelope }
		if json.NewDecoder(req.Body).Decode(&body) != nil {
			w.WriteHeader(400)
			return
		}
		r.mu.Lock()
		r.got = append(r.got, body.Envelope)
		r.mu.Unlock()
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	r.srv = httptest.NewServer(mux)
	t.Cleanup(r.srv.Close)
	return r
}

// payloads opens every push sent so far with the device's key.
func (r *relaySink) payloads(t *testing.T, key *ecdh.PrivateKey) []push.Payload {
	r.mu.Lock()
	envs := append([]push.Envelope(nil), r.got...)
	r.mu.Unlock()
	var out []push.Payload
	for _, e := range envs {
		b, err := push.Open(key, e)
		if err != nil {
			t.Fatalf("a push the device can't open: %v", err)
		}
		var p push.Payload
		_ = json.Unmarshal(b, &p)
		out = append(out, p)
	}
	return out
}

type e2eRun struct {
	ID, Trigger, Outcome, Reason, Summary, Session string
	NeedsYou                                       bool
}

type e2eJob struct {
	ID, Tile, Name, State, Every, Next, By, OffWhy, Notify string
	Running                                                *e2eRun
	Runs                                                   []e2eRun
}

// e2eRow is a row of the person's notification inbox (D347).
type e2eRow struct {
	ID, Sender, Tile, Ref, Kind, Title, Body, Link, Level, State string
}

func TestAgentJobsEndToEnd(t *testing.T) {
	a := xbindtest.Require(t)
	dir := t.TempDir()
	agentBin := filepath.Join(dir, "fakeacp")
	if err := prebuilt.Build(a.Repo, agentBin, "./hack/fakeacp", true); err != nil {
		t.Fatalf("building hack/fakeacp: %v", err)
	}
	relay := newRelaySink(t)
	d := xbindtest.Start(t, a, xbindtest.Options{Auth: true, Env: []string{
		"XBIN_AGENT_PROGRAM=" + agentBin, "XBIN_AGENT_JOBS_MIN_EVERY=5s",
		"XBIN_PUSH_RELAY=" + relay.srv.URL, "XBIN_PUSH_RELAY_KEY=k1",
	}})
	fake := xbindtest.FakeOpenAI(t, a)
	d.Must(t, "PUT", "/api/xbin/llm/upstreams/fake", map[string]any{"baseURL": fake + "/v1", "key": "sk-fake-AGENTJOBS-0000"}, 200)
	d.Must(t, "PUT", "/api/xbin/llm/config", map[string]any{"defaults": map[string]any{"model": "fake/fake-chat"}}, 200)
	const tile, pw = "apps/jobs", "pw-alice-j0bs"
	d.WriteTile(t, tile, map[string]string{"xbin.json": `{"title": "Jobs"}`, "index.html": `<!doctype html><title>jobs</title>`})
	d.AddUser(t, "alice", pw, "user", map[string]string{tile: "terminal"}, map[string]any{"termNet": true, "termApi": true})
	alice := xbindtest.Header{K: "Authorization", V: "Bearer " + d.Login(t, "alice", pw)}

	// the xbin app on alice's phone
	devKey, _ := ecdh.X25519().GenerateKey(nil)
	d.Must(t, "POST", "/api/xbin/devices/push", map[string]any{"deviceId": "phone", "handle": "handle-alice-phone",
		"publicKey": base64.RawURLEncoding.EncodeToString(devKey.PublicKey().Bytes())}, 200, alice)

	job := func(id string) e2eJob {
		t.Helper()
		var j e2eJob
		d.Must(t, "GET", "/api/xbin/agent/jobs/"+id, nil, 200, alice).Decode(t, &j)
		return j
	}
	create := func(body map[string]any) e2eJob {
		t.Helper()
		body["tile"] = tile
		var j e2eJob
		d.Must(t, "POST", "/api/xbin/agent/jobs", body, 200, alice).Decode(t, &j)
		return j
	}
	// ended waits for job id to have n runs at least, none running, and is the newest
	ended := func(id string, n int, timeout time.Duration) e2eRun {
		t.Helper()
		var j e2eJob
		xbindtest.Eventually(t, timeout, "job "+id+"'s run to end", func() (bool, string) {
			j = job(id)
			return j.Running == nil && len(j.Runs) >= n, fmt.Sprintf("%+v", j)
		})
		return j.Runs[0]
	}
	eventsOf := func(id string) []xbindtest.SessionEvent {
		t.Helper()
		var o struct{ Events []xbindtest.SessionEvent }
		d.Must(t, "GET", "/api/xbin/term/sessions/"+id+"/events?since=0", nil, 200, alice).Decode(t, &o)
		return o.Events
	}
	type hist struct{ ID, Provider, Job string }
	history := func() []hist {
		var h []hist
		d.Must(t, "GET", "/api/xbin/agent/history?cwd="+tile, nil, 200, alice).Decode(t, &h)
		return h
	}

	// ---- a job a person switched on runs at its time, nobody connected ----
	j := create(map[string]any{"name": "Hello", "cadence": "@every 5s", "prompt": "hello from the schedule", "notify": "always"})
	if j.State != "on" || j.Every != "every 5 seconds" || j.Next == "" || j.Notify != "always" {
		t.Fatalf("created: %+v", j)
	}
	xbindtest.Eventually(t, 2*time.Minute, "a run at its time", func() (bool, string) {
		j = job(j.ID)
		return len(j.Runs) > 0, fmt.Sprintf("%+v", j)
	})
	d.Must(t, "POST", "/api/xbin/agent/jobs/"+j.ID+"/off", nil, 200, alice)
	run := ended(j.ID, 1, 2*time.Minute) // once it is off: where a run takes longer than 5 s there is always one before
	if run.Outcome != "finished" || run.Trigger != "schedule" || !strings.Contains(run.Summary, "echo: hello from the schedule") || run.Session == "" {
		t.Fatalf("the run: %+v", run)
	}
	xbindtest.Eventually(t, 30*time.Second, "the run's transcript in history", func() (bool, string) {
		for _, h := range history() {
			if h.ID == run.Session {
				return h.Job == j.ID && h.Provider == "xbin", fmt.Sprintf("%+v", h)
			}
		}
		return false, "not there"
	})
	var past struct{ Events []xbindtest.SessionEvent }
	d.Must(t, "GET", "/api/xbin/agent/history/"+run.Session+"/events", nil, 200, alice).Decode(t, &past)
	sawFrom := false
	for _, e := range past.Events {
		if e.Type == "message.delta" && strings.Contains(string(e.Data), `"from":"schedule"`) {
			sawFrom = true
		}
	}
	if !sawFrom {
		t.Fatal("the run's prompt isn't said as the schedule's")
	}
	xbindtest.Eventually(t, 30*time.Second, "the run's push", func() (bool, string) {
		for _, p := range relay.payloads(t, devKey) {
			if p.Kind == "agent.turn" && p.Title == "Scheduled job finished — jobs" && p.Link == "agent/"+run.Session && strings.HasPrefix(p.Body, "Hello: echo:") {
				return true, ""
			}
		}
		return false, fmt.Sprintf("%+v", relay.payloads(t, devKey))
	})
	for _, p := range relay.payloads(t, devKey) {
		if strings.HasPrefix(p.Title, "Agent finished") {
			t.Fatalf("the run's session pushed its own turn end too: %+v", p)
		}
	}

	// ---- a run that fails (Run now) ----
	f := create(map[string]any{"name": "Fails", "cadence": "@daily", "prompt": "rpcerr"})
	if f.Notify != "failures" {
		t.Fatalf("a new job's notify: %+v", f)
	}
	d.Must(t, "POST", "/api/xbin/agent/jobs/"+f.ID+"/run", nil, 200, alice)
	if r := ended(f.ID, 1, 2*time.Minute); r.Outcome != "failed" || !strings.Contains(r.Reason, "request budget") || r.Trigger != "now" {
		t.Fatalf("a failing run: %+v", r)
	}
	// D347: on "failures" (a new job's default) a failed run writes its row in alice's inbox, under the job
	inboxRows := func(query string) []e2eRow {
		t.Helper()
		var o struct{ Items []e2eRow }
		d.Must(t, "GET", "/api/xbin/notifications?view=all&"+query, nil, 200, alice).Decode(t, &o)
		return o.Items
	}
	xbindtest.Eventually(t, 30*time.Second, "the failed run's row", func() (bool, string) {
		rows := inboxRows("group=agent-jobs/" + f.ID)
		return len(rows) == 1 && rows[0].Title == "Scheduled job failed — jobs" && rows[0].Sender == "xbin", fmt.Sprintf("%+v", rows)
	})

	// ---- D347: a run that finishes quietly tells nobody; one whose agent calls notify_user writes its row ----
	quiet := create(map[string]any{"name": "Quiet", "cadence": "@daily", "prompt": "nothing to report here"})
	d.Must(t, "POST", "/api/xbin/agent/jobs/"+quiet.ID+"/run", nil, 200, alice)
	if r := ended(quiet.ID, 1, 2*time.Minute); r.Outcome != "finished" || !strings.Contains(r.Summary, "echo: nothing to report here") {
		t.Fatalf("a quiet run: %+v", r)
	}
	tells := create(map[string]any{"name": "Tells", "cadence": "@daily",
		"prompt": `mcp notify_user {"title":"ACME is below 100","body":"It trades at 99.","level":"important","key":"acme"}`})
	d.Must(t, "POST", "/api/xbin/agent/jobs/"+tells.ID+"/run", nil, 200, alice)
	told := ended(tells.ID, 1, 2*time.Minute)
	if told.Outcome != "finished" || !strings.Contains(told.Summary, "Listed in alice's notifications as important.") {
		t.Fatalf("a run that told its person: %+v", told)
	}
	var mine []e2eRow
	xbindtest.Eventually(t, 30*time.Second, "the agent's own row", func() (bool, string) {
		mine = inboxRows("group=agent/" + told.Session)
		return len(mine) == 1, fmt.Sprintf("%+v", mine)
	})
	if r := mine[0]; r.Sender != "tile" || r.Tile != tile || r.Kind != "tile.notify" || r.Level != "important" || r.Link != "agent/"+told.Session ||
		r.Title != "ACME is below 100" || r.Ref != "job:"+tells.ID+":acme" {
		t.Fatalf("the agent's row: %+v", r)
	}
	if rows := append(inboxRows("group=agent-jobs/"+quiet.ID), inboxRows("group=agent-jobs/"+tells.ID)...); len(rows) != 0 {
		t.Fatalf("a run that finished wrote the job's own row: %+v", rows)
	}
	for _, p := range relay.payloads(t, devKey) {
		if strings.HasPrefix(p.Body, "Quiet:") || strings.HasPrefix(p.Body, "Tells:") {
			t.Fatalf("a finished run on failures pushed its end: %+v", p)
		}
	}

	// ---- a run that asks, and is answered ----
	ask := create(map[string]any{"name": "Asks", "cadence": "@daily", "prompt": "perm", "limitMinutes": 1})
	d.Must(t, "POST", "/api/xbin/agent/jobs/"+ask.ID+"/run", nil, 200, alice)
	var sid string
	xbindtest.Eventually(t, 2*time.Minute, "the run to wait for alice", func() (bool, string) {
		j := job(ask.ID)
		if j.Running != nil && j.Running.Outcome == "needs-you" {
			sid = j.Running.Session
			return true, ""
		}
		return false, fmt.Sprintf("%+v", j.Running)
	})
	pid := ""
	for _, e := range eventsOf(sid) {
		if e.Type == "permission.request" {
			var p struct{ Pid string }
			_ = json.Unmarshal(e.Data, &p)
			pid = p.Pid
		}
	}
	d.Must(t, "POST", "/api/xbin/term/sessions/"+sid+"/permissions/"+pid, map[string]any{"optionId": "once"}, 200, alice)
	if r := ended(ask.ID, 1, time.Minute); r.Outcome != "finished" || !r.NeedsYou {
		t.Fatalf("an answered run: %+v", r)
	}
	// ---- …and one that hits its time limit waiting ----
	d.Must(t, "POST", "/api/xbin/agent/jobs/"+ask.ID+"/run", nil, 200, alice)
	if r := ended(ask.ID, 2, 3*time.Minute); r.Outcome != "stopped" || r.Reason != "it reached its time limit of 1 minute while it waited for you" {
		t.Fatalf("a run past its limit: %+v", r)
	}
	// each is a push of its own, and what is left standing is one: it waits for
	// nobody any more, so the job's notice that it stopped is there alone (D438)
	xbindtest.Eventually(t, 30*time.Second, "the needs-you and the stop pushed, and the stop alone standing", func() (bool, string) {
		var needs, stop *push.Payload
		for _, p := range relay.payloads(t, devKey) {
			p := p
			if p.Title == "Scheduled job needs you — jobs" {
				needs = &p
			}
			if p.Title == "Scheduled job stopped — jobs" {
				stop = &p
			}
		}
		var stand []e2eRow
		for _, r := range inboxRows("group=agent-jobs/" + ask.ID) {
			if r.State == "unread" && r.Level != "quiet" {
				stand = append(stand, r)
			}
		}
		return needs != nil && needs.Level == "important" && stop != nil && stop.Level == "normal" && needs.CollapseID != stop.CollapseID &&
			len(stand) == 1 && stand[0].ID == stop.ID, fmt.Sprintf("needs %+v, stop %+v, standing %+v", needs, stop, stand)
	})

	// ---- a proposal through the door, refused to a terminal's token, enabled by the person ----
	var ses struct{ ID, Provider, Mode string }
	d.Must(t, "POST", "/api/xbin/term/sessions", map[string]any{"cwd": tile, "kind": "agent", "provider": "xbin"}, 200, alice).Decode(t, &ses)
	say := func(text string) string {
		t.Helper()
		var seen uint64 // (only this turn's: the session's earlier turns said their own)
		for _, e := range eventsOf(ses.ID) {
			seen = e.Seq
		}
		d.Must(t, "POST", "/api/xbin/term/sessions/"+ses.ID+"/prompt", map[string]any{"text": text}, 200, alice)
		var said strings.Builder
		xbindtest.Eventually(t, 2*time.Minute, "the turn's end", func() (bool, string) {
			for _, e := range eventsOf(ses.ID) {
				if e.Seq <= seen {
					continue
				}
				seen = e.Seq
				var m struct{ Role, Text string }
				if e.Type == "message.delta" && json.Unmarshal(e.Data, &m) == nil && m.Role == "agent" {
					said.WriteString(m.Text)
				}
				if e.Type == "turn.end" {
					return true, ""
				}
			}
			return false, said.String()
		})
		return said.String()
	}
	said := say(`mcp schedule_propose {"name":"Proposed nightly","cadence":"0 3 * * *","prompt":"check the deps","deployment":"dev"}`)
	if !strings.Contains(said, "tools=") || !strings.Contains(said, "schedule_propose") || !strings.Contains(said, "runs NOTHING yet") {
		t.Fatalf("the proposal: %s", said)
	}
	var list struct{ Jobs []e2eJob }
	d.Must(t, "GET", "/api/xbin/agent/jobs?tile="+tile, nil, 200, alice).Decode(t, &list)
	var prop e2eJob
	for _, x := range list.Jobs {
		if x.Name == "Proposed nightly" {
			prop = x
		}
	}
	if prop.State != "proposed" || prop.By != "agent" {
		t.Fatalf("the proposal: %+v", prop)
	}
	token := strings.TrimSpace(strings.TrimPrefix(say("printenv XBIN_TOKEN"), "printenv: "))
	if token == "" {
		t.Fatal("no terminal token in the session")
	}
	agentTok := xbindtest.Header{K: "Authorization", V: "Bearer " + token}
	for _, path := range []string{"/on", "/run", "/off"} {
		d.Must(t, "POST", "/api/xbin/agent/jobs/"+prop.ID+path, nil, 403, agentTok)
	}
	d.Must(t, "PATCH", "/api/xbin/agent/jobs/"+prop.ID, map[string]any{"prompt": "something else"}, 403, agentTok)
	var viaTok e2eJob
	d.Must(t, "POST", "/api/xbin/agent/jobs", map[string]any{"name": "From a token", "cadence": "@daily", "prompt": "p", "state": "on"}, 403, agentTok)
	d.Must(t, "POST", "/api/xbin/agent/jobs", map[string]any{"name": "From a token", "cadence": "@daily", "prompt": "p"}, 200, agentTok).Decode(t, &viaTok)
	if viaTok.State != "proposed" || viaTok.By != "terminal" {
		t.Fatalf("a token's job: %+v", viaTok)
	}
	d.Must(t, "DELETE", "/api/xbin/agent/jobs/"+viaTok.ID, nil, 200, agentTok)
	if job(prop.ID).State != "proposed" {
		t.Fatal("a refused enable changed the job")
	}
	d.Must(t, "DELETE", "/api/xbin/term/sessions/"+ses.ID, nil, 204, alice)
	var on e2eJob
	d.Must(t, "POST", "/api/xbin/agent/jobs/"+prop.ID+"/on", map[string]any{"timezone": "Europe/Warsaw"}, 200, alice).Decode(t, &on)
	if on.State != "on" || on.Next == "" {
		t.Fatalf("enabled: %+v", on)
	}
	d.Must(t, "POST", "/api/xbin/agent/jobs/"+prop.ID+"/off", nil, 200, alice)

	// ---- xbind restarted between runs: what fell due while it was down runs once ----
	r := create(map[string]any{"name": "Across restarts", "cadence": "@every 5s", "prompt": "tick"})
	ended(r.ID, 1, 2*time.Minute)
	d.Must(t, "POST", "/api/xbin/agent/jobs/"+r.ID+"/off", nil, 200, alice) // (a run may still start; it ends by itself)
	ended(r.ID, 1, time.Minute)
	d.Must(t, "POST", "/api/xbin/agent/jobs/"+r.ID+"/on", nil, 200, alice)
	before := len(job(r.ID).Runs)
	d.Stop(t)
	time.Sleep(16 * time.Second) // three due times pass while it is down
	d.Boot(t)
	alice = xbindtest.Header{K: "Authorization", V: "Bearer " + d.Login(t, "alice", pw)}
	ended(r.ID, before+1, 2*time.Minute)
	d.Must(t, "POST", "/api/xbin/agent/jobs/"+r.ID+"/off", nil, 200, alice)
	after := ended(r.ID, before+1, time.Minute)
	jr := job(r.ID)
	missed := 0
	for _, x := range jr.Runs[:len(jr.Runs)-before] {
		if x.Trigger == "missed" {
			missed++
		}
	}
	if missed != 1 {
		t.Fatalf("%d missed runs after the restart (want 1): %+v (latest %+v)", missed, jr.Runs, after)
	}

	// ---- xbind restarted during a run: the run ends as such, never runs again ----
	s := create(map[string]any{"name": "Stalls", "cadence": "@daily", "prompt": "stall"})
	d.Must(t, "POST", "/api/xbin/agent/jobs/"+s.ID+"/run", nil, 200, alice)
	var stalled string
	xbindtest.Eventually(t, 2*time.Minute, "the stalling run", func() (bool, string) {
		j := job(s.ID)
		if j.Running != nil && j.Running.Session != "" {
			stalled = j.Running.Session
			return true, ""
		}
		return false, fmt.Sprintf("%+v", j.Running)
	})
	d.Restart(t)
	alice = xbindtest.Header{K: "Authorization", V: "Bearer " + d.Login(t, "alice", pw)}
	sj := job(s.ID)
	if sj.Running != nil || len(sj.Runs) != 1 || sj.Runs[0].Outcome != "failed" || !strings.Contains(sj.Runs[0].Reason, "xbind stopped while it ran") {
		t.Fatalf("after a restart during the run: %+v", sj)
	}
	xbindtest.Eventually(t, 30*time.Second, "the stopped run's transcript", func() (bool, string) {
		for _, h := range history() {
			if h.ID == stalled {
				return true, ""
			}
		}
		return false, "not in history"
	})

	// ---- the workspace setting off: nothing runs, nothing is switched on ----
	d.Must(t, "PUT", "/api/xbin/workspace-settings", map[string]any{"agentJobs": false}, 200)
	d.Must(t, "POST", "/api/xbin/agent/jobs/"+r.ID+"/on", nil, 409, alice)
	d.Must(t, "POST", "/api/xbin/agent/jobs", map[string]any{"tile": tile, "name": "x", "cadence": "@daily", "prompt": "p"}, 409, alice)
	d.Must(t, "POST", "/api/xbin/agent/jobs/"+s.ID+"/run", nil, 409, alice)
	d.Must(t, "PUT", "/api/xbin/workspace-settings", map[string]any{"agentJobs": true}, 200)
	d.Must(t, "POST", "/api/xbin/agent/jobs/"+r.ID+"/on", nil, 200, alice)
	d.Must(t, "POST", "/api/xbin/agent/jobs/"+r.ID+"/off", nil, 200, alice)
}
