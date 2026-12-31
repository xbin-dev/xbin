package broker

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/resenc"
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

// logged runs do and answers what it wrote into xbind's log.
func logged(t *testing.T, do func()) string {
	t.Helper()
	var b bytes.Buffer
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&b, nil)))
	defer slog.SetDefault(was)
	do()
	return b.String()
}

// A file of an encrypted volume that can't be read is told to the admins with
// the tile, the resource and its name, once, until it is dismissed; what SQLite
// or gocryptfs has put right is in the log only. In a person's volume no file
// is named, neither in the alert nor in the log.
func TestUnreadableFileAlert(t *testing.T) {
	b := testBroker(t)
	id := nsID{scope: "apps/calendar", dep: "main", pkey: "u-0123456789abcdef0123456789abcdef"}
	if err := b.notePartitionNS(id, nsPartition{User: "ada", UID: "0123456789abcdef0123456789abcdef"}); err != nil {
		t.Fatal(err)
	}
	ns, err := id.keys()
	if err != nil {
		t.Fatal(err)
	}
	root := auth.Principal{Owner: true}
	for _, c := range []struct {
		e    resenc.Event
		tile string
		text string // "": no alert
		log  string // is in the log
	}{
		{resenc.Event{ScopeKey: "apps~calendar", Kind: "up", Pid: 7}, "", "", ""},
		{resenc.Event{ScopeKey: "apps~calendar", Kind: resenc.Unreadable, Path: "db.sqlite", Block: 3}, "apps/calendar",
			"A file of apps/calendar can't be read: db/db.sqlite. A database may be whole all the same.", "of=apps/calendar file=db/db.sqlite block=3"},
		{resenc.Event{ScopeKey: "apps~calendar", Kind: resenc.Unreadable, Path: "db.sqlite", Block: 9}, "", "", "block=9"}, // told already
		{resenc.Event{ScopeKey: "apps~calendar", Kind: resenc.Unreadable, Path: "data/2026/"}, "apps/calendar",
			"A folder of apps/calendar can't be read: db/data/2026/", "db/data/2026/"},
		{resenc.Event{ScopeKey: ".deployments/apps~calendar/dev/fs", Kind: resenc.Unreadable, Path: "x"}, "apps/calendar",
			"A file of apps/calendar's deployment dev can't be read: db/x. A database may be whole all the same.", "db/x"},
		{resenc.Event{ScopeKey: "workspace", Kind: resenc.Unreadable, Path: "x\ny\u202e" + strings.Repeat("z", 300)}, "",
			"A file of the workspace can't be read: db/…" + strings.Repeat("z", 200) + ". A database may be whole all the same.", "the workspace"},
		{resenc.Event{ScopeKey: "workspace", Kind: resenc.Unreadable, Path: "x\ny\u202e"}, "",
			"A file of the workspace can't be read: db/x?y?. A database may be whole all the same.", "db/x?y?"},
		{resenc.Event{ScopeKey: ns.DirKey, Kind: resenc.Unreadable, Path: "her diary.txt"}, "apps/calendar",
			"A file in apps/calendar's user:ada partition can't be read (resource db). A database may be whole all the same.", "user:ada"},
		{resenc.Event{ScopeKey: ns.DirKey, Kind: resenc.Unreadable, Path: "her letters.txt"}, "", "", "user:ada"}, // it would say the same
		{resenc.Event{ScopeKey: ns.DirKey, Kind: "empty", Path: "her diary.db"}, "", "", "SQLite puts it right"},
		// whose it is can't be said: it could be a person's
		{resenc.Event{ScopeKey: "apps~gone", Kind: resenc.Unreadable, Path: "her diary.txt"}, "",
			"A file in apps~gone can't be read (resource db). A database may be whole all the same.", "of=apps~gone file=db"},
		{resenc.Event{Kind: resenc.Unreadable, Path: "her diary.txt"}, "",
			"A file in a deleted tile can't be read (resource db). A database may be whole all the same.", "a deleted tile"},
		{resenc.Event{ScopeKey: "apps~calendar", Kind: "empty", Path: "x-journal"}, "", "", "db/x-journal"},
		{resenc.Event{ScopeKey: "apps~calendar", Kind: "mended", Path: "data/"}, "", "", "db/data/"},
		{resenc.Event{ScopeKey: "apps~calendar", Kind: "cut", Path: "x-wal", Block: 5}, "", "", "file=db/x-wal block=5"},
		{resenc.Event{ScopeKey: "apps~calendar", Kind: "left", Path: "x-wal"}, "", "", "the database may refuse to open"},
		{resenc.Event{ScopeKey: ns.DirKey, Kind: "cut", Path: "her diary.db-wal"}, "", "", "what was synced is there"},
		{resenc.Event{ScopeKey: "apps~calendar", Kind: "unprotected"}, "", "", "file=db block=0"},
		{resenc.Event{ScopeKey: "apps~calendar", Kind: "unprotected", Path: "x-wal"}, "", "", "no undo log"},
		{resenc.Event{ScopeKey: "apps~calendar", Kind: "turned", Path: "y"}, "", "", "its gocryptfs says: turned"},
	} {
		before := len(unreadables(t, b, root))
		c.e.Name = "db"
		log := logged(t, func() { b.volumeEvent(c.e) })
		if !strings.Contains(log, c.log) || c.log == "" && log != "" {
			t.Errorf("%+v: the log has %q, want %q in it", c.e, log, c.log)
		}
		as := unreadables(t, b, root)
		for _, a := range as {
			if strings.Contains(a.Message, "diary") {
				t.Errorf("an alert names a person's file: %s", a.Message)
			}
		}
		if strings.Contains(log, "diary") || strings.Contains(log, "letters") {
			t.Errorf("the log names a person's file: %s", log)
		}
		switch {
		case c.text == "" && len(as) != before:
			t.Errorf("%+v made an alert: %+v", c.e, as[len(as)-1])
		case c.text != "" && len(as) != before+1:
			t.Errorf("%+v made %d alerts", c.e, len(as)-before)
		case c.text != "":
			if a := as[len(as)-1]; a.Message != c.text || a.Tile != c.tile || a.Level != "warn" || a.System {
				t.Errorf("%+v: the alert is\n  %+v\nwant\n  %s (tile %q)", c.e, a, c.text, c.tile)
			}
		}
	}
}

// Who sees the alert and who can dismiss it: admins, and the shell one of them
// drives. One of several, or all.
func TestUnreadableFileDismissed(t *testing.T) {
	fx := limitsFixture(t)
	ps := fx.principals()
	told := func(n int) {
		for i := range n {
			fx.b.volumeEvent(resenc.Event{ScopeKey: "workspace", Name: "db", Kind: resenc.Unreadable, Path: fmt.Sprint("f", i)})
		}
	}
	told(2)
	for who, sees := range map[string]bool{"root": true, "root2": true, "consoleA": true, "shellA": true,
		"shellC": false, "carol": false, "frame": false, "instance": false, "viewAs": false} {
		as := unreadables(t, fx.b, ps[who])
		if (len(as) == 2) != sees || !sees && len(as) != 0 {
			t.Errorf("%s sees %d of 2 alerts", who, len(as))
		}
		w := call(t, fx.b.apiUnreadableDismiss, ps[who], "POST", unreadableDismiss+"?id=99", "", nil)
		if (w.Code == 200) != sees {
			t.Errorf("%s dismisses: %d %s", who, w.Code, w.Body)
		}
	}
	dismiss := func(route string) (n int) {
		t.Helper()
		w := call(t, fx.b.apiUnreadableDismiss, ps["shellA"], "POST", route, "", nil)
		var out struct{ Dismissed int }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("%s: %d %s", route, w.Code, w.Body)
		}
		return out.Dismissed
	}
	as := unreadables(t, fx.b, ps["root"])
	if n := dismiss(as[0].Dismiss); n != 1 {
		t.Errorf("dismissing the first: %d", n)
	}
	if left := unreadables(t, fx.b, ps["root"]); len(left) != 1 || left[0].Message != as[1].Message {
		t.Errorf("left after the first was dismissed: %+v", left)
	}
	told(2) // the same files again
	if left := unreadables(t, fx.b, ps["root"]); len(left) != 1 {
		t.Errorf("a file that was dismissed is told again: %+v", left)
	}
	// a disk that dies: the first few by name, the others counted, and no end of memory
	told(3 * mostUnreadable)
	as = unreadables(t, fx.b, ps["root"])
	if last := as[len(as)-1]; len(as) != mostUnreadableShown+1 || !strings.HasPrefix(last.Message, "989 more files") {
		t.Errorf("%d alerts, the last %q", len(as), last.Message)
	}
	if n := dismiss(as[len(as)-1].Dismiss); n != mostUnreadable-1 {
		t.Errorf("dismissing all: %d", n)
	}
	if left := unreadables(t, fx.b, ps["root"]); len(left) != 0 {
		t.Errorf("left after all were dismissed: %d", len(left))
	}
}
