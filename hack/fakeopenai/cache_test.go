package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// -cache: a request's size from its bytes; what it shares with a request
// seen before, from the start, in whole 64-token blocks; a change early in
// the system message leaves only what precedes it cached.
func TestPromptCacheEmulated(t *testing.T) {
	promptCache.Lock()
	promptCache.seen = nil
	promptCache.Unlock()
	sys := json.RawMessage(`{"role":"system","content":"` + strings.Repeat("rules ", 2000) + `"}`)
	tools := []json.RawMessage{json.RawMessage(`{"type":"function","function":{"name":"look"}}`)}
	user := json.RawMessage(`{"role":"user","content":"why?"}`)
	first := cacheRender([]json.RawMessage{sys}, tools, []json.RawMessage{user})
	in, cached := cacheSizes(first)
	if in != (len(first)+3)/4 || cached != 0 {
		t.Fatalf("the first request: %d in, %d cached", in, cached)
	}
	more := cacheRender([]json.RawMessage{sys}, tools, []json.RawMessage{user, json.RawMessage(`{"role":"assistant","content":"looking"}`)})
	in, cached = cacheSizes(more)
	if want := len(first) / 4 / cacheBlock * cacheBlock; cached != want || in <= cached {
		t.Fatalf("the next request: %d in, %d cached, want %d cached", in, cached, want)
	}
	early := cacheRender([]json.RawMessage{json.RawMessage(`{"role":"system","content":"other"}`)}, tools, []json.RawMessage{user})
	if _, cached = cacheSizes(early); cached != 0 {
		t.Fatalf("a request changed at its start: %d cached", cached)
	}
	if p := (plan{Prompt: 1200}).sized(true, func() []byte { return more }); p.Prompt != 1200 || p.Cached != 0 {
		t.Fatalf("a plan's own size: %+v", p)
	}
	if p := (plan{}).sized(false, func() []byte { return more }); p.Prompt != 0 || p.Cached != 0 {
		t.Fatalf("-cache off: %+v", p)
	}
	if u := (plan{Prompt: 900, Cached: 640}).chatUsage(nil); u.PromptTokensDetails == nil || u.PromptTokensDetails.CachedTokens != 640 || u.Usage().CachedTokens != 640 {
		t.Fatalf("the usage block: %+v", u)
	}
}
