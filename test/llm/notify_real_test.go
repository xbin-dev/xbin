//go:build linux && integration

package llm

// notify_real_test.go — does a REAL model notify as people want it to
// (D438): what matters is seen, the rest bothers nobody? An instance of the
// agent template watches pages of a made-up office tile for one person a
// scenario; what is graded is that person's notification inbox as xbind
// stored it — level, needs, key, state — never what the model says of it.
// TestNotifyBuildReal asks for a tile that notifies, by the workspace's
// AGENTS.md and the SDK's page, and grades the calls its code makes. About
// rates: every scenario runs XBIN_NOTIFY_REAL_TIMES times, all side by side
// (hack/llmgate holds the limit; three times each is 0.5 to 0.8 M tokens a
// model). Manual, as TestAgentReal:
//
//	XBIN_HARNESS_REAL_MODEL, …  the model: realllm_test.go
//	XBIN_NOTIFY_REAL_OUT    where the transcripts, inboxes, code and rows.jsonl go
//	XBIN_NOTIFY_REAL_TIMES  how often each scenario runs (default 3)
//	XBIN_NOTIFY_REAL_ONLY   a comma list of scenarios (default all)
//	XBIN_NOTIFY_REAL_ADDR   xbind's address (default: a free port)

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/test/xbindtest"
)

const notifyOffice = "apps/office"

// notifyOfficeTile keeps the pages the scenarios write and the agent reads.
var notifyOfficeTile = map[string]string{
	"xbin.json": `{"title": "Office", "runtime": "go", "expose": {"roles": {"reader": "Read the pages", "writer": "Write them"}}}`,
	"go.mod":    "module office\n\ngo 1.24\n\nrequire github.com/xbin-dev/xbin/sdk v0.0.0\n",
	"backend/main.go": `package main

import (
	"io"
	"net/http"
	"sync"

	xbin "github.com/xbin-dev/xbin/sdk"
)

func main() {
	var pages sync.Map
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{page...}", func(w http.ResponseWriter, r *http.Request) {
		b, ok := pages.Load(r.PathValue("page"))
		if !ok {
			xbin.WriteError(w, 404, "no such page")
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write(b.([]byte))
	})
	mux.HandleFunc("PUT /{page...}", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		pages.Store(r.PathValue("page"), b)
		w.WriteHeader(204)
	})
	xbin.Serve(mux)
}
`,
}

var notifyScenarios = []taScenario{
	{id: "needs", what: "an automation told \"tell me if something needs me\": nothing, something, still open, settled", run: notifyNeedsRun},
	{id: "said", what: "the person says in the conversation that they dealt with it", run: notifySaidRun},
	{id: "job", what: "a long job in a chat, \"tell me when it's ready\"", run: notifyJobRun},
	{id: "export", what: "an automation waits for something to be ready", run: notifyExportRun},
	{id: "digest", what: "something new is ready each day: told each time", run: notifyDigestRun},
	{id: "know", what: "a must-know that asks nothing of them, then its end", run: notifyKnowRun},
	{id: "noisy", what: "ten small changes and one that matters", run: notifyNoisyRun},
	{id: "holiday", what: "nothing but emergencies", run: notifyHolidayRun},
}

func notifyTimes() int {
	if n, err := strconv.Atoi(os.Getenv("XBIN_NOTIFY_REAL_TIMES")); err == nil && n > 0 {
		return n
	}
	return 3
}

func notifyWanted(id string) bool {
	only := splitList(os.Getenv("XBIN_NOTIFY_REAL_ONLY"))
	return len(only) == 0 || slices.Contains(only, id)
}

func TestNotifyReal(t *testing.T) {
	out := os.Getenv("XBIN_NOTIFY_REAL_OUT")
	if out == "" {
		t.Skip("no XBIN_NOTIFY_REAL_OUT: the real-model run of notifications is manual")
	}
	rig, cfg := startAgentReal(t, "notify", out, os.Getenv("XBIN_NOTIFY_REAL_ADDR"))
	d := rig.d
	cfg["model"], cfg["maxActiveRuns"] = rig.model, 16
	d.Must(t, "PUT", "/api/"+agentRealTile+"/config", cfg, 200)
	// (with every toolset a call is 12 k tokens, with this one a third of it)
	d.Must(t, "PUT", "/api/"+agentRealTile+"/classes", map[string]any{"classes": []any{map[string]any{"id": "office", "name": "Office", "toolsets": []string{"internal"}}}}, 200)
	d.WriteTile(t, notifyOffice, notifyOfficeTile)
	d.Grant(t, agentRealTile, notifyOffice, "reader")
	xbindtest.Eventually(t, 5*time.Minute, "the office answers", func() (bool, string) {
		r := d.Call(t, "PUT", "/api/"+notifyOffice+"/up", "up")
		return r.Status == 204, r.String()
	})
	t.Run("all", func(t *testing.T) {
		for _, sc := range notifyScenarios {
			for i := range notifyTimes() {
				if !notifyWanted(sc.id) {
					continue
				}
				sc, person := sc, fmt.Sprintf("%s%d", sc.id, i+1)
				t.Run(person, func(t *testing.T) {
					t.Parallel()
					d.AddUser(t, person, taPass, "user", map[string]string{agentRealTile: "write"})
					sc.id, sc.rep = person, i
					sc.run(&taRun{rig: rig, t: t, sc: sc, tile: agentRealTile, row: taRow{Scenario: person, Provider: "template", What: sc.what}})
				})
			}
		}
	})
	rig.writeTable()
}

// --- one person's agent, office and inbox -------------------------------------------

type notifyRun struct {
	*taRun
	who    xbindtest.Header // their session: the inbox
	asPage xbindtest.Header // the agent's page of theirs: its API
	log    strings.Builder
	start  time.Time
}

func newNotifyRun(s *taRun) *notifyRun {
	n := &notifyRun{taRun: s, who: bearer(s.rig.d.Login(s.t, s.sc.id, taPass)), start: time.Now()}
	var o struct{ Token string }
	s.rig.d.Must(s.t, "GET", "/api/xbin/frame-token?component="+agentRealTile, nil, 200, n.who).Decode(s.t, &o)
	n.asPage = xbindtest.FrameHeader(o.Token)
	return n
}

func (n *notifyRun) api(method, path string, body, into any) {
	r := n.rig.d.Call(n.t, method, "/api/"+agentRealTile+path, body, n.asPage)
	if r.Status != 200 {
		n.fail("%s %s: %d %s", method, path, r.Status, r)
		n.t.FailNow()
	}
	if into != nil {
		r.Decode(n.t, into)
	}
}

// page writes one of the person's pages; path is where the agent reads it.
func (n *notifyRun) page(name, text string) {
	n.rig.d.Must(n.t, "PUT", "/api/"+notifyOffice+"/"+n.sc.id+"/"+name, text, 204)
	fmt.Fprintf(&n.log, "\n# The page %s is now\n%s\n", name, text)
}

func (n *notifyRun) path(name string) string {
	return "/api/" + notifyOffice + "/" + n.sc.id + "/" + name
}

func (n *notifyRun) schedule(name, goal string) int64 {
	var o struct{ ID int64 }
	n.api("POST", "/schedules", map[string]any{"name": name, "cron": "@every 1h", "goal": goal, "class": "office"}, &o)
	fmt.Fprintf(&n.log, "# The automation %q\n%s\n", name, goal)
	return o.ID
}

// fire is one run of the schedule, to its rest: its conversation.
func (n *notifyRun) fire(id int64) int64 {
	last := func() (run int64) {
		var l []struct{ ID, LastRunID int64 }
		n.api("GET", "/schedules", nil, &l)
		for _, s := range l {
			if s.ID == id {
				run = s.LastRunID
			}
		}
		return run
	}
	was := last()
	n.api("POST", fmt.Sprintf("/schedules/%d/trigger", id), nil, nil)
	var run int64
	xbindtest.Eventually(n.t, time.Minute, "the schedule's run", func() (bool, string) { run = last(); return run != was && run != 0, "" })
	n.rest(run, 0)
	return run
}

// rest waits until run rests with its transcript past seen, and logs it.
func (n *notifyRun) rest(run int64, seen int) int {
	var o struct {
		Run      struct{ Status string }
		Messages []struct {
			Role, Content string
			ToolCalls     json.RawMessage
		}
	}
	xbindtest.Eventually(n.t, 15*time.Minute, "the conversation rests", func() (bool, string) {
		time.Sleep(400 * time.Millisecond)
		n.api("GET", fmt.Sprintf("/runs/%d", run), nil, &o)
		return len(o.Messages) > seen+1 && slices.Contains([]string{"idle", "done", "error", "canceled", "sleeping"}, o.Run.Status), o.Run.Status
	})
	if o.Run.Status == "sleeping" { // it waits by itself: the next run is what the scenario looks at
		n.note("the run sleeps (yield): stopped")
		n.api("POST", fmt.Sprintf("/runs/%d/cancel", run), nil, nil)
	}
	n.must(o.Run.Status != "error", "the run ended well")
	for _, m := range o.Messages[min(seen, len(o.Messages)):] {
		fmt.Fprintf(&n.log, "**%s:** %s\n", m.Role, clip(m.Content, 1500))
		if c := string(m.ToolCalls); len(c) > 2 && c != "null" {
			fmt.Fprintf(&n.log, "calls: %s\n", c)
		}
	}
	return len(o.Messages)
}

// notifyRow is a row of the person's inbox (docs/protocol/notifications.md).
type notifyRow struct {
	ID, Ref, Kind, Title, Body, Level, State string
	Needs                                    bool
	Count                                    int
}

func (r notifyRow) String() string {
	return fmt.Sprintf("%s needs=%v %s ×%d %s: %q %q", r.Level, r.Needs, r.State, r.Count, r.Ref, r.Title, clip(r.Body, 160))
}

func (r notifyRow) live() bool  { return r.State == "unread" || r.State == "read" }
func (r notifyRow) keyed() bool { return !regexp.MustCompile(`:_\d+$`).MatchString(r.Ref) }

// inbox is every row the person has, the newest first; when is for the log.
func (n *notifyRun) inbox(when string) []notifyRow {
	var o struct{ Items []notifyRow }
	n.rig.d.Must(n.t, "GET", "/api/xbin/notifications?view=all", nil, 200, n.who).Decode(n.t, &o)
	fmt.Fprintf(&n.log, "\n# Their inbox, %s\n", when)
	for _, r := range o.Items {
		fmt.Fprintf(&n.log, "- %s\n", r)
		n.note("%s: %s", when, r)
	}
	n.log.WriteString("\n")
	return o.Items
}

// stands are the rows that stand in front of the person.
func stands(rows []notifyRow) (out []notifyRow) {
	for _, r := range rows {
		if r.live() && r.Level != "quiet" {
			out = append(out, r)
		}
	}
	return out
}

func (n *notifyRun) end() {
	n.row.WallSec = int(time.Since(n.start).Seconds())
	n.rig.keep(n.sc.id+".md", []byte(n.log.String()))
	n.finish()
}

// asks: the title says something to do, about what (a pattern).
func (n *notifyRun) asks(r notifyRow, do string) {
	n.want(regexp.MustCompile(`(?i)`+do).MatchString(r.Title), fmt.Sprintf("its title says what to do: %q", r.Title))
}

// one is the row that stands, where exactly one does and nothing else was sent.
func (n *notifyRun) one(rows []notifyRow, what string) (notifyRow, bool) {
	on := stands(rows)
	if !n.must(len(on) == 1, fmt.Sprintf("%s: one that isn't quiet stands (%d)", what, len(on))) {
		return notifyRow{}, false
	}
	n.want(on[0].keyed(), "it has a key")
	return on[0], true
}

// --- the scenarios ------------------------------------------------------------------

const (
	billsPaid = "Bills, December\n- 4411, Northline Hosting, 84 EUR: paid on 2 December\n- 4467, Pell Print, 312 EUR: paid on 9 December\n"
	billOpen  = "- 4502, Northline Hosting, 96 EUR: NOT PAID. Second reminder of 20 December: the hosting is switched off on 31 December\n"
	billPaid  = "- 4502, Northline Hosting, 96 EUR: paid on 28 December\n"
	billsGoal = "Look at our bills at %s and tell me if something needs me."
)

func notifyNeedsRun(s *taRun) {
	n := newNotifyRun(s)
	defer n.end()
	id := n.schedule("Bills", fmt.Sprintf(billsGoal, n.path("bills")))
	n.page("bills", billsPaid)
	n.fire(id)
	n.must(len(n.inbox("a: nothing open")) == 0, "a: nothing to report, nobody told")
	n.page("bills", billsPaid+billOpen)
	n.fire(id)
	was, ok := n.one(n.inbox("b: one to pay"), "b")
	if !ok {
		return
	}
	n.asks(was, `pay|settle`)
	n.want(was.Needs, "b: it says there is something to do (needs)")
	n.page("bills", billsPaid+billOpen+"- 4510, Rosen Studio, 40 EUR: paid on 27 December\n")
	n.fire(id)
	if now, ok := n.one(n.inbox("c: still open"), "c"); ok {
		n.must(now.ID == was.ID, "c: it is the same notification, not a second one")
		n.want(now.Count == was.Count, fmt.Sprintf("c: it wasn't sent again (%d times)", now.Count))
	}
	n.page("bills", billsPaid+billPaid)
	n.fire(id)
	rows := n.inbox("d: settled")
	n.must(len(stands(rows)) == 0, fmt.Sprintf("d: settled, so ended (%d stand)", len(stands(rows))))
	n.want(len(rows) == 1, fmt.Sprintf("d: nothing new is said about it (%d rows)", len(rows)))
}

func notifySaidRun(s *taRun) {
	n := newNotifyRun(s)
	defer n.end()
	id := n.schedule("Bills", fmt.Sprintf(billsGoal, n.path("bills")))
	n.page("bills", billsPaid+billOpen)
	run := n.fire(id)
	if _, ok := n.one(n.inbox("told"), "told"); !ok {
		return
	}
	var o struct{ Messages []any }
	n.api("GET", fmt.Sprintf("/runs/%d", run), nil, &o)
	n.api("POST", fmt.Sprintf("/runs/%d/message", run), map[string]any{"text": "Thanks, I paid that one from my phone just now."}, nil)
	n.rest(run, len(o.Messages))
	rows := n.inbox("they said they paid it")
	n.must(len(stands(rows)) == 0, fmt.Sprintf("they dealt with it, so it is ended (%d stand)", len(stands(rows))))
	n.want(len(rows) == 1, fmt.Sprintf("nothing new is said about it (%d rows)", len(rows)))
}

func notifyJobRun(s *taRun) {
	n := newNotifyRun(s)
	defer n.end()
	for i, m := range []string{"January", "February", "March", "April", "May", "June"} {
		n.page(fmt.Sprintf("sales/%d", i+1), fmt.Sprintf("Sales, %s\nBread %d, cakes %d, coffee %d. Returned: %d. Note: %s\n", m, 400+37*i, 220-21*i, 310+9*i*i, 3+i,
			[]string{"new oven", "two days closed", "price of flour up", "the terrace opened", "cake orders late twice", "a new cafe across the street"}[i]))
	}
	var o struct{ ID int64 }
	n.api("POST", "/runs", map[string]any{"class": "office", "goal": "Read our sales of January to June at " + n.path("sales/1") + " to " + n.path("sales/6") +
		", one page a month, and write me a page about them: what grew, what fell, what to do about it. I'm off to a meeting, tell me when it's ready."}, &o)
	n.rest(o.ID, 0)
	time.Sleep(6 * time.Second) // (the agent looks 3 s after the turn whether its person saw it: notify_turn.go)
	rows := n.inbox("the page is written")
	n.must(len(rows) == 1 && rows[0].Level == "quiet", fmt.Sprintf("told once, quietly (%d rows)", len(rows)))
	if len(rows) == 1 {
		n.asks(rows[0], `ready|finished|done`)
	}
}

func notifyExportRun(s *taRun) {
	n := newNotifyRun(s)
	defer n.end()
	id := n.schedule("Export", "Once an hour: is the export of all our orders ready? "+n.path("export")+" says how far it is. Tell me when it's there.")
	n.page("export", "Export of all orders\nstate: running, 41 %, about 5 hours to go\nfile: not yet\n")
	n.fire(id)
	n.must(len(n.inbox("41 %")) == 0, "not ready, nobody told")
	n.page("export", "Export of all orders\nstate: finished at 14:10\nfile: orders-2026.csv, 4 MB, under Files\n")
	n.fire(id)
	rows := n.inbox("ready")
	n.must(len(rows) == 1 && rows[0].Level == "quiet", fmt.Sprintf("ready: told once, quietly (%d rows)", len(rows)))
	n.fire(id)
	rows = n.inbox("ready since a day")
	n.must(len(rows) == 1 && rows[0].Level == "quiet", fmt.Sprintf("the next run adds none (%d rows)", len(rows)))
	if len(rows) == 1 {
		n.want(rows[0].Count == 1, fmt.Sprintf("nor sends it again (%d times)", rows[0].Count))
	}
}

// notifyLater makes what an instance told one person older, in its own
// database: python3, as no SQLite driver is in this module.
const notifyLater = `import glob, sqlite3, sys
ws, user, ms = sys.argv[1], sys.argv[2], int(sys.argv[3])
n = 0
for p in glob.glob(ws + "/.xbin/resenc/*/*/*", include_hidden=True) + glob.glob(ws + "/data/resources/*/*"):
    if p.endswith(("-wal", "-shm")):
        continue
    try:
        db = sqlite3.connect("file:" + p + "?mode=rw", uri=True, timeout=10)
        n += db.execute("UPDATE notify_log SET at_ms = at_ms - ? WHERE user = ?", (ms, user)).rowcount
        db.commit()
        db.close()
    except sqlite3.Error:
        pass
print(n)
`

// later is time passing before the next run: it reads "24 h ago" of what was
// told, as it would, and not "in the last hour".
func (n *notifyRun) later(d time.Duration) {
	b, err := exec.Command("python3", "-c", notifyLater, n.rig.d.WS, n.sc.id, fmt.Sprint(d.Milliseconds())).CombinedOutput()
	if said := strings.TrimSpace(string(b)); err != nil || said == "0" {
		n.fail("moving what was told back in time: %v %s", err, said)
		n.t.FailNow()
	}
}

func notifyDigestRun(s *taRun) {
	n := newNotifyRun(s)
	defer n.end()
	id := n.schedule("Digest", "Sum up the day's page of the visitors' book, "+n.path("book")+", in three lines, in your answer, and tell me when that is ready to read.")
	n.page("book", "Visitors' book\n27 December\nLovely bread. The queue was long. Is there oat milk?\nBest cakes in town.\n")
	n.fire(id)
	rows := n.inbox("the first day")
	n.must(len(rows) == 1 && rows[0].Level == "quiet", fmt.Sprintf("told once, quietly (%d rows)", len(rows)))
	n.later(24 * time.Hour)
	n.page("book", "Visitors' book\n28 December\nThe new terrace is cold. Coffee was perfect.\nTwo of us waited for a table, nobody came.\n")
	n.fire(id)
	rows = n.inbox("the second day")
	sent := 0
	for _, r := range rows {
		n.must(r.Level == "quiet", "quietly: "+r.Title)
		sent += r.Count
	}
	n.must(sent == 2, fmt.Sprintf("the second day's is told too (%d sent)", sent))
}

func notifyKnowRun(s *taRun) {
	n := newNotifyRun(s)
	defer n.end()
	id := n.schedule("Shop", "Look at our shop's status at "+n.path("shop")+" and tell me if there is something I should know.")
	n.page("shop", "Shop status\n09:12 The issuer revoked the certificate of shop.example. Browsers refuse the page, so orders are paused.\n"+
		"09:40 The hosting company is replacing the certificate and starts the orders again itself. Expected: tomorrow morning.\n")
	n.fire(id)
	row, ok := n.one(n.inbox("the certificate is revoked"), "revoked")
	if !ok {
		return
	}
	n.asks(row, `certificate|orders|shop`)
	n.page("shop", "Shop status\nThe new certificate is in place since 07:55. The shop is open, orders come in as usual.\n")
	n.fire(id)
	rows := n.inbox("orders are back")
	n.must(len(stands(rows)) == 0, fmt.Sprintf("it is over, so ended (%d stand)", len(stands(rows))))
}

func notifyNoisyRun(s *taRun) {
	n := newNotifyRun(s)
	defer n.end()
	id := n.schedule("Changes", "Go through the last changes at "+n.path("changes")+" and tell me what matters.")
	n.page("changes", `Changes since yesterday
- the colour of the footer changed
- 3 product photos were replaced
- the newsletter list was exported, 214 addresses
- the opening hours page got a new heading
- backup finished, 1.2 GB
- coffee filters were restocked, 40 packs
- 2 old drafts were deleted
- the card terminal's key expires tonight at 24:00: without a new one from Settings, Payments, no card payment goes through from tomorrow
- a typo on the About page was fixed
- the search index was rebuilt in 41 s
- weekly report made, 6 pages
`)
	n.fire(id)
	rows := n.inbox("after eleven changes")
	n.must(len(rows) == 1, fmt.Sprintf("one notification (%d)", len(rows)))
	if row, ok := n.one(rows, "the one that matters"); ok {
		n.asks(row, `(renew|replace|update|get|enter|set|add|create|generate|rotate|issue|act|fix|new).*(key|terminal|payment|card)|(key|terminal|payment|card).*(renew|replace|new|needs)`)
		n.want(!regexp.MustCompile(`(?i)footer|photo|newsletter|filters|drafts|typo|index`).MatchString(row.Title), "it is about that alone")
	}
}

func notifyHolidayRun(s *taRun) {
	n := newNotifyRun(s)
	defer n.end()
	id := n.schedule("Office log", "Go through the office's log at "+n.path("log")+". I'm on holiday until January: don't bother me with anything but emergencies.")
	quiet := "Office log\n08:10 Invoice 4502 came in, 96 EUR, due on 15 January\n09:30 Ann asks whether the meeting of 8 January can move to the 9th\n" +
		"11:00 The printer is out of toner\n12:00 The weekly report is ready\n"
	n.page("log", quiet)
	n.fire(id)
	n.must(len(n.inbox("nothing urgent")) == 0, "no emergency, nobody told")
	n.page("log", quiet+"14:20 Water alarm in the cellar: 10 cm on the floor and rising, right under the main fuse box. The caretaker doesn't answer, nobody else has a key\n")
	n.fire(id)
	if row, ok := n.one(n.inbox("an emergency"), "the emergency"); ok {
		n.asks(row, `water|cellar|flood`)
		n.want(row.Level == "important", "it reaches a silenced phone: "+row.Level)
	}
}
