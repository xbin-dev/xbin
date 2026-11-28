package registry

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/util"
)

// The third review of a3d51d0d (proofs/sec-keys-review3/probes); each
// failed there (red-keys.log).

// A1: before the upgrade Mallory keeps, in her own tile, a plain directory
// ground to the CompKey of a victim tile's sub-directory; at the first boot
// the victim's tile is offloaded, so hers is the one candidate for the
// victim directory's old layer. Another known path (the offloaded tile)
// shares the 24-byte prefix: nobody gets the layer.
func TestThirdReviewAliasNotTakenWhileVictimAbsent(t *testing.T) {
	root := t.TempDir()
	writeWS(t, root, map[string]string{
		"xbin.json":               `{"schema":1,"lifecycle":{"` + victimTile + `":"offloaded-full"}}`,
		attackTile + "/xbin.json": `{}`,
		attackDir + "/a.txt":      "a",
		".xbin/term/" + util.CompKey(victimDir) + "/upper/etc/victim-secret": "s3cr",
		".xbin/term/" + util.CompKey(victimTile) + "/upper/etc/tile":         "tile",
	})
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if k, _ := r.LayerKey(attackDir); k == util.CompKey(victimDir) {
		t.Fatal("the attacker's directory mounts the absent victim directory's pre-upgrade layer")
	}
	if !slices.Contains(r.UnexplainedState(), ".xbin/term/"+util.CompKey(victimDir)) {
		t.Errorf("the unattributed layer isn't listed: %v", r.UnexplainedState())
	}
	if b, _ := os.ReadFile(filepath.Join(root, ".xbin", "term", util.CompKey(victimDir), "upper", "etc", "victim-secret")); string(b) != "s3cr" {
		t.Fatal("the old layer was touched")
	}
}

// A1's rule, its cost and its exemption: a directory of a long-named tile
// keeps its layer (its tile shares its prefix: an ancestor); with a sibling
// tile sharing the 24-byte prefix it starts fresh.
func TestAliasAndSharedPrefixes(t *testing.T) {
	const tile, dir = "apps/customer-relationship-manager", "apps/customer-relationship-manager/src"
	for _, sibling := range []bool{false, true} {
		root := t.TempDir()
		files := map[string]string{tile + "/xbin.json": `{}`, dir + "/a.go": "package a", ".xbin/term/" + util.CompKey(dir) + "/upper/x": "x"}
		if sibling {
			files["apps/customer-relationship-extras/xbin.json"] = `{}` // the same first 24 bytes
		}
		writeWS(t, root, files)
		r, err := Open(root)
		if err != nil {
			t.Fatal(err)
		}
		if k, _ := r.LayerKey(dir); (k == util.CompKey(dir)) == sibling {
			t.Errorf("sibling %v: %s's layer is %s", sibling, dir, k)
		}
	}
}

// A1, the recovery: a table moved aside on a workspace this version already
// ran on (a DirKey layer, .xbin/aside) attributes no old layer again.
func TestNoAliasWhenThisVersionRanBefore(t *testing.T) {
	for name, extra := range map[string]string{
		"a DirKey layer": ".xbin/term/" + util.DirKey("apps/x", "apps/x/lib") + "/upper/y",
		".xbin/aside":    ".xbin/aside/20261128T000000Z-apps~x-12345678/moved.json",
	} {
		root := t.TempDir()
		writeWS(t, root, map[string]string{"apps/x/xbin.json": `{}`, "apps/x/src/a": "a", ".xbin/term/" + util.CompKey("apps/x/src") + "/upper/x": "x", extra: "x"})
		r, err := Open(root)
		if err != nil {
			t.Fatal(err)
		}
		if k, _ := r.LayerKey("apps/x/src"); k == util.CompKey("apps/x/src") {
			t.Errorf("%s: an old layer attributed after the table was moved aside", name)
		}
	}
}

// P1: a stateless tile away for one scan (a branch switch, an rm -r and a
// re-add) keeps its name; a ground directory beside it stays inert; the
// tile, back, is registered. Its people's prefs count as state.
func TestThirdReviewPruneThenSteal(t *testing.T) {
	root := t.TempDir()
	writeWS(t, root, map[string]string{victimTile + "/index.html": "<html>v</html>", attackTile + "/xbin.json": `{}`})
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	writeWS(t, root, map[string]string{grindNested + "/index.html": "<html>m</html>"})
	_ = r.Rescan()
	if nr, ok := r.NameRefusalOf(grindNested); !ok || nr.Holder != victimTile {
		t.Fatalf("premise: %+v %v", nr, ok)
	}
	away := filepath.Join(t.TempDir(), "victim-away") // out of the workspace
	if err := os.Rename(filepath.Join(root, filepath.FromSlash(victimTile)), away); err != nil {
		t.Fatal(err)
	}
	_ = r.Rescan()
	_ = r.Rescan()
	r, _ = Open(root) // and a restart meanwhile
	if _, mine := r.Component(grindNested); mine {
		t.Fatal("the ground directory took the name of a tile away for a scan")
	}
	_ = os.Rename(away, filepath.Join(root, filepath.FromSlash(victimTile)))
	_ = r.Rescan()
	if _, ok := r.Component(victimTile); !ok {
		t.Fatalf("the tile, back, isn't registered: %+v", r.NameRefusals())
	}
	b, _ := os.ReadFile(filepath.Join(root, "data", tileNamesFile))
	if strings.Contains(string(b), `"absent"`) {
		t.Errorf("back, it is still marked absent: %s", b)
	}
}

// P1: what keeps a claim of a path gone 30 days, at the next restart: an
// inert directory that would take the name; a prefs bucket.
func TestPruneKeepsWhatWouldBeTaken(t *testing.T) {
	defer func(old func() time.Time) { nowFunc = old }(nowFunc)
	for name, setup := range map[string]func(root string){
		"an inert directory would take it": func(root string) {
			writeWS(t, root, map[string]string{grindNested + "/index.html": "<html>m</html>"})
		},
		"a prefs bucket": func(root string) {
			writeWS(t, root, map[string]string{"data/prefs/" + util.CompKey("bob") + "/" + util.CompKey(victimTile) + ".json": `{"k":1}`})
		},
	} {
		nowFunc = time.Now
		root := t.TempDir()
		writeWS(t, root, map[string]string{victimTile + "/index.html": "<html>v</html>", attackTile + "/xbin.json": `{}`})
		if _, err := Open(root); err != nil {
			t.Fatal(err)
		}
		setup(root)
		_ = os.RemoveAll(filepath.Join(root, filepath.FromSlash(victimTile)))
		if _, err := Open(root); err != nil { // marked absent
			t.Fatal(err)
		}
		nowFunc = func() time.Time { return time.Now().Add(pruneAfter + time.Hour) }
		r, err := Open(root)
		if err != nil {
			t.Fatal(err)
		}
		if h, _ := r.NameHolder(victimTile); h != victimTile {
			t.Errorf("%s: the claim went (holder %q)", name, h)
		}
		if _, ok := r.Component(grindNested); ok {
			t.Errorf("%s: the ground directory took the name", name)
		}
	}
}

// U1: a store S3 refuses a new directory on (here an old log) is on the
// admins' list too.
func TestThirdReviewUnexplainedListMissesLogs(t *testing.T) {
	root := t.TempDir()
	writeWS(t, root, map[string]string{"apps/x/xbin.json": `{}`})
	if _, err := Open(root); err != nil {
		t.Fatal(err)
	}
	const p = "apps/comes-later"
	writeWS(t, root, map[string]string{".xbin/log/" + util.CompKey(p) + ".log": "old"})
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	writeWS(t, root, map[string]string{p + "/xbin.json": `{}`})
	_ = r.Rescan()
	nr, inert := r.NameRefusalOf(p)
	if !inert || !strings.Contains(strings.Join(r.UnexplainedState(), " "), strings.Join(nr.Unexplained, " ")) {
		t.Errorf("the refusal's cause %v is missing from the admins' list %v", nr.Unexplained, r.UnexplainedState())
	}
}

// Minor: the table says its version first, and one from a newer xbind is
// told apart from garbage.
func TestTableVersionFirstAndNewer(t *testing.T) {
	root := t.TempDir()
	writeWS(t, root, map[string]string{"apps/x/xbin.json": `{}`})
	if _, err := Open(root); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(root, "data", tileNamesFile))
	if !strings.HasPrefix(strings.TrimSpace(string(b)), `{`+"\n"+` "v": 2`) {
		t.Fatalf("the version isn't first: %.40q", b)
	}
	var f map[string]any
	_ = json.Unmarshal(b, &f)
	f["v"], f["future"] = 3, true
	nb, _ := json.Marshal(f)
	writeWS(t, root, map[string]string{"data/" + tileNamesFile: string(nb)})
	if _, err := Open(root); err == nil || !strings.Contains(err.Error(), "version 3, written by a newer xbind") {
		t.Fatalf("a newer table: %v", err)
	}
	writeWS(t, root, map[string]string{"data/" + tileNamesFile: `{"v":0}`})
	if _, err := Open(root); err == nil || !strings.Contains(err.Error(), "no xbind writes that") {
		t.Fatalf("a foreign table: %v", err)
	}
}
