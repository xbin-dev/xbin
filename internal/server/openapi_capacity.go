package server

// openapi_capacity.go: how near the server is to its ends (boot
// capacity.go; docs/protocol/runtime.md §The server's figures). endpoints()
// appends it.

func capacityEndpoints() []ep {
	const figure = "{now, today: {high, at?}, days30: {high, at?}, limit?, near?}"
	return []ep{
		{"GET", "/capacity", "Runtime", "How near the server is to its ends", "admin",
			"Each figure as it is now, its highest value today and in thirty days (today included, a day of the server's own clock) with when that was (at: unix seconds; absent while it was never above 0), the limit where there is one, and near: true once now or the highest of the thirty days is at 80 % of it. " +
				"people: people's own instances of partitioned tiles that run at once (limit: the number an administrator set for the workspace; without one the memory they take limits them), with capsHit, how often there was no room for one (a start refused, put off or given the place of somebody's quiet instance, or a quiet one stopped because memory was short), today, in thirty days and the last (at). backends: running backends, those instances included. volumes: encrypted volumes mounted. " +
				"fuseMounts: FUSE mounts on the server, the volumes and other programs' (limit: mount_max in /etc/fuse.conf, 1000 where it isn't set; none where xbind runs as root). requests: calls sent on to tiles' backends in a minute, now the last whole one. memory: bytes the backends hold that the kernel can't take back (limit: the server's memory, or less where a cgroup caps xbind), with inUse, what everything on the server takes now. " +
				"since: when xbind began to keep the highs.",
			nil, nil, "{at, since?, people: {…" + figure + ", capsHit: {today, days30, at?}}, backends: " + figure + ", volumes, fuseMounts, requests, memory: {…" + figure + ", inUse}}"},
	}
}
