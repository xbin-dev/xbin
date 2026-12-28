package server

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/users"
)

// A page left open renews its token only while its person may still open the
// tile, by their level at that moment: the renewal route refuses, and the
// tile's own document, fetched with the page's own token, holds none. The
// same for a session's token, and in every asset mode.
func TestFrameTokenRenewalAsksThePersonsLevel(t *testing.T) {
	for _, mode := range []string{TileAssetsLegacy, TileAssetsTokens} {
		w := newDepWS(t, mode)
		frame := w.frame("apps/a", "wes")
		shell := hdr("Authorization", "Bearer "+w.a.MintTerminal("apps/a", "tia"))
		ask := func(who reqOpt) (int, string) {
			rec := w.do("/api/xbin/frame-token?component=apps/a", who)
			var m map[string]string
			_ = json.Unmarshal(rec.Body.Bytes(), &m)
			return rec.Code, m["token"] + m["error"]
		}
		document := func(who reqOpt) bool {
			return regexp.MustCompile(`<meta name="xbin-frame-token" content="[^"]+"`).MatchString(w.do("/c/apps/a/", who).Body.String())
		}
		level := func(uid, lv string) {
			t.Helper()
			u, _ := w.st.Get(uid)
			u.Tiles = map[string]string{"apps/b": users.LevelTerminal}
			if lv != "" {
				u.Tiles["apps/a"] = lv
			}
			if _, err := w.st.Upsert(*u, ""); err != nil {
				t.Fatal(err)
			}
		}
		for _, who := range []struct {
			name, uid string
			cred      reqOpt
		}{{"wes's page", "wes", frame}, {"tia's session", "tia", shell}} {
			for _, step := range []struct {
				level string
				may   bool
			}{{users.LevelRead, true}, {"", false}, {users.LevelRead, true}} {
				level(who.uid, step.level)
				code, said := ask(who.cred)
				if step.may != (code == 200) || !step.may && (code != 403 || said != "your access to apps/a ended") {
					t.Errorf("%s: %s with level %q: %d %s", mode, who.name, step.level, code, said)
				}
				if got := document(who.cred); got != step.may {
					t.Errorf("%s: %s with level %q: a token in the tile's own document: %v", mode, who.name, step.level, got)
				}
			}
		}
		// the root token's page has no person whose level could end
		if code, said := ask(w.frame("apps/a", "")); code != 200 {
			t.Errorf("%s: the root token's page: %d %s", mode, code, said)
		}
		// what a session minted before it was bound to it (an xbind up to v0.3.110)
		// is bound to the account alone; that session is over, and it renews nothing
		if code, said := ask(hdr(auth.FrameTokenHeader, w.a.MintFrameToken("apps/a", "wes", frameTokenTTL))); code != 401 || said != "the session this page was opened in is over" {
			t.Errorf("%s: a session's page from before: %d %s", mode, code, said)
		}
	}
}

// The shell is every signed-in person's page, whatever levels they have: one
// they opened while they could read everything goes on renewing after their
// levels are narrowed. (Refused, each xbin.fetch in it was a 401 a quarter of
// an hour later, and a layout saved then was lost.)
func TestTheShellRenewsWhateverItsPersonsLevels(t *testing.T) {
	w := newDepWS(t, TileAssetsLegacy)
	level := func(tiles map[string]string) {
		t.Helper()
		u, _ := w.st.Get("wes")
		u.Tiles = tiles
		if _, err := w.st.Upsert(*u, ""); err != nil {
			t.Fatal(err)
		}
	}
	level(map[string]string{"*": users.LevelRead})
	shell, tile := w.frame("root", "wes"), w.frame("apps/b", "wes")
	level(map[string]string{"apps/a": users.LevelRead})
	if rec := w.do("/api/xbin/frame-token?component=root", shell); rec.Code != 200 {
		t.Errorf("the shell: %d %s", rec.Code, rec.Body)
	}
	if rec := w.do("/api/xbin/frame-token?component=apps/b", tile); rec.Code != 403 {
		t.Errorf("a tile they lost: %d %s", rec.Code, rec.Body)
	}
}

// An xbin.window sub-path is its tile's, for the page's own renewal and for
// its person's login alike: a pattern that reaches the sub-path doesn't stand
// against the tile's own "none". The refusal names the tile, or the path
// where no tile is registered yet.
func TestFrameTokenOfASubPathAsksTheTile(t *testing.T) {
	w := newDepWS(t, TileAssetsLegacy)
	window, fresh := w.frame("apps/a/editor", "wes"), w.frame("apps/new", "wes")
	login := w.session("wes")
	u, _ := w.st.Get("wes")
	for _, step := range []struct {
		tiles map[string]string
		want  int
	}{
		{map[string]string{"apps/*": users.LevelWrite}, 200},
		{map[string]string{"apps/*": users.LevelWrite, "apps/a": users.LevelNone}, 403},
		{map[string]string{"apps/a": users.LevelRead}, 200},
	} {
		u.Tiles = step.tiles
		if _, err := w.st.Upsert(*u, ""); err != nil {
			t.Fatal(err)
		}
		for name, who := range map[string]reqOpt{"the window's page": window, "their login": login} {
			if rec := w.do("/api/xbin/frame-token?component=apps/a/editor", who); rec.Code != step.want {
				t.Errorf("%v: %s: %d %s, want %d", step.tiles, name, rec.Code, rec.Body, step.want)
			}
		}
	}
	if rec := w.do("/api/xbin/frame-token?component=apps/new", fresh); rec.Code != 403 || !strings.Contains(rec.Body.String(), "your access to apps/new ended") {
		t.Errorf("a tile not registered yet: %d %s", rec.Code, rec.Body)
	}
}
