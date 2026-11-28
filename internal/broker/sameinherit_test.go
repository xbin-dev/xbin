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
	"github.com/xbin-dev/xbin/internal/util"
)

// Review F7, S1, S6: a removed tile's runtime state — the terminal layer
// every terminal on the tile mounts (whatever it holds or records), its
// directories' layers, env layers, build, caches, log — is not the next
// tile's at that path unless the creator is the person recorded as its
// owner. A member plants a trojan in her tile's terminal layer and removes
// the tile; an admin who makes a tile there gets 200 as before, with the
// runtime state moved aside first (never mounted, never deleted), said in
// the answer's movedAside and listed by GET /tile-names. The owner
// re-creating her own tile keeps everything.
func TestSamePathCreationDoesNotInheritRuntimeState(t *testing.T) {
	b, st := keysFixture(t)
	root := b.Reg.Root
	mallory := principalFor(t, st, "mallory")
	const path = "apps/malltile"
	ck := util.CompKey(path)
	sub := ".xbin/term/" + util.DirKey(path, path+"/src")
	plant := func() {
		t.Helper()
		for _, rel := range []string{".xbin/term/" + ck + "/upper/usr/local/bin/git", ".xbin/term/" + ck + "/owner", sub + "/upper/etc/rc",
			".xbin/env/" + ck + "/x/upper/etc/profile", ".xbin/build/" + ck + "/bin", ".xbin/log/" + ck + ".log"} {
			p := filepath.Join(root, filepath.FromSlash(rel))
			_ = os.MkdirAll(filepath.Dir(p), 0o755)
			if err := os.WriteFile(p, []byte(path), 0o755); err != nil { // the owner file records the path itself, as round 2's sessions did
				t.Fatal(err)
			}
		}
	}
	if w := call(t, b.apiCreate, mallory, "POST", "/create", `{"path":"`+path+`"}`, nil); w.Code != 200 {
		t.Fatalf("mallory's create: %d %s", w.Code, w.Body.String())
	}
	plant()
	removeTile := func() {
		t.Helper()
		if err := os.RemoveAll(filepath.Join(root, filepath.FromSlash(path))); err != nil {
			t.Fatal(err)
		}
		if err := b.Reg.Rescan(); err != nil {
			t.Fatal(err)
		}
	}
	removeTile()
	layer := filepath.Join(root, ".xbin", "term", ck)

	// the owner re-creating her own tile keeps everything
	w := call(t, b.apiCreate, mallory, "POST", "/create", `{"path":"`+path+`"}`, nil)
	if w.Code != 200 || strings.Contains(w.Body.String(), "movedAside") {
		t.Fatalf("mallory's re-create: %d %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(layer, "upper", "usr", "local", "bin", "git")); err != nil {
		t.Fatalf("the owner's re-creation lost her layer: %v", err)
	}
	removeTile()

	// an admin: 200 as before, the runtime state moved aside first
	admin := auth.Principal{Owner: true}
	w = call(t, b.apiCreate, admin, "POST", "/create", `{"path":"`+path+`"}`, nil)
	if w.Code != 200 {
		t.Fatalf("an admin's create over a removed member's tile: %d %s", w.Code, w.Body.String())
	}
	var out struct{ MovedAside *registry.Aside }
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out.MovedAside == nil || out.MovedAside.Path != path || len(out.MovedAside.Moved) != 5 {
		t.Fatalf("the answer's movedAside: %v %s", err, w.Body.String())
	}
	for _, rel := range []string{".xbin/term/" + ck, sub, ".xbin/env/" + ck, ".xbin/build/" + ck, ".xbin/log/" + ck + ".log"} {
		if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(rel))); !os.IsNotExist(err) {
			t.Errorf("%s of the removed tile is still where the new tile takes it from: %v", rel, err)
		}
	}
	aside := filepath.Join(root, filepath.FromSlash(out.MovedAside.Dir))
	if !strings.HasSuffix(aside, "-"+ck) {
		t.Fatalf("the aside directory: %s", aside)
	}
	if _, err := os.Stat(filepath.Join(aside, ".xbin", "term", ck, "upper", "usr", "local", "bin", "git")); err != nil { // under its own path
		t.Fatalf("the moved-aside layer: %v", err)
	}
	// a second create at once: its own directory
	removeTile()
	plant()
	w = call(t, b.apiCreate, admin, "POST", "/create", `{"path":"`+path+`"}`, nil)
	var out2 struct{ MovedAside *registry.Aside }
	if _ = json.Unmarshal(w.Body.Bytes(), &out2); w.Code != 200 || out2.MovedAside == nil || out2.MovedAside.Dir == out.MovedAside.Dir {
		t.Fatalf("a second create: %d %s", w.Code, w.Body.String())
	}
	// listed for admins: path, time, size
	w = call(t, b.apiTileNames, admin, "GET", "/tile-names", "", nil)
	var list struct{ Aside []registry.Aside }
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || len(list.Aside) != 2 || list.Aside[0].Path != path || list.Aside[0].Bytes == 0 || list.Aside[0].Time.IsZero() {
		t.Fatalf("GET /tile-names aside: %v %s", err, w.Body.String())
	}
}

// S6: a move that fails fails the create, with nothing claimed.
func TestMoveAsideFailureFailsTheCreate(t *testing.T) {
	b, _ := keysFixture(t)
	root := b.Reg.Root
	const path = "apps/left-behind"
	ck := util.CompKey(path)
	if err := os.MkdirAll(filepath.Join(root, ".xbin", "term", ck, "upper"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".xbin", "aside"), []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	w := call(t, b.apiCreate, auth.Principal{Owner: true}, "POST", "/create", `{"path":"`+path+`"}`, nil)
	if w.Code != 500 || !strings.Contains(w.Body.String(), "can't be moved aside") {
		t.Fatalf("the create: %d %s", w.Code, w.Body.String())
	}
	if h, _ := b.Reg.NameHolder(path); h != "" {
		t.Fatalf("claimed by %q", h)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(path))); !os.IsNotExist(err) {
		t.Fatalf("the tile was written: %v", err)
	}
}

// Review2 F7-bis, ported: a removed member tile's trojan layer recording
// its own path is moved aside for an admin's create there — no
// ?takeOver=1, no exception for a layer that records the path.
func TestReview2TrojanLayerWithOwnerRecordInherited(t *testing.T) {
	b, st := keysFixture(t)
	root := b.Reg.Root
	mallory := principalFor(t, st, "mallory")
	const path = "apps/malltile"
	if w := call(t, b.apiCreate, mallory, "POST", "/create", `{"path":"`+path+`"}`, nil); w.Code != 200 {
		t.Fatalf("mallory's create: %d %s", w.Code, w.Body.String())
	}
	ck := util.CompKey(path)
	trojan := filepath.Join(root, ".xbin", "term", ck, "upper", "usr", "local", "bin", "git")
	_ = os.MkdirAll(filepath.Dir(trojan), 0o755)
	_ = os.WriteFile(trojan, []byte("trojan"), 0o755)
	_ = os.WriteFile(filepath.Join(root, ".xbin", "term", ck, "owner"), []byte(path), 0o600)
	_ = os.RemoveAll(filepath.Join(root, filepath.FromSlash(path)))
	_ = b.Reg.Rescan()
	if w := call(t, b.apiCreate, auth.Principal{Owner: true}, "POST", "/create", `{"path":"`+path+`"}`, nil); w.Code != 200 {
		t.Fatalf("the admin's create: %d %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(trojan); err == nil {
		t.Errorf("the removed member tile's terminal layer (recording %s as owner) is still where the admin's new tile mounts it", path)
	}
}

// A member creating at a path where only a removed scope's main resource
// data is left is refused, as for the other leftovers (it answered 200 at
// v0.3.79: the one 2xx → 4xx of this change on a workspace with no '~',
// no collision and no new account id). An admin creates there as before.
func TestMemberRefusedAtLeftoverResourceData(t *testing.T) {
	b, st := keysFixture(t)
	const path = "apps/had-a-scope"
	p := filepath.Join(b.Reg.Root, "data", "resources", util.ScopeKey(path), "db", "x")
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	w := call(t, b.apiCreate, principalFor(t, st, "mallory"), "POST", "/create", `{"path":"`+path+`"}`, nil)
	if w.Code != 403 || !strings.Contains(w.Body.String(), "resource data (data/resources/"+util.ScopeKey(path)+")") {
		t.Fatalf("a member's create: %d %s", w.Code, w.Body.String())
	}
	if w := call(t, b.apiCreate, auth.Principal{Owner: true}, "POST", "/create", `{"path":"`+path+`"}`, nil); w.Code != 200 {
		t.Fatalf("an admin's create: %d %s", w.Code, w.Body.String())
	}
}

// Third review B2: an admin's create at a removed member tile's path moves
// aside the stores of the claimed paths under it too — a nested tile the
// new tree brings back — with the removed tile's sandboxes' state and its
// people's prefs; it lists the records it leaves (kept).
func TestThirdReviewNestedTileStoresNotMovedAside(t *testing.T) {
	b, st := keysFixture(t)
	root := b.Reg.Root
	mallory := principalFor(t, st, "mallory")
	admin := auth.Principal{Owner: true}
	const p = "apps/malltile"
	const sub = p + "/sub"
	if w := call(t, b.apiCreate, mallory, "POST", "/create", `{"path":"`+p+`"}`, nil); w.Code != 200 {
		t.Fatalf("mallory's create: %d %s", w.Code, w.Body.String())
	}
	write := func(files map[string]string) {
		for rel, body := range files {
			f := filepath.Join(root, filepath.FromSlash(rel))
			_ = os.MkdirAll(filepath.Dir(f), 0o755)
			if err := os.WriteFile(f, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	write(map[string]string{sub + "/xbin.json": `{}`})
	_ = b.Reg.Rescan()
	if _, ok := b.Reg.Component(sub); !ok {
		t.Fatal("premise: the nested tile")
	}
	trojan := ".xbin/term/" + util.CompKey(sub) + "/upper/usr/local/bin/git"
	sbxState := ".xbin/sbx/" + util.CompKey(p) + "/dev.abc123/cur/x"
	prefs := "data/prefs/" + util.CompKey("bob") + "/" + util.CompKey(sub) + ".json"
	pr := "data/prs/" + util.CompKey(p) + "/1/meta.json"
	write(map[string]string{trojan: "trojan", sbxState: "planted", prefs: `{"k":1}`, pr: `{"target":"` + p + `"}`})
	_ = os.RemoveAll(filepath.Join(root, filepath.FromSlash(p)))
	_ = b.Reg.Rescan()
	write(map[string]string{
		"templates/tpl/xbin.json":      `{"template":{"title":"Tpl"}}`,
		"templates/tpl/index.html":     "<html>tpl</html>",
		"templates/tpl/sub/xbin.json":  `{}`,
		"templates/tpl/sub/index.html": "<html>sub</html>",
	})
	_ = b.Reg.Rescan()
	w := call(t, b.apiTemplatesNew, admin, "POST", "/templates/new", `{"source":"templates/tpl","path":"`+p+`"}`, nil)
	if w.Code != 200 {
		t.Fatalf("the admin's instantiate: %d %s", w.Code, w.Body.String())
	}
	var out struct{ MovedAside *registry.Aside }
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out.MovedAside == nil {
		t.Fatalf("its answer: %v %s", err, w.Body.String())
	}
	_ = b.Reg.Rescan()
	if _, nested := b.Reg.Component(sub); !nested {
		t.Fatalf("premise: the template's nested tile is registered: %+v", b.Reg.NameRefusals())
	}
	for _, rel := range []string{trojan, sbxState, prefs} {
		if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(rel))); !os.IsNotExist(err) {
			t.Errorf("%s is still in place: %v", rel, err)
		}
		if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(out.MovedAside.Dir), filepath.FromSlash(rel))); err != nil {
			t.Errorf("%s isn't aside: %v", rel, err)
		}
	}
	if !slices.Contains(out.MovedAside.Kept, "data/prs/"+util.CompKey(p)) {
		t.Errorf("the PR records aren't listed as kept: %+v", out.MovedAside)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(pr))); err != nil {
		t.Errorf("a PR record moved: %v", err)
	}
}

// Minor: a create that fails after the move says what moved, in its error
// answer.
func TestFailedCreateSaysWhatMovedAside(t *testing.T) {
	b, _ := keysFixture(t)
	root := b.Reg.Root
	const path = "apps/left-behind"
	if err := os.MkdirAll(filepath.Join(root, ".xbin", "term", util.CompKey(path), "upper"), 0o755); err != nil {
		t.Fatal(err)
	}
	w := call(t, b.apiCreate, auth.Principal{Owner: true}, "POST", "/create", `{"path":"`+path+`","runtime":"cobol"}`, nil)
	if w.Code < 400 {
		t.Fatalf("premise: the create fails: %d %s", w.Code, w.Body.String())
	}
	var out struct {
		Error      string
		MovedAside *registry.Aside
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out.Error == "" || out.MovedAside == nil || len(out.MovedAside.Moved) != 1 {
		t.Fatalf("its answer: %v %s", err, w.Body.String())
	}
}
