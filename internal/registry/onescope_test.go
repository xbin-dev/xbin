package registry

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Scope and ScopeAbove answer what the map of all scopes does, the same
// manifests, for paths written in any way; and neither copies that map.
func TestOneScopeIsTheMapsOwn(t *testing.T) {
	root := t.TempDir()
	for rel, body := range map[string]string{
		"xbin.json":                 `{"schema":1}`,
		"apps/crm/scope.json":       `{"resources":{"db":{"type":"kv"}}}`,
		"apps/crm/index.html":       "<p>",
		"apps/crm/sub/scope.json":   `{"resources":{"db":{"type":"bus"}}}`,
		"apps/crm/sub/x/index.html": "<p>",
		"apps/plain/index.html":     "<p>",
		"top/scope.json":            `{}`,
	} {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	reg, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	all := reg.Scopes()
	if len(all) != 3 {
		t.Fatalf("scopes %v", all)
	}
	_, copies := reg.WorkForTests()
	above := func(p string) string { // the walk each caller made over a copy
		for p != "." && p != "" && p != "/" {
			if _, ok := all[p]; ok {
				return p
			}
			p = path.Dir(p)
		}
		return ""
	}
	parts := []string{"apps", "crm", "sub", "x", "plain", "top", "gone", "", ".", "..", "~", "db"}
	var paths []string
	for _, a := range parts {
		for _, b := range parts {
			for _, c := range parts {
				paths = append(paths, a, a+"/"+b, "/"+a+"/"+b, a+"/"+b+"/"+c, a+"/"+b+"/"+c+"/", "apps/crm/"+a+"/"+b+"/"+c)
			}
		}
	}
	found := 0
	for _, p := range paths {
		sm, ok := reg.Scope(p)
		if want, is := all[p]; sm != want || ok != is {
			t.Fatalf("Scope(%q) = %v %v, the map has %v %v", p, sm, ok, want, is)
		}
		at, asm := reg.ScopeAbove(p)
		if want := above(p); at != want || asm != all[want] {
			t.Fatalf("ScopeAbove(%q) = %q %v, the walk finds %q %v", p, at, asm, want, all[want])
		}
		if at != "" {
			found++
		}
	}
	if found == 0 || found == len(paths) {
		t.Errorf("%d of %d paths have a scope above: the paths test nothing", found, len(paths))
	}
	if _, n := reg.WorkForTests(); n != copies {
		t.Errorf("asking for one scope copied them all %d times", n-copies)
	}
	// the list of components is sorted, and the caller's own
	list := reg.Components()
	if !slices.IsSortedFunc(list, func(a, b *Component) int { return strings.Compare(a.Path, b.Path) }) || len(list) != 3 {
		t.Errorf("components %v", list)
	}
	list[0] = nil
	reg.NoteProblem("apps/plain", "a problem")
	list = reg.Components()
	if len(list) != 3 || list[0] == nil || list[2].Path != "apps/plain" || list[2].ManifestErr != "a problem" {
		t.Errorf("components after a problem was noted: %+v", list)
	}
}
