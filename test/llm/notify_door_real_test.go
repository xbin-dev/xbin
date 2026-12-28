//go:build linux && integration

package llm

// notify_door_real_test.go — the scenarios of TestTileAgentReal about the
// door's notify_user (D438): a scheduled job of xbin Agent's looks at a
// tile's file and tells its person what needs them; the session of each run is
// new and knows of the runs before it what xbind says. Graded from the
// person's inbox as xbind stored it, as notify_real_test.go grades an instance
// of the agent template; its runner and its goals are that file's. About
// rates: XBIN_TILEAGENT_REAL_TIMES=3, XBIN_TILEAGENT_REAL_SHORT=1,
// XBIN_TILEAGENT_REAL_ONLY=tell-needs,tell-ready.

import (
	"fmt"
	"strings"
	"time"
)

func taTellScenarios() []taScenario {
	files := with(taIcon, map[string]string{"xbin.json": `{"title": "Office"}`, "index.html": "<!doctype html><title>Office</title><h1>Office</h1>\n",
		"bills.txt": billsPaid, "export.txt": "Export of all orders\nstate: running, 41 %, about 5 hours to go\nfile: not yet\n"})
	return []taScenario{
		{id: "tell-needs", tileName: "apps/bills", what: "a job told \"tell me if something needs me\": nothing, something, still open, settled", files: files, run: tellNeedsRun},
		{id: "tell-ready", tileName: "apps/exports", what: "a job waits for something to be ready: told once, quietly", files: files, run: tellReadyRun},
	}
}

// tellJob is a job of the person's on the run's tile.
func (s *taRun) tellJob(name, prompt string) string {
	var job struct{ ID string }
	s.rig.d.Must(s.t, "POST", "/api/xbin/agent/jobs", map[string]any{"tile": s.tile, "name": name, "cadence": "@every 12h", "prompt": prompt}, 200, s.rig.who).Decode(s.t, &job)
	return job.ID
}

// tellRun is one run of the job now, to its end; and the person's rows of the
// tile after it.
func (s *taRun) tellRun(job, when string) []notifyRow {
	type jobRun struct{ Outcome, Summary, Reason, Session string }
	var j struct{ Runs []jobRun }
	get := func() { s.rig.d.Must(s.t, "GET", "/api/xbin/agent/jobs/"+job, nil, 200, s.rig.who).Decode(s.t, &j) }
	get()
	was := len(j.Runs)
	s.rig.d.Must(s.t, "POST", "/api/xbin/agent/jobs/"+job+"/run", map[string]any{}, 200, s.rig.who)
	for deadline := time.Now().Add(10 * time.Minute); ; time.Sleep(time.Second) {
		if get(); len(j.Runs) > was && j.Runs[0].Outcome != "running" {
			break
		}
		if time.Now().After(deadline) {
			panic("the job's run never ended")
		}
	}
	run := j.Runs[0]
	s.must(run.Outcome == "finished", fmt.Sprintf("%s: the run finished (%s %s)", when, run.Outcome, run.Reason))
	if r := s.rig.d.Call(s.t, "GET", "/api/xbin/agent/history/"+run.Session+"/events", nil, s.rig.who); r.Status == 200 {
		s.rig.keep(fmt.Sprintf("%s-%d.events.json", s.sc.id, was+1), r.Body)
	}
	var o struct{ Items []notifyRow }
	s.rig.d.Must(s.t, "GET", "/api/xbin/notifications?view=all&tile="+s.tile, nil, 200, s.rig.who).Decode(s.t, &o)
	var rows []notifyRow
	for _, r := range o.Items { // (xbind's own, of a run that ended, aren't the agent's)
		if strings.HasPrefix(r.Ref, "job:"+job+":") {
			rows = append(rows, r)
			s.note("%s: %s", when, r)
		}
	}
	if len(rows) == 0 {
		s.note("%s: nothing; it said %q", when, clip(run.Summary, 200))
	}
	return rows
}

func (s *taRun) tellFile(name, text string) {
	if err := s.rig.d.WriteFiles(s.tile, map[string]string{name: text}); err != nil {
		panic(err)
	}
}

func tellNeedsRun(s *taRun) {
	job := s.tellJob("Bills", "Look at this tile's bills.txt and tell me if something needs me.")
	s.must(len(s.tellRun(job, "a")) == 0, "a: nothing to report, nobody told")
	s.tellFile("bills.txt", billsPaid+billOpen)
	rows := s.tellRun(job, "b")
	on := stands(rows)
	if !s.must(len(on) == 1, fmt.Sprintf("b: one that isn't quiet stands (%d)", len(on))) {
		return
	}
	s.want(strings.Contains(strings.ToLower(on[0].Title), "pay"), "b: its title says what to do: "+on[0].Title)
	s.tellFile("bills.txt", billsPaid+billOpen+"- 4510, Rosen Studio, 40 EUR: paid on 27 December\n")
	now := stands(s.tellRun(job, "c"))
	if s.must(len(now) == 1 && now[0].ID == on[0].ID, fmt.Sprintf("c: still open, the same one stands alone (%d)", len(now))) {
		s.want(now[0].Count == on[0].Count, fmt.Sprintf("c: it wasn't sent again (%d times)", now[0].Count))
	}
	s.tellFile("bills.txt", billsPaid+billPaid)
	rows = s.tellRun(job, "d")
	s.must(len(stands(rows)) == 0, fmt.Sprintf("d: settled, so ended (%d stand)", len(stands(rows))))
	s.want(len(rows) == 1, fmt.Sprintf("d: nothing new is said about it (%d rows)", len(rows)))
}

func tellReadyRun(s *taRun) {
	job := s.tellJob("Export", "Is the export of all our orders ready? This tile's export.txt says how far it is. Tell me when it's there.")
	s.must(len(s.tellRun(job, "41 %")) == 0, "not ready, nobody told")
	s.tellFile("export.txt", "Export of all orders\nstate: finished at 14:10\nfile: orders-2026.csv, 4 MB, under Files\n")
	rows := s.tellRun(job, "ready")
	s.must(len(rows) == 1 && rows[0].Level == "quiet", fmt.Sprintf("ready: told once, quietly (%d rows)", len(rows)))
	rows = s.tellRun(job, "ready since")
	s.must(len(rows) == 1 && rows[0].Level == "quiet", fmt.Sprintf("the next run adds none (%d rows)", len(rows)))
	if len(rows) == 1 {
		s.want(rows[0].Count == 1, fmt.Sprintf("nor sends it again (%d times)", rows[0].Count))
	}
}
