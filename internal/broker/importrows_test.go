package broker

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/imports"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/users"
)

// rowActs is the update service as the agent's reads ask it: each tile's
// state as the test sets it (only Item is asked).
type rowActs struct {
	ImportActs
	state map[string]imports.State
}

func (a rowActs) Item(tile string) (imports.Item, bool) {
	return imports.Item{Tile: tile, State: a.state[tile]}, true
}

// saidActs is the update service whose items carry what a failed check
// says of sign-ins, beside the real item.
type saidActs struct {
	ImportActs
	said *imports.SignInSaid
}

func (a saidActs) Item(tile string) (imports.Item, bool) {
	it, ok := a.ImportActs.Item(tile)
	it.State.Check.Error, it.State.Check.SignIn = "the repository can't be read without a sign-in", a.said
	return it, ok
}

// covers D296 — what a person's agent reads of an import's sign-in: the
// write audience's row and GET /delegate/tile's import name the sign-in its
// runs use and what the last check says of sign-ins by metadata alone —
// kind, scope, host, user name, never the secret, the id or a key's
// fingerprint; a check that says a sign-in would mend it makes a row by
// itself; a reader learns nothing of either.
func TestAgentReadsOfAnImportsSignIn(t *testing.T) {
	x := newSignInFx(t)
	mallory := principalFor(t, x.st, "mallory")
	code, out, _ := x.do(t, x.b.apiSignInsMake, mallory, "POST", "/imports/signins",
		`{"kind":"token","scope":"draft","source":"`+srcStatic+`","username":"deploy-bot","secret":"`+routeSecret+`"}`, nil)
	if code != 201 {
		t.Fatalf("the draft: %d %v", code, out)
	}
	id := out["signin"].(map[string]any)["id"].(string)
	if code, out, _ := x.do(t, x.b.apiImportsCreate, mallory, "POST", "/imports", `{"source":"`+srcStatic+`","signin":"`+id+`"}`, nil); code != 200 {
		t.Fatalf("import: %d %v", code, out)
	}
	const tile = "apps/cal"
	mallory = principalFor(t, x.st, "mallory") // the tile is hers now
	if err := x.st.SetUserTile("wendy", tile, users.LevelRead); err != nil {
		t.Fatal(err)
	}
	wendy := principalFor(t, x.st, "wendy")
	acts := rowActs{state: map[string]imports.State{}}
	x.b.ImportActs = acts
	all := func(string) bool { return true }

	// nothing waits: no row, and the tile's import names the sign-in in use
	if rows := x.b.ImportUpdateRows(mallory, all); len(rows) != 0 {
		t.Fatalf("rows with nothing waiting: %+v", rows)
	}
	si := x.b.standingImport(mallory, tile)
	if si == nil || si.SignIn == nil || *si.SignIn != (server.ImportSignInView{Kind: "token", Scope: "tile", Host: "example.com"}) || si.CheckSignIn != nil {
		t.Fatalf("the tile's import: %+v", si)
	}

	// the host refused it: a row of its own, naming the refused one by its metadata
	acts.state[tile] = imports.State{Check: imports.Check{Error: "example.com refused this sign-in", Failures: 1, SignIn: &imports.SignInSaid{
		Refused: &gitsrc.Ref{ID: id, Kind: "token", Scope: "tile", Host: "example.com", Username: "deploy-bot"}}}}
	rows := x.b.ImportUpdateRows(mallory, all)
	if len(rows) != 1 || rows[0].Tile != tile || rows[0].Unreachable || !rows[0].Manages || rows[0].SignIn == nil || rows[0].CheckSignIn == nil ||
		rows[0].CheckSignIn.Refused == nil || rows[0].CheckSignIn.Refused.Kind != "token" || rows[0].CheckSignIn.Refused.Host != "example.com" || rows[0].CheckSignIn.Refused.Scope != "tile" {
		t.Fatalf("a refused sign-in's row: %+v", rows)
	}
	si = x.b.standingImport(mallory, tile)
	if si.CheckSignIn == nil || si.CheckSignIn.Refused == nil || si.CheckError == "" {
		t.Fatalf("the tile's import after a refusal: %+v", si)
	}
	sg, _ := x.store.Get(id)
	raw, _ := json.Marshal(map[string]any{"rows": rows, "standing": si})
	for _, leak := range []string{routeSecret, "ROUTE-SECRET", id, `"id"`, "fingerprint"} {
		if strings.Contains(string(raw), leak) {
			t.Errorf("the agent's reads carry %q: %s", leak, raw)
		}
	}
	if sg.ID != id {
		t.Fatalf("the sign-in went: %+v", sg)
	}

	// a reader: no row, and the tile's import says nothing of sign-ins
	if rows := x.b.ImportUpdateRows(wendy, all); len(rows) != 0 {
		t.Errorf("a reader's rows: %+v", rows)
	}
	if si := x.b.standingImport(wendy, tile); si == nil || si.SignIn != nil || si.CheckSignIn != nil || si.Policy != nil {
		t.Errorf("a reader's import: %+v", si)
	}

	// one is needed (its sign-in went): the place and the kind, and still a row on the first check
	if _, err := x.store.Remove(id, "user:mallory"); err != nil {
		t.Fatal(err)
	}
	acts.state[tile] = imports.State{Check: imports.Check{Error: "it can't be read", Failures: 1, SignIn: &imports.SignInSaid{
		Needs: &gitsrc.NeedsSignIn{Host: "example.com", Prefix: "acme/cal", Kinds: []string{"token"}}}}}
	rows = x.b.ImportUpdateRows(mallory, all)
	if len(rows) != 1 || rows[0].SignIn != nil || rows[0].CheckSignIn == nil || rows[0].CheckSignIn.Needs == nil ||
		rows[0].CheckSignIn.Needs.Host != "example.com" || rows[0].CheckSignIn.Needs.Prefix != "acme/cal" || strings.Join(rows[0].CheckSignIn.Needs.Kinds, ",") != "token" {
		t.Fatalf("a needed sign-in's row: %+v", rows)
	}
	// the vault sealed: said as it is
	acts.state[tile] = imports.State{Check: imports.Check{SignIn: &imports.SignInSaid{Unavailable: true}}}
	if rows = x.b.ImportUpdateRows(mallory, all); len(rows) != 1 || rows[0].CheckSignIn == nil || !rows[0].CheckSignIn.Unavailable {
		t.Fatalf("a sealed vault's row: %+v", rows)
	}
	// keep says no: no row, and no sign-in read for it
	if rows = x.b.ImportUpdateRows(mallory, func(string) bool { return false }); len(rows) != 0 {
		t.Errorf("a row keep let out: %+v", rows)
	}
}

// covers D296 — over the real routes: an imports row whose check says a
// sign-in would mend it is by hand, its why saying who makes one and where
// — the tile's Deploy panel, or a workspace admin's console for every
// import from the host's owner — and that a workspace agent takes no
// token; GET /delegate/tile's import carries the same word.
func TestAgentImportRowNeedsASignIn(t *testing.T) {
	w, x := agentImportWorld(t)
	const tile = "apps/cal"
	x.importAs("alice", "calendar", tile, "")
	w.b.ImportActs = saidActs{ImportActs: w.b.ImportActs, said: &imports.SignInSaid{
		Needs: &gitsrc.NeedsSignIn{Host: "git.example", Prefix: "acme/tiles", Kinds: []string{"token"}}}}
	type row struct {
		Tile, Next, Why string
		CheckSignIn     *struct {
			Needs *struct {
				Host, Prefix string
				Kinds        []string
			}
		} `json:"checkSignIn"`
	}
	var u struct {
		Imports []row `json:"imports"`
	}
	if code := w.getJSON(t, "/delegate/updates", agentOf("alice"), &u); code != 200 || len(u.Imports) != 1 {
		t.Fatalf("alice's rows: %d %+v", code, u)
	}
	r := u.Imports[0]
	if r.Tile != tile || r.Next != "by-hand" || r.CheckSignIn == nil || r.CheckSignIn.Needs == nil || r.CheckSignIn.Needs.Host != "git.example" {
		t.Fatalf("the row: %+v", r)
	}
	for _, want := range []string{"git.example/acme/tiles wants a sign-in: your person makes one in the tile's Deploy panel (Source section, Sign-in row)",
		"a workspace admin makes one for every import from git.example/acme in the admin console (workspace, settings, Imported tiles, Sign-ins for private repositories)",
		"a workspace agent makes none and takes no token"} {
		if !strings.Contains(r.Why, want) {
			t.Errorf("the row's why lacks %q: %s", want, r.Why)
		}
	}
	// carol writes it, manages nothing of it: one of its managers makes it
	if err := w.b.Users.SetUserTile("carol", tile, users.LevelWrite); err != nil {
		t.Fatal(err)
	}
	if code := w.getJSON(t, "/delegate/updates", agentOf("carol"), &u); code != 200 || len(u.Imports) != 1 || u.Imports[0].Next != "by-hand" ||
		!strings.Contains(u.Imports[0].Why, "one of its managers (your person doesn't manage it) makes one") {
		t.Errorf("carol's rows: %d %+v", code, u.Imports)
	}
	var st struct {
		Import map[string]any `json:"import"`
	}
	if code := w.getJSON(t, "/delegate/tile?tile="+tile, agentOf("alice"), &st); code != 200 || st.Import == nil || st.Import["checkSignIn"] == nil || st.Import["signin"] != nil {
		t.Errorf("the tile's import: %d %+v", code, st.Import)
	}
	// the vault sealed, the host key moved, a workspace sign-in refused: each its own sentence
	for _, c := range []struct {
		said *imports.SignInSaid
		want string
	}{
		{&imports.SignInSaid{Unavailable: true}, "the vault is sealed: " + tile + "'s updates can't sign in until a workspace admin unseals it"},
		{&imports.SignInSaid{HostKey: true}, "isn't the one xbin trusts: your person looks at the new key in the tile's Deploy panel"},
		{&imports.SignInSaid{Refused: &gitsrc.Ref{ID: "s1", Kind: "token", Scope: "workspace", Host: "git.example"}}, "git.example refused the workspace's sign-in: a workspace admin replaces it in the admin console"},
		{&imports.SignInSaid{Refused: &gitsrc.Ref{ID: "s1", Kind: "ssh", Scope: "tile", Host: "git.example", KeyType: "rsa4096"}}, "git.example refused " + tile + "'s sign-in: your person replaces it in the tile's Deploy panel"},
	} {
		w.b.ImportActs = saidActs{ImportActs: w.b.ImportActs.(saidActs).ImportActs, said: c.said}
		if code := w.getJSON(t, "/delegate/updates", agentOf("alice"), &u); code != 200 || len(u.Imports) != 1 || u.Imports[0].Next != "by-hand" || !strings.Contains(u.Imports[0].Why, c.want) {
			t.Errorf("%+v: %d %+v", c.said, code, u.Imports)
		}
		// the refused sign-in is named by its metadata, never its id; words with no middle dot
		if why := u.Imports[0].Why; strings.Contains(why, "s1") || strings.Contains(why, "·") {
			t.Errorf("the why: %s", why)
		}
	}
}
