package registry

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"

	"github.com/xbin-dev/xbin/internal/util"
)

// Sixth review 1(b): a ground newcomer beneath an unread mark, colliding with a
// registered tile elsewhere, is inert when the mark is read (the holder
// rule is not suspended by "admitted as known").
func TestR6GroundNewcomerBeneathUnreadMarkIsInert(t *testing.T) {
	for _, how := range []string{"open", "list"} {
		t.Run(how, func(t *testing.T) {
			root := t.TempDir()
			writeWS(t, root, map[string]string{
				victimTile + "/xbin.json": `{}`,
				attackTile + "/xbin.json": `{}`,
			})
			var heal func()
			if how == "open" {
				heal = failOpen(t, syscall.EIO, attackTile)
			} else {
				heal = failList(t, syscall.EIO, attackTile)
			}
			r, err := Open(root)
			if err != nil {
				t.Fatal(err)
			}
			if p := r.PendingDirs(); len(p) != 1 || !p[0].Unread {
				t.Fatalf("premise: %+v", p)
			}
			mustRegistered(t, r, victimTile)
			writeWS(t, root, map[string]string{grindNested + "/xbin.json": `{}`})
			if err := r.Rescan(); err != nil {
				t.Fatal(err)
			}
			if _, ok := r.Component(grindNested); ok {
				t.Fatal("the newcomer is registered while its directory is pending")
			}
			heal()
			if err := r.Rescan(); err != nil {
				t.Fatal(err)
			}
			nr := mustInert(t, r, grindNested)
			if nr.Holder != victimTile {
				t.Errorf("refusal: %+v", nr)
			}
			mustRegistered(t, r, victimTile)
			mustRegistered(t, r, attackTile)
			if h, _ := r.NameHolder(victimTile); h != victimTile {
				t.Errorf("holder now %q", h)
			}
		})
	}
}

// Sixth review 2: a later mark (a directory read before), a restart while it
// stands, then readable again: the tiles beneath it are absent meanwhile
// (as at v0.3.79), their claims stay, and they are registered again.
func TestR6RestartWhileLaterMarkThenReadable(t *testing.T) {
	root := t.TempDir()
	const grp = "apps/grp"
	writeWS(t, root, map[string]string{
		grp + "/a/xbin.json":                           `{}`,
		grp + "/b/index.html":                          `<html/>`,
		"apps/c/xbin.json":                             `{}`,
		".xbin/build/" + util.CompKey(grp+"/a") + "/x": "b",
	})
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(filepath.Join(root, "data", tileNamesFile))
	heal := failList(t, syscall.EIO, grp)
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	mustRegistered(t, r, grp+"/a") // kept as read before
	mustRegistered(t, r, grp+"/b")
	if r, err = Open(root); err != nil { // restart while it stands
		t.Fatal(err)
	}
	for _, p := range []string{grp + "/a", grp + "/b"} {
		if _, ok := r.Component(p); ok {
			t.Logf("%s registered after a restart while pending", p)
		} else {
			t.Logf("%s absent after a restart while pending (as v0.3.79)", p)
		}
		if h, _ := r.NameHolder(p); h != p {
			t.Errorf("%s's claim went while pending: %q", p, h)
		}
	}
	if p := r.PendingDirs(); len(p) != 1 || p[0].Unread {
		t.Fatalf("pending after restart: %+v", p)
	}
	heal()
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	mustRegistered(t, r, grp+"/a")
	mustRegistered(t, r, grp+"/b")
	mustRegistered(t, r, "apps/c")
	if len(r.NameRefusals()) != 0 {
		t.Errorf("refusals: %+v", r.NameRefusals())
	}
	after, _ := os.ReadFile(filepath.Join(root, "data", tileNamesFile))
	if string(before) != string(after) {
		t.Logf("table before the mark:\n%s\nafter it was read again:\n%s", before, after)
		f := tableOf(t, root)
		if len(f.Pending) != 0 {
			t.Errorf("mark left: %+v", f.Pending)
		}
	}
	// a second scan and a restart change nothing
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	if r, err = Open(root); err != nil {
		t.Fatal(err)
	}
	again, _ := os.ReadFile(filepath.Join(root, "data", tileNamesFile))
	if string(again) != string(after) {
		t.Errorf("a quiet scan + restart rewrote the table")
	}
}

// Sixth review: tiles beneath an unread mark hold no claim until it is read; a
// colliding path claimed meanwhile (a creation route's claim, or a walked
// newcomer outside the mark) takes the name, and the tile that was there
// before the upgrade is inert once read.
func TestR6UnreadMarkLeavesPreexistingTileUnclaimed(t *testing.T) {
	for _, how := range []string{"route-claim", "walked"} {
		t.Run(how, func(t *testing.T) {
			root := t.TempDir()
			// the victim sits in a directory the first boot can't list
			victim := victimTile // apps/customer-support-desk
			pend := victim
			files := map[string]string{
				victim + "/xbin.json":     `{}`,
				attackTile + "/xbin.json": `{}`,
			}
			writeWS(t, root, files)
			heal := failList(t, syscall.EIO, pend)
			r, err := Open(root)
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := r.Component(victim); ok {
				t.Fatal("premise: the victim is registered")
			}
			if h, _ := r.NameHolder(victim); h != "" {
				t.Fatalf("premise: victim's name held by %q", h)
			}
			switch how {
			case "route-claim":
				var ny *NotYet
				if err := r.ClaimNew(siblingTile); !errors.As(err, &ny) || ny.Mark != pend {
					t.Fatalf("ClaimNew(%s) while a directory that may hold its name is unread: %v", siblingTile, err)
				}
				if err := r.ClaimNew("apps/elsewhere"); err != nil { // a name no path beneath it can derive
					t.Fatalf("an unrelated claim is held: %v", err)
				}
			case "walked":
				writeWS(t, root, map[string]string{grindNested + "/xbin.json": `{}`})
				if err := r.Rescan(); err != nil {
					t.Fatal(err)
				}
			}
			heal()
			if err := r.Rescan(); err != nil {
				t.Fatal(err)
			}
			if _, ok := r.Component(victim); !ok {
				nr, _ := r.NameRefusalOf(victim)
				t.Errorf("%s: the pre-upgrade tile is inert once read: %+v (%s)", how, nr, nr.Message(nil))
			}
			h, _ := r.NameHolder(victim)
			t.Logf("%s: holder of the victim's name: %q; refusals %v", how, h, slices.Collect(func(yield func(string) bool) {
				for _, nr := range r.NameRefusals() {
					if !yield(nr.Path) {
						return
					}
				}
			}))
		})
	}
}

// Sixth review 3: a '~' path given its CompKey claim (as a restore that claims
// it would) but no scope key claim: is its scope refused at the next scan?
func TestR6TildeClaimedCompKeyScope(t *testing.T) {
	root := t.TempDir()
	writeWS(t, root, map[string]string{"apps/other/xbin.json": `{}`})
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	const p = "apps/re~stored"
	r.names.mu.Lock()
	r.names.comp[util.CompKey(p)] = p
	r.names.gen++
	r.names.mu.Unlock()
	writeWS(t, root, map[string]string{p + "/xbin.json": `{}`, p + "/scope.json": `{"resources":{"q":{"type":"kv"}}}`})
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	mustRegistered(t, r, p)
	if sm, ok := r.Scopes()[p]; !ok || sm.Err != "" || len(sm.Resources) != 1 {
		t.Errorf("the scope of a '~' path holding its own storage name: %+v", sm)
	}
}

// Sixth review 3b: an offloaded '~' tile rooting a scope at the upgrade (its
// CompKey claimed as a recorded path), brought back afterwards: is its
// scope refused?
func TestR6OffloadedTildeScopeBack(t *testing.T) {
	root := t.TempDir()
	const p = "apps/off~scope"
	writeWS(t, root, map[string]string{
		"xbin.json":            `{"schema":1,"lifecycle":{"` + p + `":"offloaded-full"}}`,
		"apps/other/xbin.json": `{}`,
	})
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if h, _ := r.NameHolder(p); h != p {
		t.Fatalf("premise: recorded claim %q", h)
	}
	writeWS(t, root, map[string]string{
		"xbin.json":       `{"schema":1}`,
		p + "/xbin.json":  `{}`,
		p + "/scope.json": `{"resources":{"q":{"type":"kv"}}}`,
	})
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	mustRegistered(t, r, p)
	if sm, ok := r.Scopes()[p]; ok && sm.Err != "" {
		t.Errorf("the un-offloaded '~' tile's scope is refused: %s", sm.Err)
	}
}

// Sixth review 2: a newcomer appearing in the scan that reads an unread
// mark, sharing a storage name with a tile from before beneath it: the name
// is the one from before, the newcomer is refused (not contested).
func TestR6NewcomerInTheScanThatReadsTheMark(t *testing.T) {
	root := t.TempDir()
	writeWS(t, root, map[string]string{victimTile + "/xbin.json": `{}`, attackTile + "/xbin.json": `{}`})
	heal := failList(t, syscall.EIO, victimTile)
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	writeWS(t, root, map[string]string{grindNested + "/xbin.json": `{}`})
	heal()
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	mustRegistered(t, r, victimTile)
	if nr := mustInert(t, r, grindNested); nr.Holder != victimTile {
		t.Errorf("the newcomer: %+v", nr)
	}
}
