package registry

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/util"
)

// The confirm review of 40efdace (proofs/sec-keys-review2-probes) and the
// round-3 design: each failed on 40efdace, or is new with it
// (red-keys.log).

const (
	victimDir = "apps/customer-support-desk/src"           // a plain directory of the victim's tile
	attackDir = "apps/customer-support-desk-notes/2e0h12j" // one ground to its CompKey (apps~customer-support-de-497f843f)
)

func TestRound3PairsCollide(t *testing.T) {
	if util.CompKey(victimDir) != util.CompKey(attackDir) || util.CompKey(grindNested) != util.CompKey(victimTile) {
		t.Fatal("premise: the ground pairs don't collide")
	}
}

// S3: a tile removed before the upgrade, known to xbind by nothing but its
// vault file, is not claimed at the first boot (only listed). A writer of a
// sibling grinds a nested tile to its name: the scan keeps it inert until an
// admin assigns it — the vault file is never the newcomer's on its own.
func TestReview2UnexplainedVaultTakenByScan(t *testing.T) {
	root := t.TempDir()
	vault := "data/vault/" + util.CompKey(victimTile) + ".json"
	writeWS(t, root, map[string]string{attackTile + "/xbin.json": `{"runtime":"go"}`, vault: `{"API_KEY":"victim"}`})
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if u := r.UnexplainedState(); !slices.Contains(u, vault) {
		t.Fatalf("premise: unexplained %v", u)
	}
	writeWS(t, root, map[string]string{grindNested + "/xbin.json": `{"runtime":"go"}`})
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.Component(grindNested); ok {
		t.Fatalf("a ground nested tile is registered by the scan and its vault file is the removed tile's (%s)", util.CompKey(grindNested))
	}
	nr, ok := r.NameRefusalOf(grindNested)
	if !ok || !slices.Contains(nr.Unexplained, vault) || strings.Contains(nr.Message(nil), "remove it") {
		t.Fatalf("its refusal: %+v %q", nr, nr.Message(nil))
	}
	if _, _, ok := r.Resolve(grindNested + "/x"); ok {
		t.Fatal("the inert directory resolves into its parent")
	}
}

// S2: the table never fails a boot for its size, a new directory over 1 KiB
// is inert (no claim), and the claims of directories that are gone and left
// nothing are dropped: the table shrinks back.
func TestReview2TableBloat(t *testing.T) {
	root := t.TempDir()
	writeWS(t, root, map[string]string{"apps/mine/xbin.json": `{}`})
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	long := "apps/mine"
	for range 5 {
		long += "/" + strings.Repeat("d", 250)
	}
	files := map[string]string{long + "/index.html": "<html>"}
	for i := range 300 {
		files[fmt.Sprintf("apps/mine/many/%s%03d/index.html", strings.Repeat("x", 150), i)] = "<html>"
	}
	writeWS(t, root, files)
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	if nr, ok := r.NameRefusalOf(long); !ok || !nr.TooLong {
		t.Fatalf("a new %d-byte directory: %+v", len(long), nr)
	}
	if h, _ := r.NameHolder(long); h != "" {
		t.Fatal("the too-long directory claimed its name")
	}
	if c, _, _ := r.NameClaimCount(); c != 301 {
		t.Fatalf("%d claims, want 301", c)
	}
	if err := os.RemoveAll(filepath.Join(root, "apps", "mine", "many")); err != nil {
		t.Fatal(err)
	}
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	if c, _, _ := r.NameClaimCount(); c != 301 {
		t.Fatalf("%d claims at once after the directories went, want 301 (gone for 30 days and a restart first)", c)
	}
	if _, err := Open(root); err != nil { // a restart: not 30 days yet
		t.Fatal(err)
	}
	defer func(old func() time.Time) { nowFunc = old }(nowFunc)
	nowFunc = func() time.Time { return time.Now().Add(pruneAfter + time.Hour) }
	r, err = Open(root) // a restart 30 days later
	if err != nil {
		t.Fatal(err)
	}
	if c, _, _ := r.NameClaimCount(); c != 1 {
		t.Fatalf("%d claims after the directories went, want 1", c)
	}
	b, _ := os.ReadFile(filepath.Join(root, "data", tileNamesFile))
	if strings.Contains(string(b), "many") {
		t.Fatal("the table on disk still holds them")
	}
	// a large table loads (here 120k claims, ~14 MB): never a boot failure
	f := namesFile{V: tileNamesVersion}
	owners := map[string]string{}
	for i := range 120_000 {
		p := fmt.Sprintf("apps/%06d/gone/%s", i, strings.Repeat("g", 100)) // distinct first 24 bytes: no two share a CompKey
		f.Tiles = append(f.Tiles, p)
		owners[p] = "user:u" // recorded: kept
	}
	data, _ := json.Marshal(f)
	writeWS(t, root, map[string]string{"data/" + tileNamesFile: string(data)})
	data, _ = json.Marshal(map[string]any{"owners": owners})
	writeWS(t, root, map[string]string{"data/users.json": string(data)})
	r2, err := Open(root)
	if err != nil {
		t.Fatalf("a table of %d bytes fails the boot: %.200v", len(data), err)
	}
	if c, _, _ := r2.NameClaimCount(); c != 120_001 {
		t.Fatalf("%d claims", c)
	}
}

// S2, C7: a tile already registered keeps working whatever its length: its
// layer and prefs bucket keep their names.
func TestReview2LongTileUsePathName(t *testing.T) {
	root := t.TempDir()
	long := "apps"
	for range 5 {
		long += "/" + strings.Repeat("p", 240)
	}
	writeWS(t, root, map[string]string{long + "/xbin.json": `{}`})
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := r.Component(long); !ok {
		t.Fatal("premise")
	}
	if k, ok := r.LayerKey(long); !ok || k != util.CompKey(long) {
		t.Errorf("a registered tile of %d bytes: its terminal layer %q %v", len(long), k, ok)
	}
	if k, ok := r.PrefsKey(long); !ok || k != util.CompKey(long) {
		t.Errorf("a registered tile of %d bytes: its prefs bucket %q %v", len(long), k, ok)
	}
	if k, ok := r.LayerKey(long + "/sub"); !ok || k != util.DirKey(long, long+"/sub") {
		t.Errorf("a directory of it: %q %v", k, ok)
	}
}

// Item 3: a store named after a directory is DirKey(tile, directory) — a
// plain directory ground to a victim tile's CompKey, or to another plain
// directory's, shares nothing with it. A tile's own keeps its CompKey.
func TestDirectoryStoreNamesAreInjective(t *testing.T) {
	root := t.TempDir()
	writeWS(t, root, map[string]string{
		victimTile + "/xbin.json": `{}`,
		attackTile + "/xbin.json": `{}`,
		grindNested + "/a.txt":    "a",
		victimDir + "/a.txt":      "a",
		attackDir + "/a.txt":      "a",
	})
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	for _, d := range []string{victimTile, attackTile, grindNested, victimDir, attackDir} {
		lk, lok := r.LayerKey(d)
		pk, pok := r.PrefsKey(d)
		if !lok || !pok || lk != pk {
			t.Fatalf("%s: layer %q %v, prefs %q %v", d, lk, lok, pk, pok)
		}
		if o, dup := names[lk]; dup {
			t.Errorf("%s and %s share the store name %s", d, o, lk)
		}
		names[lk] = d
	}
	if k, _ := r.LayerKey(victimTile); k != util.CompKey(victimTile) {
		t.Errorf("the tile's own layer: %s", k)
	}
	if k, _ := r.LayerKey(grindNested); k == util.CompKey(victimTile) || k != util.DirKey(attackTile, grindNested) {
		t.Errorf("the ground directory's layer: %s", k)
	}
	for k := range names {
		if _, isDir := util.DirKeyTile(k); isDir == (k == util.CompKey(names[k])) {
			t.Errorf("%s: a store name of the wrong shape for %s", k, names[k])
		}
	}
	// a path in no tile has no layer; an unregistered path keeps CompKey prefs only while no other path holds it
	if _, ok := r.LayerKey("apps/nowhere/x"); ok {
		t.Error("a layer for a path in no tile")
	}
	if k, ok := r.PrefsKey("apps/just-written"); !ok || k != util.CompKey("apps/just-written") {
		t.Errorf("a tile waiting for its scan: %q %v", k, ok)
	}
	if k, ok := r.PrefsKey(siblingTile); ok {
		t.Errorf("an unregistered path ground to a tile's name gets its bucket %s", k)
	}
}

// Item 3, the one-time alias: at the first boot an old layer whose CompKey
// exactly one directory inside a tile has stays that directory's; two
// candidates — none; a directory made after the first boot never gets one;
// and the aliased name is the directory's claim (a ground tile is refused).
func TestFirstBootLayerAlias(t *testing.T) {
	root := t.TempDir()
	one, gone := "apps/x/src", "apps/x/removed-before"
	writeWS(t, root, map[string]string{
		"apps/x/xbin.json":        `{}`,
		victimTile + "/xbin.json": `{}`,
		attackTile + "/xbin.json": `{}`,
		one + "/main.go":          "package main",
		victimDir + "/a.txt":      "a",
		attackDir + "/a.txt":      "a",
		".xbin/term/" + util.CompKey(one) + "/upper/etc/mine":       "one",
		".xbin/term/" + util.CompKey(victimDir) + "/upper/etc/s3cr": "victim",
		".xbin/term/" + util.CompKey(gone) + "/upper/etc/x":         "gone",
		".xbin/term/" + util.CompKey("apps/x") + "/upper/etc/tile":  "tile",
	})
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if k, _ := r.LayerKey(one); k != util.CompKey(one) {
		t.Errorf("one candidate: %s's layer is %s, not its old one", one, k)
	}
	if k, _ := r.LayerKey("apps/x"); k != util.CompKey("apps/x") {
		t.Errorf("the tile's own: %s", k)
	}
	for _, d := range []string{victimDir, attackDir} {
		if k, _ := r.LayerKey(d); k == util.CompKey(victimDir) {
			t.Errorf("two candidates: %s mounts the old layer", d)
		}
	}
	u := strings.Join(r.UnexplainedState(), " ")
	for _, k := range []string{util.CompKey(victimDir), util.CompKey(gone)} {
		if !strings.Contains(u, ".xbin/term/"+k) {
			t.Errorf("the unattributed layer %s isn't listed: %s", k, u)
		}
	}
	if strings.Contains(u, util.CompKey(one)) {
		t.Errorf("the attributed layer is listed: %s", u)
	}
	// a directory made later, with the removed directory's name: no alias, ever
	writeWS(t, root, map[string]string{gone + "/a.txt": "a"})
	for range 2 {
		if r, err = Open(root); err != nil {
			t.Fatal(err)
		}
	}
	if k, _ := r.LayerKey(gone); k != util.DirKey("apps/x", gone) {
		t.Errorf("a directory after the first boot: %s", k)
	}
	b, _ := os.ReadFile(filepath.Join(root, "data", tileNamesFile))
	var f namesFile
	if err := json.Unmarshal(b, &f); err != nil || !slices.Equal(f.Layers, []string{one}) {
		t.Fatalf("the table's layers: %v %s", err, b)
	}
	// the aliased name is the directory's: a tile ground to it is refused
	if h, other := r.NameHolder(one); other || h != one {
		t.Fatalf("NameHolder(%s) = %q %v", one, h, other)
	}
	// the directory becomes a nested tile: it keeps the layer (its own name)
	writeWS(t, root, map[string]string{one + "/xbin.json": `{}`})
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.Component(one); !ok {
		t.Fatalf("the aliased directory as a tile: %+v", r.NameRefusals())
	}
	if k, _ := r.LayerKey(one); k != util.CompKey(one) {
		t.Errorf("as a tile: %s", k)
	}
	// nothing renamed, moved or deleted
	for _, k := range []string{util.CompKey(one), util.CompKey(victimDir), util.CompKey(gone), util.CompKey("apps/x")} {
		if _, err := os.Stat(filepath.Join(root, ".xbin", "term", k, "upper")); err != nil {
			t.Errorf("layer %s: %v", k, err)
		}
	}
}

// Item 3, S3: a directory ground to the CompKey of an unattributed old
// layer (two candidates at the first boot) that becomes a tile later stays
// inert — the victim directory's layer is nobody's on its own.
func TestUnattributedLayerNotTakenByALaterTile(t *testing.T) {
	root := t.TempDir()
	writeWS(t, root, map[string]string{
		victimTile + "/xbin.json": `{}`,
		attackTile + "/xbin.json": `{}`,
		victimDir + "/a.txt":      "a",
		attackDir + "/a.txt":      "a",
		".xbin/term/" + util.CompKey(victimDir) + "/upper/etc/victim-secret": "s3cr3t",
	})
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	writeWS(t, root, map[string]string{attackDir + "/xbin.json": `{}`})
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.Component(attackDir); ok {
		t.Fatal("the ground directory became a tile with the victim directory's layer as its own")
	}
	if nr, _ := r.NameRefusalOf(attackDir); !slices.Contains(nr.Unexplained, ".xbin/term/"+util.CompKey(victimDir)) {
		t.Fatalf("its refusal: %+v", nr)
	}
}

// Item 3, downgrade-shaped state: the new xbind ran (a table, DirKey
// layers), then an older one (CompKey layers of directories, a tile made
// without a claim), then the new one again. The DirKey layer is used again,
// the old-style one made while downgraded is never aliased (listed), a tile
// made while downgraded with a vault stays inert (S3), one without state
// registers.
func TestDowngradeShapedState(t *testing.T) {
	root := t.TempDir()
	writeWS(t, root, map[string]string{"apps/x/xbin.json": `{}`, "apps/x/sub/a": "a"})
	if _, err := Open(root); err != nil {
		t.Fatal(err)
	}
	newLayer := ".xbin/term/" + util.DirKey("apps/x", "apps/x/sub") + "/upper/etc/new"
	writeWS(t, root, map[string]string{
		newLayer: "made after the upgrade",
		".xbin/term/" + util.CompKey("apps/x/sub") + "/upper/etc/old": "made while downgraded",
		"apps/made-on-old/xbin.json":                                  `{}`,
		"data/vault/" + util.CompKey("apps/made-on-old") + ".json":    `{"K":"v"}`,
		"apps/plain-on-old/xbin.json":                                 `{}`,
	})
	r, err := Open(root) // the next upgrade
	if err != nil {
		t.Fatal(err)
	}
	if k, _ := r.LayerKey("apps/x/sub"); ".xbin/term/"+k+"/upper/etc/new" != newLayer {
		t.Errorf("the directory's layer after the re-upgrade: %s", k)
	}
	if !slices.Contains(r.UnexplainedState(), ".xbin/term/"+util.CompKey("apps/x/sub")) {
		t.Errorf("the downgrade's layer isn't listed: %v", r.UnexplainedState())
	}
	if nr, ok := r.NameRefusalOf("apps/made-on-old"); !ok || len(nr.Unexplained) == 0 {
		t.Errorf("a tile made while downgraded, with a vault: %+v", nr)
	}
	if _, ok := r.Component("apps/plain-on-old"); !ok {
		t.Error("a tile made while downgraded, with nothing under its name, isn't registered")
	}
}

// S8: an inert directory inside a tile is never part of the tile's
// checkpoints and deployments, like a registered nested component.
func TestNestedInListsInertEntries(t *testing.T) {
	root := t.TempDir()
	writeWS(t, root, map[string]string{victimTile + "/xbin.json": `{}`, attackTile + "/xbin.json": `{}`, attackTile + "/real/xbin.json": `{}`})
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	writeWS(t, root, map[string]string{grindNested + "/index.html": "<html>"})
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	got := r.NestedIn(attackTile)
	if !slices.Equal(got, []string{"nbab02it0", "real"}) {
		t.Fatalf("NestedIn: %v", got)
	}
}

// Prune: a claim a creation route has just made for a tile not written yet
// survives the scans that run meanwhile; one whose path went and left
// nothing goes.
func TestPruneLeavesARouteClaim(t *testing.T) {
	root := t.TempDir()
	writeWS(t, root, map[string]string{"apps/a/xbin.json": `{}`})
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.RemoveAll(filepath.Join(root, "apps", "a"))
	if err := r.ClaimNew("apps/a"); err != nil { // re-created while the scan below hasn't seen it go
		t.Fatal(err)
	}
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	if h, _ := r.NameHolder("apps/a"); h != "apps/a" {
		t.Fatal("a route's fresh claim was pruned")
	}
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	r2, err := Open(root) // the next process marks it absent
	if err != nil {
		t.Fatal(err)
	}
	if h, _ := r2.NameHolder("apps/a"); h != "apps/a" {
		t.Fatal("a claim went at the first restart")
	}
	defer func(old func() time.Time) { nowFunc = old }(nowFunc)
	nowFunc = func() time.Time { return time.Now().Add(pruneAfter + time.Hour) }
	r3, err := Open(root) // 30 days later
	if err != nil {
		t.Fatal(err)
	}
	if h, _ := r3.NameHolder("apps/a"); h != "" {
		t.Fatal("a claim with nothing under it, gone 30 days, outlived a restart")
	}
}

// A table that contradicts itself fails closed; one that only parses
// oddly-named paths doesn't.
func TestContradictoryTableFailsClosed(t *testing.T) {
	for name, f := range map[string]namesFile{
		"two tiles":          {V: 2, Tiles: []string{victimTile, siblingTile}},
		"a tile and a layer": {V: 2, Tiles: []string{victimTile}, Layers: []string{grindNested}},
		"held and contested": {V: 2, Tiles: []string{victimTile}, Contested: []string{siblingTile, grindNested}},
	} {
		root := t.TempDir()
		b, _ := json.Marshal(f)
		writeWS(t, root, map[string]string{"data/" + tileNamesFile: string(b)})
		if _, err := Open(root); err == nil {
			t.Errorf("%s: the table was taken", name)
		}
	}
}

// Point 6 of the confirm review: a base-shaped workspace opened twice by
// this version — nothing renamed, moved or deleted; the one new file is the
// table.
func TestReview2UpgradeTwiceDiff(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"xbin.json":                            `{"schema":1,"lifecycle":{"apps/offloaded-tile":"offloaded-full"}}`,
		"apps/a/xbin.json":                     `{"runtime":"go"}`,
		"apps/a/nested/xbin.json":              `{}`,
		"apps/a/docs/page/index.html":          `<html>`,
		"apps/a/src/deep/x.go":                 "package x",
		"apps/b-long-path-of-a-tile/xbin.json": `{}`,
		"data/users.json":                      `{"owners":{"apps/a":"user:alice"}}`,
	}
	for _, p := range []string{"apps/a", "apps/a/nested", "apps/a/src", "apps/a/src/deep", "apps/offloaded-tile", "apps/deleted-long-path-tile-x", "apps/b-long-path-of-a-tile"} {
		ck := util.CompKey(p)
		files[".xbin/term/"+ck+"/upper/etc/x"] = "x"
		files["data/prefs/"+util.CompKey("alice")+"/"+ck+".json"] = "{}"
		files["data/vault/"+ck+".json"] = "{}"
		files[".xbin/build/"+ck+"/bin"] = "x"
	}
	writeWS(t, root, files)
	names := func() map[string]bool {
		out := map[string]bool{}
		_ = filepath.WalkDir(root, func(p string, _ fs.DirEntry, _ error) error {
			rel, _ := filepath.Rel(root, p)
			out[rel] = true
			return nil
		})
		return out
	}
	before := names()
	for range 2 {
		r, err := Open(root)
		if err != nil {
			t.Fatal(err)
		}
		if nr := r.NameRefusals(); len(nr) > 0 {
			t.Errorf("refusals: %+v", nr)
		}
	}
	after := names()
	for n := range before {
		if !after[n] {
			t.Errorf("gone: %s", n)
		}
	}
	for n := range after {
		if !before[n] && n != "data/"+tileNamesFile {
			t.Errorf("new: %s", n)
		}
	}
}

func r3Exists(root, rel string) bool {
	_, err := os.Lstat(filepath.Join(root, filepath.FromSlash(rel)))
	return err == nil
}

// r3Plant puts a tile's state under its names, as sessions, builds and
// secrets leave it.
func r3Plant(t *testing.T, root, path string) []string {
	ck := util.CompKey(path)
	rels := []string{".xbin/term/" + ck + "/upper/usr/bin/tool", ".xbin/env/" + ck + "/u/upper/x", ".xbin/build/" + ck + "/bin", ".xbin/log/" + ck + ".log", "data/vault/" + ck + ".json"}
	for _, rel := range rels {
		writeWS(t, root, map[string]string{rel: "state"})
	}
	return rels
}

// R2 (confirm review): a tile removed and restored (git checkout, a branch
// switch), across a restart, keeps all its state, and nothing moves.
func TestReview2RemoveReaddKeepsState(t *testing.T) {
	root := t.TempDir()
	writeWS(t, root, map[string]string{"apps/x/xbin.json": `{}`})
	rels := r3Plant(t, root, "apps/x")
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.RemoveAll(filepath.Join(root, "apps", "x"))
	_ = r.Rescan()
	r2, _ := Open(root) // a restart while removed
	writeWS(t, root, map[string]string{"apps/x/xbin.json": `{}`})
	_ = r2.Rescan()
	if _, ok := r2.Component("apps/x"); !ok {
		t.Fatalf("not registered again: %+v", r2.NameRefusals())
	}
	for _, rel := range rels {
		if !r3Exists(root, rel) {
			t.Errorf("lost %s", rel)
		}
	}
	if r3Exists(root, ".xbin/aside") {
		t.Error("something was moved aside")
	}
}

// R3, R4, R5 (confirm review): the scans of legitimate flows move nothing.
// R3: a directory's layer from before, the directory becoming a tile — its
// own (the first boot attributed it). R5: a tile removed before the upgrade
// (no record), restored after; R4: a tile an older xbind made — both with
// state under their names nothing explains: inert until an admin assigns
// them, everything in place.
func TestReview2StateMovedAsideOnLegitFlows(t *testing.T) {
	for _, tc := range []struct {
		name, path string
		registered bool
	}{
		{"R3 pre-upgrade subdir layer, dir becomes a tile", "apps/x/sub", true},
		{"R5 removed before the upgrade, restored after", "apps/gone", false},
		{"R4 created while downgraded", "apps/made-on-old", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeWS(t, root, map[string]string{"apps/x/xbin.json": `{}`})
			_ = os.MkdirAll(filepath.Join(root, "apps", "x", "sub"), 0o755)
			var rels []string
			if tc.name[:2] == "R3" { // a directory's CompKey names only its layer
				rels = []string{".xbin/term/" + util.CompKey(tc.path) + "/upper/usr/bin/tool"}
				writeWS(t, root, map[string]string{rels[0]: "state"})
			} else {
				rels = r3Plant(t, root, tc.path)
			}
			r, err := Open(root) // the first boot of the upgrade (R4: of an earlier one)
			if err != nil {
				t.Fatal(err)
			}
			writeWS(t, root, map[string]string{tc.path + "/xbin.json": `{}`})
			if tc.name[:2] == "R4" {
				r, _ = Open(root) // the re-upgrade's boot
			} else {
				_ = r.Rescan()
			}
			if _, ok := r.Component(tc.path); ok != tc.registered {
				t.Errorf("registered %v, want %v (%+v)", ok, tc.registered, r.NameRefusals())
			}
			for _, rel := range rels {
				if !r3Exists(root, rel) {
					t.Errorf("moved: %s", rel)
				}
			}
			if r3Exists(root, ".xbin/aside") {
				t.Error("a scan moved something aside")
			}
		})
	}
}

// R10 (confirm review): a contested name stays contested after both
// parties are renamed away and a restart; a third path gets it neither by
// create nor by scan.
func TestReview2ContestStickyAfterBothGone(t *testing.T) {
	root := t.TempDir()
	writeWS(t, root, map[string]string{victimTile + "/xbin.json": `{}`, siblingTile + "/xbin.json": `{}`, attackTile + "/xbin.json": `{}`})
	if _, err := Open(root); err != nil {
		t.Fatal(err)
	}
	_ = os.RemoveAll(filepath.Join(root, filepath.FromSlash(victimTile)))
	_ = os.RemoveAll(filepath.Join(root, filepath.FromSlash(siblingTile)))
	r, _ := Open(root)
	if err := r.ClaimNew(victimTile); err == nil {
		t.Error("the victim's own path re-created took the contested name")
	}
	writeWS(t, root, map[string]string{grindNested + "/xbin.json": `{}`})
	_ = r.Rescan()
	if _, ok := r.Component(grindNested); ok {
		t.Error("a third path took the contested name by scan")
	}
}

// R9 (confirm review): a path that isn't UTF-8 keeps its claim across a
// removal and a restart while its state is left.
func TestReview2NonUTF8Sticky(t *testing.T) {
	victim := "apps/\xff\xfe-customer-support-desk-x"
	root := t.TempDir()
	writeWS(t, root, map[string]string{victim + "/xbin.json": `{}`, "data/vault/" + util.CompKey(victim) + ".json": `{"K":"v"}`})
	if _, err := Open(root); err != nil {
		t.Fatal(err)
	}
	_ = os.RemoveAll(filepath.Join(root, "apps"))
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if h, _ := r.NameHolder(victim); h != victim {
		t.Errorf("holder %q", h)
	}
}

// Item 3: the one directory with an old layer's name doesn't get it when
// more than a layer is kept under the name (a vault, a build: a removed
// tile's, not a directory's) — else a directory ground before the upgrade
// to an unrecorded removed tile's name would take its vault as a tile.
func TestAliasNeverTakesARemovedTilesName(t *testing.T) {
	root := t.TempDir()
	ck := util.CompKey(victimTile) // removed before the upgrade, no record left
	writeWS(t, root, map[string]string{
		attackTile + "/xbin.json":           `{}`,
		grindNested + "/a.txt":              "her directory, ground to the removed tile's name",
		".xbin/term/" + ck + "/upper/etc/x": "the removed tile's layer",
		"data/vault/" + ck + ".json":        `{"API_KEY":"victim"}`,
	})
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if k, _ := r.LayerKey(grindNested); k == ck {
		t.Fatal("her directory mounts the removed tile's layer")
	}
	writeWS(t, root, map[string]string{grindNested + "/xbin.json": `{}`})
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.Component(grindNested); ok {
		t.Fatal("her directory became a tile holding the removed tile's vault")
	}
}
