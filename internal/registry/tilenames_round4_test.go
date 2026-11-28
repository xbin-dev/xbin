package registry

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/fsutil"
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

// The fourth review of d533e52d (proofs/sec-keys-review4/probes); each
// failed there (red-keys.log).

// A2: no terminal layer from before is ever attributed to a directory —
// one candidate, several, a candidate ground beside a short victim tile or
// nested in it, a directory made later: every one starts on its own DirKey
// layer, the old ones stay on disk untouched, counted for admins.
func TestOldSubdirLayersAreNeverAttributed(t *testing.T) {
	root := t.TempDir()
	writeWS(t, root, map[string]string{
		"apps/xbin.json":          `{}`, // a short victim tile…
		attackTile + "/xbin.json": `{}`, // …and mallory's nested in it (TestZZR4AliasStolenFromParentTile)
		attackDir + "/a.txt":      "a",
		"apps/x/xbin.json":        `{}`,
		"apps/x/src/a":            "a", // one candidate, a legitimate one
		".xbin/term/" + util.CompKey(victimDir) + "/upper/etc/victim-secret": "s3cr",
		".xbin/term/" + util.CompKey("apps/x/src") + "/upper/etc/mine":       "mine",
		".xbin/term/" + util.CompKey("apps") + "/upper/etc/tile":             "tile",
	})
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{attackDir, "apps/x/src", victimDir} {
		if k, _ := r.LayerKey(d); k == util.CompKey(d) || k == util.CompKey(victimDir) {
			t.Errorf("%s mounts an old layer (%s)", d, k)
		}
	}
	if k, _ := r.LayerKey("apps"); k != util.CompKey("apps") {
		t.Errorf("a tile's own layer: %s", k)
	}
	if _, n := r.UnexplainedLayers(); n != 2 {
		t.Errorf("%d old layers counted, want 2", n)
	}
	for _, rel := range []string{".xbin/term/" + util.CompKey(victimDir) + "/upper/etc/victim-secret", ".xbin/term/" + util.CompKey("apps/x/src") + "/upper/etc/mine"} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
			t.Errorf("%s: %v", rel, err)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(root, "data", tileNamesFile)); strings.Contains(string(b), `"layers"`) {
		t.Errorf("the table names layers: %s", b)
	}
}

// A2: a table of an unreleased round that named layers loads; they are
// ignored (one log line), the directory starts on its own layer.
func TestTableWithLayersLoadsAndIgnoresThem(t *testing.T) {
	root := t.TempDir()
	writeWS(t, root, map[string]string{"apps/x/xbin.json": `{}`, "apps/x/src/a": "a",
		"data/" + tileNamesFile: `{"v":2,"tiles":["apps/x"],"scopes":[],"layers":["apps/x/src"]}`})
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if k, _ := r.LayerKey("apps/x/src"); k != util.DirKey("apps/x", "apps/x/src") {
		t.Errorf("apps/x/src: %s", k)
	}
	if h, _ := r.NameHolder("apps/x/src"); h != "" {
		t.Errorf("the ignored layer holds a name: %q", h)
	}
}

// B4: a failure that says nothing on one tile's directory at the first boot
// keeps the first boot going — nothing written, every directory present
// known — so the tile is no newcomer once the disk is fine; a restart
// before a clean scan is again a first boot; the table is written once, by
// the first clean scan.
func TestZZR4FirstBootTransientOpenStrandsATile(t *testing.T) {
	root := t.TempDir()
	const tile = "apps/handmade" // no owner entry, no record
	writeWS(t, root, map[string]string{
		tile + "/xbin.json":                        `{"runtime":"go"}`,
		"apps/other/xbin.json":                     `{}`,
		".xbin/build/" + util.CompKey(tile) + "/x": "build",
		".xbin/log/" + util.CompKey(tile) + ".log": "log",
	})
	old := openDir
	defer func() { openDir = old }()
	openDir = func(d *fsutil.Dir, rel string) (*fsutil.Dir, error) {
		if rel == tile {
			return nil, &os.PathError{Op: "openat", Path: rel, Err: syscall.EIO}
		}
		return old(d, rel)
	}
	table := filepath.Join(root, "data", tileNamesFile)
	r, err := Open(root)
	if err != nil {
		t.Fatalf("first boot: %v", err)
	}
	if err := r.Rescan(); err != nil { // a second scan with the same error
		t.Fatal(err)
	}
	if _, err := os.Stat(table); !os.IsNotExist(err) {
		t.Fatalf("the table was written by a scan that couldn't read every tile: %v", err)
	}
	if r, err = Open(root); err != nil { // a restart before a clean scan: again a first boot
		t.Fatal(err)
	}
	if _, err := os.Stat(table); !os.IsNotExist(err) {
		t.Fatalf("the restart wrote the table: %v", err)
	}
	openDir = old // the disk is fine again
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.Component(tile); !ok {
		nr, _ := r.NameRefusalOf(tile)
		t.Fatalf("after a transient error at the first boot, %s isn't registered: %+v", tile, nr)
	}
	if nr := r.NameRefusals(); len(nr) != 0 {
		t.Fatalf("inert: %+v", nr)
	}
	b, err := os.ReadFile(table)
	if err != nil || !strings.Contains(string(b), tile) {
		t.Fatalf("the clean scan's table: %v %s", err, b)
	}
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	if b2, _ := os.ReadFile(table); string(b2) != string(b) {
		t.Errorf("the next scan rewrote the table")
	}
}

// Low (fourth review): the second boot changes nothing — an offloaded
// tile's claim (recorded, not on disk) is marked absent at the first.
func TestSecondBootLeavesTheTableAsItWas(t *testing.T) {
	root := t.TempDir()
	writeWS(t, root, map[string]string{"xbin.json": `{"schema":1,"lifecycle":{"apps/offloaded":"offloaded-full"}}`, "apps/x/xbin.json": `{}`})
	if _, err := Open(root); err != nil {
		t.Fatal(err)
	}
	b1, _ := os.ReadFile(filepath.Join(root, "data", tileNamesFile))
	if _, err := Open(root); err != nil {
		t.Fatal(err)
	}
	if b2, _ := os.ReadFile(filepath.Join(root, "data", tileNamesFile)); string(b2) != string(b1) {
		t.Errorf("the second boot changed the table:\n%s\n→\n%s", b1, b2)
	}
	if !strings.Contains(string(b1), `"absent"`) {
		t.Errorf("the offloaded tile isn't marked absent at the first boot: %s", b1)
	}
}
