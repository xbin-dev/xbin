package nativepack

import (
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"
)

// repoRoot is the repository's root (this file is internal/nativepack/…).
func repoRoot(t *testing.T) string {
	_, f, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(f), "..", "..")
}

// docModules are the /vendor/ modules every runtime document loads itself.
var docModules = []string{"xbin-client.js", "xb-native.js"}

// wsImports is the import map a new workspace's xbin.json carries.
var wsImports = map[string]string{"lit": "/vendor/lit-all.min.js"}

func buildDir(t *testing.T, dir, tile string, in Input) (*Manifest, *DirSource) {
	t.Helper()
	src := &DirSource{Dir: dir, Web: os.DirFS(filepath.Join(repoRoot(t), "web"))}
	if in.Base == "" {
		in.Base = "/c/" + tile + "/"
	}
	if in.Imports == nil {
		in.Imports = wsImports
	}
	if in.DocModules == nil {
		in.DocModules = docModules
	}
	m, err := Build(src, in)
	if err != nil {
		t.Fatal(err)
	}
	return m, src
}

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func sizeKB(files map[string]File) int64 {
	var n int64
	for _, f := range files {
		n += f.Size
	}
	return n / 1024
}

// covers D349 — the scanner on the largest real native tile, the agent
// template (its entry native.js picks native/main.js or native/ws.js with
// literal import()s). The study's count (findings §0: 104 tile files,
// 1097 KB, 13 /vendor/ modules, 274 KB for native.js → native/main.js) is
// reproduced or the difference explained in the log; the pack must at least
// hold both views' entries, the model they share, and xb-native.js's graph.
func TestBuildAgentTemplate(t *testing.T) {
	dir := filepath.Join(repoRoot(t), "builtin-templates", "agent")
	m, src := buildDir(t, dir, "apps/agent", Input{Entry: "native.js"})
	for _, must := range []string{"native.js", "native/main.js", "native/ws.js", "native/ws-start.js", "model/mode.js"} {
		if _, ok := m.Files[must]; !ok {
			t.Errorf("pack lacks %s", must)
		}
	}
	for _, must := range []string{"/vendor/xb-native.js", "/vendor/xbin-client.js", "/vendor/xb/rt-runtime.js", "/vendor/xb/vocab.js"} {
		if _, ok := m.Vendor[must]; !ok {
			t.Errorf("pack lacks %s", must)
		}
	}
	if int(src.Opens.Load()) != len(m.Files)+countSkippedOpens(m) {
		t.Errorf("opened %d files for a pack of %d (+%d skipped after opening)", src.Opens.Load(), len(m.Files), countSkippedOpens(m))
	}
	var vendorNames []string
	for k := range m.Vendor {
		vendorNames = append(vendorNames, k)
	}
	sort.Strings(vendorNames)
	t.Logf("agent template: %d tile files, %d KB; %d /vendor/ files, %d KB; skipped %v; unfollowed %v; vendor %v",
		len(m.Files), sizeKB(m.Files), len(m.Vendor), sizeKB(m.Vendor), m.Skipped, m.Unfollowed, vendorNames)
	if len(m.Files) > MaxFiles || m.Size > MaxTotal {
		t.Errorf("over the limits: %d files, %d bytes", len(m.Files), m.Size)
	}
}

func countSkippedOpens(m *Manifest) int {
	n := 0
	for _, s := range m.Skipped {
		if strings.HasPrefix(s.Why, "over ") || strings.HasPrefix(s.Why, "the pack would pass") || s.Why == "no such file" {
			n++
		}
	}
	return n
}

// covers D349 — the agent template's views one by one, as the study
// measured them (native/main.js alone, native/ws.js alone), to explain the
// count against findings §0.
func TestBuildAgentViews(t *testing.T) {
	dir := filepath.Join(repoRoot(t), "builtin-templates", "agent")
	for _, entry := range []string{"native/main.js", "native/ws.js"} {
		m, _ := buildDir(t, dir, "apps/agent", Input{Entry: entry, DocModules: []string{}})
		t.Logf("%s alone (entry's graph, no document modules): %d tile files, %d KB; %d /vendor/, %d KB; skipped %d; unfollowed %v",
			entry, len(m.Files), sizeKB(m.Files), len(m.Vendor), sizeKB(m.Vendor), len(m.Skipped), m.Unfollowed)
	}
}

// covers D349 — a single native.js is a one-file pack (plus the runtime's
// /vendor/ modules), with no change to the tile: a tile of the shape
// examples/calendar had before its card (a native.js importing /vendor/
// modules only).
// The examples' native.js import their card entries (D350) and modules of
// their own: the same files with the card entry named as the screen.
func TestBuildCounterGo(t *testing.T) {
	one := filepath.Join(t.TempDir(), "apps", "one")
	writeFiles(t, one, map[string]string{
		"native.js":  "import { html, render } from '/vendor/xb-native.js';\nimport { selfApi } from '/vendor/bx-kit.js';\nrender(html`<screen title=\"One\"/>`);\n",
		"index.html": "<!doctype html><p>one</p>",
	})
	m1, _ := buildDir(t, one, "apps/one", Input{Entry: "native.js"})
	if len(m1.Files) != 1 || m1.Files["native.js"].H == "" {
		t.Fatalf("one-file pack files = %v, want native.js alone", m1.Files)
	}
	if _, ok := m1.Vendor["/vendor/bx-kit.js"]; !ok {
		t.Error("one-file pack: no /vendor/bx-kit.js")
	}
	for ex, want := range map[string][]string{
		"counter-go": {"card.js", "native.js"},
		"calendar":   {"card.js", "event.js", "model.js", "native.js"},
		"email":      {"card.js", "compose.js", "native.js"},
	} {
		dir := filepath.Join(repoRoot(t), "examples", ex)
		for _, in := range []Input{{Entry: "native.js"}, {Entry: "native.js", Screen: "card.js"}} {
			m, _ := buildDir(t, dir, "apps/"+ex, in)
			if got := slices.Sorted(maps.Keys(m.Files)); !slices.Equal(got, want) {
				t.Fatalf("%s pack files (%+v) = %v, want %v", ex, in, got, want)
			}
			if len(m.Skipped) != 0 || len(m.Unfollowed) != 0 {
				t.Errorf("%s: skipped %v, unfollowed %v", ex, m.Skipped, m.Unfollowed)
			}
			if _, ok := m.Vendor["/vendor/xb-native.js"]; !ok {
				t.Errorf("%s: no /vendor/xb-native.js", ex)
			}
			t.Logf("%s: %d tile files, %d /vendor/ files, %d KB", ex, len(m.Files), len(m.Vendor), sizeKB(m.Vendor))
		}
	}
}

// covers D349 — a cyclic import is followed once; a computed import() is
// not followed and is said so (unfollowed, with its line); a path that
// escapes the tile is refused (skipped, never opened); a bare specifier the
// map doesn't name is skipped; another tile's file is skipped.
func TestBuildEdges(t *testing.T) {
	root := t.TempDir()
	tile := filepath.Join(root, "apps", "t")
	writeFiles(t, tile, map[string]string{
		"native.js":    "import './a.js';\nimport('./lazy.js');\nconst n = 'x'; import(`./dyn/${n}.js`);\nimport '../../../secret.js';\nimport '../other/x.js';\nimport 'nope';\nimport 'lit';\nimport 'https://cdn.example/x.js';\n",
		"a.js":         "import { b } from './b.js'; export const a = 1;",
		"b.js":         "import { a } from './a.js'; export const b = 2;", // a cycle
		"lazy.js":      "export default 1;",
		"dyn/one.js":   "export default 1;",
		"unreached.js": "export default 1;",
	})
	writeFiles(t, root, map[string]string{"secret.js": "SECRET", "apps/other/x.js": "x"})
	m, src := buildDir(t, tile, "apps/t", Input{Entry: "native.js"})
	var got []string
	for k := range m.Files {
		got = append(got, k)
	}
	sort.Strings(got)
	if strings.Join(got, ",") != "a.js,b.js,lazy.js,native.js" {
		t.Errorf("files = %v", got)
	}
	if len(m.Unfollowed) != 1 || m.Unfollowed[0] != (Unfollowed{In: "native.js", Line: 3}) {
		t.Errorf("unfollowed = %v, want native.js:3", m.Unfollowed)
	}
	why := map[string]string{}
	for _, s := range m.Skipped {
		why[s.Path] = s.Why
	}
	if !strings.HasPrefix(why["/secret.js"], "outside the tile") {
		t.Errorf("an escaping path: %q (skipped %v)", why["/secret.js"], m.Skipped)
	}
	if !strings.HasPrefix(why["/c/apps/other/x.js"], "another tile's file") {
		t.Errorf("another tile's file: %q", why["/c/apps/other/x.js"])
	}
	if why["nope"] == "" || why["https://cdn.example/x.js"] == "" {
		t.Errorf("bare/external: %v", m.Skipped)
	}
	if _, ok := m.Vendor["/vendor/lit-all.min.js"]; !ok {
		t.Error("lit through the import map: not in the pack")
	}
	if n := src.Opens.Load(); n != 4 {
		t.Errorf("opened %d tile files, want the 4 reached (never unreached.js, never outside the tile)", n)
	}
}

// covers D349 — pack identity: the same bytes give the same hash, built
// twice or found in another order; any change of a byte, a name, the card
// or the entries gives a new one.
func TestPackIdentity(t *testing.T) {
	mk := func(files map[string]string, in Input) string {
		dir := t.TempDir()
		writeFiles(t, dir, files)
		m, _ := buildDir(t, dir, "apps/t", in)
		return m.Pack
	}
	base := map[string]string{"native.js": "import './a.js'; import './b.js';", "a.js": "1", "b.js": "2"}
	swapped := map[string]string{"native.js": "import './a.js'; import './b.js';", "b.js": "2", "a.js": "1"}
	order := map[string]string{"native.js": "import './b.js'; import './a.js';", "a.js": "1", "b.js": "2"}
	in := Input{Entry: "native.js"}
	h := mk(base, in)
	if len(h) != 64 {
		t.Fatalf("pack hash %q", h)
	}
	if mk(base, in) != h || mk(swapped, in) != h {
		t.Error("the same files gave another hash")
	}
	if mk(order, in) == h {
		t.Error("a changed entry (its imports reordered) kept the hash")
	}
	changed := map[string]string{"native.js": base["native.js"], "a.js": "1 ", "b.js": "2"}
	if mk(changed, in) == h {
		t.Error("a changed byte kept the hash")
	}
	if mk(base, Input{Entry: "native.js", Card: []byte(`{"span":2,"rows":3}`)}) == h {
		t.Error("a changed card kept the hash")
	}
	if mk(map[string]string{"native.js": base["native.js"], "a.js": "1", "b.js": "2", "c.js": ""}, Input{Entry: "native.js", Screen: "c.js"}) == h {
		t.Error("a card entry kept the hash")
	}
	// order-independent Files lists: two directories listed in either order
	d := map[string]string{"native.js": "", "x/1.json": "1", "y/2.json": "2"}
	if mk(d, Input{Entry: "native.js", Files: []string{"x/", "y/"}}) != mk(d, Input{Entry: "native.js", Files: []string{"y/", "x/"}}) {
		t.Error("mobile.files order changed the hash")
	}
}

// covers D349 — the limits: a file over 2 MiB, a pack past 8 MiB or 512
// files leaves the rest out, each named with why (they load by URL); a
// directory in mobile.files is listed at most 512 entries deep together
// and never into node_modules or hidden names.
func TestBuildLimits(t *testing.T) {
	dir := t.TempDir()
	big := strings.Repeat("x", MaxFile+1)
	files := map[string]string{"native.js": "import './big.js';\nimport './ok.js';", "big.js": big, "ok.js": "1"}
	for i := 0; i < 5; i++ {
		files["fill/"+string(rune('a'+i))+".bin"] = strings.Repeat("y", MaxFile-10)
	}
	files["data/node_modules/x.js"] = "nope"
	files["data/.hidden.js"] = "nope"
	files["data/keep.json"] = "{}"
	writeFiles(t, dir, files)
	m, _ := buildDir(t, dir, "apps/t", Input{Entry: "native.js", Files: []string{"fill/", "data/"}})
	why := map[string]string{}
	for _, s := range m.Skipped {
		why[s.Path] = s.Why
	}
	if why["big.js"] != "over 2 MiB" {
		t.Errorf("big.js: %q", why["big.js"])
	}
	if _, ok := m.Files["ok.js"]; !ok {
		t.Error("ok.js missing")
	}
	if m.Size > MaxTotal {
		t.Errorf("pack size %d over %d", m.Size, MaxTotal)
	}
	over := 0
	for p, w := range why {
		if strings.HasPrefix(p, "fill/") && strings.HasPrefix(w, "the pack would pass 8 MiB") {
			over++
		}
	}
	if over == 0 {
		t.Errorf("no file skipped for the total: %v", m.Skipped)
	}
	if _, ok := m.Files["data/keep.json"]; !ok {
		t.Errorf("data/keep.json missing: %v", m.Files)
	}
	if _, ok := m.Files["data/node_modules/x.js"]; ok {
		t.Error("descended into node_modules")
	}
	if _, ok := m.Files["data/.hidden.js"]; ok {
		t.Error("took a hidden name")
	}

	// the file count
	dir2 := t.TempDir()
	many := map[string]string{"native.js": ""}
	for i := 0; i < MaxFiles+5; i++ {
		many["m/"+strings.Repeat("0", 4-len(itoa(i)))+itoa(i)+".js"] = ""
	}
	writeFiles(t, dir2, many)
	m2, _ := buildDir(t, dir2, "apps/t", Input{Entry: "native.js", Files: []string{"m/"}})
	if len(m2.Files) != MaxFiles {
		t.Errorf("files = %d, want the limit %d", len(m2.Files), MaxFiles)
	}
	if len(m2.Skipped) == 0 {
		t.Error("nothing skipped past the file limit")
	}
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b []byte
	for ; i > 0; i /= 10 {
		b = append([]byte{byte('0' + i%10)}, b...)
	}
	return string(b)
}

// covers D349 — a link out of the tile is never read into a pack.
func TestBuildLinkOut(t *testing.T) {
	root := t.TempDir()
	tile := filepath.Join(root, "t")
	writeFiles(t, tile, map[string]string{"native.js": "import './out.js';"})
	writeFiles(t, root, map[string]string{"secret.js": "SECRET"})
	if err := os.Symlink(filepath.Join(root, "secret.js"), filepath.Join(tile, "out.js")); err != nil {
		t.Fatal(err)
	}
	m, _ := buildDir(t, tile, "apps/t", Input{Entry: "native.js"})
	if _, ok := m.Files["out.js"]; ok {
		t.Fatal("a link out of the tile is in the pack")
	}
	if len(m.Skipped) != 1 || m.Skipped[0].Path != "out.js" {
		t.Errorf("skipped = %v", m.Skipped)
	}
}

// covers D349 — a deployment's document maps /c/<tile>/ to its own code:
// absolute self-imports count as the tile's in either form.
func TestBuildDeploymentBase(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"native.js": "import '/c/apps/t/a.js'; import './b.js';", "a.js": "", "b.js": ""})
	m, _ := buildDir(t, dir, "apps/t", Input{Entry: "native.js", Base: "/c/apps/t+dev/", Own: []string{"/c/apps/t/"},
		Imports: map[string]string{"/c/apps/t/": "/c/apps/t+dev/", "lit": "/vendor/lit-all.min.js"}})
	if len(m.Files) != 3 {
		t.Errorf("files = %v, skipped %v", m.Files, m.Skipped)
	}
}
