package deployments

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/gitsrc"
)

// importDoc is recordDoc with an import: main pinned to treeA, running
// commit of the fixture's source.
func importDoc(tile, owner string) map[string]any {
	doc := recordDoc(tile, owner)
	doc["lastLiveReload"] = ""
	doc["import"] = map[string]any{
		"spec": calSpec, "url": "https://example.com/acme/tiles", "folder": "calendar",
		"follow":  map[string]any{"kind": "branch", "name": "main"},
		"policy":  map[string]any{"mode": "notify", "wait": "24h"},
		"current": map[string]any{"commit": strings.Repeat("c", 40), "tag": "v1.2.0", "subject": "Fix the week view", "committed": "2026-12-05T10:00:00Z", "at": "2026-12-07T09:30:00Z", "by": "user:ana"},
		"hold":    map[string]any{"commit": strings.Repeat("c", 40), "by": "user:ana", "at": "2026-12-07T09:31:00Z", "why": "rolled back"},
	}
	return doc
}

// covers D288 — the record's codec with the typed import: every field reads
// back; what this xbind doesn't know survives a rewrite verbatim at each
// level (the record, a deployment, the import); absent fields stay absent;
// and Clone copies the import deeply.
func TestImportRecordCodec(t *testing.T) {
	doc := importDoc("apps/cal", "user:ana")
	doc["futureTop"] = map[string]any{"a": []any{1.0, "two"}}
	doc["deployments"].(map[string]any)["main"].(map[string]any)["futureDep"] = "kept"
	doc["import"].(map[string]any)["futureImport"] = map[string]any{"mirror": true}
	raw, _ := json.Marshal(doc)

	r, err := ParseRecord(raw, "apps/cal")
	if err != nil {
		t.Fatal(err)
	}
	im := r.Import
	want := ImportRecord{Source: gitsrc.Source{Spec: calSpec, URL: "https://example.com/acme/tiles", Folder: "calendar",
		Follow: gitsrc.Follow{Kind: gitsrc.FollowBranch, Name: "main"}},
		Policy: ImportPolicy{Mode: ImportNotify, Wait: "24h"},
		Current: ImportVersion{Version: gitsrc.Version{Commit: strings.Repeat("c", 40), Tag: "v1.2.0", Subject: "Fix the week view",
			Committed: "2026-12-05T10:00:00Z"}, At: "2026-12-07T09:30:00Z", By: "user:ana"},
		Hold: &ImportHold{Commit: strings.Repeat("c", 40), By: "user:ana", At: "2026-12-07T09:31:00Z", Why: "rolled back"}}
	got := *im
	got.extra = nil
	if !reflect.DeepEqual(got, want) || im.Seeded != nil {
		t.Fatalf("decoded import %+v, want %+v", got, want)
	}
	if err := im.checkImport(); err != nil {
		t.Errorf("checkImport: %v", err)
	}

	clone := r.Clone()
	clone.Import.Hold.Why, clone.Import.Policy.Mode = "changed", ImportAuto
	if r.Import.Hold.Why != "rolled back" || r.Import.Policy.Mode != ImportNotify {
		t.Error("Clone shares the import with its record")
	}

	out, err := r.encode()
	if err != nil {
		t.Fatal(err)
	}
	var back map[string]any
	if err := json.Unmarshal(out, &back); err != nil {
		t.Fatal(err)
	}
	var was map[string]any // doc as JSON reads it back (its numbers)
	_ = json.Unmarshal(raw, &was)
	if !reflect.DeepEqual(back, was) {
		a, _ := json.MarshalIndent(back, "", " ")
		b, _ := json.MarshalIndent(was, "", " ")
		t.Errorf("a rewrite changed the record:\n%s\nwas\n%s", a, b)
	}

	// a record without an import encodes none, as before
	plain, _ := json.Marshal(recordDoc("apps/cal", "user:ana"))
	pr, err := ParseRecord(plain, "apps/cal")
	if err != nil {
		t.Fatal(err)
	}
	if enc, _ := pr.encode(); strings.Contains(string(enc), "import") {
		t.Errorf("a record without an import encodes one:\n%s", enc)
	}

	// an ImportedTile, which carries the record by value, encodes it the same
	b, err := json.Marshal(ImportedTile{Tile: "apps/cal", Seq: 3, Import: *im})
	if err != nil || !strings.Contains(string(b), `"futureImport":{"mirror":true}`) || !strings.Contains(string(b), `"spec":"`+calSpec+`"`) {
		t.Errorf("ImportedTile encodes as %s (%v)", b, err)
	}
}

// covers D288 — what a load checks of an import: what the lock rests on. A
// record whose import leaves main unpinned, or names another primary, or
// no source or version, holds its tile (it fails closed, never onto the
// work tree). A follow kind or a mode a later xbind wrote doesn't: the tile
// keeps serving, locked, and only a change made here must be understood.
func TestImportRecordInvariants(t *testing.T) {
	edit := func(f func(doc map[string]any)) []byte {
		doc := importDoc("apps/cal", "")
		f(doc)
		raw, _ := json.Marshal(doc)
		return raw
	}
	imp := func(doc map[string]any) map[string]any { return doc["import"].(map[string]any) }
	for name, c := range map[string]struct {
		raw  []byte
		want string // "" = valid
	}{
		"as written": {edit(func(map[string]any) {}), ""},
		"main follows the tree": {edit(func(d map[string]any) {
			d["liveReload"] = "main"
			d["deployments"].(map[string]any)["main"].(map[string]any)["checkpoint"] = nil
		}), "main follows the work tree"},
		"another primary": {edit(func(d map[string]any) {
			d["primary"] = "dev"
			d["deployments"].(map[string]any)["dev"] = map[string]any{"checkpoint": treeB}
		}), "its primary is dev, not main"},
		"no source":             {edit(func(d map[string]any) { imp(d)["spec"] = "" }), "names no source"},
		"no version":            {edit(func(d map[string]any) { imp(d)["current"] = map[string]any{"commit": "v1.2.0"} }), "isn't a full commit id"},
		"a later follow kind":   {edit(func(d map[string]any) { imp(d)["follow"] = map[string]any{"kind": "releases"} }), ""},
		"a later mode and wait": {edit(func(d map[string]any) { imp(d)["policy"] = map[string]any{"mode": "weekly", "wait": "1 week"} }), ""},
	} {
		_, err := ParseRecord(c.raw, "apps/cal")
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: %v, want a record that governs its tile", name, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: %v, want …%s…", name, err, c.want)
		}
	}
	// … and what it doesn't understand, it doesn't write
	r, _ := ParseRecord(edit(func(d map[string]any) { imp(d)["follow"] = map[string]any{"kind": "releases"} }), "apps/cal")
	if err := r.Import.checkImport(); err == nil {
		t.Error("checkImport took a follow kind this xbind doesn't know")
	}
}

// covers D288 — an xbind that predates imported tiles, simulated by the one
// thing that makes it one: the record's `import` is a field it doesn't
// know. (The key is renamed in the file, so this build reads it as an older
// one reads `import`.) The record still governs the tile — no schema bump —
// main stays pinned and serves the version it ran; nothing locks it there,
// as on any tile with a pinned main; and the field survives that xbind's
// rewrites byte for byte, so the import is whole again after an upgrade.
func TestImportRecordUnderAnOlderXbind(t *testing.T) {
	f := newImportFx(t, false)
	f.create(calTile, calStatic)
	tree := f.mainTree(calTile)
	path := recordPath(f.root, calTile)
	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(written, &doc); err != nil {
		t.Fatal(err)
	}
	if doc["schema"][0] != '1' || doc["import"] == nil {
		t.Fatalf("the record as written: schema %s, import %s", doc["schema"], doc["import"])
	}
	theImport := string(doc["import"])
	const unknown = "importAsAnOlderXbindSeesIt"
	old := strings.Replace(string(written), `"import":`, `"`+unknown+`":`, 1)
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}

	f.bootReal() // the older xbind starts
	rec := f.rec(calTile)
	if rec == nil || rec.Import != nil || f.mainTree(calTile) != tree {
		t.Fatalf("the record under the older xbind: %+v", rec)
	}
	if got := f.served(calTile, "index.html"); got != "<h1>v1</h1>\n" {
		t.Errorf("main serves %q, want the version it ran", got)
	}
	if code, err := f.p.CodeFor(calTile, "main"); err != nil || code.Tree != tree {
		t.Errorf("CodeFor main = %+v, %v", code, err)
	}
	// it is an ordinary pinned tile there: a rewrite of the record keeps the
	// field it doesn't know
	if _, err := f.do(ownerP, OpAdd, &AddRequest{Tile: calTile, Deployment: "staging", From: FromPrimary}); err != nil {
		t.Fatalf("an operation under the older xbind: %v", err)
	}
	f.drained(calTile)
	rewritten, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var after map[string]json.RawMessage
	if err := json.Unmarshal(rewritten, &after); err != nil {
		t.Fatal(err)
	}
	var a, b any
	_ = json.Unmarshal(after[unknown], &a)
	_ = json.Unmarshal([]byte(theImport), &b)
	if a == nil || !reflect.DeepEqual(a, b) {
		t.Fatalf("the older xbind's rewrite changed the field: %s\nwas %s", after[unknown], theImport)
	}

	// the upgrade: the field is `import` again, and the tile is imported
	if err := os.WriteFile(path, []byte(strings.Replace(string(rewritten), `"`+unknown+`":`, `"import":`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	f.bootReal()
	it, ok := f.p.ImportOf(calTile)
	if !ok || it.Import.Spec != calSpec || f.rec(calTile).Deployments["staging"] == nil {
		t.Fatalf("after the upgrade: %+v %v", it, ok)
	}
	if _, err := f.do(ownerP, OpDeploy, &DeployRequest{Tile: calTile, Checkpoint: "c:" + tree[:12]}); errStatusOf(err) != 409 {
		t.Errorf("the lock after the upgrade: %v", err)
	}
	if _, id, err := f.install(calTile, map[string]string{"index.html": "<h1>v2</h1>\n"}, ImportInstall{}); err != nil || id == 0 {
		t.Errorf("an update after the upgrade: %d, %v", id, err)
	}
}
