package broker

// An offload removes what it has archived (backup.go): whatever is stored in
// between would be in no archive, and gone.

import (
	"io"
	"net/http"
	"runtime"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/util"
)

// afterPut calls then once an archiver has what was put under key, before it
// answers.
type afterPut struct {
	*memArchiver
	key  string
	then func()
}

func (a *afterPut) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.memArchiver.ServeHTTP(w, r)
	if r.Method == "PUT" && strings.HasSuffix(r.URL.Path, "/archive/"+a.key) {
		a.then()
	}
}

// Between the archive and the removal nothing is written: not to main's data,
// nor to a deployment's, and no backend has files. Whoever tries is told to come
// again, and afterwards that the tile is offloaded, for what the archive has comes
// back over whatever is there.
func TestAnOffloadLosesNoWrite(t *testing.T) {
	f := newActFx(t)
	b := f.b
	for _, dep := range []string{util.MainDeployment, "dev"} {
		f.putKV(fxCalendar, dep, "events", "k", dep+"-1")
	}
	write := func(dep, val string) (int, string) {
		t.Helper()
		w := zeroDataCall(t, b.apiKVPut, "PUT", "res:"+fxCalendar+"/events/k", val, auth.Principal{Component: fxCalendar, Deployment: dep})
		return w.Code, w.Body.String()
	}
	if code, said := write(util.MainDeployment, "main-2"); code != http.StatusOK {
		t.Fatalf("before the offload: %d %s", code, said)
	}
	between := false
	b.ProxyHandler = &afterPut{f.arch, backupKey(fxCalendar), func() {
		between = true
		for _, dep := range []string{util.MainDeployment, "dev"} {
			if code, said := write(dep, "late"); code != http.StatusServiceUnavailable || !strings.Contains(said, dep+"'s data is being copied") {
				t.Errorf("a value for %s between its archive and its removal: %d %s", dep, code, said)
			}
			c, _ := b.Reg.Component(fxCalendar)
			if hold, err := b.HoldVolumes(c, dep, "", "a backend", 0); err == nil {
				hold.Release()
				t.Errorf("a backend of %s starts between its archive and its removal", dep)
			}
		}
	}}
	set := func(state string) {
		t.Helper()
		if w := call(t, b.apiLifecycleSet, auth.Principal{Owner: true}, "POST", "/lifecycle", `{"component":"`+fxCalendar+`","state":"`+state+`"}`, nil); w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", state, w.Code, w.Body)
		}
	}
	set(registry.StateOffloaded)
	if !between {
		t.Fatal("the archiver got no archive of the tile")
	}
	if code, said := write(util.MainDeployment, "later"); code != http.StatusConflict || !strings.Contains(said, "apps/calendar is offloaded") {
		t.Errorf("a page that is still open writes: %d %s", code, said)
	}
	if got := f.getKV(fxCalendar, util.MainDeployment, "events", "k"); got != "" {
		t.Errorf("offloaded, and it has %q", got)
	}
	set(registry.StateEnabled)
	if got := f.getKV(fxCalendar, util.MainDeployment, "events", "k"); got != "main-2" {
		t.Errorf("enabled again it has %q, want main-2", got)
	}
	if code, said := write(util.MainDeployment, "main-3"); code != http.StatusOK {
		t.Errorf("after it is enabled: %d %s", code, said)
	}
}

// An offload needs the tile's backup lock before anything else: it stood behind
// a backup that hung for as long as that did, and nobody could write to the
// tile's deployments meanwhile. A backup under way is cut off, for this makes a
// newer one; while something else has the lock the offload is refused, and
// nothing was stopped.
func TestAnOffloadBehindABackup(t *testing.T) {
	f := newActFx(t)
	arch := hung(f.arch, "PUT", "")
	f.b.ProxyHandler = arch
	ended := make(chan error, 1)
	go func() { _, err := f.b.BackupDeploymentData(fxCalendar, "dev", false); ended <- err }()
	<-arch.in
	arch.hangs = func(*http.Request) bool { return false }
	if err := f.b.offload(fxCalendar, false, func() error { return nil }); err != nil {
		t.Errorf("an offload behind a backup that hangs: %v", err)
	}
	wantErr(t, <-ended, http.StatusConflict, "it was cut off, because an offload was waiting for it")

	defer f.b.holdBackups(fxCalendar)() // (as an erase of its keys has it: nobody cuts that off)
	stopped := false
	f.b.StopBackend = func(string) { stopped = true }
	wantErr(t, f.b.offload(fxCalendar, false, func() error { return io.EOF }), http.StatusConflict, "under way, so nothing was changed")
	if stopped {
		t.Error("an offload that was refused stopped the tile")
	}
	if _, err := f.b.actsOn(nsOf(fxCalendar, "dev")); err != nil || f.b.busyAct(nsOf(fxCalendar, util.MainDeployment)) != "" {
		t.Errorf("an offload that was refused keeps the data: %v", err)
	}
}

// A backup that waited for an offload to be over makes none: what is left here
// would be the newest version, and take the place of the one that is the tile.
func TestABackupThatWaitedForAnOffload(t *testing.T) {
	f := newBkFx(t, false)
	b := f.b
	for _, dep := range []string{util.MainDeployment, "dev"} {
		f.ns.putKV(bkTile, dep, "events", "k", "v")
	}
	must(t, b.SetDeploymentBackupSchedule(bkTile, "dev", ptr("@daily"), nil, false))
	for name, backs := range map[string]func() error{
		"a scheduled one":  func() error { b.runScheduledBackup(backupSchedule{Component: bkTile, Retention: 1}); return nil },
		"dev's, scheduled": func() error { b.runDeploymentBackup(bkTile, "dev"); return nil },
		"dev's, by hand":   func() error { _, err := b.BackupDeploymentData(bkTile, "dev", false); return err },
	} {
		release := b.holdBackups(bkTile) // the offload
		ended := make(chan error, 1)
		go func() { ended <- backs() }()
		comes(t, name+" waits", func() bool { // (for it has asked before whether the tile is offloaded)
			buf := make([]byte, 4<<20)
			return strings.Contains(string(buf[:runtime.Stack(buf, true)]), "broker.(*Broker).holdBackups(")
		})
		must(t, b.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) {
			ws.Lifecycle = map[string]string{bkTile: registry.StateOffloaded}
		}))
		release()
		if err := <-ended; name == "dev's, by hand" && (err == nil || !strings.Contains(err.Error(), "apps/cal is offloaded")) || name != "dev's, by hand" && err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if len(f.arch.puts) > 0 {
			t.Errorf("%s archived what is left: %v", name, f.arch.puts)
			f.arch.puts = nil
		}
		if got := b.backupTroubles(); len(got) > 0 {
			t.Errorf("%s: alerts %+v", name, got)
		}
		must(t, b.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) { ws.Lifecycle = nil }))
	}
}
