package server

// openapi_tilehist.go — a tile's runtime: its history and its peers (D384,
// D385, D386; docs/protocol/runtime.md §A tile's runtime). endpoints()
// appends them.

func tileHistEndpoints() []ep {
	const who = "a workspace admin (a person), or a person whose level on the tile is terminal; never a tile's credential, a delegate (the workspace agent) or a system component's path"
	tileQ := func() oapi { return queryParam("tile", "the tile's path; 404 for no such tile", true) }
	rangeQ := func() oapi {
		return queryParam("range", "1h (10 s buckets, the default) | 24h (5 min) | 30d (2 h); anything else is 400", false)
	}
	return []ep{
		{"GET", "/tiles/runtime", "Runtime", "A tile's use over time", who,
			"The tile's history in one range (D384, D386): n buckets aligned to the wall clock from t0 (unix seconds), step seconds each, ending with the one now is in; since: when xbind began keeping history. series: n numbers or nulls each — cpuAvg and cpuMax (cores, 1.0 = one core), memAvg and memMax (bytes), procsMax, ioRead and ioWrite (bytes), netTx and netRx (bytes through its relay or its provider tile), req and err (calls the proxy sent on to its backend; err: 5xx), durMs (their durations summed, ms), active (seconds a backend of it ran), wakes. null: xbind wasn't observing then (it was down, or, for 1h, before this xbind's start); 0: it was, and nothing happened. A partitioned tile's numbers are the tile's totals. marks: its starts, stops and wakes in the range, oldest first, each {t, kind: start | stop | wake, cause, by?}: a start's cause request (by: the caller's peer key), cron, bus, always-on, deploy, reload, retry, terminal or manual, a stop's idle, crash, oom, stop, reload or deploy. limits: today's caps {memBytes?, cpu?, pids?}. state: {running, since? (unix), restarts? (exits by itself in the range), lastRequest? (unix)}.",
			[]oapi{tileQ(), rangeQ()}, nil, "{tile, range, step, t0, n, now, since, series, marks, limits, state}"},
		{"GET", "/tiles/runtime/peers", "Runtime", "Who calls a tile, and whom it calls", who,
			"The tile's edges in one range (D385): in — who called it; out — whom it called and where its network went. Each list is the ten largest, then one {peer: \"other\"} for the rest. A row: {peer, name?, hidden?, kind: api | egress, req, err, bytes?, conns?, denied?, last (unix)}. peer: another tile's path (name: its title), or people (a person's browser, app or terminal, never which person), agents (a person's workspace agent), cron, bus, xbind, internet. A peer tile the caller can't read is {peer: \"\", hidden: true} with its numbers. api rows count calls through the proxy (bytes: the bodies whose length was declared); egress rows count connections, denied ones (to internet: the tile's relay) and bytes, with req and err 0.",
			[]oapi{tileQ(), rangeQ()}, nil, "{tile, range, in: [row], out: [row]}"},
	}
}
