package broker

import (
	"slices"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/backup"
	"github.com/xbin-dev/xbin/internal/util"
)

// Fifth review F6: the admins' list of state no claim explains follows the
// acts that change it — a create that moved a removed tile's layer aside, a
// restore that claimed a path — not only the first scan and an admin's
// assign or release.
func TestUnexplainedFollowsCreatesAndRestores(t *testing.T) {
	b, _ := keysFixture(t)
	const gone, back = "apps/gone-tile", "apps/back-tile"
	layer := ".xbin/term/" + util.CompKey(gone)
	nsWrite(t, b.Reg.Root, map[string]string{layer + "/upper/x": "left", ".xbin/term/" + util.CompKey(back) + "/upper/y": "left"})
	b.Reg.RefreshUnexplained()
	has := func(s string) bool { return slices.Contains(b.Reg.UnexplainedState(), s) }
	if !has(layer) {
		t.Fatalf("premise: %v", b.Reg.UnexplainedState())
	}
	if w := call(t, b.apiCreate, auth.Principal{Owner: true}, "POST", "/create", `{"path":"`+gone+`"}`, nil); w.Code != 200 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	if has(layer) {
		t.Errorf("the layer the create moved aside is still listed: %v", b.Reg.UnexplainedState())
	}
	man := backup.Manifest{Component: back, Scope: back, ScopeRoot: true, Includes: []string{"source"}}
	if _, err := b.restore(back, safetyArchive(t, man, archiveEntry{"source/index.html", "<html/>"}), nil); err != nil {
		t.Fatal(err)
	}
	if has(".xbin/term/" + util.CompKey(back)) {
		t.Errorf("the restored tile's layer is still listed: %v", b.Reg.UnexplainedState())
	}
}

// Small (fifth review): /builtins/import of an unknown builtin at an
// explicit path answers what v0.3.79 did — 400, "no builtin tile".
func TestUnknownBuiltinAtAPathIs400(t *testing.T) {
	b, _ := inertFx(t)
	w := call(t, b.apiBuiltinsImport, auth.Principal{Owner: true}, "POST", "/builtins/import", `{"name":"nope","path":"apps/x"}`, nil)
	if w.Code != 400 || !strings.Contains(w.Body.String(), `no builtin tile \"nope\"`) {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}
