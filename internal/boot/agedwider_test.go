package boot

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/util"
)

// The fifth review's probe (fourth look, B4): a v0.3.79-shaped workspace (no table) with the awkward
// things an aged workspace holds, booted twice through Run, then opened.
func TestAgedWorkspaceBootsTwiceWider(t *testing.T) {
	quiet(t)
	ws := filepath.Join(t.TempDir(), "ws")
	if err := InitWorkspace(ws); err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	w := func(rel, s string) {
		p := filepath.Join(ws, filepath.FromSlash(rel))
		must(os.MkdirAll(filepath.Dir(p), 0o755))
		must(os.WriteFile(p, []byte(s), 0o644))
	}
	const (
		tile     = "apps/aged"
		nested   = "apps/aged/plugins/inner"
		sub      = "apps/aged/src"
		deep     = "apps/aged/src/pkg"
		listless = "apps/listless" // a tile xbind may enter, not list (0311)
		lsub     = "apps/listless/lib"
		private  = "apps/aged/private" // a directory xbind may not enter (0000)
		off      = "apps/offloaded"
		gone     = "apps/removed-before"
		sibA     = "apps/customer-support-desk"
		sibB     = "apps/customer-support-desk-notes"
		utf      = "apps/ééééééééééé/x"
		tilde    = "apps/old~tilde"
		sibSub   = "apps/customer-support-desk/src"
	)
	w(tile+"/xbin.json", `{}`)
	w(tile+"/index.html", "<html>aged</html>")
	w(nested+"/xbin.json", `{}`)
	w(sub+"/main.go", "package main")
	w(deep+"/x.go", "package pkg")
	w(listless+"/xbin.json", `{}`)
	w(lsub+"/a.txt", "a")
	w(private+"/xbin.json", `{}`) // a tile-shaped directory nobody can enter
	for _, p := range []string{sibA, sibB, utf, tilde} {
		w(p+"/xbin.json", `{"runtime":"go"}`)
		w(".xbin/term/"+util.CompKey(p)+"/upper/etc/mark", p)
		w(".xbin/build/"+util.CompKey(p)+"/bin", "b")
		w("data/vault/"+util.CompKey(p)+".json", "{}")
	}
	w(sibSub+"/a.go", "package a")
	w(".xbin/term/"+util.CompKey(sibSub)+"/upper/etc/mark", sibSub)
	if util.CompKey(sibA) == util.CompKey(sibB) {
		t.Fatal("premise: the siblings collide")
	}
	w("lost+found/.keep", "")
	for _, d := range []string{tile, nested, sub, deep, listless, lsub, off} {
		w(".xbin/term/"+util.CompKey(d)+"/upper/etc/mark", d)
	}
	w(".xbin/build/"+util.CompKey(tile)+"/bin", "b")
	w("data/vault/"+util.CompKey(tile)+".json", "{}")
	w("data/vault/"+util.CompKey(off)+".json", "{}")
	w("data/vault/"+util.CompKey(gone)+".json", "{}")
	w(".xbin/term/"+util.CompKey(gone)+"/upper/etc/gone", "g")
	w("data/prefs/"+util.CompKey("alice")+"/"+util.CompKey(sub)+".json", `{"k":1}`)
	w("data/prefs/"+util.CompKey("alice")+"/"+util.CompKey(tile)+".json", `{"k":2}`)
	// the offloaded tile's record in the root manifest
	b, err := os.ReadFile(filepath.Join(ws, "xbin.json"))
	must(err)
	lc, _ := json.Marshal(map[string]string{off: "offloaded-full"})
	i := strings.Index(string(b), "{")
	nb := string(b[:i+1]) + "\n  \"lifecycle\": " + string(lc) + "," + string(b[i+1:])
	must(os.WriteFile(filepath.Join(ws, "xbin.json"), []byte(nb), 0o644))

	pre, err := registry.Open(ws)
	must(err)
	var before []string
	for _, c := range pre.Components() {
		if !c.Sealed {
			before = append(before, c.Path)
		}
	}
	_ = os.Remove(filepath.Join(ws, "data", "tile-names.json")) // v0.3.79 had none
	chmod := func(rel string, m os.FileMode) { must(os.Chmod(filepath.Join(ws, filepath.FromSlash(rel)), m)) }
	chmod(listless, 0o311)
	chmod(private, 0o000)
	chmod("lost+found", 0o000)
	t.Cleanup(func() {
		_ = os.Chmod(filepath.Join(ws, filepath.FromSlash(listless)), 0o755)
		_ = os.Chmod(filepath.Join(ws, filepath.FromSlash(private)), 0o755)
		_ = os.Chmod(filepath.Join(ws, "lost+found"), 0o755)
	})
	every := func() map[string]bool {
		out := map[string]bool{}
		for _, top := range []string{"data", ".xbin"} {
			_ = filepath.WalkDir(filepath.Join(ws, top), func(p string, d fs.DirEntry, err error) error {
				if err == nil && !d.IsDir() {
					rel, _ := filepath.Rel(ws, p)
					out[filepath.ToSlash(rel)] = true
				}
				return nil
			})
		}
		return out
	}
	files0 := every()

	bootOnce(t, ws)
	table1, _ := os.ReadFile(filepath.Join(ws, "data", "tile-names.json"))
	bootOnce(t, ws)
	table2, _ := os.ReadFile(filepath.Join(ws, "data", "tile-names.json"))
	r, err := registry.Open(ws)
	must(err)
	t.Logf("table after boot 1:\n%s", table1)
	if string(table1) != string(table2) {
		t.Errorf("the second boot changed the table:\n%s", table2)
	}
	for _, p := range before {
		if p == private {
			continue
		}
		if _, ok := r.Component(p); !ok {
			nr, _ := r.NameRefusalOf(p)
			t.Errorf("%s was a tile before the upgrade and isn't now: %+v", p, nr)
		}
	}
	for _, p := range []string{private, "lost+found"} {
		if _, ok := r.Component(p); ok {
			t.Errorf("%s (unenterable) is a tile", p)
		}
		if _, ok := r.NameRefusalOf(p); ok {
			t.Errorf("%s (unenterable) is an inert entry", p)
		}
		if h, _ := r.NameHolder(p); h == p {
			t.Errorf("%s (unenterable) holds a claim", p)
		}
	}
	if nr := r.NameRefusals(); len(nr) != 0 {
		t.Errorf("refusals: %+v", nr)
	}
	for _, d := range []string{sub, deep, lsub} {
		k, ok := r.LayerKey(d)
		t.Logf("LayerKey(%s) = %s %v (own old %s)", d, k, ok, util.CompKey(d))
	}
	for _, p := range []string{tile, nested, listless, sibA, sibB, utf, tilde} {
		if k, ok := r.LayerKey(p); !ok || k != util.CompKey(p) {
			t.Errorf("%s: a tile root's session layer %q %v, want its own %s", p, k, ok, util.CompKey(p))
		}
	}
	if k, _ := r.LayerKey(sub); k != util.DirKey(tile, sub) {
		t.Errorf("%s's layer is not its fresh DirKey: %s", sub, k)
	}
	if h, _ := r.NameHolder(off); h != off {
		t.Errorf("the offloaded tile doesn't hold its name: %q", h)
	}
	if h, _ := r.NameHolder(gone); h != "" {
		t.Logf("the removed tile's name is held by %q", h)
	}
	t.Logf("unexplained: %v", r.UnexplainedState())
	files2 := every()
	var added []string
	for rel := range files0 {
		if !files2[rel] {
			t.Errorf("gone after two boots: %s", rel)
		}
	}
	for rel := range files2 {
		if !files0[rel] && !strings.HasPrefix(rel, ".xbin/") {
			added = append(added, rel)
		}
	}
	slices.Sort(added)
	t.Logf("new under data/: %v", added)
	if _, err := os.Stat(filepath.Join(ws, ".xbin", "aside")); !os.IsNotExist(err) {
		t.Errorf("a boot moved something aside: %v", err)
	}
}
