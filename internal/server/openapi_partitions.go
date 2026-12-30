package server

// openapi_partitions.go — the routes of partitioned tiles
// (plans/partitions 06 §6, docs/partitions.md). endpoints() appends them.

func partitionEndpoints() []ep {
	return []ep{
		{"POST", "/partitions/limits", "Partitions", "Set the limits of people's partitions", "admin; a tile manager may lower their own tile's",
			"{tile?, maxRunning?, partitionBytes?}. Without tile: the workspace's cap on people's partition instances running at once (maxRunning; admin only). With tile: its per-tile running cap and each person's partition's byte ceiling — an admin's values, or a tile manager's, which hold beside them and only lower (with their own session, app or device; above the admin's value: 403). 0 clears a value. Without an admin's number the memory they take limits how many run (docs/partitions.md, Limits): byMemory is true then, and maxRunning is how many could run at once as things are now. atMost is the number that was set, if one is. fits says that whatever number is set; running, takesBytes, budgetBytes and eachBytes are what they are and take now (the workspace's: admins only). Without a ceiling the tile's per-namespace one holds. Kept in data/partition-limits.json; takes effect at the next start. The tile's own credentials: 403; an unknown tile: 404. Audited.",
			nil, jsonBody("the limits", oapi{"tile": str("tile path; absent = the workspace"), "maxRunning": integer(), "partitionBytes": integer()}), "{tile?, limits?: {maxRunning, byMemory, atMost?, running, fits, takesBytes, budgetBytes, eachBytes, partitionBytes}, workspace: {maxRunning, byMemory, atMost?, running?, fits?, takesBytes?, budgetBytes?}, defaults: {maxRunning, workspaceMaxRunning}}"},
	}
}

// joinEndpoints is endpoints()'s tail: the sandbox and partition lists in
// order (one call, so each pack adds its list without re-nesting appends).
func joinEndpoints(lists ...[]ep) []ep {
	var out []ep
	for _, l := range lists {
		out = append(out, l...)
	}
	return out
}
