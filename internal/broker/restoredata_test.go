package broker

// A backup of the whole tile that is restored (restoredata.go): its data has the
// mark of an act meanwhile, and says so where it was left half done.

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/util"
)

// wholeFx is an actFx that has a backup of the whole tile, after which its data
// went on. A restore of it comes to HoldTermEnv once the data is written, and
// before it is through.
func wholeFx(t *testing.T) (f *actFx, version string) {
	t.Helper()
	f = newActFx(t)
	must(t, os.MkdirAll(filepath.Join(f.b.termDir(fxCalendar), "upper"), 0o755))
	must(t, os.WriteFile(filepath.Join(f.b.termDir(fxCalendar), "upper", "f"), []byte("x"), 0o644))
	f.b.rmTree = os.RemoveAll
	f.putKV(fxCalendar, util.MainDeployment, "events", "k", "archived")
	version, err := f.b.doBackup(fxCalendar)
	must(t, err)
	f.put(util.MainDeployment, "files", map[string]string{"a.txt": "newer"})
	f.putKV(fxCalendar, util.MainDeployment, "events", "k", "newer")
	f.closeAll()
	return f, version
}

func (f *actFx) restoreWhole(version string) (int, string) {
	f.t.Helper()
	w := call(f.t, f.b.apiRestore, auth.Principal{Owner: true}, "POST", "/restore", `{"component":"`+fxCalendar+`","version":"`+version+`"}`, nil)
	return w.Code, w.Body.String()
}

// While it is written nobody else has the data, and the disk says what goes on:
// an xbind that is stopped now finds that at its next start. One that fails
// leaves the data partial, with a word to the admins and what to do. The backups
// of the nights after it are no whole ones, so the last that is stays. Once more,
// and all is well.
func TestAWholeRestoreMarksTheData(t *testing.T) {
	f, whole := wholeFx(t)
	b, main := f.b, nsOf(fxCalendar, util.MainDeployment)
	tile := auth.Principal{Component: fxCalendar}
	in := 0
	b.HoldTermEnv = func(string) (func(), error) {
		in++
		if m := f.meta(fxCalendar, util.MainDeployment); m.Busy != nsRestoring {
			t.Errorf("the disk says %+v while the data is written", m)
		}
		for what, h := range map[string]http.HandlerFunc{"PUT": b.apiKVPut, "GET": b.apiKVGet} {
			if w := zeroDataCall(t, h, what, "res:"+fxCalendar+"/events/k", "late", tile); w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") == "" {
				t.Errorf("%s while the data is written: %d %s", what, w.Code, w.Body)
			}
		}
		c, _ := b.Reg.Component(fxCalendar)
		if hold, err := b.HoldVolumes(c, util.MainDeployment, "", "a backend", 0); err == nil {
			hold.Release()
			t.Error("a backend starts while the data is written")
		}
		return nil, errors.New("a session of it doesn't end")
	}
	const again = "Its data is half restored now: restore it again"
	if code, said := f.restoreWhole(whole); in != 1 || code != http.StatusBadGateway || !strings.Contains(said, "a session of it doesn't end. "+again) {
		t.Fatalf("a restore that fails in the middle: %d %s", code, said)
	}
	if m := f.meta(fxCalendar, util.MainDeployment); m.State != nsPartial || m.Busy != "" || m.Failed != "restore" || !strings.HasPrefix(m.Step, "data/") {
		t.Errorf("it leaves %+v", m)
	}
	if act := b.busyAct(main); act != "" {
		t.Errorf("it is over, and the data is still %q", act)
	}
	alerts := func() []string { return alertsOf(t, b, partialKind) }
	want := "apps/calendar: The data of apps/calendar isn't whole: its restore didn't come to its end (restore the terminal layer: a session of it doesn't end). Restore it again."
	if got := alerts(); !slices.Equal(got, []string{want}) {
		t.Errorf("admins hear %q, want %q", got, want)
	}
	if err := b.nsStartBlocked(fxCalendar, util.MainDeployment); err == nil || !strings.HasSuffix(err.Error(), ": restore it again") {
		t.Errorf("a start of it is told %v", err)
	}
	for range 3 {
		b.runScheduledBackup(backupSchedule{Component: fxCalendar, Retention: 1})
	}
	if got := f.arch.versions(backupKey(fxCalendar)); len(got) != 2 || got[1] != whole {
		t.Errorf("after three nights the archiver has %v, want the newest and %s, the last whole one", got, whole)
	}

	b.HoldTermEnv = nil
	if code, said := f.restoreWhole(whole); code != http.StatusOK {
		t.Fatalf("once more: %d %s", code, said)
	}
	if m := f.meta(fxCalendar, util.MainDeployment); m.State != nsRestored || m.Failed+m.Step+m.Error != "" {
		t.Errorf("restored, and the disk says %+v", m)
	}
	if files, k := f.files(util.MainDeployment, "files"), f.getKV(fxCalendar, util.MainDeployment, "events", "k"); files != full(util.MainDeployment, "files") || k != "archived" {
		t.Errorf("restored: %q, and k is %q", files, k)
	}
	if got := alerts(); len(got) > 0 {
		t.Errorf("restored, and admins hear %q", got)
	}
	if got := b.lacking(fxCalendar); len(got) == 0 {
		t.Error("the last backup is still the one of partial data, and nothing says so")
	}
	if _, err := b.doBackup(fxCalendar); err != nil || len(b.lacking(fxCalendar)) > 0 {
		t.Errorf("a backup after it: %v, lacks %v", err, b.lacking(fxCalendar))
	}
}

// What an xbind that was stopped in the middle left is found by the next one's
// sweep at the boot, and said as well.
func TestAWholeRestoreThatWasCutOff(t *testing.T) {
	f, _ := wholeFx(t)
	main := nsOf(fxCalendar, util.MainDeployment)
	must(t, f.b.updateNS(main, true, func(m *nsMeta) { m.Busy = nsRestoring }))
	f.b.SweepNamespaces()
	want := []string{"apps/calendar: The data of apps/calendar isn't whole: its restore didn't come to its end (xbind stopped during the restore). Restore it again."}
	if got := alertsOf(t, f.b, partialKind); !slices.Equal(got, want) {
		t.Errorf("admins hear %q, want %q", got, want)
	}
	// the data goes with the tile, and with it the alert
	must(t, os.RemoveAll(filepath.Join(f.root, "data", "resources-enc", deploymentsLevel, escS(fxCalendar))))
	if got := alertsOf(t, f.b, partialKind); len(got) > 0 {
		t.Errorf("it is gone, and admins hear %q", got)
	}
}

// Somebody of the scope who has a volume and doesn't let go keeps the restore
// away: 409 with his name, nothing is written and nothing marked. A backup that
// hangs is cut off. The scope's other tiles are stopped first.
func TestAWholeRestoreHasTheDataAlone(t *testing.T) {
	f, whole := wholeFx(t)
	var stopped []string
	f.b.StopBackend = func(tile string) { stopped = append(stopped, tile) }
	h := f.has("sandbox s1", util.MainDeployment, "db")
	code, said := f.restoreWhole(whole)
	if code != http.StatusConflict || !strings.Contains(said, "apps/calendar's db is in use by sandbox s1, so nothing was changed") {
		t.Errorf("a restore beside a sandbox that stays: %d %s", code, said)
	}
	h.Release()
	if got := f.files(util.MainDeployment, "files"); !strings.HasPrefix(got, "a.txt=newer") {
		t.Errorf("a restore that was refused wrote %q", got)
	}
	if _, ok, _ := f.b.readNS(nsOf(fxCalendar, util.MainDeployment)); ok {
		t.Error("a restore that was refused left a mark")
	}
	if !slices.Contains(stopped, fxCalendar) {
		t.Errorf("stopped: %v", stopped)
	}

	arch := hung(f.arch, "PUT", "")
	f.b.ProxyHandler = arch
	ended := make(chan error, 1)
	go func() { _, err := f.b.doBackup(fxCalendar); ended <- err }()
	<-arch.in
	if code, said := f.restoreWhole(whole); code != http.StatusOK {
		t.Errorf("a restore beside a backup that hangs: %d %s", code, said)
	}
	if err := <-ended; err == nil || !strings.Contains(err.Error(), fmt.Sprintf(cutWords, "a restore")) {
		t.Errorf("the backup: %v", err)
	}
}

// A tile without a record gets no mark on the disk from a restore that has no data
// for it, and keeps its state.
func TestAWholeRestoreWithoutData(t *testing.T) {
	f, whole := wholeFx(t)
	must(t, f.b.resenc.UnmountAll())
	key := dataArchiveKey(fxCalendar)
	f.arch.keys[key] = nil // its data archive is gone
	if code, said := f.restoreWhole(whole); code != http.StatusOK || !strings.Contains(said, "dataMissing") {
		t.Fatalf("a restore whose data is gone: %d %s", code, said)
	}
	if _, ok, _ := f.b.readNS(nsOf(fxCalendar, util.MainDeployment)); ok {
		t.Error("it left a mark")
	}
	if got := f.getKV(fxCalendar, util.MainDeployment, "events", "k"); got != "newer" {
		t.Errorf("k is %q", got)
	}
}

// A restore of main's data alone that is merged into what is there empties no
// volume, and waits for whoever has one all the same: a backup would have half of
// each.
func TestAMergedRestoreHasTheDataAlone(t *testing.T) {
	f, _ := wholeFx(t)
	h := f.has("sandbox s1", util.MainDeployment, "db")
	restore := func() error {
		_, _, err := f.b.RestoreDeploymentData(fxCalendar, "user:ana", restoreReqOf(fxCalendar, util.MainDeployment), allow, f.stop)
		return err
	}
	wantErr(t, restore(), http.StatusConflict, "apps/calendar's db is in use by sandbox s1, so nothing was changed")
	h.Release()
	if got := f.files(util.MainDeployment, "files"); !strings.HasPrefix(got, "a.txt=newer") {
		t.Errorf("a restore that was refused wrote %q", got)
	}
	if err := restore(); err != nil || f.files(util.MainDeployment, "files") != full(util.MainDeployment, "files") {
		t.Errorf("a restore: %v, and the files are %q", err, f.files(util.MainDeployment, "files"))
	}
}
