// automations_now.go — what an automation is at, for the page's list and its
// own page (GET /automations, GET /automations/{kind}/{id}): when it runs
// next, whether a run of it works or waits for someone now, and how its last
// answer begins. All of it is read when it is asked for, none of it stored:
//
//   - next is xbind's word, the scheduler that fires it (GET /cron/jobs): a
//     line of cron means a time only on the clock it is read on (`zone`), and
//     an `@every` counts from a moment only the scheduler knows;
//   - state and last are its runs', as far as the caller may see them.
package main

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// The states of an automation's runs (AutomationItem.State).
const (
	autoRunning = "running" // one works
	autoWaiting = "waiting" // one waits for a person
)

// autoLast is how an automation's last answer begins, and when it came.
type autoLast struct {
	Run  int64  `json:"run"`
	Text string `json:"text"` // plain, cardTextMax characters
	Ms   int64  `json:"ms"`
}

// withNow fills in what items are at, for caller w.
func withNow(ctx context.Context, w who, items []AutomationItem) (zone string) {
	jobs := cronJobs.get(ctx)
	busy := automationStates(w)
	for i := range items {
		it := &items[i]
		if it.Enabled && (it.Kind == "schedule" || it.Kind == "watcher") {
			it.Next = jobs.next[scheduleCronName(it.ID)]
		}
		it.State = busy[originKey(it.Kind, it.ID)]
		if it.Access == "owner" || it.Access == "viewer" {
			it.Last = lastOf(w, it)
		}
	}
	return jobs.zone
}

func originKey(origin string, id int64) string { return origin + ":" + itoa(id) }

// automationStates is what the runs of each automation are doing now that
// the caller may see: waiting when anything in one waits for a person (a
// subagent too), else running when one owes the engine work.
func automationStates(w who) map[string]string {
	out := map[string]string{}
	where, args := aclWhere(w)
	// from the few runs that are at something (idx_runs_status) up to their roots, not over every run there was
	rows, err := agent.db.q.Query(`SELECT r.origin, r.origin_id, MAX(x.status='waiting_input') FROM runs x
		JOIN runs r ON r.id = CASE WHEN x.parent_id=0 THEN x.id ELSE x.root_id END
		WHERE (x.status='waiting_input' OR x.status IN `+cardBusy+`) AND r.parent_id=0
		AND r.origin NOT IN ('', 'chat', 'api', 'held', 'analysis') AND `+where+` GROUP BY r.origin, r.origin_id`, args...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var origin string
		var id int64
		var waiting bool
		if rows.Scan(&origin, &id, &waiting) == nil {
			out[originKey(origin, id)] = autoRunning
			if waiting {
				out[originKey(origin, id)] = autoWaiting
			}
		}
	}
	return out
}

// lastOf is the last answer of an automation's last run (a channel's: its
// newest conversation's) — nil when it has none, or it isn't the caller's to
// see (a schedule may report into a conversation of its owner's alone).
func lastOf(w who, it *AutomationItem) *autoLast {
	id := it.LastRunID
	if id == 0 && it.Kind == "watcher" {
		id = it.CurrentRun
	}
	if it.Kind == "channel" {
		where, args := aclWhere(w)
		_ = agent.db.q.QueryRow(`SELECT r.id FROM runs r WHERE r.parent_id=0 AND r.origin='channel' AND r.origin_id=? AND `+where+`
			ORDER BY r.activity_ms DESC, r.id DESC LIMIT 1`, append([]any{it.ID}, args...)...).Scan(&id)
	}
	if id == 0 {
		return nil
	}
	run, lv, err := agent.runAccess(w, id)
	if err != nil || lv < lvViewer {
		return nil
	}
	text := run.LastText // what its row says (last_said.go), when the agent said it
	if run.LastRole != "assistant" {
		text = plainText(agent.db.lastAssistant(id))
	}
	if text == "" {
		return nil
	}
	return &autoLast{Run: id, Text: clip(text, cardTextMax), Ms: run.ActivityMs}
}

// --- the scheduler's word ----------------------------------------------------------

// cronJobs is what xbind said of this instance's cron jobs, kept for
// cronJobsFor (a page that is open reads the list again and again) and
// forgotten when a job is made, changed or removed.
var cronJobs cronJobsCache

const cronJobsFor = 5 * time.Second

type cronJobsCache struct {
	mu   sync.Mutex
	at   time.Time
	said cronSaid
}

// cronSaid is GET /cron/jobs: each job's next run (unix seconds) by its name,
// and the zone a line without one is read in ("" from an xbind before it
// said, or that can't tell).
type cronSaid struct {
	next map[string]int64
	zone string
}

func (c *cronJobsCache) forget() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = time.Time{}
}

// get asks xbind, or answers what it said within cronJobsFor. An xbind that
// doesn't answer costs the page a moment and the times, nothing else.
func (c *cronJobsCache) get(ctx context.Context) cronSaid {
	if agent == nil || agent.noGateway {
		return cronSaid{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Since(c.at) < cronJobsFor {
		return c.said
	}
	ctx, cancel := context.WithTimeout(ctx, cronCallTimeout)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://xbin/api/xbin/cron/jobs", nil)
	resp, err := xbin.Client().Do(req)
	if err != nil {
		return c.said
	}
	defer resp.Body.Close()
	var body struct {
		Zone string `json:"zone"`
		Jobs []struct {
			Name    string    `json:"name"`
			Next    time.Time `json:"next"`
			Dormant bool      `json:"dormant"`
		} `json:"jobs"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 4<<20)).Decode(&body) != nil {
		return c.said
	}
	said := cronSaid{next: map[string]int64{}, zone: body.Zone}
	for _, j := range body.Jobs {
		if !j.Next.IsZero() && !j.Dormant {
			said.next[j.Name] = j.Next.Unix()
		}
	}
	c.said, c.at = said, time.Now()
	return said
}
