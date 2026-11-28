package registry

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/util"
)

// sec/main eca06aa1: a directory xbind may not enter holds no tile for the
// scan. A claimed tile made unenterable (a parent chmod 0000) is absent
// for three scans and comes back its own: the same name, its state where
// it was, nothing moved aside, nothing inert — and a ground directory
// beside it never takes the name meanwhile.
func TestUnenterableTileKeepsItsName(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root enters every directory")
	}
	root := t.TempDir()
	const parent, tile = victimTile, victimDir // a nested tile; attackDir is ground to its name
	vault := "data/vault/" + util.CompKey(tile) + ".json"
	layer := ".xbin/term/" + util.CompKey(tile) + "/upper/x"
	writeWS(t, root, map[string]string{parent + "/xbin.json": `{}`, tile + "/xbin.json": `{}`, attackTile + "/xbin.json": `{}`, vault: `{"K":"v"}`, layer: "x"})
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, filepath.FromSlash(parent))
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	writeWS(t, root, map[string]string{attackDir + "/xbin.json": `{}`}) // meanwhile, beside it
	for range 3 {
		if err := r.Rescan(); err != nil {
			t.Fatal(err)
		}
		if _, ok := r.Component(tile); ok {
			t.Fatal("a tile xbind may not enter is registered")
		}
		if h, _ := r.NameHolder(tile); h != tile {
			t.Fatalf("its claim went while it was unenterable: holder %q", h)
		}
		if nr, ok := r.NameRefusalOf(attackDir); !ok || nr.Holder != tile {
			t.Fatalf("the ground directory meanwhile: %+v %v", nr, ok)
		}
	}
	b, _ := os.ReadFile(filepath.Join(root, "data", tileNamesFile))
	if !strings.Contains(string(b), `"absent"`) {
		t.Errorf("unenterable, it isn't marked absent: %s", b)
	}
	if r, err = Open(root); err != nil { // and a restart meanwhile
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{parent, tile} {
		if _, ok := r.Component(p); !ok {
			t.Fatalf("back, %s isn't registered: %+v", p, r.NameRefusals())
		}
	}
	if nr := r.NameRefusals(); len(nr) != 1 || nr[0].Path != attackDir {
		t.Errorf("refusals: %+v", nr)
	}
	for _, rel := range []string{vault, layer} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
			t.Errorf("%s: %v", rel, err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, ".xbin", "aside")); !os.IsNotExist(err) {
		t.Errorf("something was moved aside: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "data", tileNamesFile)); strings.Contains(string(b), `"absent"`) {
		t.Errorf("back, it is still marked absent: %s", b)
	}
}

// sec/main eca06aa1: a directory first seen with a manifest xbind may not
// read is a registered tile (broken: its ManifestErr says so), and it
// claims its storage name as any tile does.
func TestUnreadableManifestTileClaimsItsName(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads every file")
	}
	root := t.TempDir()
	writeWS(t, root, map[string]string{"apps/x/xbin.json": `{}`})
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	const tile = "apps/locked"
	writeWS(t, root, map[string]string{tile + "/xbin.json": `{}`})
	man := filepath.Join(root, filepath.FromSlash(tile), "xbin.json")
	if err := os.Chmod(man, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(man, 0o644) })
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	c, ok := r.Component(tile)
	if !ok || !strings.Contains(c.ManifestErr, "can't be read") {
		t.Fatalf("the tile: %v %+v", ok, c)
	}
	if h, _ := r.NameHolder(tile); h != tile {
		t.Fatalf("its name: holder %q", h)
	}
}

// A directory xbind may not enter holds no tile and no directory with a
// layer (as for the scan): one in the workspace at the first boot (a
// database's 0700 directory, a lost+found) doesn't keep every other
// directory's layer from before from being attributed.
func TestUnenterableDirectoryDoesNotStopTheAlias(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root enters every directory")
	}
	root := t.TempDir()
	writeWS(t, root, map[string]string{"apps/x/xbin.json": `{}`, "apps/x/src/a": "a", "apps/x/db/data": "d",
		".xbin/term/" + util.CompKey("apps/x/src") + "/upper/x": "x"})
	db := filepath.Join(root, "apps", "x", "db")
	if err := os.Chmod(db, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(db, 0o755) })
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if k, _ := r.LayerKey("apps/x/src"); k != util.CompKey("apps/x/src") {
		t.Errorf("apps/x/src's layer from before: %s", k)
	}
}
