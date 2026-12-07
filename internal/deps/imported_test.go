package deps

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/xbin-dev/xbin/internal/registry"
)

// covers D288 — an imported tile's directory stays empty until an editable
// deployment fills it: Reconcile makes no deps/ there for the import's deps,
// and makes the links once the work tree is filled, as for any tile.
func TestReconcileLeavesAnUnfilledImportAlone(t *testing.T) {
	root := t.TempDir()
	for p, body := range map[string]string{"xbin.json": `{"schema":1}`, "apps/mail/xbin.json": `{}`} {
		full := filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cal := filepath.Join(root, "apps", "cal")
	if err := os.MkdirAll(cal, 0o755); err != nil {
		t.Fatal(err)
	}
	seeded := false
	reg := &registry.Registry{Root: root, PinnedPrimary: func(rel string) (*registry.PinnedCode, bool) {
		if rel != "apps/cal" {
			return nil, false
		}
		return &registry.PinnedCode{Manifest: registry.Manifest{Deps: []string{"apps/mail"}}, HasIndex: true, Imported: true, Seeded: seeded}, true
	}}
	if err := reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	if c, ok := reg.Component("apps/cal"); !ok || len(c.Manifest.Deps) != 1 {
		t.Fatalf("premise: the imported tile is registered with the import's deps: %+v %v", c, ok)
	}
	if problems := Reconcile(reg); len(problems) != 0 {
		t.Errorf("problems: %v", problems)
	}
	if ents, _ := os.ReadDir(cal); len(ents) != 0 {
		t.Fatalf("the unfilled directory holds %v", ents)
	}

	seeded = true
	if err := os.WriteFile(filepath.Join(cal, "index.html"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	Reconcile(reg)
	if target, err := os.Readlink(filepath.Join(cal, "deps", "mail")); err != nil || target != filepath.Join("..", "..", "mail") {
		t.Errorf("once filled: deps/mail → %q, %v", target, err)
	}
}
