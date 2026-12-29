package term

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
)

// Which nested tiles a member's view covers: those they may not read, that
// lie in a tile the view shows and were set apart from it — and with what:
// a directory of the view's own, read-only, over the outer tile's bind.
func TestNestedApart(t *testing.T) {
	root := t.TempDir()
	m := &Manager{Root: root}
	for _, d := range []string{"apps/x/page", "apps/x/apart/deep", "apps/x/apart/hers", "apps/x/sub/apart", "apps/read/apart", "apps/far/apart"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(root, "apps", "far"), filepath.Join(root, "apps", "x", "link")); err != nil {
		t.Fatal(err)
	}
	readable := []string{"apps/read", "apps/x", "apps/x/apart/hers"}
	ana := terminalOn("ana", "apps/x")
	var asked []string
	if got := m.nestedApart(ana, readable); got != nil {
		t.Errorf("nothing decides: %v", got)
	}
	m.HiddenTiles = func(auth.Principal) []string {
		return []string{"apps/far", "apps/far/apart", "apps/read/apart", "apps/x/apart", "apps/x/apart/deep", "apps/x/gone", "apps/x/link", "apps/x/page", "apps/x/sub/apart"}
	}
	m.TileApart = func(p auth.Principal, tile string) bool {
		asked = append(asked, tile)
		return p.UserID == "ana" && tile != "apps/x/page"
	}
	apart := m.nestedApart(ana, readable)
	if want := []string{"apps/read/apart", "apps/x/apart", "apps/x/sub/apart"}; !reflect.DeepEqual(apart, want) {
		t.Errorf("covered: %v, want %v", apart, want)
	}
	for _, tile := range asked {
		if strings.HasPrefix(tile, "apps/far") {
			t.Errorf("%s lies in no tile the view shows, and was asked for", tile)
		}
	}

	view, err := m.stageView("apps/x", "ana", append(readable, apart...), nil)
	if err != nil {
		t.Fatal(err)
	}
	binds := apartBinds(root, view, apart)
	if len(binds) != len(apart) {
		t.Fatalf("%d binds for %d tiles", len(binds), len(apart))
	}
	for i, b := range binds {
		if b.Dst != filepath.Join(root, apart[i]) || !b.RO || b.Mask || b.Src != filepath.Join(root, ".xbin", "term") || b.Source() != filepath.Join(view, apart[i]) {
			t.Errorf("%s: %+v", apart[i], b)
		}
		in, err := os.ReadDir(b.Source())
		if err != nil || len(in) != map[string]int{"apps/x/apart": 1}[apart[i]] { // (the mount point of hers)
			t.Errorf("%s is covered with %v %v", apart[i], in, err)
		}
	}
}
