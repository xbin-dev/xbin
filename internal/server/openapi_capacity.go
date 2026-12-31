package server

// openapi_capacity.go: how near the server is to its ends (boot
// capacity.go; docs/protocol/runtime.md §The server's figures). endpoints()
// appends it.

func capacityEndpoints() []ep {
	const figure = "{now, days30: {high, at?}, limit?}"
	return []ep{
		{"GET", "/capacity", "Runtime", "How near the server is to its ends", "admin",
			"Each figure as it is now, its highest value in thirty days (today included, a day of the server's own clock) with when that was (at: unix seconds; absent while it was never above 0), and the limit where there is one. " +
				"people: people's own instances of partitioned tiles that run at once (limit: the number an administrator set for the workspace; without one the memory they take limits them), with capsHit, how often in thirty days there was no room for one (each start refused or put off, each quiet instance stopped for somebody's start or because memory was short), and when the last was (at). volumes: encrypted volumes mounted. " +
				"fuseMounts: FUSE mounts on the server, the volumes and other programs' (limit: mount_max in /etc/fuse.conf, 1000 where it isn't set; none where xbind runs as root). requests: calls sent on to tiles' backends in a minute, now the last whole one. memory: bytes the backends hold that the kernel can't take back (limit: the server's memory, or less where a cgroup caps xbind), with inUse, what everything on the server takes now.",
			nil, nil, "{at, people: {…" + figure + ", capsHit: {days30, at?}}, volumes: " + figure + ", fuseMounts, requests, memory: {…" + figure + ", inUse}}"},
	}
}
