package server

// openapi_tilenames.go — the storage-name table's routes (internal/registry
// tilenames.go, docs/protocol/tiles.md §Tile names). endpoints() appends them.

func tileNamesEndpoints() []ep {
	const person = "a workspace admin in their own session, bx, the root token or the admin console they drive; never a tile's backend, terminal or agent"
	path := jsonBody("the tile path", oapi{"path": str("a tile path"), "force": boolean()}, "path")
	refused := "refused: [{path, key, holder?, others?, tilde?, tooLong?, unexplained?, inside?, pending?, message}] — the directories the last scan keeps inert for their names"
	return []ep{
		{"GET", "/tile-names", "Components", "The storage-name table", "admin",
			"xbind names a tile's vault, build, logs, terminal layer, run directory and archives after util.CompKey (its path's first 24 characters and a 32-bit hash) and its scope data after util.ScopeKey (\"/\" → \"~\"); each name has one owner path while anything is left under it. " +
				"{" + refused + ", claims: {comp, scope, contested}, unexplained: [<path>] (state under a name no claim explains), unexplainedLayers (how many terminal layers no claim explains), aside: [{dir, path, time, moved, kept?, bytes, partial?}] (what creates moved aside, .xbin/aside), pending: [{path, why, since, unread?}] (directories no scan could read)} — and with path=, path: {path, compKey, compHolder, scopeKey, scopeHolder, contest}.",
			[]oapi{queryParam("path", "what the table says of one path's names", false)}, nil, "{refused, claims, path?}"},
		{"POST", "/tile-names/assign", "Components", "Give a path its names", person,
			"path owns its storage name (and, when a scope roots there, its scope data key), taken from its holder or from the paths contesting it: a directory kept inert there is registered at once (a '~' one too), the previous holder is refused, and what the names' stores hold becomes path's. While the holder is a registered tile or a live scope: 409 {error, moves} spelling out what would move, unless force. 400 for a path that is no tile path. " +
				"{path, moved (in words), moves: {compKey?, from?, fromLive?, contest?, scopeKey?, scopeFrom?, scopeFromLive?, stores}, " + refused + "}.", nil, path, "{path, moved, moves, refused}"},
		{"POST", "/tile-names/release", "Components", "Drop a removed tile's names", person,
			"Every name path owns goes, so the next tile a creation route makes there takes what its stores hold (vault, data; the runtime state is moved aside first) — a directory that appears under it while state is left stays inert: an admin's act once a removed tile's state is gone or meant for that tile. 409 for a registered tile or a live scope; a contested name is never released (an assignment settles it). {path, released: [<key> | scope:<key>], " + refused + "}.",
			nil, path, "{path, released, refused}"},
	}
}
