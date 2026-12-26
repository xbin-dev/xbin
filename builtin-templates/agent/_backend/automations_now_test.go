package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

// autoList is GET /automations as c, by "kind:id", and the zone.
func autoList(t *testing.T, mux *http.ServeMux, c caller) (map[string]AutomationItem, string) {
	t.Helper()
	w := callAs(t, mux, c, "GET", "/automations", nil)
	var body struct {
		Items []AutomationItem `json:"items"`
		Zone  string           `json:"zone"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &body) != nil {
		t.Fatalf("GET /automations: %d %s", w.Code, w.Body)
	}
	out := map[string]AutomationItem{}
	for _, it := range body.Items {
		out[originKey(it.Kind, it.ID)] = it
	}
	return out, body.Zone
}

// An automation says what a run of it is at and how its last answer begins —
// to who may see that run, and to nobody else.
func TestAutomationNow(t *testing.T) {
	ag, mux := accessFixture(t)
	mk := func(s Schedule) int64 {
		t.Helper()
		id, err := ag.db.createSchedule(&s)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	run := func(origin string, id int64, owner, vis, status, said string) int64 {
		t.Helper()
		r := runAs(t, ag, runStamp{Owner: owner, Visibility: vis, TeamRole: roleViewer, Origin: origin, OriginID: id}, false)
		if said != "" {
			if _, err := ag.db.addMessage(&Message{RunID: r, Role: "assistant", Content: said}); err != nil {
				t.Fatal(err)
			}
		}
		if err := ag.db.setStatus(r, status, 0, "", ""); err != nil {
			t.Fatal(err)
		}
		_, _ = ag.db.q.Exec(`UPDATE schedules SET last_run_id=? WHERE id=?`, r, id)
		return r
	}
	team := mk(Schedule{Name: "digest", Cron: "0 9 * * *", Goal: "sum up", Owner: "alice", Visibility: visTeam})
	run("schedule", team, "alice", visTeam, statusIdle, "**Three** invoices\nare overdue.")
	last := run("schedule", team, "alice", visTeam, statusRunning, "## Two orders came in")
	own := mk(Schedule{Name: "mine", Cron: "0 9 * * *", Goal: "x", Owner: "alice", Visibility: visPrivate})
	run("schedule", own, "alice", visPrivate, statusWaiting, "Which one?")
	kids := mk(Schedule{Name: "kids", Cron: "0 9 * * *", Goal: "x", Owner: "alice", Visibility: visTeam})
	parent := run("schedule", kids, "alice", visTeam, statusAwait, "")
	kid, err := ag.db.createRun("kid", "{}", parent)
	if err != nil {
		t.Fatal(err)
	}
	if err := ag.db.setStatus(kid, statusWaiting, 0, "", ""); err != nil {
		t.Fatal(err)
	}
	// a team schedule that reports into a conversation of alice's alone
	chat := runAs(t, ag, runStamp{Owner: "alice", Visibility: visPrivate, TeamRole: roleViewer, Origin: "chat"}, false)
	if _, err := ag.db.addMessage(&Message{RunID: chat, Role: "assistant", Content: "her salary is 5"}); err != nil {
		t.Fatal(err)
	}
	into := mk(Schedule{Name: "into", Cron: "0 9 * * *", Goal: "x", Owner: "alice", Visibility: visTeam, Mode: modeConversation, TargetRun: chat})
	_, _ = ag.db.q.Exec(`UPDATE schedules SET last_run_id=? WHERE id=?`, chat, into)
	quiet := mk(Schedule{Name: "quiet", Cron: "0 9 * * *", Goal: "x", Owner: "alice", Visibility: visTeam})

	alice, zone := autoList(t, mux, asAlice)
	if zone != "" || alice[originKey("schedule", team)].Next != 0 {
		t.Errorf("no scheduler to ask: zone %q, next %d", zone, alice[originKey("schedule", team)].Next)
	}
	at := func(m map[string]AutomationItem, id int64) string {
		it := m[originKey("schedule", id)]
		said := ""
		if it.Last != nil {
			said = it.Last.Text
		}
		return it.State + "|" + said
	}
	for _, c := range []struct {
		who  string
		m    map[string]AutomationItem
		id   int64
		want string
	}{
		{"alice", alice, team, "running|Two orders came in"},
		{"alice", alice, own, "waiting|Which one?"},
		{"alice", alice, kids, "waiting|"},
		{"alice", alice, into, "|her salary is 5"},
		{"alice", alice, quiet, "|"},
	} {
		if got := at(c.m, c.id); got != c.want {
			t.Errorf("%s sees %q of %d, want %q", c.who, got, c.id, c.want)
		}
	}
	if l := alice[originKey("schedule", team)].Last; l == nil || l.Run != last || l.Ms == 0 {
		t.Errorf("the last run's: %+v, want run %d", l, last)
	}
	bob, _ := autoList(t, mux, asBob)
	if got := at(bob, team); got != "running|Two orders came in" {
		t.Errorf("bob, of a team schedule: %q", got)
	}
	if got := at(bob, into); got != "|" {
		t.Errorf("bob reads what a team schedule said in alice's own conversation: %q", got)
	}
	mgr, _ := autoList(t, mux, asMgr)
	if it := mgr[originKey("schedule", own)]; it.Access != "oversee" || it.Last != nil || it.State != "" {
		t.Errorf("a manager's oversight of a private one says what it does: %+v", it)
	}
	one := callAs(t, mux, asAlice, "GET", fmt.Sprintf("/automations/schedule/%d", team), nil)
	var it AutomationItem
	if json.Unmarshal(one.Body.Bytes(), &it) != nil || it.State != autoRunning || it.Last == nil {
		t.Errorf("one of them says the same: %s", one.Body)
	}
}

// When one runs next is the scheduler's word: asked once for a page that is
// open, again when a schedule changed; a paused one has none.
func TestAutomationNext(t *testing.T) {
	next := time.Now().Add(3 * time.Hour).UTC().Truncate(time.Second)
	var lists atomic.Int32
	fakeGateway(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" && r.URL.Path == "/api/xbin/cron/jobs" {
			lists.Add(1)
			fmt.Fprintf(w, `{"zone":"Europe/Warsaw","jobs":[{"name":"sched-1","next":%q},{"name":"sched-2","next":%q},{"name":"sched-3","next":%q,"dormant":true},{"name":"wake"}]}`,
				next.Format(time.RFC3339), next.Format(time.RFC3339), next.Format(time.RFC3339))
			return
		}
		w.WriteHeader(200)
	}))
	t.Setenv("XBIN_COMPONENT", "apps/agent")
	db := newTestDB(t)
	ag := newTestAgentMade(t, db, nil, func(ag *Agent) { ag.noGateway = false })
	useGlobalAgent(t, ag)
	cronJobs.forget()
	t.Cleanup(cronJobs.forget)
	mux := http.NewServeMux()
	routes(mux)
	for i, watcher := range []bool{false, true, false} {
		if _, err := db.createSchedule(&Schedule{Name: fmt.Sprint("s", i+1), Cron: "0 9 * * *", Goal: "x", Owner: "alice", Watcher: watcher, Visibility: visPrivate}); err != nil {
			t.Fatal(err)
		}
	}
	m, zone := autoList(t, mux, asAlice)
	if zone != "Europe/Warsaw" || m["schedule:1"].Next != next.Unix() || m["watcher:2"].Next != next.Unix() || m["schedule:3"].Next != 0 {
		t.Fatalf("zone %q, next %d %d %d, want %d %d and none for a dormant job", zone, m["schedule:1"].Next, m["watcher:2"].Next, m["schedule:3"].Next, next.Unix(), next.Unix())
	}
	autoList(t, mux, asAlice)
	if n := lists.Load(); n != 1 {
		t.Errorf("asked %d times for two reads in a row", n)
	}
	if w := callAs(t, mux, asAlice, "PUT", "/schedules/1", map[string]any{"enabled": false}); w.Code != 200 {
		t.Fatalf("pause: %d %s", w.Code, w.Body)
	}
	if m, _ = autoList(t, mux, asAlice); m["schedule:1"].Next != 0 || lists.Load() != 2 {
		t.Errorf("paused: next %d, asked %d times", m["schedule:1"].Next, lists.Load())
	}
}
