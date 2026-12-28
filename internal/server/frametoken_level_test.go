package server

import (
	"encoding/json"
	"regexp"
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
		if code, said := ask(hdr(auth.FrameTokenHeader, w.a.MintFrameToken("apps/a", "", frameTokenTTL))); code != 200 {
			t.Errorf("%s: the root token's page: %d %s", mode, code, said)
		}
	}
}
