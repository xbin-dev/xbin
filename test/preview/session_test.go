//go:build linux && integration

package preview

import (
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/test/xbindtest"
)

// Where agents run bx preview: in a session's sandbox, standing in a tile.
// The link says which of the session's tiles it is, each opens with its
// query, and what is left of it lies in the sandbox's temp directory, not in
// the tile. (A session on several tiles has xbind's own bx; one on one tile
// has the base image's.)
func TestPreviewFromASession(t *testing.T) {
	e := start(t, "session", nil)
	e.d.AddUser(t, "tess", "tess-password-1", "user", map[string]string{"apps/pv": "terminal", "apps/pv2": "terminal"}, map[string]any{"termNet": true, "termApi": true})
	tess := xbindtest.H("Authorization", "Bearer "+e.d.Login(t, "tess", "tess-password-1"))
	out, _ := e.d.RunInSession(t, "apps/pv&tiles=apps/pv2",
		`bx preview '/c/apps/pv2/?track=7' --text; cd ../pv2 && bx preview '?track=8' --text; echo "LEFT [$(ls *.png 2>/dev/null; git status --short; cd ../pv; ls *.png 2>/dev/null; git status --short)]"; `+
			`bx logs 2>&1 | sed 's/^/PV2-LOG /'; bx -t apps/pv logs 2>&1 | sed 's/^/PV-LOG /'`, tess)
	out = strings.ReplaceAll(out, "\r", "")
	for _, want := range []string{
		"/tmp/bx-preview-apps-pv2-", "/c/apps/pv2/?track=7\n", "query: [?track=7]", "/c/apps/pv2/?track=8\n", "query: [?track=8]", "Preview probe PV2", "LEFT []",
		"PV2-LOG bx: no logs yet", "PV-LOG bx: no logs yet", // (no backend; asked for each all the same)
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "usage: bx logs") || strings.Count(out, " 0 page errors") != 2 {
		t.Errorf("the session read\n%s", out)
	}
}
