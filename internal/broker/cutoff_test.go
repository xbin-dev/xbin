package broker

// Nobody keeps an act from a tile's data for good (cutoff.go): the clients here
// are real connections that read or send nothing more, the archiver is one that
// doesn't come back.

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/tiledelete"
	"github.com/xbin-dev/xbin/internal/util"
)

// comes waits until what is so.
func comes(t *testing.T, what string, so func() bool) {
	t.Helper()
	for end := time.Now().Add(time.Minute); !so(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%s: not in a minute", what)
		}
	}
}

// uses is how many requests and backups are at work on id's data.
func (b *Broker) usesOf(id nsID) int {
	t := b.nsTab()
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.uses[id])
}

// dataServer serves b's kv and blobs to p's connections: /kv/<target>,
// /blob/<target>, and /slow, a download without end of dev's pics.
func (f *actFx) dataServer(p auth.Principal) string {
	mux := http.NewServeMux()
	as := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { h(w, r.WithContext(auth.WithPrincipal(r.Context(), p))) }
	}
	mux.HandleFunc("PUT /kv/{rest...}", as(f.b.apiKVPut))
	mux.HandleFunc("PUT /blob/{rest...}", as(f.b.apiBlobPut))
	mux.HandleFunc("GET /slow", func(w http.ResponseWriter, r *http.Request) { // as a blob is read: the namespace, then the volume
		done, ok := f.b.nsEnterID(w, nsOf(fxCalendar, p.Deployment), "reader")
		if !ok {
			return
		}
		defer done()
		k := f.key(p.Deployment, "pics")
		h, err := f.b.resenc.Use(resenc.Volume{Label: k.FSLabel, ScopeKey: k.DirKey, Name: k.Name, AsMounted: true}, "a download", 0, nil)
		if err != nil {
			f.t.Error(err)
			return
		}
		defer h.Release()
		f.reads.Store(true)
		for err == nil {
			_, err = w.Write(make([]byte, 1<<16))
		}
	})
	srv := httptest.NewServer(mux)
	f.t.Cleanup(srv.Close)
	return srv.Listener.Addr().String()
}

// begins opens a connection to addr and sends the beginning of a request.
func begins(t *testing.T, addr, request string) net.Conn {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	if _, err := io.WriteString(c, strings.Replace(request, "\n", "\r\nHost: x\r\n", 1)); err != nil {
		t.Fatal(err)
	}
	return c
}

// stalledClients are the requests that never end by themselves.
var stalledClients = map[string]string{
	"a download":  "GET /slow HTTP/1.1\n\r\n",
	"an upload":   "PUT /blob/res:apps/calendar/pics/new.txt HTTP/1.1\nContent-Length: 1000\r\n\r\nthe beginning",
	"a kv upload": "PUT /kv/res:apps/calendar/events/new HTTP/1.1\nContent-Length: 1000\r\n\r\nthe beginning",
}

// A reset gets through although a client reads, or sends, nothing more. It hears
// that it was cut off: an upload in words, a download by an end that is none.
func TestAnActCutsOffWhoNeverLetsGo(t *testing.T) {
	for who, request := range stalledClients {
		t.Run(who, func(t *testing.T) {
			f := newActFx(t)
			c := begins(t, f.dataServer(calDev), request)
			comes(t, who, func() bool {
				// (a download that hasn't its volume yet is refused, not cut off)
				return f.b.usesOf(nsOf(fxCalendar, "dev")) == 1 && (who != "a download" || f.reads.Load())
			})
			if _, err := f.b.ResetDeploymentData(fxCalendar, "dev", "user:ana", false, false, allow, f.stop); err != nil {
				t.Fatalf("a reset under %s that never ends: %v", who, err)
			}
			for name := range calVolumes {
				if got := f.files("dev", name); got != "" {
					t.Errorf("after the reset dev's %s holds %q", name, got)
				}
			}
			resp, err := http.ReadResponse(bufio.NewReader(c), nil)
			if err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(resp.Body)
			if who == "a download" {
				if err == nil {
					t.Errorf("the download ended like a whole one, after %d bytes", len(body))
				}
				return
			}
			if resp.StatusCode != http.StatusServiceUnavailable || resp.Header.Get("Retry-After") == "" || !strings.Contains(string(body), "cut off, and nothing was written") {
				t.Errorf("%s hears: %d, Retry-After %q, %s", who, resp.StatusCode, resp.Header.Get("Retry-After"), body)
			}
			if c, v := nsKV(t, f.b, "GET", calDev, "res:apps/calendar/events/new", ""); c != http.StatusNotFound {
				t.Errorf("half a value is there: %d %q", c, v)
			}
			comes(t, "everybody has let go", func() bool { return f.b.usesOf(nsOf(fxCalendar, "dev")) == 0 })
		})
	}
}

// A tile that is written to all the time lets an act through: nobody new writes
// while one waits.
func TestAnActGetsInBetweenWrites(t *testing.T) {
	f := newActFx(t)
	actWait = time.Minute // (nobody has to be cut off for it)
	id := nsOf(fxCalendar, "dev")
	stop := make(chan struct{})
	var writers sync.WaitGroup
	var writes atomic.Int64
	for range 8 {
		writers.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				release, ok := f.b.nsWritingID(httptest.NewRecorder(), id)
				if !ok {
					t.Error("a write was refused")
					return
				}
				time.Sleep(3 * time.Millisecond)
				release()
				writes.Add(1)
			}
		})
	}
	comes(t, "the writers are at it", func() bool { return writes.Load() > 50 })
	release, err := f.b.gates("a test", id)
	if err != nil {
		t.Fatal(err)
	}
	n := writes.Load()
	time.Sleep(20 * time.Millisecond)
	if now := writes.Load(); now > n+8 || f.b.usesOf(id) > 0 { // (those who had just let go count themselves)
		t.Errorf("%d writes while an act had the gate", now-n)
	}
	release()
	comes(t, "they go on", func() bool { return writes.Load() > n+50 })
	close(stop)
	writers.Wait()
}

// Nothing new of a person's is let in from her reset's first wait on: a page that
// asks for one picture after the other would be there again each time it looks.
func TestAPersonsResetLetsNobodyNewIn(t *testing.T) {
	quickActs(t)
	f := newPartBk(t)
	b := f.b
	f.write(map[string]string{"apps/pk/scope.json": `{"resources":{"docs":{"type":"kv"},"board":{"type":"kv","shared":true},"beat":{"type":"cron"},"feed":{"type":"bus"},"files":{"type":"filesystem"}}}`})
	f.rescan()
	fakeVolumes(t, b, b.barrier.DeriveKey)
	f.fill()
	key, err := b.resKeysIn(resTarget{Scope: pbTile, Name: "files"}, util.MainDeployment, f.pkeyOf("alice"))
	must(t, err)
	download := has(t, b, aDownload, key, pbTile, "filesystem")
	id := nsID{scope: pbTile, dep: util.MainDeployment, pkey: f.pkeyOf("alice")}
	cut := make(chan bool)
	defer b.cuttable(id, aDownload, func(string) { close(cut) })() // (it is told once, however long it takes)
	go func() {
		<-cut // the reset has waited for it as long as it does, and waits on until it is gone
		for _, want := range []string{"reader", "writer"} {
			w := httptest.NewRecorder()
			if _, ok := b.nsEnterID(w, id, want); ok || w.Code != http.StatusServiceUnavailable {
				t.Errorf("a new %s while her reset waits: %v, %d %s", want, ok, w.Code, w.Body)
			}
		}
		time.Sleep(1200 * time.Millisecond) // (longer than the act waits between two looks)
		download.Release()
	}()
	w := call(t, b.apiPartitionReset, personP(t, f.partWS, "alice"), "POST", "/partitions/reset", `{"tile":"apps/pk","partition":"user:alice","confirm":"apps/pk user:alice"}`, nil)
	if w.Code != http.StatusOK || f.get(partInst(pbTile, "alice"), "k") != "" {
		t.Errorf("the reset: %d %s, her value %q", w.Code, w.Body, f.get(partInst(pbTile, "alice"), "k"))
	}
}

// An act that is refused all the same, because somebody else doesn't end either,
// cuts nobody off: the download beside him goes on.
func TestARefusedActCutsNobodyOff(t *testing.T) {
	f := newActFx(t)
	sandbox := f.has("sandbox s1", "dev", "files")
	defer sandbox.Release()
	c := begins(t, f.dataServer(calDev), stalledClients["a download"])
	comes(t, "the download", f.reads.Load)
	_, err := f.b.ResetDeploymentData(fxCalendar, "dev", "user:ana", false, false, allow, f.stop)
	wantErr(t, err, http.StatusConflict, "files of apps/calendar's deployment dev, pics of apps/calendar's deployment dev are in use by a download, sandbox s1, so nothing was changed. Stop it, or try again when it is done")
	if n, err := io.CopyN(io.Discard, c, 32<<20); err != nil { // (far more than lies in the connection's buffers)
		t.Errorf("the download ended after %d bytes: %v", n, err)
	}
	c.Close()
	comes(t, "the download's end", func() bool { return f.b.usesOf(nsOf(fxCalendar, "dev")) == 0 })
}

// An online seed only copies: it cuts off nobody who writes to the primary's
// data, waits for no client that sends nothing more, and holds up none of the
// others while it runs.
func TestAnOnlineSeedCutsNobodyOff(t *testing.T) {
	f := newActFx(t)
	seedRun = func(context.Context, confine.Cmd) (confine.Result, error) { return confine.Result{}, nil }
	c := begins(t, f.dataServer(calMain), stalledClients["a kv upload"])
	comes(t, "the upload", func() bool { return f.b.usesOf(nsOf(fxCalendar, "main")) == 1 })
	facts, err := f.b.SeedDeploymentData(deployPerson(t, f.b, fxAdmin), seedReq(fxCalendar, "dev"), allow, f.stop)
	if err != nil {
		t.Fatal(err)
	}
	for running := true; running; {
		if code, body := nsKV(t, f.b, "PUT", calMain, "res:apps/calendar/events/k", "v"); code != http.StatusOK {
			t.Fatalf("a write beside a seed: %d %s", code, body)
		}
		select {
		case <-facts.Done:
			running = false
		default:
		}
	}
	if m := f.meta(fxCalendar, "dev"); m.State != nsSeeded {
		t.Errorf("the seed: %+v", m)
	}
	if _, err := io.WriteString(c, strings.Repeat("x", 1000-len("the beginning"))); err != nil {
		t.Fatal(err)
	}
	if resp, err := http.ReadResponse(bufio.NewReader(c), nil); err != nil || resp.StatusCode != http.StatusOK {
		t.Errorf("the upload ends with %v, %v", resp, err)
	}
}

// An online seed that is at the primary's data, for hours perhaps, keeps neither
// a reset of it nor the deletion of the tile: the copy ends, and says why.
func TestAnActCutsOffASeed(t *testing.T) {
	seeding := func(f *actFx) (*SeedFacts, chan struct{}) {
		in := make(chan struct{})
		seedRun = func(ctx context.Context, _ confine.Cmd) (confine.Result, error) {
			in <- struct{}{}
			<-ctx.Done()
			return confine.Result{}, ctx.Err()
		}
		facts, err := f.b.SeedDeploymentData(deployPerson(f.t, f.b, fxAdmin), seedReq(fxCalendar, "dev"), allow, f.stop)
		if err != nil {
			f.t.Fatal(err)
		}
		<-in
		return &facts, in
	}
	for act, do := range map[string]func(f *actFx) error{
		"a restore": func(f *actFx) error {
			replace := true
			_, _, err := f.b.RestoreDeploymentData(fxCalendar, "user:ana", deployments.RestoreRequest{Tile: fxCalendar, Deployment: "main", Into: "main",
				Replace: &replace, Confirm: deployments.ConfirmEraseData}, allow, f.stop)
			return err
		},
		"its tile's deletion": func(f *actFx) error {
			c := &delCtx{b: f.b, rec: &tiledelete.Record{}, t: &delTarget{Tile: fxCalendar, Scope: fxCalendar, RootsScope: true, OwnsMain: true, SK: scopeDataKey(fxCalendar), EscS: escS(fxCalendar)}}
			defer c.release()
			return c.holdData()
		},
	} {
		t.Run(act, func(t *testing.T) {
			f := newActFx(t)
			if _, err := f.b.doBackup(fxCalendar); err != nil {
				t.Fatal(err)
			}
			facts, _ := seeding(f)
			if err := do(f); err != nil {
				t.Fatalf("%s under a seed that takes long: %v", act, err)
			}
			<-facts.Done
			if m := f.meta(fxCalendar, "dev"); m.State != nsPartial || m.Error != fmt.Sprintf(cutWords, act) {
				t.Errorf("the seed: %+v", m)
			}
		})
	}
}

// hungArchiver is an archiver that doesn't come back from a request that hangs
// picks (nil: from none), until whoever asked gives up.
type hungArchiver struct {
	*memArchiver
	hangs func(*http.Request) bool
	in    chan struct{} // one for each request that hangs now
}

func hung(a *memArchiver, method, in string) *hungArchiver {
	return &hungArchiver{a, func(r *http.Request) bool { return r.Method == method && strings.Contains(r.URL.Path, in) }, make(chan struct{}, 100)}
}

func (a *hungArchiver) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if a.hangs(r) {
		if r.Body != nil {
			_, _ = io.CopyN(io.Discard, r.Body, 100)
		}
		a.in <- struct{}{}
		<-r.Context().Done()
		http.Error(w, "gave up", http.StatusBadGateway)
		return
	}
	a.memArchiver.ServeHTTP(w, r)
}

const cutWords = "it was cut off, because %s was waiting for it"

// A backup whose archiver hangs keeps the data, or the tile's backups, from
// nobody: it fails, says why, and nothing of it is kept.
func TestAnActCutsOffABackup(t *testing.T) {
	t.Run("a reset", func(t *testing.T) {
		f := newActFx(t)
		arch := hung(f.arch, "PUT", "")
		f.b.ProxyHandler = arch
		ended := make(chan error, 1)
		go func() { _, err := f.b.BackupDeploymentData(fxCalendar, "dev", false); ended <- err }()
		<-arch.in
		if _, err := f.b.ResetDeploymentData(fxCalendar, "dev", "user:ana", false, false, allow, f.stop); err != nil {
			t.Fatalf("a reset under a backup that never ends: %v", err)
		}
		wantErr(t, <-ended, http.StatusConflict, fmt.Sprintf(cutWords, "a reset"))
		if len(f.arch.puts) > 0 {
			t.Errorf("the archiver keeps %v", f.arch.puts)
		}
	})
	// (these have no volume in common with what is archived: it is the tile's backup lock that they need)
	t.Run("a person's reset", func(t *testing.T) {
		quickActs(t)
		f := newPartBk(t)
		f.fill()
		arch := hung(f.arch, "PUT", "/archive/.partitions.") // main's archive is through, the first person's hangs
		f.b.ProxyHandler = arch
		ended := make(chan map[string]any, 1)
		go func() { ended <- f.backup() }()
		<-arch.in
		w := call(t, f.b.apiPartitionReset, personP(t, f.partWS, "bob"), "POST", "/partitions/reset", `{"tile":"apps/pk","partition":"user:bob","confirm":"apps/pk user:bob"}`, nil)
		if w.Code != http.StatusOK || f.get(partInst(pbTile, "bob"), "k") != "" {
			t.Errorf("a person's reset under a backup that never ends: %d %s", w.Code, w.Body)
		}
		if out := fmt.Sprint((<-ended)["partitions"]); strings.Count(out, fmt.Sprintf(cutWords, "a partition's removal")) != 2 {
			t.Errorf("the backup answers %s", out)
		}
	})
	t.Run("a tile's deletion", func(t *testing.T) {
		quickActs(t)
		f := newDelFx(t)
		fakeVolumes(t, f.b, func(string) ([]byte, error) { return make([]byte, 32), nil })
		must(t, f.b.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) {
			ws.Bindings["*"] = map[string]registry.Binding{archiveSlot: {{Ref: "apps/archiver"}}}
		}))
		arch := hung(&memArchiver{keys: map[string][]memVersion{}}, "PUT", "")
		f.b.ProxyHandler = arch
		ended := make(chan error, 1)
		go func() { _, err := f.b.doBackup(delTile); ended <- err }()
		<-arch.in
		if code, out := f.delete(f.admin(), `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`); code != http.StatusOK {
			t.Errorf("a delete under a backup that never ends: %d %v", code, out)
		}
		wantErr(t, <-ended, http.StatusConflict, fmt.Sprintf(cutWords, "its tile's deletion"))
	})
	t.Run("in the middle of the retention", func(t *testing.T) { // the lock is still the backup's
		f := newActFx(t)
		arch := hung(f.arch, "GET", "/versions")
		f.b.ProxyHandler = arch
		ended := make(chan bool)
		go func() { f.b.runScheduledBackup(backupSchedule{Component: fxCalendar, Retention: 1}); close(ended) }()
		<-arch.in
		if _, _, err := f.b.EraseBackupKeys(fxCalendar, true, "a test", "ana"); err != nil {
			t.Errorf("an erase of the keys under a backup that never ends: %v", err)
		}
		<-ended
	})
}

// A scheduled backup that an act cut off, or that came while one was at its
// work, begins again when the act is over: it is no alert, and the night has its
// backup.
func TestAScheduledBackupBeginsAgainAfterAnAct(t *testing.T) {
	was := backupAgain
	backupAgain = 5 * time.Millisecond
	t.Cleanup(func() { backupAgain = was })
	f := newActFx(t)
	arch := hung(f.arch, "PUT", "")
	f.b.ProxyHandler = arch
	f.plane.set(t, f.b, fxCalendar, "dev", map[string]string{util.MainDeployment: "", "dev": nsCheckpoint(t, calDevScope)})
	tries, over := make(chan bool, keptAway), make(chan bool)
	go func() {
		defer close(over)
		f.b.scheduled(fxCalendar, fxCalendar, func() bool { return true }, func() error {
			tries <- true
			return f.b.scheduledBackup(backupSchedule{Component: fxCalendar, Retention: 3})
		})
	}()
	<-arch.in // dev's, the primary's, comes first
	release, err := f.b.holdNS(nsOf(fxCalendar, "dev"), nsRestoring)
	if err != nil {
		t.Fatal(err)
	}
	f.b.cutBackup(fxCalendar, "a restore")
	put := func() (n int) {
		f.arch.mu.Lock()
		defer f.arch.mu.Unlock()
		return len(f.arch.puts)
	}
	arch.hangs = func(*http.Request) bool { return false }
	f.b.ProxyHandler = f.arch
	for range 3 { // the one that was cut off, and two in the middle of the restore
		<-tries
	}
	if n := put(); n > 0 {
		t.Fatalf("%d archives were sent in the middle of a restore", n)
	}
	release()
	<-over
	if n, got := put(), f.b.backupTroubles(); n != 3 || len(got) > 0 { // dev's, main's data, main's
		t.Errorf("%d archives, want 3; alerts: %+v", n, got)
	}
	if got := f.inArchive(dataArchiveKey(fxCalendar), "files"); got != full("main", "files") {
		t.Errorf("the archive holds %q", got)
	}
}

// One that acts keep away for ten minutes is an alert like any that fails: a
// person can reset her own partition every minute, and nobody would hear that the
// tile has no backups any more.
func TestABackupThatActsKeepAwayIsAnAlert(t *testing.T) {
	was := backupAgain
	backupAgain = time.Millisecond
	t.Cleanup(func() { backupAgain = was })
	b := newActFx(t).b
	try, wanted := 0, true
	kept := func() {
		b.scheduled(fxCalendar, fxCalendar, func() bool { return wanted }, func() error {
			try++
			return nsBusy(util.MainDeployment, nsResetting)
		})
	}
	kept()
	if got := alertsOf(t, b, "backup-failed"); try != keptAway || len(got) != 1 || got[0] != "apps/calendar: The scheduled backup of apps/calendar failed: main's data is being reset" {
		t.Errorf("after %d tries, want %d: %q", try, keptAway, got)
	}
	b.scheduled(fxCalendar, fxCalendar, nil, func() error { return nil }) // the next night's
	if got := alertsOf(t, b, "backup-failed"); len(got) != 0 {
		t.Errorf("after one that worked: %q", got)
	}
	try, wanted = 0, false // its schedule goes while it waits
	kept()
	if got := alertsOf(t, b, "backup-failed"); try != 1 || len(got) != 0 {
		t.Errorf("after its schedule went: %d tries, %q", try, got)
	}
}

// Once the data is gone and its keys are erased an archiver is asked to delete
// what nobody can read any more. One that doesn't answer keeps the act no longer
// than archiverPatience, nor the tile's next backup.
func TestAHungArchiverEndsNoErase(t *testing.T) {
	quickActs(t)
	was := archiverPatience
	archiverPatience = 20 * time.Millisecond
	t.Cleanup(func() { archiverPatience = was })
	f := newPartBk(t)
	f.fill()
	f.backup()
	f.b.ProxyHandler = hung(f.arch, "POST", "/archive/erase")
	w := call(t, f.b.apiPartitionReset, personP(t, f.partWS, "alice"), "POST", "/partitions/reset", `{"tile":"apps/pk","partition":"user:alice","confirm":"apps/pk user:alice"}`, nil)
	var out struct{ Deleted dropSummary }
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if w.Code != http.StatusOK || out.Deleted.Subkeys != 1 {
		t.Errorf("the reset: %d %s", w.Code, w.Body)
	}
	f.backup()
}

// An archiver that hangs is given up in the end: the night's backup fails, and
// that is an alert. It never came to an end, and nobody heard of it.
func TestAHungArchiverIsGivenUp(t *testing.T) {
	was := archiverIdle
	archiverIdle = 20 * time.Millisecond
	t.Cleanup(func() { archiverIdle = was })
	f := newActFx(t)
	f.b.ProxyHandler = hung(f.arch, "PUT", "")
	f.b.runScheduledBackup(backupSchedule{Component: fxCalendar, Retention: 3})
	want := []string{"apps/calendar: The scheduled backup of apps/calendar failed: archiving its data: archiver apps/archiver has taken nothing of it for 20ms, and hasn't answered"}
	if got := alertsOf(t, f.b, alertBackupFailed); !slices.Equal(got, want) {
		t.Errorf("alerts %q, want %q", got, want)
	}
}

// A value that a client is still sending while its data is removed isn't
// written into the place where it was: no kv file is made there again.
func TestALateValueMakesNothingAgain(t *testing.T) {
	quickActs(t)
	f := newPartBk(t)
	b := f.b
	f.fill()
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /kv/{rest...}", func(w http.ResponseWriter, r *http.Request) {
		b.apiKVPut(w, r.WithContext(auth.WithPrincipal(r.Context(), partInst(pbTile, "alice"))))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	id := partNS(pbTile, util.MainDeployment, f.pkeyOf("alice"))
	c := begins(t, srv.Listener.Addr().String(), "PUT /kv/res:apps/pk/docs/late HTTP/1.1\nContent-Length: 8\r\n\r\nlate")
	comes(t, "the write", func() bool { return b.usesOf(id) == 1 })
	w := call(t, b.apiPartitionReset, personP(t, f.partWS, "alice"), "POST", "/partitions/reset", `{"tile":"apps/pk","partition":"user:alice","confirm":"apps/pk user:alice"}`, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("the reset: %d %s", w.Code, w.Body)
	}
	_, _ = io.WriteString(c, "late")
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil || resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("the late write is answered %v, %v", resp, err)
	}
	k, err := id.keys()
	must(t, err)
	if _, err := os.Lstat(filepath.Join(b.Reg.Root, "data", "resources-enc", filepath.FromSlash(k.NS))); err == nil {
		t.Error("her namespace is there again after her reset")
	}
}

// The same of a deployment that is removed.
func TestALateValueMakesNoDeploymentsDataAgain(t *testing.T) {
	f := newActFx(t)
	c := begins(t, f.dataServer(calDev), stalledClients["a kv upload"])
	comes(t, "the write", func() bool { return f.b.usesOf(nsOf(fxCalendar, "dev")) == 1 })
	if gone, err := f.b.DropDeploymentData(fxCalendar, "dev", false); !gone || err != nil {
		t.Fatalf("the removal: %v %v", gone, err)
	}
	_, _ = io.WriteString(c, strings.Repeat("x", 1000-len("the beginning")))
	if resp, err := http.ReadResponse(bufio.NewReader(c), nil); err != nil || resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("the late write is answered %v, %v", resp, err)
	}
	if exists(f.nsRoot(fxCalendar, "dev")) {
		t.Error("dev's data is there again after its removal")
	}
}

// Retention keeps knowing what an archive lacks until the archiver has deleted
// it: one that it couldn't delete isn't taken for the last whole one the next
// time, in place of the one that is.
func TestWhatALeftOverArchiveLacksIsNotForgotten(t *testing.T) {
	f := newActFx(t)
	key := archiveKey(fxCalendar, "dev")
	for range 4 { // v001, whole, then three that lack something
		if _, err := f.b.BackupDeploymentData(fxCalendar, "dev", false); err != nil {
			t.Fatal(err)
		}
	}
	vs := f.arch.versions(key)
	refs := f.b.loadBackupRefs("apps/archiver", fxCalendar)
	refs.Lacking = map[string][]string{key: vs[:3]}
	f.b.saveBackupRefs(fxCalendar, refs)
	f.b.ProxyHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { // a bad night: nothing can be deleted
		if r.Method == http.MethodDelete {
			http.Error(w, "bucket unreachable", http.StatusBadGateway)
			return
		}
		f.arch.ServeHTTP(w, r)
	})
	f.b.pruneKey(fxCalendar, key, 1)
	f.b.ProxyHandler = f.arch
	f.b.pruneKey(fxCalendar, key, 1)
	if got, want := fmt.Sprint(f.arch.versions(key)), fmt.Sprint([]string{vs[0], vs[3]}); got != want {
		t.Errorf("kept %v, want the newest and the last whole one, %v", got, want)
	}
}
