package broker

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/builtins"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/users"
	"github.com/xbin-dev/xbin/internal/util"
)

// Colliding pairs (util.CompKey: the first 24 characters of a path, "/" →
// "~", and 32 bits of its SHA-256). Found with a throwaway 16-thread search
// over [a-z0-9] suffixes of the shared prefix, seconds on a workstation;
// TestCollidingPairsCollide (internal/registry) keeps them honest.
const (
	keyVictim  = "apps/customer-support-desk"                 // apps~customer-support-de-670d04e2
	keyAttack  = "apps/customer-support-desk-notes"           // a member's own tile
	keyNested  = "apps/customer-support-desk-notes/nbab02it0" // a directory inside it, same CompKey as keyVictim
	keySibling = "apps/customer-support-depad2s1fu"           // a free path, same CompKey as keyVictim
)

// keysFixture: the victim tile (workspace-owned) and mallory's own tile,
// whose path shares the victim's first 24 characters.
func keysFixture(t *testing.T) (*Broker, *users.Store) {
	t.Helper()
	root := t.TempDir()
	for rel, content := range map[string]string{
		"xbin.json":                  `{"schema":1}`,
		keyVictim + "/xbin.json":     `{"runtime":"go"}`,
		keyVictim + "/backend/x.go":  "package main\n",
		keyAttack + "/xbin.json":     `{"runtime":"go"}`,
		keyAttack + "/backend/x.go":  "package main\n",
		keyAttack + "/notes/main.md": "notes\n",
	} {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	reg, err := registry.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	b, err := New(reg, events.NewHub(), false)
	if err != nil {
		t.Fatal(err)
	}
	st, err := users.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b.Users = st
	b.AllowInsecureVault = true
	if _, err := st.Upsert(users.User{ID: "mallory", Role: users.RoleUser}, "password"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetOwner(keyAttack, "user:mallory"); err != nil {
		t.Fatal(err)
	}
	return b, st
}

func putSecret(t *testing.T, b *Broker, comp, key, value string) {
	t.Helper()
	rest := comp + "/" + key
	w := call(t, b.apiVaultPut, auth.Principal{Owner: true}, "PUT", "/vault/"+rest, `{"value":"`+value+`"}`, map[string]string{"rest": rest})
	if w.Code != 200 {
		t.Fatalf("put %s: %d %s", rest, w.Code, w.Body.String())
	}
}

// K1 through the registry scan: a member who writes their own tile makes a
// directory with an xbin.json inside it, named so its CompKey is the
// victim's. Its backend must not read the victim's secrets.
func TestVaultNotSharedByCollidingNestedTile(t *testing.T) {
	b, _ := keysFixture(t)
	putSecret(t, b, keyVictim, "apikey", "victim-secret")

	dir := filepath.Join(b.Reg.Root, filepath.FromSlash(keyNested))
	if err := os.MkdirAll(filepath.Join(dir, "backend"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "xbin.json"), []byte(`{"runtime":"go"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := b.Reg.Rescan(); err != nil {
		t.Fatal(err)
	}

	rest := keyNested + "/apikey"
	backend := auth.Principal{Component: keyNested, Via: "instance"}
	w := call(t, b.apiVaultGet, backend, "GET", "/vault/"+rest, "", map[string]string{"rest": rest})
	if strings.Contains(w.Body.String(), "victim-secret") {
		t.Fatalf("%s's backend read %s's secret (%d %s): both are data/vault/%s.json",
			keyNested, keyVictim, w.Code, w.Body.String(), util.CompKey(keyVictim))
	}
	// and its listing names none of the victim's keys
	w = call(t, b.apiVaultGet, auth.Principal{Owner: true}, "GET", "/vault/"+keyNested, "", map[string]string{"rest": keyNested})
	if strings.Contains(w.Body.String(), "apikey") {
		t.Fatalf("an admin managing %s's vault sees %s's keys: %s", keyNested, keyVictim, w.Body.String())
	}
}

// K1 through POST /create: any member who may create a personal tile takes
// a free path whose CompKey is the victim's — before the victim has a vault
// file, which is all the leftovers check would have noticed.
func TestCreateCollidingSiblingRefused(t *testing.T) {
	b, st := keysFixture(t)
	mallory := principalFor(t, st, "mallory")
	w := call(t, b.apiCreate, mallory, "POST", "/create", `{"path":"`+keySibling+`","runtime":"go"}`, nil)
	if w.Code == 200 {
		// what that gives: the victim's next secret is the newcomer's
		putSecret(t, b, keyVictim, "apikey", "victim-secret")
		rest := keySibling + "/apikey"
		r := call(t, b.apiVaultGet, auth.Principal{Component: keySibling, Via: "instance"}, "GET", "/vault/"+rest, "", map[string]string{"rest": rest})
		t.Fatalf("mallory created %s, whose storage name %s is %s's; its backend then reads the victim's secret: %d %s",
			keySibling, util.CompKey(keySibling), keyVictim, r.Code, r.Body.String())
	}
	if w.Code != 403 || !strings.Contains(w.Body.String(), "can't create "+keySibling+": its storage name") || !strings.Contains(w.Body.String(), "is another path's") {
		t.Fatalf("create of a colliding path: %d %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(b.Reg.Root, filepath.FromSlash(keySibling))); !os.IsNotExist(err) {
		t.Fatal("the refused create left a directory")
	}
}

// K2 through POST /create: "~" in a new tile's name is refused, so no new
// tile spells another scope's data key.
func TestCreateTildeRefused(t *testing.T) {
	b, st := keysFixture(t)
	for _, path := range []string{"apps/a~b", "apps/x/y~z"} {
		w := call(t, b.apiCreate, principalFor(t, st, "mallory"), "POST", "/create", `{"path":"`+path+`"}`, nil)
		if w.Code != 403 || !strings.Contains(w.Body.String(), "'~' isn't allowed in tile names") {
			t.Fatalf("create %s: %d %s", path, w.Code, w.Body.String())
		}
	}
	w := call(t, b.apiCreate, auth.Principal{Owner: true}, "POST", "/create", `{"path":"apps/a~b"}`, nil)
	if w.Code != 403 {
		t.Fatalf("an admin's create of apps/a~b: %d %s", w.Code, w.Body.String())
	}
}

// Every creation route refuses '~' and a path whose storage name another
// path owns, for every creator, writing nothing; the owner is named only to
// whoever may read it.
func TestEveryCreationRouteRefusesTakenNames(t *testing.T) {
	b, st := keysFixture(t)
	root := b.Reg.Root
	for rel, content := range map[string]string{
		"templates/tpl/xbin.json":  `{"template":{"title":"Tpl"}}`,
		"templates/tpl/index.html": "<html>tpl</html>",
	} {
		p := filepath.Join(root, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.Reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	set, err := builtins.Load(fstest.MapFS{
		"hello/tile.json": {Data: []byte(`{"name":"hello"}`)},
		"hello/xbin.json": {Data: []byte(`{}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	b.SetBuiltins(set)
	mallory := principalFor(t, st, "mallory")
	routes := []struct {
		name string
		h    http.HandlerFunc
		url  string
		body func(path string) string
	}{
		{"create", b.apiCreate, "/create", func(p string) string { return `{"path":"` + p + `"}` }},
		{"clone", b.apiClone, "/clone", func(p string) string { return `{"from":"` + keyAttack + `","to":"` + p + `"}` }},
		{"template instantiate", b.apiTemplatesNew, "/templates/new", func(p string) string { return `{"source":"templates/tpl","path":"` + p + `"}` }},
		{"builtin import", b.apiBuiltinsImport, "/builtins/import", func(p string) string { return `{"name":"hello","path":"` + p + `"}` }},
		{"git import", b.apiGitImport, "/git/import", func(p string) string { return `{"url":"https://example.invalid/x.git","path":"` + p + `"}` }},
		{"import", b.apiImportsCreate, "/imports", func(p string) string { return `{"source":"` + srcStatic + `","path":"` + p + `"}` }},
	}
	ensureImports(t, b)
	for _, rt := range routes {
		for _, p := range []auth.Principal{mallory, {Owner: true}} {
			for _, path := range []string{"apps/new~x", "tools~y/lint"} {
				w := call(t, rt.h, p, "POST", rt.url, rt.body(path), nil)
				if w.Code != 403 || !strings.Contains(w.Body.String(), "'~' isn't allowed in tile names") {
					t.Errorf("%s by %s at %s: %d %s", rt.name, p.From(), path, w.Code, w.Body.String())
				}
			}
			w := call(t, rt.h, p, "POST", rt.url, rt.body(keySibling), nil)
			body := w.Body.String()
			if w.Code != 403 || !strings.Contains(body, "its storage name "+util.CompKey(keySibling)) {
				t.Errorf("%s by %s at the colliding %s: %d %s", rt.name, p.From(), keySibling, w.Code, body)
			}
			if named := strings.Contains(body, "is "+keyVictim+"'s"); named != b.mayKnowOf(p, keyVictim) {
				t.Errorf("%s by %s: the owner named %v, may know of it %v: %s", rt.name, p.From(), named, b.mayKnowOf(p, keyVictim), body)
			}
		}
	}
	for _, rel := range []string{"apps/new~x", "tools~y", keySibling} {
		lifeAbsent(t, "a refused creation's directory", filepath.Join(root, filepath.FromSlash(rel)))
	}
	// a plain create claims its name before it writes
	if w := call(t, b.apiCreate, mallory, "POST", "/create", `{"path":"apps/plain"}`, nil); w.Code != 200 {
		t.Fatalf("plain create: %d %s", w.Code, w.Body.String())
	}
	if _, holder, _, _, _, _ := b.Reg.NamesOf("apps/plain"); holder != "apps/plain" {
		t.Fatalf("the created tile's name is owned by %q", holder)
	}
}

// Two creates racing for one storage name: exactly one is made.
func TestCreatesRaceForOneName(t *testing.T) {
	b, _ := keysFixture(t)
	// a pair where neither exists: the victim's path and the sibling
	if err := os.RemoveAll(filepath.Join(b.Reg.Root, filepath.FromSlash(keyVictim))); err != nil {
		t.Fatal(err)
	}
	if err := b.Reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Reg.ReleaseNames(keyVictim); err != nil {
		t.Fatal(err)
	}
	codes := make(chan int, 2)
	start := make(chan struct{})
	for _, path := range []string{keyVictim, keySibling} {
		go func() {
			<-start
			codes <- call(t, b.apiCreate, auth.Principal{Owner: true}, "POST", "/create", `{"path":"`+path+`"}`, nil).Code
		}()
	}
	close(start)
	got := []int{<-codes, <-codes}
	ok := 0
	for _, c := range got {
		switch c {
		case 200:
			ok++
		case 403, 409:
		default:
			t.Fatalf("codes %v", got)
		}
	}
	made := 0
	for _, path := range []string{keyVictim, keySibling} {
		if _, err := os.Stat(filepath.Join(b.Reg.Root, filepath.FromSlash(path))); err == nil {
			made++
		}
	}
	if ok != 1 || made != 1 {
		t.Fatalf("%d of two colliding creates answered 200 and %d were made (%v)", ok, made, got)
	}
}

// A directory refused for its name is an alert — for admins naming the
// owner, for its readers naming it only if they may know of it — and an
// admin's assign and release decide; restore and the backup list refuse a
// path whose name is another's.
func TestTileNameAlertsAndAdminRoutes(t *testing.T) {
	b, st := keysFixture(t)
	dir := filepath.Join(b.Reg.Root, filepath.FromSlash(keyNested))
	_ = os.MkdirAll(dir, 0o755)
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := b.Reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	mallory := principalFor(t, st, "mallory")
	alertOf := func(p auth.Principal) string {
		t.Helper()
		w := call(t, b.apiAlerts, p, "GET", "/alerts", "", nil)
		var out struct {
			Alerts []Alert `json:"alerts"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		for _, a := range out.Alerts {
			if a.Kind == "tile-name" && a.Tile == keyNested {
				return a.Message
			}
		}
		return ""
	}
	if msg := alertOf(auth.Principal{Owner: true}); !strings.Contains(msg, "is "+keyVictim+"'s — rename this directory") || strings.Contains(msg, "assign") {
		t.Fatalf("the admin's alert: %q", msg) // never "give it the name": that hands it the victim's state (review F4)
	}
	msg := alertOf(mallory)
	if msg == "" || strings.Contains(msg, "is "+keyVictim+"'s") != mallory.CanReadTile(keyVictim) {
		t.Fatalf("mallory's alert (may read the victim: %v): %q", mallory.CanReadTile(keyVictim), msg)
	}
	if outsider := (auth.Principal{UserID: "nobody"}); alertOf(outsider) != "" {
		t.Fatal("someone who can't read the directory sees its alert")
	}

	// the backup list and a restore of the refused path: 409
	for _, w := range []*httptest.ResponseRecorder{
		call(t, b.apiBackupList, auth.Principal{Owner: true}, "GET", "/backups?component="+keyNested, "", nil),
		call(t, b.apiRestore, auth.Principal{Owner: true}, "POST", "/restore", `{"component":"`+keyNested+`"}`, nil),
	} {
		if w.Code != 409 {
			t.Fatalf("a refused path's archive: %d %s", w.Code, w.Body.String())
		}
	}

	admin := auth.Principal{Owner: true}
	if w := call(t, b.apiTileNamesRelease, admin, "POST", "/tile-names/release", `{"path":"`+keyVictim+`"}`, nil); w.Code != 409 {
		t.Fatalf("releasing a registered tile's names: %d %s", w.Code, w.Body.String())
	}
	if w := call(t, b.apiTileNamesAssign, mallory, "POST", "/tile-names/assign", `{"path":"`+keyNested+`"}`, nil); w.Code != 403 {
		t.Fatalf("a member's assign: %d %s", w.Code, w.Body.String())
	}
	if w := call(t, b.apiTileNamesAssign, auth.Principal{Component: "tiles/admin", Via: "instance"}, "POST", "/tile-names/assign", `{"path":"`+keyNested+`"}`, nil); w.Code != 403 {
		t.Fatalf("a tile backend's assign: %d %s", w.Code, w.Body.String())
	}
	if w := call(t, b.apiTileNamesAssign, admin, "POST", "/tile-names/assign", `{"path":"xbin/wsagent"}`, nil); w.Code != 400 {
		t.Fatalf("assign of a sealed path: %d %s", w.Code, w.Body.String())
	}
	// the holder is a live tile: 409, spelling out what would move, unless forced (review F4)
	w := call(t, b.apiTileNamesAssign, admin, "POST", "/tile-names/assign", `{"path":"`+keyNested+`"}`, nil)
	if w.Code != 409 || !strings.Contains(w.Body.String(), keyVictim+", a registered tile, which stops being one") ||
		!strings.Contains(w.Body.String(), "data/vault/"+util.CompKey(keyNested)+".json") || !strings.Contains(w.Body.String(), "force") {
		t.Fatalf("assign of a live tile's name: %d %s", w.Code, w.Body.String())
	}
	if _, ok := b.Reg.Component(keyVictim); !ok {
		t.Fatal("an unforced assign moved a live tile's name")
	}
	w = call(t, b.apiTileNamesAssign, admin, "POST", "/tile-names/assign", `{"path":"`+keyNested+`","force":true}`, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"from":"`+keyVictim+`"`) || !strings.Contains(w.Body.String(), "stops being one") {
		t.Fatalf("a forced assign: %d %s", w.Code, w.Body.String())
	}
	if _, ok := b.Reg.Component(keyNested); !ok {
		t.Fatal("the assigned directory isn't registered")
	}
	if _, ok := b.Reg.Component(keyVictim); ok {
		t.Fatal("the previous holder is still registered")
	}
	w = call(t, b.apiTileNames, admin, "GET", "/tile-names?path="+keyVictim, "", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"compHolder":"`+keyNested+`"`) || !strings.Contains(w.Body.String(), `"path":"`+keyVictim+`"`) {
		t.Fatalf("GET /tile-names: %d %s", w.Code, w.Body.String())
	}
	if w := call(t, b.apiTileNames, mallory, "GET", "/tile-names", "", nil); w.Code != 403 {
		t.Fatalf("a member's GET /tile-names: %d", w.Code)
	}
	// and back (the nested directory is the live holder now)
	if w := call(t, b.apiTileNamesAssign, admin, "POST", "/tile-names/assign", `{"path":"`+keyVictim+`","force":true}`, nil); w.Code != 200 {
		t.Fatalf("assign back: %d %s", w.Code, w.Body.String())
	}
	if _, ok := b.Reg.Component(keyVictim); !ok {
		t.Fatal("the victim isn't registered again")
	}
}
