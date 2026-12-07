package deployments

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/runner"
)

// covers D288 D119i — an imported tile's record made for another owner
// HOLDS the tile; it is never ignored. Ignored, the tile would answer the
// zero state — main following the work tree — and whatever is in its folder
// would run in place of the import. Held: nothing starts, the registry is
// told the zero manifest, no commit lands, and a boot finds it held again.
// The owner store agreeing again ends the hold by itself. A transfer never
// takes such a record over (the tile's own owner may be the one who left
// files there); AdoptDeploymentRecord — a workspace admin's — does, binding
// it to the owner the tile has, the import as it was. A record that isn't
// an import's is ignored as ever, and never adopted.
func TestImportRecordForAnotherOwnerHolds(t *testing.T) {
	root := t.TempDir()
	o := newOwners(map[string]string{"apps/cal": "", "apps/shop": "user:ana", "apps/lone": ""})
	writeRecordDoc(t, root, "apps/cal", importDoc("apps/cal", "user:bob"))   // its owner's account was deleted
	writeRecordDoc(t, root, "apps/shop", recordDoc("apps/shop", "user:bob")) // not imported: ignored, as before
	writeRecordDoc(t, root, "apps/lone", importDoc("apps/lone", ""))         // imported, the workspace's: governs
	p := bootPlane(t, root, o)
	fileBytes := func(tile string) string {
		b, _ := os.ReadFile(recordPath(root, tile))
		return string(b)
	}
	held := func(t *testing.T, p *Plane, now string) {
		t.Helper()
		f := p.Lookup("apps/cal")
		if f.State != RecordHeld || !errors.Is(f.Err, ErrRecordHeld) || f.Record != nil {
			t.Fatalf("Lookup = %+v (%v); want RecordHeld", f, f.Err)
		}
		for _, want := range []string{`made for owner "user:bob"`, "the tile's owner is " + now, "follows " + calSpec, "bx owner apps/cal --transfer"} {
			if !strings.Contains(f.Err.Error(), want) {
				t.Errorf("the hold says %q, missing %q", f.Err, want)
			}
		}
		if code, err := p.CodeFor("apps/cal", "main"); !errors.Is(err, ErrRecordHeld) || code != (runner.Code{}) {
			t.Errorf("CodeFor = %+v, %v; want the hold", code, err)
		}
		if dep, attached := p.LiveReload("apps/cal"); attached {
			t.Errorf("live reload drives %q on a held tile", dep)
		}
		if pc, ok := p.PinnedPrimary("apps/cal"); !ok || pc == nil || pc.ManifestErr == "" || pc.Imported {
			t.Errorf("PinnedPrimary = %+v, %v; want the zero manifest with the reason", pc, ok)
		}
		if _, ok := p.ImportOf("apps/cal"); ok {
			t.Error("a held record answers as an import that can be acted on")
		}
	}

	held(t, p, "the workspace")
	was := fileBytes("apps/cal")
	if _, err := p.idx.commit("apps/cal", -1, func(r *Record) error { r.Import = nil; return nil }); !errors.Is(err, ErrRecordHeld) {
		t.Errorf("a commit over the held record: %v", err)
	}
	if err := p.RewriteDeploymentOwner("apps/cal", "org:devs"); err != nil || fileBytes("apps/cal") != was {
		t.Errorf("a transfer took over a record made for another owner: %v", err)
	}
	held(t, p, "the workspace")
	held(t, bootPlane(t, root, o), "the workspace") // and across a restart

	// the owner store agreeing again ends it
	o.set("apps/cal", "user:bob")
	if f := p.Lookup("apps/cal"); f.State != RecordActive || f.Record.Import == nil {
		t.Fatalf("with its owner back: %+v (%v)", f, f.Err)
	}
	o.set("apps/cal", "user:ana")
	held(t, p, `"user:ana"`)

	// an admin's word
	before, _ := decodeRecord([]byte(was))
	if ok, err := p.AdoptDeploymentRecord("apps/cal"); !ok || err != nil {
		t.Fatalf("AdoptDeploymentRecord = %v, %v", ok, err)
	}
	f := p.Lookup("apps/cal")
	if f.State != RecordActive || f.Record.Owner != "user:ana" || f.Record.Seq != before.Seq+1 || f.Record.Import == nil ||
		f.Record.Import.Spec != calSpec || f.Record.Import.Current != before.Import.Current || f.Record.Created != before.Created {
		t.Fatalf("the adopted record: %+v (%v)", f.Record, f.Err)
	}
	if code, err := p.CodeFor("apps/cal", "main"); err != nil || code != (runner.Code{Tree: treeA}) {
		t.Errorf("CodeFor after the adoption = %+v, %v; want its checkpoint", code, err)
	}
	if ok, err := p.AdoptDeploymentRecord("apps/cal"); ok || err != nil {
		t.Errorf("adopting a record that binds: %v, %v", ok, err)
	}
	if f := bootPlane(t, root, o).Lookup("apps/cal"); f.State != RecordActive || f.Record.Owner != "user:ana" {
		t.Errorf("the adoption on disk: %+v (%v)", f.Record, f.Err)
	}

	// what isn't an import's stays as it was: ignored, never adopted
	shop := fileBytes("apps/shop")
	if ok, err := p.AdoptDeploymentRecord("apps/shop"); ok || err != nil || fileBytes("apps/shop") != shop {
		t.Errorf("adopting a record that isn't an import's: %v, %v", ok, err)
	}
	if f := p.Lookup("apps/shop"); f.State != RecordInert {
		t.Errorf("apps/shop's record = %+v; want inert, as before imports", f)
	}
	if code, err := p.CodeFor("apps/shop", "main"); err != nil || !code.WorkTree {
		t.Errorf("apps/shop CodeFor = %+v, %v; want the zero state", code, err)
	}
	if ok, err := p.AdoptDeploymentRecord("apps/none"); ok || err != nil || p.idx.fileExists("apps/none") {
		t.Errorf("adopting where no record is: %v, %v", ok, err)
	}
	if f := p.Lookup("apps/lone"); f.State != RecordActive || f.Record.Import == nil {
		t.Errorf("apps/lone = %+v (%v); want its import governing", f, f.Err)
	}
}
