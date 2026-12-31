package broker

// What a backup couldn't do or read (backup_lost.go): who is told, in which
// words, until when, and which archives retention leaves because of it. That a
// block really can't be read is volumeacts_linux_test.go's: here the archive's
// list is made up.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	bolt "go.etcd.io/bbolt"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/backup"
	"github.com/xbin-dev/xbin/internal/util"
)

// alertsOf is what GET /alerts tells an admin of kind.
func alertsOf(t *testing.T, b *Broker, kind string) (out []string) {
	t.Helper()
	w := zeroDataCall(t, b.apiAlerts, "GET", "", "", auth.Principal{Owner: true})
	var all struct{ Alerts []Alert }
	if err := json.Unmarshal(w.Body.Bytes(), &all); err != nil {
		t.Fatalf("%v: %s", err, w.Body)
	}
	for _, a := range all.Alerts {
		if a.Kind == kind {
			out = append(out, a.Tile+": "+a.Message)
		}
	}
	return out
}

func lostBlock(name string) backup.Unreadable {
	return backup.Unreadable{Parts: []backup.LostPart{{Name: name, Block: 17, Blocks: 1}}}
}

// The newest archive that has everything outlives the count of retention while
// all the kept ones lack something; its data archive too. The first whole one
// after it takes its place, and nothing is remembered of what went.
func TestRetentionKeepsTheLastWholeBackup(t *testing.T) {
	f := sealFx(t)
	b := f.b
	mainKey, dataKey := backupKey(bkTile), dataArchiveKey(bkTile)
	run := func(lacks bool) (v string) {
		t.Helper()
		v, err := b.doBackup(bkTile)
		if err != nil {
			t.Fatal(err)
		}
		if lacks { // as putSealed says it of the data archive
			b.noteArchived("apps/archiver", dataSeal(bkTile), dataKey, dataOf(t, f, v), lostBlock("data/fs/files/a.db"))
		}
		b.pruneVersions(bkTile, 2)
		b.pruneData(bkTile)
		return v
	}
	run(false)
	whole := run(false)
	var kept []string
	for range 4 {
		kept = append([]string{run(true)}, kept...)
	}
	left := append(kept[:2:2], whole)
	if got := f.arch.versions(mainKey); !slices.Equal(got, left) {
		t.Fatalf("kept %v, want the newest two and the last whole one: %v", got, left)
	}
	var datas []string
	for _, v := range left {
		datas = append(datas, dataOf(t, f, v))
	}
	if got := f.arch.versions(dataKey); !slices.Equal(got, datas) {
		t.Errorf("kept the data archives %v, want %v", got, datas)
	}
	refs := b.loadBackupRefs("apps/archiver", bkTile)
	if got := refs.Lacking[dataKey]; !slices.Equal(got, []string{datas[1], datas[0]}) {
		t.Errorf("remembered: %v", refs.Lacking)
	}
	if r, _, err := b.restoreTile(bkTile, whole); err != nil || r.Unreadable != "" || f.kv(util.MainDeployment, "m") != "m="+sealMarker+"-main" {
		t.Errorf("the last whole backup restores %+v %v", r, err)
	}
	next := run(false)
	if got, want := f.arch.versions(mainKey), []string{next, kept[0]}; !slices.Equal(got, want) {
		t.Errorf("after a whole backup %v are kept, want %v", got, want)
	}
	run(false)
	if refs := b.loadBackupRefs("apps/archiver", bkTile); len(refs.Lacking) != 0 {
		t.Errorf("remembered of archives that are gone: %v", refs.Lacking)
	}
}

// What an archive lacks is in the backup's answer until one under the same key
// is whole. A file of a volume is no alert here, for it has its own, whoever
// tried to read it; a kv value is one. A person's names no file and no key.
func TestWhatABackupLacksIsTold(t *testing.T) {
	f := sealFx(t)
	b := f.b
	if _, err := b.doBackup(bkTile); err != nil {
		t.Fatal(err)
	}
	key := dataArchiveKey(bkTile)
	lost := lostBlock("data/fs/files/mail/inbox.db")
	b.noteArchived("apps/archiver", dataSeal(bkTile), key, "v002", lost)
	if got := b.lacking(bkTile); !slices.Equal(got, []string{"apps/cal: files/mail/inbox.db, block 17"}) {
		t.Errorf("the answer says %q", got)
	}
	if got := alertsOf(t, b, "backup-incomplete"); len(got) != 0 {
		t.Errorf("alerts about a file: %q", got)
	}
	lost.Lacks(backup.KVPrefix + "events/letters")
	b.noteArchived("apps/archiver", dataSeal(bkTile), key, "v003", lost)
	want := []string{"apps/cal: The last backup of apps/cal isn't whole. This can't be read: events/letters. The newest whole one is kept."}
	if got := alertsOf(t, b, "backup-incomplete"); !slices.Equal(got, want) {
		t.Errorf("alerts %q, want %q", got, want)
	}
	alice := archivedPartition{pkey: "p123", user: "alice"}
	b.noteArchived("apps/archiver", partitionSeal(bkTile, alice), partitionArchiveKey(bkTile, "", "p123"), "v004", lost)
	if got := strings.Join(alertsOf(t, b, "backup-incomplete"), "\n"); !strings.Contains(got, "The last backup of apps/cal's user:alice partition isn't whole. This can't be read: a value in events.") {
		t.Errorf("of a person's: %s", got)
	}
	if got := b.lacking(bkTile, partitionArchiveKey(bkTile, "", "p123")); !slices.Equal(got, []string{"apps/cal's user:alice partition: a file in files; a value in events"}) {
		t.Errorf("of a person's the answer says %q", got)
	}
	if _, err := b.doBackup(bkTile); err != nil { // everything of the tile's can be read again
		t.Fatal(err)
	}
	if got := alertsOf(t, b, "backup-incomplete"); len(got) != 1 || !strings.Contains(got[0], "alice") {
		t.Errorf("after a whole backup of the tile: %q", got)
	}
}

// Whoever chooses a backup sees which ones lack something: a sealed workspace's
// main archive, by the data archive it names.
func TestTheListSaysWhichBackupsAreIncomplete(t *testing.T) {
	f := sealFx(t)
	b := f.b
	var versions []string
	for range 2 {
		v, err := b.doBackup(bkTile)
		if err != nil {
			t.Fatal(err)
		}
		versions = append(versions, v)
	}
	list := func() string {
		w := call(t, b.apiBackupList, auth.Principal{Owner: true}, "GET", "/backups?component="+bkTile, "", nil)
		var out struct {
			Versions []struct {
				Version    string
				Incomplete bool
			}
		}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return fmt.Sprint(out.Versions)
	}
	if got, want := list(), fmt.Sprintf("[{%s false} {%s false}]", versions[1], versions[0]); got != want {
		t.Errorf("the list: %s, want %s", got, want)
	}
	b.noteArchived("apps/archiver", dataSeal(bkTile), dataArchiveKey(bkTile), b.loadBackupRefs("apps/archiver", bkTile).Mains[versions[0]], lostBlock("data/fs/files/a"))
	if got, want := list(), fmt.Sprintf("[{%s false} {%s true}]", versions[1], versions[0]); got != want {
		t.Errorf("the list: %s, want %s", got, want)
	}
}

// A seed, a restore or a reset that failed, or an xbind that was stopped in the
// middle of one, leaves a part of the data. A backup of that says so and is no
// whole one: some nights later retention would have deleted the last that is. It
// is made all the same, for the tile's other deployments are in it.
func TestABackupOfPartialDataSaysSo(t *testing.T) {
	f := sealFx(t)
	b := f.b
	admin := auth.Principal{Owner: true}
	const lacks = "part of the data, which was left partial"
	left := func(dep string, m nsMeta) {
		t.Helper()
		must(t, b.updateNS(nsOf(bkTile, dep), true, func(now *nsMeta) { now.State, now.Busy, now.Failed = m.State, m.Busy, m.Failed }))
	}
	night := func() string {
		t.Helper()
		b.runScheduledBackup(backupSchedule{Component: bkTile, Schedule: "@daily", Retention: 2})
		return f.arch.versions(backupKey(bkTile))[0]
	}
	night()
	whole := night()
	left(util.MainDeployment, nsMeta{State: nsPartial, Failed: "restore"})
	night()
	second := night()
	left(util.MainDeployment, nsMeta{Busy: nsRestoring}) // of an xbind that was stopped in it, before the sweep has seen it
	third := night()
	if got := f.arch.versions(backupKey(bkTile)); !slices.Equal(got, []string{third, second, whole}) {
		t.Errorf("kept %v, want the newest two and the last whole one: %v", got, []string{third, second, whole})
	}
	var said struct{ Unreadable []string }
	must(t, json.Unmarshal(call(t, b.apiBackupNow, admin, "POST", "/backup", `{"component":"`+bkTile+`"}`, nil).Body.Bytes(), &said))
	if want := []string{bkTile + ": " + lacks}; !slices.Equal(said.Unreadable, want) {
		t.Errorf("a backup by hand says %q, want %q", said.Unreadable, want)
	}
	if r, _, err := b.restoreTile(bkTile, third); err != nil || r.Unreadable != lacks {
		t.Errorf("the restore of such a one: %+v %v", r, err)
	}

	f.ns.putKV(bkTile, "dev", "events", "d", "dev-1")
	left("dev", nsMeta{State: nsPartial, Failed: "seed"})
	a, err := b.BackupDeploymentData(bkTile, "dev", false)
	if want := []string{bkTile + "'s deployment dev: " + lacks}; err != nil || !slices.Equal(a.Unreadable, want) {
		t.Errorf("dev's says %q %v, want %q", a.Unreadable, err, want)
	}
	left("dev", nsMeta{State: nsRestored})
	if a, err := b.BackupDeploymentData(bkTile, "dev", false); err != nil || len(a.Unreadable) > 0 {
		t.Errorf("dev's once it is whole again: %q %v", a.Unreadable, err)
	}
}

// A scheduled backup that fails is an alert until one works, or nobody has it
// scheduled any more: it was a line in the log alone.
func TestAFailedScheduledBackupIsAnAlert(t *testing.T) {
	f := sealFx(t)
	b := f.b
	sched := backupSchedule{Component: bkTile, Schedule: "@daily", Retention: 2}
	if err := b.cron.addBackup(sched); err != nil {
		t.Fatal(err)
	}
	fails := func(want int) {
		t.Helper()
		got := alertsOf(t, b, "backup-failed")
		if len(got) != want || want > 0 && got[0] != "apps/cal: The scheduled backup of apps/cal failed: archiving its data: archiver apps/archiver: bucket unreachable" {
			t.Errorf("alerts: %q", got)
		}
	}
	f.arch.fail = dataArchiveKey(bkTile)
	b.runScheduledBackup(sched)
	fails(1)
	f.arch.fail = ""
	b.runScheduledBackup(sched)
	fails(0)
	f.arch.fail = dataArchiveKey(bkTile)
	b.runScheduledBackup(sched)
	fails(1)
	b.cron.removeBackup(bkTile)
	fails(0)
}

func TestLostWords(t *testing.T) {
	part := func(name string, block, blocks int64) backup.LostPart {
		return backup.LostPart{Name: name, Block: block, Blocks: blocks}
	}
	for _, c := range []struct {
		parts          []backup.LostPart
		more           int
		words, persons string
	}{
		{},
		{parts: []backup.LostPart{part("data/sqlite/db/db.sqlite", 3, 1), part("data/sqlite/db/db.sqlite", 9, 3)},
			words: "db/db.sqlite, block 3; db/db.sqlite, blocks 9 to 11", persons: "a file in db"},
		{parts: []backup.LostPart{part("data/fs/files/photos/2026/", 0, 0), part("data/fs/files/shut", 0, 0), part("data/blob/pics/", 0, 0)},
			words: "files/photos/2026/; files/shut; pics/", persons: "a folder in files; a file in files; a folder in pics"},
		{parts: []backup.LostPart{part("data/fs/f/a\n\x1b[2Jb", 0, 1)}, words: "f/a??[2Jb, block 0", persons: "a file in f"},
		{parts: []backup.LostPart{part("data/fs/f/1", 0, 0), part("data/fs/f/2", 0, 0), part("data/fs/f/3", 0, 0), part("data/fs/f/4", 0, 0), part("data/fs/f/5", 0, 0), part("data/fs/f/6", 0, 0)},
			more: 10, words: "f/1; f/2; f/3; f/4; f/5; and 11 more", persons: "a file in f; and 10 more"},
	} {
		u := backup.Unreadable{Parts: c.parts, More: c.more}
		if got := lostWords(u, false); got != c.words {
			t.Errorf("%v: %q, want %q", c.parts, got, c.words)
		}
		if got := lostWords(u, true); got != c.persons {
			t.Errorf("%v, a person's: %q, want %q", c.parts, got, c.persons)
		}
	}
	if got := lostWords(backup.Unreadable{Parts: []backup.LostPart{part("data/kv/events/letters/", 0, 0)}}, true); got != "a value in events" {
		t.Errorf("a person's kv value: %q", got)
	}
	if long := lostWords(lostBlock("data/fs/f/"+strings.Repeat("x", 500)+"/the end"), false); len(long) > 230 || !strings.HasSuffix(long, "/the end, block 17") {
		t.Errorf("a long name: %q", long)
	}
}

// A kv value that doesn't decrypt is left out, and told. It ended main's dump:
// the backup said ok, and the archive held what sorts before it. A deployment's
// backup failed for good. While the vault is sealed no value decrypts, which is
// an error of the whole.
func TestAnUndecodableValueIsLeftOut(t *testing.T) {
	f := newActFx(t)
	for _, dep := range []string{util.MainDeployment, "dev"} {
		k := f.key(dep, "events")
		f.putKV(fxCalendar, dep, "events", "a", "fine")
		f.putKV(fxCalendar, dep, "events", "z", "fine too")
		db, err := f.b.kvDB(k, true)
		must(t, err)
		must(t, db.Update(func(tx *bolt.Tx) error {
			return tx.Bucket([]byte(k.Bucket)).Put([]byte("bad"), append([]byte{kvTagEnc}, "not a ciphertext"...))
		}))
		out, err := f.b.BackupDeploymentData(fxCalendar, dep, false)
		key, whose := archiveKey(fxCalendar, dep), deploymentOf(fxCalendar, dep)
		if dep == util.MainDeployment {
			key, whose = dataArchiveKey(fxCalendar), fxCalendar
		}
		if err != nil || !slices.Equal(out.Unreadable, []string{whose + ": events/bad"}) {
			t.Errorf("%s: the backup answers %+v %v", dep, out, err)
		}
		_, ms := f.arch.latest(t, key)
		if got := dataMembers(ms)[backup.KVName]; !strings.Contains(got, `"events":{"a":"ZmluZQ==","z":"ZmluZSB0b28="}`) {
			t.Errorf("%s: the archive has %s", dep, got)
		}
	}
	f.b.barrier.Seal()
	if _, err := f.b.dumpKV(map[string]resKeys{"events": f.key("dev", "events")}, func(_, key string) { t.Errorf("sealed: %s is left out", key) }); err == nil {
		t.Error("sealed: no error")
	}
}

// The restore of a whole tile brings back its deployments' data, too, and says
// what their archives lack: it said it of main's alone.
func TestARestoreSaysWhatADeploymentsArchiveLacks(t *testing.T) {
	f := sealFx(t)
	b := f.b
	f.plane.setPrimary(bkTile, "dev")
	f.ns.putKV(bkTile, "dev", "events", "a", "fine")
	db, err := b.kvDB(f.ns.keys(bkTile, "dev", "events"), true)
	must(t, err)
	must(t, db.Update(func(tx *bolt.Tx) error {
		return tx.Bucket([]byte(f.ns.keys(bkTile, "dev", "events").Bucket)).Put([]byte("bad"), append([]byte{kvTagEnc}, "not a ciphertext"...))
	}))
	if _, err := b.doBackup(bkTile); err != nil {
		t.Fatal(err)
	}
	w := zeroDataCall(t, b.apiRestore, "POST", "", `{"component":"`+bkTile+`"}`, auth.Principal{Owner: true})
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"restored":["dev"]`) || !strings.Contains(w.Body.String(), `"unreadable":"apps/cal's deployment dev: events/bad"`) {
		t.Errorf("the restore answers %d %s", w.Code, w.Body)
	}
}

// hasty is an archiver that stores and answers before it has read everything.
type hasty struct{ *memArchiver }

func (h hasty) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPut {
		r.Body = http.MaxBytesReader(nil, r.Body, 64<<10)
	}
	h.memArchiver.ServeHTTP(w, r)
}

// Whether an archive is whole is its writer's to say: the version of one that
// was cut short is deleted, whatever the archiver answered.
func TestACutArchiveIsNotKept(t *testing.T) {
	f := newActFx(t)
	f.put("dev", "files", map[string]string{"large": strings.Repeat("x", 1<<20)})
	key := archiveKey(fxCalendar, "dev")
	if _, err := f.b.BackupDeploymentData(fxCalendar, "dev", false); err != nil {
		t.Fatal(err)
	}
	f.b.ProxyHandler = hasty{f.arch}
	_, err := f.b.BackupDeploymentData(fxCalendar, "dev", false)
	if err == nil || !strings.Contains(err.Error(), "archiver apps/archiver answered before it had read the whole archive") {
		t.Errorf("the backup says %v", err)
	}
	if got := f.arch.versions(key); len(got) != 1 {
		t.Errorf("%v are kept, want the whole one alone", got)
	}
}

// An archiver that is down fails every tile's backup: that is one alert, not one
// for each. A sealed vault is none.
func TestManyFailedBackupsAreOneAlert(t *testing.T) {
	f := newActFx(t)
	why := fmt.Errorf("archiver apps/archiver: bucket unreachable")
	tiles := []string{fxCalendar, fxEmail, fxAgent, fxChat, fxShop, fxPlain}
	for _, tile := range tiles[:5] {
		f.b.scheduledBackupDone(tile, tile, why)
	}
	if got := alertsOf(t, f.b, "backup-failed"); len(got) != 5 {
		t.Errorf("five: %q", got)
	}
	f.b.scheduledBackupDone(tiles[5], tiles[5], why)
	want := []string{": 6 scheduled backups failed. One of them: The scheduled backup of apps/agent failed: archiver apps/archiver: bucket unreachable"}
	if got := alertsOf(t, f.b, "backup-failed"); !slices.Equal(got, want) {
		t.Errorf("six: %q, want %q", got, want)
	}
	for _, tile := range tiles {
		f.b.scheduledBackupDone(tile, tile, nil)
	}
	f.b.barrier.Seal()
	f.b.scheduledBackupDone(fxCalendar, fxCalendar, errVaultSealed)
	if got := alertsOf(t, f.b, "backup-failed"); len(got) != 0 {
		t.Errorf("sealed: %q", got)
	}
}

// The alerts of a tile that is deleted, or renamed, end with it.
func TestTheAlertsOfATileThatIsGone(t *testing.T) {
	f := sealFx(t)
	f.b.scheduledBackupDone(bkTile, bkTile, fmt.Errorf("no archiver"))
	f.b.scheduledBackupDone("apps/gone", "apps/gone", fmt.Errorf("no archiver"))
	if got := alertsOf(t, f.b, "backup-failed"); len(got) != 1 || !strings.HasPrefix(got[0], bkTile) {
		t.Errorf("alerts: %q", got)
	}
}

// A plain archive, one from before backups were sealed, can be cut short, and
// nothing says so before its end is read. That is done before what it replaces is
// emptied: all volumes are emptied together now, and the ones it hadn't come to
// kept their files before.
func TestACutPlainArchiveReplacesNothing(t *testing.T) {
	f := newActFx(t)
	var tar bytes.Buffer
	w := backup.NewWriter(&tar)
	must(t, w.Manifest(backup.Manifest{Schema: backup.SchemaDeployment, Component: fxCalendar, Deployment: "dev", Scope: fxCalendar, ScopeRoot: true, Resources: calVolumes, Includes: []string{"data"}}))
	must(t, w.File("data/fs/files/a.txt", 0o644, []byte("an old one")))
	must(t, w.File("data/sqlite/db/a.txt", 0o644, bytes.Repeat([]byte("x"), 10000)))
	f.arch.keys[archiveKey(fxCalendar, "dev")] = []memVersion{{"v900", tar.Bytes()[:tar.Len()-5000]}}
	_, _, err := f.b.RestoreDeploymentData(fxCalendar, "user:ana", restoreReqOf(fxCalendar, "dev"), allow, f.stop)
	wantErr(t, err, http.StatusConflict, "the archive can't be restored: unexpected EOF; nothing was restored")
	for name := range calVolumes {
		if got := f.files("dev", name); got != full("dev", name) {
			t.Errorf("dev's %s afterwards: %q", name, got)
		}
	}
}
