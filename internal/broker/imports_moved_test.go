package broker

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/gitsrc"

	"github.com/xbin-dev/xbin/internal/gitsrc/gittest"
	"github.com/xbin-dev/xbin/internal/imports"
)

// The review of 2026-12-07, finding 3, through the routes: a repository
// renamed on its host after the import (a real git host's redirect, the
// real gitsrc, plane and update service). The checks install nothing and
// the managers are told once; Follow it there with a stale address is
// refused naming the right one, by a reader forbidden, by the manager
// done — the record's address is the new one, the next version installs,
// and a roll back reaches the version it ran before the move.
func TestImportMovedEndToEnd(t *testing.T) {
	x := newE2E(t)
	x.importAs("mallory", "calendar", "apps/cal", "")
	first, _ := x.running("apps/cal")
	renamed := x.git.Rename(t, "acme/tiles", "acme/tiles-new")
	next := renamed.Commit(t, map[string]string{"calendar/index.html": "<h1>week 2</h1>\n"}, gittest.Msg("Second release"), gittest.At(time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)))
	to := x.git.URL + "/acme/tiles-new.git//calendar" // (an http source keeps its address as its spec)

	code, out := x.do(x.b.apiImportsCheck, "mallory", "POST", "/imports/check", `{"tile":"apps/cal"}`)
	st, _ := out["state"].(map[string]any)
	moved, _ := st["moved"].(map[string]any)
	if code != 200 || moved == nil || moved["to"] != to || moved["url"] != x.git.URL+"/acme/tiles-new.git" || out["deploy"] != nil {
		t.Fatalf("the check: %d %v", code, out)
	}
	x.advance(72 * time.Hour)
	if commit, _ := x.running("apps/cal"); commit != first {
		t.Fatalf("main runs %s: installed from an address that redirects", commit)
	}
	n := 0
	for _, p := range x.pushes.all() {
		if strings.HasPrefix(p, "mallory tile."+imports.AlertMoved) { // once per manager
			n++
		}
	}
	if n != 1 {
		t.Errorf("pushes of the move: %v", x.pushes.all())
	}

	code, out = x.do(x.b.apiImportsMoved, "mallory", "POST", "/imports/moved", `{"tile":"apps/cal","to":"`+x.git.URL+`/acme/elsewhere.git//calendar"}`)
	if code != 409 || out["refusal"] != "moved" || out["to"] != to {
		t.Errorf("a stale address: %d %v", code, out)
	}
	if code, out = x.do(x.b.apiImportsMoved, "rita", "POST", "/imports/moved", `{"tile":"apps/cal","to":"`+to+`"}`); code != 403 && code != 404 {
		t.Errorf("a reader follows it: %d %v", code, out)
	}
	if code, _ = x.do(x.b.apiImportsMoved, "mallory", "POST", "/imports/moved", `{"tile":"apps/cal"}`); code != 400 {
		t.Errorf("neither to nor stay: %d", code)
	}
	code, out = x.do(x.b.apiImportsMoved, "mallory", "POST", "/imports/moved", `{"tile":"apps/cal","to":"`+to+`"}`)
	im, _ := out["import"].(map[string]any)
	if code != 200 || im["url"] != x.git.URL+"/acme/tiles-new.git" || im["spec"] != to || !strings.Contains(strings.Join(movedFromOf(im["movedFrom"]), " "), "/acme/tiles.git//calendar") {
		t.Fatalf("Follow it there: %d %v", code, out)
	}
	x.advance(time.Minute)
	waitRunning(t, x, "apps/cal", next)
	// a roll back to the version it ran before the move
	code, out = x.do(x.b.apiImportsUpdate, "mallory", "POST", "/imports/update", `{"tile":"apps/cal","to":"`+first+`"}`)
	if code != 200 {
		t.Fatalf("roll back to %s: %d %v", first[:7], code, out)
	}
	x.waitDeploy("apps/cal", int64(out["deploy"].(float64)))
	if commit, _ := x.running("apps/cal"); commit != first {
		t.Errorf("rolled back to %s", commit)
	}
}

func movedFromOf(v any) []string {
	var out []string
	s, _ := v.([]any)
	for _, e := range s {
		if s, ok := e.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func waitRunning(t *testing.T, x *e2e, tile, commit string) {
	t.Helper()
	deadline := time.Now().Add(time.Minute)
	for time.Now().Before(deadline) {
		x.settle()
		if c, _ := x.running(tile); c == commit {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	c, _ := x.running(tile)
	t.Fatalf("%s runs %s, want %s", tile, c, commit)
}

// The review of 2026-12-07, finding 9: POST /imports imports the commit the
// look-up showed or nothing — another one named now is 409 moved, and
// nothing is made; a commit that isn't a whole id is 400.
func TestImportCreateBindsTheCommitItShowed(t *testing.T) {
	b, st, _, src := importFx(t)
	mallory := principalFor(t, st, "mallory")
	src.add(srcStatic, "", map[string]string{"xbin.json": `{"title":"Calendar"}`, "index.html": "<h1>cal</h1>\n"})
	look := answerOf(t, call(t, b.apiImportsResolve, mallory, "GET", "/imports/resolve?source="+srcStatic, "", nil))
	shown := look["version"].(map[string]any)["commit"].(string)
	src.add(srcStatic, "", map[string]string{"index.html": "<h1>cal, changed</h1>\n"}) // the repository moves on
	w := call(t, b.apiImportsCreate, mallory, "POST", "/imports", `{"source":"`+srcStatic+`","path":"apps/cal","commit":"`+shown+`"}`, nil)
	if out := answerOf(t, w); w.Code != 409 || out["refusal"] != "moved" || !strings.Contains(out["error"].(string), "which you looked at") {
		t.Fatalf("a stale commit: %d %v", w.Code, out)
	}
	if _, ok := b.Reg.Component("apps/cal"); ok {
		t.Fatal("a tile was made")
	}
	if w := call(t, b.apiImportsCreate, mallory, "POST", "/imports", `{"source":"`+srcStatic+`","path":"apps/cal","commit":"abc"}`, nil); w.Code != 400 {
		t.Errorf("a short commit: %d %s", w.Code, w.Body)
	}
	look = answerOf(t, call(t, b.apiImportsResolve, mallory, "GET", "/imports/resolve?source="+srcStatic, "", nil))
	now := look["version"].(map[string]any)["commit"].(string)
	if w := call(t, b.apiImportsCreate, mallory, "POST", "/imports", `{"source":"`+srcStatic+`","path":"apps/cal","commit":"`+now+`"}`, nil); w.Code != 200 {
		t.Errorf("the commit shown: %d %s", w.Code, w.Body)
	}
}

// The review of 2026-12-07, finding 4: a line a person's agent wrote is
// applied with exact — the look-up must end on the repository the line
// showed. A move followed, or a go-import page naming a repository on
// another host, is refused (409 elsewhere, nothing made) with a sentence
// that sends the person to the create dialog; the same source without
// exact (the person's own dialog) imports where it is.
func TestImportExactRefusesWhatTheLineDidntShow(t *testing.T) {
	b, st, _, src := importFx(t)
	mallory := principalFor(t, st, "mallory")
	src.add(srcStatic, "", map[string]string{"xbin.json": `{"title":"Calendar"}`, "index.html": "<h1>cal</h1>\n"})
	src.add("go.acme.dev/cal", "", map[string]string{"xbin.json": `{"title":"Vanity"}`, "index.html": "<h1>v</h1>\n"})
	src.movedTo = map[string]string{srcStatic: "https://example.com/acme/cal-2"}
	src.urls = map[string]string{"go.acme.dev/cal": "https://github.com/acme/mono"}
	for _, c := range []struct{ source, path, says string }{
		{srcStatic, "apps/a", "answers at example.com/acme/cal-2"},
		{"go.acme.dev/cal", "apps/b", "go.acme.dev names its repository at github.com"},
	} {
		w := call(t, b.apiImportsCreate, mallory, "POST", "/imports", `{"source":"`+c.source+`","path":"`+c.path+`","exact":true}`, nil)
		out := answerOf(t, w)
		if w.Code != 409 || out["refusal"] != "elsewhere" || !strings.Contains(out["error"].(string), c.says) ||
			!strings.Contains(out["error"].(string), "Nothing was applied: import it from Create a new tile, Import from git") {
			t.Errorf("%s: %d %v", c.source, w.Code, out)
		}
		if _, ok := b.Reg.Component(c.path); ok {
			t.Errorf("%s: a tile was made", c.source)
		}
	}
	w := call(t, b.apiImportsCreate, mallory, "POST", "/imports", `{"source":"`+srcStatic+`","path":"apps/a"}`, nil)
	if out := answerOf(t, w); w.Code != 200 || out["import"].(map[string]any)["url"] != "https://example.com/acme/cal-2" {
		t.Errorf("without exact, where it is: %d %v", w.Code, out)
	}
}

// The review of 2026-12-07, finding 10: a named sign-in is judged against
// where the look-up ends — a draft made for the host a private repository
// moved to fits the import of its old address, which is recorded at the
// new one; one for the old host doesn't.
func TestSignInFitsWhereTheRepositoryIs(t *testing.T) {
	x := newSignInFx(t)
	mallory := principalFor(t, x.st, "mallory")
	fake := x.src.ImportSource.(*fakeSource)
	fake.movedTo = map[string]string{srcStatic: "https://git.moved.example/acme/cal"}
	code, out, _ := x.do(t, x.b.apiSignInsMake, mallory, "POST", "/imports/signins", `{"kind":"token","scope":"draft","source":"git.moved.example/acme/cal","secret":"x"}`, nil)
	if code != 201 {
		t.Fatalf("%d %v", code, out)
	}
	id := out["signin"].(map[string]any)["id"].(string)
	code, out, _ = x.do(t, x.b.apiImportsCreate, mallory, "POST", "/imports", `{"source":"`+srcStatic+`","dryRun":true,"signin":"`+id+`"}`, nil)
	if code != 200 || out["import"].(map[string]any)["url"] != "https://git.moved.example/acme/cal" {
		t.Errorf("the dry run with a sign-in for where it is: %d %v", code, out)
	}
	code, out, _ = x.do(t, x.b.apiSignInsMake, mallory, "POST", "/imports/signins", `{"kind":"token","scope":"draft","source":"`+srcStatic+`","secret":"x"}`, nil)
	if code != 201 {
		t.Fatalf("%d %v", code, out)
	}
	old := out["signin"].(map[string]any)["id"].(string)
	if code, out, _ = x.do(t, x.b.apiImportsCreate, mallory, "POST", "/imports", `{"source":"`+srcStatic+`","dryRun":true,"signin":"`+old+`"}`, nil); code == 200 {
		t.Errorf("a sign-in for the host it left: %d %v", code, out)
	}
}

// The review of 2026-12-07, finding 4, end to end: a person's agent
// proposes importing a folder (the line shows the host it was written
// for); the repository moves before the person applies it. The line is
// applied exact: refused, nothing made, the person sent to the create
// dialog — never imported from an address the line didn't show.
func TestAgentImportLineRefusedWhereTheRepositoryMoved(t *testing.T) {
	w, x := agentImportWorld(t)
	_, alice := w.session("alice")
	cs := w.plan(t, "alice", `[{"kind":"tile.import","args":{"source":"`+x.source("agenda")+`","name":"apps/agenda"},"why":"your agenda"}]`)
	x.git.Rename(t, "acme/tiles", "acme/tiles-moved")
	done := w.approve(t, cs.ID, `{"items":[1],`+knowsAll+`}`, alice)
	if results(done) != "failed" || !strings.Contains(done.Items[0].Error, "Nothing was applied: import it from Create a new tile, Import from git") {
		t.Fatalf("%s %+v", results(done), done.Items[0])
	}
	if _, ok := w.b.Reg.Component("apps/agenda"); ok {
		t.Fatal("the tile was made")
	}
	// the approve without knows "notes" (a client that shows no CODE: note) applies nothing
	cs = w.plan(t, "alice", `[{"kind":"tile.import","args":{"source":"`+x.git.URL+`/acme/tiles-moved.git/agenda","name":"apps/agenda"},"why":"your agenda"}]`)
	code, body := w.do("POST", "/delegate/changesets/"+cs.ID+"/approve", `{"items":[1],"knows":["tile.import"]}`, alice)
	if code != 409 || !strings.Contains(body, `"notes"`) {
		t.Errorf("an approve that doesn't show notes: %d %s", code, body)
	}
}

// movedService is an update service whose Follow it there points the
// record at to (as the real one does once the chain checks out).
type movedService struct {
	ImportActs
	b  *Broker
	to gitsrc.Source
}

func (m movedService) FollowMoved(ctx context.Context, tile, by, to string) (imports.Item, error) {
	it, _ := m.b.ImportPlane.ImportOf(tile)
	moved, err := m.b.ImportPlane.(*deployments.Plane).MoveImport(ctx, tile, by, it.Import.URL, m.to)
	return imports.Item{Tile: tile, Import: moved.Import}, err
}

func (m movedService) StayMoved(ctx context.Context, tile, by string) (imports.Item, error) {
	it, _ := m.b.ImportPlane.ImportOf(tile)
	return imports.Item{Tile: tile, Import: it.Import}, nil
}

// The review of 2026-12-07: a tile's own sign-in is made for one host and
// never sent to another — following the repository to another host drops
// it, and the answer says so; a move on the same host keeps it.
func TestImportMovedDropsTheSignInForTheOldHost(t *testing.T) {
	x := newSignInFx(t)
	mallory := principalFor(t, x.st, "mallory")
	if code, out, _ := x.do(t, x.b.apiImportsCreate, mallory, "POST", "/imports", `{"source":"`+srcStatic+`"}`, nil); code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	mallory = principalFor(t, x.st, "mallory")
	code, out, _ := x.do(t, x.b.apiSignInsMake, mallory, "POST", "/imports/signins", `{"kind":"token","scope":"tile","tile":"apps/cal","secret":"x"}`, nil)
	if code != 201 {
		t.Fatalf("%d %v", code, out)
	}
	id := out["signin"].(map[string]any)["id"].(string)
	it, _ := x.b.ImportPlane.ImportOf("apps/cal")
	same := it.Import.Source
	same.Spec, same.URL = "example.com/acme/cal-2", "https://example.com/acme/cal-2"
	x.b.ImportActs = movedService{b: x.b, to: same}
	if code, out, _ = x.do(t, x.b.apiImportsMoved, mallory, "POST", "/imports/moved", `{"tile":"apps/cal","to":"example.com/acme/cal-2"}`, nil); code != 200 || out["note"] != nil {
		t.Fatalf("a move on the same host: %d %v", code, out)
	}
	if _, ok := x.store.Get(id); !ok {
		t.Fatal("the sign-in went with a move on its own host")
	}
	other := same
	other.Spec, other.URL = "git.elsewhere.example/acme/cal", "https://git.elsewhere.example/acme/cal"
	x.b.ImportActs = movedService{b: x.b, to: other}
	code, out, _ = x.do(t, x.b.apiImportsMoved, mallory, "POST", "/imports/moved", `{"tile":"apps/cal","to":"git.elsewhere.example/acme/cal"}`, nil)
	note, _ := out["note"].(string)
	if code != 200 || !strings.Contains(note, "The tile's own sign-in for example.com was removed: a sign-in is never sent to another host.") {
		t.Fatalf("a move to another host: %d %v", code, out)
	}
	if _, ok := x.store.Get(id); ok {
		t.Error("the sign-in for the old host stayed")
	}
}
