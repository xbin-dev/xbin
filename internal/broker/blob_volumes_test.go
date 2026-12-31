package broker

// blob_volumes_test.go: a blob request has its volume for as long as it takes.
// What is in a volume, and what a request does with that: blob_nofollow_test.go.

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/util"
)

// slowReader is somebody who takes the first bytes of an answer and then no
// more until goOn is closed.
type slowReader struct {
	*httptest.ResponseRecorder
	once  sync.Once
	reads chan struct{} // closed once the answer has begun
	goOn  chan struct{}
}

func (w *slowReader) Write(b []byte) (int, error) {
	w.once.Do(func() { close(w.reads); <-w.goOn })
	return w.ResponseRecorder.Write(b)
}

func blobRequest(p auth.Principal, method, rest string, body io.Reader) *http.Request {
	r := httptest.NewRequest(method, "/api/xbin/x", body)
	r.SetPathValue("rest", rest)
	return r.WithContext(auth.WithPrincipal(r.Context(), p))
}

// A download has its volume until the answer is out, however long somebody
// takes to read it: the idle pass leaves it, and whoever needs the volume for
// himself is told who has it. When it is over the volume goes.
func TestADownloadKeepsItsVolume(t *testing.T) {
	b, _, k := volumeFx(t)
	big := strings.Repeat("0123456789abcdef", 1<<16)
	if w := zeroDataCall(t, b.apiBlobPut, "PUT", "res:apps/calendar/pics/big", big, calMain); w.Code != 200 {
		t.Fatalf("PUT: %d %s", w.Code, w.Body)
	}
	week := time.Now().Add(7 * 24 * time.Hour)
	if shut := b.resenc.CloseIdle(week); len(shut) != 1 {
		t.Fatalf("after the upload: closed %v, want its volume", shut)
	}
	w := &slowReader{ResponseRecorder: httptest.NewRecorder(), reads: make(chan struct{}), goOn: make(chan struct{})}
	over := make(chan struct{})
	go func() {
		defer close(over)
		b.apiBlobGet(w, blobRequest(calMain, "GET", "res:apps/calendar/pics/big", nil))
	}()
	<-w.reads
	if shut := b.resenc.CloseIdle(week); len(shut) != 0 {
		t.Errorf("closed under a download: %v", shut)
	}
	_, err := b.resenc.Exclude([]string{"apps~calendar"}, "a reset", 0)
	if in := (*resenc.InUseError)(nil); !errors.As(err, &in) || !slices.Equal(in.By, []string{"a download"}) {
		t.Errorf("an act that needs the volume: %v, want it told of the download", err)
	}
	close(w.goOn)
	<-over
	if w.Code != 200 || w.Body.String() != big {
		t.Errorf("the download: %d, %d bytes of %d", w.Code, w.Body.Len(), len(big))
	}
	if shut := b.resenc.CloseIdle(week); len(shut) != 1 || k.Mounts() != 2 {
		t.Errorf("after the download: closed %v, %d mounts in all; want its volume closed, and 2", shut, k.Mounts())
	}
}

// A writer takes the data's write gate before it has the volume. An act does
// too, and then waits for whoever has the volume: a writer who has it and
// waits for the gate would wait for the act that waits for him.
func TestAWriteTakesTheGateFirst(t *testing.T) {
	b, _, _ := volumeFx(t)
	prev := nsWriteWait
	nsWriteWait = 30 * time.Millisecond
	defer func() { nsWriteWait = prev }()
	var mu sync.Mutex
	asked := 0
	b.resenc.OnStep(func(at string) {
		if at == "use: counted" {
			mu.Lock()
			asked++
			mu.Unlock()
		}
	})
	gate := b.nsTab().gate(nsOf(fxCalendar, ""))
	gate.Lock()
	for method, h := range map[string]http.HandlerFunc{"PUT": b.apiBlobPut, "DELETE": b.apiBlobDelete} {
		if method == "DELETE" { // (of a volume that is there)
			gate.Unlock()
			if w := zeroDataCall(t, b.apiBlobPut, "PUT", "res:apps/calendar/pics/a", "A", calMain); w.Code != 200 {
				t.Fatalf("PUT: %d %s", w.Code, w.Body)
			}
			gate.Lock()
			asked = 0
		}
		w := zeroDataCall(t, h, method, "res:apps/calendar/pics/a", "x", calMain)
		if w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") == "" || asked != 0 {
			t.Errorf("%s while an act has the gate: %d %s, and it asked for the volume %d times; want 503, and never", method, w.Code, w.Body, asked)
		}
	}
	gate.Unlock()
	if w := zeroDataCall(t, b.apiBlobPut, "PUT", "res:apps/calendar/pics/b", "x", calMain); w.Code != 200 {
		t.Errorf("after the act: %d %s", w.Code, w.Body)
	}
}

// An act that begins after a request had its first look at the data: the
// request is counted as a user of the volume, looks again, and is told to come
// back. It doesn't keep the volume.
func TestABlobRequestSeesAnAct(t *testing.T) {
	b, _, k := volumeFx(t)
	ra, ok, err := b.reachRes(calMain, "res:apps/calendar/pics")
	if !ok || err != nil {
		t.Fatal(ok, err)
	}
	keys, err := b.reachKeys(ra)
	if err != nil {
		t.Fatal(err)
	}
	release, err := b.holdNS(ra.nsID(), nsSeeding)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	if _, _, ok := b.blobVolume(w, blobRequest(calMain, "PUT", "", nil), ra, keys); ok || w.Code != 503 || w.Header().Get("Retry-After") == "" || !strings.Contains(w.Body.String(), "main's data is being seeded") {
		t.Errorf("a request during an act: %v %d %s", ok, w.Code, w.Body)
	}
	if left := b.resenc.Holders(); len(left) != 0 || k.Mounts() != 0 {
		t.Errorf("it keeps %v, and %d volumes were mounted", left, k.Mounts())
	}
	release()
	// one that has the volume for itself, and set no flag
	done, err := b.resenc.Exclude([]string{"apps~calendar"}, "a reset", 0)
	if err != nil {
		t.Fatal(err)
	}
	if w := zeroDataCall(t, b.apiBlobPut, "PUT", "res:apps/calendar/pics/a", "A", calMain); w.Code != 503 || w.Header().Get("Retry-After") == "" || !strings.Contains(w.Body.String(), "a data operation is under way: a reset") {
		t.Errorf("a request while an act has the volume: %d %s", w.Code, w.Body)
	}
	done()
	if w := zeroDataCall(t, b.apiBlobPut, "PUT", "res:apps/calendar/pics/a", "A", calMain); w.Code != 200 {
		t.Errorf("after the act: %d %s", w.Code, w.Body)
	}
}

// main's volume that nothing was ever written to reads as empty and is made by
// the first write, as every other deployment's and person's always did. What
// can't be looked at is not empty: 503, for every request, also while it is
// mounted, and where that is because it can't be mounted the admins are told.
func TestABlobVolumeNobodyWroteTo(t *testing.T) {
	b, _, k := volumeFx(t)
	now := time.Now()
	b.resenc.SetClock(func() time.Time { return now })
	ask := func(method, rest string, code int, body string) {
		t.Helper()
		h := map[string]http.HandlerFunc{"GET": b.apiBlobGet, "PUT": b.apiBlobPut, "DELETE": b.apiBlobDelete}[method]
		if w := zeroDataCall(t, h, method, "res:apps/calendar/pics"+rest, "A", calMain); w.Code != code || !strings.Contains(w.Body.String(), body) {
			t.Errorf("%s %s: %d %s, want %d %q", method, rest, w.Code, w.Body, code, body)
		}
	}
	keys, err := b.resKeys(resTarget{Scope: fxCalendar, Name: "pics"}, "")
	if err != nil {
		t.Fatal(err)
	}
	cipher := b.resenc.CipherDir(keys.DirKey, keys.Name)
	ask("GET", "", 200, `{"entries":null}`)
	ask("GET", "/a", 404, "not found")
	ask("DELETE", "/a", 404, "not found")
	if _, err := os.Lstat(cipher); !errors.Is(err, fs.ErrNotExist) || k.Mounts() != 0 {
		t.Errorf("reading it made it (%v), %d mounts", err, k.Mounts())
	}
	ask("PUT", "/a", 200, "ok")
	ask("GET", "/a", 200, "A")
	b.resenc.CloseIdle(now.Add(time.Hour))

	const down = "resource unavailable — vault sealed or encryption not ready"
	conf := filepath.Join(cipher, "gocryptfs.conf")
	if err := os.Rename(conf, conf+".away"); err != nil { // files, and nothing that says how to read them
		t.Fatal(err)
	}
	for _, m := range []string{"GET", "PUT", "DELETE"} {
		ask(m, "/a", 503, down)
	}
	ask("GET", "", 503, down)
	if got := alertsOf(t, b, unmountableKind); len(got) != 1 || !strings.Contains(got[0], "apps/calendar's pics couldn't be mounted when last needed: ") {
		t.Errorf("the admins are told %q", got)
	}
	if err := os.Rename(conf+".away", conf); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Minute) // (a mount that failed answers for the next ones for a moment)
	if os.Geteuid() != 0 {     // (root reads everything)
		if err := os.Chmod(cipher, 0); err != nil {
			t.Fatal(err)
		}
		ask("GET", "", 503, down)
		ask("GET", "/a", 503, down)
		if err := os.Chmod(cipher, 0o700); err != nil {
			t.Fatal(err)
		}
		now = now.Add(time.Minute)
		ask("GET", "/a", 200, "A")
		if err := os.Chmod(cipher, 0); err != nil { // the same while it is mounted
			t.Fatal(err)
		}
		ask("GET", "", 503, down)
		ask("GET", "/a", 503, down)
		if err := os.Chmod(cipher, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	ask("GET", "/a", 200, "A")
	if got := alertsOf(t, b, unmountableKind); len(got) != 0 {
		t.Errorf("it works again, and the admins are still told %q", got)
	}
	b.barrier.Seal()
	ask("GET", "/a", 503, down)
	ask("GET", "", 503, down)
}

// A tile whose blob volume, or another scope's volume, can't be mounted runs:
// only the requests for those blobs fail.
func TestABlobVolumeThatCantBeMounted(t *testing.T) {
	b, _, k := volumeFx(t)
	k.Fail = func(v resenc.View) error {
		if v.Name == "pics" {
			return errors.New("exit status 3")
		}
		return nil
	}
	startOf(t, b, fxCalendar, nil, "", "").Release()
	if w := zeroDataCall(t, b.apiBlobPut, "PUT", "res:apps/calendar/pics/a", "A", calMain); w.Code != 503 {
		t.Errorf("a write to a volume that can't be mounted: %d %s", w.Code, w.Body)
	}
	if why := b.EncryptionHoldReason(fxCalendar); why != "" {
		t.Errorf("its tile is held for it: %q", why)
	}
}

// What a request writes never lands on the disk in plain, whatever happens to
// its volume meanwhile: the view is gone, and the bare folder at its path, made
// for the next mount, stays empty.
func TestAWriteNeverLandsInPlain(t *testing.T) {
	b, _, k := volumeFx(t)
	k.Sealing(true) // (views are taken from under who has them)
	w := httptest.NewRecorder()
	vol, rel, release, ok := b.blobAccess(w, blobRequest(calMain, "PUT", "res:apps/calendar/pics/a/b", nil), "writer")
	if !ok {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if err := b.resenc.UnmountAll(); err != nil {
		t.Fatal(err)
	}
	keys, _ := b.resKeys(resTarget{Scope: fxCalendar, Name: "pics"}, "")
	view := b.resenc.MountDir(keys.DirKey, keys.Name)
	if err := os.MkdirAll(view, 0o700); err != nil {
		t.Fatal(err)
	}
	_ = putBlob(vol, rel, strings.NewReader("PLAIN"))
	release()
	if ents, err := os.ReadDir(view); err != nil || len(ents) != 0 {
		t.Errorf("written beside the view: %v %v", ents, err)
	}
	if err := os.Remove(view); err != nil {
		t.Fatal(err)
	}
}

// Whose a person's data is stands beside it before there is any: the first
// upload of somebody who never ran an instance makes their volume.
func TestAPersonsFirstBlob(t *testing.T) {
	w := partFx(t)
	b := w.b
	k := fakeVolumes(t, b, func(label string) ([]byte, error) { return b.barrier.DeriveKey(label) })
	if err := b.UnsealOrInit("namespace-pass"); err != nil {
		t.Fatal(err)
	}
	alices := partNS("apps/docs", util.MainDeployment, util.PartitionKey("alice", "uid-alice"))
	k.Fail = func(v resenc.View) error {
		if m, _, err := b.readNS(alices); err != nil || m.Partition == nil || m.Partition.User != "alice" {
			t.Errorf("%s is made, and whose it is isn't noted: %+v, %v", v.Cipher, m, err)
		}
		return nil
	}
	if r := zeroDataCall(t, b.apiBlobPut, "PUT", "res:apps/docs/box/a", "A", aliceDocs); r.Code != 200 || k.Mounts() != 1 {
		t.Errorf("PUT: %d %s, %d mounts", r.Code, r.Body, k.Mounts())
	}
}

// Requests of a tile and of its people, while volumes close as soon as nobody
// has them: none fails and none reads an empty volume.
func TestBlobsWhileVolumesClose(t *testing.T) {
	w := partFx(t)
	b := w.b
	k := fakeVolumes(t, b, func(label string) ([]byte, error) { return b.barrier.DeriveKey(label) })
	if err := b.UnsealOrInit("namespace-pass"); err != nil {
		t.Fatal(err)
	}
	stop, closed := make(chan struct{}), make(chan int)
	go func() {
		n := 0
		for {
			select {
			case <-stop:
				closed <- n
				return
			default:
				n += len(b.resenc.CloseIdle(time.Now().Add(time.Hour)))
			}
		}
	}()
	var all sync.WaitGroup
	for i := range 8 {
		p := []auth.Principal{aliceDocs, carolDocs, docsGlobal}[i%3]
		all.Go(func() {
			at := fmt.Sprintf("res:apps/docs/box/%d/f", i)
			for n := range 40 {
				want := fmt.Sprint(n)
				if r := zeroDataCall(t, b.apiBlobPut, "PUT", at, want, p); r.Code != 200 {
					t.Errorf("PUT %s: %d %s", at, r.Code, r.Body)
				}
				if r := zeroDataCall(t, b.apiBlobGet, "GET", at, "", p); r.Code != 200 || r.Body.String() != want {
					t.Errorf("GET %s: %d %q, want %q", at, r.Code, r.Body, want)
				}
			}
		})
	}
	all.Wait()
	close(stop)
	if n := <-closed; n == 0 || k.Mounts() < n {
		t.Errorf("%d volumes were closed meanwhile, %d mounted: the test saw nothing", n, k.Mounts())
	}
}

// ---- what the registry knows of old volumes, and the unseal ----

// A workspace of a release before v0.3.86 has volumes and no record of what
// they are. The unseal records each as what its resource is declared as, before
// anybody can use one and without mounting it: declared a blob afterwards, a
// backend's volume is still refused. A volume that has its record keeps it,
// and one that was never made gets none.
func TestOldVolumesAreRecordedAtTheUnseal(t *testing.T) {
	fx := newBlobFx(t)
	b := fx.b
	plant(t, fx, fx.mount(t, "files"))
	if err := b.recordOnly(fx.keys(t, "db"), fxCalendar, "filesystem"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"files", "pics"} {
		if err := os.Remove(b.volumeTypePath(fx.keys(t, name))); err != nil {
			t.Fatal(err)
		}
	}
	b.barrier.Seal()
	if err := b.SealResources(); err != nil {
		t.Fatal(err)
	}
	if err := b.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) {
		ws.Resources["never"] = registry.Resource{Type: "sqlite"}
	}); err != nil {
		t.Fatal(err)
	}
	// it is done before the vault opens
	b.resenc.OnStep(func(at string) { t.Errorf("the unseal touched a volume: %s", at) })
	if err := b.UnsealOrInit("not the passphrase"); err == nil {
		t.Fatal("unsealed with a wrong passphrase")
	}
	for name, want := range map[string]string{"files": "filesystem", "pics": "blob", "db": "filesystem"} {
		if got := b.volumeType(fx.keys(t, name)); got != want {
			t.Errorf("%s is recorded as %q, want %q", name, got, want)
		}
	}
	if never, _ := b.resKeys(resTarget{Name: "never"}, ""); recordExists(t, b, never) {
		t.Error("a volume that was never made has a record")
	}
	if err := b.UnsealOrInit("namespace-pass"); err != nil {
		t.Fatal(err)
	}
	b.resenc.OnStep(func(string) {})
	fx.retype(t, "files", "blob")
	if code, body := fx.call(t, "GET", "res:apps/calendar/files/real.txt", ""); code != http.StatusConflict {
		t.Errorf("a backend's volume of before, declared a blob now: %d %s, want 409", code, body)
	}
	if code, body := fx.call(t, "GET", "res:apps/calendar/pics", ""); code != 200 {
		t.Errorf("a blob volume of before: %d %s", code, body)
	}
}

// The unseal finds out whether this server lets xbind mount volumes at all,
// with one mount of its own beside whatever comes next: it says so in the log
// before anybody opens a tile. A workspace without files isn't asked, and one
// that hosts containers is asked for their way of mounting too.
func TestTheUnsealTriesAMount(t *testing.T) {
	for _, c := range []struct {
		what     string
		files    bool
		contains bool
		fails    bool
		want     []string
	}{
		{"files", true, false, false, []string{"mount"}},
		{"files, and mounts are forbidden", true, false, true, []string{"tried"}},
		{"containers", true, true, false, []string{"mount", "mount -single-tenant"}},
		{"no files", false, false, false, nil},
	} {
		t.Run(c.what, func(t *testing.T) {
			var b *Broker
			if c.files {
				b, _ = newNSBroker(t)
			} else {
				b = newPartWS(t, map[string]string{"xbin.json": `{"schema":1}`, "apps/x/scope.json": `{"resources":{"k":{"type":"kv"}}}`, "apps/x/xbin.json": `{"runtime":"go"}`}, nil).b
			}
			if c.contains {
				if err := b.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) {
					ws.Grants = append(ws.Grants, registry.Grant{From: fxCalendar, Target: ContainersCap, Role: "writer"})
				}); err != nil {
					t.Fatal(err)
				}
			}
			k := fakeVolumes(t, b, func(label string) ([]byte, error) { return b.barrier.DeriveKey(label) })
			tried := make(chan string, 4)
			k.Fail = func(v resenc.View) error {
				if filepath.Base(v.Dir) != ".probe" {
					t.Errorf("it mounted %s", v.Dir)
				}
				if c.fails {
					tried <- "tried"
					return errors.New("fusermount3: mount failed: Permission denied")
				}
				tried <- "mount" + map[bool]string{true: " -single-tenant"}[v.SingleTenant]
				return nil
			}
			b.ProbeMounts = c.files
			if err := b.UnsealOrInit("namespace-pass"); err != nil {
				t.Fatal(err)
			}
			if !c.files {
				b.tryMount()
			}
			for _, want := range c.want {
				select {
				case got := <-tried:
					if got != want {
						t.Errorf("%s, want %s", got, want)
					}
				case <-time.After(20 * time.Second):
					t.Fatalf("nothing was tried, want %s", want)
				}
			}
			b.Close() // waits for the last
			if len(tried) != 0 || b.OpenVolumes() != 0 {
				t.Errorf("%d more tries, %d volumes mounted", len(tried), b.OpenVolumes())
			}
			for _, left := range []string{".xbin/resenc/.probe", "data/resources-enc"} {
				if _, err := os.Lstat(filepath.Join(b.Reg.Root, left)); err == nil {
					t.Errorf("%s stays", left)
				}
			}
		})
	}
}

// recordOnly writes the record of k, main's volume of scope, as typ, whatever
// it says now.
func (b *Broker) recordOnly(k resKeys, scope, typ string) error {
	if err := os.Remove(b.volumeTypePath(k)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return b.noteVolumeType(k, scope, typ, false)
}
