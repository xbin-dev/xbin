package llm

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
)

// covers D287 — a person's call that names a tile (X-XBin-LLM-Tile, the
// tile window's assistant): admitted with terminal level on the tile while
// agent sessions are offered the connector, whatever the people switch
// says; then metered to the person and the tile and held to the tile's
// model rules, its model list too. A header that doesn't admit changes
// nothing — the people switch decides, and the call is the person's
// alone, never metered to the tile it named.
func TestPersonCallForATile(t *testing.T) {
	r := newRig(t, "")
	up := newUpstream(t)
	r.addUpstream("main", up, map[string]any{"models": []string{"gpt-5", "big-1"}})
	terminal := map[string]map[string]bool{"bob": {"apps/code": true}}
	var asked []string
	r.s.opt.PersonTile = func(p auth.Principal, tile string) bool {
		asked = append(asked, p.UserID+"@"+tile)
		return p.Component == "" && terminal[p.UserID][tile]
	}
	r.s.opt.Policy = func(c Caller, u UpstreamInfo, model string) error {
		if c.Component == "apps/code" && model != "gpt-5" {
			return errors.New("apps/code's org allows gpt-5 only")
		}
		return nil
	}
	call := func(p auth.Principal, tile, method, path string, body any, key string) answer {
		t.Helper()
		req := r.req(p, method, path, body)
		if tile != "" {
			req.Header.Set(TileHeader, tile)
		}
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		rec := httptest.NewRecorder()
		r.mux.ServeHTTP(rec, req)
		return answer{rec.Code, rec.Header(), rec.Body.Bytes()}
	}
	metered := func(user, comp string) int64 {
		var n int64
		for _, row := range r.usageRows("") {
			if row.User == user && row.Component == comp {
				n += row.Requests
			}
		}
		return n
	}
	bob := pUser("bob")
	chat := chatBody("main/gpt-5", false)

	// the people switch is "admins" (the default): bob's own call is refused …
	if a := call(bob, "", "POST", "/llm/v1/chat/completions", chat, ""); a.code != 403 || a.errCode(t) != "xbin_llm_people_off" {
		t.Fatalf("bob without the header: %d %s", a.code, a.body)
	}
	// … and admitted for the tile he has a terminal on, metered to both
	if a := call(bob, "apps/code", "POST", "/llm/v1/chat/completions", chat, ""); a.code != 200 {
		t.Fatalf("bob for apps/code: %d %s", a.code, a.body)
	}
	if metered("bob", "apps/code") != 1 {
		t.Errorf("not metered to bob and apps/code: %+v", r.usageRows(""))
	}
	// the tile's model rule holds, on calls and on the list
	if a := call(bob, "apps/code", "POST", "/llm/v1/chat/completions", chatBody("main/big-1", false), ""); a.code != 403 || a.errCode(t) != "xbin_llm_policy" {
		t.Errorf("a model the tile's org doesn't allow: %d %s", a.code, a.body)
	}
	list := call(bob, "apps/code", "GET", "/llm/v1/models", nil, "")
	if list.code != 200 || !strings.Contains(string(list.body), `"main/gpt-5"`) || strings.Contains(string(list.body), `"main/big-1"`) {
		t.Errorf("the list for apps/code: %d %s", list.code, list.body)
	}
	// the status says so
	st := call(bob, "apps/code", "GET", "/llm", nil, "").json(t)
	if st["callable"] != true || st["component"] != "apps/code" || st["user"] != "bob" {
		t.Errorf("status for apps/code: %v", st)
	}

	// a tile he has no terminal on: the people switch decides, unchanged
	before := up.calls()
	a := call(bob, "apps/other", "POST", "/llm/v1/chat/completions", chat, "")
	if a.code != 403 || a.errCode(t) != "xbin_llm_people_off" || !strings.Contains(string(a.body), "need terminal level on it") {
		t.Errorf("bob for apps/other: %d %s", a.code, a.body)
	}
	if up.calls() != before {
		t.Error("a refused call reached the upstream")
	}
	r.must(200, pOwner, "PUT", "/llm/config", map[string]any{"people": "everyone"})
	if a := call(bob, "apps/other", "POST", "/llm/v1/chat/completions", chat, ""); a.code != 200 {
		t.Fatalf("bob for apps/other, switch everyone: %d %s", a.code, a.body)
	}
	if metered("bob", "apps/other") != 0 || metered("bob", "") != 1 {
		t.Errorf("a call the header didn't admit was metered to the tile: %+v", r.usageRows(""))
	}
	// …and not held to a tile's rules it didn't name
	if a := call(bob, "apps/other", "POST", "/llm/v1/chat/completions", chatBody("main/big-1", false), ""); a.code != 200 {
		t.Errorf("the person's own call is held to no tile's rule: %d %s", a.code, a.body)
	}

	// the switch for agent sessions off: the header admits nothing
	r.must(200, pOwner, "PUT", "/llm/config", map[string]any{"people": "admins", "sessions": map[string]any{"agents": false}})
	a = call(bob, "apps/code", "POST", "/llm/v1/chat/completions", chat, "")
	if a.code != 403 || a.errCode(t) != "xbin_llm_people_off" || !strings.Contains(string(a.body), "agents=on") {
		t.Errorf("bob for apps/code, agent sessions off: %d %s", a.code, a.body)
	}
	r.must(200, pOwner, "PUT", "/llm/config", map[string]any{"sessions": map[string]any{"agents": true}})

	// the header is a person's alone: a component's call, and a key's, are
	// what they were — the tile isn't even asked about
	asked = nil
	if a := call(pFrame("apps/code", "bob"), "apps/code", "POST", "/llm/v1/chat/completions", chat, ""); a.code != 403 || a.errCode(t) != "xbin_llm_not_bound" {
		t.Errorf("the tile's frame with the header: %d %s", a.code, a.body)
	}
	key, _, _ := r.keys.Mint(KeyGrant{User: "kim", Component: "apps/kim"}, time.Hour)
	if a := call(auth.Principal{Via: "llm", UserID: "kim"}, "apps/code", "POST", "/llm/v1/chat/completions", chat, key); a.code != 200 {
		t.Errorf("an LLM key with the header: %d %s", a.code, a.body)
	}
	if metered("kim", "apps/kim") != 1 || metered("kim", "apps/code") != 0 {
		t.Errorf("a key's call moved to the header's tile: %+v", r.usageRows(""))
	}
	if len(asked) != 0 {
		t.Errorf("PersonTile asked for a component's or a key's call: %v", asked)
	}
	// a path past any tile's length is no tile's
	if a := call(bob, strings.Repeat("a/", 600), "POST", "/llm/v1/chat/completions", chat, ""); a.code != 403 {
		t.Errorf("a header past its bound: %d %s", a.code, a.body)
	}
	if a := call(bob, "", "POST", "/llm/v1/chat/completions", chat, ""); a.code != http.StatusForbidden {
		t.Errorf("bob without the header again: %d", a.code)
	}
}
