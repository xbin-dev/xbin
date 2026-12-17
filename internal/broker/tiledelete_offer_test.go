package broker

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/registry"
)

// offerFx is newDelFx with what the B1 cases need: delTile (alice's)
// declares an llm slot bound to the workspace's LLM connector (binding it
// is a workspace admin's act, D226) and a notes slot bound to apps/w, a
// provider alice owns too (hers to wire, D88).
func offerFx(t *testing.T) *delFx {
	t.Helper()
	f := newDelFx(t)
	for rel, body := range map[string]string{
		delTile + "/xbin.json": `{"interfaces":{"llm":{"kind":"http","service":"openai"},"notes":{"kind":"http","service":"notes"}}}`,
		"apps/w/xbin.json":     `{"runtime":"go","provides":{"notes":{"kind":"http","service":"notes","role":"reader"}},"expose":{"roles":{"reader":"read notes"}}}`,
	} {
		must(t, os.MkdirAll(filepath.Dir(filepath.Join(f.root, rel)), 0o755))
		must(t, os.WriteFile(filepath.Join(f.root, rel), []byte(body), 0o644))
	}
	must(t, f.st.SetOwner("apps/w", "user:alice"))
	must(t, f.b.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) {
		ws.Bindings[delTile]["llm"] = registry.Binding{{Ref: LLMRef}}
		ws.Bindings[delTile]["notes"] = registry.Binding{{Ref: "apps/w"}}
	}))
	must(t, f.b.Reg.Rescan())
	return f
}

type offerAns struct {
	Restored bool         `json:"restored"`
	Offer    RestoreOffer `json:"offer"`
	Note     string       `json:"note"`
}

func (f *delFx) restoreOffer(p auth.Principal, id string) offerAns {
	f.t.Helper()
	w := call(f.t, f.b.apiTileRestore, p, "POST", "/tiles/deleted/"+id+"/restore", "", map[string]string{"id": id})
	var a offerAns
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &a) != nil || !a.Restored {
		f.t.Fatalf("restore: %d %s", w.Code, w.Body)
	}
	return a
}

func offerBinding(t *testing.T, o RestoreOffer, slot string) OfferBinding {
	t.Helper()
	i := slices.IndexFunc(o.Bindings, func(b OfferBinding) bool { return b.Consumer == delTile && b.Slot == slot })
	if i < 0 {
		t.Fatalf("no %s.%s in the offer: %+v", delTile, slot, o.Bindings)
	}
	return o.Bindings[i]
}

func offerGrant(t *testing.T, o RestoreOffer, from, target string) OfferGrant {
	t.Helper()
	i := slices.IndexFunc(o.Grants, func(g OfferGrant) bool { return g.From == from && g.Target == target })
	if i < 0 {
		t.Fatalf("no grant %s→%s in the offer: %+v", from, target, o.Grants)
	}
	return o.Grants[i]
}

func (f *delFx) bound(slot string) []string {
	ws := f.b.Reg.Workspace()
	return ws.Bindings[delTile][slot].Refs()
}

// covers nx-fix-b B1 — a restore's offer says, per binding and grant,
// whether the person restoring may re-apply it: judged by POST /bindings'
// and POST /grants' own checks. A manager who is no workspace admin gets the
// LLM connector's binding apart (may false, needsAdmin, the route's words)
// and their own wiring as theirs to apply; the tile is restored and the
// binding left for an admin. A forged re-apply is refused by the route —
// the gate — and changes nothing. The delete's preview said it before.
func TestRestoreOfferJudgedForAManager(t *testing.T) {
	f := offerFx(t)
	alice := principalFor(t, f.st, "alice")

	// the preview, before the delete: what would need an admin to put back
	w := call(t, f.b.apiTileDeletePreview, alice, "GET", "/tiles/delete-preview?tile="+delTile, "", nil)
	var pv DeletePreview
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &pv) != nil {
		t.Fatalf("preview: %d %s", w.Code, w.Body)
	}
	own := map[string]PreviewBinding{}
	for _, b := range pv.Own {
		own[b.Slot] = b
	}
	if b := own["llm"]; !b.NeedsAdmin || !strings.Contains(b.Why, "workspace-admin act") {
		t.Errorf("preview: the llm binding isn't marked as an admin's to put back: %+v", b)
	}
	if b := own["notes"]; b.NeedsAdmin || b.Why != "" {
		t.Errorf("preview: alice's own wiring is marked as an admin's: %+v", b)
	}
	if !slices.ContainsFunc(pv.Warnings, func(s string) bool {
		return strings.HasPrefix(s, "NEEDS AN ADMIN:") && strings.Contains(s, LLMRef) && !strings.Contains(s, "apps/w)")
	}) {
		t.Errorf("preview: no NEEDS AN ADMIN warning naming %s alone: %q", LLMRef, pv.Warnings)
	}

	code, out := f.delete(alice, `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`)
	if code != 200 {
		t.Fatalf("delete: %d %v", code, out)
	}
	a := f.restoreOffer(alice, out["id"].(string))
	if _, ok := f.b.Reg.Component(delTile); !ok {
		t.Fatal("the tile isn't back")
	}
	llm := offerBinding(t, a.Offer, "llm")
	if llm.May || !llm.NeedsAdmin || !strings.Contains(llm.Why, "workspace-admin act") {
		t.Errorf("the llm binding offered to alice: %+v", llm)
	}
	if n := offerBinding(t, a.Offer, "notes"); !n.May || n.NeedsAdmin || n.Why != "" {
		t.Errorf("alice's own wiring offered to her: %+v", n)
	}
	// a grant on a tile she doesn't own: a workspace admin's
	if g := offerGrant(t, a.Offer, delTile, "apps/y"); g.May || !g.NeedsAdmin || g.Why == "" {
		t.Errorf("the grant on apps/y offered to alice: %+v", g)
	}
	if !strings.Contains(a.Note, "only a workspace admin may put back") {
		t.Errorf("note: %q", a.Note)
	}
	if got := f.bound("llm"); len(got) != 0 {
		t.Fatalf("the restore applied the llm binding: %v", got)
	}

	// a forged re-apply of what was offered apart: the route refuses it
	before := wsSnapshot(t, f.root)
	w = call(t, f.b.apiBindingSet, alice, "POST", "/bindings", `{"component":"`+delTile+`","slot":"llm","provider":"`+LLMRef+`","add":true}`, nil)
	if w.Code != 403 {
		t.Errorf("alice's forged re-apply of the llm binding: %d %s", w.Code, w.Body)
	}
	w = call(t, f.b.apiGrantsAdd, alice, "POST", "/grants", `{"from":"`+delTile+`","target":"apps/y","role":"reader"}`, nil)
	if w.Code != 403 {
		t.Errorf("alice's forged re-apply of the grant: %d %s", w.Code, w.Body)
	}
	if d := snapshotDiff(before, wsSnapshot(t, f.root)); len(d) > 0 {
		t.Errorf("a refused re-apply changed the workspace: %v", d)
	}
	// what she may: taken, as the offer said
	w = call(t, f.b.apiBindingSet, alice, "POST", "/bindings", `{"component":"`+delTile+`","slot":"notes","provider":"apps/w","add":true}`, nil)
	if w.Code != 200 || !slices.Equal(f.bound("notes"), []string{"apps/w"}) {
		t.Errorf("alice's re-apply of her own wiring: %d %s → %v", w.Code, w.Body, f.bound("notes"))
	}
}

// covers nx-fix-b B1 — a workspace admin's restore offers everything as
// theirs (no needsAdmin; an entry no one could re-apply still says why),
// and their re-apply of the LLM connector's binding is taken.
func TestRestoreOfferJudgedForAnAdmin(t *testing.T) {
	f := offerFx(t)
	admin := f.admin()
	w := call(t, f.b.apiTileDeletePreview, admin, "GET", "/tiles/delete-preview?tile="+delTile, "", nil)
	var pv DeletePreview
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &pv) != nil {
		t.Fatalf("preview: %d %s", w.Code, w.Body)
	}
	for _, b := range append(append([]PreviewBinding{}, pv.Own...), pv.Consumers...) {
		if b.NeedsAdmin {
			t.Errorf("an admin's preview marks %s.%s as an admin's", b.Consumer, b.Slot)
		}
	}
	if slices.ContainsFunc(pv.Warnings, func(s string) bool { return strings.HasPrefix(s, "NEEDS AN ADMIN") }) {
		t.Errorf("an admin's preview warns: %q", pv.Warnings)
	}
	code, out := f.delete(admin, `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`)
	if code != 200 {
		t.Fatalf("delete: %d %v", code, out)
	}
	a := f.restoreOffer(admin, out["id"].(string))
	if llm := offerBinding(t, a.Offer, "llm"); !llm.May || llm.NeedsAdmin || llm.Why != "" {
		t.Errorf("the llm binding offered to an admin: %+v", llm)
	}
	if g := offerGrant(t, a.Offer, delTile, "apps/y"); !g.May {
		t.Errorf("the grant offered to an admin: %+v", g)
	}
	for _, b := range a.Offer.Bindings {
		if b.NeedsAdmin {
			t.Errorf("an admin's offer marks %s.%s as an admin's", b.Consumer, b.Slot)
		}
		// the fixture's store slot is declared by no manifest: nobody may
		if b.Consumer == delTile && b.Slot == "store" && (b.May || b.Why == "") {
			t.Errorf("a binding no one can re-apply: %+v", b)
		}
	}
	w = call(t, f.b.apiBindingSet, admin, "POST", "/bindings", `{"component":"`+delTile+`","slot":"llm","provider":"`+LLMRef+`","add":true}`, nil)
	if w.Code != 200 || !slices.Equal(f.bound("llm"), []string{LLMRef}) {
		t.Errorf("the admin's re-apply: %d %s → %v", w.Code, w.Body, f.bound("llm"))
	}
}
