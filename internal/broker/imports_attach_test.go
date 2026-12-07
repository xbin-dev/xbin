package broker

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/users"
)

// A static tile of mallory's that exists before it follows a repository, and
// the fixture's sources for it: one whose files are its own, one that
// differs.
const (
	attachTile = "apps/site"
	srcSame    = "example.com/acme/site"
	srcOther   = "example.com/acme/site2"
)

var attachFiles = map[string]string{"xbin.json": `{"title":"Site"}`, "index.html": "<h1>site</h1>\n"}

// attachFx is importFx with mallory's static tile and its two sources.
func attachFx(t *testing.T) (*Broker, *users.Store, *deployments.Plane, *fakeSource) {
	t.Helper()
	b, st, dp, src := importFx(t)
	for rel, body := range attachFiles {
		p := filepath.Join(b.Reg.Root, attachTile, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.Reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	if err := st.SetOwner(attachTile, "user:mallory"); err != nil {
		t.Fatal(err)
	}
	b.EnsureComponentRepos() // every tile is a repository of its own
	src.add(srcSame, "", attachFiles)
	src.add(srcOther, "", map[string]string{"xbin.json": `{"title":"Site"}`, "index.html": "<h1>from the repository</h1>\n"})
	return b, st, dp, src
}

func attachCall(t *testing.T, b *Broker, p auth.Principal, body string) (int, map[string]any) {
	t.Helper()
	w := call(t, b.apiImportsAttach, p, "POST", "/imports/attach", body, nil)
	return w.Code, answerOf(t, w)
}

func stagesLeft(t *testing.T, b *Broker) []string {
	t.Helper()
	ents, _ := os.ReadDir(filepath.Join(b.Reg.Root, ".xbin", "imports"))
	var out []string
	for _, e := range ents {
		out = append(out, e.Name())
	}
	return out
}

// covers D292 — POST /imports/attach, end to end at the broker: the dry run
// of a tile without deployments names the version's checkpoint, can't say
// whether it is what main runs, and leaves nothing — no stage, no record;
// the act makes the tile an imported one in place, answers its GET /imports
// item, keeps its owner, its secret and its files, and the listing says how
// its work tree stands: adopted, not linked.
func TestAttachRoute(t *testing.T) {
	b, st, dp, src := attachFx(t)
	mallory := principalFor(t, st, "mallory")
	putSecret(t, b, attachTile, "TOKEN", "s3cret")

	code, out := attachCall(t, b, mallory, `{"tile":"`+attachTile+`","source":"`+srcSame+`","dryRun":true}`)
	if code != 200 || out["dryRun"] != true || out["same"] != nil || !strings.HasPrefix(fmt.Sprint(out["checkpoint"]), "c:") ||
		out["source"].(map[string]any)["spec"] != srcSame || out["version"].(map[string]any)["commit"] == "" || out["seq"] != float64(0) ||
		!strings.Contains(fmt.Sprint(out["note"]), "can't tell") || out["impact"].(map[string]any)["pausesLiveReload"] != true {
		t.Fatalf("the dry run: %d %v", code, out)
	}
	if left := stagesLeft(t, b); len(left) != 0 {
		t.Errorf("the dry run left stages: %v", left)
	}
	if dp.Lookup(attachTile).State != deployments.RecordNone {
		t.Fatal("the dry run opted the tile in")
	}

	// the act names the commit the dry run answered (D292, the tile window sends it): another is refused before anything changes
	reviewed, checkpoint := fmt.Sprint(out["version"].(map[string]any)["commit"]), fmt.Sprint(out["checkpoint"])
	code, moved := attachCall(t, b, mallory, `{"tile":"`+attachTile+`","source":"`+srcSame+`","expect":"`+checkpoint+`","seq":0,"commit":"`+strings.Repeat("0", 40)+`"}`)
	if code != http.StatusConflict || moved["refusal"] != "moved" || !strings.Contains(fmt.Sprint(moved["error"]), "not 0000000, which you looked at") {
		t.Fatalf("an act naming another commit: %d %v", code, moved)
	}
	if dp.Lookup(attachTile).State != deployments.RecordNone {
		t.Fatal("the refused act opted the tile in")
	}
	code, out = attachCall(t, b, mallory, `{"tile":"`+attachTile+`","source":"`+srcSame+`","expect":"`+checkpoint+`","seq":0,"commit":"`+reviewed+`","policy":{"mode":"notify"}}`)
	if code != 200 || out["deploy"] == float64(0) || out["item"] == nil {
		t.Fatalf("the act: %d %v", code, out)
	}
	item := out["item"].(map[string]any)
	im := item["import"].(map[string]any)
	if item["tile"] != attachTile || im["spec"] != srcSame || im["policy"].(map[string]any)["mode"] != "notify" ||
		im["seeded"].(map[string]any)["commit"] != "" || im["current"].(map[string]any)["by"] != "user:mallory" {
		t.Errorf("the item: %v", item)
	}
	wt := item["workTree"].(map[string]any)
	if wt["seeded"] != true || wt["adopted"] != true || wt["linked"] != false || wt["dirty"] != false || wt["error"] != nil {
		t.Errorf("the item's workTree: %v", wt)
	}
	found := dp.Lookup(attachTile)
	if found.State != deployments.RecordActive || found.Record.Import == nil || found.Record.Owner != "user:mallory" || found.Record.LiveReload != "" {
		t.Fatalf("the record: %v %+v", found.State, found.Record)
	}
	if got := stagesLeft(t, b); len(got) != 1 || !strings.HasSuffix(deployments.ImportStage(b.Reg.Root, attachTile).Dir, got[0]) {
		t.Errorf("the stages after the act: %v, want the tile's own", got)
	}
	if st.Owner(attachTile) != "user:mallory" {
		t.Errorf("the owner moved: %q", st.Owner(attachTile))
	}
	rest := attachTile + "/TOKEN"
	if w := call(t, b.apiVaultGet, auth.Principal{Component: attachTile, Via: "instance"}, "GET", "/vault/"+rest, "", map[string]string{"rest": rest}); w.Code != 200 || !strings.Contains(w.Body.String(), "s3cret") {
		t.Errorf("the tile's secret after following: %d %s", w.Code, w.Body)
	}
	if body, _ := os.ReadFile(filepath.Join(b.Reg.Root, attachTile, "index.html")); string(body) != attachFiles["index.html"] {
		t.Errorf("the tile's own file: %q", body)
	}
	c, _ := b.Reg.Component(attachTile)
	if !c.Imported || c.Unfilled {
		t.Errorf("the component: imported %v unfilled %v", c.Imported, c.Unfilled)
	}
	if info := b.importInfo(attachTile); info == nil || info.Spec != srcSame {
		t.Errorf("/components' import: %+v", info)
	}

	// the listing of every import says only what the record says of the work
	// tree; a reader learns nothing of it
	mallory = principalFor(t, st, "mallory")
	all := answerOf(t, call(t, b.apiImportsList, mallory, "GET", "/imports", "", nil))
	if wt := all["items"].([]any)[0].(map[string]any)["workTree"].(map[string]any); wt["seeded"] != true || wt["adopted"] != true || wt["linked"] != nil || wt["dirty"] != nil {
		t.Errorf("the listing's workTree: %v", wt)
	}
	if _, err := st.Upsert(users.User{ID: "rita", Role: users.RoleUser}, "password"); err != nil {
		t.Fatal(err)
	}
	if err := st.GrantTile("rita", attachTile, users.LevelRead); err != nil {
		t.Fatal(err)
	}
	one := answerOf(t, call(t, b.apiImportsList, principalFor(t, st, "rita"), "GET", "/imports?tile="+attachTile, "", nil))
	if ritem := one["items"].([]any)[0].(map[string]any); ritem["workTree"] != nil {
		t.Errorf("a reader's item carries workTree: %v", ritem)
	}

	// following twice: the lock's refusal, and nothing fetched for it
	fetches := len(src.fetched)
	code, out = attachCall(t, b, mallory, `{"tile":"`+attachTile+`","source":"`+srcOther+`"}`)
	if code != http.StatusConflict || out["refusal"] != "imported" || len(src.fetched) != fetches {
		t.Errorf("following a second repository: %d %v (%d fetches)", code, out, len(src.fetched)-fetches)
	}
}

// covers D292 — a tile with deployments: the dry run says how many files
// differ and records the checkpoint for the diff; the act deploys it.
func TestAttachRouteDiffers(t *testing.T) {
	b, st, dp, _ := attachFx(t)
	mallory := principalFor(t, st, "mallory")
	if _, err := dp.Do(t.Context(), mallory, deployments.OpPause, &deployments.PauseRequest{Tile: attachTile}); err != nil {
		t.Fatal(err)
	}
	seq := dp.Lookup(attachTile).Record.Seq
	code, out := attachCall(t, b, mallory, `{"tile":"`+attachTile+`","source":"`+srcOther+`","dryRun":true}`)
	if code != 200 || out["same"] != false || out["changed"] != float64(1) || out["seq"] != float64(seq) {
		t.Fatalf("the dry run: %d %v", code, out)
	}
	if left := stagesLeft(t, b); len(left) != 0 {
		t.Errorf("the dry run left stages: %v", left)
	}
	cp := fmt.Sprint(out["checkpoint"])
	code, out = attachCall(t, b, mallory, fmt.Sprintf(`{"tile":%q,"source":%q,"expect":%q,"seq":%d}`, attachTile, srcSame, cp, seq))
	if code != http.StatusConflict || !strings.Contains(fmt.Sprint(out["error"]), "changed since you reviewed") {
		t.Errorf("an act on another version than the one reviewed: %d %v", code, out)
	}
	if left := stagesLeft(t, b); len(left) != 0 {
		t.Errorf("the refused act left stages: %v", left)
	}
	code, out = attachCall(t, b, mallory, fmt.Sprintf(`{"tile":%q,"source":%q,"expect":%q,"seq":%d}`, attachTile, srcOther, cp, seq))
	if code != 200 || out["item"] == nil {
		t.Fatalf("the act: %d %v", code, out)
	}
	root, pinned, err := dp.CodeRoot(mustComponent(t, b, attachTile), "")
	if err != nil || !pinned {
		t.Fatal(err)
	}
	if body, _ := os.ReadFile(filepath.Join(root, "index.html")); string(body) != "<h1>from the repository</h1>\n" {
		t.Errorf("main serves %q", body)
	}
}

// covers D292 — who may, and what is refused before and after xbind dials:
// only a tile manager in their own session, never before the look for
// anyone else; never a read-only session; a system component never; a
// source that isn't a tile, has a backend this host can't pin, or uses what
// doesn't exist. Each leaves no record and no stage.
func TestAttachRouteRefusals(t *testing.T) {
	b, st, dp, src := attachFx(t)
	mallory := principalFor(t, st, "mallory")
	if _, err := st.Upsert(users.User{ID: "wren", Role: users.RoleUser}, "password"); err != nil {
		t.Fatal(err)
	}
	if err := st.GrantTile("wren", attachTile, users.LevelTerminal); err != nil {
		t.Fatal(err)
	}
	wren := principalFor(t, st, "wren")
	fetches := len(src.fetched)
	body := `{"tile":"` + attachTile + `","source":"` + srcSame + `"}`
	for name, p := range map[string]auth.Principal{
		"someone with terminal access who doesn't manage the tile": wren,
		"the tile's own terminal token":                            {Component: attachTile, UserID: "mallory", User: mallory.User, Access: mallory.Access, Via: "terminal"},
	} {
		for _, dry := range []string{body, strings.Replace(body, "}", `,"dryRun":true}`, 1)} {
			if code, out := attachCall(t, b, p, dry); code != http.StatusForbidden {
				t.Errorf("%s: %d %v", name, code, out)
			}
		}
	}
	viewAs := mallory
	viewAs.Impersonator = "owner"
	if code, out := attachCall(t, b, viewAs, body); code != http.StatusForbidden || !strings.Contains(fmt.Sprint(out["error"]), "read-only") {
		t.Errorf("a view-as session: %d %v", code, out)
	}
	if len(src.fetched) != fetches {
		t.Errorf("xbind fetched %d times for callers who may not ask", len(src.fetched)-fetches)
	}
	for name, c := range map[string]struct {
		body    string
		status  int
		refusal string
	}{
		"a system component": {`{"tile":"xbin/agent","source":"` + srcSame + `"}`, 400, ""},
		"no source":          {`{"tile":"` + attachTile + `"}`, 400, ""},
		"a path where nothing is, for someone who couldn't manage a tile there": {`{"tile":"apps/none","source":"` + srcSame + `"}`, 403, ""}, // (an admin: 404 no such tile)
		"an address that isn't one":   {`{"tile":"` + attachTile + `","source":"example.com/acme/nowhere"}`, 400, "address"},
		"a repository with no tile":   {`{"tile":"` + attachTile + `","source":"` + srcNoTile + `"}`, 400, "not-a-tile"},
		"a manifest that won't parse": {`{"tile":"` + attachTile + `","source":"` + srcBroken + `"}`, 400, "not-a-tile"},
		"a backend, no isolation":     {`{"tile":"` + attachTile + `","source":"` + srcGo + `"}`, 409, "isolation"},
		"uses that exist nowhere":     {`{"tile":"` + attachTile + `","source":"` + srcUses + `","dryRun":true}`, 400, "uses"},
		"a policy that isn't one":     {`{"tile":"` + attachTile + `","source":"` + srcSame + `","policy":{"mode":"sometimes"}}`, 400, ""},
		"a follow that isn't one":     {`{"tile":"` + attachTile + `","source":"` + srcSame + `","follow":{"kind":"moon"}}`, 400, ""},
	} {
		code, out := attachCall(t, b, mallory, c.body)
		if code != c.status || fmt.Sprint(out["refusal"]) != fmt.Sprint(map[bool]any{true: c.refusal, false: nil}[c.refusal != ""]) {
			t.Errorf("%s: %d %v, want %d %q", name, code, out, c.status, c.refusal)
		}
	}
	if dp.Lookup(attachTile).State != deployments.RecordNone {
		t.Errorf("a refused attach left a record: %+v", dp.Lookup(attachTile).Record)
	}
	if left := stagesLeft(t, b); len(left) != 0 {
		t.Errorf("refused attaches left stages: %v", left)
	}
	if _, err := os.Lstat(filepath.Join(b.Reg.Root, "data", "checkpoints")); err == nil {
		t.Error("a refused attach left a checkpoint store")
	}

	if code, out := attachCall(t, b, auth.Principal{Owner: true}, `{"tile":"apps/none","source":"`+srcSame+`"}`); code != http.StatusNotFound {
		t.Errorf("an admin's attach of a tile that doesn't exist: %d %v", code, out)
	}
	// a source that went away between the look and the fetch
	src.unreachable = true
	if code, out := attachCall(t, b, mallory, body); code != http.StatusBadGateway || out["refusal"] != "unreachable" {
		t.Errorf("an unreachable source: %d %v", code, out)
	}
	src.unreachable = false

	// a plane that can't attach: 501, as an xbind without the feature
	plane := b.ImportPlane
	b.ImportPlane = struct{ ImportPlane }{plane}
	if code, out := attachCall(t, b, mallory, body); code != http.StatusNotImplemented {
		t.Errorf("a plane without attach: %d %v", code, out)
	}
	b.ImportPlane = plane
}

// covers D292 D293 — the act installs exactly what the dry run showed: it
// names the dry run's commit, whole (version.commit), and is refused when
// the repository names another one by then — whatever the short checkpoint
// id in expect says, which a hostile host can match. On a protected primary
// the commit is required: expect and seq alone don't bind the review.
func TestAttachBindsTheReviewedCommit(t *testing.T) {
	b, st, dp, src := attachFx(t)
	mallory := principalFor(t, st, "mallory")
	if _, err := dp.Do(t.Context(), mallory, deployments.OpPause, &deployments.PauseRequest{Tile: attachTile}); err != nil {
		t.Fatal(err)
	}
	on := true
	if _, err := dp.Do(t.Context(), mallory, deployments.OpProtect, &deployments.ProtectRequest{Tile: attachTile, On: &on}); err != nil {
		t.Fatal(err)
	}
	dry := func() (commit, cp string, seq int64) {
		t.Helper()
		code, out := attachCall(t, b, mallory, `{"tile":"`+attachTile+`","source":"`+srcOther+`","dryRun":true}`)
		if code != 200 {
			t.Fatalf("the dry run: %d %v", code, out)
		}
		commit, _ = out["version"].(map[string]any)["commit"].(string)
		if len(commit) != 40 || out["commit"] != commit {
			t.Fatalf("the dry run names its commit as %v (version %v)", out["commit"], out["version"])
		}
		return commit, fmt.Sprint(out["checkpoint"]), int64(out["seq"].(float64))
	}
	reviewed, cp, seq := dry()
	untouched := func(what string) {
		t.Helper()
		if rec := dp.Lookup(attachTile).Record; rec.Import != nil || rec.Seq != seq {
			t.Fatalf("%s changed the record: %+v", what, rec)
		}
		if left := stagesLeft(t, b); len(left) != 0 {
			t.Errorf("%s left stages: %v", what, left)
		}
	}

	// a protected primary: the review is named by its commit
	code, out := attachCall(t, b, mallory, fmt.Sprintf(`{"tile":%q,"source":%q,"expect":%q,"seq":%d}`, attachTile, srcOther, cp, seq))
	if code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(out["error"]), "send commit and seq") {
		t.Errorf("an act on a protected primary that names no commit: %d %v", code, out)
	}
	untouched("an act without the commit")
	for _, bad := range []string{reviewed[:12], "main", strings.Repeat("g", 40)} {
		code, out = attachCall(t, b, mallory, fmt.Sprintf(`{"tile":%q,"source":%q,"commit":%q,"seq":%d}`, attachTile, srcOther, bad, seq))
		if code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(out["error"]), "full commit id") {
			t.Errorf("commit %q: %d %v", bad, code, out)
		}
	}

	// the repository moves between the look and the act
	src.add(srcOther, "", map[string]string{"index.html": "<h1>not what was reviewed</h1>\n"})
	fetches := len(src.fetched)
	code, out = attachCall(t, b, mallory, fmt.Sprintf(`{"tile":%q,"source":%q,"commit":%q,"expect":%q,"seq":%d}`, attachTile, srcOther, reviewed, cp, seq))
	if code != http.StatusConflict || out["refusal"] != "moved" || !strings.Contains(fmt.Sprint(out["error"]), reviewed[:7]) {
		t.Errorf("an act after the repository moved: %d %v", code, out)
	}
	if len(src.fetched) != fetches {
		t.Error("the moved version was fetched before the act was refused")
	}
	untouched("an act after the repository moved")

	// looked at again: the act goes through, on that commit
	reviewed, cp, seq = dry()
	code, out = attachCall(t, b, mallory, fmt.Sprintf(`{"tile":%q,"source":%q,"commit":%q,"expect":%q,"seq":%d}`, attachTile, srcOther, strings.ToUpper(reviewed), cp, seq))
	if code != 200 || out["item"] == nil {
		t.Fatalf("the act: %d %v", code, out)
	}
	if rec := dp.Lookup(attachTile).Record; rec.Import == nil || rec.Import.Current.Commit != reviewed {
		t.Errorf("the tile follows %+v, want it at the reviewed commit %s", rec.Import, reviewed)
	}
}

// D292 — a tile whose folder was put there by hand is a repository of its
// own only from xbind's next start. Following a repository makes it one at
// once: what its manager is told to do next (link the files to the
// repository's history, in the tile's terminal) needs a repository there,
// and the listing says how the work tree stands instead of git's refusal.
func TestAttachMakesTheFolderARepository(t *testing.T) {
	b, st, _, _ := attachFx(t)
	mallory := principalFor(t, st, "mallory")
	dir := filepath.Join(b.Reg.Root, attachTile)
	if err := os.RemoveAll(filepath.Join(dir, ".git")); err != nil {
		t.Fatal(err)
	}
	if isRepo(dir) {
		t.Fatal("premise: the folder is no repository")
	}
	code, out := attachCall(t, b, mallory, `{"tile":"`+attachTile+`","source":"`+srcSame+`"}`)
	if code != 200 || out["item"] == nil {
		t.Fatalf("the act: %d %v", code, out)
	}
	if !isRepo(dir) {
		t.Fatal("the folder is still no repository after it follows one")
	}
	wt := out["item"].(map[string]any)["workTree"].(map[string]any)
	if wt["error"] != nil || wt["linked"] != false || wt["adopted"] != true || wt["dirty"] != false {
		t.Errorf("the item's workTree: %v", wt)
	}
	if body, _ := os.ReadFile(filepath.Join(dir, "index.html")); string(body) != attachFiles["index.html"] {
		t.Errorf("the tile's own file: %q", body)
	}
}
