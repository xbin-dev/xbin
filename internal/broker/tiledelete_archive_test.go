package broker

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"

	"github.com/xbin-dev/xbin/internal/agefile"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/tiledelete"
	"github.com/xbin-dev/xbin/internal/util"
)

// session is p signed in under login generation gen.
func session(p auth.Principal, gen string) auth.Principal {
	p.Gen = gen
	return p
}

func (f *delFx) archiveLink(p auth.Principal, id, body string) (int, map[string]any) {
	w := call(f.t, f.b.apiTileArchiveTicket, p, "POST", "/tiles/deleted/"+id+"/archive", body, map[string]string{"id": id})
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func (f *delFx) fetch(p auth.Principal, url string) *httptest.ResponseRecorder {
	rest, _, _ := strings.Cut(strings.TrimPrefix(url, "/api/xbin/tiles/deleted/"), "?") // (?frame=: the console's)
	id, ticket, _ := strings.Cut(rest, "/archive/")
	return call(f.t, f.b.apiTileArchive, p, "GET", url, "", map[string]string{"id": id, "ticket": ticket})
}

// untar reads a tar's members in order: names, and each regular file's
// content.
func untar(t *testing.T, r io.Reader) ([]string, map[string]string) {
	t.Helper()
	tr := tar.NewReader(r)
	var names []string
	files := map[string]string{}
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return names, files
		}
		if err != nil {
			t.Fatalf("the tar: %v", err)
		}
		names = append(names, h.Name)
		if h.Typeflag == tar.TypeReg {
			b, _ := io.ReadAll(tr)
			files[h.Name] = string(b)
		}
	}
}

// heldOnly takes the fixture's fake volume keys and namespace kv file out
// of the holding area: no gocryptfs here to decrypt them (the isolated rig
// reads real ones).
func (f *delFx) heldOnly(id string) {
	rec, _ := f.b.tdel().area.Load(id)
	sk, es := util.ScopeKey(delTile), escS(delTile)
	for _, rel := range []string{"data/resources-enc/" + sk + "/files/gocryptfs.conf", "data/resources-enc/.deployments/" + es + "/dev/fs/files/gocryptfs.conf",
		"data/resources-enc/.deployments/" + es + "/dev/kv.db"} { // (and its fake kv file: no bbolt)
		_ = os.Remove(filepath.Join(f.root, filepath.FromSlash(tiledelete.TreeRel(rec.Holds[0], rel))))
	}
}

// covers D352 — the recovery archive: a workspace admin's one-time link;
// a raw tar, README first, the tile's own stores byte for byte (its source,
// its terminal layers, its kv values decrypted, its legacy data, its
// deployment record and checkpoints, its PRs, the delete's record) and
// nothing of people's partitions, vault or backup keys; with a password
// an age file holding the very same tar; the link spent by its first use,
// only for the session that asked, dead after 60 seconds; not a manager's
// alone, a GPG key 501; refused once the wipe began.
func TestArchiveRoundTrip(t *testing.T) {
	f := newWipeFx(t)
	alice := session(principalFor(t, f.st, "alice"), "s.alice")
	code, out := f.delete(alice, `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`)
	if code != 200 {
		t.Fatal(code)
	}
	id := out["id"].(string)
	f.heldOnly(id)
	adm := session(f.admin(), "s.admin")
	code, link := f.archiveLink(adm, id, `{}`)
	if code != 200 || !strings.HasSuffix(fmt.Sprint(link["file"]), ".tar") || !strings.Contains(fmt.Sprint(link["open"]), "tar -xf") {
		t.Fatalf("link: %d %v", code, link)
	}
	w := f.fetch(adm, link["url"].(string))
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment;") || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("download: %d %v", w.Code, w.Header())
	}
	plain := w.Body.Bytes()
	names, files := untar(t, bytes.NewReader(plain))
	if len(names) == 0 || names[0] != "README.txt" {
		t.Fatalf("first entry: %v", names)
	}
	ck, tk := util.CompKey(delTile), util.TileKey(delTile)
	dk := util.DirKey(delTile, "sub")
	for name, want := range map[string]string{
		"source/index.html":                f.planted[delTile+"/index.html"],
		"source/.git/HEAD":                 f.planted[delTile+"/.git/HEAD"],
		"term/" + ck + "/upper/etc/motd":   f.planted[".xbin/term/"+ck+"/upper/etc/motd"],
		"term/" + dk + "/upper/etc/motd":   f.planted[".xbin/term/"+dk+"/upper/etc/motd"],
		"data/kv/db/k":                     "sealed value of res:" + delTile + "/db",
		"data/plain/legacy.txt":            "plain",
		"deployments/record.json":          f.planted["data/deployments/"+tk+".json"],
		"deployments/checkpoints.git/HEAD": f.planted["data/checkpoints/"+tk+".git/HEAD"],
		"prs/1/meta.json":                  f.planted["data/prs/"+ck+"/1/meta.json"],
	} {
		if files[name] != want {
			t.Errorf("%s: %q, want %q", name, files[name], want)
		}
	}
	var drec tiledelete.Record
	if json.Unmarshal([]byte(files["deleted.json"]), &drec) != nil || drec.ID != id {
		t.Error("no delete record in it")
	}
	readme := files["README.txt"]
	for _, says := range []string{delTile, "people's own data in their partitions", "vault", "backup keys", "source/", "data/kv/"} {
		if !strings.Contains(readme, says) {
			t.Errorf("the README doesn't say %q:\n%s", says, readme)
		}
	}
	for _, n := range names {
		for _, never := range []string{"u-1", "partition", "vault", backupKeysDir, "agent-history", "gocryptfs.conf"} {
			if strings.Contains(n, never) {
				t.Errorf("the admin's archive holds %s", n)
			}
		}
	}
	// the link is spent
	if w := f.fetch(adm, link["url"].(string)); w.Code != 404 {
		t.Errorf("a second use: %d", w.Code)
	}
	// another session can't use it — and spends it trying
	_, link = f.archiveLink(adm, id, `{}`)
	if w := f.fetch(session(f.admin(), "s.other"), link["url"].(string)); w.Code != 404 {
		t.Errorf("another session: %d", w.Code)
	}
	if w := f.fetch(adm, link["url"].(string)); w.Code != 404 {
		t.Errorf("after another session tried it: %d", w.Code)
	}
	// it dies after 60 seconds
	_, link = f.archiveLink(adm, id, `{}`)
	archiveTickets.Lock()
	for _, tk := range archiveTickets.m {
		tk.exp = time.Now().Add(-time.Second)
	}
	archiveTickets.Unlock()
	if w := f.fetch(adm, link["url"].(string)); w.Code != 404 {
		t.Errorf("an expired link: %d", w.Code)
	}
	// with a password: an age file of the same tar
	code, link = f.archiveLink(adm, id, `{"password":"Generated-0123456789"}`)
	if code != 200 || link["encrypted"] != "age" || !strings.HasSuffix(fmt.Sprint(link["file"]), ".tar.age") || !strings.Contains(fmt.Sprint(link["open"]), "age -d") {
		t.Fatalf("encrypted link: %d %v", code, link)
	}
	if strings.Contains(fmt.Sprint(link), "Generated-0123456789") {
		t.Fatal("the password is in the link's answer")
	}
	w = f.fetch(adm, link["url"].(string))
	if w.Code != 200 || bytes.HasPrefix(w.Body.Bytes(), []byte("README")) {
		t.Fatalf("encrypted download: %d", w.Code)
	}
	r, err := agefile.NewReader(bytes.NewReader(w.Body.Bytes()), []byte("Generated-0123456789"))
	if err != nil {
		t.Fatal(err)
	}
	enames, efiles := untar(t, r)
	if fmt.Sprint(enames) != fmt.Sprint(names) {
		t.Errorf("the encrypted archive's members differ: %v", enames)
	}
	for n, c := range files {
		if n != "README.txt" && efiles[n] != c {
			t.Errorf("%s differs in the encrypted archive", n)
		}
	}
	if _, err := agefile.NewReader(bytes.NewReader(w.Body.Bytes()), []byte("another")); err == nil {
		t.Error("opened with another password")
	}
	// who may: a manager alone may not; someone else doesn't see it; a GPG key isn't built
	if code, _ := f.archiveLink(alice, id, `{}`); code != 403 {
		t.Errorf("a manager's: %d", code)
	}
	if code, _ := f.archiveLink(session(principalFor(t, f.st, "bob"), "s.bob"), id, `{}`); code != 404 {
		t.Errorf("bob's: %d", code)
	}
	if code, _ := f.archiveLink(adm, id, `{"recipient":"-----BEGIN PGP PUBLIC KEY BLOCK-----"}`); code != 501 {
		t.Errorf("a GPG key: %d", code)
	}
	if code, _ := f.archiveLink(auth.Principal{Component: "apps/y", Via: "frame", UserID: "admin", Gen: "s.x"}, id, `{}`); code != 403 {
		t.Errorf("a tile's frame: %d", code)
	}
	// a link asked for before the wipe began is refused after
	_, link = f.archiveLink(adm, id, `{}`)
	if _, err := f.b.beginWipe(id, nil, true); err != nil {
		t.Fatal(err)
	}
	if w := f.fetch(adm, link["url"].(string)); w.Code != 409 {
		t.Errorf("a download once the wipe began: %d", w.Code)
	}
	if code, _ := f.archiveLink(adm, id, `{}`); code != 409 {
		t.Errorf("a link once the wipe began: %d", code)
	}
}

// What tar says when it couldn't do everything: that something can't be read
// doesn't end an archive, anything else does.
func TestReadErrors(t *testing.T) {
	const end = "tar: Exiting with failure status due to previous errors"
	for said, want := range map[string]bool{
		"tar: ./a: Read error at byte 0, while reading 10240 bytes: Input/output error\n" + end:                 true,
		"tar: ./a: File shrank by 20480 bytes; padding with zeros":                                              true,
		"tar: ./d: Cannot open: Input/output error\n" + end:                                                     true,
		"tar: ./s: socket ignored\ntar: ./a: File shrank by 1 byte; padding with zeros":                         true,
		"tar: ./d: Cannot open: Permission denied\n" + end:                                                      false,
		"tar: ./a: File shrank by 1 byte; padding with zeros\ntar: ./d: Cannot open: Permission denied\n" + end: false,
		"tar: -: Cannot write: Broken pipe\ntar: Error is not recoverable: exiting now":                         false,
		"tar: ./s: socket ignored": false,
		"":                         false,
		"Killed":                   false,
	} {
		if got := readErrors(fmt.Errorf("data/files/db/: %w", &confine.ExitError{Code: 2, Stderr: said})); got != want {
			t.Errorf("%q: %v", said, got)
		}
	}
	if readErrors(errors.New("tar: ./d: Cannot open: Input/output error")) || readErrors(nil) {
		t.Error("an error that isn't tar's end")
	}
}

// A kv value that doesn't decrypt is left out of a deleted tile's archive, and
// the last entry names it.
func TestTheArchiveLeavesOutWhatDoesNotDecrypt(t *testing.T) {
	f := newWipeFx(t)
	must(t, f.b.barrier.Init("pass"))
	db, err := f.b.scopeKV(delTile, "main", true)
	must(t, err)
	must(t, db.Update(func(tx *bolt.Tx) error {
		return tx.Bucket([]byte("res:"+delTile+"/db")).Put([]byte("a/b"), append([]byte{kvTagEnc}, "not a ciphertext"...))
	}))
	code, out := f.delete(f.admin(), `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`)
	if code != 200 {
		t.Fatal(code, out)
	}
	id := out["id"].(string)
	f.heldOnly(id)
	adm := session(f.admin(), "s.admin")
	_, link := f.archiveLink(adm, id, `{}`)
	w := f.fetch(adm, link["url"].(string))
	if w.Code != http.StatusOK {
		t.Fatalf("the download: %d %s", w.Code, w.Body)
	}
	names, files := untar(t, w.Body)
	if last := names[len(names)-1]; last != unreadableEntry || !strings.Contains(files[last], "  data/kv/db/a%2Fb\n") {
		t.Errorf("the last entry, %s: %s", last, files[last])
	}
	if _, there := files["data/kv/db/a%2Fb"]; there || files["data/kv/db/k"] != "sealed value of res:"+delTile+"/db" {
		t.Errorf("the archive has %v", names)
	}
}

// partitionOf plants user's partition of delTile (a record, a terminal
// layer, agent history), answering its key.
func (f *delFx) partitionOf(user string) string {
	t := f.t
	uid, err := f.st.EnsureUID(user, "")
	must(t, err)
	pk, tk := util.PartitionKey(user, uid), util.TileKey(delTile)
	nsWrite(t, f.root, map[string]string{
		"data/partitions/" + tk + "/main/" + pk + "/partition.json":   fmt.Sprintf(`{"schema":1,"tile":%q,"dep":"main","user":%q,"uid":%q,"created":"2026-12-01T00:00:00Z","state":"active"}`, delTile, user, uid),
		".xbin/term-part/" + tk + "/" + pk + "/upper/mine":            user + "'s layer",
		"data/agent-history/.partitions/" + pk + "/" + tk + "/s.json": user + "'s talk",
	})
	return pk
}

// covers D352 — a person's own partition data of a deleted partitioned
// tile: listed for them (theirs only), downloaded by them alone, holding
// their records, terminal layer and conversations and nothing of another
// person's; the admin's archive holds no one's.
func TestArchiveMine(t *testing.T) {
	f := newWipeFx(t)
	f.partitionOf("alice")
	f.partitionOf("bob")
	heard := listen(f.b)
	code, out := f.delete(f.admin(), `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`)
	if code != 200 {
		t.Fatal(code)
	}
	id := out["id"].(string)
	// each person whose data it holds is told once, with the link to theirs
	for _, u := range []string{"bob"} {
		var got []TileNotice
		for _, n := range heard.sent {
			if n.User == u {
				got = append(got, n)
			}
		}
		if len(got) != 1 || got[0].Kind != "tile.deleted-mine" || got[0].Link != "xbin/partitions" || got[0].Tile != delTile || got[0].Group != "xbin/deleted/"+id {
			t.Errorf("%s was told %+v", u, got)
		}
	}
	f.heldOnly(id)
	rec, _ := f.b.tdel().area.Load(id)
	if fmt.Sprint(rec.Partitions) != "[alice bob]" {
		t.Fatalf("partitions held: %v", rec.Partitions)
	}
	bob := session(principalFor(t, f.st, "bob"), "s.bob")
	w := call(t, f.b.apiTilesDeleted, bob, "GET", "/tiles/deleted", "", nil)
	var l struct {
		Deleted []map[string]any
	}
	_ = json.Unmarshal(w.Body.Bytes(), &l)
	if len(l.Deleted) != 1 || l.Deleted[0]["mine"] != true || l.Deleted[0]["unbound"] != nil {
		t.Fatalf("bob's listing: %s", w.Body)
	}
	w = call(t, f.b.apiTileDeleted, bob, "GET", "/tiles/deleted/"+id, "", map[string]string{"id": id})
	for _, never := range []string{"unbound", "managers", "journal", "partitions", "alice", `"by"`, "kept"} {
		if strings.Contains(w.Body.String(), never) {
			t.Errorf("bob's view of the record names %s: %s", never, w.Body)
		}
	}
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"mine":true`) || !strings.Contains(w.Body.String(), `"committed"`) {
		t.Errorf("bob's record: %d %s", w.Code, w.Body)
	}
	for _, c := range []struct {
		user, other string
	}{{"alice", "bob"}, {"bob", "alice"}} {
		p := session(principalFor(t, f.st, c.user), "s."+c.user)
		code, link := f.archiveLink(p, id, `{"part":"mine"}`)
		if code != 200 {
			t.Fatalf("%s's link: %d %v", c.user, code, link)
		}
		w := f.fetch(p, link["url"].(string))
		if w.Code != 200 {
			t.Fatalf("%s's download: %d %s", c.user, w.Code, w.Body)
		}
		names, files := untar(t, bytes.NewReader(w.Body.Bytes()))
		if files["term/upper/mine"] != c.user+"'s layer" || files["agent-history/s.json"] != c.user+"'s talk" ||
			!strings.Contains(files["partition/main/records/partition.json"], `"user":"`+c.user+`"`) {
			t.Errorf("%s's archive: %v", c.user, names)
		}
		for n, content := range files {
			if strings.Contains(content, c.other) || strings.HasPrefix(n, "source/") || n == "deleted.json" {
				t.Errorf("%s's archive holds %s", c.user, n)
			}
		}
	}
	carol := session(principalFor(t, f.st, "carol"), "s.carol")
	if code, _ := f.archiveLink(carol, id, `{"part":"mine"}`); code != 404 {
		t.Errorf("carol, with nothing in it: %d", code)
	}
	adm := session(f.admin(), "s.admin")
	if code, _ := f.archiveLink(adm, id, `{"part":"mine"}`); code != 403 {
		t.Errorf("the admin's own part, with none: %d", code)
	}
	_, link := f.archiveLink(adm, id, `{}`)
	w = f.fetch(adm, link["url"].(string))
	_, files := untar(t, bytes.NewReader(w.Body.Bytes()))
	for n, content := range files {
		if strings.Contains(content, "alice's") || strings.Contains(content, "bob's") {
			t.Errorf("the admin's archive holds a person's %s", n)
		}
	}
}

// covers D352 — the admin console's frame (a tile holding xbin admin,
// driven by a workspace admin) postpones, downloads the archive — its
// one-time link used through the same frame, ?frame= — and wipes now, as
// its admin; driven by a manager who isn't an admin it may not (403), by
// someone else it doesn't see the record (404); another tile's frame is
// refused (403); a link the console asked for is no one else's.
func TestAdminConsoleFrameDrives(t *testing.T) {
	f := newWipeFx(t)
	const consoleTile = "apps/z"
	must(t, f.b.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) {
		ws.Grants = append(ws.Grants, registry.Grant{From: consoleTile, Target: "xbin", Role: "admin"})
	}))
	console := func(uid, gen string) auth.Principal {
		return auth.Principal{Component: consoleTile, UserID: uid, Via: "frame", Gen: gen}
	}
	code, out := f.delete(f.admin(), `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`)
	if code != 200 {
		t.Fatal(code)
	}
	id := out["id"].(string)
	f.heldOnly(id)
	post := func(h func(http.ResponseWriter, *http.Request), p auth.Principal, what, body string) int {
		return call(t, h, p, "POST", "/tiles/deleted/"+id+"/"+what, body, map[string]string{"id": id}).Code
	}
	for _, c := range []struct {
		name string
		p    auth.Principal
		want int
	}{
		{"the console, driven by alice (a recorded manager, no admin)", console("alice", "s.alice"), 403},
		{"the console, driven by bob", console("bob", "s.bob"), 404},
		{"another tile's frame, driven by the admin", auth.Principal{Component: "apps/y", UserID: "admin", Via: "frame", Gen: "s.adm"}, 403},
		{"a terminal's frame of the console", console("admin", "u.e.0"), 403},
	} {
		if got := post(f.b.apiTilePostpone, c.p, "postpone", `{"days":2}`); got != c.want {
			t.Errorf("postpone by %s: %d", c.name, got)
		}
		if got := post(f.b.apiTileArchiveTicket, c.p, "archive", `{}`); got != c.want {
			t.Errorf("archive by %s: %d", c.name, got)
		}
		if got := post(f.b.apiTileWipe, c.p, "wipe", `{"confirm":"`+delTile+`"}`); got != c.want {
			t.Errorf("wipe by %s: %d", c.name, got)
		}
	}
	adm := console("admin", "s.adm")
	if got := post(f.b.apiTilePostpone, adm, "postpone", `{"days":2}`); got != 200 {
		t.Fatalf("postpone through the console: %d", got)
	}
	w := call(t, f.b.apiTilesDeleted, adm, "GET", "/tiles/deleted", "", nil)
	if !strings.Contains(w.Body.String(), `"available":true`) || !strings.Contains(w.Body.String(), `"recipient":false`) {
		t.Errorf("the console's listing: %s", w.Body)
	}
	code, link := f.archiveLink(adm, id, `{}`)
	if code != 200 {
		t.Fatalf("a link through the console: %d %v", code, link)
	}
	if w := f.fetch(adm, link["url"].(string)+"?frame=x"); w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte("README.txt")) {
		t.Fatalf("the download through the console's frame: %d", w.Code)
	}
	// the same login's own session takes a link the console asked for; another person's never
	_, link = f.archiveLink(adm, id, `{}`)
	if w := f.fetch(session(f.admin(), "s.adm"), link["url"].(string)); w.Code != 200 {
		t.Errorf("the admin's session, the console's login: %d", w.Code)
	}
	_, link = f.archiveLink(adm, id, `{}`)
	if w := f.fetch(session(principalFor(t, f.st, "bob"), "s.bob"), link["url"].(string)); w.Code != 404 {
		t.Errorf("bob's session with the console's link: %d", w.Code)
	}
	if w := f.fetch(console("bob", "s.bob"), link["url"].(string)); w.Code == 200 {
		t.Errorf("bob's console with the admin's link: %d", w.Code)
	}
	if got := post(f.b.apiTileWipe, adm, "wipe", `{"confirm":"`+delTile+`"}`); got != 202 {
		t.Fatalf("wipe through the console: %d", got)
	}
}

// covers D352 — the deleted page's index: a deleted tile's path (and what
// is under it) while its record stands and no tile is there; a new tile at
// the path, a restore, a wipe end it — read again after each change, not
// per request.
func TestDeletedTileAt(t *testing.T) {
	f := newWipeFx(t)
	if _, _, ok := f.b.DeletedTileAt(delTile + "/index.html"); ok {
		t.Fatal("a standing tile is deleted")
	}
	code, out := f.delete(f.admin(), `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`)
	if code != 200 {
		t.Fatal(code)
	}
	id := out["id"].(string)
	tile, at, ok := f.b.DeletedTileAt(delTile + "/sub/page.html")
	if !ok || tile != delTile || at.IsZero() {
		t.Fatalf("after the delete: %q %v %v", tile, at, ok)
	}
	if _, _, ok := f.b.DeletedTileAt(delTwin + "/index.html"); ok {
		t.Error("the neighbour, whose path shares its beginning, is deleted")
	}
	if code, _ := f.restore(f.admin(), id); code != 200 {
		t.Fatal("restore")
	}
	if _, _, ok := f.b.DeletedTileAt(delTile); ok {
		t.Error("a restored tile is deleted")
	}
	id = f.deleteNow()
	f.b.runWipe(context.Background(), id)
	if _, _, ok := f.b.DeletedTileAt(delTile); ok {
		t.Error("a wiped tile's page stays")
	}
}

// A volume of a deleted tile that nothing opens doesn't keep an admin from the
// rest of its archive, which may be the last that is made: it is named there.
// Where no volume can be mounted now, the download says so before it starts.
func TestTheArchiveGoesWithoutAVolumeThatNothingOpens(t *testing.T) {
	quickActs(t)
	noRemount(t)
	f := newWipeFx(t)
	k := fakeVolumes(t, f.b, func(string) ([]byte, error) { return make([]byte, 32), nil })
	key, err := f.b.resKeys(resTarget{Scope: delTile, Name: "files"}, util.MainDeployment)
	must(t, err)
	h := has(t, f.b, "the test", key, delTile, "filesystem")
	nsWrite(t, h.Dir, map[string]string{"report.pdf": "a report"})
	h.Release()
	code, out := f.delete(f.admin(), `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`)
	if code != 200 {
		t.Fatal(code, out)
	}
	id := out["id"].(string)
	adm := session(f.admin(), "s.admin")
	download := func(fails string) *httptest.ResponseRecorder {
		k.Fail = func(v resenc.View) error {
			if strings.Contains(v.Cipher, fails) {
				return errors.New("Password incorrect")
			}
			return nil
		}
		_, link := f.archiveLink(adm, id, `{}`)
		return f.fetch(adm, link["url"].(string))
	}
	w := download("/dev/fs/files")
	if w.Code != http.StatusOK {
		t.Fatalf("a download without dev's: %d %s", w.Code, w.Body)
	}
	_, files := untar(t, w.Body)
	if files["data/files/files/report.pdf"] != "a report" || !strings.Contains(files["UNREADABLE.txt"], "  deployments/dev/kv/\n") || // (the fixture's is no bbolt)
		!strings.Contains(files["README.txt"], "  - deployments/dev/files/files/: it can't be opened: ") || !strings.Contains(files["UNREADABLE.txt"], "  deployments/dev/files/files/\n") {
		t.Errorf("the archive holds %v\n%s\n%s", slices.Sorted(maps.Keys(files)), files["README.txt"], files["UNREADABLE.txt"])
	}
	if w := download(""); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "can't be mounted to be archived: ") {
		t.Errorf("where nothing can be mounted: %d %s", w.Code, w.Body)
	}
}
