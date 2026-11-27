package server

// openapi_tilenames.go — the storage-name table's routes (internal/registry
// tilenames.go, docs/protocol/tiles.md §Tile names). endpoints() appends them.

func tileNamesEndpoints() []ep {
	const person = "a workspace admin in their own session, bx, the root token or the admin console they drive; never a tile's backend, terminal or agent"
	path := jsonBody("the tile path", oapi{"path": str("a tile path")}, "path")
	refused := "refused: [{path, key, holder?, others?, tilde?, message}] — the directories the last scan did not register for their names"
	return []ep{
		{"GET", "/tile-names", "Components", "The storage-name table", "admin",
			"xbind names a tile's vault, build, logs, terminal layer, run directory and archives after util.CompKey (its path's first 24 characters and a 32-bit hash) and its scope data after util.ScopeKey (\"/\" → \"~\"); each name has one owner path, sticky. " +
				"{" + refused + ", claims: {comp, scope}} — and with path=, path: {path, compKey, compHolder, scopeKey, scopeHolder}.",
			[]oapi{queryParam("path", "what the table says of one path's names", false)}, nil, "{refused, claims, path?}"},
		{"POST", "/tile-names/assign", "Components", "Give a path its names", person,
			"path owns its storage name (and, when a scope roots there, its scope data key), whoever held it: a refused directory there is registered at once (a '~' one too), the previous holder, if still there, is refused, and what the name's stores hold becomes path's. 400 for a path that is no tile path. " +
				"{path, from: {<key>: <previous holder or \"\">}, " + refused + "}.", nil, path, "{path, from, refused}"},
		{"POST", "/tile-names/release", "Components", "Drop a removed tile's names", person,
			"Every name path owns goes, so the next path to claim one inherits what its stores hold (vault, build, data): an admin's act once a removed tile's state is gone or meant for that path. 409 for a registered tile or a live scope. {path, released: [<key> | scope:<key>], " + refused + "}.",
			nil, path, "{path, released, refused}"},
	}
}
