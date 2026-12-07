//go:build integration

package test

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/gitsrc/gittest"
)

// Imported tiles that people change (D292), on the isolated daemon with a
// real runner: an existing backend tile starts following a repository, and
// an imported tile gets an editable deployment. The repositories are served
// on this machine (gitsrc/gittest); nothing leaves it.

// probeFiles is the probe at marker as a repository holds it under folder:
// path → content.
func probeFiles(t *testing.T, tile, folder, marker string) map[string]string {
	t.Helper()
	ws := t.TempDir()
	writeProbe(t, ws, tile, marker)
	out := map[string]string{}
	root := filepath.Join(ws, filepath.FromSlash(tile))
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		out[folder+"/"+filepath.ToSlash(rel)] = string(b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// importsOrSkip posts body to an imports route. An xbind without a git
// source (501) fails the test: boot wires one (the name is from before it did).
func importsOrSkip(t *testing.T, a dlAPI, route, body string) (int, map[string]any) {
	t.Helper()
	code, raw := a.do("POST", "/api/xbin/"+route, body)
	if code == 501 {
		t.Fatalf("POST /%s: this xbind has no git source: %s", route, raw)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("POST /%s: %d %s", route, code, raw)
	}
	return code, out
}

func importItem(t *testing.T, a dlAPI, tile string) (int, map[string]any) {
	t.Helper()
	code, raw := a.do("GET", "/api/xbin/imports?tile="+tile, "")
	var out struct {
		Items []map[string]any `json:"items"`
	}
	_ = json.Unmarshal([]byte(raw), &out)
	if code != 200 || len(out.Items) != 1 {
		return code, nil
	}
	return code, out.Items[0]
}

// covers D292 — an existing tile with a Go backend, in the zero state,
// follows a repository. A version that doesn't build leaves it exactly as
// it was: no record, the code it ran, live reload on main, and its saves
// still reaching everyone; the failed deploy is told by its id. A version
// that builds makes it an imported tile in one step: main runs the
// repository's code, the lock holds, the tile's own files are untouched,
// and an editable deployment runs them beside main.
func TestExistingTileFollowsARepository(t *testing.T) {
	t.Parallel()
	d := startIsolatedDaemon(t, isoOpts{})
	a := d.dl()
	const tile = "apps/follow"
	writeProbe(t, d.WS, tile, "m1")
	waitProbe(t, d, tile, "m1")

	srv := gittest.NewServer(t, gittest.Options{})
	allowPrivateHosts(t, a)
	repo := srv.Repo(t, "acme/tiles")
	bad := probeFiles(t, tile, "follow", "m2")
	bad["follow/backend/main.go"] += "\nthis doesn't compile\n"
	repo.Commit(t, bad, gittest.Msg("follow: a version that doesn't build"))
	source := repo.URL + "//follow"
	body := func(more string) string { return fmt.Sprintf(`{"tile":%q,"source":%q%s}`, tile, source, more) }

	code, dry := importsOrSkip(t, a, "imports/attach", body(`,"dryRun":true`))
	if code != 200 || dry["same"] != nil || !strings.HasPrefix(fmt.Sprint(dry["checkpoint"]), "c:") || dry["note"] == nil {
		t.Fatalf("the dry run: %d %v", code, dry)
	}
	if st := a.state(t, tile); st.Record {
		t.Fatalf("the dry run opted the tile in: %+v", st)
	}

	// a version that doesn't build
	code, out := importsOrSkip(t, a, "imports/attach", body(""))
	if code != 200 || out["deploy"] == nil || out["item"] != nil {
		t.Fatalf("the act: %d %v", code, out)
	}
	e := a.entry(t, tile, int64(out["deploy"].(float64)), 5*time.Minute)
	if e.Result != "failed" || e.How != "import" {
		t.Fatalf("the deploy of a version that doesn't build: %+v", e)
	}
	if !waitFor(func() bool { c, _ := a.do("GET", "/api/xbin/deployments/log?tile="+tile, ""); return c == 409 }, 30*time.Second) {
		t.Error("the tile's deploy log answers after a failed attach: it should have no record")
	}
	if st := a.state(t, tile); st.Record || st.LiveReload != "main" || st.pinned("main") != "" {
		t.Fatalf("after the failed attach: %+v", st)
	}
	if code, item := importItem(t, a, tile); code != 404 || item != nil {
		t.Errorf("GET /imports for a tile whose attach failed: %d %v", code, item)
	}
	for _, left := range []string{"data/deployments", "data/checkpoints", ".xbin/imports"} {
		ents, _ := os.ReadDir(filepath.Join(d.WS, left))
		var names []string
		for _, e := range ents {
			if e.Name() != ".none" { // the source's own empty directory, where it asks a remote for its refs
				names = append(names, e.Name())
			}
		}
		if len(names) != 0 {
			t.Errorf("the failed attach left %s: %v", left, names)
		}
	}
	waitProbe(t, d, tile, "m1")
	writeProbe(t, d.WS, tile, "m1b") // a save still reaches everyone
	waitProbe(t, d, tile, "m1b")

	// a version that builds
	repo.Commit(t, probeFiles(t, tile, "follow", "m2"), gittest.Msg("follow: m2"))
	code, out = importsOrSkip(t, a, "imports/attach", body(""))
	if code != 200 {
		t.Fatalf("the act: %d %v", code, out)
	}
	if e := a.entry(t, tile, int64(out["deploy"].(float64)), 5*time.Minute); e.Result != "ok" || e.How != "import" {
		t.Fatalf("the deploy: %+v", e)
	}
	waitProbe(t, d, tile, "m2")
	st := a.state(t, tile)
	if !st.Record || st.LiveReload != "" || st.pinned("main") == "" || st.Primary != "main" {
		t.Fatalf("after following: %+v", st)
	}
	_, item := importItem(t, a, tile)
	if item == nil {
		t.Fatal("GET /imports has no item for the tile")
	}
	im, wt := item["import"].(map[string]any), item["workTree"].(map[string]any)
	if im["folder"] != "follow" || im["seeded"].(map[string]any)["commit"] != "" || wt["seeded"] != true || wt["adopted"] != true || wt["linked"] != false {
		t.Errorf("the item: import %v, workTree %v", im, wt)
	}
	if got := fileBytes(t, filepath.Join(d.WS, tile, probeFile)); got != "m1b" {
		t.Errorf("the tile's own file after following: %q", got)
	}
	// the lock
	if code, _, raw := a.post(t, "deploy", dlBody(tile)); code != 409 || !strings.Contains(raw, `"refusal":"imported"`) {
		t.Errorf("a deploy of the work tree onto main: %d %s", code, raw)
	}
	if code, _, raw := a.post(t, "live-reload/resume", dlBody(tile)); code != 409 || !strings.Contains(raw, `"refusal":"imported"`) {
		t.Errorf("resuming live reload onto main: %d %s", code, raw)
	}
	// an editable deployment runs the tile's own files beside main
	a.op(t, "add", tile, "deployment", "dev", "attach", true)
	a.waitAPI(t, tile+"+dev", "/v", "m1b", 5*time.Minute)
	writeProbe(t, d.WS, tile, "m1c")
	a.waitAPI(t, tile+"+dev", "/v", "m1c", 5*time.Minute)
	waitProbe(t, d, tile, "m2")
}

// covers D292 — an imported tile's editable deployment. The tile's folder
// is empty until a deployment that follows the work tree is added: the dry
// run says the folder is filled first, the add fills it with the version
// main runs as a git repository, and the new deployment runs it; an edit
// there reaches the editable deployment and never main.
func TestImportedTileGetsAnEditableDeployment(t *testing.T) {
	t.Parallel()
	d := startIsolatedDaemon(t, isoOpts{})
	a := d.dl()
	const tile = "apps/seeded"
	srv := gittest.NewServer(t, gittest.Options{})
	allowPrivateHosts(t, a)
	repo := srv.Repo(t, "acme/tiles")
	repo.Commit(t, probeFiles(t, tile, "seeded", "s1"), gittest.Msg("seeded: s1"))

	code, out := importsOrSkip(t, a, "imports", fmt.Sprintf(`{"source":%q,"path":%q}`, repo.URL+"//seeded", tile))
	if code != 200 {
		t.Fatalf("POST /imports: %d %v", code, out)
	}
	if e := a.entry(t, tile, int64(out["deploy"].(float64)), 5*time.Minute); e.Result != "ok" {
		t.Fatalf("the import's first deploy: %+v", e)
	}
	waitProbe(t, d, tile, "s1")
	dir := filepath.Join(d.WS, tile)
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Fatalf("an imported tile's folder holds %v before anything fills it", ents)
	}

	code, _, raw := a.post(t, "add", dlBody(tile, "deployment", "dev", "attach", true, "dryRun", true))
	if code != 200 || !strings.Contains(raw, `"fills":"`) {
		t.Fatalf("the dry run of the add: %d %s", code, raw)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Fatalf("the dry run filled the folder: %v", ents)
	}
	a.op(t, "add", tile, "deployment", "dev", "attach", true)
	for _, f := range []string{".git/HEAD", "xbin.json", "backend/main.go", probeFile} {
		if !isoExists(filepath.Join(dir, filepath.FromSlash(f))) {
			t.Errorf("the filled folder lacks %s", f)
		}
	}
	a.waitAPI(t, tile+"+dev", "/v", "s1", 5*time.Minute)
	_, item := importItem(t, a, tile)
	if item == nil {
		t.Fatal("GET /imports has no item for the tile")
	}
	if wt := item["workTree"].(map[string]any); wt["seeded"] != true || wt["adopted"] != nil || wt["linked"] != true || wt["ahead"] != float64(0) || wt["behind"] != float64(0) || wt["dirty"] != false {
		t.Errorf("the work tree's standing after the fill: %v", wt)
	}

	writeProbe(t, d.WS, tile, "s2")
	a.waitAPI(t, tile+"+dev", "/v", "s2", 5*time.Minute)
	waitProbe(t, d, tile, "s1") // main runs the repository's version, whatever is edited here
	if _, item := importItem(t, a, tile); item == nil || item["workTree"].(map[string]any)["dirty"] != true {
		t.Errorf("the standing after an edit: %v", item)
	}
	if code, _, raw := a.post(t, "promote", dlBody(tile, "from", "dev", "to", "main")); code != 409 || !strings.Contains(raw, `"refusal":"imported"`) {
		t.Errorf("promoting the editable deployment onto main: %d %s", code, raw)
	}
}
