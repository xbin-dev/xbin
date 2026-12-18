package main

// cache.go — -cache: a provider's prompt cache, emulated, so that a
// rehearsal's cache table (hack/trace-cache-table.mjs) reads as a real
// provider's would: a request's prompt tokens are its rendered bytes / 4,
// its cached tokens the longest prefix it shares with a request seen
// before, in whole blocks of 64 tokens (DeepSeek's unit). It is rendered
// in the order a chat template that writes the tools into the system
// prompt reads a request — the system message, the tools, then the
// conversation (DeepSeek's: the first real conversation's cached counts
// matched it). A plan that names its own prompt size keeps it.

import (
	"encoding/json"
	"sync"
)

// cacheBlock is the provider's unit of cached tokens.
const cacheBlock = 64

// promptCache is the renders of the requests seen, newest last.
var promptCache struct {
	sync.Mutex
	seen [][]byte
}

// cacheRender is a request in the provider's order: the system parts,
// the tools, the rest — each as it came.
func cacheRender(system []json.RawMessage, tools []json.RawMessage, rest []json.RawMessage) []byte {
	var b []byte
	for _, part := range [][]json.RawMessage{system, tools, rest} {
		for _, p := range part {
			b = append(append(b, p...), '\n')
		}
	}
	return b
}

// cacheSizes is a render's prompt tokens and how many of them a provider
// would read from its cache; it remembers the render.
func cacheSizes(render []byte) (in, cached int) {
	promptCache.Lock()
	defer promptCache.Unlock()
	best := 0
	for _, s := range promptCache.seen {
		n := 0
		for n < len(s) && n < len(render) && s[n] == render[n] {
			n++
		}
		best = max(best, n)
	}
	promptCache.seen = append(promptCache.seen, render)
	if len(promptCache.seen) > 256 {
		promptCache.seen = promptCache.seen[1:]
	}
	in = max(1, (len(render)+3)/4)
	return in, min(best/4/cacheBlock*cacheBlock, in)
}

// sized is p with the request's sizes when -cache is on and p names none.
func (p plan) sized(on bool, render func() []byte) plan {
	if on && p.Prompt == 0 {
		p.Prompt, p.Cached = cacheSizes(render())
	}
	return p
}
