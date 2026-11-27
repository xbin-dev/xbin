package broker

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/util"
)

// Review F7: a removed tile's runtime state — the terminal layer every
// terminal on the tile mounts, its env layer, build, caches, log — is not
// the next tile's at that path unless the creator is the path's previous
// owner. A member plants a trojan in her tile's terminal layer and removes
// the tile; an admin who makes a tile there is told of the leftovers and
// takes them over explicitly, and the runtime state is moved aside, never
// mounted. The owner re-creating her own tile keeps everything.
func TestSamePathCreationDoesNotInheritRuntimeState(t *testing.T) {
	b, st := keysFixture(t)
	root := b.Reg.Root
	mallory := principalFor(t, st, "mallory")
	const path = "apps/malltile"
	plant := func() {
		t.Helper()
		ck := util.CompKey(path)
		for _, rel := range []string{".xbin/term/" + ck + "/upper/usr/local/bin/git", ".xbin/env/" + ck + "/x/upper/etc/profile", ".xbin/build/" + ck + "/bin", ".xbin/log/" + ck + ".log"} {
			p := filepath.Join(root, filepath.FromSlash(rel))
			_ = os.MkdirAll(filepath.Dir(p), 0o755)
			if err := os.WriteFile(p, []byte("trojan"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}
	if w := call(t, b.apiCreate, mallory, "POST", "/create", `{"path":"`+path+`"}`, nil); w.Code != 200 {
		t.Fatalf("mallory's create: %d %s", w.Code, w.Body.String())
	}
	plant()
	removeTile := func() {
		t.Helper()
		if err := os.RemoveAll(filepath.Join(root, filepath.FromSlash(path))); err != nil {
			t.Fatal(err)
		}
		if err := b.Reg.Rescan(); err != nil {
			t.Fatal(err)
		}
	}
	removeTile()
	layer := filepath.Join(root, ".xbin", "term", util.CompKey(path))

	// the owner re-creating her own tile keeps everything
	if w := call(t, b.apiCreate, mallory, "POST", "/create", `{"path":"`+path+`"}`, nil); w.Code != 200 {
		t.Fatalf("mallory's re-create: %d %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(layer, "upper", "usr", "local", "bin", "git")); err != nil {
		t.Fatalf("the owner's re-creation lost her layer: %v", err)
	}
	removeTile()

	// an admin: told of the leftovers, and must take them over
	admin := auth.Principal{Owner: true}
	w := call(t, b.apiCreate, admin, "POST", "/create", `{"path":"`+path+`"}`, nil)
	if w.Code != 403 || !strings.Contains(w.Body.String(), "still carries state from a removed tile") || !strings.Contains(w.Body.String(), "takeOver=1") {
		t.Fatalf("an admin's create over a removed member's tile: %d %s", w.Code, w.Body.String())
	}
	w = call(t, b.apiCreate, admin, "POST", "/create?takeOver=1", `{"path":"`+path+`"}`, nil)
	if w.Code != 200 {
		t.Fatalf("an admin taking it over: %d %s", w.Code, w.Body.String())
	}
	// the runtime state moved aside, not mounted, not deleted
	for _, rel := range []string{".xbin/term/", ".xbin/env/", ".xbin/build/"} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel+util.CompKey(path)))); !os.IsNotExist(err) {
			t.Errorf("%s of the removed tile is still where the new tile takes it from: %v", rel, err)
		}
	}
	ents, _ := os.ReadDir(filepath.Join(root, ".xbin", "aside"))
	if len(ents) != 1 || !strings.HasSuffix(ents[0].Name(), "-"+util.CompKey(path)) {
		t.Fatalf("moved aside: %v", ents)
	}
	if _, err := os.Stat(filepath.Join(root, ".xbin", "aside", ents[0].Name(), "term-"+util.CompKey(path), "upper", "usr", "local", "bin", "git")); err != nil {
		t.Fatalf("the moved-aside layer: %v", err)
	}
}
