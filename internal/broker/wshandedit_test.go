package broker

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/tiledelete"
)

// savedInBetween has a person save root's xbin.json, once, in the middle of the
// next change of it: edit is given the file's text and answers what they save.
func savedInBetween(t *testing.T, root string, edit func(text string) string) {
	t.Helper()
	did := false
	t.Cleanup(registry.SetManifestHookForTests(func() {
		if did {
			return
		}
		did = true
		p := filepath.Join(root, "xbin.json")
		b, err := os.ReadFile(p)
		if err == nil {
			err = os.WriteFile(p, []byte(edit(string(b))), 0o644)
		}
		if err != nil {
			t.Error(err)
		}
	}))
}

// addImport is a hand edit that has nothing to do with the change it lands in.
func addImport(text string) string {
	return strings.Replace(text, "{", `{"importMap":{"hand":"/c/apps/a/hand.js"},`, 1)
}

// A transfer unbinds what the new owner may not have. Made again on a file
// somebody saved in the middle of it, it says each slot once, and what they
// saved is kept.
func TestTransferUnbindsBesideAHandEdit(t *testing.T) {
	b, st := transferFixture(t)
	rep := b.transferPreview(principalFor(t, st, "bob"), st, "apps/email", "org:locked")
	if len(rep.DeadBind) != 1 {
		t.Fatalf("deadBindings = %+v", rep.DeadBind)
	}
	savedInBetween(t, b.Reg.Root, addImport)
	if got := b.executeTransferEffects("apps/email", rep); !slices.Equal(got, []string{"net"}) {
		t.Errorf("unbound %v, want net once", got)
	}
	ws := b.Reg.Workspace()
	if ws.ImportMap["hand"] == "" || len(ws.Bindings["apps/email"]["net"]) != 0 {
		t.Errorf("imports %v, bindings %v", ws.ImportMap, ws.Bindings["apps/email"])
	}
}

// Deleting a tile writes down its rows of xbin.json, for its restore, and takes
// them out. The rows it finds aren't those it wrote down (a person's edit no scan
// has read yet), and in the middle of that the person takes the edit back: the
// rows go, and are still on record.
func TestTileDeleteRowsBesideHandEdits(t *testing.T) {
	f := newDelFx(t)
	grants := func() int {
		ws := f.b.Reg.Workspace()
		return len(wsRowsOf(&ws, delTile, true).Grants)
	}
	had := grants()
	before := f.read("xbin.json")
	edited := strings.Replace(before, `"grants": [`, `"grants": [{"from":"`+delTile+`","target":"apps/z","role":"reader"},`, 1)
	if had == 0 || edited == before {
		t.Fatalf("premise: %d grants of the tile in %s", had, before)
	}
	must(t, os.WriteFile(filepath.Join(f.root, "xbin.json"), []byte(edited), 0o644))
	savedInBetween(t, f.root, func(string) string { return addImport(before) })

	area := f.b.tdel().area
	id, err := tiledelete.NewID(time.Now())
	must(t, err)
	rec := &tiledelete.Record{Schema: tiledelete.Schema, ID: id, Tile: delTile, State: tiledelete.Deleting}
	must(t, area.Create(rec))
	c := &delCtx{b: f.b, area: area, rec: rec, t: f.b.targetOfRecord(rec)}
	c.t.RootsScope = true
	var s tiledelete.Step
	must(t, takeWorkspaceRows(c, &s))
	var kept wsRows
	must(t, json.Unmarshal(s.Data, &kept))
	if len(kept.Grants) != had || len(rec.Unbound.Grants) != had {
		t.Errorf("on record: %d grants, %d of them to offer back; want the %d there were", len(kept.Grants), len(rec.Unbound.Grants), had)
	}
	if left := grants(); left != 0 {
		t.Errorf("%d grants of the tile are left", left)
	}
	if f.b.Reg.Workspace().ImportMap["hand"] == "" {
		t.Error("the person's edit is gone")
	}
}
