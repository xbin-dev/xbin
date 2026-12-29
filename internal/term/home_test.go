package term

// home_test.go — the home rule (home.go) and the fresh homes' store
// (homefresh.go), without sandboxes: what a session is given, by whom it is
// opened and what stands on the tile; the question; the homes' life. The
// mounts themselves are home_linux_test.go's, under isolation.

import (
	"archive/tar"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/homestore"
	"github.com/xbin-dev/xbin/internal/pty"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/signins"
	"github.com/xbin-dev/xbin/internal/termwire"
	"github.com/xbin-dev/xbin/internal/users"
	"github.com/xbin-dev/xbin/internal/util"
)

// homeTiles is the broker's SigninSource over a test's tiles: who owns
// each, its identity, who else (not an admin) can change it, and which
// accounts are workspace admins — the broker's own two conditions
// (internal/broker/signinothers.go), re-stated here.
type homeTiles struct {
	mu     sync.Mutex
	root   string // the workspace: a tile set here has its directory there
	tiles  map[string]*homeTile
	admins map[string]bool
	past   *signins.Past // who could change each tile before (nil: not remembered)
}

type homeTile struct {
	owner   string // "" the workspace, user:<id>, org:<id>
	ident   string
	editors []string
}

func (h *homeTiles) set(tile string, fn func(*homeTile)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.tiles == nil {
		h.tiles = map[string]*homeTile{}
	}
	if h.tiles[tile] == nil {
		h.tiles[tile] = &homeTile{ident: "i-" + tile}
		if h.root != "" {
			_ = os.MkdirAll(filepath.Join(h.root, filepath.FromSlash(tile)), 0o755)
		}
	}
	fn(h.tiles[tile])
}

// drop deletes the tile: out of the registry, and its directory.
func (h *homeTiles) drop(tile string) {
	h.unregister(tile)
	if h.root != "" {
		_ = os.RemoveAll(filepath.Join(h.root, filepath.FromSlash(tile)))
	}
}

// unregister takes the tile out of the registry; its directory stays.
func (h *homeTiles) unregister(tile string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.tiles, tile)
}

func (h *homeTiles) source(user, tile string) (signins.Source, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	t := h.tiles[tile]
	if t == nil {
		return signins.Source{}, false
	}
	src := signins.Source{Tile: tile, ID: t.ident, Owner: t.owner, OwnerKind: "workspace", Admin: h.admins[user]}
	switch {
	case t.owner == "user:"+user:
		src.OwnerKind = "you"
	case strings.HasPrefix(t.owner, "user:"):
		src.OwnerKind, src.OwnerID = "person", strings.TrimPrefix(t.owner, "user:")
	case strings.HasPrefix(t.owner, "org:"):
		src.OwnerKind, src.OwnerID = "org", strings.TrimPrefix(t.owner, "org:")
	}
	if t.owner == "" {
		src.NotOwn = !src.Admin
	} else {
		src.NotOwn = t.owner != "user:"+user
	}
	for _, e := range t.editors {
		if e != user {
			src.Editors = append(src.Editors, e)
		}
	}
	sort.Strings(src.Editors)
	if h.past != nil { // as the broker does: what stands now is noted, who no longer can is part of the question
		h.past.Observe(src.ID, tile, t.owner, t.editors)
		was := h.past.Others(src.ID, user)
		src.Past, src.PastAdmins, src.PastUntil, src.PastMore = was.Parties, was.Admins, was.Until, was.More
	}
	return src, true
}

func (h *homeTiles) identity(tile string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if t := h.tiles[tile]; t != nil {
		return t.ident
	}
	return ""
}

// homeRig is a manager with the home rule wired over tiles: sandboxes "on"
// (nothing here starts one), the real sign-in store's trust answers.
func homeRig(t *testing.T) (*Manager, *homeTiles, *signins.Store) {
	t.Helper()
	root := t.TempDir()
	tiles := &homeTiles{root: root, admins: map[string]bool{"root": true}}
	store := signins.New(signins.Options{Dir: filepath.Join(root, "data", "signins"), AllowPlaintext: true})
	m := NewManager(root, nil)
	m.Isolate = true
	m.Signins = &fakeSignins{real: store}
	m.SigninSource = signins.RootTokenSource(tiles.source) // as boot wires it
	m.TileIdentity = tiles.identity
	m.TilePathOf = tiles.pathOf
	m.rmTree = os.RemoveAll
	return m, tiles, store
}

func person(id string) auth.Principal {
	return auth.Principal{UserID: id, Via: "session", User: &users.User{ID: id, Role: users.RoleUser}}
}

func adminPerson(id string) auth.Principal {
	return auth.Principal{UserID: id, Via: "session", User: &users.User{ID: id, Role: users.RoleAdmin}}
}

func trustNow(t *testing.T, store *signins.Store, tiles *homeTiles, user, tile string) {
	t.Helper()
	src, _ := tiles.source(user, tile)
	if _, err := store.TrustTile(user, src, "card", src.Basis()); err != nil {
		t.Fatal(err)
	}
}

// The rule, case by case: whose session, on what tile.
func TestHomeRule(t *testing.T) {
	m, tiles, store := homeRig(t)
	tiles.set("apps/alice", func(x *homeTile) { x.owner = "user:alice" })
	tiles.set("apps/bob", func(x *homeTile) { x.owner = "user:bob" })
	tiles.set("apps/org", func(x *homeTile) { x.owner = "org:acme" })
	tiles.set("apps/ws", func(x *homeTile) {})
	tiles.set("apps/shared", func(x *homeTile) { x.owner = "user:alice"; x.editors = []string{"bob"} })
	tiles.set("apps/noid", func(x *homeTile) { x.owner = "user:bob"; x.ident = "" })
	alice, root := person("alice"), adminPerson("root")
	token := auth.Principal{Owner: true, Via: "bearer"}
	delegate := auth.Principal{UserID: "alice", User: alice.User, Via: "delegate", Agent: "system/agent"}

	for _, c := range []struct {
		name string
		p    auth.Principal
		tile string
		want string
		why  string // in the plan's why
	}{
		{"her own tile", alice, "apps/alice", HomeOwn, ""},
		{"another person's tile", alice, "apps/bob", HomeFresh, "it belongs to bob"},
		{"an org's tile", alice, "apps/org", HomeFresh, "it belongs to the org acme"},
		{"the workspace's tile, not an admin", alice, "apps/ws", HomeFresh, "it belongs to the workspace"},
		{"the workspace's tile, an admin", root, "apps/ws", HomeOwn, ""},
		{"her own tile a non-admin can change", alice, "apps/shared", HomeFresh, "bob can change it"},
		{"another person's tile, an admin", root, "apps/bob", HomeFresh, "it belongs to bob"},
		{"the root token, the workspace's tile", token, "apps/ws", HomeOwn, ""},
		{"the root token, a person's tile", token, "apps/bob", HomeFresh, "it belongs to bob"},
		{"her workspace agent, her own tile", delegate, "apps/alice", HomeOwn, ""},
		{"her workspace agent, another's tile", delegate, "apps/bob", HomeFresh, "it belongs to bob"},
		{"view-as, her own tile", auth.Principal{UserID: "alice", User: alice.User, Via: "session", Impersonator: "root"}, "apps/alice", HomeFresh, "viewing as someone"},
		{"a frame's token, her own tile", auth.Principal{UserID: "alice", User: alice.User, Via: "frame", Component: "apps/alice"}, "apps/alice", HomeFresh, "a tile's credentials"},
		{"a backend's token", auth.Principal{Via: "instance", Component: "apps/alice"}, "apps/alice", HomeFresh, "a tile's credentials"},
		{"a terminal's token with no session there", auth.Principal{UserID: "alice", User: alice.User, Via: "terminal", Component: "apps/alice"}, "apps/alice", HomeFresh, "a terminal's token"},
	} {
		pl := m.homePlanFor(c.p, c.tile, false)
		if pl.mode != c.want || !pl.guarded || pl.refuse != "" || !strings.Contains(pl.why, c.why) {
			t.Errorf("%s: mode %q guarded %v refuse %q why %q — want %q with %q", c.name, pl.mode, pl.guarded, pl.refuse, pl.why, c.want, c.why)
		}
		if v := pl.view(m, false); v == nil || v.Mode != c.want || v.Docs != HomeDocs || (c.want == HomeOwn && v.Trust != nil) {
			t.Errorf("%s: view %+v", c.name, v)
		}
	}

	// the question is the sign-in's: asked of a person who can answer, with
	// the tile's basis — and of the root token itself, which keeps answers
	// of its own (TestHomeRootTokenTrust); never of the person's agent, a
	// session's token or a tile's credentials
	if pl := m.homePlanFor(alice, "apps/bob", false); pl.trust == nil || !pl.trust.Allowed || pl.trust.Basis == "" || pl.trust.Tile != "apps/bob" {
		t.Fatalf("alice on bob's tile: trust question %+v", pl.trust)
	}
	for name, p := range map[string]auth.Principal{"her agent": delegate, "a root-token shell's token": {Via: "terminal", Component: "apps/bob"}} {
		if pl := m.homePlanFor(p, "apps/bob", false); pl.trust != nil {
			t.Errorf("%s is asked the trust question: %+v", name, pl.trust)
		}
	}
	// a row the workspace agent reads names no owner and no editor
	if v := m.homePlanFor(delegate, "apps/bob", false).view(m, true); v.Mode != HomeFresh || v.Why != "" || v.Trust != nil {
		t.Errorf("an agent-started session's row: %+v", v)
	}

	// trusted: the real home; and what voids the trust gives the copy back
	trustNow(t, store, tiles, "alice", "apps/bob")
	if pl := m.homePlanFor(alice, "apps/bob", false); pl.mode != HomeOwn {
		t.Fatalf("trusted: %+v", pl)
	}
	if pl := m.homePlanFor(delegate, "apps/bob", false); pl.mode != HomeOwn {
		t.Fatalf("her agent on a tile she trusted: %+v", pl)
	}
	tiles.set("apps/bob", func(x *homeTile) { x.editors = []string{"carol"} }) // someone new can change it
	if pl := m.homePlanFor(alice, "apps/bob", false); pl.mode != HomeFresh || !strings.Contains(pl.why, "carol can change it") {
		t.Fatalf("a new editor after the trust: %+v", pl)
	}
	tiles.set("apps/bob", func(x *homeTile) { x.editors = nil })
	if pl := m.homePlanFor(alice, "apps/bob", false); pl.mode != HomeFresh {
		t.Fatalf("a void trust stays void: %+v", pl)
	}

	// trusting switched off: the copy, and the question says who can change that
	trustNow(t, store, tiles, "alice", "apps/org")
	if _, err := store.SetTrustPolicy(false); err != nil {
		t.Fatal(err)
	}
	if pl := m.homePlanFor(alice, "apps/org", false); pl.mode != HomeFresh || pl.trust == nil || pl.trust.Allowed || !strings.Contains(pl.why, "switched off") {
		t.Fatalf("trusting off: %+v trust %+v", pl, pl.trust)
	}
	if _, err := store.SetTrustPolicy(true); err != nil {
		t.Fatal(err)
	}
	if pl := m.homePlanFor(alice, "apps/org", false); pl.mode != HomeOwn {
		t.Fatalf("trusting back on, the answer still there: %+v", pl)
	}

	// a restart or a resume of a session that ran on the copy stays on it —
	// on her own tile too; never the other way
	if pl := m.homePlanFor(alice, "apps/alice", true); pl.mode != HomeFresh || !pl.kept {
		t.Fatalf("kept on her own tile: %+v", pl)
	}
	if pl := m.homePlanFor(alice, "apps/org", true); pl.mode != HomeFresh || !pl.kept {
		t.Fatalf("kept on a trusted tile: %+v", pl)
	}

	// no identity, or no tile: the open is refused — never the real home
	if pl := m.homePlanFor(alice, "apps/noid", false); pl.mode != HomeFresh || !strings.Contains(pl.refuse, "your real home is not opened there") {
		t.Fatalf("a tile without an identity: %+v", pl)
	}
	if pl := m.homePlanFor(alice, "apps/nowhere", false); pl.mode != HomeFresh || pl.refuse == "" {
		t.Fatalf("no tile: %+v", pl)
	}
	if _, _, _, _, _, err := m.prepare(&openOpts{cwd: "apps/x", homeKey: "alice", home: m.homePlanFor(alice, "apps/noid", false)}); err == nil || !strings.Contains(err.Error(), "can't keep a home of its own") {
		t.Fatalf("prepare with a refused home: %v", err)
	}
	if fi, err := os.Stat(HomeDir(m.Root, "alice")); err == nil {
		t.Fatalf("a refused open made the home: %v", fi)
	}
}

// Without sandboxes nothing is protected and the row says so; a manager
// with no rule wired decides nothing and binds the home as it always did;
// one WITH a rule never binds a home nobody decided.
func TestHomeRuleWithoutSandboxesOrRule(t *testing.T) {
	m, tiles, _ := homeRig(t)
	tiles.set("apps/bob", func(x *homeTile) { x.owner = "user:bob" })
	alice := person("alice")
	home := HomeDir(m.Root, "alice")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}

	m.Isolate = false
	pl := m.homePlanFor(alice, "apps/bob", false)
	if pl.mode != HomeOwn || pl.guarded || !strings.Contains(pl.why, "without sandboxes") {
		t.Fatalf("no sandboxes: %+v", pl)
	}
	if v := pl.view(m, false); !v.Unsandboxed || v.Mode != HomeOwn {
		t.Fatalf("no sandboxes, the row: %+v", v)
	}
	if n := m.HomeSweep(); n != 0 {
		t.Fatalf("a sweep without sandboxes ended %d", n)
	}

	m.Isolate, m.SigninSource = true, nil
	pl = m.homePlanFor(alice, "apps/bob", false)
	if pl.mode != "" || pl.guarded || pl.view(m, false) != nil {
		t.Fatalf("no rule wired: %+v", pl)
	}
	if b, _, _, err := m.homeBind(home, openOpts{homeKey: "alice", home: pl}); err != nil || b == nil || b.Mount != nil || b.Source() != home || b.Sub != "alice" {
		t.Fatalf("no rule wired: bind %+v err %v", b, err)
	}

	// the rule wired, and an open nobody decided a home for: refused
	m.SigninSource = signins.RootTokenSource(tiles.source)
	if b, _, _, err := m.homeBind(home, openOpts{homeKey: "alice"}); err == nil || b != nil {
		t.Fatalf("an undecided home was bound: %+v %v", b, err)
	}
	// a fresh home that can't be prepared is an error — never the real home
	m.HomeSkeleton = func() map[string][]byte { return map[string][]byte{".bashrc": []byte("# x\n")} }
	m.copies.run = func(confine.Cmd) error { return errors.New("confined run: the sandbox could not start") }
	b, _, _, err := m.homeBind(home, openOpts{homeKey: "alice", home: m.homePlanFor(alice, "apps/bob", false)})
	if err == nil || b != nil || !strings.Contains(err.Error(), "your real home is not opened on apps/bob") || !strings.Contains(err.Error(), "could not start") {
		t.Fatalf("a fresh home that can't be prepared: bind %+v err %v", b, err)
	}
}

// fakeRuns makes m's fresh homes' confined runs Go stand-ins, and lists
// them: the seed extracts its tar stream into the directory (as tar would),
// a whiteout clean records itself; sizes are 4096.
func fakeRuns(t *testing.T, m *Manager) *[]confine.Cmd {
	t.Helper()
	var mu sync.Mutex
	all := &[]confine.Cmd{}
	m.HomeSkeleton = func() map[string][]byte {
		return map[string][]byte{".bashrc": []byte("# the skeleton's bashrc\n"), ".zshrc": []byte("# zshrc\n")}
	}
	m.copies.run = func(c confine.Cmd) error {
		mu.Lock()
		*all = append(*all, c)
		mu.Unlock()
		if c.Argv[0] == "tar" {
			return untar(c.Stdin, c.Argv[len(c.Argv)-1])
		}
		return nil
	}
	m.copies.usage = func(dir string) (int64, error) { return 4096, nil }
	return all
}

// The fresh homes: one per person and tile identity, made once and seeded
// by a confined run, shared by the sessions on it and counted, a new one
// for a tile made again, the note said once, forget, the sweeps.
func TestHomeLayerStore(t *testing.T) {
	m, tiles, _ := homeRig(t)
	runs := fakeRuns(t, m)
	tiles.set("apps/bob", func(x *homeTile) { x.owner = "user:bob" })
	tiles.set("apps/org", func(x *homeTile) { x.owner = "org:acme" })
	alice, carol := person("alice"), person("carol")
	for _, k := range []string{"alice", "carol"} {
		if err := os.MkdirAll(HomeDir(m.Root, k), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(HomeDir(m.Root, "alice"), "canary"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	open := func(p auth.Principal, tile string) (dir string, release func()) {
		t.Helper()
		o := openOpts{homeKey: HomeKey(p), home: m.homePlanFor(p, tile, false), launch: &sbxLaunch{}}
		b, dir, release, err := m.homeBind(HomeDir(m.Root, HomeKey(p)), o)
		if err != nil || b == nil || b.Mount != nil || b.Dst != HomeDir(m.Root, HomeKey(p)) || b.Source() == b.Dst || b.RO {
			t.Fatalf("%s on %s: bind %+v err %v", p.UserID, tile, b, err)
		}
		if b.Source() != filepath.Join(dir, "home") || b.Src != filepath.Join(m.Root, "data", "home-copies") || b.Follow {
			t.Fatalf("%s on %s: the bind's source %s is not its layer's home, named from data/home-copies with no link followed (%+v)", p.UserID, tile, b.Source(), b)
		}
		return dir, release
	}

	// two sessions of alice's on bob's tile: one fresh home, made and seeded once
	d1, rel1 := open(alice, "apps/bob")
	d2, rel2 := open(alice, "apps/bob")
	if d1 != d2 || len(*runs) != 1 || (*runs)[0].Argv[0] != "tar" || (*runs)[0].Dir != filepath.Join(d1, "home") || (*runs)[0].FSCaps {
		t.Fatalf("two sessions: layers %q %q, runs %+v", d1, d2, *runs)
	}
	if !strings.HasPrefix(d1, filepath.Join(m.Root, "data", "home-copies", "alice")+string(filepath.Separator)) {
		t.Fatalf("the layer is at %s", d1)
	}
	home := filepath.Join(d1, "home")
	if fi, err := os.Stat(home); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("the fresh home: %v %v", fi, err)
	}
	// the skeleton, and NOTHING of the real home
	if b, err := os.ReadFile(filepath.Join(home, ".bashrc")); err != nil || string(b) != "# the skeleton's bashrc\n" {
		t.Fatalf("the skeleton's .bashrc: %q %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(home, "canary")); !os.IsNotExist(err) {
		t.Fatalf("the real home's file is in the fresh home: %v", err)
	}
	if _, err := os.Stat(filepath.Join(d1, "upper")); !os.IsNotExist(err) {
		t.Fatalf("a fresh home made an upper: %v", err)
	}
	// another tile, and another person on the same tile: other homes
	d3, rel3 := open(alice, "apps/org")
	d4, rel4 := open(carol, "apps/bob")
	if d3 == d1 || d4 == d1 || d4 == d3 || len(*runs) != 3 {
		t.Fatalf("layers %q %q %q, %d runs", d1, d3, d4, len(*runs))
	}
	if m.copies.live(d1) != 2 {
		t.Fatalf("two sessions on alice's home on bob's tile: live %d", m.copies.live(d1))
	}
	rel1()
	rel1() // (a second release of one session is nothing)
	if m.copies.live(d1) != 1 {
		t.Fatalf("after the first session ended: live %d", m.copies.live(d1))
	}
	rel2()
	if m.copies.live(d1) != 0 {
		t.Fatal("the last session ended and is still counted")
	}
	// the next session: the same home, as it was — not seeded again
	if err := os.WriteFile(filepath.Join(home, ".bashrc"), []byte("# hers now\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	d5, rel5 := open(alice, "apps/bob")
	if d5 != d1 || len(*runs) != 3 {
		t.Fatalf("the next session: layer %q, %d runs", d5, len(*runs))
	}
	if b, _ := os.ReadFile(filepath.Join(home, ".bashrc")); string(b) != "# hers now\n" {
		t.Fatalf("what she wrote there: %q", b)
	}

	// said once per home
	if _, first := m.copies.tell(d1); !first {
		t.Fatal("the fresh home's note is not said")
	}
	if _, first := m.copies.tell(d1); first {
		t.Fatal("the fresh home's note is said twice")
	}

	// the list: her homes, never carol's
	list := m.HomeCopies("alice")
	if len(list) != 2 || list[0].Bytes != 4096 {
		t.Fatalf("alice's homes: %+v", list)
	}
	for _, hc := range list {
		if hc.Tile == "apps/bob" && hc.Sessions != 1 || hc.Tile == "apps/org" && hc.Sessions != 1 || hc.Gone || hc.Before {
			t.Errorf("row %+v", hc)
		}
	}
	if row := m.HomeCopyOn("alice", mustSource(t, tiles, "alice", "apps/bob")); row == nil || row.ID != filepath.Base(d1) || row.Bytes != -1 {
		t.Fatalf("HomeCopyOn: %+v", row)
	}
	rel3()

	// forget: nobody else's, no path tricks; hers goes
	// (a layer's id is its tile's: carol's for bob's tile has the same one, under her own directory)
	for _, bad := range []string{"", "..", ".", "../carol/" + filepath.Base(d4), "hc_nope"} {
		if _, _, err := m.ForgetHomeCopy("alice", bad, "x"); !errors.Is(err, ErrNoHomeCopy) {
			t.Errorf("forget %q: %v", bad, err)
		}
	}
	go func() { time.Sleep(50 * time.Millisecond); rel5() }() // (its session ends as it is told to)
	tile, _, err := m.ForgetHomeCopy("alice", filepath.Base(d1), "forgotten")
	if err != nil || tile != "apps/bob" {
		t.Fatalf("forget: %q %v", tile, err)
	}
	if _, err := os.Stat(d1); !os.IsNotExist(err) {
		t.Fatalf("the forgotten layer is still there: %v", err)
	}
	if _, err := os.Stat(d4); err != nil {
		t.Fatalf("carol's layer went with alice's: %v", err)
	}

	// the tile is made again at its path: another identity, another layer
	tiles.set("apps/bob", func(x *homeTile) { x.ident = "i-remade" })
	d6, rel6 := open(carol, "apps/bob")
	if d6 == d4 {
		t.Fatal("a tile made again got the old layer")
	}
	rel6()
	rel4()
	// XBIND REMOVES NO COPY ON ITS OWN. Whatever happens to a tile — made
	// again at its path (a restored workspace looks like that for every
	// tile), unregistered, deleted, moved — and to an account, the layers
	// stay: FollowHomeCopies only holds each to where its tile is now.
	tiles.set("apps/kept", func(x *homeTile) { x.owner = "user:bob" })
	d7, rel7 := open(carol, "apps/kept")
	rel7()
	tiles.unregister("apps/kept")
	tiles.set("apps/moves", func(x *homeTile) { x.owner = "user:bob"; x.ident = "i-moves" })
	d8, rel8 := open(carol, "apps/moves")
	rel8()
	all := []string{d4, d6, d7, d8}
	stay := func(when string) {
		t.Helper()
		for _, dir := range all {
			if _, err := os.Stat(filepath.Join(dir, "meta.json")); err != nil {
				t.Fatalf("%s: a copy was removed: %v", when, err)
			}
		}
	}
	goneOf := func() map[string]bool {
		out := map[string]bool{}
		for _, hc := range m.HomeCopies("carol") {
			if hc.Gone {
				out[hc.ID] = true
			}
		}
		return out
	}
	if seen, gone := m.FollowHomeCopies(); seen < 4 || gone != 1 {
		t.Fatalf("looked at %d copies, %d gone — want the remade tile's old one", seen, gone)
	}
	stay("a tile made again, one unregistered")
	if g := goneOf(); len(g) != 1 || !g[filepath.Base(d4)] {
		t.Fatalf("listed as gone: %v, want the remade tile's old copy", g)
	}
	// an identity that can't be read just now (EMFILE, EACCES) says nothing
	ident := m.TileIdentity
	m.TileIdentity = func(string) string { return "" }
	if _, gone := m.FollowHomeCopies(); gone != 0 || len(goneOf()) != 0 {
		t.Fatalf("an unreadable identity lists copies as gone: %v", goneOf())
	}
	m.TileIdentity = ident
	// a tile reached through a link is never "absent" (its disk may be unmounted)
	if err := os.Symlink(filepath.Join(m.Root, "nowhere"), filepath.Join(m.Root, "linked")); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]bool{"apps/bob": false, "apps/nope": true, "nope/deeper/tile": true, "linked/tile": false, "../x": false, "": false} {
		if got := tileAbsent(m.Root, path); got != want {
			t.Errorf("tileAbsent(%q) = %v, want %v", path, got, want)
		}
	}
	// a tile is MOVED (renamed, its parent renamed): the same directory, the
	// same identity, another path. Its people's copies follow it — a move
	// (two of them, by a tile's owner) must never cost anyone their copy
	tiles.move("apps/moves", "apps/moved-away")
	if _, gone := m.FollowHomeCopies(); gone != 1 {
		t.Fatalf("after a move: %d gone, want only the remade tile's old copy", gone)
	}
	stay("a tile moved")
	var moved *HomeCopyInfo
	for _, hc := range m.HomeCopies("carol") {
		if hc.ID == filepath.Base(d8) {
			moved = &hc
		}
	}
	if moved == nil || moved.Tile != "apps/moved-away" || moved.Gone {
		t.Fatalf("the moved tile's copy: %+v", moved)
	}
	if d, rel := open(carol, "apps/moved-away"); d != d8 {
		t.Fatalf("a session on the moved tile got another copy: %s, want %s", d, d8)
	} else {
		rel()
	}
	tiles.move("apps/moved-away", "apps/moves") // …and back: still hers
	m.FollowHomeCopies()
	stay("a tile moved back")
	// a tile is DELETED: its copies are kept, and listed as gone
	tiles.drop("apps/bob")
	tiles.drop("apps/moves")
	if _, gone := m.FollowHomeCopies(); gone != 3 {
		t.Fatalf("after two tiles were deleted: %d gone, want 3", gone)
	}
	stay("tiles deleted")
	if g := goneOf(); !g[filepath.Base(d4)] || !g[filepath.Base(d6)] || !g[filepath.Base(d8)] || g[filepath.Base(d7)] {
		t.Fatalf("listed as gone after the deletes: %v", g)
	}
	// the account is deleted: its sessions on the copies end, the copies stay — an admin's to forget
	tiles.set("apps/kept", func(x *homeTile) { x.owner = "user:bob" })
	live, relLive := open(carol, "apps/kept")
	s := fakeSession(t, m, "carol", "apps/kept")
	s.home = sessionHome{plan: homePlan{mode: HomeFresh, guarded: true}, dir: live}
	if n := m.EndHomeCopySessions("carol", "Your account was deleted, so this session was ended."); n != 1 {
		t.Fatalf("the deleted account's sessions on its copies: ended %d", n)
	}
	waitGone(t, m, s.ID)
	relLive()
	stay("an account deleted")
	if keys := m.HomeCopyKeys(); !slices.Contains(keys, "carol") || !slices.Contains(keys, "alice") {
		t.Fatalf("the home keys that have copies: %v", keys)
	}
	if _, _, err := m.ForgetHomeCopy("carol", filepath.Base(d4), "x"); err != nil { // an admin's forget, by the key
		t.Fatalf("forgetting a copy kept from a deleted account: %v", err)
	}
	if _, err := os.Stat(d4); !os.IsNotExist(err) {
		t.Fatalf("the forgotten copy: %v", err)
	}
	if _, err := os.Stat(d3); err != nil {
		t.Fatalf("alice's other layer went too: %v", err)
	}
}

// pathOf is the registered tile that has the identity ident ("" none).
func (h *homeTiles) pathOf(ident string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	for path, t := range h.tiles {
		if t != nil && t.ident == ident && ident != "" {
			return path
		}
	}
	return ""
}

// move renames the tile at from to to: the same directory, the same identity.
func (h *homeTiles) move(from, to string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.tiles[to] = h.tiles[from]
	delete(h.tiles, from)
	if h.root != "" {
		_ = os.MkdirAll(filepath.Dir(filepath.Join(h.root, to)), 0o755)
		_ = os.Rename(filepath.Join(h.root, from), filepath.Join(h.root, to))
	}
}

func mustSource(t *testing.T, tiles *homeTiles, user, tile string) signins.Source {
	t.Helper()
	src, ok := tiles.source(user, tile)
	if !ok {
		t.Fatalf("no tile %s", tile)
	}
	return src
}

// liveSession puts a session in m as the rule would have started it for p
// on tile (nothing runs: a process that sleeps).
func liveSession(t *testing.T, m *Manager, p auth.Principal, tile string) *Session {
	t.Helper()
	s := fakeSession(t, m, HomeKey(p), tile)
	s.home = sessionHome{plan: m.homePlanFor(p, tile, false)}
	return s
}

// A trust that stops holding ends the sessions that have the real home on
// that tile; sessions on a copy, and on tiles that need no trust, stay.
func TestHomeSweep(t *testing.T) {
	m, tiles, store := homeRig(t)
	tiles.set("apps/alice", func(x *homeTile) { x.owner = "user:alice" })
	tiles.set("apps/bob", func(x *homeTile) { x.owner = "user:bob" })
	tiles.set("apps/org", func(x *homeTile) { x.owner = "org:acme" })
	alice := person("alice")
	trustNow(t, store, tiles, "alice", "apps/bob")

	own := liveSession(t, m, alice, "apps/alice")
	trusted := liveSession(t, m, alice, "apps/bob")
	onCopy := liveSession(t, m, alice, "apps/org")
	if !own.realHome() || !trusted.realHome() || onCopy.realHome() {
		t.Fatalf("modes: own %v trusted %v copy %v", own.realHome(), trusted.realHome(), onCopy.realHome())
	}
	if n := m.HomeSweep(); n != 0 {
		t.Fatalf("a sweep with nothing changed ended %d", n)
	}

	// she stops trusting bob's tile
	for _, tr := range store.Trusted("alice") {
		if _, err := store.Untrust("alice", tr.ID); err != nil {
			t.Fatal(err)
		}
	}
	if n := m.HomeSweep(); n != 1 {
		t.Fatalf("after the untrust the sweep ended %d, want 1", n)
	}
	waitGone(t, m, trusted.ID)
	if got := string(trusted.hub.Tail(4096)); !strings.Contains(got, "had your real home") {
		t.Fatalf("the ended shell was not told why: %q", got)
	}
	if n := m.HomeSweep(); n != 0 {
		t.Fatalf("a second sweep ended %d more", n)
	}
	if !alive(m, own.ID) || !alive(m, onCopy.ID) {
		t.Fatal("the sweep ended a session on her own tile, or one on a copy")
	}

	// her own tile gains a co-editor: it needs trust now — the session ends
	tiles.set("apps/alice", func(x *homeTile) { x.editors = []string{"bob"} })
	if n := m.SigninSweep(); n != 1 { // the sweep every change already runs
		t.Fatalf("after a new editor the sign-in sweep ended %d, want 1", n)
	}
	waitGone(t, m, own.ID)
	// its tile leaves the registry
	gone := liveSession(t, m, adminPerson("root"), "apps/org") // (an admin: the org's tile needs trust — a copy)
	if gone.realHome() {
		t.Fatal("an admin on an org's tile has the real home")
	}
	tiles.set("apps/ws", func(x *homeTile) {})
	wsS := liveSession(t, m, adminPerson("root"), "apps/ws")
	tiles.drop("apps/ws")
	if n := m.HomeSweep(); n != 1 {
		t.Fatalf("after the tile left the registry the sweep ended %d", n)
	}
	waitGone(t, m, wsS.ID)
	if !alive(m, onCopy.ID) || !alive(m, gone.ID) {
		t.Fatal("a session on a copy was ended by a sweep")
	}
}

// A session with its person's real home is its person's alone: no admin
// pass to attach or drive it; one on the tile's copy keeps today's pass.
func TestHomeAdminPass(t *testing.T) {
	m, tiles, _ := homeRig(t)
	tiles.set("apps/alice", func(x *homeTile) { x.owner = "user:alice" })
	tiles.set("apps/bob", func(x *homeTile) { x.owner = "user:bob" })
	alice, root := person("alice"), adminPerson("root")
	alice.User.Tiles = map[string]string{"apps/*": users.LevelTerminal}
	real := liveSession(t, m, alice, "apps/alice")
	onCopy := liveSession(t, m, alice, "apps/bob")

	if why := real.mayReattach(root, false); why != realHomeRefusal {
		t.Fatalf("an admin attaching to a real-home session: %q", why)
	}
	if m.adminPass(real, root) {
		t.Fatal("an admin has a pass to drive a real-home session")
	}
	// and what the routes refuse an admin, the events stream doesn't hand
	// them: an event such a session publishes is marked as its person's alone
	published := func(s *Session) SessionEvent {
		t.Helper()
		var got []SessionEvent
		m.OnEvent = func(_ string, ev SessionEvent) { got = append(got, ev) }
		defer func() { m.OnEvent = nil }()
		s.publish(m, agent.Event{Type: agent.EvStatus})
		if len(got) != 1 || got[0].ID != s.ID || got[0].Owner() != s.homeKey {
			t.Fatalf("published: %+v", got)
		}
		return got[0]
	}
	if !published(real).Private() || published(onCopy).Private() {
		t.Fatal("events: a real-home session's must be its person's alone, a copy session's an admin may follow")
	}
	if err := m.MayDrive(real.ID, root); !errors.Is(err, ErrForbidden) {
		t.Fatalf("MayDrive by an admin: %v", err)
	}
	if why := real.mayReattach(alice, false); why != "" {
		t.Fatalf("her own session: %q", why)
	}
	if why := real.mayReattach(person("carol"), false); why != "session belongs to another user" {
		t.Fatalf("a stranger: %q", why)
	}
	// the copy: an admin's pass as before
	if why := onCopy.mayReattach(root, false); why != "" || !m.adminPass(onCopy, root) {
		t.Fatalf("an admin on a copy session: %q", why)
	}
	// ending is always allowed
	if m.MayKill(real.ID, root) != nil {
		t.Fatal("an admin can't end a real-home session")
	}
	// a session on a tile's home kept in an encrypted volume (bob's tile,
	// alice's home encrypted): an encrypted person's — no admin pass either
	encTile := liveSession(t, m, alice, "apps/bob")
	encTile.home.enc = &encLease{account: homestore.Account{ID: "alice"}}
	if why := encTile.mayReattach(root, false); why != encHomeRefusal {
		t.Fatalf("an admin attaching to an encrypted person's tile-home session: %q", why)
	}
	// whoever views as her: her events there as its routes answer them
	view := alice
	view.Impersonator = "root"
	for _, s := range []*Session{real, onCopy, encTile} {
		if barred := m.MayDrive(s.ID, view) != nil; published(s).Unviewed() != barred || barred != (s == encTile) {
			t.Errorf("viewing as her, the session on %s: barred %v, its events %v", s.Cwd, barred, published(s).Unviewed())
		}
	}
	if m.adminPass(encTile, root) || m.MayKill(encTile.ID, root) != nil {
		t.Fatal("an admin's pass into an encrypted person's tile-home session (or no end)")
	}
	if !published(encTile).Private() {
		t.Fatal("an encrypted person's tile-home session's events aren't marked as theirs alone")
	}
	if why := encTile.mayReattach(alice, false); why != "" {
		t.Fatalf("her own encrypted tile-home session: %q", why)
	}
	// viewing as her: no events, log or diff of it either
	viewer := alice
	viewer.Impersonator = "root"
	if why := m.viewAsBarred(encTile, viewer); !strings.Contains(why, "kept encrypted") {
		t.Fatalf("an admin viewing as her, on her encrypted tile-home session: %q", why)
	}
	// without sandboxes nothing changes
	m.Isolate = false
	plain := liveSession(t, m, alice, "apps/alice")
	if why := plain.mayReattach(root, false); why != "" {
		t.Fatalf("no sandboxes, an admin attaching: %q", why)
	}
}

// A terminal's token gets the real home only where a session of that
// person's on that tile already has it.
func TestHomeTerminalToken(t *testing.T) {
	m, tiles, store := homeRig(t)
	tiles.set("apps/alice", func(x *homeTile) { x.owner = "user:alice" })
	tiles.set("apps/bob", func(x *homeTile) { x.owner = "user:bob" })
	tiles.set("apps/ws", func(x *homeTile) {})
	alice := person("alice")
	// tokenOf is the principal of the terminal token s was opened with
	tokenOf := func(s *Session, user string) auth.Principal {
		p := auth.Principal{UserID: user, Via: "terminal", Component: s.tile, TermRef: auth.TerminalRef(s.token)}
		if user != "" {
			p.User = alice.User
		}
		return p
	}
	shell := func(p auth.Principal, tile string) *Session {
		s := liveSession(t, m, p, tile)
		s.token = util.RandomToken(24)
		return s
	}
	// a token no live session was opened with (or none at all): the copy
	stray := auth.Principal{UserID: "alice", User: alice.User, Via: "terminal", Component: "apps/alice", TermRef: auth.TerminalRef("no-such-token")}
	if pl := m.homePlanFor(stray, "apps/alice", false); pl.mode != HomeFresh {
		t.Fatalf("a token of no session: %+v", pl)
	}
	stray.TermRef = ""
	if pl := m.homePlanFor(stray, "apps/alice", false); pl.mode != HomeFresh {
		t.Fatalf("a terminal principal without a reference: %+v", pl)
	}
	// bx agent in her own tile's shell: her real home, as the shell has
	own := shell(alice, "apps/alice")
	if pl := m.homePlanFor(tokenOf(own, "alice"), "apps/alice", false); pl.mode != HomeOwn {
		t.Fatalf("from her own tile's shell: %+v", pl)
	}
	// on a tile she has not trusted the shell is on the copy, and so is what its token opens
	onCopy := shell(alice, "apps/bob")
	if pl := m.homePlanFor(tokenOf(onCopy, "alice"), "apps/bob", false); pl.mode != HomeFresh {
		t.Fatalf("from an untrusted tile's shell: %+v", pl)
	}
	// she trusts the tile; a NEW shell there has the real home — the old one
	// stays on the copy, and ITS token still opens nothing more than it has:
	// an admin may be attached to it (copy sessions keep the admin pass), and
	// a session it opened with the real home would be one they drive
	trustNow(t, store, tiles, "alice", "apps/bob")
	fresh := shell(alice, "apps/bob")
	if !fresh.realHome() || onCopy.realHome() {
		t.Fatalf("after the trust: new shell real %v, old shell real %v", fresh.realHome(), onCopy.realHome())
	}
	if pl := m.homePlanFor(tokenOf(onCopy, "alice"), "apps/bob", false); pl.mode != HomeFresh || !strings.Contains(pl.why, "only when that terminal has it") {
		t.Fatalf("the copy shell's token, with a real-home shell of hers beside it: %+v", pl)
	}
	if pl := m.homePlanFor(tokenOf(fresh, "alice"), "apps/bob", false); pl.mode != HomeOwn {
		t.Fatalf("the real-home shell's token: %+v", pl)
	}
	// a token is its tile's and its person's: not another tile, not another person's home
	if pl := m.homePlanFor(tokenOf(own, "alice"), "apps/bob", false); pl.mode != HomeFresh {
		t.Fatalf("her own tile's token on another tile: %+v", pl)
	}
	bobs := tokenOf(own, "bob")
	if pl := m.homePlanFor(bobs, "apps/alice", false); pl.mode != HomeFresh {
		t.Fatalf("her shell's token claiming to be bob's: %+v", pl)
	}

	// the root token's shell: bx agent there is the root token's — on the
	// workspace's own tile its real home, as a one-person install has always
	// had (the token's principal has no account and is not "the owner")
	root := shell(auth.Principal{Owner: true, Via: "bearer"}, "apps/ws")
	if !root.realHome() || root.homeKey != ownerHomeKey {
		t.Fatalf("the root token's shell on the workspace's tile: real %v home %q", root.realHome(), root.homeKey)
	}
	rp := tokenOf(root, "")
	if !rootHome(rp) || rp.IsAdmin() {
		t.Fatalf("the root token's terminal principal: rootHome %v admin %v", rootHome(rp), rp.IsAdmin())
	}
	if pl := m.homePlanFor(rp, "apps/ws", false); pl.mode != HomeOwn || !pl.admin {
		t.Fatalf("bx agent in the root token's shell, on the workspace's tile: %+v", pl)
	}
	// …and on a person's tile the root token's shell is on the copy, and so is its bx agent
	rootOnBob := shell(auth.Principal{Owner: true, Via: "bearer"}, "apps/bob")
	if rootOnBob.realHome() {
		t.Fatal("the root token has its real home on bob's tile")
	}
	if pl := m.homePlanFor(tokenOf(rootOnBob, ""), "apps/bob", false); pl.mode != HomeFresh {
		t.Fatalf("bx agent in the root token's shell on bob's tile: %+v", pl)
	}
}

// Someone who lives on the root token must not lose the real home with no
// way back: on a tile that isn't the workspace's — a person's, an org's,
// one someone else could change before — its sessions are on the copy,
// confined, and the token is ASKED like a person: its own answer, kept
// under the key of its home (the seam: signins/roottoken.go), gives new
// sessions the real home; it is voided and revoked like a person's.
func TestHomeRootTokenTrust(t *testing.T) {
	m, tiles, store := homeRig(t)
	tiles.set("apps/bob", func(x *homeTile) { x.owner = "user:bob" })
	tiles.set("apps/ws", func(x *homeTile) {})
	token := auth.Principal{Owner: true, Via: "bearer"}
	if !RootTokenAsks(token) || RootTokenAsks(auth.Principal{Owner: true, Via: "session", Impersonator: "root"}) ||
		RootTokenAsks(auth.Principal{Via: "terminal", Component: "apps/bob"}) || RootTokenAsks(adminPerson("root")) {
		t.Fatal("who may answer as the root token")
	}
	pl := m.homePlanFor(token, "apps/bob", false)
	if pl.mode != HomeFresh || pl.user != signins.RootTokenUser || pl.trust == nil || !pl.trust.Allowed || pl.trust.Basis == "" || !pl.confines() {
		t.Fatalf("the root token on bob's tile: %+v (question %+v)", pl, pl.trust)
	}
	// its own answer, for the question as shown
	src, _ := m.SigninSource(signins.RootTokenUser, "apps/bob")
	if src.Basis() != pl.trust.Basis {
		t.Fatalf("the basis of the root token's question is not its source's: %s / %s", pl.trust.Basis, src.Basis())
	}
	if _, err := store.TrustTile(signins.RootTokenUser, src, "card", pl.trust.Basis); err != nil {
		t.Fatal(err)
	}
	if pl := m.homePlanFor(token, "apps/bob", false); pl.mode != HomeOwn || pl.confines() {
		t.Fatalf("the root token after its answer: %+v", pl)
	}
	// a person's answers are not the token's, nor the token's a person's
	if pl := m.homePlanFor(person("alice"), "apps/bob", false); pl.mode != HomeFresh {
		t.Fatalf("alice after the root token's answer: %+v", pl)
	}
	s := liveSession(t, m, token, "apps/bob")
	if !s.realHome() || s.homeKey != ownerHomeKey {
		t.Fatalf("the root token's session on the tile it trusted: real %v home %q", s.realHome(), s.homeKey)
	}
	// a shell of the root token's there: bx agent in it is the token's too
	s.token = util.RandomToken(24)
	if pl := m.homePlanFor(auth.Principal{Via: "terminal", Component: "apps/bob", TermRef: auth.TerminalRef(s.token)}, "apps/bob", false); pl.mode != HomeOwn {
		t.Fatalf("bx agent in the root token's real-home shell: %+v", pl)
	}
	// someone new can change the tile: void, as a person's — the session ends, the next is on the copy
	tiles.set("apps/bob", func(x *homeTile) { x.editors = []string{"mallory"} })
	if n := m.HomeSweep(); n != 1 {
		t.Fatalf("the sweep ended %d of the root token's sessions", n)
	}
	waitGone(t, m, s.ID)
	if pl := m.homePlanFor(token, "apps/bob", false); pl.mode != HomeFresh || pl.trust == nil {
		t.Fatalf("the root token after mallory gained write: %+v", pl)
	}
	// answered again, then taken back
	src, _ = m.SigninSource(signins.RootTokenUser, "apps/bob")
	tr, err := store.TrustTile(signins.RootTokenUser, src, "card", src.Basis())
	if err != nil {
		t.Fatal(err)
	}
	s = liveSession(t, m, token, "apps/bob")
	if _, err := store.Untrust(signins.RootTokenUser, tr.ID); err != nil {
		t.Fatal(err)
	}
	if n := m.EndSigninSessionsOn(signins.RootTokenUser, "apps/bob", "untrusted"); n != 1 {
		t.Fatalf("taking the trust back ended %d sessions", n)
	}
	waitGone(t, m, s.ID)
}

// On a tile a person has not trusted, an admin's session — and the root
// token's — is confined like a member's: the restricted tier and its view
// of the workspace. Trusting the tile, and their own tiles, keep the
// admin's sandbox. A restart or resume kept on the copy is confined too.
func TestHomeFreshConfinesAdmins(t *testing.T) {
	m, tiles, store := homeRig(t)
	tiles.set("apps/ws", func(x *homeTile) {})
	tiles.set("apps/bob", func(x *homeTile) { x.owner = "user:bob" })
	views := 0
	m.TermView = func(p auth.Principal) ([]string, map[string][]byte) {
		views++
		return []string{"apps/ws", "apps/bob"}, map[string][]byte{"xbin.json": []byte("{}")}
	}
	root, token, alice := adminPerson("root"), auth.Principal{Owner: true, Via: "bearer"}, person("alice")
	alice.User.Tiles = map[string]string{"apps/*": users.LevelTerminal}
	open := func(p auth.Principal, tile string) openOpts { return m.openOptsFor(p, tile, tile, "none", "", true) }

	for name, p := range map[string]auth.Principal{"an admin": root, "the root token": token} {
		// their own: the admin's sandbox, the real home
		if o := open(p, "apps/ws"); o.restricted || o.rootFiles != nil || o.home.mode != HomeOwn || o.home.confines() {
			t.Errorf("%s on the workspace's tile: restricted %v view %v home %+v", name, o.restricted, o.rootFiles != nil, o.home)
		}
		// a tile they have not trusted: a member's
		o := open(p, "apps/bob")
		if !o.restricted || o.rootFiles == nil || len(o.readable) != 2 || o.home.mode != HomeFresh || !o.home.confines() || !o.home.admin {
			t.Errorf("%s on bob's tile: restricted %v view %v readable %v home %+v", name, o.restricted, o.rootFiles != nil, o.readable, o.home)
		}
		if v := o.home.view(m, false); v == nil || !v.Confined {
			t.Errorf("%s on bob's tile: the row does not say it is confined: %+v", name, v)
		}
	}
	// what each is told: true for the credential that opened it — a person
	// trusts in the tile's window; the root token by its own answer; a
	// session's own token (a shell's, bx agent in it) can't trust at all
	fakeRuns(t, m)
	note := func(p auth.Principal) string {
		t.Helper()
		o := open(p, "apps/bob")
		o.launch = &sbxLaunch{}
		_, dir, rel, err := m.homeBind(HomeDir(m.Root, o.homeKey), o)
		if err != nil {
			t.Fatalf("%+v: %v", p, err)
		}
		rel()
		_ = os.Remove(filepath.Join(dir, "told")) // each is a first session there
		o.launch.homeDir = dir
		lines, _ := m.homeNote(o)
		return strings.Join(lines, " ")
	}
	rootShell := auth.Principal{Via: "terminal", Component: "apps/bob"}
	adminShell := auth.Principal{Via: "terminal", Component: "apps/bob", UserID: "root", User: root.User}
	for name, c := range map[string]struct {
		p       auth.Principal
		says    []string
		saysNot string
	}{
		"an admin":                 {root, []string{"Until you trust this tile, this session is confined like a member's", "an admin's sandbox again"}, "root token"},
		"the root token":           {token, []string{"Until the root token trusts this tile", "the root token's real home and an unconfined sandbox"}, "an admin's sandbox"},
		"the root token's shell":   {rootShell, []string{"Until the root token trusts this tile", "A session's own token can't trust a tile: the root token can"}, "an admin's sandbox"},
		"an admin's shell's token": {adminShell, []string{"Until you trust this tile", "A session's own token can't trust a tile: you can"}, "again"},
	} {
		got := note(c.p)
		for _, w := range c.says {
			if !strings.Contains(got, w) {
				t.Errorf("%s is not told %q: %s", name, w, got)
			}
		}
		if strings.Contains(got, c.saysNot) {
			t.Errorf("%s is told %q: %s", name, c.saysNot, got)
		}
	}
	// the host's own network stack is an admin's: a confined session asked
	// onto it is offline (where a member's lands), told, and not offered it
	hostOf := func(o openOpts) bool {
		return slices.ContainsFunc(o.scopes, func(s Scope) bool { return s.ID == NetHost })
	}
	if o := m.openOptsFor(root, "apps/ws", "apps/ws", NetHost, "", true); !o.netHost || o.net != NetHost || !hostOf(o) {
		t.Errorf("an admin on their own tile lost the host network: net %q host %v", o.net, o.netHost)
	}
	if o := m.openOptsFor(root, "apps/bob", "apps/bob", NetHost, "", true); o.netHost || o.net != NetNone || hostOf(o) || !strings.Contains(o.netNote, "confined like a member's — trust this tile for an admin's — running as offline") ||
		o.home.netInstead != "offline" || o.home.view(m, false).NetInstead != "offline" {
		t.Errorf("an admin's confined session on the host's network: net %q host %v scopes %+v note %q", o.net, o.netHost, o.scopes, o.netNote)
	}
	// a member is restricted everywhere, and "confined" is not said to them
	if o := open(alice, "apps/bob"); !o.restricted || o.home.view(m, false).Confined {
		t.Errorf("a member on bob's tile: restricted %v view %+v", o.restricted, o.home.view(m, false))
	}
	// the admin trusts the tile: new sessions there are the admin's again
	trustNow(t, store, tiles, "root", "apps/bob")
	if o := open(root, "apps/bob"); o.restricted || o.rootFiles != nil || o.home.mode != HomeOwn {
		t.Fatalf("an admin on a tile they trusted: restricted %v home %+v", o.restricted, o.home)
	}
	// …but one kept on the copy (a restart, a resume) stays a member's
	o := open(root, "apps/bob")
	m.setHome(root, &o, m.homePlanFor(root, "apps/bob", true))
	if !o.restricted || o.rootFiles == nil || o.home.mode != HomeFresh || !o.home.kept {
		t.Fatalf("an admin's session kept on the copy: restricted %v view %v home %+v", o.restricted, o.rootFiles != nil, o.home)
	}
	if views == 0 {
		t.Fatal("the view was never asked for")
	}
	// without sandboxes nothing is confined (nothing is mounted)
	m.Isolate = false
	if o := open(root, "apps/bob"); o.restricted || o.home.confines() {
		t.Fatalf("no sandboxes: restricted %v", o.restricted)
	}
}

// A session that is being opened is no session yet for a sweep: its home
// was decided before, and it is listed only once its sandbox has started
// (a VM takes a while). A trust that stops holding in between is seen when
// the session registers — its home, and the sign-in it carries — and one
// opened on a copy that is being forgotten ends as it registers.
func TestHomeJudgedAgainAtRegistration(t *testing.T) {
	m, tiles, store := homeRig(t)
	tiles.set("apps/bob", func(x *homeTile) { x.owner = "user:bob" })
	tiles.set("apps/alice", func(x *homeTile) { x.owner = "user:alice" })
	alice := person("alice")
	trustNow(t, store, tiles, "alice", "apps/bob")

	// nothing happened between the plan and the listing: it stays
	calm := liveSession(t, m, alice, "apps/bob")
	m.registered(calm)
	if !alive(m, calm.ID) || !calm.realHome() {
		t.Fatal("a session nothing happened to was ended at its registration")
	}
	// the plan is made (her real home: she trusts the tile) …
	plan := m.homePlanFor(alice, "apps/bob", false)
	if plan.mode != HomeOwn {
		t.Fatalf("the plan: %+v", plan)
	}
	// … then, while the sandbox starts, she takes the trust back; the sweep
	// that follows sees no such session (it ends the one that is listed)
	for _, tr := range store.Trusted("alice") {
		if _, err := store.Untrust("alice", tr.ID); err != nil {
			t.Fatal(err)
		}
	}
	if n := m.EndSigninSessionsOn("alice", "apps/bob", "untrusted"); n != 1 {
		t.Fatalf("the sweep ended %d sessions, want the listed one", n)
	}
	waitGone(t, m, calm.ID)
	// … and the session registers: judged now, ended, told why
	late := fakeSession(t, m, "alice", "apps/bob")
	late.home = sessionHome{plan: plan}
	m.registered(late)
	waitGone(t, m, late.ID)
	if got := string(late.hub.Tail(4096)); !strings.Contains(got, "had your real home") {
		t.Fatalf("the session that registered late was not told why: %q", got)
	}
	// a plan made after the sweep is not judged twice, and one on her own tile never ends
	own := liveSession(t, m, alice, "apps/alice")
	m.HomeSweep()
	m.registered(own)
	if !alive(m, own.ID) {
		t.Fatal("her own tile's session was ended by a later sweep's generation")
	}
	// a session on the copy is never ended by a trust change, late or not
	onCopy := liveSession(t, m, alice, "apps/bob")
	m.HomeSweep()
	m.registered(onCopy)
	if !alive(m, onCopy.ID) {
		t.Fatal("a session on a copy was ended at its registration")
	}
}

// Forget ends the sessions on a copy; a start that is under way is waited
// for and ends itself as it registers — never a session left running on a
// layer that was removed under it. One that doesn't come up in time makes
// the forget fail with nothing removed.
func TestHomeForgetDuringAStart(t *testing.T) {
	m, tiles, _ := homeRig(t)
	tiles.set("apps/bob", func(x *homeTile) { x.owner = "user:bob" })
	alice := person("alice")
	home := HomeDir(m.Root, "alice")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	runs := fakeRuns(t, m)
	o := openOpts{homeKey: "alice", home: m.homePlanFor(alice, "apps/bob", false)}
	// a start is under way — the first ever on the tile: its home is being
	// seeded (the layer and its record exist, the layer's lock is held)
	run := m.copies.run
	starting, goOn := make(chan struct{}), make(chan struct{})
	m.copies.run = func(c confine.Cmd) error {
		close(starting)
		<-goOn
		return run(c)
	}
	type bound struct {
		dir string
		rel func()
		err error
	}
	got := make(chan bound, 1)
	go func() {
		_, dir, rel, err := m.homeBind(home, o)
		got <- bound{dir, rel, err}
	}()
	<-starting
	src := mustSource(t, tiles, "alice", "apps/bob")
	dir, _ := m.freshHomeAt("alice", src)
	id := filepath.Base(dir)
	old := forgetWait
	forgetWait = 300 * time.Millisecond
	defer func() { forgetWait = old }()
	forgot := make(chan error, 1)
	go func() {
		_, _, err := m.ForgetHomeCopy("alice", id, "forgotten")
		forgot <- err
	}()
	select {
	case err := <-forgot:
		t.Fatalf("forget did not wait for the start that holds the layer: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(goOn) // the home is ready: the start has its bind, and is not a listed session yet
	b := <-got
	if b.err != nil {
		t.Fatalf("the start: %v", b.err)
	}
	// it doesn't register in time: forget fails, and NOTHING was removed — its home is there
	if err := <-forgot; err == nil || !strings.Contains(err.Error(), "still starting or ending — nothing was removed") {
		t.Fatalf("forget with a start in flight: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "meta.json")); err != nil {
		t.Fatalf("the layer was removed under a starting session: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "home", ".bashrc")); err != nil || len(*runs) != 1 {
		t.Fatalf("the starting session's home was touched under it: %v (%d runs)", err, len(*runs))
	}

	// again, and this time the session registers while the forget waits: it ends itself, and the home goes
	forgetWait = 20 * time.Second
	go func() {
		_, _, err := m.ForgetHomeCopy("alice", id, "forgotten")
		forgot <- err
	}()
	for deadline := time.Now().Add(5 * time.Second); !m.copies.forgetting(dir); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("forget never started")
		}
	}
	// a new start on a home being forgotten is refused
	if _, _, _, err := m.homeBind(home, o); err == nil || !strings.Contains(err.Error(), "being forgotten") {
		t.Fatalf("a start on a copy being forgotten: %v", err)
	}
	s := fakeSession(t, m, "alice", "apps/bob")
	m.mu.Lock()
	s.home = sessionHome{plan: o.home, dir: b.dir}
	m.mu.Unlock()
	go func() { // (its sandbox goes when it ends: its count is released)
		for alive(m, s.ID) {
			time.Sleep(time.Millisecond)
		}
		b.rel()
	}()
	m.registered(s)
	waitGone(t, m, s.ID)
	// the forget looks for such sessions too: whichever ends it first says why (what registering says: TestHomeRegisteredDuringAForget)
	if got := string(s.hub.Tail(4096)); !strings.Contains(got, "forgotten") {
		t.Fatalf("the session that started during a forget was not told: %q", got)
	}
	if err := <-forgot; err != nil {
		t.Fatalf("forget once the starting session ended: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("the forgotten layer is still there: %v", err)
	}
}

// A session that registers while its home is being forgotten ends as it does,
// and is told why, whether or not the forget has seen it.
func TestHomeRegisteredDuringAForget(t *testing.T) {
	m, _, _ := homeRig(t)
	s := fakeSession(t, m, "alice", "apps/bob")
	const dir = "a home being forgotten" // (no forget runs: nobody else ends it)
	m.copies.mu.Lock()
	m.copies.removing = map[string]bool{dir: true}
	m.copies.mu.Unlock()
	m.mu.Lock()
	s.home = sessionHome{dir: dir}
	m.mu.Unlock()
	if !m.registered(s) {
		t.Fatal("it was not ended")
	}
	waitGone(t, m, s.ID)
	if got := string(s.hub.Tail(4096)); !strings.Contains(got, "being forgotten while this session started") {
		t.Fatalf("it was not told: %q", got)
	}
}

// The host's file can forbid trusting with no request to xbind: the home
// rule looks at every judgement, an unusable trust gives the copy, and the
// first time it is seen the sessions that had the real home on a trust end.
func TestHomeTrustSwitchedOffByTheHost(t *testing.T) {
	m, tiles, store := homeRig(t)
	tiles.set("apps/bob", func(x *homeTile) { x.owner = "user:bob" })
	tiles.set("apps/alice", func(x *homeTile) { x.owner = "user:alice" })
	alice := person("alice")
	trustNow(t, store, tiles, "alice", "apps/bob")
	var off atomic.Bool
	m.SigninTrustOff = func() bool { return off.Load() }
	onTrust := liveSession(t, m, alice, "apps/bob")
	if !onTrust.realHome() {
		t.Fatal("a trusted tile's session is not on the real home")
	}
	// the host's file changes; nobody calls a route. The next thing anyone
	// does is open a terminal on her own tile (no sign-in is judged)
	off.Store(true)
	if _, err := store.SetTrustPolicy(false); err != nil {
		t.Fatal(err)
	}
	if pl := m.homePlanFor(alice, "apps/alice", false); pl.mode != HomeOwn {
		t.Fatalf("her own tile: %+v", pl)
	}
	waitGone(t, m, onTrust.ID)
	if pl := m.homePlanFor(alice, "apps/bob", false); pl.mode != HomeFresh || pl.trust == nil || pl.trust.Allowed {
		t.Fatalf("the tile she trusted, with trusting off: %+v", pl)
	}
}

// The sticky condition: a tile that is only hers now, which someone else
// could change before, is not "hers alone" — the copy, until she answers.
func TestHomeRuleRemembersPastEditors(t *testing.T) {
	m, tiles, store := homeRig(t)
	tiles.past = signins.NewPast(filepath.Join(m.Root, "data", "signins", "tiles.json"), nil)
	tiles.set("apps/alice", func(x *homeTile) { x.owner = "user:alice" })
	tiles.set("apps/ws", func(x *homeTile) {})
	alice, root := person("alice"), adminPerson("root")
	if pl := m.homePlanFor(alice, "apps/alice", false); pl.mode != HomeOwn {
		t.Fatalf("her own tile, never shared: %+v", pl)
	}
	if pl := m.homePlanFor(root, "apps/ws", false); pl.mode != HomeOwn {
		t.Fatalf("an admin on the workspace's tile: %+v", pl)
	}
	if tiles.past.Recorded() != 0 {
		t.Fatalf("a workspace nobody shared anything in recorded %d tiles", tiles.past.Recorded())
	}
	own := liveSession(t, m, alice, "apps/alice")
	// mallory gets write, leaves a hook, loses write — seen at the events
	tiles.set("apps/alice", func(x *homeTile) { x.editors = []string{"mallory"} })
	if n := m.HomeSweep(); n != 1 {
		t.Fatalf("mallory gained write: the sweep ended %d real-home sessions", n)
	}
	waitGone(t, m, own.ID)
	tiles.set("apps/alice", func(x *homeTile) { x.editors = nil })
	pl := m.homePlanFor(alice, "apps/alice", false)
	if pl.mode != HomeFresh || !strings.Contains(pl.why, "apps/alice wasn't always only yours — mallory could change it until ") || pl.trust == nil || len(pl.trust.Past) != 1 {
		t.Fatalf("her tile after mallory lost write: %+v trust %+v", pl, pl.trust)
	}
	// her answer — for the card that names mallory — gives it back
	trustNow(t, store, tiles, "alice", "apps/alice")
	if pl := m.homePlanFor(alice, "apps/alice", false); pl.mode != HomeOwn {
		t.Fatalf("after her answer: %+v", pl)
	}
	// a workspace tile a non-admin could edit: the admin's exemption is gone until they answer
	tiles.set("apps/ws", func(x *homeTile) { x.editors = []string{"frank"} })
	m.homePlanFor(root, "apps/ws", false)
	tiles.set("apps/ws", func(x *homeTile) { x.editors = nil })
	if pl := m.homePlanFor(root, "apps/ws", false); pl.mode != HomeFresh || !strings.Contains(pl.why, "frank could change it until") {
		t.Fatalf("a workspace tile frank could edit, for an admin: %+v", pl)
	}
}

// The words every client says.
func TestHomeWords(t *testing.T) {
	if HomeWords(HomeOwn) != "home: yours" || HomeWords(HomeFresh) != "home: fresh here" || HomeWords(HomeCopy) != HomeWords(HomeFresh) {
		t.Fatalf("%q / %q", HomeWords(HomeOwn), HomeWords(HomeFresh))
	}
}

// fakeSession puts a live shell session of homeKey's on tile into m: a
// process on a terminal that sleeps, pumped and removed like a real one.
func fakeSession(t *testing.T, m *Manager, homeKey, tile string) *Session {
	t.Helper()
	cmd := exec.Command("sleep", "600")
	f, err := pty.Start(cmd)
	if err != nil {
		t.Fatal(err)
	}
	s := &Session{ID: util.RandomToken(8), Cwd: tile, tile: tile, cmd: cmd, pty: f, kind: KindShell, homeKey: homeKey,
		born: time.Now(), hub: termwire.NewHub(maxScrollback)}
	m.mu.Lock()
	m.sessions[s.ID] = s
	m.mu.Unlock()
	done := make(chan struct{})
	go s.pump(func() { m.remove(s.ID); close(done) })
	t.Cleanup(func() {
		s.kill()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Errorf("session %s did not end", s.ID)
		}
	})
	return s
}

func alive(m *Manager, id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sessions[id] != nil
}

func waitGone(t *testing.T, m *Manager, id string) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); alive(m, id); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("session %s is still there", id)
		}
	}
}

// untar extracts a tar stream of directories and regular files into dir, keeping what is
// there (the seed's --skip-old-files): the confined tar's stand-in.
func untar(r io.Reader, dir string) error {
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag == tar.TypeDir { // the directories a new home is born with (HomeDirs)
			if err := os.Mkdir(filepath.Join(dir, h.Name), os.FileMode(h.Mode)); err != nil && !errors.Is(err, fs.ErrExist) {
				return err
			}
			continue
		}
		if h.Typeflag != tar.TypeReg || strings.Contains(h.Name, "/") {
			return errors.New("not a plain file: " + h.Name)
		}
		p := filepath.Join(dir, h.Name)
		if _, err := os.Lstat(p); err == nil {
			continue
		}
		b, err := io.ReadAll(tr)
		if err != nil {
			return err
		}
		if err := os.WriteFile(p, b, os.FileMode(h.Mode)); err != nil {
			return err
		}
	}
}

// The question (D255): no answer — ask, with the question, of a person who
// can answer; "use a fresh home here" remembered; trust is the trust; a
// trust that goes void asks again; never asked of an agent, a token or a
// tile's credentials, and nothing of it on a row the agent reads.
func TestHomeQuestion(t *testing.T) {
	m, tiles, store := homeRig(t)
	tiles.set("apps/alice", func(x *homeTile) { x.owner = "user:alice" })
	tiles.set("apps/bob", func(x *homeTile) { x.owner = "user:bob" })
	alice := person("alice")
	delegate := auth.Principal{UserID: "alice", User: alice.User, Via: "delegate", Agent: "system/agent"}

	pl := m.homePlanFor(alice, "apps/bob", false)
	if pl.mode != HomeFresh || !pl.ask || pl.choice != "" || pl.trusted || pl.trust == nil || pl.trust.Basis == "" {
		t.Fatalf("no answer yet: %+v", pl)
	}
	if v := pl.view(m, false); !v.Ask || v.Choice != "" || v.Trust == nil {
		t.Fatalf("no answer yet, the view: %+v", v)
	}
	// her own tile: nothing to ask
	if pl := m.homePlanFor(alice, "apps/alice", false); pl.mode != HomeOwn || pl.ask || pl.choice != "" || pl.trusted {
		t.Fatalf("her own tile: %+v", pl)
	}
	// never asked of her agent, a terminal's token, a tile's credentials
	for name, p := range map[string]auth.Principal{
		"her agent":        delegate,
		"a terminal token": {UserID: "alice", User: alice.User, Via: "terminal", Component: "apps/bob"},
		"a frame":          {UserID: "alice", User: alice.User, Via: "frame", Component: "apps/bob"},
	} {
		if pl := m.homePlanFor(p, "apps/bob", false); pl.mode != HomeFresh || pl.ask || pl.trust != nil {
			t.Errorf("%s: %+v", name, pl)
		}
	}
	// "use a fresh home here": remembered, asked no more
	src := mustSource(t, tiles, "alice", "apps/bob")
	if err := m.ChooseFreshHome("alice", src, "sheet"); err != nil {
		t.Fatal(err)
	}
	if pl := m.homePlanFor(alice, "apps/bob", false); pl.mode != HomeFresh || pl.ask || pl.choice != HomeChoseFresh || pl.trust == nil {
		t.Fatalf("after 'a fresh home here': %+v", pl)
	}
	if m.homeChoseFresh("carol", src) {
		t.Fatal("her answer is carol's too")
	}
	// the answer alone makes no home: nothing is listed until a session makes it
	if rows := m.HomeCopies("alice"); len(rows) != 0 {
		t.Fatalf("an answer listed a home: %+v", rows)
	}
	// trust: the real home, the answer "trust"; the fresh mark forgotten (the server's trustTile does it)
	trustNow(t, store, tiles, "alice", "apps/bob")
	m.ClearHomeChoice("alice", src.ID)
	if pl := m.homePlanFor(alice, "apps/bob", false); pl.mode != HomeOwn || !pl.trusted || pl.choice != HomeChoseTrust || pl.ask {
		t.Fatalf("trusted: %+v", pl)
	}
	if v := m.homePlanFor(alice, "apps/bob", false).view(m, false); !v.Trusted || v.Choice != HomeChoseTrust {
		t.Fatalf("trusted, the view: %+v", v)
	}
	if v := m.homePlanFor(delegate, "apps/bob", false).view(m, true); v.Mode != HomeOwn || v.Trusted || v.Choice != "" || v.Ask {
		t.Fatalf("a row the agent reads: %+v", v)
	}
	// the trust goes void: asked again, with the tile as it is
	tiles.set("apps/bob", func(x *homeTile) { x.editors = []string{"mallory"} })
	if pl := m.homePlanFor(alice, "apps/bob", false); pl.mode != HomeFresh || !pl.ask || pl.choice != "" || !strings.Contains(pl.why, "mallory can change it") {
		t.Fatalf("a void trust: %+v", pl)
	}
	// a tile made again at the path: another identity, no answer
	if err := m.ChooseFreshHome("alice", mustSource(t, tiles, "alice", "apps/bob"), "sheet"); err != nil {
		t.Fatal(err)
	}
	tiles.set("apps/bob", func(x *homeTile) { x.ident = "i-remade" })
	if pl := m.homePlanFor(alice, "apps/bob", false); !pl.ask || pl.choice != "" {
		t.Fatalf("a tile made again keeps the old tile's answer: %+v", pl)
	}
	// trusting switched off: still asked (a fresh home, or Cancel), the question says why
	if _, err := store.SetTrustPolicy(false); err != nil {
		t.Fatal(err)
	}
	if pl := m.homePlanFor(alice, "apps/bob", false); !pl.ask || pl.trust == nil || pl.trust.Allowed {
		t.Fatalf("trusting off: %+v", pl)
	}
}

// A start that says it asks (home=ask) on a tile with no answer is refused
// with the question and starts NOTHING — no session, no home made, not
// even the person's real home directory; with the answer, or without the
// word, the start goes on (here it then fails for want of a sandbox).
func TestHomeAskStartsNothing(t *testing.T) {
	m, tiles, _ := homeRig(t)
	tiles.set("apps/bob", func(x *homeTile) { x.owner = "user:bob" })
	alice := person("alice")
	alice.User.Tiles = map[string]string{"apps/*": users.LevelTerminal}
	dial := func(q string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/ws/term?cwd=apps/bob"+q, nil)
		r = r.WithContext(auth.WithPrincipal(r.Context(), alice))
		w := httptest.NewRecorder()
		m.ServeWS(w, r)
		return w
	}
	w := dial("&home=ask")
	var got struct {
		Error     string
		NeedsHome *SigninTrust
		Docs      string
	}
	if w.Code != 409 || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.NeedsHome == nil || got.NeedsHome.Basis == "" || got.NeedsHome.Tile != "apps/bob" ||
		got.NeedsHome.OwnerKind != "person" || got.Docs != HomeDocs || !strings.Contains(got.Error, "which home") {
		t.Fatalf("a dial that asks, no answer: %d %s", w.Code, w.Body.String())
	}
	if n := len(m.sorted()); n != 0 {
		t.Fatalf("%d sessions started", n)
	}
	for _, p := range []string{filepath.Join(m.Root, "data", "home-copies"), HomeDir(m.Root, "alice")} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("a refused start made %s: %v", p, err)
		}
	}
	// an agent session that asks: the same refusal
	if _, code, err := m.OpenAgentWith(alice, AgentOpen{Cwd: "apps/bob", Provider: "claude", HomeAsk: true}); code != 409 || !errors.As(err, new(*NeedsHomeError)) {
		if code != 503 { // (no bx here: refused before the home is judged — the server's test drives the route)
			t.Fatalf("an agent session that asks: %d %v", code, err)
		}
	}
	// without the word: past the question (and refused only for want of a sandbox)
	if w := dial(""); w.Code == 409 || !strings.Contains(w.Body.String(), "sandbox") {
		t.Fatalf("a dial that doesn't ask: %d %s", w.Code, w.Body.String())
	}
	// answered: past it too
	if err := m.ChooseFreshHome("alice", mustSource(t, tiles, "alice", "apps/bob"), "sheet"); err != nil {
		t.Fatal(err)
	}
	if w := dial("&home=ask"); w.Code == 409 {
		t.Fatalf("a dial that asks, answered: %d %s", w.Code, w.Body.String())
	}
}

// What a session on a fresh home says first: once per home when the person
// chose it; every time when nobody asked them (its client couldn't) — with
// how to change it (a copy kept from before: TestHomeKeepsACopyLayerAsItWas).
func TestHomeUnaskedStartsFresh(t *testing.T) {
	m, tiles, _ := homeRig(t)
	runs := fakeRuns(t, m)
	tiles.set("apps/bob", func(x *homeTile) { x.owner = "user:bob" })
	alice := person("alice")
	start := func() []string {
		t.Helper()
		o := openOpts{homeKey: "alice", home: m.homePlanFor(alice, "apps/bob", false), launch: &sbxLaunch{}}
		_, dir, rel, err := m.homeBind(HomeDir(m.Root, "alice"), o)
		if err != nil {
			t.Fatal(err)
		}
		defer rel()
		o.launch.homeDir = dir
		lines, _ := m.homeNote(o)
		return lines
	}
	// no answer: said every time, with the why and how to change it
	for i := 0; i < 2; i++ {
		got := strings.Join(start(), "\n")
		if !strings.Contains(got, "fresh home for apps/bob: nothing from your home is visible to this tile") || !strings.Contains(got, "xbin did not ask you which home to use here") ||
			!strings.Contains(got, "it belongs to bob") || !strings.Contains(got, "home chip") {
			t.Fatalf("start %d without an answer: %s", i, got)
		}
	}
	if len(*runs) != 1 {
		t.Fatalf("the home was seeded %d times", len(*runs))
	}
	// answered "fresh": said once (it was said already: now nothing)
	if err := m.ChooseFreshHome("alice", mustSource(t, tiles, "alice", "apps/bob"), "sheet"); err != nil {
		t.Fatal(err)
	}
	if got := start(); len(got) != 0 {
		t.Fatalf("an answered fresh home, told already: %q", got)
	}
}

// layerHash is every name under dir's parts (not followed), with its type, mode,
// size, time and content: what a layer kept from before must keep.
func layerHash(t *testing.T, dir string, parts ...string) string {
	t.Helper()
	var b strings.Builder
	for _, part := range parts {
		root := filepath.Join(dir, part)
		err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			fi, err := os.Lstat(p)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(dir, p)
			fmt.Fprintf(&b, "%s %v %d %d", rel, fi.Mode(), fi.Size(), fi.ModTime().UnixNano())
			switch {
			case fi.Mode()&os.ModeSymlink != 0:
				l, _ := os.Readlink(p)
				b.WriteString(" -> " + l)
			case fi.Mode().IsRegular():
				c, err := os.ReadFile(p)
				if err != nil {
					return err
				}
				b.WriteString(" " + string(c))
			}
			b.WriteString("\n")
			return nil
		})
		if err != nil {
			t.Fatalf("hashing %s: %v", root, err)
		}
	}
	return b.String()
}

// v0.3.82–85 kept a copy-on-write layer per person and tile (D245): its
// upper may hold copies of real-home files a copy session changed (keys,
// logins, history). It never becomes the fresh home: it is kept exactly as
// it is — never mounted, never changed, listed as kept from before, with
// its own Forget — and the tile's fresh home is a new home/ beside it,
// seeded as any other. What is what is read from the disk, never from
// meta.json: a downgrade to v0.3.85 rewrites that one with its own fields
// (and writes into upper/), and the upgrade back still binds home/.
func TestHomeKeepsACopyLayerAsItWas(t *testing.T) {
	m, tiles, _ := homeRig(t)
	runs := fakeRuns(t, m)
	var measured []string
	m.copies.usage = func(dir string) (int64, error) { measured = append(measured, dir); return 4096, nil }
	tiles.set("apps/bob", func(x *homeTile) { x.owner = "user:bob" })
	tiles.set("apps/org", func(x *homeTile) { x.owner = "org:acme" })
	tiles.set("apps/carol", func(x *homeTile) { x.owner = "user:carol" })
	alice := person("alice")
	write := func(p, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	v1meta := func(dir, tile string) {
		t.Helper()
		meta, _ := json.Marshal(map[string]any{"v": 1, "tile": tile, "ident": "i-" + tile, "created": 7, "told": true})
		write(filepath.Join(dir, "meta.json"), string(meta))
	}
	v1 := func(tile string) string {
		t.Helper()
		dir, _ := m.freshHomeAt("alice", mustSource(t, tiles, "alice", tile))
		if err := os.MkdirAll(filepath.Join(dir, "work", "work"), 0o700); err != nil {
			t.Fatal(err)
		}
		v1meta(dir, tile)
		write(filepath.Join(dir, "overlay"), "kernel\n")
		return dir
	}
	open := func(tile string) (string, *sandbox.Bind, []string) {
		t.Helper()
		o := openOpts{homeKey: "alice", home: m.homePlanFor(alice, tile, false), launch: &sbxLaunch{}}
		b, dir, rel, err := m.homeBind(HomeDir(m.Root, "alice"), o)
		if err != nil {
			t.Fatalf("%s: %v", tile, err)
		}
		rel()
		o.launch.homeDir = dir
		lines, _ := m.homeNote(o)
		return dir, b, lines
	}
	rowsOf := func(tile string) (home, before *HomeCopyInfo) {
		for _, r := range m.HomeCopies("alice") {
			switch {
			case r.Tile == tile && r.Before:
				before = &r
			case r.Tile == tile:
				home = &r
			}
		}
		return home, before
	}
	// a layer whose copy-up holds copies of her real home's files
	dir := v1("apps/bob")
	write(filepath.Join(dir, "upper", ".ssh", "id_ed25519"), "COPIED-KEY\n")
	write(filepath.Join(dir, "upper", ".bashrc"), "# hers, from the copy\n")
	write(filepath.Join(dir, "upper", ".claude", ".wh.history"), "") // fuse-overlayfs's whiteout of a deleted file
	kept := []string{"upper", "work", "overlay"}
	sum := layerHash(t, dir, kept...)
	// before any session: listed, as kept from before
	if home, before := rowsOf("apps/bob"); home != nil || before == nil || before.ID != filepath.Base(dir)+".before" || before.Bytes != 4096 || before.Sessions != 0 {
		t.Fatalf("a D245 layer before its first session: home %+v kept %+v", home, before)
	}
	got, b, lines := open("apps/bob")
	if got != dir || b.Source() != filepath.Join(dir, "home") {
		t.Fatalf("the fresh home beside a layer from before: layer %s bind %+v", got, b)
	}
	if bb, _ := os.ReadFile(filepath.Join(dir, "home", ".bashrc")); string(bb) != "# the skeleton's bashrc\n" {
		t.Fatalf("the fresh home's .bashrc: %q", bb)
	}
	if _, err := os.Lstat(filepath.Join(dir, "home", ".ssh")); !os.IsNotExist(err) {
		t.Fatalf("the copied key reached the fresh home: %v", err)
	}
	if len(*runs) != 1 || (*runs)[0].Argv[0] != "tar" {
		t.Fatalf("the runs: %+v (only the seed)", *runs)
	}
	if now := layerHash(t, dir, kept...); now != sum {
		t.Fatalf("the layer kept from before changed:\n%s\nnow:\n%s", sum, now)
	}
	if j := strings.Join(lines, " "); !strings.Contains(j, "is kept as it was and not used") || !strings.Contains(j, "(keys, logins, history)") {
		t.Fatalf("the first session's note: %q", lines)
	}
	if home, before := rowsOf("apps/bob"); home == nil || home.ID != filepath.Base(dir) || home.Before || before == nil || !before.Before {
		t.Fatalf("the list: home %+v kept %+v", home, before)
	}
	if _, _, again := open("apps/bob"); len(*runs) != 1 || strings.Contains(strings.Join(again, " "), "kept as it was") {
		t.Fatalf("seeded twice, or said twice: %d runs, %q", len(*runs), again)
	}
	// a downgrade to v0.3.85 and back: it rewrote the record with its own
	// fields and wrote into the upper; home/ is still the home
	write(filepath.Join(dir, "home", "notes"), "the fresh home's\n")
	v1meta(dir, "apps/bob")
	write(filepath.Join(dir, "upper", ".downgraded"), "from v0.3.85\n")
	sum = layerHash(t, dir, kept...)
	got, b, _ = open("apps/bob")
	if got != dir || b.Source() != filepath.Join(dir, "home") {
		t.Fatalf("after a downgrade-shaped record: bind %+v", b)
	}
	if bb, _ := os.ReadFile(filepath.Join(dir, "home", "notes")); string(bb) != "the fresh home's\n" {
		t.Fatalf("the fresh home lost its file: %q", bb)
	}
	if now := layerHash(t, dir, kept...); now != sum {
		t.Fatalf("the layer kept from before changed after the downgrade")
	}
	if home, before := rowsOf("apps/bob"); home == nil || before == nil {
		t.Fatalf("the list after the downgrade: home %+v kept %+v", home, before)
	}
	// a downgrade-shaped record on a layer with only a fresh home: v0.3.85
	// made upper/ and work/ beside it — kept from before, never the home
	org := filepath.Join(m.homeCopiesRoot("alice"), homeCopyID("i-apps/org"))
	open("apps/org")
	v1meta(org, "apps/org")
	write(filepath.Join(org, "upper", ".bash_history"), "ls ~/.ssh\n")
	if err := os.MkdirAll(filepath.Join(org, "work", "work"), 0o700); err != nil {
		t.Fatal(err)
	}
	orgSum := layerHash(t, org, "upper", "work")
	if _, b, _ := open("apps/org"); b.Source() != filepath.Join(org, "home") || layerHash(t, org, "upper", "work") != orgSum {
		t.Fatalf("a v0.3.85 upper beside a fresh home: bind %+v", b)
	}
	if home, before := rowsOf("apps/org"); home == nil || before == nil {
		t.Fatalf("its list: home %+v kept %+v", home, before)
	}
	// an upper that is a link: kept as it is, never followed — nor measured
	link := v1("apps/carol")
	if err := os.Symlink("/etc", filepath.Join(link, "upper")); err != nil {
		t.Fatal(err)
	}
	measured = nil
	_, b, _ = open("apps/carol")
	if l, err := os.Readlink(filepath.Join(link, "upper")); err != nil || l != "/etc" || b.Source() != filepath.Join(link, "home") {
		t.Fatalf("a linked upper: %q %v, bind %+v", l, err, b)
	}
	if _, before := rowsOf("apps/carol"); before == nil || before.Bytes != 0 || slices.Contains(measured, filepath.Join(link, "upper")) {
		t.Fatalf("a linked upper was measured: %+v %q", before, measured)
	}
	// Forget, the copy kept from before: only it goes, the fresh home stays
	if _, ended, err := m.ForgetHomeCopy("alice", filepath.Base(dir)+".before", "why"); err != nil || ended != 0 {
		t.Fatalf("forgetting the copy kept from before: %d %v", ended, err)
	}
	for _, gone := range kept {
		if _, err := os.Lstat(filepath.Join(dir, gone)); !os.IsNotExist(err) {
			t.Errorf("%s is still there: %v", gone, err)
		}
	}
	if bb, _ := os.ReadFile(filepath.Join(dir, "home", "notes")); string(bb) != "the fresh home's\n" {
		t.Fatalf("forgetting the copy from before took the fresh home: %q", bb)
	}
	if home, before := rowsOf("apps/bob"); home == nil || before != nil {
		t.Fatalf("the list: home %+v kept %+v", home, before)
	}
	if _, _, err := m.ForgetHomeCopy("alice", filepath.Base(dir)+".before", "why"); !errors.Is(err, ErrNoHomeCopy) {
		t.Fatalf("forgotten twice: %v", err)
	}
	// Forget, the fresh home: the copy kept from before stays
	if _, _, err := m.ForgetHomeCopy("alice", filepath.Base(org), "why"); err != nil {
		t.Fatal(err)
	}
	if home, before := rowsOf("apps/org"); home != nil || before == nil || layerHash(t, org, "upper", "work") != orgSum {
		t.Fatalf("forgetting the fresh home: home %+v kept %+v", home, before)
	}
	// …and the copy kept from before then, with nothing else left: the layer
	if _, _, err := m.ForgetHomeCopy("alice", filepath.Base(org)+".before", "why"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(org); !os.IsNotExist(err) {
		t.Fatalf("an empty layer was left: %v", err)
	}
	for _, bad := range []string{"..", filepath.Base(dir) + ".before.before", ".before", "../x.before"} {
		if _, _, err := m.ForgetHomeCopy("alice", bad, "why"); !errors.Is(err, ErrNoHomeCopy) {
			t.Errorf("forget %q: %v", bad, err)
		}
	}
}

// A session's own token (bx agent history in a shell, a coding agent's
// tools) reads only the past sessions that ran on its own kind of home: a
// token from a session on a tile's fresh home never lists, reads or
// resumes one recorded with the real home — nor one with no home recorded
// (before D245: the real home). The person's own credential reads all of
// theirs, as before; a token whose session is gone reads none.
func TestHomeHistoryByHomeKind(t *testing.T) {
	m, tiles, _ := homeRig(t)
	tiles.set("apps/bob", func(x *homeTile) { x.owner = "user:bob" })
	tiles.set("apps/alice", func(x *homeTile) { x.owner = "user:alice" })
	alice := person("alice")
	fresh := liveSession(t, m, alice, "apps/bob")
	own := liveSession(t, m, alice, "apps/alice")
	if fresh.home.plan.mode != HomeFresh || own.home.plan.mode != HomeOwn {
		t.Fatalf("the rig: %+v %+v", fresh.home.plan, own.home.plan)
	}
	fresh.token, own.token = "tok-fresh", "tok-own"
	tok := func(tok, tile string) auth.Principal {
		return auth.Principal{Component: tile, UserID: "alice", Via: "terminal", TermRef: auth.TerminalRef(tok),
			User: &users.User{ID: "alice", Role: users.RoleAdmin}}
	}
	seed := func(id, tile, home string) {
		t.Helper()
		dir := filepath.Join(m.Root, "data", "agent-history", "alice", util.CompKey(tile))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		h := ""
		if home != "" {
			h = fmt.Sprintf(`,"home":%q`, home)
		}
		f := fmt.Sprintf(`{"meta":{"id":%q,"cwd":%q,"provider":"claude","created":"2026-01-01T00:00:00Z","ended":"2026-01-01T00:01:00Z","turns":1,"preview":"secret of %s","acpSessionId":"c-%s","loadable":true%s},"events":[{"seq":1,"ts":1,"type":"status","data":{"status":"idle"}}]}`, id, tile, id, id, h)
		if err := os.WriteFile(filepath.Join(dir, id+".json"), []byte(f), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	seed("h-own", "apps/bob", HomeOwn) // before she was asked — or while she trusted bob's tile
	seed("h-none", "apps/bob", "")     // older than any home recorded: the real home
	seed("h-fresh", "apps/bob", HomeFresh)
	seed("h-copy", "apps/bob", HomeCopy) // D245's copy: the tile's own home kind
	seed("h-mine", "apps/alice", HomeOwn)
	ids := func(p auth.Principal) string {
		var out []string
		f := m.HistoryHomeFilter(p)
		for _, r := range m.ListHistory(HistoryOf(p), "", nil) {
			if f == nil || f(r) {
				out = append(out, r.ID)
			}
		}
		sort.Strings(out)
		return strings.Join(out, " ")
	}
	if got := ids(tok("tok-fresh", "apps/bob")); got != "h-copy h-fresh" {
		t.Fatalf("a fresh-home session's token lists %q", got)
	}
	if got := ids(tok("tok-own", "apps/alice")); got != "h-mine h-none h-own" {
		t.Fatalf("a real-home session's token lists %q", got)
	}
	if got := ids(tok("tok-ended", "apps/bob")); got != "" {
		t.Fatalf("a token whose session is gone lists %q", got)
	}
	if m.HistoryHomeFilter(alice) != nil || ids(alice) != "h-copy h-fresh h-mine h-none h-own" {
		t.Fatalf("her own credential: %q", ids(alice))
	}
	for _, id := range []string{"h-own", "h-none"} {
		meta, _, err := m.ReadHistory(HistoryOf(tok("tok-fresh", "apps/bob")), id)
		if f := m.HistoryHomeFilter(tok("tok-fresh", "apps/bob")); err != nil || f(meta) {
			t.Fatalf("the fresh-home token may read %s: %v", id, err)
		}
		_, code, err := m.OpenAgentWith(tok("tok-fresh", "apps/bob"), AgentOpen{Cwd: "apps/bob", Resume: id})
		if code != 404 || err == nil || !strings.Contains(err.Error(), "no such past session") {
			t.Fatalf("the fresh-home token resumed %s: %d %v", id, code, err)
		}
	}
}

// The tile is read again where its home is had: one deleted and made
// again at its path (another identity) — or whose identity can't be read
// now — between the decision and the bind gets no home at all, neither
// the old tile's fresh home nor a new one, and the start is refused.
func TestHomeTileIdentityAtTheBind(t *testing.T) {
	m, tiles, _ := homeRig(t)
	fakeRuns(t, m)
	tiles.set("apps/bob", func(x *homeTile) { x.owner = "user:bob" })
	alice := person("alice")
	old := mustSource(t, tiles, "alice", "apps/bob")
	for _, ident := range []string{"i-apps/bob-made-again", ""} {
		tiles.set("apps/bob", func(x *homeTile) { x.ident = old.ID })
		o := openOpts{homeKey: "alice", home: m.homePlanFor(alice, "apps/bob", false), launch: &sbxLaunch{}}
		if o.home.mode != HomeFresh {
			t.Fatalf("the rig: %+v", o.home)
		}
		tiles.set("apps/bob", func(x *homeTile) { x.ident = ident }) // as the session is being opened
		b, _, rel, err := m.homeBind(HomeDir(m.Root, "alice"), o)
		rel()
		if err == nil || b != nil || !strings.Contains(err.Error(), "changed while this session was being opened") {
			t.Fatalf("identity %q at the bind: %+v %v", ident, b, err)
		}
		if ents, _ := os.ReadDir(m.homeCopiesRoot("alice")); len(ents) != 0 {
			t.Fatalf("identity %q at the bind made a home: %v", ident, ents)
		}
	}
}
