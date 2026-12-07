package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// bx import (D288–D290) against a recording xbind (deploy_test.go's
// dlFake: answers keyed "METHOD /path", " dry" for a dry run).

const (
	imCur  = "3f2a1c9e0b7d4a5f8c6e1d2b3a4f5e6d7c8b9a01" // what main runs
	imNext = "8c1d2aa0f3e4d5c6b7a8091a2b3c4d5e6f708192" // the newest version seen
)

// imNow is the clock of every test: the fixture's version was first seen
// 5 hours before it, and installs 19 hours after.
var imNow = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

// imFixItem is an item as a tile manager reads it: apps/cal follows branch
// main of github.com/acme/tiles/calendar, waits a day (its own setting), and
// has seen a newer version.
func imFixItem() map[string]any {
	return map[string]any{
		"tile": "apps/cal",
		"import": map[string]any{"spec": "github.com/acme/tiles/calendar", "url": "https://github.com/acme/tiles", "folder": "calendar",
			"follow": map[string]any{"kind": "branch", "name": "main"}, "policy": map[string]any{"wait": "24h"},
			"current": map[string]any{"commit": imCur, "subject": "Fix the week view", "at": "2026-12-05T12:00:00Z", "by": "xbind"}},
		"state": map[string]any{
			"seen":  []any{map[string]any{"commit": imNext, "seen": "2026-12-07T07:00:00Z", "subject": "Add recurring events"}},
			"check": map[string]any{"last": "2026-12-07T09:00:00Z", "next": "2026-12-08T09:00:00Z", "failures": 0}},
		"effective": map[string]any{"mode": "auto", "wait": "24h", "every": "24h"},
		"next":      map[string]any{"commit": imNext, "subject": "Add recurring events", "seen": "2026-12-07T07:00:00Z", "installsAt": "2026-12-08T07:00:00Z"},
		"can":       map[string]any{"check": true, "update": true, "settings": true},
	}
}

func imJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func imList(items ...map[string]any) string {
	return imJSON(map[string]any{"defaults": map[string]any{"mode": "auto", "wait": "24h", "every": "24h"}, "items": items})
}

func imSub(m map[string]any, key string) map[string]any { return m[key].(map[string]any) }

func imLogOK(id int, result, errText string) string {
	e := map[string]any{"id": id, "deployment": "main", "how": "import", "result": result, "by": "user:ana"}
	if errText != "" {
		e["error"] = errText
	}
	return imJSON(map[string]any{"entry": e})
}

// imRunT runs bx import in-process against the xbind at url: as a terminal
// answering stdin (tty), or not; $XBIN_COMPONENT is comp.
func imRunT(t *testing.T, url, comp string, tty bool, stdin string, args ...string) dlResult {
	t.Helper()
	t.Setenv("XBIN_URL", url)
	t.Setenv("XBIN_TOKEN", "dl-token")
	t.Setenv("XBIN_COMPONENT", comp)
	var out, errb bytes.Buffer
	oOut, oErr, oIn, oTTY, oPoll, oNow := dcOut, dcErr, dcIn, dcIsTerminal, dcPoll, dcNow
	defer func() { dcOut, dcErr, dcIn, dcIsTerminal, dcPoll, dcNow = oOut, oErr, oIn, oTTY, oPoll, oNow }()
	dcOut, dcErr, dcIn = &out, &errb, strings.NewReader(stdin)
	dcIsTerminal = func() bool { return tty }
	dcPoll = time.Millisecond
	dcNow = func() time.Time { return imNow }
	code := imRun(args)
	return dlResult{code, out.String(), errb.String()}
}

const (
	imGetCal = "GET /api/xbin/imports?tile=apps%2Fcal"
	imLog12  = "GET /api/xbin/deployments/log?tile=apps%2Fcal&id=12&wait=25"
)

// covers D290 bx — each subcommand's requests (method, path, body), in
// order, and what it says.
func TestImportRequests(t *testing.T) {
	held := imFixItem()
	imSub(held, "import")["hold"] = map[string]any{"commit": imCur, "at": "2026-12-04T10:00:00Z", "by": "user:ana", "why": "rolled back"}
	upd := imJSON(map[string]any{"deploy": 12, "item": imFixItem()})
	for _, r := range []struct {
		name  string
		args  []string
		setup func(f *dlFake)
		want  []string
		out   []string
	}{
		{"ls", []string{"ls"}, func(f *dlFake) {
			pinned := imFixItem()
			imSub(pinned, "import")["follow"] = map[string]any{"kind": "pin", "name": "v1.2.0"}
			imSub(pinned, "import")["current"] = map[string]any{"commit": imCur, "tag": "v1.2.0"}
			pinned["tile"], pinned["next"] = "apps/pinned", nil
			f.on("GET /api/xbin/imports", 200, imList(imFixItem(), pinned))
		}, []string{"GET /api/xbin/imports"}, []string{
			"Tile         Source                          Version  State\n",
			"apps/cal     github.com/acme/tiles/calendar  3f2a1c9  Installs in 19 hours\n",
			"apps/pinned  github.com/acme/tiles/calendar  v1.2.0   Pinned\n"}},
		{"status", []string{"status", "apps/cal"}, func(f *dlFake) {
			f.on("GET /api/xbin/imports", 200, imList(imFixItem()))
		}, []string{imGetCal}, []string{
			"apps/cal\n  Source      github.com/acme/tiles/calendar\n  Repository  https://github.com/acme/tiles\n  Folder      calendar\n  Follows     branch main\n",
			"  Version     3f2a1c9   Fix the week view\n              Installed 2 days ago by xbind.\n",
			"  Updates     Install by themselves, one day after a version is first seen.\n              This tile's own setting.\n",
			"  Checked     3 hours ago. Next check in 21 hours.\n",
			"An update is available: 8c1d2aa   Add recurring events. First seen 5 hours ago. It installs by itself in 19 hours; bx import update apps/cal installs it now.\n"}},
		{"status of a repository that moved", []string{"status", "apps/cal"}, func(f *dlFake) {
			it := imFixItem()
			imSub(it, "state")["moved"] = map[string]any{"to": "github.com/acme/tiles-new/calendar", "url": "https://github.com/acme/tiles-new", "since": "2026-12-06T09:00:00Z"}
			f.on("GET /api/xbin/imports", 200, imList(it))
		}, []string{imGetCal}, []string{
			"  Folder      calendar\n  Follows     branch main\n",
			"  The repository moved: github.com/acme/tiles/calendar answers at github.com/acme/tiles-new/calendar now. Updates wait until you follow it there.\n",
			"  Follow it there: bx import moved apps/cal.\n"}},
		{"status of an old name that answers again", []string{"status", "apps/cal"}, func(f *dlFake) {
			it := imFixItem()
			imSub(it, "state")["moved"] = map[string]any{"to": "github.com/acme/tiles-new/calendar", "url": "https://github.com/acme/tiles-new", "since": "2026-12-06T09:00:00Z", "again": true}
			f.on("GET /api/xbin/imports", 200, imList(it))
		}, []string{imGetCal}, []string{
			"  github.com/acme/tiles/calendar redirected to github.com/acme/tiles-new/calendar since 6 December 2026 and now answers by itself again: someone else may hold that name now. Look at the repository before updates resume.\n",
			"  Follow github.com/acme/tiles-new/calendar: bx import moved apps/cal. Stay with github.com/acme/tiles/calendar: bx import moved apps/cal --stay.\n"}},
		{"moved", []string{"moved", "apps/cal", "--yes"}, func(f *dlFake) {
			it := imFixItem()
			imSub(it, "state")["moved"] = map[string]any{"to": "github.com/acme/tiles-new/calendar", "url": "https://github.com/acme/tiles-new", "since": "2026-12-06T09:00:00Z"}
			after := imFixItem()
			imSub(after, "import")["spec"] = "github.com/acme/tiles-new/calendar"
			f.on("GET /api/xbin/imports", 200, imList(it)).on("POST /api/xbin/imports/moved", 200, imJSON(after))
		}, []string{imGetCal, `POST /api/xbin/imports/moved {"tile":"apps/cal","to":"github.com/acme/tiles-new/calendar"}`},
			[]string{"apps/cal follows github.com/acme/tiles-new/calendar now.\n"}},
		{"moved --stay", []string{"moved", "apps/cal", "--stay", "--yes"}, func(f *dlFake) {
			it := imFixItem()
			imSub(it, "state")["moved"] = map[string]any{"to": "github.com/acme/tiles-new/calendar", "url": "https://github.com/acme/tiles-new", "since": "2026-12-06T09:00:00Z", "again": true}
			f.on("GET /api/xbin/imports", 200, imList(it)).on("POST /api/xbin/imports/moved", 200, imJSON(imFixItem()))
		}, []string{imGetCal, `POST /api/xbin/imports/moved {"stay":true,"tile":"apps/cal"}`},
			[]string{"apps/cal stays with github.com/acme/tiles/calendar: its updates go on.\n"}},
		{"moved, not moved", []string{"moved", "apps/cal", "--yes"}, func(f *dlFake) {
			f.on("GET /api/xbin/imports", 200, imList(imFixItem()))
		}, []string{imGetCal}, []string{"apps/cal's repository hasn't moved: there is nothing to follow."}},
		{"check", []string{"check", "apps/cal"}, func(f *dlFake) {
			f.on("POST /api/xbin/imports/check", 200, imJSON(imFixItem()))
		}, []string{`POST /api/xbin/imports/check {"install":true,"tile":"apps/cal"}`}, []string{"Checked apps/cal.\n  An update is available"}},
		{"check up to date", []string{"check", "apps/cal"}, func(f *dlFake) {
			it := imFixItem()
			it["next"] = nil
			f.on("POST /api/xbin/imports/check", 200, imJSON(it))
		}, []string{`POST /api/xbin/imports/check {"install":true,"tile":"apps/cal"}`}, []string{"Checked apps/cal: it is up to date at 3f2a1c9.\n"}},
		{"check installs", []string{"check", "apps/cal"}, func(f *dlFake) {
			it := imFixItem()
			it["installing"], it["deploy"] = map[string]any{"commit": imNext, "by": "xbind", "deploy": 12}, 12
			f.on("POST /api/xbin/imports/check", 200, imJSON(it)).on("GET /api/xbin/deployments/log", 200, imLogOK(12, "ok", ""))
		}, []string{`POST /api/xbin/imports/check {"install":true,"tile":"apps/cal"}`, imLog12}, []string{"Installing 8c1d2aa (deploy 12).", "apps/cal runs 8c1d2aa now.\n"}},
		{"update", []string{"update", "apps/cal", "--yes"}, func(f *dlFake) {
			f.on("GET /api/xbin/imports", 200, imList(imFixItem())).on("POST /api/xbin/imports/update", 200, upd).
				on("GET /api/xbin/deployments/log", 200, imLogOK(12, "running", "")).on("GET /api/xbin/deployments/log", 200, imLogOK(12, "ok", ""))
		}, []string{imGetCal, `POST /api/xbin/imports/update {"expect":"` + imCur + `","tile":"apps/cal","to":"` + imNext + `"}`, imLog12, imLog12},
			[]string{"apps/cal runs 8c1d2aa now.\n"}},
		{"update to a version seen", []string{"update", "apps/cal", "--to", "8C1D2AA", "--yes"}, func(f *dlFake) {
			f.on("GET /api/xbin/imports", 200, imList(imFixItem())).on("POST /api/xbin/imports/update", 200, upd).
				on("GET /api/xbin/deployments/log", 200, imLogOK(12, "ok", ""))
		}, []string{imGetCal, `POST /api/xbin/imports/update {"expect":"` + imCur + `","tile":"apps/cal","to":"` + imNext + `"}`, imLog12},
			[]string{"apps/cal runs 8c1d2aa now.\n"}},
		{"roll back", []string{"update", "apps/cal", "--to", "1e9d0aa", "--yes"}, func(f *dlFake) {
			f.on("GET /api/xbin/imports", 200, imList(imFixItem())).on("POST /api/xbin/imports/update", 200, upd).
				on("GET /api/xbin/deployments/log", 200, imLogOK(12, "ok", ""))
		}, []string{imGetCal, `POST /api/xbin/imports/update {"expect":"` + imCur + `","tile":"apps/cal","to":"1e9d0aa"}`, imLog12},
			[]string{"apps/cal runs 1e9d0aa now. Updates are held there: bx import resume apps/cal resumes them.\n"}},
		{"update, nothing newer", []string{"update", "apps/cal", "--yes"}, func(f *dlFake) {
			it := imFixItem()
			it["next"] = nil
			f.on("GET /api/xbin/imports", 200, imList(it))
		}, []string{imGetCal}, []string{"apps/cal is up to date: it runs 3f2a1c9, and no newer version was seen."}},
		{"update, --no-wait", []string{"update", "apps/cal", "--yes", "--no-wait"}, func(f *dlFake) {
			f.on("GET /api/xbin/imports", 200, imList(imFixItem())).on("POST /api/xbin/imports/update", 200, upd)
		}, []string{imGetCal, `POST /api/xbin/imports/update {"expect":"` + imCur + `","tile":"apps/cal","to":"` + imNext + `"}`},
			[]string{"Deploy 12 of apps/cal goes on without bx: bx deployment log apps/cal shows how it ends.\n"}},
		{"hold", []string{"hold", "apps/cal", "--yes"}, func(f *dlFake) {
			f.on("GET /api/xbin/imports", 200, imList(imFixItem())).on("POST /api/xbin/imports/settings", 200, imJSON(held))
		}, []string{imGetCal, `POST /api/xbin/imports/settings {"hold":true,"tile":"apps/cal"}`},
			[]string{"Updates of apps/cal are held at 3f2a1c9. bx import resume apps/cal resumes them.\n"}},
		{"hold, held", []string{"hold", "apps/cal", "--yes"}, func(f *dlFake) {
			f.on("GET /api/xbin/imports", 200, imList(held))
		}, []string{imGetCal}, []string{"Updates of apps/cal are already held."}},
		{"resume", []string{"resume", "apps/cal", "--yes"}, func(f *dlFake) {
			f.on("GET /api/xbin/imports", 200, imList(held)).on("POST /api/xbin/imports/settings", 200, imJSON(imFixItem()))
		}, []string{imGetCal, `POST /api/xbin/imports/settings {"hold":false,"tile":"apps/cal"}`},
			[]string{"Updates of apps/cal go on.\n  An update is available"}},
		{"set mode", []string{"set", "apps/cal", "--notify", "--yes"}, func(f *dlFake) {
			f.on("GET /api/xbin/imports", 200, imList(imFixItem())).on("POST /api/xbin/imports/settings", 200, imJSON(imFixItem()))
		}, []string{imGetCal, `POST /api/xbin/imports/settings {"policy":{"mode":"notify","wait":"24h"},"tile":"apps/cal"}`},
			[]string{"Updates: wait for a tile manager to install them (was: the workspace's mode, with a wait of one day).\n"}},
		{"set wait", []string{"set", "apps/cal", "--wait=3d", "--yes"}, func(f *dlFake) {
			f.on("GET /api/xbin/imports", 200, imList(imFixItem())).on("POST /api/xbin/imports/settings", 200, imJSON(imFixItem()))
		}, []string{imGetCal, `POST /api/xbin/imports/settings {"policy":{"mode":"","wait":"72h"},"tile":"apps/cal"}`},
			[]string{"apps/cal: updates install by themselves, one day after a version is first seen. It follows branch main.\n"}},
		{"set default and follow", []string{"set", "--default", "apps/cal", "--follow", "tags", "--yes"}, func(f *dlFake) {
			it := imFixItem()
			it["deploy"] = 12
			f.on("GET /api/xbin/imports", 200, imList(imFixItem())).on("POST /api/xbin/imports/settings", 200, imJSON(it)).
				on("GET /api/xbin/deployments/log", 200, imLogOK(12, "ok", ""))
		}, []string{imGetCal, `POST /api/xbin/imports/settings {"follow":{"kind":"tags"},"policy":{"mode":"","wait":""},"tile":"apps/cal"}`, imLog12},
			[]string{"Follows: version tags (was: branch main).\n", "apps/cal runs 8c1d2aa now.\n"}},
		{"set unchanged", []string{"set", "apps/cal", "--wait", "1d", "--yes"}, func(f *dlFake) {
			f.on("GET /api/xbin/imports", 200, imList(imFixItem()))
		}, []string{imGetCal}, []string{"apps/cal already has these settings.\n"}},
		{"detach", []string{"detach", "apps/cal", "--yes"}, func(f *dlFake) {
			f.on("GET /api/xbin/imports", 200, imList(imFixItem())).on("POST /api/xbin/imports/detach", 200, `{"tile":"apps/cal"}`)
		}, []string{imGetCal, `POST /api/xbin/imports/detach {"tile":"apps/cal"}`}, []string{
			"apps/cal keeps running 3f2a1c9 and stops updating. It becomes a tile you edit here. To follow the repository again later: bx import attach github.com/acme/tiles/calendar apps/cal.\n",
			"apps/cal no longer follows github.com/acme/tiles/calendar. main keeps running 3f2a1c9: bx live-reload resume apps/cal makes it an ordinary tile again.\n"}},
		{"attach", []string{"attach", "github.com/acme/tiles/calendar", "apps/x", "--follow", "tags", "--yes"}, func(f *dlFake) {
			f.on("POST /api/xbin/imports/attach dry", 200, imJSON(map[string]any{
				"source":  map[string]any{"spec": "github.com/acme/tiles/calendar", "url": "https://github.com/acme/tiles", "folder": "calendar", "follow": map[string]any{"kind": "tags"}},
				"version": map[string]any{"commit": imCur, "tag": "v1.3.0", "subject": "Fix the week view"},
				"same":    false, "changed": 3, "checkpoint": "c:abc1234", "seq": 7, "impact": map[string]any{"pausesLiveReload": true}}))
			it := imFixItem()
			it["tile"] = "apps/x"
			imSub(it, "import")["current"] = map[string]any{"commit": imCur, "tag": "v1.3.0"}
			f.on("POST /api/xbin/imports/attach", 200, imJSON(map[string]any{"deploy": 4, "item": it})).
				on("GET /api/xbin/deployments/log", 200, imLogOK(4, "ok", ""))
		}, []string{
			`POST /api/xbin/imports/attach {"dryRun":true,"follow":{"kind":"tags"},"source":"github.com/acme/tiles/calendar","tile":"apps/x"}`,
			`POST /api/xbin/imports/attach {"commit":"` + imCur + `","expect":"c:abc1234","follow":{"kind":"tags"},"seq":7,"source":"github.com/acme/tiles/calendar","tile":"apps/x"}`,
			"GET /api/xbin/deployments/log?tile=apps%2Fx&id=4&wait=25"}, []string{
			"apps/x follows github.com/acme/tiles/calendar\n", "  Version     v1.3.0   Fix the week view\n",
			"3 files differ from what main runs now: bx deployment diff apps/x main c:abc1234 shows how.\n", "Live reload leaves main.\n",
			"apps/x follows github.com/acme/tiles/calendar: main runs v1.3.0.\n",
			"  git fetch xbin-deploy && git merge --allow-unrelated-histories import/main\n"}},
		{"import", []string{"github.com/acme/tiles/calendar", "--follow", "pin:v1.2.0", "--notify", "--wait", "24h", "--owner", "org:acme", "--yes"}, func(f *dlFake) {
			rec := imSub(imFixItem(), "import")
			rec["follow"], rec["policy"] = map[string]any{"kind": "pin", "name": "v1.2.0"}, map[string]any{"mode": "notify", "wait": "24h"}
			rec["current"] = map[string]any{"commit": imCur, "tag": "v1.2.0", "subject": "Fix the week view"}
			grants := []any{map[string]any{"from": "apps/calendar", "target": "res:apps/mail/bus", "role": "reader"}}
			f.on("POST /api/xbin/imports dry", 200, imJSON(map[string]any{"dryRun": true, "path": "apps/calendar", "import": rec,
				"pendingGrants": grants, "notes": []any{"Its backend is Go"}}))
			f.on("POST /api/xbin/imports", 200, imJSON(map[string]any{"path": "apps/calendar", "import": rec, "pendingGrants": grants,
				"notes": []any{}, "checkpoint": "c:abc1234", "deploy": 7})).on("GET /api/xbin/deployments/log", 200, imLogOK(7, "ok", ""))
		}, []string{
			`POST /api/xbin/imports {"dryRun":true,"follow":{"kind":"pin","name":"v1.2.0"},"owner":"org:acme","policy":{"mode":"notify","wait":"24h"},"source":"github.com/acme/tiles/calendar"}`,
			`POST /api/xbin/imports {"commit":"` + imCur + `","follow":{"kind":"pin","name":"v1.2.0"},"owner":"org:acme","path":"apps/calendar","policy":{"mode":"notify","wait":"24h"},"source":"github.com/acme/tiles/calendar"}`,
			"GET /api/xbin/deployments/log?tile=apps%2Fcalendar&id=7&wait=25"}, []string{
			"Import github.com/acme/tiles/calendar as apps/calendar\n", "  Follows     only v1.2.0 (pinned)\n",
			"  Updates     Wait for a tile manager to install them.\n", "  Asks for    1 grant. You approve them after the import:\n              res:apps/mail/bus:reader\n",
			"  Its backend is Go.\n", "Imported github.com/acme/tiles/calendar as apps/calendar: main runs v1.2.0.\n",
			"It asks for 1 grant: bx grants lists them, and bx grant approves one.\n"}},
		{"import, the repository changed since the look", []string{"github.com/acme/tiles/calendar", "--yes"}, func(f *dlFake) {
			rec := imSub(imFixItem(), "import")
			f.on("POST /api/xbin/imports dry", 200, imJSON(map[string]any{"dryRun": true, "path": "apps/calendar", "import": rec}))
			f.on("POST /api/xbin/imports", 409, imJSON(map[string]any{"refusal": "moved", "commit": imNext,
				"error": "github.com/acme/tiles/calendar names 8c1d2aa now, not 3f2a1c9, which you looked at: the repository changed since. Look at it again before importing it."}))
			f.on("POST /api/xbin/imports", 200, imJSON(map[string]any{"path": "apps/calendar", "import": rec, "deploy": 0}))
		}, []string{
			`POST /api/xbin/imports {"dryRun":true,"source":"github.com/acme/tiles/calendar"}`,
			`POST /api/xbin/imports {"commit":"` + imCur + `","path":"apps/calendar","source":"github.com/acme/tiles/calendar"}`,
			`POST /api/xbin/imports {"commit":"` + imNext + `","path":"apps/calendar","source":"github.com/acme/tiles/calendar"}`}, []string{
			"github.com/acme/tiles/calendar names 8c1d2aa now, not 3f2a1c9, which you looked at: the repository changed since.",
			"Imported github.com/acme/tiles/calendar as apps/calendar"}},
		{"import as", []string{"github.com/acme/tiles/calendar@main", "as", "/apps/cal/", "--dry-run"}, func(f *dlFake) {
			f.on("POST /api/xbin/imports dry", 200, imJSON(map[string]any{"dryRun": true, "path": "apps/cal", "import": imSub(imFixItem(), "import")}))
		}, []string{`POST /api/xbin/imports {"dryRun":true,"path":"apps/cal","source":"github.com/acme/tiles/calendar@main"}`},
			[]string{"Import github.com/acme/tiles/calendar as apps/cal\n", "  Asks for    nothing\n", "dry run: nothing changed\n"}},
	} {
		t.Run(r.name, func(t *testing.T) {
			f := newDLFake()
			r.setup(f)
			srv := httptest.NewServer(f)
			defer srv.Close()
			res := imRunT(t, srv.URL, "", false, "", append([]string{}, r.args...)...)
			if res.code != 0 {
				t.Errorf("exit %d\nstdout:\n%s\nstderr:\n%s", res.code, res.out, res.err)
			}
			if got := f.take(); strings.Join(got, "\n") != strings.Join(r.want, "\n") {
				t.Errorf("requests:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(r.want, "\n"))
			}
			for _, w := range r.out {
				if !strings.Contains(res.out, w) {
					t.Errorf("stdout lacks %q:\n%s", w, res.out)
				}
			}
			if strings.Contains(res.out+res.err, "·") {
				t.Errorf("a middle dot in what bx import says:\n%s%s", res.out, res.err)
			}
		})
	}
}

// covers D290 bx — a changing act asks first: without a terminal and
// without --yes it sends nothing that changes anything (exit 4); on a
// terminal it asks on stderr, naming the versions; --dry-run changes
// nothing.
func TestImportConfirm(t *testing.T) {
	f := newDLFake()
	f.on("GET /api/xbin/imports", 200, imList(imFixItem())).
		on("POST /api/xbin/imports/update", 200, imJSON(map[string]any{"deploy": 0, "item": imFixItem()})).
		on("POST /api/xbin/imports dry", 200, `{"dryRun":true,"path":"apps/calendar","import":{"spec":"github.com/acme/tiles/calendar"}}`).
		on("POST /api/xbin/imports/attach dry", 200, `{"source":{"spec":"github.com/acme/tiles/calendar"},"version":{"commit":"`+imCur+`"},"same":true,"checkpoint":"c:abc1234"}`).
		on("POST /api/xbin/imports/settings", 200, imJSON(imFixItem()))
	srv := httptest.NewServer(f)
	defer srv.Close()
	for _, r := range []struct {
		tty   bool
		stdin string
		args  []string
		code  int
		want  []string // requests
		says  string   // on stderr
	}{
		{false, "", []string{"update", "apps/cal"}, exitNotConfirmed, []string{imGetCal},
			"bx: not confirmed: Update apps/cal from 3f2a1c9 to 8c1d2aa — without a terminal, add --yes when the user asked for it\n"},
		{false, "", []string{"github.com/acme/tiles/calendar"}, exitNotConfirmed,
			[]string{`POST /api/xbin/imports {"dryRun":true,"source":"github.com/acme/tiles/calendar"}`}, "add --yes"},
		{false, "", []string{"attach", "github.com/acme/tiles/calendar", "apps/x"}, exitNotConfirmed,
			[]string{`POST /api/xbin/imports/attach {"dryRun":true,"source":"github.com/acme/tiles/calendar","tile":"apps/x"}`}, "add --yes"},
		{false, "", []string{"hold", "apps/cal"}, exitNotConfirmed, []string{imGetCal}, "add --yes"},
		{false, "", []string{"set", "apps/cal", "--auto"}, exitNotConfirmed, []string{imGetCal}, "add --yes"},
		{false, "", []string{"detach", "apps/cal"}, exitNotConfirmed, []string{imGetCal}, "Stop following github.com/acme/tiles/calendar — without a terminal"},
		{true, "n\n", []string{"update", "apps/cal"}, exitNotConfirmed, []string{imGetCal}, "Update apps/cal from 3f2a1c9 to 8c1d2aa? [y/N] bx: not confirmed: nothing changed\n"},
		{true, "y\n", []string{"update", "apps/cal"}, 0, []string{imGetCal,
			`POST /api/xbin/imports/update {"expect":"` + imCur + `","tile":"apps/cal","to":"` + imNext + `"}`}, "Update apps/cal from 3f2a1c9 to 8c1d2aa? [y/N] "},
		{true, "", []string{"update", "apps/cal", "--to", "1e9d0aa"}, exitNotConfirmed, []string{imGetCal}, "Roll apps/cal back to 1e9d0aa and hold updates there? [y/N] "},
		{false, "", []string{"update", "apps/cal", "--dry-run"}, 0, []string{imGetCal}, ""},
		{false, "", []string{"detach", "apps/cal", "--dry-run"}, 0, []string{imGetCal}, ""},
		{true, "", []string{"attach", "github.com/acme/tiles/calendar", "apps/x"}, exitNotConfirmed,
			[]string{`POST /api/xbin/imports/attach {"dryRun":true,"source":"github.com/acme/tiles/calendar","tile":"apps/x"}`}, "Make apps/x follow github.com/acme/tiles/calendar? [y/N] "},
	} {
		res := imRunT(t, srv.URL, "", r.tty, r.stdin, r.args...)
		got := f.take()
		if res.code != r.code || strings.Join(got, "\n") != strings.Join(r.want, "\n") || !strings.Contains(res.err, r.says) {
			t.Errorf("bx import %v (tty %v): exit %d, sent\n%s\nstderr:\n%s", r.args, r.tty, res.code, strings.Join(got, "\n"), res.err)
		}
		if strings.Contains(strings.Join(r.args, " "), "--dry-run") && !strings.HasSuffix(res.out, "dry run: nothing changed\n") {
			t.Errorf("bx import %v: stdout %q", r.args, res.out)
		}
	}
}

// covers D290 bx — --json prints the route's answer as is on stdout (the
// act's, after a read), and a person's words go to stderr.
func TestImportJSON(t *testing.T) {
	list := imList(imFixItem())
	upd := imJSON(map[string]any{"deploy": 0, "item": imFixItem()})
	f := newDLFake()
	f.on("GET /api/xbin/imports", 200, list).on("POST /api/xbin/imports/update", 200, upd)
	srv := httptest.NewServer(f)
	defer srv.Close()
	for _, r := range []struct {
		args []string
		out  string
	}{
		{[]string{"ls", "--json"}, list},
		{[]string{"status", "apps/cal", "--json"}, list},
		{[]string{"--json", "update", "apps/cal", "--yes"}, upd},
		{[]string{"update", "apps/cal", "--dry-run", "--json"}, list},
	} {
		res := imRunT(t, srv.URL, "", false, "", r.args...)
		if res.code != 0 || res.out != r.out+"\n" {
			t.Errorf("bx import %v: exit %d, stdout %q\nstderr %s", r.args, res.code, res.out, res.err)
		}
	}
	if res := imRunT(t, srv.URL, "", false, "", "update", "apps/cal", "--yes", "--json"); !strings.Contains(res.err, "xbind took the update of apps/cal to 8c1d2aa") {
		t.Errorf("--json: the words go to stderr: %q", res.err)
	}
	f.take()
}

// covers D290 bx — the exit codes: 403 and the refusals of authority or of
// another act exit 3, up-to-date exits 0 saying so, an xbind without the
// routes says to upgrade (exit 1), a failed deploy exits 1 saying what
// main keeps running.
func TestImportExitCodes(t *testing.T) {
	reader := map[string]any{"tile": "apps/cal", "import": map[string]any{"spec": "github.com/acme/tiles/calendar",
		"follow": map[string]any{"kind": "branch", "name": "main"}, "current": map[string]any{"commit": imCur}},
		"can": map[string]any{"check": false, "update": false, "settings": false}}
	for _, r := range []struct {
		name  string
		args  []string
		setup func(f *dlFake)
		code  int
		says  string
		out   string
	}{
		{"403", []string{"check", "apps/cal"}, func(f *dlFake) {
			f.on("POST /api/xbin/imports/check", 403, `{"error":"checking apps/cal needs write access to it"}`)
		}, exitRefused, "bx: checking apps/cal needs write access to it", ""},
		{"moved", []string{"update", "apps/cal", "--yes"}, func(f *dlFake) {
			f.on("GET /api/xbin/imports", 200, imList(imFixItem())).
				on("POST /api/xbin/imports/update", 409, `{"error":"main of apps/cal runs another version now: look again","refusal":"moved"}`)
		}, exitRefused, "bx: main of apps/cal runs another version now: look again", ""},
		{"busy", []string{"update", "apps/cal", "--yes"}, func(f *dlFake) {
			f.on("GET /api/xbin/imports", 200, imList(imFixItem())).
				on("POST /api/xbin/imports/update", 409, `{"error":"an update of apps/cal is installing","refusal":"busy"}`)
		}, exitRefused, "bx: an update of apps/cal is installing", ""},
		{"up to date", []string{"update", "apps/cal", "--yes"}, func(f *dlFake) {
			f.on("GET /api/xbin/imports", 200, imList(imFixItem())).
				on("POST /api/xbin/imports/update", 409, `{"error":"apps/cal already runs the newest version.","refusal":"up-to-date"}`)
		}, 0, "", "apps/cal already runs the newest version.\n"},
		{"failed refusal", []string{"update", "apps/cal", "--yes"}, func(f *dlFake) {
			f.on("GET /api/xbin/imports", 200, imList(imFixItem())).
				on("POST /api/xbin/imports/update", 409, `{"error":"8c1d2aa didn't build","refusal":"failed"}`)
		}, exitFailed, "bx: 8c1d2aa didn't build", ""},
		{"old xbind", []string{"ls"}, func(f *dlFake) {
			f.on("GET /api/xbin/imports", 404, "404 page not found\n")
		}, exitFailed, "bx: " + imOldMsg + "\n", ""},
		{"old xbind, an act", []string{"github.com/acme/tiles/calendar", "--yes"}, func(f *dlFake) {
			f.on("POST /api/xbin/imports dry", 405, "Method Not Allowed\n")
		}, exitFailed, "bx: " + imOldMsg + "\n", ""},
		{"no attach yet", []string{"attach", "github.com/acme/tiles/calendar", "apps/x", "--yes"}, func(f *dlFake) {
			f.on("POST /api/xbin/imports/attach dry", 404, "404 page not found\n")
		}, exitFailed, "bx: " + imOldAttachMsg + "\n", ""},
		{"not imported", []string{"status", "apps/x"}, func(f *dlFake) {
			f.on("GET /api/xbin/imports", 404, `{"error":"apps/x isn't an imported tile","refusal":"not-imported"}`)
		}, exitFailed, "bx: apps/x isn't an imported tile\n", ""},
		{"a reader can't update", []string{"update", "apps/cal", "--yes"}, func(f *dlFake) {
			f.on("GET /api/xbin/imports", 200, imList(reader))
		}, exitRefused, "bx: only a tile manager of apps/cal can update it, in their own session", ""},
		{"a reader sees the source", []string{"status", "apps/cal"}, func(f *dlFake) {
			f.on("GET /api/xbin/imports", 200, imList(reader))
		}, 0, "", "  Version     3f2a1c9\n  A tile manager installs updates and changes these settings.\n"},
		{"deploy failed", []string{"update", "apps/cal", "--yes"}, func(f *dlFake) {
			f.on("GET /api/xbin/imports", 200, imList(imFixItem())).
				on("POST /api/xbin/imports/update", 200, imJSON(map[string]any{"deploy": 12, "item": imFixItem()})).
				on("GET /api/xbin/deployments/log", 200, imLogOK(12, "failed", "the backend didn't build"))
		}, exitFailed, "bx: The update to 8c1d2aa didn't go through: the backend didn't build. main keeps running 3f2a1c9.\n", ""},
		{"check failed", []string{"check", "apps/cal"}, func(f *dlFake) {
			it := imFixItem()
			imSub(imSub(it, "state"), "check")["failures"], imSub(imSub(it, "state"), "check")["error"] = 1, "couldn't reach github.com: no answer"
			f.on("POST /api/xbin/imports/check", 200, imJSON(it))
		}, exitFailed, "bx: the check failed: couldn't reach github.com: no answer. bx import status apps/cal says when xbind tries again.\n", ""},
	} {
		t.Run(r.name, func(t *testing.T) {
			f := newDLFake()
			r.setup(f)
			srv := httptest.NewServer(f)
			defer srv.Close()
			res := imRunT(t, srv.URL, "", false, "", r.args...)
			if res.code != r.code || !strings.Contains(res.err, r.says) || !strings.Contains(res.out, r.out) {
				t.Errorf("exit %d (want %d)\nstdout:\n%s\nstderr:\n%s", res.code, r.code, res.out, res.err)
			}
			for _, req := range f.take() {
				if strings.HasPrefix(req, "POST") && r.name == "a reader can't update" {
					t.Errorf("sent %s past a can that says no", req)
				}
			}
		})
	}
}

// covers D290 bx — [tile] defaults to the terminal's tile, as bx deploy
// [<tile>] does; with neither it is a usage error.
func TestImportDefaultTile(t *testing.T) {
	f := newDLFake()
	f.on("GET /api/xbin/imports", 200, imList(imFixItem())).on("POST /api/xbin/imports/check", 200, imJSON(imFixItem()))
	srv := httptest.NewServer(f)
	defer srv.Close()
	if res := imRunT(t, srv.URL, "apps/cal", false, "", "status"); res.code != 0 {
		t.Errorf("status in apps/cal's terminal: exit %d\n%s", res.code, res.err)
	}
	if res := imRunT(t, srv.URL, "apps/cal", false, "", "check"); res.code != 0 {
		t.Errorf("check in apps/cal's terminal: exit %d\n%s", res.code, res.err)
	}
	if got := f.take(); strings.Join(got, "\n") != imGetCal+"\n"+`POST /api/xbin/imports/check {"install":true,"tile":"apps/cal"}` {
		t.Errorf("sent %v", got)
	}
	for _, sub := range []string{"status", "check", "update", "hold", "resume", "set", "detach"} {
		res := imRunT(t, srv.URL, "", false, "", sub, "--yes")
		if sub == "status" || sub == "check" {
			res = imRunT(t, srv.URL, "", false, "", sub)
		}
		if res.code != exitUsage || !strings.Contains(res.err, "which tile? name it, or run bx in the tile's terminal") {
			t.Errorf("bx import %s on the host: exit %d\n%s", sub, res.code, res.err)
		}
	}
	if res := imRunT(t, srv.URL, "", false, "", "attach", "github.com/acme/tiles/calendar", "--yes"); res.code != exitUsage {
		t.Errorf("attach on the host without a tile: exit %d", res.code)
	}
	if got := f.take(); len(got) > 0 {
		t.Errorf("a usage error sent %v", got)
	}
}

// covers D290 bx — usage errors exit 2 and send nothing.
func TestImportUsage(t *testing.T) {
	f := newDLFake()
	srv := httptest.NewServer(f)
	defer srv.Close()
	for _, r := range []struct {
		args []string
		says string
	}{
		{nil, "name the repository to import"},
		{[]string{"nope"}, `"nope" is neither a bx import command nor a repository address`},
		{[]string{"ls", "extra"}, "too many arguments: extra"},
		{[]string{"status", "a/b", "c/d"}, "too many arguments: a/b c/d"},
		{[]string{"status", "apps/cal", "--to", "v1"}, "--to doesn't apply to bx import status"},
		{[]string{"github.com/a/b", "--to", "v1"}, "--to doesn't apply to bx import <source>"},
		{[]string{"update", "apps/cal", "--frob"}, "unknown flag --frob\nusage: bx import update"},
		{[]string{"set", "apps/cal"}, "name what to change"},
		{[]string{"set", "apps/cal", "--notify", "--auto"}, "choose one of --notify, --auto and --default"},
		{[]string{"set", "apps/cal", "--default", "--wait", "1h"}, "--default puts both"},
		{[]string{"github.com/a/b", "--follow", "banana"}, `--follow "banana": branch:<name>, tags, or pin:<tag or commit>`},
		{[]string{"github.com/a/b", "--follow", "branch:"}, `--follow "branch:"`},
		{[]string{"github.com/a/b", "--wait", "soon"}, `--wait "soon": a duration`},
		{[]string{"github.com/a/b", "--wait", "-1h"}, "can't be negative"},
		{[]string{"github.com/a/b", "as"}, "after the source: as <path>, or nothing"},
		{[]string{"github.com/a/b", "--wait"}, "--wait needs a value"},
		{[]string{"github.com/a/b", "--yes=1"}, "--yes takes no value"},
		{[]string{"update", "apps/cal", "--to", ""}, `--to "": a version tag or a commit`},
		{[]string{"attach"}, "name the repository the tile should follow"},
		{[]string{"attach", "calendar", "apps/x"}, `"calendar" is neither`},
		{[]string{"--json", "upstream"}, "upstream goes first"},
	} {
		res := imRunT(t, srv.URL, "", false, "", r.args...)
		if res.code != exitUsage || !strings.Contains(res.err, r.says) || !strings.Contains(res.err, "\nusage: bx import") {
			t.Errorf("bx import %v: exit %d\n%s", r.args, res.code, res.err)
		}
	}
	if got := f.take(); len(got) > 0 {
		t.Errorf("a usage error sent %v", got)
	}
	if res := imRunT(t, srv.URL, "", false, "", "--help"); res.code != 0 || !strings.Contains(res.out, "bx import attach <source>") || !strings.Contains(res.out, "bx import upstream") {
		t.Errorf("--help: exit %d\n%s", res.code, res.out)
	}
}

// covers D290 bx — the State column of bx import ls, and the sentences of
// bx import status, for each state.
func TestImportStateWords(t *testing.T) {
	oNow := dcNow
	defer func() { dcNow = oNow }()
	dcNow = func() time.Time { return imNow }
	decode := func(m map[string]any) imItem {
		var it imItem
		if err := json.Unmarshal([]byte(imJSON(m)), &it); err != nil {
			t.Fatal(err)
		}
		return it
	}
	with := func(f func(m map[string]any)) imItem {
		m := imFixItem()
		f(m)
		return decode(m)
	}
	state := func(m map[string]any) map[string]any { return imSub(m, "state") }
	for _, r := range []struct {
		name  string
		it    imItem
		word  string
		lines string
	}{
		{"waiting", decode(imFixItem()), "Installs in 19 hours", "It installs by itself in 19 hours"},
		{"up to date", with(func(m map[string]any) { m["next"] = nil }), "Up to date", ""},
		{"due", with(func(m map[string]any) { imSub(m, "next")["installsAt"] = "2026-12-07T11:00:00Z" }), "Installs soon", "It installs by itself shortly."},
		{"notify", with(func(m map[string]any) { imSub(m, "effective")["mode"] = "notify" }), "Waiting for a person", "It waits for you: bx import update apps/cal installs it."},
		{"installing", with(func(m map[string]any) {
			m["installing"] = map[string]any{"commit": imNext, "by": "xbind", "deploy": 12}
		}), "Installing", "Installing 8c1d2aa (deploy 12)."},
		{"held", with(func(m map[string]any) {
			imSub(m, "import")["hold"] = map[string]any{"commit": imCur, "at": "2026-12-04T10:00:00Z", "by": "user:ana", "why": "rolled back"}
		}), "Held", "Updates are held at 3f2a1c9 since 4 December (rolled back by ana). bx import resume apps/cal resumes them."},
		{"failed", with(func(m map[string]any) {
			state(m)["failed"] = map[string]any{"commit": imNext, "error": "the backend didn't build.", "at": "2026-12-07T10:00:00Z"}
		}), "Failed", "The update to 8c1d2aa didn't go through: the backend didn't build. main keeps running 3f2a1c9. bx import update apps/cal tries again."},
		{"review", with(func(m map[string]any) {
			state(m)["review"] = map[string]any{"commit": imNext, "why": "asks for another partition mode"}
		}), "Waiting for a person", "An update needs a person: 8c1d2aa asks for another partition mode. bx import update apps/cal --to 8c1d2aa installs it."},
		{"pinned", with(func(m map[string]any) {
			imSub(m, "import")["follow"] = map[string]any{"kind": "pin", "name": "v1.2.0"}
			m["next"] = nil
			imSub(state(m), "check")["newerTags"] = []any{"v1.3.0", "v1.2.1"}
		}), "Pinned", "Pinned to v1.2.0: it doesn't update. Newer tags: v1.3.0, v1.2.1. bx import set apps/cal --follow tags follows them."},
		{"unreachable", with(func(m map[string]any) {
			m["next"] = nil
			imSub(state(m), "check")["failures"], imSub(state(m), "check")["error"] = 2, "couldn't reach github.com: no answer"
			imSub(state(m), "check")["next"] = "2026-12-07T13:00:00Z"
		}), "Can't reach the repository", "The last check failed 3 hours ago: couldn't reach github.com: no answer. Next try in 1 hour."},
		{"a reader", decode(map[string]any{"tile": "apps/cal", "import": map[string]any{"spec": "x/y/z", "current": map[string]any{"commit": imCur}},
			"can": map[string]any{"check": false, "update": false, "settings": false}}), "-", ""},
	} {
		if got := imStateWord(r.it); got != r.word {
			t.Errorf("%s: state %q, want %q", r.name, got, r.word)
		}
		lines := strings.Join(imStateLines(r.it), "\n")
		if r.lines == "" && lines != "" || !strings.Contains(lines, r.lines) {
			t.Errorf("%s: lines\n%s\nwant %q", r.name, lines, r.lines)
		}
	}
	for wait, words := range map[string]string{"0s": "install by themselves, with no wait", "24h": "install by themselves, one day after a version is first seen",
		"72h": "install by themselves, 3 days after a version is first seen", "12h": "install by themselves, 12 hours after a version is first seen"} {
		if got := imPolicyWords("auto", wait); got != words {
			t.Errorf("wait %s: %q", wait, got)
		}
	}
}

// covers D290 bx — bx ls and bx status say "imported from <spec>" and the
// version of a tile whose answer carries import, and print exactly what
// they printed before for every other tile.
func TestImportLsAndStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/xbin/components":
			fmt.Fprint(w, `[{"path":"apps/x","runtime":"node","hasIndex":true},`+
				`{"path":"apps/cal","runtime":"go","roles":{"reader":""},"import":{"spec":"github.com/acme/tiles/calendar","version":"v1.2.0","update":true}},`+
				`{"path":"apps/held","import":{"spec":"github.com/acme/held","version":"3f2a1c9","held":true}}]`)
		case "/api/xbin/tile-status":
			if r.URL.Query().Get("component") == "apps/cal" {
				fmt.Fprint(w, `{"component":"apps/cal","import":{"spec":"github.com/acme/tiles/calendar","version":"v1.2.0"},"disk":{"usageBytes":0}}`)
			} else {
				fmt.Fprint(w, `{"component":"apps/x","disk":{"usageBytes":0}}`)
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	env := []string{"XBIN_URL=" + srv.URL, "XBIN_TOKEN=t"}
	dir := t.TempDir()
	out, errOut, code := dlExec(t, dir, env, "ls")
	want := "apps/x                                   node    \n" +
		"apps/cal                                 go       exposes:reader imported from github.com/acme/tiles/calendar, version v1.2.0, an update is available\n" +
		"apps/held                                static   imported from github.com/acme/held, version 3f2a1c9, updates held\n"
	if code != 0 || out != want {
		t.Errorf("bx ls: exit %d\n%q\nwant\n%q\n%s", code, out, want, errOut)
	}
	out, errOut, code = dlExec(t, dir, env, "status", "apps/cal")
	if code != 0 || !strings.HasPrefix(out, "apps/cal\n  code       imported from github.com/acme/tiles/calendar, version v1.2.0\n  backend    not running\n") {
		t.Errorf("bx status apps/cal: exit %d\n%s%s", code, out, errOut)
	}
	out, errOut, code = dlExec(t, dir, env, "status", "apps/x")
	if code != 0 || out != "apps/x\n  backend    not running\n  disk       0B\n" {
		t.Errorf("bx status apps/x: exit %d\n%q%s", code, out, errOut)
	}
}
