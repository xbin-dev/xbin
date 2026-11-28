package broker

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/util"
)

// Beside TestACreationWritesThePathItChecked: the spellings it tries — as a
// member, and as an admin at xbind's own tops — claim no storage name in
// the table and move nothing aside, neither the spelled path's stores nor
// the path it would have written (tilenames.go: CheckNew, MoveAsideFor and
// ClaimNew see only the normal form of a tile path).
func TestACreationsSpellingsClaimNothing(t *testing.T) {
	b, st := adoptFx(t)
	root := b.Reg.Root
	nsWrite(t, root, map[string]string{"root/index.html": "<html>the workspace's page</html>"})
	if err := b.Reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	reserved := []string{"root", "tiles/fresh", "data/x", "homes/dave2"}
	spells := []func(string) string{
		func(p string) string { return " " + p },
		func(p string) string { return p + " " },
		func(p string) string { return "\t" + p },
		func(p string) string { return p + "\n" },
		func(p string) string { return " /" + p },
		func(p string) string { return "/ " + p },
		func(p string) string { return " / " + p },
		func(p string) string { return p + "/ " },
		func(p string) string { return " " + p },
	}
	var layers []string // a removed tile's terminal layer under each name a spelling could reach
	for _, p := range reserved {
		layers = append(layers, ".xbin/term/"+util.CompKey(p)+"/upper/x")
		for _, sp := range spells {
			layers = append(layers, ".xbin/term/"+util.CompKey(sp(p))+"/upper/x")
		}
	}
	files := map[string]string{}
	for _, l := range layers {
		files[l] = "left"
	}
	nsWrite(t, root, files)
	comp, scope, contested := b.Reg.NameClaimCount()
	for _, who := range []auth.Principal{principalFor(t, st, "dave"), {Owner: true}} {
		for _, p := range reserved {
			if who.Owner && !strings.HasPrefix(p, "data/") && !strings.HasPrefix(p, "homes/") {
				continue // an admin makes tiles under tiles/ (and not at the chrome, a component already)
			}
			for _, sp := range spells {
				path := sp(p)
				for _, rt := range newPathRoutes(b) {
					w := call(t, rt.h, who, "POST", "/x", rt.body(path), nil)
					if w.Code == 200 {
						t.Errorf("%s with path %q: 200 %s", rt.name, path, w.Body)
					}
					if h, _ := b.Reg.NameHolder(path); h == path {
						t.Fatalf("%s with path %q: the spelling holds a name", rt.name, path)
					}
				}
			}
		}
	}
	if c, s, x := b.Reg.NameClaimCount(); c != comp || s != scope || x != contested {
		t.Errorf("claims %d/%d/%d after the refused creations, %d/%d/%d before", c, s, x, comp, scope, contested)
	}
	if _, err := os.Lstat(filepath.Join(root, ".xbin", "aside")); !os.IsNotExist(err) {
		t.Errorf("a refused creation moved something aside: %v", err)
	}
	for _, l := range layers {
		if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(l))); err != nil {
			t.Errorf("%s moved: %v", l, err)
		}
	}
}
