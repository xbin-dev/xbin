package server

// openapi_tileprocs.go — a tile's processes, ending one, a backend's stop
// and restart (D387; boot tileruntime_procs.go, internal/tileprocs;
// docs/protocol/runtime.md §A tile's runtime). endpoints() appends them.

func tileProcsEndpoints() []ep {
	const viewer = "a workspace admin, or a person with terminal level on the tile, in their own session; never a tile's credential (its backend, frame, terminal or agent session, an xbin:admin tile included) or the workspace agent (403)"
	const admin = "a workspace admin in their own session (the root token, an admin's login); never a tile holding xbin:admin, a terminal, view-as or the workspace agent (403)"
	sandbox := "{id, kind: backend | terminal | agent | tile, name?, deployment?, partition?, owner?, mine, mode: namespace | vm | host, parent?, started, status, " +
		"usage: {cpu, mem, pids, ioRead?, ioWrite?}, limit: {mem?, cpu?, pids?}, " +
		"procs: [{pid, hostPid?, ppid, start, first?, name, cmd?, state, cpu, rss, threads, fds, uptime}], procsNote?}"
	return []ep{
		{"GET", "/tiles/runtime/procs", "Runtime", "A tile's sandboxes and their processes", viewer,
			"D387: every sandbox the registry has for the tile — each deployment's and partition's backends, terminals, agent sessions, tile sandboxes — with the 2 s sampler's usage (cpu in cores, null before its first sample), its cgroup's caps, and the processes in its cgroup leaf (a sandbox without one: its first process and that process's descendants), at most 500 a sandbox (procsNote says when cut). " +
				"A process: pid as the sandbox sees it, hostPid the host's where it differs, ppid in the same numbering (0: outside the sandbox), start (its /proc stat start time, clock ticks after boot), name, state, first (true on the sandbox's first process), cpu (cores since the caller's previous listing of the tile within 30 s, null on a first), rss bytes, threads, fds (null where xbind can't count them), uptime seconds. " +
				"A non-admin sees the shared backends and the sandboxes they drive (mine); the rest is counted in others.sandboxes. Another person's session on a partitioned tile keeps its owner and loses its name (PD-09). cmd only for the shared backends and the sandboxes the caller drives, for admins too. A VM's processes run inside it: its host processes, procsNote. canKill: the caller is a workspace admin. 400 for a system component, 404 for no such tile.",
			[]oapi{queryParam("tile", "the tile path", true)}, nil, "{tile, at, canKill, sandboxes: [" + sandbox + "], others: {sandboxes}}"},
		{"POST", "/tiles/runtime/kill", "Runtime", "End one process of a tile's sandbox", admin,
			"D387: pid is the listing's hostPid (its pid where it gave none) and start the listing's start. The pid must be in that sandbox's cgroup leaf now with that start time; a pidfd is opened, both are checked again, and the signal goes through the pidfd — a recycled pid is never signalled. The sandbox's first process is never signalled: naming it stops the sandbox its own way (a session's end, a tile sandbox's stop, the runner's stop of a backend — no crash counted) → action \"stop\". " +
				"Refused, nothing signalled: 400 a signal other than TERM or KILL, a system component; 404 a sandbox not running on that tile; 409 {error, refusal, stop?}: refusal no-leaf (a sandbox without a cgroup of its own) or vm (a VM sandbox), each with stop: {sandbox, pid, start}, the request that stops it instead; first (another sandbox's first process), moved (not in that sandbox), ended (it ended, or its number is another process's now). Each kill and stop is in xbind's log and a line of the tile's backend log.",
			nil, jsonBody("the process", oapi{"tile": str("apps/x"), "sandbox": str("the listing's sandbox id"), "pid": oapi{"type": "integer"},
				"start": oapi{"type": "integer"}, "signal": str("TERM | KILL")}, "tile", "sandbox", "pid", "start", "signal"),
			"{action: signal | stop, tile, sandbox, pid, name, signal?}"},
		{"POST", "/tiles/runtime/backend", "Runtime", "Stop or restart a tile's backend", admin,
			"D387: deployment (default: the primary) or a person's partition of it (partition: \"user:<id>\", stop only). stop: the runner's own stop — no crash counted, no retry kept; the backend starts again on its next request, as an idle-stopped one does (stopped: whether one ran). restart: a new generation of the deployment's current code, the breaker cleared (gen: its number); 409 with the reason when it fails. 400 a system component, a tile without a backend, a partition restart; 404 no such tile or deployment. Logged as kills are.",
			nil, jsonBody("the backend", oapi{"tile": str("apps/x"), "deployment": str("dev"), "partition": str("user:<id>"), "action": str("restart | stop")}, "tile", "action"),
			"{tile, deployment, partition?, action, stopped?, gen?}"},
	}
}
