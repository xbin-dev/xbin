package server

// openapi_tiledelete.go — deleting a tile, its records and a restore
// (D351; broker tiledelete.go, docs/protocol/tiles.md §Deleting a tile).
// endpoints() appends them.

func tileDeleteEndpoints() []ep {
	const person = "a tile manager — a workspace admin, the tile's user-owner or an admin of its owning org — in their own session (a browser's, the app's, bx with a login or the root token); never a tile's backend, frame, terminal or agent session, cron, bus, view-as or the workspace agent (403)"
	const reader = "a workspace admin, or a person recorded as one of the tile's managers when it was deleted, in their own session or through the admin console they drive; never a tile's credential or the workspace agent (403)"
	rec := "{id, tile, state: deleting | deleted | restoring | failed, at, by: {user?, owner?, via}, committed, wipesAt, wipeNow, owner, unbound: {bindings: [{consumer, slot, ref, provider, cap?, mine?}], grants: [{from, target, role}], admin?}, kept, partitions, backupKeys, stores, error?, restoreError?}"
	return []ep{
		{"GET", "/tiles/delete-preview", "Tiles", "What deleting a tile does", person,
			"Pure and cheap (no walk): the bindings to it and its own (all unbound), the grants either way (revoked), the people with an entry for it, people's partitions, deployments, agent jobs, tile sandboxes, its import, the backup keys the wipe will erase, how many stores move, when the wipe is due, warnings (ARCHIVER, PUBLIC, PEOPLE'S DATA, IMPORTED, NO DATA OF ITS OWN) and what stays elsewhere — or refusal: why this version can't delete it. 404 for no such tile.",
			[]oapi{queryParam("tile", "the tile path", true)}, nil, "{tile, refusal?, consumers, own, grants, people, names?, partitions, deployments?, jobs, sandboxes, imported?, backupKeys, stores, wipesAt, warnings, kept}"},
		{"POST", "/tiles/delete", "Tiles", "Delete a tile", person,
			"The tile stops, everything bound to it is unbound and every grant naming it revoked (recorded, offered back on a restore), every store xbind keeps under its path or a key of it is moved by rename into data/deleted/<id>/, and its names are released: the path is free, a new tile there inherits nothing. Journaled: a failure before the commit undoes it all. confirm must be the tile's path (409 {error, confirm} otherwise). wipe: \"now\" — a workspace admin only, with confirmWipe the path again — records the wipe due at once (the wipe itself is a later phase's). Refused, nothing done: a system component, the chrome and essential tiles (400), a tile holding other tiles, an offloaded one, a store on another filesystem than the holding area, a creation, delete, restore, backup or partition switch under way on it (409), no such tile (404).",
			nil, jsonBody("the delete", oapi{"tile": str("apps/x"), "confirm": str("apps/x"), "wipe": str("now"), "confirmWipe": str("apps/x")}, "tile", "confirm"),
			"{id, tile, state, wipesAt, wipeNow, unbound, moved, kept}"},
		{"GET", "/tiles/deleted", "Tiles", "Deleted tiles held until their wipe", reader,
			"Every record the caller may see, newest first: " + rec + ". An admin also gets unreadable: {id: why} for records this xbind can't read.",
			nil, nil, "{deleted: [record], unreadable?}"},
		{"GET", "/tiles/deleted/{id}", "Tiles", "One deleted tile's record", reader,
			"The record, with its journal: every step the delete took ({n, op, store, from?, to?, done, undone?}). 404 for one the caller may not see.",
			nil, nil, "record + {journal}"},
		{"POST", "/tiles/deleted/{id}/restore", "Tiles", "Restore a deleted tile in place", reader,
			"Every step undone newest first: its stores moved back, its rows put back, its jobs, registrations and deployment record read again, its names claimed; it comes back in the lifecycle state it had. Bindings and grants, both directions, are offered, not applied: each is re-applied through POST /bindings and POST /grants as the restorer, under their checks (offer.admin: entries only an admin puts back). 409 while the path, its names or a place of a store is taken (nothing restored; the record stays deleted, restoreError says why) or the record isn't deleted.",
			nil, nil, "{id, tile, restored, lifecycle, offer: {bindings, grants, admin?}, note}"},
	}
}
