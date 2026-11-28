package deployments

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/xbin-dev/xbin/internal/registry"
)

// S8 (the confirm review of 40efdace): a directory inside a tile that the
// registry keeps inert — here one ground to another tile's storage name —
// is never part of the tile's checkpoints, exactly as a registered nested
// component isn't, so a deployment never serves it at
// /c/<tile>+<name>/<directory>/.
func TestInertDirectoryIsNoPartOfTheParentsCheckpoints(t *testing.T) {
	root := t.TempDir()
	write := func(files map[string]string) {
		for rel, body := range files {
			p := filepath.Join(root, filepath.FromSlash(rel))
			_ = os.MkdirAll(filepath.Dir(p), 0o755)
			if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	write(map[string]string{
		"apps/customer-support-desk/xbin.json":            `{}`,
		"apps/customer-support-desk-notes/xbin.json":      `{}`,
		"apps/customer-support-desk-notes/real/xbin.json": `{}`,
	})
	reg, err := registry.Open(root) // the victim's name is claimed
	if err != nil {
		t.Fatal(err)
	}
	write(map[string]string{"apps/customer-support-desk-notes/nbab02it0/index.html": "<html>"}) // ground to it, later
	if err := reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	if _, inert := reg.InertAt("apps/customer-support-desk-notes/nbab02it0"); !inert {
		t.Fatal("premise: the ground directory is inert")
	}
	p := &Plane{Reg: reg}
	if got := p.nested("apps/customer-support-desk-notes"); !slices.Equal(got, []string{"nbab02it0", "real"}) {
		t.Fatalf("kept out of the tile's checkpoints: %v", got)
	}
}
