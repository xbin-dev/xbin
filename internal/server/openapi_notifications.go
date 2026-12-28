package server

// openapi_notifications.go — the people's notification inbox (D347;
// internal/inbox, docs/protocol/notifications.md): endpoints() appends
// them.

func notificationsEndpoints() []ep {
	const (
		tag    = "Notifications"
		person = "a signed-in person, their own inbox only (a browser's, the app's, a device's session; the root token's own); never a tile's credentials, view-as or their workspace agent (403) — no admin route reads another person's"
		row    = "row: {id, sender: tile|xbin|wsagent, source, tile?, group?: {key, title?}, ref?, kind, title, body?, link?, level: quiet|normal|important, asked?, limited?, why?, needs?, expires?, state: unread|read|dismissed|resolved|expired (as the surface that asks has it: the web, or your phones), away?: {web?, app?} (where you put it away), opened?, at, via?, created, updated, count, seq, actions?: [{id, label, icon?, destructive?, input?: {placeholder?, button?}, open?}] (a tile's buttons: what one calls is xbind's alone), acted?: {action, state: running|done|failed, via, at, why?}, picture? (a path: GET /notifications/{id}/picture), person?: {name}}; counts: {unread, needs, important, badge, web, app}"
		sel    = "{ids, seen?: {<id>: <count>}} (at most 500; a row sent again since you saw it, its count higher than seen says, is left as it is) | {source?, tile?, group?} (all given must match) | {all: true}"
	)
	selBody := jsonBody("which rows", oapi{"ids": arr(), "seen": oapi{"type": "object", "description": "id → the count you saw"}, "source": str("a source: a tile path, xbin or wsagent"), "tile": str("rows about this tile, any sender"), "group": str("a group key"), "all": boolean()})
	return []ep{
		{"GET", "/notifications", tag, "Your notifications", person,
			"?view=inbox (default: unread and read rows) | history (dismissed, resolved, expired: 30 days, at most 2000) | all; ?source=, ?tile=, ?group=, ?level=, ?needs=1, ?unread=1 filter; ?cursor= (the last answer's) and ?limit= (100, at most 500) page. Newest first (by updated). → {items: [row], counts, cursor?, seq}. With ?since=<seq> (0: from the start; an earlier answer's or event's seq) it is an app's sweep instead: {items: every row changed after it, in change order, as it is now; seq; more?; reset? (the cursor is older than rows since deleted: items are every live row, and a notification an app shows that isn't among them unread or waiting is gone); counts}. " + row,
			[]oapi{queryParam("view", "inbox | history | all", false), queryParam("source", "a source", false), queryParam("tile", "a tile", false), queryParam("group", "a group key", false),
				queryParam("level", "quiet | normal | important", false), queryParam("needs", "1: only rows that wait for you", false), queryParam("unread", "1: only unread rows", false),
				queryParam("cursor", "the last page's cursor", false), queryParam("limit", "rows per page", false), queryParam("since", "an app's sweep from this seq", false)}, nil, "{items, counts, cursor?, seq} | {items, seq, more?, reset?, counts}"},
		{"GET", "/notifications/counts", tag, "Your notification counts", person,
			"→ {unread (rows that stand on the surface you ask from: live, not quiet, not put away there), needs (live rows that wait for you there), important (the important ones of unread), badge (what stands on your phones or waits for you there, each once), web, app (unread on each), seq}.", nil, nil, "{unread, needs, important, badge, web, app, seq}"},
		{"POST", "/notifications/read", tag, "Mark notifications read", person,
			sel + " → {changed, counts, seq}. You opened or saw them. A quiet row is read, everywhere (the notifications event reaches your other connections); any other is marked opened and stands until it is done or you dismiss it.", nil, selBody, "{changed, counts, seq}"},
		{"POST", "/notifications/dismiss", tag, "Dismiss notifications", person,
			sel + " → {changed, counts, seq}. You put them away. A quiet row goes to history; any other is put away on the surface you are on, the web or your phones, and stands on the other: on both, or on the web with no phone registered, it goes to history. Idempotent: a phone that was offline says it when it can.", nil, selBody, "{changed, counts, seq}"},
		{"POST", "/notifications/restore", tag, "Restore notifications from history", person,
			sel + " → {changed, counts, seq}. Back on the surface you are on: a quiet row read, any other standing again.", nil, selBody, "{changed, counts, seq}"},
		{"POST", "/notifications/{id}/read", tag, "Open a notification", person,
			"You opened it (from the web, or the app after a tap): a quiet row is read, everywhere; any other is marked opened and stands. → {row, counts, seq}; 404 not yours.", []oapi{pathParam("id", "the row's id (n_…)")}, nil, "{row, counts, seq}"},
		{"POST", "/notifications/{id}/act", tag, "Press a notification's button", person,
			"{action, count, text?}: the button's id, the row's count as you saw it, and your words for one with an input (1–4000 characters). xbind makes the call the tile stored with it, as that tile's own frame open in front of you would — its API alone, your role, your partition, its primary deployment. → {row, counts, seq}: row.acted done (the row is resolved) or failed (why in xbind's words, the tile's status and never its answer; the row stays as it was, and you may press again). 202 with row.acted running when the tile takes over 20 s: it goes on, 2 minutes at most, and the notifications event says how it ended. Refused, nothing run: {error, code, row?} — 400 bad | action (no such button, or one that opens), 403 tile (you can no longer open it), 404 gone (not yours), 409 acted (one ran or runs for this send: row.acted), stale (the notification changed since: count), live (it left your inbox), tile (switched off, deleted, or another tile is at its path now).",
			[]oapi{pathParam("id", "the row's id (n_…)")}, jsonBody("the press", oapi{"action": str("the button's id"), "count": oapi{"type": "integer", "description": "the row's count, as you saw it"}, "text": str("your words, for a button with an input")}, "action", "count"), "{row, counts, seq} (200, 202)"},
		{"GET", "/notifications/{id}/picture", tag, "A notification's picture", person,
			"The picture its tile sent with it, as xbind encoded it: at most 128 × 128. The row's picture is this path, another for each send (?c=), so the answer is immutable. 404: none, or not yours.", []oapi{pathParam("id", "the row's id (n_…)"), queryParam("c", "the send's count", false)}, nil, "image/png | image/jpeg"},
		{"GET", "/notifications/prefs", tag, "Your notification preferences", person,
			"→ {sources: {<tile>|xbin|wsagent: normal|quiet|off} (absent: all), quietHours?: {from, to, tz?} (stored; pushes don't follow it yet), phoneQuiet: silent (how a phone shows quiet rows: no sound, no banner; the default) | none (not at all), caps: [all, normal, quiet, off], known: [{source, sender, tile?, last, rows}] (the sources of your rows)}. A tile capped quiet or off is a muted tile (GET /push/prefs lists it).", nil, nil, "{sources, quietHours?, phoneQuiet, caps, known}"},
		{"PUT", "/notifications/prefs", tag, "Set your notification preferences", person,
			"{sources?, quietHours?, phoneQuiet?} replaces them (at most 1000 sources; all is dropped) → the GET answer. normal: important is stored as normal; quiet: stored quiet and never pushed (a muted tile); off: nothing is stored or pushed. xbind's partition and account notices ignore the caps. The tiles capped quiet or off are written to /push/prefs's mutedTiles.",
			nil, jsonBody("prefs", oapi{"sources": oapi{"type": "object", "description": "source → all | normal | quiet | off"}, "quietHours": oapi{"type": "object", "description": "{from: HH:MM, to: HH:MM, tz?: IANA}"}, "phoneQuiet": str("none | silent")}), "{sources, quietHours?, phoneQuiet?, caps, known}"},
		{"POST", "/notifications/page/dismiss", tag, "Dismiss the notice that names the inbox's page", "the person, or the shell they drive",
			"GET /alerts carries one alert of kind inbox-page for a person — their own session and the shell they drive — naming /xbin/inbox in words, for a shell that has no chip for the inbox, while an important row is unread or a row waits for them (its dismiss is this route). A POST ends it for that person, for good; /xbin/inbox posts it as it loads (the person found the page). Nothing else changes. → {ok:true}; 503 when this workspace's inbox is unavailable.",
			nil, nil, "{ok:true}"},
		{"POST", "/notify/resolve", "Push", "Resolve this tile's notifications", "element: the tile's backend (a frontend, shell token or a person's partition: only its own person's)",
			"{ref | refs (1–100 of the collapseIds the tile notified with), user?, state?: resolved (default: it is done — a live row goes to history, off the person's web and phones) | read (it was seen — a quiet row is read; any other is marked opened and stands)} → {ok:true}. A backend that names no user resolves the rows of everyone it notified with the refs. Only this tile's own rows are touched. From a non-primary deployment: {ok:true, suppressed:true} (it made no rows); 410 for a deployment that no longer exists. 429 + Retry-After past 1200/hour (burst 120) per tile. SDK: xbin.ResolveNotification; an xbind without it answers 404.",
			nil, jsonBody("which", oapi{"ref": str("a collapseId the tile notified with"), "refs": arr(), "user": str("the person (\"user:<id>\" accepted); absent: everyone notified"), "state": str("resolved | read")}), "{ok:true}"},
	}
}
