package server

// openapi_several.go — what a picker of a session on several tiles reads
// (D441, internal/term/several.go): endpoints() appends it.

func severalEndpoints() []ep {
	return []ep{
		{"GET", "/term/sessions/tiles", "Agent sessions", "The tiles a session may have beside its own", "a person themselves, with terminal level on cwd's tile",
			"Every tile the caller can read but cwd's: whether a session of theirs may have it (can, else why), whether it may call cwd's (calls) or be called by it (calledBy), whether it is in the same folder (near), who else can change its code (others, account ids, its owner first) and whether the caller trusts it all the same (trusted). Those that call or are called first, then the folder's, then the rest by name. last: the tiles of the last session on several they started from cwd's, cwd's first.",
			[]oapi{queryParam("cwd", "the tile the session starts from", true)}, nil, "{tiles: [{tile, name, can, why?, calls?, calledBy?, near?, others?, trusted?}], last: [tile]}"},
	}
}
