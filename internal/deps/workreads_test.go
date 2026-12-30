package deps

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// What a build reads of go.mod files is looked at before the next start takes
// the build to be still good: a module left out here is one whose changes
// nobody would see.
func TestWorkReads(t *testing.T) {
	root, sdk := t.TempDir(), t.TempDir()
	put := func(rel, s string) {
		t.Helper()
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("apps/a/go.mod", `module a

go 1.24

require (
	calendar v0.0.0
	example.com/fork v1.2.0
	example.com/pub v1.0.0
	example.com/swapped v1.1.0
	github.com/xbin-dev/xbin/sdk v0.0.0
)

require example.com/pinned v1.0.0 // indirect

replace example.com/fork => ./fork

replace (
	example.com/swapped => example.com/anywhere v9.0.0
	example.com/swapped v1.1.0 => example.com/other v1.1.1
)
`)
	put("apps/a/fork/go.mod", "module example.com/fork\n")
	put("apps/a/main.go", "package main\n\nimport _ \"calendar\"\n")
	put("apps/calendar/go.mod", "module calendar\n\nrequire example.com/lib v0.3.0\n\nreplace example.com/lib => ../../lib\n")
	put("apps/calendar/c.go", "package calendar\n")
	put("apps/far/go.mod", "module far\n\nrequire example.com/far v1.0.0\n") // no part of a's build
	mod := func(rel, tile string) Module {
		return Module{Dir: filepath.Join(root, rel), Root: root, Rel: rel, Tile: tile}
	}
	w := BuildWork(Build{Tile: "apps/a", Own: []Module{mod("apps/a", "apps/a")},
		Others: []Module{mod("apps/calendar", "apps/calendar"), mod("apps/far", "apps/far")},
		SDK:    sdk, Root: &RootWork{Replaces: []replaceDirective{{Old: "example.com/pinned", New: filepath.Join(root, "pinned")}}}})
	dirs, published := w.Reads()
	want := []ModuleDir{
		{"a", filepath.Join(root, "apps/a")},
		{"calendar", filepath.Join(root, "apps/calendar")},
		{SDKModule, sdk},
		{"example.com/pinned", filepath.Join(root, "pinned")},
		{"example.com/fork", filepath.Join(root, "apps/a/fork")},
		{"example.com/lib", filepath.Join(root, "lib")},
	}
	if !reflect.DeepEqual(dirs, want) {
		t.Errorf("modules from directories:\n got %q\nwant %q\ngo.work:\n%s", dirs, want, w.GoWork)
	}
	if want := []string{"example.com/other v1.1.1", "example.com/pub v1.0.0"}; !reflect.DeepEqual(published, want) {
		t.Errorf("published modules: %q, want %q", published, want)
	}
}
