package broker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/gitsrc/gittest"
	"github.com/xbin-dev/xbin/internal/imports"
	"github.com/xbin-dev/xbin/internal/users"
)

func (x *e2e) grant(user, tile, level string) {
	x.t.Helper()
	if err := x.st.GrantTile(user, tile, level); err != nil {
		x.t.Fatal(err)
	}
}

// alertKinds are the imports alerts GET /alerts shows id for tile.
func (x *e2e) alertKinds(id, tile string) []string {
	x.t.Helper()
	_, out := x.do(x.b.apiAlerts, id, "GET", "/alerts", "")
	var kinds []string
	for _, a := range out["alerts"].([]any) {
		m := a.(map[string]any)
		if m["tile"] == tile && strings.HasPrefix(fmt.Sprint(m["kind"]), "import-") {
			kinds = append(kinds, fmt.Sprint(m["kind"]))
		}
	}
	return kinds
}

func (x *e2e) act(id, route, body string) (int, map[string]any) {
	x.t.Helper()
	var code int
	var out map[string]any
	switch route {
	case "update":
		code, out = x.do(x.b.apiImportsUpdate, id, "POST", "/imports/update", body)
	case "settings":
		code, out = x.do(x.b.apiImportsSettings, id, "POST", "/imports/settings", body)
	case "fetch":
		code, out = x.do(x.b.apiImportsFetch, id, "POST", "/imports/fetch", body)
	case "detach":
		code, out = x.do(x.b.apiImportsDetach, id, "POST", "/imports/detach", body)
	default:
		x.t.Fatalf("no act %s", route)
	}
	x.settle()
	return code, out
}

// covers D289 — the wait and its clock: a version is installed once this
// workspace has seen it for the tile's wait, counted from when a check
// first saw it — not before, and by itself, at the wait's end.
func TestImportE2EWaitThenInstall(t *testing.T) {
	x := newE2E(t)
	x.importAs("mallory", "calendar", "apps/cal", `,"policy":{"mode":"auto","wait":"24h"}`)
	c1, _ := x.running("apps/cal")
	c2 := x.repo.Commit(t, map[string]string{"calendar/index.html": "<h1>week 2</h1>\n"}, gittest.Msg("Add the week view"))
	seenAt := x.clk.Now()
	_, item := x.check("mallory", "apps/cal", true)
	next, _ := item["next"].(map[string]any)
	if next == nil || next["commit"] != c2 || next["installsAt"] != seenAt.Add(24*time.Hour).UTC().Format(time.RFC3339) || item["deploy"] != nil {
		t.Fatalf("after the check: %v", item)
	}
	x.advance(23 * time.Hour)
	if commit, _ := x.running("apps/cal"); commit != c1 {
		t.Fatalf("installed before its wait ended: %s", commit)
	}
	x.advance(2 * time.Hour)
	if commit, _ := x.running("apps/cal"); commit != c2 {
		t.Fatalf("not installed once its wait ended: %s", commit)
	}
	if rec := x.dp.Lookup("apps/cal").Record.Import; rec.Current.By != imports.By {
		t.Errorf("installed by %q, want xbind", rec.Current.By)
	}
}

// covers D289 — a retracted version is never installed: a force-push that
// takes back the waiting commit drops it when its wait ends, and main stays.
func TestImportE2EForcePushRetracts(t *testing.T) {
	x := newE2E(t)
	x.importAs("mallory", "calendar", "apps/cal", `,"policy":{"mode":"auto","wait":"24h"}`)
	c1, cp1 := x.running("apps/cal")
	c2 := x.repo.Commit(t, map[string]string{"calendar/index.html": "<h1>oops</h1>\n"}, gittest.Msg("A bad release"))
	if _, item := x.check("mallory", "apps/cal", true); item["next"].(map[string]any)["commit"] != c2 {
		t.Fatalf("the check didn't see it: %v", item)
	}
	x.repo.ForcePush(t, "main", c1)
	x.advance(30 * time.Hour)
	if commit, cp := x.running("apps/cal"); commit != c1 || cp != cp1 {
		t.Fatalf("a retracted version moved main: %s %s", commit, cp)
	}
	if _, item := x.item("mallory", "apps/cal"); item["next"] != nil || len(item["state"].(map[string]any)["seen"].([]any)) != 0 {
		t.Errorf("the retracted version still waits: %v", item)
	}
}

// covers D289 — an install that doesn't go through leaves main where it
// was, marks the version failed, and tells the tile's managers — an alert
// and one push — and nobody else: not its writer, not its reader. A person
// can try again; xbind doesn't by itself.
func TestImportE2EFailedInstallTellsManagers(t *testing.T) {
	if confine.Isolated() {
		t.Skip("this host runs tiles isolated: a backend installs here (the daemon's suite covers a build that fails)")
	}
	x := newE2E(t)
	x.importAs("mallory", "calendar", "apps/cal", "")
	x.grant("wendy", "apps/cal", users.LevelWrite)
	x.grant("rita", "apps/cal", users.LevelRead)
	c1, cp1 := x.running("apps/cal")
	// a version that needs a backend, on a host that runs nothing isolated
	c2 := x.repo.Commit(t, map[string]string{"calendar/xbin.json": `{"title":"Calendar","runtime":"go"}`, "calendar/main.go": "package main\n"},
		gittest.Msg("SECRET-SUBJECT: move to Go"))
	code, item := x.check("wendy", "apps/cal", true) // a writer's check applies the policy: xbind installs, and it fails
	if code != 200 {
		t.Fatalf("the writer's check: %d %v", code, item)
	}
	if commit, cp := x.running("apps/cal"); commit != c1 || cp != cp1 {
		t.Fatalf("a failed install moved main: %s", commit)
	}
	_, it := x.item("mallory", "apps/cal")
	failed, _ := it["state"].(map[string]any)["failed"].(map[string]any)
	if failed == nil || failed["commit"] != c2 || !strings.Contains(fmt.Sprint(failed["error"]), "isolated") {
		t.Fatalf("the item after a failed install: %v", it)
	}
	if got := x.alertKinds("mallory", "apps/cal"); len(got) != 1 || got[0] != imports.AlertFailed {
		t.Errorf("the manager's alerts: %v", got)
	}
	for _, who := range []string{"wendy", "rita", "olly"} {
		if got := x.alertKinds(who, "apps/cal"); len(got) != 0 {
			t.Errorf("%s, who doesn't manage apps/cal, is alerted: %v", who, got)
		}
	}
	pushes := x.pushes.all()
	if len(pushes) != 2 || !strings.HasPrefix(pushes[0], "owner tile.import-failed") || !strings.HasPrefix(pushes[1], "mallory tile.import-failed") {
		t.Errorf("the pushes: %v", pushes)
	}
	// not retried by itself; told once
	x.advance(48 * time.Hour)
	if commit, _ := x.running("apps/cal"); commit != c1 || len(x.pushes.all()) != 2 {
		t.Errorf("after two days: main %s, pushes %v", commit, x.pushes.all())
	}
	// what a reader learns of it: the source and what runs, nothing of the update
	_, rit := x.item("rita", "apps/cal")
	raw, _ := json.Marshal(rit)
	if strings.Contains(string(raw), "SECRET-SUBJECT") || strings.Contains(string(raw), c2) || rit["state"] != nil {
		t.Errorf("a reader's item tells of the failed update: %s", raw)
	}
	if info := x.b.importInfo("apps/cal"); info == nil || !info.Update {
		t.Errorf("/components' import for the managers: %+v", info)
	}
}

// covers D289 — mode notify tells the managers and installs nothing; Update
// now (as the person who saw main run c1) installs it, as theirs; an
// expect that no longer holds is refused (moved), and nothing is installed.
func TestImportE2ENotifyThenUpdateNow(t *testing.T) {
	x := newE2E(t)
	x.importAs("mallory", "calendar", "apps/cal", `,"policy":{"mode":"notify"}`)
	c1, _ := x.running("apps/cal")
	c2 := x.repo.Commit(t, map[string]string{"calendar/index.html": "<h1>week 2</h1>\n"}, gittest.Msg("Add the week view"))
	x.check("mallory", "apps/cal", true)
	x.advance(72 * time.Hour)
	if commit, _ := x.running("apps/cal"); commit != c1 {
		t.Fatalf("mode notify installed %s", commit)
	}
	if got := x.alertKinds("mallory", "apps/cal"); len(got) != 1 || got[0] != imports.AlertUpdate {
		t.Errorf("the manager's alerts: %v", got)
	}
	if p := x.pushes.all(); len(p) != 2 || !strings.Contains(p[1], "mallory tile.import-update") {
		t.Errorf("the pushes: %v", p)
	}
	if code, out := x.act("mallory", "update", `{"tile":"apps/cal","expect":"`+c2+`"}`); code != 409 || out["refusal"] != "moved" {
		t.Fatalf("an expect that doesn't hold: %d %v", code, out)
	}
	if code, out := x.act("wendy", "update", `{"tile":"apps/cal"}`); code != 403 {
		t.Fatalf("someone who doesn't manage it: %d %v", code, out)
	}
	code, out := x.act("mallory", "update", `{"tile":"apps/cal","expect":"`+c1+`"}`)
	if code != 200 {
		t.Fatalf("update now: %d %v", code, out)
	}
	x.finish("apps/cal", out)
	rec := x.dp.Lookup("apps/cal").Record.Import
	if rec.Current.Commit != c2 || rec.Current.By != "user:mallory" {
		t.Fatalf("after update now: %+v", rec.Current)
	}
	if got := x.alertKinds("mallory", "apps/cal"); len(got) != 0 {
		t.Errorf("the alert stayed: %v", got)
	}
}

// covers D289 — roll back names a version the tile ran: it is installed
// and updates are held there (a check sees the newer one and installs
// nothing); Resume lets it install. A commit the tile never ran is refused,
// even one the repository serves: a host may hand out any commit by its id.
func TestImportE2ERollBackHoldResume(t *testing.T) {
	x := newE2E(t)
	x.importAs("mallory", "calendar", "apps/cal", "")
	c1, _ := x.running("apps/cal")
	c2 := x.repo.Commit(t, map[string]string{"calendar/index.html": "<h1>week 2</h1>\n"}, gittest.Msg("Add the week view"))
	x.finish("apps/cal", func() map[string]any { _, it := x.check("mallory", "apps/cal", true); return it }())
	if commit, _ := x.running("apps/cal"); commit != c2 {
		t.Fatalf("premise: c2 installed, main runs %s", commit)
	}
	elsewhere := x.repo.Commit(t, map[string]string{"calendar/index.html": "<h1>a fork's</h1>\n"}, gittest.On("other"), gittest.Msg("Never published"))
	for _, to := range []string{elsewhere, short(elsewhere), "0123456789abcdef0123456789abcdef01234567", "v9"} {
		if code, out := x.act("mallory", "update", `{"tile":"apps/cal","to":"`+to+`"}`); code != 400 || out["refusal"] != "unknown-version" {
			t.Errorf("update to %s, which it never ran: %d %v", to, code, out)
		}
	}
	code, out := x.act("mallory", "update", `{"tile":"apps/cal","to":"`+short(c1)+`"}`)
	if code != 200 {
		t.Fatalf("roll back: %d %v", code, out)
	}
	x.finish("apps/cal", out)
	rec := x.dp.Lookup("apps/cal").Record.Import
	if rec.Current.Commit != c1 || rec.Hold == nil || rec.Hold.Why != "rolled back" || rec.Hold.By != "user:mallory" || rec.Hold.Commit != c1 {
		t.Fatalf("after the roll back: %+v %+v", rec.Current, rec.Hold)
	}
	x.advance(time.Minute) // past the last check's answer: this one asks the repository
	_, it := x.check("mallory", "apps/cal", true)
	if commit, _ := x.running("apps/cal"); commit != c1 {
		t.Fatalf("a held import installed: %s", commit)
	}
	if next, _ := it["next"].(map[string]any); next == nil || next["commit"] != c2 || next["installsAt"] != nil {
		t.Errorf("held: %v", it)
	}
	code, out = x.act("mallory", "settings", `{"tile":"apps/cal","hold":false}`)
	if code != 200 || out["import"].(map[string]any)["hold"] != nil {
		t.Fatalf("resume: %d %v", code, out)
	}
	x.advance(time.Minute)
	if commit, _ := x.running("apps/cal"); commit != c2 {
		t.Fatalf("after resume main runs %s, want %s", commit, c2)
	}
	// hold by a setting, and its end
	if code, out := x.act("mallory", "settings", `{"tile":"apps/cal","hold":true}`); code != 200 || out["import"].(map[string]any)["hold"] == nil {
		t.Fatalf("hold: %d %v", code, out)
	}
	if code, out := x.act("wendy", "settings", `{"tile":"apps/cal","hold":false}`); code != 403 {
		t.Errorf("a resume by someone who doesn't manage it: %d %v", code, out)
	}
}

// covers D289 — settings: a tile's own policy (notify: told, nothing
// installed), what it follows (checked at once, the new head installs at
// once; a branch the repository doesn't publish changes nothing), and a
// version fetched for the diff without being deployed.
func TestImportE2ESettings(t *testing.T) {
	x := newE2E(t)
	x.importAs("mallory", "calendar", "apps/cal", "")
	c1, _ := x.running("apps/cal")
	code, out := x.act("mallory", "settings", `{"tile":"apps/cal","policy":{"mode":"notify","wait":""}}`)
	if code != 200 || out["effective"].(map[string]any)["mode"] != "notify" {
		t.Fatalf("notify: %d %v", code, out)
	}
	c2 := x.repo.Commit(t, map[string]string{"calendar/index.html": "<h1>week 2</h1>\n"}, gittest.Msg("Add the week view"))
	x.check("mallory", "apps/cal", true)
	if commit, _ := x.running("apps/cal"); commit != c1 || len(x.alertKinds("mallory", "apps/cal")) != 1 {
		t.Fatalf("notify: main %s, alerts %v", commit, x.alertKinds("mallory", "apps/cal"))
	}
	code, out = x.act("mallory", "fetch", `{"tile":"apps/cal","commit":"`+short(c2)+`"}`)
	if cp, _ := out["checkpoint"].(string); code != 200 || !strings.HasPrefix(cp, "c:") {
		t.Fatalf("fetch: %d %v", code, out)
	}
	if commit, _ := x.running("apps/cal"); commit != c1 {
		t.Fatalf("a fetch deployed: %s", commit)
	}
	if code, out := x.act("mallory", "settings", `{"tile":"apps/cal","policy":{"mode":"sometimes"}}`); code != 400 || out["refusal"] != "invalid" {
		t.Errorf("a mode that is no setting: %d %v", code, out)
	}
	if code, out := x.act("mallory", "settings", `{"tile":"apps/cal","follow":{"kind":"branch","name":"nowhere"}}`); code != 400 || out["refusal"] != "unknown-version" {
		t.Errorf("a branch it doesn't publish: %d %v", code, out)
	}
	c3 := x.repo.Commit(t, map[string]string{"calendar/index.html": "<h1>beta</h1>\n"}, gittest.On("beta"), gittest.Msg("Try a beta"))
	code, out = x.act("mallory", "settings", `{"tile":"apps/cal","follow":{"kind":"branch","name":"beta"}}`)
	if code != 200 {
		t.Fatalf("follow beta: %d %v", code, out)
	}
	x.finish("apps/cal", out)
	if commit, _ := x.running("apps/cal"); commit != c3 {
		t.Fatalf("after following beta main runs %s, want %s", commit, c3)
	}
	if f := x.dp.Lookup("apps/cal").Record.Import.Follow; f.Kind != "branch" || f.Name != "beta" {
		t.Errorf("follows %+v", f)
	}
}

// covers D288 D289 — the lock: no code move onto an imported tile's main,
// for a workspace admin either; stop following ends it, and the tile is an
// ordinary one whose main is pinned — its state and stage gone, the lock
// gone, GET /imports no longer listing it.
func TestImportE2ELockAndDetach(t *testing.T) {
	x := newE2E(t)
	x.importAs("mallory", "calendar", "apps/cal", "")
	admin := auth.Principal{Owner: true}
	locked := func(op deployments.Op, body string) error {
		req, ok := deployments.NewRequest(op)
		if !ok {
			t.Fatalf("no op %s", op)
		}
		if err := json.Unmarshal([]byte(body), req); err != nil {
			t.Fatal(err)
		}
		_, err := x.dp.Do(context.Background(), admin, op, req)
		return err
	}
	isLock := func(err error) bool {
		var e *deployments.Error
		return errors.As(err, &e) && e.Refusal == deployments.RefusalImported && e.Status == 409
	}
	ops := []struct {
		op   deployments.Op
		body string
	}{
		{deployments.OpDeploy, `{"tile":"apps/cal","deployment":"main","dryRun":true}`},
		{deployments.OpRollback, `{"tile":"apps/cal","deployment":"main","dryRun":true}`},
		{deployments.OpReloadNow, `{"tile":"apps/cal","dryRun":true}`},
		{deployments.OpResume, `{"tile":"apps/cal","deployment":"main","dryRun":true}`},
		{deployments.OpAttach, `{"tile":"apps/cal","deployment":"main","dryRun":true}`},
		{deployments.OpPromote, `{"tile":"apps/cal","from":"dev","to":"main","dryRun":true}`},
		{deployments.OpProtect, `{"tile":"apps/cal","on":true,"dryRun":true}`},
	}
	for _, o := range ops {
		if err := locked(o.op, o.body); !isLock(err) {
			t.Errorf("%s onto an imported tile's main, as an admin: %v", o.op, err)
		}
	}
	if code, _ := x.act("wendy", "detach", `{"tile":"apps/cal"}`); code != 403 {
		t.Errorf("a detach by someone who doesn't manage it: %d", code)
	}
	if code, out := x.act("mallory", "detach", `{"tile":"apps/cal"}`); code != 200 || out["tile"] != "apps/cal" {
		t.Fatalf("detach: %d %v", code, out)
	}
	rec := x.dp.Lookup("apps/cal").Record
	if rec.Import != nil || rec.Deployments["main"].Checkpoint == nil {
		t.Fatalf("after detach: %+v", rec)
	}
	for _, o := range ops {
		if err := locked(o.op, o.body); isLock(err) {
			t.Errorf("%s after detach is still locked", o.op)
		}
	}
	if code, _ := x.item("mallory", "apps/cal"); code != 404 {
		t.Errorf("GET /imports?tile= after detach: %d", code)
	}
	if x.svc.Store().Exists("apps/cal") || x.b.importInfo("apps/cal") != nil {
		t.Errorf("the import's state stayed")
	}
	if code, out := x.check("mallory", "apps/cal", true); code != 404 || out["refusal"] == nil {
		t.Errorf("a check after detach: %d %v", code, out)
	}
}

// covers D289 — two folders of one repository are two imports: a commit
// that changes one folder installs there and moves the other's version
// with a deploy that builds nothing, its files unchanged.
func TestImportE2ETwoFoldersOneRepository(t *testing.T) {
	x := newE2E(t)
	x.importAs("mallory", "calendar", "apps/cal", "")
	x.importAs("mallory", "mail", "apps/mail", "")
	_, calCP := x.running("apps/cal")
	_, mailCP := x.running("apps/mail")
	c2 := x.repo.Commit(t, map[string]string{"mail/index.html": "<h1>outbox</h1>\n"}, gittest.Msg("Mail: an outbox"))
	for _, tile := range []string{"apps/cal", "apps/mail"} {
		_, it := x.check("mallory", tile, true)
		x.finish(tile, it)
	}
	calCommit, calCP2 := x.running("apps/cal")
	mailCommit, mailCP2 := x.running("apps/mail")
	if calCommit != c2 || calCP2 != calCP {
		t.Errorf("apps/cal: %s %s (was %s)", calCommit, calCP2, calCP)
	}
	if mailCommit != c2 || mailCP2 == mailCP || x.served("apps/mail", "index.html") != "<h1>outbox</h1>\n" {
		t.Errorf("apps/mail: %s %s", mailCommit, mailCP2)
	}
	if got := x.served("apps/cal", "index.html"); got != "<h1>week 1</h1>\n" {
		t.Errorf("apps/cal serves %q", got)
	}
}

// covers D289 spec §1a — a release is a version tag: a folder whose
// releases are tagged calendar-v1.2.0 (release-please's form) is imported
// following those tags when no follow is named; a commit on the branch
// installs nothing, a new release installs; another tile's release in the
// same repository is no version of this one.
func TestImportE2EFollowsReleaseTags(t *testing.T) {
	x := newE2E(t)
	first := x.repo.Head(t, "main")
	x.repo.Tag(t, "calendar-v1.0.0", first)
	x.repo.Tag(t, "mail-v3.0.0", first)
	// the look-up names the releases' prefix, also when the text asks for the branch (D290's Follows offers both)
	for _, at := range []string{"", "@main"} {
		code, r := x.do(x.b.apiImportsResolve, "mallory", "GET", "/imports/resolve?source="+url.QueryEscape(x.source("calendar")+at), "")
		tags, _ := r["tags"].([]any)
		if code != 200 || r["tagPrefix"] != "calendar-" || len(tags) != 1 || tags[0] != "calendar-v1.0.0" {
			t.Fatalf("resolve%s of a folder with releases: %d %v", at, code, r)
		}
	}
	out := x.importAs("mallory", "calendar", "apps/cal", "")
	im := out["import"].(map[string]any)
	if f := im["follow"].(map[string]any); f["kind"] != "tags" || f["name"] != "calendar-" || im["current"].(map[string]any)["tag"] != "calendar-v1.0.0" {
		t.Fatalf("an import of a folder with releases: %v", im)
	}
	c2 := x.repo.Commit(t, map[string]string{"calendar/index.html": "<h1>unreleased</h1>\n"}, gittest.Msg("Work in progress"))
	x.check("mallory", "apps/cal", true)
	if commit, _ := x.running("apps/cal"); commit != first {
		t.Fatalf("a commit that is no release installed: %s", commit)
	}
	x.repo.Tag(t, "mail-v3.1.0", c2)
	x.advance(time.Minute)
	if _, it := x.check("mallory", "apps/cal", true); it["next"] != nil {
		t.Fatalf("another tile's release is a version of this one: %v", it)
	}
	c3 := x.repo.Commit(t, map[string]string{"calendar/index.html": "<h1>week 2</h1>\n"}, gittest.Msg("Release 1.1"))
	x.repo.Tag(t, "calendar-v1.1.0", c3)
	x.advance(time.Minute)
	_, it := x.check("mallory", "apps/cal", true)
	x.finish("apps/cal", it)
	rec := x.dp.Lookup("apps/cal").Record.Import
	if rec.Current.Commit != c3 || rec.Current.Tag != "calendar-v1.1.0" {
		t.Fatalf("the new release: %+v", rec.Current)
	}
	if info := x.b.importInfo("apps/cal"); info == nil || info.Version != "calendar-v1.1.0" {
		t.Errorf("/components' import: %+v", info)
	}
}

// covers D289 — a pinned import never updates and is never checked by the
// timer; a person's check tells which newer version tags exist (newerTags,
// where the Source section reads them), and Update now is refused.
func TestImportE2EPinnedNewerTags(t *testing.T) {
	x := newE2E(t)
	first := x.repo.Head(t, "main")
	x.repo.Tag(t, "v1.0.0", first)
	x.importAs("mallory", "calendar", "apps/cal", `,"follow":{"kind":"pin","name":"v1.0.0"}`)
	c2 := x.repo.Commit(t, map[string]string{"calendar/index.html": "<h1>week 2</h1>\n"})
	x.repo.Tag(t, "v1.1.0", c2)
	x.advance(72 * time.Hour)
	if commit, _ := x.running("apps/cal"); commit != first {
		t.Fatalf("a pinned import moved: %s", commit)
	}
	_, it := x.check("mallory", "apps/cal", true)
	if tags, _ := it["newerTags"].([]any); len(tags) != 1 || tags[0] != "v1.1.0" {
		t.Errorf("a pin's newer tags: %v", it)
	}
	if code, out := x.act("mallory", "update", `{"tile":"apps/cal","to":"v1.1.0"}`); code != 409 || out["refusal"] != "pinned" {
		t.Errorf("update of a pinned import: %d %v", code, out)
	}
}

// covers D289 — found by a run against a real repository: in a repository
// of several tiles most commits and release tags leave a tile's folder as
// it was, and versions with the same files are one checkpoint. A tile
// follows the branch (c2, a commit to another folder), then the version
// tags (v1.0.0, c1: the same files), then the branch again; each install
// has a deploy-log entry naming its own commit, and Update to v1.0.0 — a
// version it ran a moment ago — rolls back to it and holds there.
func TestImportE2ERollBackToAVersionWithTheSameFiles(t *testing.T) {
	x := newE2E(t)
	c1 := x.repo.Head(t, "main")
	x.repo.Tag(t, "v1.0.0", c1)
	c2 := x.repo.Commit(t, map[string]string{"mail/index.html": "<h1>outbox</h1>\n"}, gittest.Msg("Mail: an outbox"))
	x.importAs("mallory", "calendar", "apps/cal", `,"follow":{"kind":"branch","name":"main"}`)
	_, cp := x.running("apps/cal")
	for _, step := range []struct{ follow, commit string }{{`{"kind":"tags","name":""}`, c1}, {`{"kind":"branch","name":"main"}`, c2}} {
		code, out := x.act("mallory", "settings", `{"tile":"apps/cal","follow":`+step.follow+`}`)
		if code != 200 {
			t.Fatalf("follow %s: %d %v", step.follow, code, out)
		}
		x.finish("apps/cal", out)
		if commit, now := x.running("apps/cal"); commit != step.commit || now != cp {
			t.Fatalf("after following %s main runs %s at %s, want %s at %s", step.follow, commit, now, step.commit, cp)
		}
	}
	logged := func() (out []string) {
		entries, _ := x.dp.Log(context.Background(), "apps/cal", "main", 0, 0)
		for _, e := range entries {
			if e.Import == nil {
				out = append(out, e.How+" naming nothing")
				continue
			}
			out = append(out, e.How+" "+short(e.Import.Commit)+" "+e.Import.Tag)
		}
		return out
	}
	if got, want := logged(), []string{"import " + short(c2) + " ", "import " + short(c1) + " v1.0.0", "import " + short(c2) + " "}; !slices.Equal(got, want) {
		t.Errorf("the deploy log names %q, want %q", got, want)
	}
	code, out := x.act("mallory", "update", `{"tile":"apps/cal","to":"v1.0.0"}`)
	if code != 200 {
		t.Fatalf("roll back to v1.0.0, which it ran: %d %v", code, out)
	}
	x.finish("apps/cal", out)
	rec := x.dp.Lookup("apps/cal").Record.Import
	if rec.Current.Commit != c1 || rec.Current.Tag != "v1.0.0" || rec.Hold == nil || rec.Hold.Why != "rolled back" || rec.Hold.Commit != c1 {
		t.Fatalf("after the roll back: %+v %+v", rec.Current, rec.Hold)
	}
	if got := logged(); len(got) != 4 || got[0] != "import "+short(c1)+" v1.0.0" {
		t.Errorf("after the roll back the deploy log names %q", got)
	}
}
