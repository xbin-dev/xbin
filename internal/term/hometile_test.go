package term

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/homestore"
)

// sealedErr is the store's own "the vault is sealed".
func sealedErr() error {
	return (&homestore.Policy{Sealed: func() bool { return true }}).MeasureDue(context.Background(), "x")
}

// tileLayer makes homeKey's layer of the tile with identity ident by hand —
// its record, and a plaintext home/ when plain — and answers its id.
func tileLayer(t *testing.T, m *Manager, homeKey, tile, ident string, plain bool) (string, string) {
	t.Helper()
	id := homeCopyID(ident)
	dir := filepath.Join(m.homeCopiesRoot(homeKey), id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeCopyMeta(dir, copyMeta{Tile: tile, Ident: ident, Created: time.Now().UnixMilli()}); err != nil {
		t.Fatal(err)
	}
	if plain {
		if err := os.MkdirAll(filepath.Join(dir, "home"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "home", "f"), []byte("plain\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return id, dir
}

// The list of an encrypted person's homes on tiles: the one in the volume
// is the tile's home (Encrypted, its size from the record — marked with
// when while the vault is sealed); a plaintext one under data/home-copies
// is KEPT (its own row, "<id>.kept", never counted as in use); one in the
// volume whose record here is gone is listed all the same, its tile not
// known. A person whose home is plaintext: D255's rows, as they were.
func TestHomeRowsOfAnEncryptedHome(t *testing.T) {
	m, tiles, _ := homeRig(t)
	tiles.set("apps/bob", func(x *homeTile) { x.owner = "user:bob" })
	tiles.set("apps/other", func(x *homeTile) { x.owner = "user:bob" })
	m.copies.usage = func(string) (int64, error) { return 4096, nil }
	f := &fakeHomes{look: map[string]homestore.Home{"alice": {Encrypted: true}, "carol": {Why: homestore.WhyExisting}}}
	m.Homes = f
	bob, bobDir := tileLayer(t, m, "alice", "apps/bob", tiles.identity("apps/bob"), true) // in the volume, and a plaintext one kept
	other, _ := tileLayer(t, m, "alice", "apps/other", tiles.identity("apps/other"), false)
	orphan := homeCopyID("i-gone")
	now := time.Now().UnixMilli()
	f.mu.Lock()
	f.noteTileLocked("alice", bob, homestore.TileHome{Bytes: 1 << 20, Measured: now, Seeded: true, Since: now})
	f.noteTileLocked("alice", other, homestore.TileHome{Bytes: 2 << 20, Measured: now - time.Hour.Milliseconds(), Since: now})
	f.noteTileLocked("alice", orphan, homestore.TileHome{Bytes: 3 << 20, Measured: now, Since: now - 1})
	f.mu.Unlock()
	m.copies.mu.Lock()
	m.copies.refs = map[string]int{bobDir: 2}
	m.copies.mu.Unlock()
	rows := map[string]HomeCopyInfo{}
	for _, r := range m.HomeCopies("alice") {
		rows[r.ID] = r
	}
	if len(rows) != 4 {
		t.Fatalf("rows: %+v", rows)
	}
	if r := rows[bob]; !r.Encrypted || r.Kept || r.Bytes != 1<<20 || r.BytesAt != 0 || r.Sessions != 2 || r.Tile != "apps/bob" {
		t.Fatalf("bob's tile, in the volume: %+v", r)
	}
	if r := rows[bob+keptID]; !r.Kept || r.Encrypted || r.Bytes != 4096 || r.Sessions != 0 || r.Chosen {
		t.Fatalf("bob's tile, the plaintext one kept: %+v", r)
	}
	if r := rows[other]; !r.Encrypted || r.BytesAt != now-time.Hour.Milliseconds() {
		t.Fatalf("the other tile, measured an hour ago: %+v", r)
	}
	if r := rows[orphan]; !r.Encrypted || !r.Gone || r.Tile != "" {
		t.Fatalf("the one whose record is gone: %+v", r)
	}
	if f.measures != 1 {
		t.Fatalf("measures asked for: %d", f.measures)
	}
	// sealed: every size is the record's, with when
	f.mu.Lock()
	f.measureErr = sealedErr()
	f.mu.Unlock()
	for _, r := range m.HomeCopies("alice") {
		if r.Encrypted && r.BytesAt == 0 {
			t.Fatalf("a size while sealed, unmarked: %+v", r)
		}
	}
	// the tile's own answer (HomeCopyOn): in the volume, a plaintext one kept beside it
	if info := m.HomeCopyOn("alice", mustSource(t, tiles, "alice", "apps/bob")); info == nil || !info.Encrypted || !info.Kept {
		t.Fatalf("HomeCopyOn: %+v", info)
	}
	// carol's home is plaintext: her layer's home/ is her tile's home, as D255 has it
	cid, _ := tileLayer(t, m, "carol", "apps/bob", tiles.identity("apps/bob"), true)
	if rows := m.HomeCopies("carol"); len(rows) != 1 || rows[0].ID != cid || rows[0].Kept || rows[0].Encrypted {
		t.Fatalf("a plaintext home's rows: %+v", rows)
	}
}

// Forget, by id, for an encrypted person: the tile's home in the volume
// (ForgetTile, a confined run; refused while sealed with nothing removed);
// "<id>.kept", the plaintext one kept, by a confined run of its own; an id
// that names nothing of theirs, ErrNoHomeCopy. The layer's record goes
// once nothing is left in it.
func TestForgetOfAnEncryptedHomesTileHomes(t *testing.T) {
	m, tiles, _ := homeRig(t)
	tiles.set("apps/bob", func(x *homeTile) { x.owner = "user:bob" })
	var removed []string
	m.rmTree = func(dir string) error { removed = append(removed, dir); return os.RemoveAll(dir) }
	f := &fakeHomes{look: map[string]homestore.Home{"alice": {Encrypted: true}}}
	m.Homes = f
	bob, bobDir := tileLayer(t, m, "alice", "apps/bob", tiles.identity("apps/bob"), true)
	f.mu.Lock()
	f.noteTileLocked("alice", bob, homestore.TileHome{Bytes: 1, Since: 1})
	f.forgetErr = sealedErr()
	f.mu.Unlock()
	if _, _, err := m.ForgetHomeCopy("alice", bob, "why"); err == nil || !strings.Contains(err.Error(), "the vault is sealed") || !strings.Contains(err.Error(), "nothing was removed") {
		t.Fatalf("forget, sealed: %v", err)
	}
	if len(removed) != 0 || !hasHome(bobDir) {
		t.Fatalf("something was removed while sealed: %v", removed)
	}
	f.mu.Lock()
	f.forgetErr = nil
	f.mu.Unlock()
	if tile, _, err := m.ForgetHomeCopy("alice", bob, "why"); err != nil || tile != "apps/bob" {
		t.Fatalf("forget the volume's: %q %v", tile, err)
	}
	if len(f.forgot) != 2 || f.forgot[1] != "alice/"+bob {
		t.Fatalf("ForgetTile asked: %v", f.forgot)
	}
	if !hasHome(bobDir) || len(removed) != 0 {
		t.Fatal("forgetting the volume's tile home touched the plaintext one kept")
	}
	if _, _, err := m.ForgetHomeCopy("alice", bob, "why"); !errors.Is(err, ErrNoHomeCopy) {
		t.Fatalf("the volume's, forgotten again: %v", err)
	}
	if _, _, err := m.ForgetHomeCopy("alice", bob+keptID, "why"); err != nil {
		t.Fatalf("forget the kept one: %v", err)
	}
	if hasHome(bobDir) || len(removed) != 1 || removed[0] != filepath.Join(bobDir, "home") {
		t.Fatalf("the kept one: removed %v", removed)
	}
	for _, id := range []string{bob + keptID, bob + ".kept.before", "../x" + keptID, homeCopyID("none")} {
		if _, _, err := m.ForgetHomeCopy("alice", id, "why"); !errors.Is(err, ErrNoHomeCopy) {
			t.Fatalf("forget %q: %v", id, err)
		}
	}
	// a plaintext person has no ".kept"
	f.look["carol"] = homestore.Home{Why: homestore.WhyExisting}
	cid, _ := tileLayer(t, m, "carol", "apps/bob", tiles.identity("apps/bob"), true)
	if _, _, err := m.ForgetHomeCopy("carol", cid+keptID, "why"); !errors.Is(err, ErrNoHomeCopy) {
		t.Fatalf("a plaintext person's .kept: %v", err)
	}
}

// A session on a tile's FRESH home of a person whose home is plaintext
// holds the plaintext home's use like one on the real home does: a
// migration's flip — which moves the tile homes with the home — waits for
// it (homestore/plain.go). One whose home is encrypted holds none.
func TestPlainUseOfAFreshHome(t *testing.T) {
	m, tiles, _ := homeRig(t)
	tiles.set("apps/bob", func(x *homeTile) { x.owner = "user:bob" })
	f := &fakeHomes{look: map[string]homestore.Home{"alice": {Why: homestore.WhyExisting}, "carol": {Encrypted: true}}}
	m.Homes = f
	for id, want := range map[string]int{"alice": 1, "carol": 0} {
		p := person(id)
		o := openOpts{cwd: "apps/bob", tile: "apps/bob", homeKey: id, userID: id, home: m.homePlanFor(p, "apps/bob", false)}
		if o.home.mode != HomeFresh {
			t.Fatalf("%s on bob's tile: %+v", id, o.home)
		}
		_, _, _, _, revoke, err := m.prepare(&o)
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		if got := f.uses(id); got != want {
			t.Fatalf("%s's plain uses with a fresh-home session open: %d, want %d", id, got, want)
		}
		revoke()
		if got := f.uses(id); got != 0 {
			t.Fatalf("%s's plain uses after the session: %d", id, got)
		}
	}
}

// A forget of a PLAINTEXT tile home holds its person's plain use while it
// removes (a migration never switches over under it), and one that meets
// the home moved into its volume just now removes nothing and says so.
func TestForgetHoldsThePlainUse(t *testing.T) {
	m, tiles, _ := homeRig(t)
	tiles.set("apps/bob", func(x *homeTile) { x.owner = "user:bob" })
	f := &fakeHomes{look: map[string]homestore.Home{"alice": {Why: homestore.WhyExisting}}}
	m.Homes = f
	id, dir := tileLayer(t, m, "alice", "apps/bob", tiles.identity("apps/bob"), true)
	uses := -1
	m.rmTree = func(d string) error { uses = f.uses("alice"); return os.RemoveAll(d) }
	f.plainErr = map[string]error{"alice": homestore.ErrNowEncrypted}
	if _, _, err := m.ForgetHomeCopy("alice", id, "why"); !errors.Is(err, ErrMovedJustNow) {
		t.Fatalf("a forget that met the move: %v", err)
	}
	if !hasHome(dir) || uses != -1 {
		t.Fatal("something was removed after the home was moved")
	}
	f.plainErr = nil
	if _, _, err := m.ForgetHomeCopy("alice", id, "why"); err != nil {
		t.Fatal(err)
	}
	if uses != 1 || f.uses("alice") != 0 {
		t.Fatalf("the plain uses during the removal %d, after %d", uses, f.uses("alice"))
	}
}

// A session on a tile whose plaintext home its person's move LEFT OUT
// says so — once, with why — and nothing for a tile whose home moved.
func TestLeftNote(t *testing.T) {
	m, tiles, _ := homeRig(t)
	tiles.set("apps/bob", func(x *homeTile) { x.owner = "user:bob" })
	f := &fakeHomes{look: map[string]homestore.Home{"alice": {Encrypted: true}}}
	m.Homes = f
	id, dir := tileLayer(t, m, "alice", "apps/bob", tiles.identity("apps/bob"), true)
	o := openOpts{userID: "alice", homeKey: "alice", home: m.homePlanFor(person("alice"), "apps/bob", false), launch: &sbxLaunch{homeDir: dir}}
	o.home.enc = homeEnc{decided: true, encrypted: true}
	if got := m.leftNote(o); got != "" {
		t.Fatalf("a tile home that was not left out: %q", got)
	}
	f.left = map[string]map[string]string{"alice": {id: "it holds what the encrypted volume cannot be given: an overlay attribute"}}
	got := m.leftNote(o)
	if !strings.Contains(got, "could not be moved into it (it holds what") || !strings.Contains(got, "kept, unencrypted") {
		t.Fatalf("the note: %q", got)
	}
	if again := m.leftNote(o); again != "" {
		t.Fatalf("said twice: %q", again)
	}
}
