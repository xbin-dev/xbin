package builtins

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	xbin "github.com/xbin-dev/xbin"
)

// The icons the product's tiles ship with (D369) reach a workspace the way
// any new upstream file does: a fresh xbind init stamps them, an existing
// workspace sees nothing until it updates (its tiles show the fallback
// meanwhile), and bx builtin update offers each as a new file — clean, or
// a conflict where someone has already drawn their own.

// unitFS is the scaffold units' files as the embed holds them, and without
// their icon.svg (what a workspace stamped by an xbind before D369 holds).
func unitFS(t *testing.T, units []string) (with, without fstest.MapFS) {
	t.Helper()
	with, without = fstest.MapFS{}, fstest.MapFS{}
	tmpl := xbin.TemplateFS()
	for _, u := range units {
		err := fs.WalkDir(tmpl, u, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, err := fs.ReadFile(tmpl, p)
			if err != nil {
				return err
			}
			with[p] = &fstest.MapFile{Data: b}
			if path.Base(p) != "icon.svg" || path.Dir(p) != u {
				without[p] = &fstest.MapFile{Data: b}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := with[u+"/icon.svg"]; !ok {
			t.Fatalf("%s: the scaffold ships no icon.svg", u)
		}
	}
	return with, without
}

func TestShippedIconsReachWorkspaces(t *testing.T) {
	units := []string{"tiles/admin", "tiles/apidocs", "tiles/manager", "tiles/organisations", "apps/welcome"}
	with, without := unitFS(t, units)

	// an existing workspace, stamped before the icons: no icon file
	root := t.TempDir()
	old := NewUpdater(root, nil, without)
	for _, u := range units {
		if _, err := old.ApplyReplace("scaffold:" + u); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(root, u, "icon.svg")); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("%s: %v", u, err)
		}
	}
	// someone drew the welcome tile an icon of their own meanwhile
	own := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" fill="#8A1FE0"/></svg>`)
	if err := os.WriteFile(filepath.Join(root, "apps/welcome/icon.svg"), own, 0o644); err != nil {
		t.Fatal(err)
	}

	// this xbind: each unit's update is its icon, a new file
	u := NewUpdater(root, nil, with)
	ups, err := u.Updates()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]*UnitUpdate{}
	for _, up := range ups {
		got[up.InstallPath] = up
	}
	for _, unit := range units {
		up := got[unit]
		if up == nil || !up.HasUpdate {
			t.Fatalf("%s: no update offered: %+v", unit, up)
		}
		var icon *FileStatus
		for i := range up.Files {
			if up.Files[i].Path == "icon.svg" {
				icon = &up.Files[i]
			} else {
				t.Errorf("%s: %s is %s: the icon is the only change", unit, up.Files[i].Path, up.Files[i].Status)
			}
		}
		switch {
		case icon == nil:
			t.Fatalf("%s: icon.svg isn't in the update: %+v", unit, up.Files)
		case unit == "apps/welcome" && up.Conflicts != 1:
			t.Errorf("%s: their own icon is no conflict: %+v", unit, up)
		case unit != "apps/welcome" && (icon.Status != stNew || up.Conflicts != 0):
			t.Errorf("%s: %+v", unit, up)
		}
	}
	// merged: the shipped icon where there was none; theirs where they drew
	// one, under the safe update (a conflict writes nothing)
	for _, unit := range units[:4] {
		if _, err := u.ApplyMerge("scaffold:" + unit); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(root, unit, "icon.svg"))
		if err != nil || !bytes.Equal(b, with[unit+"/icon.svg"].Data) {
			t.Fatalf("%s after the update: %v", unit, err)
		}
	}
	if _, _, err := u.ApplySafe("scaffold:apps/welcome", ""); err == nil || !strings.Contains(strings.ToLower(err.Error()), "conflict") {
		t.Fatalf("safe update over their own icon: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "apps/welcome/icon.svg")); !bytes.Equal(b, own) {
		t.Fatal("their own icon was overwritten")
	}

	// a fresh workspace: the scaffold's icons are there, and no update is
	fresh := t.TempDir()
	nu := NewUpdater(fresh, nil, with)
	for _, unit := range units {
		if _, err := nu.ApplyReplace("scaffold:" + unit); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(fresh, unit, "icon.svg")); err != nil {
			t.Fatal(err)
		}
	}
	if ups, err := nu.Updates(); err != nil || len(ups) != 0 {
		t.Fatalf("a fresh workspace: %v %+v", err, ups)
	}
}

// TestImportedTileCarriesItsIcon: bx tile import copies a builtin tile's
// icon with it.
func TestImportedTileCarriesItsIcon(t *testing.T) {
	set, err := Load(xbin.BuiltinTilesFS())
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	for _, m := range set.List() {
		p, _, err := set.Import(root, m.Name, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(root, p, "icon.svg")); err != nil {
			t.Errorf("%s: %v", m.Name, err)
		}
	}
}
