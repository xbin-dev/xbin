package server

// openapi_agentjobs.go — scheduled tile-agent jobs (D346; internal/agentjobs,
// docs/protocol/agent-jobs.md, docs/agent-jobs.md): endpoints() appends them.

func agentJobsEndpoints() []ep {
	const (
		tag     = "Agent sessions"
		reader  = "a person in their own session (view-as reads), or a terminal's or an agent session's token — its person's jobs on its own tile; never a tile's frame or backend, a workspace agent or the root token (403)"
		person  = "a person in their own signed-in session alone — a browser's, the app's, a device's; never a terminal's or an agent session's token, a tile's credentials, view-as, their workspace agent or the root token (403, here and as a PersonOnly route)"
		creator = "a person in their own session (state on or off), or a terminal's or an agent session's token (a proposal on its own tile, as the door's schedule_propose); nobody else (403)"
		view    = "{id, tile, owner, name, cadence, timezone?, prompt, model?, deployment?, limitMinutes, notify: always|failures, state: proposed|on|off, by: person|agent|terminal, proposedIn?, created, updated, enabled?, covered?, running?: run, runs: [run], skips?, offWhy?, every, next?, queued?, needsYou?}; run: {id, trigger: schedule|missed|now, due?, start, end?, outcome: running|needs-you|finished|failed|stopped|skipped, reason?, summary?, session?, needsYou?}"
	)
	id := []oapi{pathParam("id", "the job's id")}
	return []ep{
		{"GET", "/agent/jobs", tag, "The caller's scheduled jobs", reader,
			"?tile= narrows to one tile (a terminal's token: its own tile, whatever it names). → {jobs: [job], on (the workspace setting agentJobs), minEvery (in words), maxPerTile, defaultLimitMinutes, maxLimitMinutes, timezone (the zone a job without one is read in)}. Each job carries its cadence in words (every), its next due time (next, RFC 3339; absent unless on), whether a due run waits for a slot (queued) and whether it waits for its person (needsYou: a proposal, or a run whose agent asked something). Changes are announced by the agent-jobs event, to the job's owner alone.",
			[]oapi{queryParam("tile", "a tile", false)}, nil, "{jobs, on, minEvery, maxPerTile, defaultLimitMinutes, maxLimitMinutes, timezone}"},
		{"POST", "/agent/jobs", tag, "Create a scheduled job", creator,
			"{tile, name, cadence (5-field cron, @every <duration>, @hourly|@daily|@weekly|@monthly|@yearly), prompt, timezone? (IANA; absent: xbind's own), model?, deployment?, limitMinutes? (1–120, 30), notify?: failures (default: a failed, stopped or needs-you run, and what its agent tells its person with notify_user) | always (every run's end), state?: on (default) | off}. A terminal's token sends no state (or proposed) and no other tile: its job is a proposal (state proposed, by terminal), which runs nothing until its person enables it. 400 a cadence that comes due less than 15 minutes apart (or never), a bad field; 403 a tile the person may not open a terminal on; 404 no such tile; 409 the person has 8 jobs on the tile, or the workspace setting agentJobs is off. → the job.",
			nil, jsonBody("the job", oapi{"tile": str("the tile"), "name": str("a short name"), "cadence": str("0 9 * * 1-5, @every 6h, @daily…"), "prompt": str("what each run is asked"),
				"timezone": str("IANA zone the cadence is read in"), "model": str("a model id"), "deployment": str("a deployment of the tile"), "limitMinutes": oapi{"type": "integer"}, "notify": str("failures (default) | always"), "state": str("on | off")}, "tile", "name", "cadence", "prompt"), view},
		{"GET", "/agent/jobs/{id}", tag, "One scheduled job, with its last runs", reader,
			"→ the job: its last 20 runs and skips (newest first), each with its outcome, reason, the agent's last answer (summary, at most 4 KiB) and its session (live while it runs, then in GET /agent/history under the same id). 404 not the caller's.", id, nil, view},
		{"PATCH", "/agent/jobs/{id}", tag, "Change a scheduled job", person,
			"{name?, cadence?, timezone?, prompt?, model?, deployment?, limitMinutes?, notify?: always|failures} — each present field replaces its value, held to the same rules as a new job's. A new cadence of a job that is on counts from now. → the job. 404 not the caller's.", id,
			jsonBody("the fields to change", oapi{"name": str(""), "cadence": str(""), "timezone": str(""), "prompt": str(""), "model": str(""), "deployment": str(""), "limitMinutes": oapi{"type": "integer"}, "notify": str("always | failures")}), view},
		{"DELETE", "/agent/jobs/{id}", tag, "Remove a scheduled job", "a person in their own session, or a terminal's or an agent session's token for its own tile's jobs (403 otherwise)",
			"A run under way is ended with it (its transcript stays in the tile's history). → {removed: id}. 404 not the caller's.", id, nil, "{removed}"},
		{"POST", "/agent/jobs/{id}/on", tag, "Switch a scheduled job on — enable a proposal", person,
			"{timezone?}: the person's zone, taken when the job names none (a proposal's). Its due times count from now: nothing it missed while off or proposed runs. 403 the person may no longer open a terminal on its tile; 409 the workspace setting agentJobs is off, or its cadence no longer reads. → the job.", id,
			jsonBody("optional", oapi{"timezone": str("IANA zone")}), view},
		{"POST", "/agent/jobs/{id}/off", tag, "Switch a scheduled job off", person,
			"A run under way goes on to its end. → the job.", id, nil, view},
		{"POST", "/agent/jobs/{id}/run", tag, "Run a scheduled job now", person,
			"Judged now as every run is (the job on, its previous run ended, the workspace setting, its owner, the tile, the owner's terminal level there, xbin Agent available): a failing check is 409 with its reason and nothing is recorded; else the run waits for a slot like any due run (at most 4 at once in the workspace) and starts. Its schedule is unchanged. → the job.", id, nil, view},
	}
}
