package broker

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/users"
	"github.com/xbin-dev/xbin/internal/util"
)

// unreadables is what p sees of files that can't be read.
func unreadables(t *testing.T, b *Broker, p auth.Principal) (as []Alert) {
	t.Helper()
	for _, a := range alertsFor(t, b, p) {
		if a.Kind == unreadableKind {
			as = append(as, a)
		}
	}
	return as
}

// logged has what is logged from now on.
func logged(t *testing.T) *bytes.Buffer {
	t.Helper()
	var log bytes.Buffer
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(was) })
	return &log
}

// A file of an encrypted volume that can't be read is told to the admins with
// the tile, the resource and its name; what SQLite or gocryptfs has put right is
// in the log only. In a person's volume no file is named, neither in the alert
// nor in the log. Each file is told once.
func TestUnreadableFileAlert(t *testing.T) {
	const whole = " A database may be whole all the same."
	const ada = "u-0123456789abcdef0123456789abcdef"
	partition := func(dep string) string { return ".partitions/apps~calendar/" + dep + "/" + ada + "/fs" }
	lost := func(paths ...string) (es []resenc.Event) {
		for _, p := range paths {
			es = append(es, resenc.Event{Kind: resenc.Unreadable, Path: p, Block: 3})
		}
		return es
	}
	for _, c := range []struct {
		volume    string // its directory key
		say       []resenc.Event
		text      string // "": no alert
		tile, dep string
		log       []string // what its lines have
	}{
		{"apps~calendar", []resenc.Event{{Kind: "up", Pid: 7}}, "", "", "", nil},
		{"apps~calendar", lost("db.sqlite", "db.sqlite"), "A file of apps/calendar can't be read: db/db.sqlite." + whole, "apps/calendar", "",
			[]string{`a file can't be read" of=apps/calendar file=db/db.sqlite block=3`}},
		{"apps~calendar", lost("b", "a/", "c", "d", "a/", "e"), "5 files of apps/calendar can't be read: db/b, db/a/, db/c, 2 more in xbind's log." + whole, "apps/calendar", "",
			[]string{"file=db/b", "file=db/a/", "file=db/c", "file=db/d", "file=db/e"}},
		{"apps~calendar", lost("data/2026/"), "A folder of apps/calendar can't be read: db/data/2026/.", "apps/calendar", "", []string{"db/data/2026/"}},
		{"apps~calendar", lost("/"), "A folder of apps/calendar can't be read: db/.", "apps/calendar", "", []string{"file=db/ "}},
		{".deployments/apps~calendar/dev/fs", lost("x"), "A file of apps/calendar's deployment dev can't be read: db/x." + whole, "apps/calendar", "dev", []string{"db/x"}},
		{"workspace", lost("x\ny\u202e" + strings.Repeat("z", 300)), "A file of the workspace can't be read: db/…" + strings.Repeat("z", 200) + "." + whole, "", "", []string{"the workspace"}},
		{"workspace", lost("x\ny\u202e\x1b[2J"), "A file of the workspace can't be read: db/x?y??[2J." + whole, "", "", []string{"db/x?y??[2J"}},
		{partition("main"), lost("her diary.txt"), "A file of apps/calendar's user:ada partition can't be read (resource db)." + whole, "apps/calendar", "", []string{"user:ada"}},
		{partition("main"), lost("her diary.txt", "her letters/", "her diary.txt"), "2 files of apps/calendar's user:ada partition can't be read (resource db)." + whole, "apps/calendar", "",
			[]string{"file=db block=3", "file=db block=3"}},
		{partition("main"), lost("her letters/"), "A folder of apps/calendar's user:ada partition can't be read (resource db).", "apps/calendar", "", []string{"file=db"}},
		{partition("dev"), lost("her diary.txt"), "A file of apps/calendar's " + ada + " partition in deployment dev can't be read (resource db)." + whole, "apps/calendar", "dev", []string{"file=db"}},
		{partition("main"), []resenc.Event{{Kind: "empty", Path: "her diary.db"}}, "", "", "", []string{"SQLite puts it right"}},
		// whose it is can't be said: it could be a person's
		{"apps~gone", lost("her diary.txt"), "A file of apps~gone can't be read (resource db)." + whole, "", "", []string{"of=apps~gone file=db"}},
		{"apps~calendar", []resenc.Event{{Kind: "empty", Path: "x-journal"}, {Kind: "mended", Path: "x/"}, {Kind: "mended", Path: "x/"}, {Kind: "turned", Path: "y"}, {Kind: "turned"}}, "", "", "",
			[]string{"SQLite puts it right", "is whole again", "is whole again", `its gocryptfs says: turned" of=apps/calendar file=db/y`, `its gocryptfs says: turned" of=apps/calendar file=db block`}},
		{"apps~calendar", []resenc.Event{{Kind: "cut", Path: "x-wal", Block: 5}, {Kind: "left", Path: "x-wal"}, {Kind: "left"}, {Kind: "unprotected"}, {Kind: "unprotected", Path: "x-wal"}, {Kind: "full", Path: "notes", Block: 7}}, "", "", "",
			[]string{"file=db/x-wal block=5", "the database may refuse to open", "until the volume is mounted again", "file=db block=0", "no undo log", `before xbind is stopped" of=apps/calendar file=db/notes block=7`}},
		{partition("main"), []resenc.Event{{Kind: "cut", Path: "her diary.db-wal"}}, "", "", "", []string{"what was synced is there"}},
	} {
		b := testBroker(t)
		if err := b.notePartitionNS(nsID{scope: "apps/calendar", dep: "main", pkey: ada}, nsPartition{User: "ada", UID: strings.TrimPrefix(ada, "u-")}); err != nil {
			t.Fatal(err)
		}
		log := logged(t)
		for _, e := range c.say {
			e.ScopeKey, e.Name = c.volume, "db"
			b.volumeEvent(e)
		}
		lines := strings.SplitAfter(log.String(), "\n")
		lines = lines[:len(lines)-1]
		if len(lines) != len(c.log) {
			t.Errorf("%s, %+v: %d lines in the log, want %d:\n%s", c.volume, c.say, len(lines), len(c.log), log)
		}
		for i, want := range c.log[:min(len(lines), len(c.log))] {
			if !strings.Contains(lines[i], want) {
				t.Errorf("%s, %+v: the log has %q, want %q in it", c.volume, c.say, lines[i], want)
			}
		}
		as := unreadables(t, b, auth.Principal{Owner: true})
		if c.text == "" {
			if len(as) != 0 {
				t.Errorf("%s, %+v made an alert: %+v", c.volume, c.say, as)
			}
			continue
		}
		if len(as) != 1 || as[0].Message != c.text || as[0].Tile != c.tile || as[0].Deployment != c.dep || as[0].Level != "warn" || as[0].System {
			t.Errorf("%s, %+v: the alerts are\n  %+v\nwant\n  %s (tile %q, deployment %q)", c.volume, c.say, as, c.text, c.tile, c.dep)
		}
		if !strings.HasPrefix(c.volume, "apps~calendar") && strings.Contains(log.String()+fmt.Sprint(as), "her ") {
			t.Errorf("a person's file is named: %s%+v", log, as)
		}
	}
}

// A volume that has lost thousands of files hides no other one. What an admin
// dismisses is what the alert had.
func TestUnreadableFilesHideNoOthers(t *testing.T) {
	b := testBroker(t)
	root := auth.Principal{Owner: true}
	say := func(dirKey string, n int) (lines int) {
		log := logged(t)
		for i := range n {
			b.volumeEvent(resenc.Event{ScopeKey: dirKey, Name: "db", Kind: resenc.Unreadable, Path: fmt.Sprint("f", i)})
		}
		return strings.Count(log.String(), "\n")
	}
	want := func(texts ...string) (as []Alert) {
		t.Helper()
		as = unreadables(t, b, root)
		for i := range max(len(as), len(texts)) {
			if i >= len(as) || i >= len(texts) || !strings.HasPrefix(as[i].Message, texts[i]) {
				t.Fatalf("the alerts are %+v, want %q", as, texts)
			}
		}
		return as
	}
	dismiss := func(a Alert) (n int) {
		t.Helper()
		var out struct{ Dismissed int }
		w := call(t, b.apiUnreadableDismiss, root, "POST", a.Dismiss, "", nil)
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("%s: %d %s", a.Dismiss, w.Code, w.Body)
		}
		return out.Dismissed
	}
	if n := say("workspace", 3*mostTold) + say("workspace", 3*mostTold); n != mostTold {
		t.Errorf("%d lines in the log for files that can't be read, want %d at most", n, mostTold)
	}
	a := want("At least 1000 files of the workspace can't be read: db/f0, db/f1, db/f2, 997 more in xbind's log.")[0]
	if n := dismiss(a); n != mostTold {
		t.Errorf("dismissed %d", n)
	}
	say("workspace", 3*mostTold) // the same files again
	want()
	say("apps~calendar", 2)
	a = want("2 files of apps/calendar can't be read: db/f0, db/f1.")[0]
	say("apps~calendar", 3) // one more, after somebody has read that
	if n := dismiss(a); n != 2 {
		t.Errorf("dismissed %d of the two files that the alert had", n)
	}
	want("A file of apps/calendar can't be read: db/f2.")
	for i := range mostShown + 5 {
		say(fmt.Sprintf("apps~x%02d", i), 1)
	}
	as := unreadables(t, b, root)
	if last := as[len(as)-1]; len(as) != mostShown+1 || last.Message != "Files of 6 more volumes can't be read. xbind's log names them." {
		t.Errorf("%d alerts, the last %q", len(as), last.Message)
	}
	if n := dismiss(as[len(as)-1]); n != mostShown+6 {
		t.Errorf("dismissing all: %d", n)
	}
	want()
}

// Who sees the alert and who can dismiss it: admins, and the shell one of them
// drives.
func TestUnreadableFileDismissed(t *testing.T) {
	fx := limitsFixture(t)
	ps := fx.principals()
	fx.b.volumeEvent(resenc.Event{ScopeKey: "workspace", Name: "db", Kind: resenc.Unreadable, Path: "f"})
	for who, sees := range map[string]bool{"root": true, "root2": true, "consoleA": true, "shellA": true,
		"shellC": false, "carol": false, "frame": false, "instance": false, "viewAs": false} {
		if as := unreadables(t, fx.b, ps[who]); len(as) != map[bool]int{true: 1}[sees] {
			t.Errorf("%s sees %d of 1 alert", who, len(as))
		}
		w := call(t, fx.b.apiUnreadableDismiss, ps[who], "POST", unreadableDismiss+"?volume=another/db", "", nil)
		if (w.Code == 200) != sees {
			t.Errorf("%s dismisses: %d %s", who, w.Code, w.Body)
		}
	}
	as := unreadables(t, fx.b, ps["shellA"])
	if w := call(t, fx.b.apiUnreadableDismiss, ps["shellA"], "POST", as[0].Dismiss, "", nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"dismissed":1`) {
		t.Errorf("%s: %d %s", as[0].Dismiss, w.Code, w.Body)
	}
	if left := unreadables(t, fx.b, ps["root"]); len(left) != 0 {
		t.Errorf("left after it was dismissed: %+v", left)
	}
}

// A volume that can't be mounted is an alert for the admins, with whose it is and
// why, until a mount of it works or it is gone. One cause is one row, whoever
// needs the volumes; of a person's it says whose and which resource.
func TestAVolumeThatCantBeMountedIsAnAlert(t *testing.T) {
	b, plane, k := volumeFx(t)
	plane.set(t, b, fxCalendar, util.MainDeployment, map[string]string{util.MainDeployment: "", "dev": ""})
	admin := auth.Principal{Owner: true}
	rows := func(p auth.Principal) (as []Alert) {
		for _, a := range alertsFor(t, b, p) {
			if a.Kind == unmountableKind {
				as = append(as, a)
			}
		}
		return as
	}
	refuse := func(why func(v resenc.View) string) {
		k.Fail = func(v resenc.View) error {
			if w := why(v); w != "" {
				return errors.New(w)
			}
			return nil
		}
	}
	use := func(dep, pkey, name string) {
		t.Helper()
		key, err := b.resKeysIn(resTarget{Scope: fxCalendar, Name: name}, dep, pkey)
		if err != nil {
			t.Fatal(err)
		}
		if h, err := b.actVolume("the test", key, fxCalendar, "filesystem", false); err == nil {
			h.Release()
		}
	}
	lost := func(v resenc.View) string { // as leftover.go says it, of one volume
		if v.Name == "db" {
			return "the volume at " + v.Cipher + " has lost its key,\n  gocryptfs.conf"
		}
		return ""
	}
	refuse(lost)
	use("main", "", "db")
	use("main", "", "files")
	want := []Alert{{Level: "warn", Kind: unmountableKind, Tile: fxCalendar,
		Message: "apps/calendar's db couldn't be mounted when last needed: the volume at data/resources-enc/apps~calendar/db has lost its key, gocryptfs.conf"}}
	if got := rows(admin); !reflect.DeepEqual(got, want) {
		t.Errorf("the alerts are %+v, want %+v", got, want)
	}
	if got := rows(auth.Principal{User: &users.User{ID: "ada", Role: users.RoleUser}}); len(got) != 0 {
		t.Errorf("somebody who is no admin sees %+v", got)
	}
	refuse(func(resenc.View) string { return "" })
	b.resenc.SetClock(func() time.Time { return time.Now().Add(time.Minute) }) // (a failure stands five seconds)
	if use("main", "", "db"); len(rows(admin)) != 0 {
		t.Errorf("once it was mounted: %+v", rows(admin))
	}

	// the server allows no more mounts: one row for all, and the first few by name
	b.resenc.CloseIdle(time.Now().Add(24 * time.Hour))
	refuse(func(resenc.View) string {
		return "fusermount3: too many FUSE filesystems mounted; mount_max=N can be set in /etc/fuse.conf"
	})
	ada := util.PartitionKey("ada", "uid-ada")
	if err := b.notePartitionNS(nsID{scope: fxCalendar, dep: "main", pkey: ada}, nsPartition{User: "ada", UID: "uid-ada"}); err != nil {
		t.Fatal(err)
	}
	use("main", "", "db")
	use("dev", "", "files")
	use("main", ada, "files")
	got := rows(admin)
	if len(got) != 1 || got[0].Tile != "" || !strings.HasPrefix(got[0].Message, "files of apps/calendar's deployment dev; files of apps/calendar's user:ada partition; apps/calendar's db couldn't be mounted when last needed: fusermount3: too many") ||
		!strings.Contains(got[0].Message, "set `mount_max = ") {
		t.Errorf("at the server's limit: %+v", got)
	}
	// what an act has emptied is no volume any more
	if err := b.wipe(nsOf(fxCalendar, "dev"), "a reset"); err != nil {
		t.Fatal(err)
	}
	if got := rows(admin); len(got) != 1 || strings.Contains(got[0].Message, "deployment dev") {
		t.Errorf("after dev's reset: %+v", got)
	}
	// nor is one that its tile doesn't declare any more: nobody will need it
	nsWrite(t, b.Reg.Root, map[string]string{fxCalendar + "/scope.json": `{"resources":{"files":{"type":"filesystem"}}}`})
	if err := b.Reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	if got := rows(admin); len(got) != 1 || !strings.HasPrefix(got[0].Message, "files of apps/calendar's user:ada partition couldn't be mounted") {
		t.Errorf("without db in scope.json: %+v", got)
	}
}
