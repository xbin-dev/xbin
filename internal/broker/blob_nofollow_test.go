package broker

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/resenc"
)

// The blob plane and what is in a volume (the sweep of 2026-11-27, C2). A
// blob volume is the same (scope key, name) volume whatever the resource is
// declared as, so a backend that had it bound as a filesystem resource —
// and every pre-fix volume re-typed since — can leave links, FIFOs and
// directories in it. xbind serves the blob API on the host, with its own
// rights: every operation stays inside the volume and follows no link.

// blobFx is apps/calendar's main volumes stood up by the fake gocryptfs
// (nsFakeVolumes), a secret where a link out of a volume would reach
// (.xbin/token, data/outside/victim), and calls of the blob handlers as
// apps/calendar's instance.
type blobFx struct {
	b       *Broker
	root    string
	token   string // <ws>/.xbin/token
	outside string // <ws>/data/outside, holding victim
}

func newBlobFx(t *testing.T) *blobFx {
	t.Helper()
	b, _ := newNSBroker(t)
	nsFakeVolumes(t, b)
	fx := &blobFx{b: b, root: b.Reg.Root}
	fx.token = filepath.Join(fx.root, ".xbin", "token")
	fx.outside = filepath.Join(fx.root, "data", "outside")
	nsWrite(t, fx.root, map[string]string{".xbin/token": "OWNER-TOKEN", "data/outside/victim": "VICTIM"})
	if !b.fsReady(fx.keys(t, "pics")) || !b.fsReady(fx.keys(t, "files")) {
		t.Fatal("fixture: apps/calendar's volumes aren't mounted")
	}
	return fx
}

func (fx *blobFx) keys(t *testing.T, name string) resKeys {
	t.Helper()
	k, err := fx.b.resKeys(resTarget{Scope: fxCalendar, Name: name}, "main")
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// mount is the decrypted view of apps/calendar's name.
func (fx *blobFx) mount(t *testing.T, name string) string {
	t.Helper()
	return fx.b.resMount(fx.keys(t, name), false)
}

// call runs a blob handler as apps/calendar's instance, giving up after 5
// s: a FIFO opened for reading or writing would block it forever.
func (fx *blobFx) call(t *testing.T, method, rest, body string) (int, string) {
	t.Helper()
	h := map[string]func(http.ResponseWriter, *http.Request){"GET": fx.b.apiBlobGet, "PUT": fx.b.apiBlobPut, "DELETE": fx.b.apiBlobDelete}[method]
	type res struct {
		code int
		body string
	}
	done := make(chan res, 1)
	go func() {
		w := zeroDataCall(t, h, method, rest, body, calMain)
		done <- res{w.Code, w.Body.String()}
	}()
	select {
	case r := <-done:
		return r.code, r.body
	case <-time.After(5 * time.Second):
		t.Fatalf("%s %s blocked (a FIFO opened?)", method, rest)
		return 0, ""
	}
}

func (fx *blobFx) untouched(t *testing.T) {
	t.Helper()
	if b, err := os.ReadFile(fx.token); err != nil || string(b) != "OWNER-TOKEN" {
		t.Errorf(".xbin/token changed: %q %v", b, err)
	}
	if b, err := os.ReadFile(filepath.Join(fx.outside, "victim")); err != nil || string(b) != "VICTIM" {
		t.Errorf("data/outside/victim changed: %q %v", b, err)
	}
	ents, _ := os.ReadDir(fx.outside)
	if len(ents) != 1 {
		t.Errorf("data/outside holds %v: something was made outside the volume", ents)
	}
	if _, err := os.Lstat(filepath.Join(fx.root, "data", "created")); err == nil {
		t.Error("a dangling link's target was created")
	}
}

// plant puts what a backend can leave in a volume at mount: links to a
// file outside (absolute and relative), to nothing, to a file inside, to a
// directory outside, and a FIFO; real.txt is a file of the volume.
func plant(t *testing.T, fx *blobFx, mount string) {
	t.Helper()
	rel, err := filepath.Rel(mount, fx.token)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mount, "real.txt"), []byte("REAL"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, target := range map[string]string{
		"abs":      fx.token,
		"rel":      rel,
		"dangling": filepath.Join(fx.root, "data", "created"),
		"inside":   "real.txt",
		"dirlink":  fx.outside,
	} {
		if err := os.Symlink(target, filepath.Join(mount, name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := syscall.Mkfifo(filepath.Join(mount, "fifo"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// covers C2 (sweep 2026-11-27) — a blob read, through the real handler,
// never follows a link and never opens anything but a regular file or a
// directory: a link to a file outside the volume (absolute, relative), to
// nothing, to a file inside, a directory link and a FIFO are each "not
// found", nothing outside is read, and a FIFO doesn't block the request. A
// listing names a link as a file, never as a directory to descend into.
func TestBlobReadFollowsNoLink(t *testing.T) {
	fx := newBlobFx(t)
	plant(t, fx, fx.mount(t, "pics"))
	for _, name := range []string{"abs", "rel", "dangling", "inside", "fifo", "dirlink", "dirlink/victim"} {
		code, body := fx.call(t, "GET", "res:apps/calendar/pics/"+name, "")
		if strings.Contains(body, "OWNER-TOKEN") || strings.Contains(body, "VICTIM") || strings.Contains(body, "REAL") {
			t.Errorf("GET %s served what a link names: %d %q", name, code, body)
		}
		if code != http.StatusNotFound {
			t.Errorf("GET %s: %d %q, want 404", name, code, body)
		}
	}
	if code, body := fx.call(t, "GET", "res:apps/calendar/pics/real.txt", ""); code != 200 || body != "REAL" {
		t.Errorf("GET real.txt: %d %q", code, body)
	}
	code, body := fx.call(t, "GET", "res:apps/calendar/pics", "")
	if code != 200 || !strings.Contains(body, `"dirlink"`) || strings.Contains(body, `"dirlink/"`) || !strings.Contains(body, `"real.txt"`) {
		t.Errorf("listing: %d %s — want every name, a link to a directory without a trailing slash", code, body)
	}
	fx.untouched(t)
}

// covers C2 (sweep 2026-11-27) — a blob write replaces what is at its name
// and never writes through it: PUT over a link to a file outside, a
// relative one, a dangling one and a FIFO leaves a regular file of the
// volume there and the outside untouched (no truncation, no file created
// where the dangling link pointed, no block on the FIFO); PUT and DELETE
// beneath a directory link are refused, making and removing nothing
// outside; DELETE of a link removes the link, never what it names.
func TestBlobWriteFollowsNoLink(t *testing.T) {
	fx := newBlobFx(t)
	mount := fx.mount(t, "pics")
	plant(t, fx, mount)
	for _, name := range []string{"abs", "rel", "dangling", "fifo"} {
		if code, body := fx.call(t, "PUT", "res:apps/calendar/pics/"+name, "NEW-"+name); code != 200 {
			t.Errorf("PUT %s: %d %s", name, code, body)
		}
		fi, err := os.Lstat(filepath.Join(mount, name))
		if err != nil || !fi.Mode().IsRegular() {
			t.Errorf("after PUT, %s is %v (%v): want a regular file of the volume", name, fi, err)
		} else if b, _ := os.ReadFile(filepath.Join(mount, name)); string(b) != "NEW-"+name {
			t.Errorf("after PUT, %s holds %q", name, b)
		}
	}
	fx.untouched(t)
	for _, name := range []string{"dirlink/victim", "dirlink/new", "dirlink/sub/new"} {
		if code, _ := fx.call(t, "PUT", "res:apps/calendar/pics/"+name, "PWN"); code == 200 {
			t.Errorf("PUT %s through a directory link: 200", name)
		}
	}
	if code, _ := fx.call(t, "DELETE", "res:apps/calendar/pics/dirlink/victim", ""); code == 200 {
		t.Error("DELETE through a directory link: 200")
	}
	fx.untouched(t)
	if code, body := fx.call(t, "DELETE", "res:apps/calendar/pics/inside", ""); code != 200 {
		t.Errorf("DELETE of a link: %d %s", code, body)
	}
	if _, err := os.Lstat(filepath.Join(mount, "inside")); err == nil {
		t.Error("DELETE left the link")
	}
	if b, err := os.ReadFile(filepath.Join(mount, "real.txt")); err != nil || string(b) != "REAL" {
		t.Errorf("DELETE of a link removed what it names: %q %v", b, err)
	}
	if code, _ := fx.call(t, "DELETE", "res:apps/calendar/pics/dirlink", ""); code != 200 {
		t.Error("DELETE of a directory link: refused")
	}
	fx.untouched(t)
}

// covers C2 (sweep 2026-11-27) — what the blob API does today still works:
// a PUT makes its directories, a PUT over an existing blob replaces it (the
// last write wins, nothing of the old bytes stays), GET reads it back and
// lists it, DELETE removes it, and a name that is a directory is not
// written over.
func TestBlobPutReplaces(t *testing.T) {
	fx := newBlobFx(t)
	mount := fx.mount(t, "pics")
	if code, body := fx.call(t, "PUT", "res:apps/calendar/pics/a/b/c.txt", "first, longer"); code != 200 {
		t.Fatalf("PUT: %d %s", code, body)
	}
	if code, body := fx.call(t, "PUT", "res:apps/calendar/pics/a/b/c.txt", "second"); code != 200 {
		t.Fatalf("PUT over: %d %s", code, body)
	}
	if code, body := fx.call(t, "GET", "res:apps/calendar/pics/a/b/c.txt", ""); code != 200 || body != "second" {
		t.Errorf("GET after the second PUT: %d %q", code, body)
	}
	if code, body := fx.call(t, "GET", "res:apps/calendar/pics/a", ""); code != 200 || !strings.Contains(body, `"b/"`) {
		t.Errorf("listing a: %d %s", code, body)
	}
	if code, body := fx.call(t, "GET", "res:apps/calendar/pics/a/b", ""); code != 200 || body != `{"entries":["c.txt"]}`+"\n" {
		t.Errorf("listing a/b: %d %s — want only c.txt (no temporary file left)", code, body)
	}
	if code, _ := fx.call(t, "PUT", "res:apps/calendar/pics/a/b", "x"); code == 200 {
		t.Error("PUT over a directory: 200")
	}
	if fi, err := os.Lstat(filepath.Join(mount, "a", "b")); err != nil || !fi.IsDir() {
		t.Errorf("a/b after a PUT over it: %v %v", fi, err)
	}
	if code, body := fx.call(t, "DELETE", "res:apps/calendar/pics/a/b/c.txt", ""); code != 200 {
		t.Errorf("DELETE: %d %s", code, body)
	}
	if code, _ := fx.call(t, "GET", "res:apps/calendar/pics/a/b/c.txt", ""); code != 404 {
		t.Errorf("GET after DELETE: %d", code)
	}
	if code, body := fx.call(t, "PUT", "res:apps/calendar/pics/index.html", "<p>page</p>"); code != 200 {
		t.Fatalf("PUT index.html: %d %s", code, body)
	}
	if code, body := fx.call(t, "GET", "res:apps/calendar/pics/index.html", ""); code != 200 || body != "<p>page</p>" {
		t.Errorf("GET index.html: %d %q — the blob, not a redirect to its directory", code, body)
	}
}

// covers C2 (sweep 2026-11-27) — the race: a backend's process swaps a
// directory of the volume for a link to a directory outside, back and
// forth (RENAME_EXCHANGE), while the blob API reads, writes and deletes
// beneath it. No read ever answers the outside file, no write lands there,
// nothing there is removed.
func TestBlobSwapRace(t *testing.T) {
	fx := newBlobFx(t)
	mount := fx.mount(t, "pics")
	if err := os.MkdirAll(filepath.Join(mount, "d"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mount, "d", "victim"), []byte("IN"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(fx.outside, filepath.Join(mount, "d.l")); err != nil {
		t.Fatal(err)
	}
	var stop atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		for !stop.Load() {
			_ = unix.Renameat2(unix.AT_FDCWD, filepath.Join(mount, "d"), unix.AT_FDCWD, filepath.Join(mount, "d.l"), unix.RENAME_EXCHANGE)
		}
	}()
	for i := 0; i < 400; i++ {
		if _, body := fx.call(t, "GET", "res:apps/calendar/pics/d/victim", ""); strings.Contains(body, "VICTIM") {
			t.Errorf("attempt %d: a read answered the file outside the volume", i)
			break
		}
		fx.call(t, "PUT", "res:apps/calendar/pics/d/victim", "PWN")
		fx.call(t, "PUT", "res:apps/calendar/pics/d/new", "PWN")
		fx.call(t, "DELETE", "res:apps/calendar/pics/d/new", "")
	}
	stop.Store(true)
	<-done
	fx.untouched(t)
}

// retype declares apps/calendar's resource name as typ in its scope.json —
// what the tile's writers can do from a terminal — and lets xbind see it
// (a rescan and its provision).
func (fx *blobFx) retype(t *testing.T, name, typ string) {
	t.Helper()
	p := filepath.Join(fx.root, "apps", "calendar", "scope.json")
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var from string
	for _, old := range []string{"filesystem", "sqlite", "blob", "kv"} {
		if s := `"` + name + `":{"type":"` + old + `"}`; strings.Contains(string(raw), s) {
			from = s
		}
	}
	if from == "" {
		t.Fatalf("fixture: %s isn't declared in %s", name, raw)
	}
	if err := os.WriteFile(p, []byte(strings.Replace(string(raw), from, `"`+name+`":{"type":"`+typ+`"}`, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := fx.b.Reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	fx.b.Provision()
	if got := fx.b.resType(fxCalendar, name); got != typ {
		t.Fatalf("fixture: %s is a %q after the rescan, want %q", name, got, typ)
	}
}

// covers C2 (sweep 2026-11-27) — the attack as a tile writer does it: the
// backend leaves links in its filesystem resource's volume, then the
// tile's scope.json re-declares the resource as a blob. The volume was
// mounted as a filesystem resource, so the blob plane refuses it (409,
// saying what to do), for every method; the same for a sqlite one. Nothing
// outside the volume is read or written either way.
func TestBlobRetypedVolumeRefused(t *testing.T) {
	fx := newBlobFx(t)
	plant(t, fx, fx.mount(t, "files"))
	plant(t, fx, fx.mount(t, "db"))
	fx.retype(t, "files", "blob")
	fx.retype(t, "db", "blob")
	for _, name := range []string{"files", "db"} {
		for _, c := range []struct{ method, rest, body string }{
			{"GET", "abs", ""}, {"GET", "rel", ""}, {"GET", "", ""}, {"PUT", "abs", "x"}, {"PUT", "dirlink/new", "x"}, {"DELETE", "real.txt", ""},
		} {
			code, body := fx.call(t, c.method, "res:apps/calendar/"+name+"/"+c.rest, c.body)
			if strings.Contains(body, "OWNER-TOKEN") {
				t.Errorf("%s %s/%s served the owner token: %d %q", c.method, name, c.rest, code, body)
			}
			if code != http.StatusConflict || !strings.Contains(body, "was mounted as a") {
				t.Errorf("%s %s/%s on a re-typed volume: %d %s, want 409 saying it was a backend's volume", c.method, name, c.rest, code, body)
			}
		}
	}
	if b, err := os.ReadFile(filepath.Join(fx.mount(t, "files"), "real.txt")); err != nil || string(b) != "REAL" {
		t.Errorf("a refused DELETE removed real.txt: %v", err)
	}
	fx.untouched(t)
}

// covers C2 (sweep 2026-11-27) — the record of a volume's type, each way:
// a blob re-declared as a filesystem resource is one from then on (its
// backend may write it), so declared a blob again it is refused; sqlite
// and filesystem are both a backend's, and the blob plane is unaffected by
// a change between them. A volume with no record — every volume before
// this fix — takes the type it is declared with now, and is recorded so;
// a record of a volume since removed and made again (another
// gocryptfs.diriv) is not this volume's and is replaced.
func TestBlobVolumeTypeRecord(t *testing.T) {
	fx := newBlobFx(t)
	if code, body := fx.call(t, "PUT", "res:apps/calendar/pics/a.txt", "A"); code != 200 {
		t.Fatalf("PUT: %d %s", code, body)
	}
	fx.retype(t, "pics", "filesystem")
	fx.retype(t, "pics", "blob")
	if code, body := fx.call(t, "GET", "res:apps/calendar/pics/a.txt", ""); code != http.StatusConflict || !strings.Contains(body, "filesystem") {
		t.Errorf("a blob that was a filesystem resource meanwhile: %d %s, want 409", code, body)
	}
	fx.retype(t, "files", "sqlite")
	fx.retype(t, "files", "filesystem")
	if got := fx.b.volumeType(fx.keys(t, "files")); got != "filesystem" && got != "sqlite" {
		t.Errorf("files recorded as %q after filesystem → sqlite → filesystem", got)
	}

	// no record (as every volume before the fix): the declared type, recorded
	k := fx.keys(t, "pics")
	if err := os.RemoveAll(filepath.Join(fx.root, "data", "resource-types")); err != nil {
		t.Fatal(err)
	}
	fx.b.Provision()
	if code, body := fx.call(t, "GET", "res:apps/calendar/pics/a.txt", ""); code != 200 || body != "A" {
		t.Errorf("a volume with no record, declared a blob: %d %q", code, body)
	}
	if got := fx.b.volumeType(k); got != "blob" {
		t.Errorf("a volume with no record is recorded as %q, want the type it is declared with: blob", got)
	}

	// a record of another volume at the same keys (removed, made again)
	fx.retype(t, "pics", "filesystem")
	diriv := filepath.Join(fx.b.resenc.CipherDir(k.DirKey, k.Name), "gocryptfs.diriv")
	if err := os.WriteFile(diriv, []byte("another volume.."), 0o400); err != nil {
		t.Fatal(err)
	}
	fx.retype(t, "pics", "blob")
	if code, body := fx.call(t, "GET", "res:apps/calendar/pics/a.txt", ""); code != 200 || body != "A" {
		t.Errorf("a stale record (another gocryptfs.diriv) refused the volume: %d %q", code, body)
	}
	if got := fx.b.volumeType(k); got != "blob" {
		t.Errorf("after a stale record: %q, want blob", got)
	}
}

// covers C2 (sweep 2026-11-27) — the same on a kernel without openat2 (the
// openers' fallback walk, fsutil.SetFallbackForTests).
func TestBlobFollowsNoLinkFallback(t *testing.T) {
	defer fsutil.SetFallbackForTests(true)()
	t.Run("read", TestBlobReadFollowsNoLink)
	t.Run("write", TestBlobWriteFollowsNoLink)
	t.Run("race", TestBlobSwapRace)
}

// covers C2 (sweep 2026-11-27) — a deployment's seed copies a blob as the
// blob plane serves it: a volume that was mounted as a filesystem resource
// is no blob to copy, and the seed says why instead of copying it.
func TestSeedBlobRefusesABackendsVolume(t *testing.T) {
	fx := newBlobFx(t)
	plant(t, fx, fx.mount(t, "files"))
	fx.retype(t, "files", "blob")
	to, err := fx.b.resKeys(resTarget{Scope: fxCalendar, Name: "files"}, "dev")
	if err != nil {
		t.Fatal(err)
	}
	_, err = fx.b.seedBlob(context.Background(), fxCalendar, seedRes{name: "files", typ: "blob", from: fx.keys(t, "files"), to: to})
	if err == nil || !strings.Contains(err.Error(), "was mounted as a filesystem resource") {
		t.Errorf("seeding a backend's volume as a blob: %v", err)
	}
	if _, err := os.Lstat(fx.b.resenc.CipherDir(to.DirKey, to.Name)); err == nil {
		t.Error("the refused seed made the target's volume")
	}
	fx.untouched(t)
}

// covers C2 (sweep 2026-11-27) — with a real gocryptfs over FUSE
// (XBIN_GOCRYPTFS; skipped without it): what a backend leaves in its
// filesystem volume through the decrypted view — links out, a FIFO — is
// refused once the resource is re-declared a blob; a blob volume holding
// the same (as one re-typed before this fix does: no record) serves no link
// and no FIFO, and a PUT over a link replaces it. The record names the
// volume by its gocryptfs.diriv.
func TestBlobRealVolume(t *testing.T) {
	bin := os.Getenv("XBIN_GOCRYPTFS")
	if fi, err := os.Stat(bin); bin == "" || err != nil || fi.Mode()&0o111 == 0 {
		t.Skip("XBIN_GOCRYPTFS names no gocryptfs binary: skipping the FUSE test")
	}
	if _, err := os.Stat("/dev/fuse"); err != nil {
		t.Skip("/dev/fuse absent: skipping the FUSE test")
	}
	b, _ := newNSBroker(t)
	b.resenc = resenc.New(b.Reg.Root, bin, func(label string) ([]byte, error) { return b.barrier.DeriveKey(label) })
	t.Cleanup(func() { b.resenc.UnmountAll() })
	if err := b.UnsealOrInit("namespace-pass"); err != nil {
		t.Fatal(err)
	}
	fx := &blobFx{b: b, root: b.Reg.Root}
	fx.token = filepath.Join(fx.root, ".xbin", "token")
	fx.outside = filepath.Join(fx.root, "data", "outside")
	nsWrite(t, fx.root, map[string]string{".xbin/token": "OWNER-TOKEN", "data/outside/victim": "VICTIM"})
	if !b.resenc.Mounted(fx.keys(t, "files").DirKey, "files") || !b.resenc.Mounted(fx.keys(t, "pics").DirKey, "pics") {
		t.Skip("the volumes didn't mount: no FUSE mount allowed here?")
	}
	raw, err := os.ReadFile(filepath.Join(fx.root, "data", "resource-types", "apps~calendar", "files.json"))
	if err != nil || !strings.Contains(string(raw), `"type":"filesystem"`) || strings.Contains(string(raw), `"volume":""`) {
		t.Errorf("files' record: %s %v — want filesystem, named by its diriv", raw, err)
	}
	plant(t, fx, fx.mount(t, "files"))
	plant(t, fx, fx.mount(t, "pics"))
	fx.retype(t, "files", "blob")
	if code, body := fx.call(t, "GET", "res:apps/calendar/files/abs", ""); code != http.StatusConflict {
		t.Errorf("GET on a re-typed real volume: %d %q", code, body)
	}
	for _, name := range []string{"abs", "rel", "dangling", "inside", "fifo", "dirlink/victim"} {
		if code, body := fx.call(t, "GET", "res:apps/calendar/pics/"+name, ""); code != http.StatusNotFound {
			t.Errorf("GET pics/%s: %d %q, want 404", name, code, body)
		}
	}
	if code, body := fx.call(t, "PUT", "res:apps/calendar/pics/abs", "NEW"); code != 200 {
		t.Errorf("PUT over a link: %d %s", code, body)
	}
	if code, body := fx.call(t, "GET", "res:apps/calendar/pics/abs", ""); code != 200 || body != "NEW" {
		t.Errorf("GET after the PUT: %d %q", code, body)
	}
	if code, _ := fx.call(t, "PUT", "res:apps/calendar/pics/dirlink/new", "PWN"); code == 200 {
		t.Error("PUT through a directory link: 200")
	}
	fx.untouched(t)
}
