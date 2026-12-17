package registry

import (
	"encoding/json"
	"strings"
	"testing"
)

// covers D348 D349 — the manifest's "mobile" key: what is usable is
// resolved at scan time (the card entry against the tile's code, sizes in
// bounds, routes and files clean), and every bad part is left out and said
// in the problem — never a manifest error, never a broken tile.
func TestMobileKey(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"apps/good/xbin.json": `{"mobile": {"screen": "./native/card.js",
			"card": {"span": 2, "rows": 3, "min": {"span": 2, "rows": 2}, "max": {"span": 4, "rows": "auto"}},
			"screens": [{"route": "orders", "title": "Orders", "icon": "list"}, {"route": "#c=42", "title": " Chat "}],
			"files": ["./native/", "model/fmt.js", "native/"], "future": 1}}`,
		"apps/good/native.js":         `export {}`,
		"apps/good/native/card.js":    `export {}`,
		"apps/notobj/xbin.json":       `{"mobile": "card.js"}`,
		"apps/notobj/native.js":       `export {}`,
		"apps/nonative/xbin.json":     `{"mobile": {"screen": "card.js", "card": {"span": 4, "rows": 2}}}`,
		"apps/nonative/card.js":       `export {}`,
		"apps/nonative/index.html":    `<p>web</p>`,
		"apps/noruntime/xbin.json":    `{"mobile": {"card": {"span": 2, "rows": 2}, "screens": [{"route": "a", "title": "A"}], "files": ["x.js"]}}`,
		"apps/noruntime/index.html":   `<p>web</p>`,
		"apps/missing/xbin.json":      `{"mobile": {"screen": "card.js"}}`,
		"apps/missing/native.js":      `export {}`,
		"apps/badscreen/xbin.json":    `{"mobile": {"screen": "../x/card.js"}}`,
		"apps/badscreen/native.js":    `export {}`,
		"apps/notmod/xbin.json":       `{"mobile": {"screen": "card.json"}}`,
		"apps/notmod/native.js":       `export {}`,
		"apps/backend/xbin.json":      `{"runtime": "node", "entry": "./card.js", "mobile": {"screen": "card.js"}}`,
		"apps/backend/native.js":      `export {}`,
		"apps/backend/card.js":        `require('http')`,
		"apps/bigcard/xbin.json":      `{"mobile": {"card": {"span": 13, "rows": 3}}}`,
		"apps/bigcard/native.js":      `export {}`,
		"apps/rows/xbin.json":         `{"mobile": {"card": {"span": 2, "rows": 9}}}`,
		"apps/rows/native.js":         `export {}`,
		"apps/minmax/xbin.json":       `{"mobile": {"card": {"span": 2, "rows": 3, "min": {"span": 3, "rows": 1}}}}`,
		"apps/minmax/native.js":       `export {}`,
		"apps/screens/xbin.json":      `{"mobile": {"screens": [{"route": "a b", "title": "x"}, {"route": "ok", "title": ""}, {"route": "ok", "title": "Ok"}, {"route": "ok", "title": "Again"}, {"route": "i", "title": "I", "icon": "Bad Icon"}, 5]}}`,
		"apps/screens/native.js":      `export {}`,
		"apps/files/xbin.json":        `{"mobile": {"files": ["/abs.js", "../up.js", ".hidden/x.js", "node_modules/", "lib/node_modules/x.js", "./", "", "ok.js", "a\\b.js"]}}`,
		"apps/files/native.js":        `export {}`,
		"apps/filesnotlist/xbin.json": `{"mobile": {"files": "native/"}}`,
		"apps/filesnotlist/native.js": `export {}`,
	})
	reg, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	get := func(p string) *Component {
		c, ok := reg.Component(p)
		if !ok {
			t.Fatalf("%s not registered", p)
		}
		if c.ManifestErr != "" {
			t.Errorf("%s: a manifest error %q — the mobile key must never be one", p, c.ManifestErr)
		}
		return c
	}

	g := get("apps/good").Mobile
	if g == nil || g.Screen != "native/card.js" || g.Problem != "" {
		t.Fatalf("good: %+v", g)
	}
	if g.Card == nil || g.Card.Span != 2 || g.Card.Rows != 3 || g.Card.Max.Rows != 0 || g.Card.Min.Rows != 2 {
		t.Errorf("good card: %+v", g.Card)
	}
	if len(g.Screens) != 2 || g.Screens[1].Route != "c=42" || g.Screens[1].Title != "Chat" {
		t.Errorf("good screens: %+v", g.Screens)
	}
	if strings.Join(g.Files, ",") != "native/,model/fmt.js" {
		t.Errorf("good files: %v", g.Files)
	}
	if j, _ := json.Marshal(g.Card); string(j) != `{"span":2,"rows":3,"min":{"span":2,"rows":2},"max":{"span":4,"rows":"auto"}}` {
		t.Errorf("card JSON: %s", j)
	}
	if c := get("apps/good"); c.Native != "native.js" {
		t.Errorf("good: the native entry is %q", c.Native)
	}

	for _, tc := range []struct{ comp, problem string }{
		{"apps/notobj", `"mobile" must be an object`},
		{"apps/noruntime", "need a runtime"},
		{"apps/missing", `mobile.screen "card.js": no such file`},
		{"apps/badscreen", `mobile.screen "../x/card.js"`},
		{"apps/notmod", "must be a .js or .mjs module"},
		{"apps/backend", "is the backend entry"},
		{"apps/bigcard", "span must be 1–12"},
		{"apps/rows", `rows must be 1–8 or "auto"`},
		{"apps/minmax", "within min and max"},
		{"apps/screens", `route "a b"`},
		{"apps/screens", "title must be 1–64"},
		{"apps/screens", `route "ok" twice`},
		{"apps/screens", `icon "Bad Icon"`},
		{"apps/screens", "mobile.screens[5]"},
		{"apps/files", `"/abs.js": must be a path relative`},
		{"apps/files", `"../up.js": segment ".."`},
		{"apps/files", `".hidden/x.js": segment ".hidden"`},
		{"apps/files", "node_modules is never part of a pack"},
		{"apps/files", "the whole tile is not a pack root"},
		{"apps/files", `"": empty path`},
		{"apps/files", `"a\\b.js": must be a path relative`},
		{"apps/filesnotlist", "mobile.files must be a list"},
	} {
		m := get(tc.comp).Mobile
		if m == nil || !strings.Contains(m.Problem, tc.problem) {
			t.Errorf("%s: problem %q, want it to say %q", tc.comp, m.Problem, tc.problem)
		}
	}
	// D350's second round: a card entry needs no native entry — the tile's UI
	// is its web page, its card runs the card entry alone
	if c := get("apps/nonative"); c.Mobile.Card == nil || c.Mobile.Card.Span != 4 || c.Mobile.Screen != "card.js" || c.Mobile.Problem != "" || !c.CardOnly() || c.Native != "" {
		t.Errorf("a tile with a card entry and no native code keeps its card: %+v (card only %v)", c.Mobile, c.CardOnly())
	}
	if c := get("apps/noruntime"); c.Mobile.Card == nil || len(c.Mobile.Screens) != 0 || len(c.Mobile.Files) != 0 || c.CardOnly() {
		t.Errorf("without any runtime, only the card size applies: %+v", c.Mobile)
	}
	if get("apps/good").CardOnly() {
		t.Error("a tile with a native entry is no card-only tile")
	}
	if m := get("apps/screens").Mobile; len(m.Screens) != 1 || m.Screens[0].Title != "Ok" {
		t.Errorf("the usable screens are kept: %+v", m.Screens)
	}
	if m := get("apps/files").Mobile; strings.Join(m.Files, ",") != "ok.js" {
		t.Errorf("the usable files are kept: %v", m.Files)
	}
	if m := get("apps/bigcard").Mobile; m.Card != nil {
		t.Errorf("a bad card is dropped: %+v", m.Card)
	}
}

// covers D349 — the card entry is native-only: editing it reloads views
// without restarting the backend (a declared entry, like "native"); the
// modules it imports and mobile.files still restart.
func TestMobileScreenNativeOnly(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"apps/a/xbin.json":      `{"runtime": "node", "mobile": {"screen": "./card.js", "files": ["shared/"]}}`,
		"apps/a/native.js":      `export {}`,
		"apps/a/card.js":        `export {}`,
		"apps/a/shared/x.js":    `export {}`,
		"apps/nonat/xbin.json":  `{"native": false, "mobile": {"screen": "./card.js"}}`,
		"apps/nonat/card.js":    `export {}`,
		"apps/nonat/index.html": `<p/>`,
	})
	reg, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := reg.Component("apps/a")
	if !a.NativeOnlyChange("card.js") || !a.NativeOnlyChange("./card.js") {
		t.Error("the card entry restarts the backend")
	}
	if a.NativeOnlyChange("shared/x.js") || a.NativeOnlyChange("native.js") {
		// native.js: the undeclared convention under node — today's rule
		t.Error("a shared file or the undeclared node convention is native-only")
	}
	n, _ := reg.Component("apps/nonat")
	if n.NativeOnlyChange("card.js") {
		t.Error("a card entry of a tile with no native entry is native-only")
	}
}

// covers D349 — "mobile" is the running code's (a deployment-level field):
// a pinned primary takes its checkpoint's card, the work tree's waits.
func TestMobilePinned(t *testing.T) {
	root, pc := readCheckpoint(t, map[string]string{
		"xbin.json": `{"mobile": {"screen": "card.js", "card": {"span": 3, "rows": 2}}}`,
		"native.js": `export {}`,
		"card.js":   `export {}`,
	})
	_ = root
	if pc.Mobile == nil || pc.Mobile.Screen != "card.js" || pc.Mobile.Card.Span != 3 {
		t.Fatalf("checkpoint mobile: %+v", pc.Mobile)
	}
}
