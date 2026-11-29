package registry

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/util"
)

// The review of 2026-11-27 (proofs/sec-keys-review-probes), ported to the
// API that closed them: each failed on 16870e9f (red-keys.log).

// F2: two paths sharing a name at the first boot are contested — refused
// both, until an admin assigns it. A session in one of them (it would have
// resolved into the attacker's tile) or any later scan never hands the
// name to one.
func TestReviewContestedNameTakenByClaimPath(t *testing.T) {
	root := t.TempDir()
	writeWS(t, root, map[string]string{
		victimTile + "/xbin.json":  `{"runtime":"go"}`,
		attackTile + "/xbin.json":  `{"runtime":"go"}`,
		grindNested + "/xbin.json": `{"runtime":"go"}`,
	})
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if k, ok := r.LayerKey(grindNested); ok {
		t.Fatalf("a terminal layer (%s) for the contested directory", k)
	}
	if k, ok := r.PrefsKey(grindNested); ok {
		t.Fatalf("a prefs bucket (%s) for the contested directory", k)
	}
	if _, _, ok := r.Resolve(grindNested); ok {
		t.Fatal("the contested directory resolves into the tile it sits in")
	}
	// the victim's owner renames it away: the name stays contested
	if err := os.Rename(filepath.Join(root, filepath.FromSlash(victimTile)), filepath.Join(root, "apps", "renamed")); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := r.Rescan(); err != nil {
			t.Fatal(err)
		}
		if _, in := r.Component(grindNested); in {
			t.Fatal("the last contender of a contested name got it")
		}
	}
	if err := r.ClaimNew(siblingTile); err == nil {
		t.Fatal("a create took a contested name")
	}
	r2, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, in := r2.Component(grindNested); in {
		t.Fatal("after a restart the last contender got the contested name")
	}
	if _, err := r2.AssignNames(grindNested, false); err != nil { // the admin decides
		t.Fatal(err)
	}
	if err := r2.Rescan(); err != nil {
		t.Fatal(err)
	}
	if _, in := r2.Component(grindNested); !in {
		t.Fatal("the assigned path isn't registered")
	}
}

// F2: a '~' directory refused as new never obtains its name by any route.
func TestReviewTildeRefusalBypassedByClaimPath(t *testing.T) {
	root := t.TempDir()
	writeWS(t, root, map[string]string{"apps/a/xbin.json": `{}`})
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	writeWS(t, root, map[string]string{"apps/a/x~y/xbin.json": `{}`})
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	if k, ok := r.LayerKey("apps/a/x~y"); ok {
		t.Fatalf("a terminal layer (%s) for a refused '~' directory", k)
	}
	if err := r.ClaimNew("apps/a/x~y"); err == nil {
		t.Fatal("a create took a '~' name")
	}
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.Component("apps/a/x~y"); ok {
		t.Error("a new '~' directory is registered")
	}
}

// F6: the first boot claims the names of paths xbind holds records for —
// here an offloaded-full tile, which has no directory to walk.
func TestReviewOffloadedTileNotClaimedAtFirstBoot(t *testing.T) {
	root := t.TempDir()
	writeWS(t, root, map[string]string{
		"xbin.json":               `{"schema":1,"lifecycle":{"` + victimTile + `":"offloaded-full"}}`,
		attackTile + "/xbin.json": `{}`,
	})
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if h, other := r.NameHolder(siblingTile); !other || h != victimTile {
		t.Fatalf("the offloaded tile's name at the first boot: %q %v", h, other)
	}
	if err := r.ClaimNew(siblingTile); err == nil {
		t.Fatal("a colliding create took an offloaded tile's name")
	}
	if _, other := r.NameHolder(victimTile); other {
		t.Fatal("the offloaded tile lost its own name")
	}
}

// F1: a path cut at byte 24 inside a UTF-8 character keeps its claim across
// a restart: the table stores paths, and the keys are recomputed. (Its
// vault keeps the removed tile's claim: one with nothing left is pruned.)
func TestReviewNonASCIIClaimSurvivesRestart(t *testing.T) {
	const tile = "apps/顧客サポートデスク" // byte 24 falls inside a 3-byte character
	root := t.TempDir()
	writeWS(t, root, map[string]string{tile + "/xbin.json": `{}`, "data/vault/" + util.CompKey(tile) + ".json": `{"K":"v"}`})
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if h, _ := r.NameHolder(tile); h != tile {
		t.Fatalf("premise: holder %q", h)
	}
	if err := os.RemoveAll(filepath.Join(root, "apps")); err != nil {
		t.Fatal(err)
	}
	r2, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if h, _ := r2.NameHolder(tile); h != tile {
		b, _ := os.ReadFile(filepath.Join(root, "data", tileNamesFile))
		t.Errorf("after a restart a removed tile's claim is gone (holder %q)\n%s", h, b)
	}
}

// F1 end to end: the victim keeps its name across a restart, the
// attacker's ground directory stays refused, and no store may be used for
// it.
func TestReviewNonASCIIRestartThenClaimPathTakesVictim(t *testing.T) {
	// the nested name was ground for this test (33 s, the reviewer's
	// grind_main.go: [a-z0-9] suffixes until sha256[:4] matched)
	const victim, attack, nested = "apps/顧客サポートデスク", "apps/顧客サポートデスク-notes", "apps/顧客サポートデスク-notes/g2y1s6ra"
	if a, b := util.CompKey(victim), util.CompKey(nested); a != b {
		t.Fatalf("premise: %s != %s", a, b)
	}
	root := t.TempDir()
	writeWS(t, root, map[string]string{victim + "/xbin.json": `{"runtime":"go"}`, attack + "/xbin.json": `{}`})
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	writeWS(t, root, map[string]string{nested + "/xbin.json": `{"runtime":"go"}`})
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	r2, err := Open(root) // xbind restarts
	if err != nil {
		t.Fatal(err)
	}
	if k, ok := r2.LayerKey(nested); ok {
		t.Errorf("a terminal layer (%s) for the attacker's directory after a restart", k)
	}
	if err := r2.Rescan(); err != nil {
		t.Fatal(err)
	}
	_, nIn := r2.Component(nested)
	_, vIn := r2.Component(victim)
	if nIn || !vIn {
		t.Errorf("after one restart: attacker's directory registered=%v, victim registered=%v (refusals %+v)", nIn, vIn, r2.NameRefusals())
	}
}

// F1, generally: any path — any bytes, valid UTF-8 or not, cut anywhere —
// comes back from the table as it went in, with its keys.
func TestTableRoundTripsAnyPath(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	root := t.TempDir()
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{}
	n := &r.names
	n.mu.Lock()
	for range 2000 {
		b := make([]byte, 1+rng.IntN(60))
		for i := range b {
			b[i] = byte(rng.IntN(256))
		}
		p := "apps/" + strings.ReplaceAll(string(b), "\x00", "x")
		if _, dup := n.comp[util.CompKey(p)]; dup {
			continue
		}
		n.comp[util.CompKey(p)] = p
		n.scope[util.ScopeKey(p)] = p
		want[p] = util.CompKey(p)
	}
	n.contested[util.CompKey("apps/\xff\xfe-contested")] = []string{"apps/\xff\xfe-contested"}
	n.gen++
	n.mu.Unlock()
	if err := n.save(root); err != nil {
		t.Fatal(err)
	}
	var n2 tileNames // read back as a restart reads it (a scan would prune these: none is on disk)
	if err := n2.load(root); err != nil {
		t.Fatal(err)
	}
	for p, k := range want {
		if got := n2.comp[k]; got != p {
			t.Fatalf("%q came back as %q", p, got)
		}
		if got := n2.scope[util.ScopeKey(p)]; got != p {
			t.Fatalf("scope %q came back as %q", p, got)
		}
	}
	if len(n2.comp) != len(want) {
		t.Fatalf("%d names, want %d", len(n2.comp), len(want))
	}
	if c := n2.contested[util.CompKey("apps/\xff\xfe-contested")]; len(c) != 1 || c[0] != "apps/\xff\xfe-contested" {
		t.Fatalf("the contested path: %q", c)
	}
}

// L5: a valid but empty table, or one of another version, is no first
// boot: it fails closed instead of making every '~' tile known.
func TestEmptyTableIsNoFirstBoot(t *testing.T) {
	for _, body := range []string{`{}`, `{"v":1,"comp":{}}`, `{"v":3}`} {
		root := t.TempDir()
		writeWS(t, root, map[string]string{"apps/a~b/xbin.json": `{}`, "data/" + tileNamesFile: body})
		if _, err := Open(root); err == nil {
			t.Errorf("a table %s was taken", body)
		}
	}
}

// F6, C6: at the first boot, state named after no tile or scope xbind knows
// is listed for admins — a sub-directory's layer from before among it (it
// is never attributed, fourth review A2); a tile's own isn't, nor a
// directory's layer named by DirKey.
func TestUnexplainedStateListed(t *testing.T) {
	root := t.TempDir()
	orphan := util.CompKey("apps/long-gone-tile-from-before")
	writeWS(t, root, map[string]string{
		"apps/x/xbin.json":  `{}`,
		"apps/x/sub/a.txt":  "a", // a directory whose layer from before is its own
		"apps/x/sub2/b.txt": "b",
		"data/vault/" + util.CompKey("apps/x") + ".json":             "{}",
		"data/vault/" + orphan + ".json":                             "{}",
		".xbin/build/" + orphan + "/bin":                             "x",
		".xbin/term/" + util.CompKey("apps/x/sub") + "/upper/etc/rc": "x",
		".xbin/log/" + orphan + ".log":                               "old", // the third review's U1: every store S3 refuses on
		"data/resources-enc/apps~gone/db/x":                          "x",
	})
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	writeWS(t, root, map[string]string{".xbin/term/" + util.DirKey("apps/x", "apps/x/sub2") + "/upper/rc": "x"}) // made by this version
	r.RefreshUnexplained()
	got := strings.Join(r.UnexplainedState(), " ")
	for _, want := range []string{"data/vault/" + orphan + ".json", ".xbin/build/" + orphan, ".xbin/log/" + orphan + ".log", "data/resources-enc/apps~gone"} {
		if !strings.Contains(got, want) {
			t.Errorf("not listed: %s (got %s)", want, got)
		}
	}
	if !strings.Contains(got, ".xbin/term/"+util.CompKey("apps/x/sub")) { // a sub-directory's layer from before: nobody's now
		t.Errorf("an old sub-directory layer isn't listed: %s", got)
	}
	for _, not := range []string{util.CompKey("apps/x") + ".json", util.DirKey("apps/x", "apps/x/sub2")} {
		if strings.Contains(got, not) {
			t.Errorf("listed though explained: %s", not)
		}
	}
}

// C5, S3: a scan moves nothing. A directory that would take a name new to
// it, under which xbind keeps state no claim explains (a removed tile's
// layer), stays inert with that state in place; one that comes back at a
// path it owns keeps its own.
func TestScanMovesNothingAndKeepsUnexplainedStateFromNewcomers(t *testing.T) {
	root := t.TempDir()
	writeWS(t, root, map[string]string{"apps/x/xbin.json": `{}`})
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	ck := util.CompKey("apps/new")
	writeWS(t, root, map[string]string{".xbin/term/" + ck + "/upper/etc/rc": "trojan", ".xbin/term/" + util.CompKey("apps/x") + "/upper/etc/rc": "mine"})
	writeWS(t, root, map[string]string{"apps/new/xbin.json": `{}`})
	if err := os.RemoveAll(filepath.Join(root, "apps", "x")); err != nil {
		t.Fatal(err)
	}
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	writeWS(t, root, map[string]string{"apps/x/xbin.json": `{}`}) // comes back at its own path
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.Component("apps/new"); ok {
		t.Fatal("a directory new to a name with a leftover layer under it is registered")
	}
	if nr, ok := r.NameRefusalOf("apps/new"); !ok || len(nr.Unexplained) == 0 || !strings.Contains(nr.Message(nil), "bx tile-names assign") {
		t.Fatalf("its refusal: %+v %q", nr, nr.Message(nil))
	}
	if b, _ := os.ReadFile(filepath.Join(root, ".xbin", "term", ck, "upper", "etc", "rc")); string(b) != "trojan" {
		t.Fatal("the leftover layer moved")
	}
	if b, _ := os.ReadFile(filepath.Join(root, ".xbin", "term", util.CompKey("apps/x"), "upper", "etc", "rc")); string(b) != "mine" {
		t.Fatal("a tile back at its own path lost its layer")
	}
	if _, err := os.Stat(filepath.Join(root, ".xbin", "aside")); !os.IsNotExist(err) {
		t.Fatalf("a scan moved something aside: %v", err)
	}
	if _, err := r.AssignNames("apps/new", false); err != nil { // an admin who knows it is apps/new's
		t.Fatal(err)
	}
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.Component("apps/new"); !ok {
		t.Fatal("assigned, still refused")
	}
}

// F5: a component inside an inert directory is inert with it, and a scope
// at or inside one provisions nothing.
func TestInsideInertIsInert(t *testing.T) {
	root := t.TempDir()
	writeWS(t, root, map[string]string{
		victimTile + "/xbin.json": `{}`,
		attackTile + "/xbin.json": `{}`,
	})
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	writeWS(t, root, map[string]string{
		grindNested + "/xbin.json":          `{}`,
		grindNested + "/scope.json":         scopeDB,
		grindNested + "/inner/xbin.json":    `{}`,
		grindNested + "/inner/backend/x.go": "package main\n",
	})
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	nr, ok := r.NameRefusalOf(grindNested + "/inner")
	if !ok || nr.Inside != grindNested {
		t.Fatalf("the component inside: %+v", nr)
	}
	if _, ok := r.Component(grindNested + "/inner"); ok {
		t.Fatal("a component inside an inert directory is registered")
	}
	if sm := r.Scopes()[grindNested]; sm == nil || len(sm.Resources) != 0 {
		t.Fatalf("the inert directory's scope: %+v", sm)
	}
}
