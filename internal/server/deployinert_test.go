package server

import (
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/util"
)

// Fifth review F5: a deployment URL that follows the work tree never serves
// an inert directory inside its tile — /c/<tile>+<primary>/<inert>/… is the
// 404 that /c/<tile>/<inert>/… is (the qualified split asked Resolve, which
// answers "none" inside an inert entry, and the static plane's InertAt saw
// the qualified string).
func TestQualifiedURLIntoAnInertDirectory(t *testing.T) {
	for _, mode := range []string{TileAssetsLegacy, TileAssetsTokens, TileAssetsOrigins} {
		t.Run(mode, func(t *testing.T) { qualifiedIntoInert(t, mode) })
	}
}

func qualifiedIntoInert(t *testing.T, mode string) {
	w := newDepWS(t, mode)
	wes := w.session("wes")
	const inert = "apps/a/subpage" // new, with a removed tile's vault under its name: inert (S3)
	writeWS(t, w.root, map[string]string{
		"data/vault/" + util.CompKey(inert) + ".json": `{"K":"v"}`,
		inert + "/index.html":                         "<html>the inert directory's page</html>",
		inert + "/notes.txt":                          "the inert directory's notes",
	})
	w.rescan()
	if _, ok := w.s.Reg.NameRefusalOf(inert); !ok {
		t.Fatal("premise: not inert")
	}
	for _, url := range []string{"/c/apps/a/subpage/notes.txt", "/c/apps/a+main/subpage/notes.txt", "/c/apps/a+main/subpage/", "/c/apps/a+dev/subpage/notes.txt"} {
		rec := w.do(url, wes)
		if rec.Code != 404 || strings.Contains(rec.Body.String(), "the inert directory's") {
			t.Errorf("%s: %d %.120q", url, rec.Code, rec.Body.String())
		}
	}
}
