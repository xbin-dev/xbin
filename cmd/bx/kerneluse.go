package main

import "fmt"

// kernelUse is GET /kernel-use (docs/protocol/runtime.md): the tiles whose
// backends use a kernel interface that the next release refuses them.
type kernelUse struct {
	Watched bool   `json:"watched"`
	Why     string `json:"why"`
	Uses    []struct {
		Message   string `json:"message"`
		Last      string `json:"last"`
		Dismissed bool   `json:"dismissed"`
	} `json:"uses"`
}

// doctorKernelUse is a problem for each use nobody has said they know of, a
// note for the others, and a note where xbind can't see any: no line at all
// would read as "none". An older xbind has no such route: nothing.
func doctorKernelUse(warn func(string, ...any)) {
	var ku kernelUse
	if apiJSON("GET", "/api/xbin/kernel-use", nil, &ku) != nil {
		return
	}
	for _, u := range ku.Uses {
		day := u.Last[:min(len(u.Last), len("2026-12-30"))]
		if u.Dismissed {
			fmt.Printf("  - (dismissed) %s (last seen %s)\n", u.Message, day)
		} else {
			warn("%s (last seen %s)", u.Message, day)
		}
	}
	if !ku.Watched {
		fmt.Printf("  - whether a tile uses what the next release refuses backends can't be seen here: %s\n", ku.Why)
	}
}
