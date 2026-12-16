package server

// openapi_harnesses.go — the coding agents' managed versions (D339;
// docs/protocol/harnesses.md, docs/harnesses.md). endpoints() appends them.

func harnessesEndpoints() []ep {
	const (
		admin = "a workspace admin in their own session (a cookie, a device, the root token; the admin console's frame driven by one); never a tile's credentials, a terminal's or an agent session's token, view-as, an org's admin or a person's workspace agent (403)"
		view  = "{available, reason, autoUpdate, checkedAt, busy, harnesses: [{id, name, shown, builtin: {packages: [{name, version}]}, active: {source: builtin|managed, release, installedAt, packages}, latest: {packages, checkedAt, error}, update, state: idle|checking|installing|verifying|failed, error, releases: [{id, packages, installedAt, retiredAt, active?, previous?}], olderImages, updateScope: \"\"|all|olderImages}]}"
		tag   = "Agent sessions"
	)
	return []ep{
		{"GET", "/agent/harnesses", tag, "The coding agents' versions", admin,
			"Per coding agent (claude, codex, gemini, opencode): the base image's versions of its packages (builtin; version \"\" where the base doesn't say), what a new session on the current image runs (active: the image's own — also while a release is kept active for older images this image carries it for — or a managed release), the last check's latest, what installing it would bring up to date (updateScope: all — newer than what the current image runs; olderImages — the current image runs it, kept older images still pinned by sandboxes get it neither built in nor from the active release; update is updateScope != \"\"), how many kept older images are behind the current one (olderImages), its state, the failed install's reason (error) and the releases kept (newest first; previous: the one \"use previous\" means). shown: the workspace's bound on harnesses allows it (GET/PUT /agents/policy, harnesses). available false: managed versions don't work here — reason says why (no isolation, no bx, an unreadable state.json, a mirror variable that isn't a URL); every harness then runs its built-in version. Opening it checks again in the background when the last check is over 6 hours old; ?peek=1 reads it without counting as opening it (no check: the settings window's navigation badge). Times are RFC 3339, \"\" for never. Changes are announced by the `harnesses` event. The first row may be xbin Agent's (D342): partOf \"xbin\" — its version is xbind's own (its one package xbind, active.source xbind), no latest, no releases, never an update; shown works as for any.",
			nil, nil, view},
		{"POST", "/agent/harnesses/check", tag, "Check every coding agent's latest version now", admin,
			"xbind's own HTTPS GETs (1 MiB, 20 s each) to the npm registry and GitHub's release API, or the mirrors XBIN_HARNESS_NPM_REGISTRY and XBIN_HARNESS_GITHUB_API name; a version that isn't x.y.z[-pre] is refused, and the harness's latest carries the error. With auto-update on (workspace setting harnessAutoUpdate) what it finds is then installed, one at a time, in the background, wherever update is true — for the coding agents the workspace shows, except versions that failed before. → the view. 503 unavailable.",
			nil, nil, view},
		{"POST", "/agent/harnesses/{id}/update", tag, "Install a coding agent's latest version and switch to it", admin,
			"In the background: the harness's packages are looked up again, installed into a new release by a sandbox with internet egress (15 minutes, 2 GiB, dependency install scripts off, the caches on disk and removed after, 1 GiB of memory where xbind's cgroup is delegated; OpenCode's tarball checked against GitHub's sha256 digest when it gives one), checked by a sandbox with no network (one of the first lines every program answers to --version holds the version asked for, the adapter answers ACP initialize with protocol version 1) and only then made the active release — which each new session runs unless its own image carries it at least as new; sessions already running keep theirs. Versions that failed before are tried again. A release that fails is removed, and its reason kept (error). 202 → the view (state installing, then verifying; the `harnesses` event follows each step). 404 no such coding agent; 409 an install is running (one at a time), or a coding agent that is part of xbin (partOf: it updates with xbin); 503 unavailable.",
			[]oapi{pathParam("id", "claude | codex | gemini | opencode")}, nil, view},
		{"POST", "/agent/harnesses/{id}/use", tag, "Switch a coding agent to its built-in version or a kept release", admin,
			"release: \"builtin\" (the base image's own) or the id of a release it keeps (releases[].id). No download; new sessions run it from now, running ones keep theirs. → the view. 400 no release; 404 no such coding agent or release; 409 that coding agent is being installed, or is part of xbin; 503 unavailable.",
			[]oapi{pathParam("id", "claude | codex | gemini | opencode")}, jsonBody("the release", oapi{"release": str("builtin, or a kept release's id (r<unix seconds>)")}, "release"), view},
		{"POST", "/agent/harnesses/alert/dismiss", tag, "Dismiss the alert of a failed auto-update", admin + "; also the shell an admin drives, which shows the alert",
			"GET /alerts carries one alert of kind harness-update (warn, admins and the shell an admin drives) while an automatic update failed and nobody dismissed it; this ends it. The failures stay in GET /agent/harnesses, and a good install of each harness ends its part by itself. → {dismissed: whether there was one}.",
			nil, nil, "{dismissed}"},
	}
}
