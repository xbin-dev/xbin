package registry

import (
	"reflect"
	"slices"
	"testing"
)

// covers D440 — a pinned tile's component carries the resources its own code
// uses beside the work tree's uses, and nothing of the kind for a tile that
// isn't pinned; NextScopes makes a tile's directory an empty scope that holds
// its data key, without moving its component or a tile below it, and the
// primary's view of a version with a scope.json is in it; an imported tile
// roots a scope when its version has a scope.json, whatever its filled
// folder lacks, where any other tile's work tree decides.
func TestScopeOfAStartingVersion(t *testing.T) {
	ws := t.TempDir()
	writeTree(t, ws, map[string]string{
		"apps/plain/xbin.json":   `{"runtime":"go","uses":[{"target":"res:apps/plain/x","role":"writer"}]}`,
		"apps/crm/xbin.json":     `{"runtime":"go"}`,
		"apps/crm/sub/xbin.json": `{"runtime":"go"}`,
		"apps/imp/xbin.json":     `{"runtime":"go"}`,
	})
	const scope = `{"resources":{"db":{"type":"sqlite"}}}`
	_, runs := readCheckpoint(t, map[string]string{"xbin.json": `{"runtime":"go","uses":[{"target":"res:apps/crm/db","role":"writer"},{"target":"apps/plain","role":"reader"}]}`})
	next, withScope := readCheckpoint(t, map[string]string{"xbin.json": `{"runtime":"go"}`, "scope.json": scope})
	pinned := map[string]*PinnedCode{"apps/crm": runs, "apps/imp": imported(withScope, true)}
	r, err := Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	var ahead []string
	r.PinnedPrimary, r.NextScopes = pinnedHook(pinned), func() []string { return ahead }
	comp := func(path string) *Component {
		t.Helper()
		if err := r.Rescan(); err != nil {
			t.Fatal(err)
		}
		c, ok := r.Component(path)
		if !ok {
			t.Fatalf("no tile %s", path)
		}
		return c
	}
	view := func(c *Component) string {
		t.Helper()
		v, err := r.View(c, ViewCode{Tree: "t-next", Root: next})
		if err != nil {
			t.Fatal(err)
		}
		return v.Scope
	}

	if c := comp("apps/crm"); !slices.Equal(c.CodeUses, []Use{{Target: "res:apps/crm/db", Role: "writer"}}) || len(c.Manifest.Uses) != 0 {
		t.Errorf("a pinned tile's code uses %v, the tile %v", c.CodeUses, c.Manifest.Uses)
	}
	if c := comp("apps/plain"); c.CodeUses != nil {
		t.Errorf("a tile that isn't pinned has code uses %v", c.CodeUses)
	}

	if c := comp("apps/crm"); r.HasScope("apps/crm") || view(c) != "" {
		t.Errorf("before: a scope %v, the version's view in %q", r.HasScope("apps/crm"), view(c))
	}
	ahead = []string{"apps/crm", "apps/gone"}
	c := comp("apps/crm")
	sub, _ := r.Component("apps/crm/sub")
	if sm := r.Scopes()["apps/crm"]; sm == nil || len(sm.Resources) != 0 || !r.HoldsScopeKey("apps/crm") || c.Scope != "" || sub.Scope != "" || view(c) != "apps/crm" {
		t.Errorf("told ahead: scope %+v, holds its key %v, component in %q, the tile below in %q, view in %q", sm, r.HoldsScopeKey("apps/crm"), c.Scope, sub.Scope, view(c))
	}
	if r.HasScope("apps/gone") {
		t.Error("a path without a tile became a scope")
	}
	ahead = nil
	if c := comp("apps/crm"); r.HasScope("apps/crm") || view(c) != "" {
		t.Errorf("afterwards: a scope %v, the version's view in %q", r.HasScope("apps/crm"), view(c))
	}
	// a plain tile's work tree says it is no scope, whatever its code has
	pinned["apps/crm"] = withScope
	if c := comp("apps/crm"); c.Scope != "" {
		t.Errorf("a pinned tile without a scope.json in its work tree is in %q", c.Scope)
	}

	if c := comp("apps/imp"); c.Kept || c.Scope != "apps/imp" || !reflect.DeepEqual(r.Scopes()["apps/imp"].Resources, withScope.Scope.Resources) {
		t.Errorf("a filled imported tile whose version alone has a scope.json: kept %v, in %q, declaring %+v", c.Kept, c.Scope, r.Scopes()["apps/imp"])
	}
}
