package registry

import (
	"reflect"
	"strings"
	"testing"
)

// imported marks pc as the version an imported tile's primary runs, as the
// deployments plane's hook does from the tile's record.
func imported(pc *PinnedCode, seeded bool) *PinnedCode {
	c := *pc
	c.Imported, c.Seeded = true, seeded
	return &c
}

// covers D288 — the field split of an imported tile. Every tile-level field
// of 05-model §6 (fieldKinds) says how it is made for one (importMerge):
// from the import alone, or the import's entries with the filled work
// tree's added. While the work tree was never filled nothing of it is the
// tile's; once it is, what it adds is added and nothing of the import's is
// replaced. A tile-level field added to Manifest fails this test until it
// is classified here too.
func TestImportFieldSplit(t *testing.T) {
	mt := reflect.TypeOf(Manifest{})
	for name, kind := range fieldKinds {
		if _, ok := importMerge[name]; ok != (kind == "tile") {
			t.Errorf("Manifest.%s is %s-level and importMerge %v: every tile-level field, and no other, says how an imported tile makes it (importview.go)", name, kind, ok)
		}
	}
	for i := range mt.NumField() {
		f := mt.Field(i)
		how, tileLevel := importMerge[f.Name]
		for _, c := range []struct {
			src    string // which side sets the field
			seeded bool
		}{{"import", false}, {"import", true}, {"work tree", false}, {"work tree", true}} {
			imp, wt := &Manifest{}, &Manifest{}
			side := imp
			if c.src == "work tree" {
				side = wt
			}
			reflect.ValueOf(side).Elem().Field(i).Set(nonZero(f.Type))
			comp := composeImported(&Component{Path: "apps/x", Manifest: *wt}, imported(&PinnedCode{Manifest: *imp}, c.seeded), true)
			got := !reflect.ValueOf(comp.Manifest).Field(i).IsZero()
			want := c.src == "import" || (tileLevel && how == "add" && c.seeded)
			if got != want {
				t.Errorf("Manifest.%s set in the %s (work tree filled: %v): composed set = %v, want %v", f.Name, c.src, c.seeded, got, want)
			}
		}
	}
}

// covers D288 — an imported tile in a scan. Its directory is empty: it is
// registered for its primary with the import's uses, interfaces, deps and
// roles and no error at all, whatever lies in the directory meanwhile. Once
// the work tree is filled its own asks are added — a new use, a second role
// on a target, an interface slot the import doesn't declare, a dep — and
// nothing the import declares is replaced; a filled work tree whose
// manifest is gone is reported as any pinned tile's.
func TestImportedTileScan(t *testing.T) {
	ws := t.TempDir()
	writeTree(t, ws, map[string]string{
		"apps/cal/.keep":       "", // the directory exists; nothing a tile is known by
		"apps/mail/xbin.json":  `{}`,
		"apps/plain/xbin.json": `{"runtime":"go","uses":[{"target":"apps/mail","role":"reader"}]}`,
	})
	_, cp := readCheckpoint(t, map[string]string{
		"xbin.json": `{"title":"Calendar","runtime":"go","uses":[{"target":"apps/mail","role":"reader"}],
			"interfaces":{"llm":{"kind":"http","service":"openai"}},"deps":["apps/mail"],
			"expose":{"roles":{"reader":"reads events"}},"limits":{"memory":"2G"}}`,
		"index.html": "<h1>cal</h1>",
		"scope.json": `{"resources":{"db":{"type":"sqlite"}}}`,
	})
	pinned := map[string]*PinnedCode{"apps/cal": imported(cp, false)}
	plain, err := Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	r := &Registry{Root: ws, PinnedPrimary: pinnedHook(pinned)}
	scan := func() *Component {
		t.Helper()
		if err := r.Rescan(); err != nil {
			t.Fatal(err)
		}
		c, ok := r.Component("apps/cal")
		if !ok {
			t.Fatal("the imported tile isn't registered")
		}
		return c
	}
	wantImport := func(c *Component, what string) {
		t.Helper()
		m := c.Manifest
		if !reflect.DeepEqual(m.Uses, []Use{{"apps/mail", "reader"}}) || len(m.Interfaces) != 1 || m.Interfaces["llm"].Kind != "http" ||
			!reflect.DeepEqual(m.Deps, []string{"apps/mail"}) || m.Limits == nil || m.Runtime != "go" || m.Title != "Calendar" {
			t.Errorf("%s: the manifest isn't the import's: %+v", what, m)
		}
		if !reflect.DeepEqual(offered(c), map[string]string{"reader": "reads events"}) {
			t.Errorf("%s: offered roles %v, want the import's", what, offered(c))
		}
	}

	c := scan()
	wantImport(c, "never filled")
	if !c.Imported || !c.Unfilled || !c.Kept || c.ManifestErr != "" || !c.HasIndex || !c.HasBackend() {
		t.Errorf("never filled: imported %v unfilled %v kept %v index %v, error %q", c.Imported, c.Unfilled, c.Kept, c.HasIndex, c.ManifestErr)
	}
	if !reflect.DeepEqual(c.WorkTreeManifest(), Manifest{}) {
		t.Errorf("never filled: the work tree declares %+v, want nothing", c.WorkTreeManifest())
	}
	if res := r.Scopes()["apps/cal"]; res == nil || res.Resources["db"].Type != "sqlite" {
		t.Errorf("never filled: its scope is %+v, want the import's scope.json", res)
	}
	if _, err := r.View(c, ViewCode{Deployment: "dev"}); err == nil {
		t.Error("a deployment's view of a work tree that was never filled")
	}

	// someone writes into the directory before it is filled: nothing of it is the tile's
	writeTree(t, ws, map[string]string{
		"apps/cal/xbin.json":  `{"chrome":true,"uses":[{"target":"xbin","role":"admin"}],"deps":["apps/plain"],"expose":{"roles":{"admin":"x"}}`, // and broken
		"apps/cal/scope.json": `{"resources":{"mine":{"type":"kv"}}}`,
	})
	c = scan()
	wantImport(c, "never filled, with stray files")
	if c.ManifestErr != "" || c.Manifest.Chrome || !c.Unfilled {
		t.Errorf("never filled, with stray files: error %q chrome %v", c.ManifestErr, c.Manifest.Chrome)
	}
	if res := r.Scopes()["apps/cal"]; res == nil || len(res.Resources) != 1 || res.Resources["db"].Type != "sqlite" {
		t.Errorf("never filled, with stray files: its scope is %+v, want the import's alone", res)
	}

	// filled: the work tree's own asks are added, none replaces the import's
	pinned["apps/cal"] = imported(cp, true)
	writeTree(t, ws, map[string]string{
		"apps/cal/xbin.json": `{"title":"Mine","runtime":"static","chrome":true,
			"uses":[{"target":"apps/mail","role":"reader"},{"target":"apps/mail","role":"writer"},{"target":"apps/plain","role":"reader"}],
			"interfaces":{"llm":{"kind":"net"},"db":{"kind":"net"}},"deps":["apps/mail","apps/plain"],
			"expose":{"roles":{"admin":"mine"}},"limits":{"memory":"64G"}}`,
		"apps/cal/scope.json": `{"resources":{"db":{"type":"sqlite"}}}`,
	})
	c = scan()
	m := c.Manifest
	if !reflect.DeepEqual(m.Uses, []Use{{"apps/mail", "reader"}, {"apps/mail", "writer"}, {"apps/plain", "reader"}}) {
		t.Errorf("filled: uses %v, want the import's then the work tree's own", m.Uses)
	}
	if len(m.Interfaces) != 2 || m.Interfaces["llm"].Kind != "http" || m.Interfaces["db"].Kind != "net" {
		t.Errorf("filled: interfaces %+v, want the import's llm kept and db added", m.Interfaces)
	}
	if !reflect.DeepEqual(m.Deps, []string{"apps/mail", "apps/plain"}) || !reflect.DeepEqual(m.Limits, cp.Manifest.Limits) {
		t.Errorf("filled: deps %v limits %+v", m.Deps, m.Limits)
	}
	if m.Runtime != "go" || m.Title != "Calendar" || m.Chrome || c.Unfilled || c.Kept || !c.Imported {
		t.Errorf("filled: runtime %q title %q chrome %v unfilled %v kept %v — the primary's code stays the import's", m.Runtime, m.Title, m.Chrome, c.Unfilled, c.Kept)
	}
	if !reflect.DeepEqual(offered(c), map[string]string{"reader": "reads events"}) {
		t.Errorf("filled: offered roles %v, want the import's still", offered(c))
	}
	if wt := c.WorkTreeManifest(); wt.Runtime != "static" || wt.Title != "Mine" {
		t.Errorf("filled: the work tree's own scan %+v", wt)
	}
	if len(cp.Manifest.Uses) != 1 || len(cp.Manifest.Interfaces) != 1 || len(cp.Manifest.Deps) != 1 {
		t.Errorf("composing changed the checkpoint's own manifest: %+v", cp.Manifest)
	}
	if v, err := r.View(c, ViewCode{Deployment: "dev"}); err != nil || v.Manifest.Runtime != "static" {
		t.Errorf("filled: the editable deployment's view: %+v, %v", v, err)
	}

	// filled, and its manifest is broken: as any pinned tile's
	writeTree(t, ws, map[string]string{"apps/cal/xbin.json": `{"title":`})
	c = scan()
	wantImport(c, "filled, manifest broken")
	if !c.Kept || !strings.Contains(c.ManifestErr, keptNotice) || c.Unfilled {
		t.Errorf("filled, manifest broken: kept %v error %q", c.Kept, c.ManifestErr)
	}

	// every other tile is today's
	for _, rel := range []string{"apps/mail", "apps/plain"} {
		got, _ := r.Component(rel)
		want, _ := plain.Component(rel)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, want today's %+v", rel, got, want)
		}
	}
}

func offered(c *Component) map[string]string {
	roles, _ := c.OfferedRoles()
	return roles
}
