package broker

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/tiledelete"
	"github.com/xbin-dev/xbin/internal/util"
)

// fakeWipeClock is the wipe service's clock in tests: set by hand, its
// timers never fire (each test runs passes itself).
type fakeWipeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeWipeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeWipeClock) set(t time.Time) {
	c.mu.Lock()
	c.now = t
	c.mu.Unlock()
}

type neverTimer struct{ c chan time.Time }

func (t neverTimer) C() <-chan time.Time { return t.c }
func (t neverTimer) Stop() bool          { return true }

func (c *fakeWipeClock) NewTimer(time.Duration) WipeTimer { return neverTimer{make(chan time.Time)} }

// startedAt makes the broker's wipe service one that started at start, on
// clock (a fresh xbind's: its first pass marks what was overdue then).
func startedAt(b *Broker, clock *fakeWipeClock, start time.Time) {
	clock.set(start)
	wipeServices.Store(b, newWipeService(b, clock))
}

// noticeLog collects a broker's deleted-tile notices.
type noticeLog struct {
	mu       sync.Mutex
	sent     []TileNotice
	resolved []string
}

func (l *noticeLog) kinds(user string) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
	for _, n := range l.sent {
		if n.User == user {
			out = append(out, n.Kind)
		}
	}
	return out
}

func listen(b *Broker) *noticeLog {
	l := &noticeLog{}
	b.SetTileNotices(func(n TileNotice) {
		l.mu.Lock()
		l.sent = append(l.sent, n)
		l.mu.Unlock()
	}, func(user, tile, group string) {
		l.mu.Lock()
		l.resolved = append(l.resolved, user+" "+group)
		l.mu.Unlock()
	})
	return l
}

// wipeFiles are the volumes and kv files beyond main the wipe fixture adds:
// a deployment's and a person's partition's, each with its key.
func wipeFiles(tile string) map[string]string {
	es := escS(tile)
	return map[string]string{
		"data/resources-enc/.deployments/" + es + "/dev/fs/files/gocryptfs.conf":     "dev's key",
		"data/resources-enc/.deployments/" + es + "/dev/fs/files/QmFzZTY0":           "dev's cipher",
		"data/resources-enc/.deployments/" + es + "/dev/kv.db":                       "dev's kv",
		"data/resources-enc/.partitions/" + es + "/main/u-1/fs/files/gocryptfs.conf": "u-1's key",
		"data/resources-enc/.partitions/" + es + "/main/u-1/kv.db":                   "u-1's kv",
	}
}

// newWipeFx is the delete fixture with a deployment's and a partition's
// volume beside main's.
func newWipeFx(t *testing.T) *delFx {
	t.Helper()
	f := newDelFx(t)
	for _, tile := range []string{delTile, delTwin} {
		files := wipeFiles(tile)
		nsWrite(t, f.root, files)
		for _, dir := range []string{".xbin/resenc/" + util.ScopeKey(tile) + "/files", ".xbin/resenc/.deployments/" + escS(tile) + "/dev/fs/files"} {
			must(t, os.MkdirAll(filepath.Join(f.root, filepath.FromSlash(dir)), 0o700)) // its views' mountpoints, empty while unmounted
		}
		if tile == delTile {
			for k, v := range files {
				f.planted[k] = v
			}
		} else {
			for k, v := range files {
				f.twin[k] = v
			}
		}
	}
	return f
}

// deleteNow deletes delTile as an admin with its wipe asked at once: the
// wipe begins in the delete.
func (f *delFx) deleteNow() string {
	f.t.Helper()
	code, out := f.delete(f.admin(), `{"tile":"`+delTile+`","confirm":"`+delTile+`","wipe":"now","confirmWipe":"`+delTile+`"}`)
	if code != 200 || out["state"] != string(tiledelete.Wiping) {
		f.t.Fatalf("delete and wipe now: %d %v", code, out)
	}
	return out["id"].(string)
}

// tileTraces walks the workspace (a test may) for anything that names
// delTile — its path, its CompKey, TileKey, ScopeKey or scope's encoding —
// beside the area's log and the backup keys' tombstones, which say what
// was wiped.
func (f *delFx) tileTraces() []string {
	f.t.Helper()
	ck, tk, sk, es := util.CompKey(delTile), util.TileKey(delTile), util.ScopeKey(delTile), escS(delTile)
	var out []string
	_ = filepath.WalkDir(f.root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(f.root, p)
		rel = filepath.ToSlash(rel)
		switch rel {
		case tiledelete.Dir + "/" + tiledelete.LogFile, "data/vault/" + backupKeysDir + "/" + backupErasedFile:
			return nil
		}
		for _, seg := range strings.Split(rel, "/") {
			for _, k := range []string{ck, tk, sk, es} {
				if seg == k || strings.HasPrefix(seg, k+".") || strings.HasPrefix(seg, k+"+") {
					out = append(out, rel)
					return nil
				}
			}
		}
		if rel == delTile || strings.HasPrefix(rel, delTile+"/") || strings.HasPrefix(rel, tiledelete.Dir+"/d") || strings.HasPrefix(rel, tiledelete.XbinDir+"/d") {
			out = append(out, rel)
			return nil
		}
		if !d.IsDir() && d.Type().IsRegular() && rel != "data/kv.db" { // (data/kv.db's freed pages: said in the log's line, D352)
			if b, _ := os.ReadFile(p); strings.Contains(string(b), `"`+delTile+`"`) || strings.Contains(string(b), "res:"+delTile+"/") {
				out = append(out, rel+" (names it)")
			}
		}
		return nil
	})
	return out
}

// assertWiped: nothing of delTile is left anywhere xbind keeps state — no
// store the delete's registry names, nothing in the holding area — but the
// log's line and its keys' tombstones; its neighbour kept everything.
func (f *delFx) assertWiped(id string) {
	t := f.t
	t.Helper()
	if _, err := f.b.tdel().area.Load(id); err == nil {
		t.Error("the record is still there")
	}
	if left := f.tileTraces(); len(left) > 0 {
		t.Errorf("left of the wiped tile:\n  %s", strings.Join(left, "\n  "))
	}
	for rel, body := range f.twin {
		if f.read(rel) != body {
			t.Errorf("the neighbour lost %s", rel)
		}
	}
	if left := f.b.Reg.StoresUnder(delTile); len(left) > 0 {
		t.Errorf("stores under its names: %v", left)
	}
	if mv, kept := f.b.Reg.RuntimeStoresOf(delTile); len(mv)+len(kept) > 0 {
		t.Errorf("runtime stores: %v %v", mv, kept)
	}
	if left := f.b.pathLeftovers(delTile, "user:carol", "carol"); len(left) > 0 {
		t.Errorf("leftovers: %v", left)
	}
	if held := f.b.heldBackupKeys(); len(held) > 0 {
		t.Errorf("held backup keys: %v", held)
	}
	if _, err := f.b.backupKeys().lookup(delKeyID); err == nil || !strings.Contains(err.Error(), "erased") || !strings.Contains(err.Error(), id) {
		t.Errorf("its backup key opens, or doesn't say why not: %v", err)
	}
	var lines []tiledelete.LogLine
	for _, l := range strings.Split(f.read(tiledelete.Dir+"/"+tiledelete.LogFile), "\n") {
		var ll tiledelete.LogLine
		if json.Unmarshal([]byte(l), &ll) == nil && ll.Op == "wiped" && ll.ID == id {
			lines = append(lines, ll)
		}
	}
	if len(lines) != 1 {
		t.Fatalf("wiped lines in the log: %d", len(lines))
	}
	l := lines[0]
	words := strings.Join(l.Destroyed, "\n")
	if l.Deleted == nil || l.Deleted.Name() == "" || l.Tile != delTile || !strings.Contains(words, "backup key") ||
		!strings.Contains(words, "3 encrypted volume key") || !strings.Contains(words, "unlinked") || len(l.Shred) == 0 {
		t.Errorf("the log's line: %+v", l)
	}
}

// covers D352 — wipe now, end to end: the delete begins the wipe (a restore
// refused from then on); its run destroys the keys, then everything held;
// the record goes and one line says who deleted it, who wiped it and what
// was destroyed how; nothing of the tile is left in any store xbind keeps
// (a walk of the whole workspace), its archived backups don't open; a new
// tile at the path inherits nothing; its people are told.
func TestWipeNowEndToEnd(t *testing.T) {
	f := newWipeFx(t)
	heard := listen(f.b)
	id := f.deleteNow()
	if code, out := f.restore(f.admin(), id); code != 409 {
		t.Fatalf("a restore once the wipe began: %d %v", code, out)
	}
	held, _ := f.b.tdel().area.Load(id)
	tgt := f.b.targetOfRecord(held)
	var stores []string // the delete's registry: every store it held, at its place and in the area
	for _, s := range held.Journal {
		if s.Op == opMove && s.Done {
			stores = append(stores, s.From, s.To)
		}
	}
	if len(stores) < 60 {
		t.Fatalf("premise: %d held stores", len(stores))
	}
	if next := f.b.runWipe(context.Background(), id); !next.IsZero() {
		rec, _ := f.b.tdel().area.Load(id)
		t.Fatalf("the wipe didn't end: %+v", rec.Wipe)
	}
	f.assertWiped(id)
	for _, rel := range stores {
		if f.exists(rel) {
			t.Errorf("a store of the delete's registry is left: %s", rel)
		}
	}
	for _, fs := range deleteStores { // and none of the registry's stores of it, wherever it would be now
		for _, rel := range fs.paths(f.b, tgt) {
			t.Errorf("the registry's %s finds %s", fs.name, rel)
		}
	}
	for _, who := range []string{"admin", rootTokenInbox, "alice"} {
		if k := heard.kinds(who); len(k) != 1 || k[0] != "tile.wiped" {
			t.Errorf("%s was told %v", who, k)
		}
	}
	if len(heard.kinds("bob")) > 0 {
		t.Error("bob, no manager, was told")
	}
	// a new tile at the path: registered, inheriting nothing
	nsWrite(t, f.root, map[string]string{delTile + "/index.html": "<html>new</html>"})
	_ = f.b.Reg.Rescan()
	if _, ok := f.b.Reg.Component(delTile); !ok {
		t.Fatal("a new tile at the path isn't registered")
	}
	if left := f.b.Reg.StoresUnder(delTile); len(left) > 0 {
		t.Errorf("the new tile finds: %v", left)
	}
}

// covers D352 — the order, and a crash anywhere: killed after each step's
// journal write and after each step, then a restart: the keys are always
// gone before any data (never a moment with the tile's files removed and
// one of its keys left), the wipe goes forward (a restore is refused) and
// ends with nothing left and one log line.
func TestWipeKilledAtEveryStep(t *testing.T) {
	probe := newWipeFx(t)
	pid := probe.deleteNow()
	prec, _ := probe.b.tdel().area.Load(pid)
	steps := len(wipePlan(prec))
	if steps < 8 {
		t.Fatalf("premise: %d steps", steps)
	}
	for n := 0; n < steps; n++ {
		for _, phase := range []string{"begun", "done"} {
			t.Run(fmt.Sprintf("%d-%s-%s", n, wipePlan(prec)[n].op, phase), func(t *testing.T) {
				f := newWipeFx(t)
				id := f.deleteNow()
				testWipeCrash = func(m int, ph string) bool { return m == n && ph == phase }
				f.b.runWipe(context.Background(), id)
				testWipeCrash = nil
				rec, err := f.b.tdel().area.Load(id)
				if err != nil || rec.State != tiledelete.Wiping {
					t.Fatalf("after the kill: %v %v", rec, err)
				}
				hold := rec.Holds[0]
				sourceGone := !f.exists(tiledelete.TreeRel(hold, delTile+"/index.html"))
				keysLeft, _ := tiledelete.VolumeKeysLeft(f.root, rec)
				keyFile := f.exists(tiledelete.TreeRel(hold, "data/vault/"+backupKeysDir+"/"+delKeyID+".json"))
				if sourceGone && (len(keysLeft) > 0 || keyFile) {
					t.Fatalf("data removed while keys stay: %v %v", keysLeft, keyFile)
				}
				if rec.Wipe.KeysGone && (len(keysLeft) > 0 || keyFile) {
					t.Fatal("the record says the keys are gone, and they aren't")
				}
				f.restart()
				if code, _ := f.restore(f.admin(), id); code != 409 {
					t.Fatalf("a restore after the kill: %d", code)
				}
				f.b.wipePass(context.Background())
				f.assertWiped(id)
			})
		}
	}
}

// covers D352 — the schedule on the service's clock: nothing a day and an
// hour before; "wiped tomorrow" once inside the last day; wiped once due.
// A start that finds it overdue gives it 24 hours from the start, told at
// once (important), shown as grace; a restart inside the grace keeps it;
// wiped once the grace ends.
func TestWipeScheduleAndOverdueAtStart(t *testing.T) {
	t.Run("seven days", func(t *testing.T) {
		f := newWipeFx(t)
		heard := listen(f.b)
		code, out := f.delete(f.admin(), `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`)
		if code != 200 {
			t.Fatal(code)
		}
		id := out["id"].(string)
		rec, _ := f.b.tdel().area.Load(id)
		if !rec.WipeAt.Equal(rec.Committed.Add(7 * 24 * time.Hour)) {
			t.Fatalf("wipe at %v", rec.WipeAt)
		}
		if k := heard.kinds("alice"); len(k) != 1 || k[0] != "tile.deleted" {
			t.Errorf("at the delete alice heard %v", k)
		}
		clock := &fakeWipeClock{}
		startedAt(f.b, clock, rec.Committed.Add(time.Minute))
		clock.set(rec.WipeAt.Add(-25 * time.Hour))
		if wake := f.b.wipePass(context.Background()); !wake.Equal(rec.WipeAt.Add(-24 * time.Hour)) {
			t.Errorf("wakes at %v", wake)
		}
		clock.set(rec.WipeAt.Add(-23 * time.Hour))
		f.b.wipePass(context.Background())
		f.b.wipePass(context.Background())
		if k := heard.kinds("admin"); len(k) != 2 || k[1] != "tile.wipe-soon" {
			t.Errorf("a day before, the admin heard %v", k)
		}
		if got, err := f.b.tdel().area.Load(id); err != nil || got.State != tiledelete.Deleted {
			t.Fatal("wiped early")
		}
		clock.set(rec.WipeAt.Add(time.Second))
		f.b.wipePass(context.Background())
		f.assertWiped(id)
	})
	t.Run("overdue at a start", func(t *testing.T) {
		f := newWipeFx(t)
		heard := listen(f.b)
		code, out := f.delete(f.admin(), `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`)
		if code != 200 {
			t.Fatal(code)
		}
		id := out["id"].(string)
		rec, _ := f.b.tdel().area.Load(id)
		start := rec.WipeAt.Add(2 * time.Hour) // xbind was down when it fell due
		clock := &fakeWipeClock{}
		startedAt(f.b, clock, start)
		f.b.wipePass(context.Background())
		got, _ := f.b.tdel().area.Load(id)
		if got.State != tiledelete.Deleted || !got.OverdueSince.Equal(start) || !tiledelete.Due(got).Equal(start.Add(24*time.Hour)) {
			t.Fatalf("overdue at the start: %s %v %v", got.State, got.OverdueSince, tiledelete.Due(got))
		}
		if k := heard.kinds("alice"); len(k) != 2 || k[1] != "tile.wipe-grace" {
			t.Errorf("alice heard %v", k)
		}
		var imp bool
		for _, n := range heard.sent {
			imp = imp || n.Kind == "tile.wipe-grace" && n.Important
		}
		if !imp {
			t.Error("the grace's notice isn't important")
		}
		w := call(t, f.b.apiTileDeleted, f.admin(), "GET", "/tiles/deleted/"+id, "", map[string]string{"id": id})
		var v struct {
			Wipe struct {
				State        string
				At           time.Time
				OverdueSince time.Time
			}
		}
		_ = json.Unmarshal(w.Body.Bytes(), &v)
		if v.Wipe.State != "grace" || !v.Wipe.At.Equal(start.Add(24*time.Hour)) {
			t.Errorf("listed: %s", w.Body)
		}
		if alerts := f.b.deleteAlerts(true); len(alerts) != 1 || alerts[0].Kind != "tile-wipe" {
			t.Errorf("alerts: %+v", alerts)
		}
		clock.set(start.Add(23 * time.Hour))
		f.b.wipePass(context.Background())
		startedAt(f.b, clock, start.Add(23*time.Hour)) // a restart inside the grace
		f.b.wipePass(context.Background())
		if got, _ := f.b.tdel().area.Load(id); got == nil || !got.OverdueSince.Equal(start) {
			t.Fatalf("a restart inside the grace changed it: %+v", got)
		}
		if n := len(heard.kinds("alice")); n != 2 {
			t.Errorf("told again at a restart inside the grace: %v", heard.kinds("alice"))
		}
		clock.set(start.Add(24*time.Hour + time.Second))
		f.b.wipePass(context.Background())
		f.assertWiped(id)
	})
}

// covers D352 — who may wipe now or postpone: a workspace admin in their own
// session or the admin console they drive; never a recorded manager alone,
// someone else, a tile's frame or the workspace agent; the path typed; a
// postpone of 1..30 days moves the wipe later; neither once it began.
func TestWipeAndPostponeWhoMay(t *testing.T) {
	f := newWipeFx(t)
	code, out := f.delete(f.admin(), `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`)
	if code != 200 {
		t.Fatal(code)
	}
	id := out["id"].(string)
	alice, bob := principalFor(t, f.st, "alice"), principalFor(t, f.st, "bob")
	wipe := func(p auth.Principal, body string) (int, map[string]any) {
		w := call(t, f.b.apiTileWipe, p, "POST", "/tiles/deleted/"+id+"/wipe", body, map[string]string{"id": id})
		var o map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &o)
		return w.Code, o
	}
	postpone := func(p auth.Principal, days int) (int, map[string]any) {
		w := call(t, f.b.apiTilePostpone, p, "POST", "/tiles/deleted/"+id+"/postpone", fmt.Sprintf(`{"days":%d}`, days), map[string]string{"id": id})
		var o map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &o)
		return w.Code, o
	}
	confirm := `{"confirm":"` + delTile + `"}`
	for _, c := range []struct {
		name string
		p    auth.Principal
		want int
	}{
		{"alice, a recorded manager", alice, 403},
		{"bob", bob, 404},
		{"a tile's frame", auth.Principal{Component: "apps/y", Via: "frame", UserID: "admin", Gen: "s.x"}, 403},
		{"alice's workspace agent", auth.Principal{UserID: "alice", User: alice.User, Access: alice.Access, Via: "delegate", Agent: "xbin/wsagent"}, 403},
		{"view-as", auth.Principal{UserID: "admin", User: f.admin().User, Access: f.admin().Access, Impersonator: "owner"}, 403},
	} {
		if code, o := wipe(c.p, confirm); code != c.want {
			t.Errorf("wipe by %s: %d %v", c.name, code, o)
		}
		if code, _ := postpone(c.p, 3); code != c.want {
			t.Errorf("postpone by %s: %d", c.name, code)
		}
	}
	if code, o := wipe(f.admin(), `{"confirm":"apps/other"}`); code != 409 || o["confirm"] != delTile {
		t.Errorf("a wrong confirmation: %d %v", code, o)
	}
	for _, d := range []int{0, 31} {
		if code, _ := postpone(f.admin(), d); code != 400 {
			t.Errorf("postpone by %d days: %d", d, code)
		}
	}
	before, _ := f.b.tdel().area.Load(id)
	if code, o := postpone(f.admin(), 3); code != 200 {
		t.Fatalf("postpone: %d %v", code, o)
	}
	after, _ := f.b.tdel().area.Load(id)
	if !after.WipeAt.Equal(before.WipeAt.Add(72*time.Hour)) || len(after.Postponed) != 1 || after.Postponed[0].By.User != "admin" {
		t.Errorf("postponed: %v → %v %+v", before.WipeAt, after.WipeAt, after.Postponed)
	}
	if code, o := wipe(f.admin(), confirm); code != 202 || o["state"] != string(tiledelete.Wiping) {
		t.Fatalf("wipe now: %d %v", code, o)
	}
	if code, o := wipe(f.admin(), confirm); code != 409 || o["state"] != string(tiledelete.Wiping) {
		t.Errorf("wipe now again: %d %v", code, o)
	}
	if code, _ := postpone(f.admin(), 3); code != 409 {
		t.Errorf("postpone once the wipe began: %d", code)
	}
}

// covers D352 — a restore racing a wipe now: exactly one wins, whole — the
// tile stands with nothing wiped, or the record is wiping and the restore
// is refused.
func TestRestoreRacesWipe(t *testing.T) {
	for i := range 6 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			f := newWipeFx(t)
			code, out := f.delete(f.admin(), `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`)
			if code != 200 {
				t.Fatal(code)
			}
			id := out["id"].(string)
			var wg sync.WaitGroup
			var mu sync.Mutex
			restored, wiped := 0, 0
			for j := range 8 {
				wg.Add(1)
				go func() {
					defer wg.Done()
					if j%2 == 0 {
						if code, _ := f.restore(f.admin(), id); code == 200 {
							mu.Lock()
							restored++
							mu.Unlock()
						}
						return
					}
					w := call(t, f.b.apiTileWipe, f.admin(), "POST", "/tiles/deleted/"+id+"/wipe", `{"confirm":"`+delTile+`"}`, map[string]string{"id": id})
					if w.Code == 202 {
						mu.Lock()
						wiped++
						mu.Unlock()
					}
				}()
			}
			wg.Wait()
			if restored+wiped != 1 {
				t.Fatalf("restored %d, wipes begun %d", restored, wiped)
			}
			if restored == 1 {
				for rel, body := range f.planted {
					if f.read(rel) != body {
						t.Errorf("not back whole: %s", rel)
					}
				}
				return
			}
			f.b.runWipe(context.Background(), id)
			f.assertWiped(id)
		})
	}
}

// covers D352 — a step that fails leaves the record failed with the reason,
// said (an alert, an important waiting notice, once), and tried again with
// backoff; once it ends its waiting notices are resolved.
func TestWipeFailureRetries(t *testing.T) {
	f := newWipeFx(t)
	heard := listen(f.b)
	clock := &fakeWipeClock{}
	startedAt(f.b, clock, time.Now().UTC())
	id := f.deleteNow()
	rec, _ := f.b.tdel().area.Load(id)
	// a directory where its backup key's file is: the key step can't finish
	in := filepath.Join(f.root, filepath.FromSlash(tiledelete.TreeRel(rec.Holds[0], "data/vault/"+backupKeysDir+"/"+delKeyID+".json")))
	must(t, os.Remove(in))
	must(t, os.Mkdir(in, 0o700))
	f.b.wipePass(context.Background())
	got, _ := f.b.tdel().area.Load(id)
	if tiledelete.WipeState(got) != tiledelete.WipeFailed || got.Wipe.Failures != 1 || !got.Wipe.NextTry.Equal(clock.Now().Add(time.Minute)) ||
		!strings.Contains(got.Wipe.Error, "backup-keys") {
		t.Fatalf("after a failure: %+v", got.Wipe)
	}
	if alerts := f.b.deleteAlerts(true); len(alerts) != 1 || alerts[0].Level != "crit" {
		t.Errorf("alerts: %+v", alerts)
	}
	var failed TileNotice
	for _, n := range heard.sent {
		if n.Kind == "tile.wipe-failed" && n.User == "admin" {
			failed = n
		}
	}
	if !failed.Important || !failed.Needs {
		t.Errorf("the failure's notice: %+v", failed)
	}
	f.b.wipePass(context.Background()) // before its next try: nothing
	if got, _ := f.b.tdel().area.Load(id); got.Wipe.Failures != 1 {
		t.Fatal("tried before its time")
	}
	clock.set(clock.Now().Add(2 * time.Minute))
	f.b.wipePass(context.Background()) // fails again: backoff grows, not told again
	got, _ = f.b.tdel().area.Load(id)
	if got.Wipe.Failures != 2 || !got.Wipe.NextTry.Equal(clock.Now().Add(5*time.Minute)) {
		t.Fatalf("second failure: %+v", got.Wipe)
	}
	must(t, os.Remove(in))
	clock.set(clock.Now().Add(6 * time.Minute))
	f.b.wipePass(context.Background())
	f.assertWiped(id)
	n := 0
	for _, k := range heard.kinds("admin") {
		if k == "tile.wipe-failed" {
			n++
		}
	}
	if n != 1 || len(heard.resolved) == 0 {
		t.Errorf("failures told %d times; resolved %v", n, heard.resolved)
	}
}

// covers D352 — a record that names another record's holding root, or a
// path outside the area, is never wiped (refused before anything, said):
// the other record and the path keep everything.
func TestWipeRefusesARecordNamingOthers(t *testing.T) {
	f := newWipeFx(t)
	code, out := f.delete(f.admin(), `{"tile":"`+delTile+`","confirm":"`+delTile+`"}`)
	if code != 200 {
		t.Fatal(code)
	}
	id := out["id"].(string)
	code, out = f.delete(f.admin(), `{"tile":"`+delTwin+`","confirm":"`+delTwin+`"}`)
	if code != 200 {
		t.Fatal(code)
	}
	other := out["id"].(string)
	before := wsSnapshot(t, f.root)
	for _, holds := range [][]string{{tiledelete.HoldRel(tiledelete.Dir, other)}, {tiledelete.HoldRel(tiledelete.Dir, id), tiledelete.HoldRel(tiledelete.XbinDir, other)},
		{"apps/y"}, {tiledelete.HoldRel(tiledelete.Dir, id), "data"}} {
		_, err := f.b.tdel().area.Transition(id, []tiledelete.State{tiledelete.Deleted}, func(r *tiledelete.Record) error {
			r.Holds = holds
			return nil
		})
		must(t, err)
		w := call(t, f.b.apiTileWipe, f.admin(), "POST", "/tiles/deleted/"+id+"/wipe", `{"confirm":"`+delTile+`"}`, map[string]string{"id": id})
		if w.Code < 400 {
			t.Errorf("holds %v: the wipe began: %d %s", holds, w.Code, w.Body)
		}
		f.b.wipePass(context.Background())
	}
	var diff []string
	for _, d := range snapshotDiff(before, wsSnapshot(t, f.root)) {
		if !strings.Contains(d, tiledelete.Dir+"/"+id+"/"+tiledelete.RecordFile) {
			diff = append(diff, d)
		}
	}
	if len(diff) > 0 {
		t.Errorf("changed:\n  %s", strings.Join(diff, "\n  "))
	}
	if alerts := f.b.deleteAlerts(true); len(alerts) == 0 {
		t.Error("not said")
	}
}
