package broker

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/users"
	"github.com/xbin-dev/xbin/internal/util"
)

// fakeSource is an ImportSource over repositories on this disk: what
// internal/gitsrc does against a remote, done with plain git and no network.
// A source's text is its spec; repos maps each to the repository's directory
// and the tile's folder in it.
type fakeSource struct {
	t           *testing.T
	repos       map[string]fakeRepo
	unreachable bool // every fetch fails, as a host that went away between the look and the fetch
	fetched     []string
	movedTo     map[string]string // by spec: where the repository answers now (D297)
	urls        map[string]string // by spec: the repository a host's go-import page names (on another host), the spec kept
}

type fakeRepo struct{ dir, folder string }

func tgit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

// add makes (or commits on top of) the repository spec is fetched from:
// files, path → content, relative to the repository's root.
func (s *fakeSource) add(spec, folder string, files map[string]string) {
	s.t.Helper()
	r, ok := s.repos[spec]
	if !ok {
		r = fakeRepo{dir: filepath.Join(s.t.TempDir(), "upstream"), folder: folder}
		if err := os.MkdirAll(r.dir, 0o755); err != nil {
			s.t.Fatal(err)
		}
		tgit(s.t, r.dir, "init", "-q", "-b", "main")
		s.repos[spec] = r
	}
	for rel, body := range files {
		p := filepath.Join(r.dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			s.t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			s.t.Fatal(err)
		}
	}
	tgit(s.t, r.dir, "add", "-A")
	tgit(s.t, r.dir, "-c", "user.email=a@example.com", "-c", "user.name=Ana", "commit", "-q", "--allow-empty", "-m", "Fix the week view")
}

func (s *fakeSource) Resolve(_ context.Context, text, ref string) (gitsrc.Resolved, error) {
	r, ok := s.repos[text]
	if !ok {
		return gitsrc.Resolved{}, fmt.Errorf("That isn't a repository address. Try github.com/owner/repo, or github.com/owner/repo/folder.%w", wrapNothing(gitsrc.ErrAddress))
	}
	repo := strings.TrimSuffix(text, "/"+r.folder)
	out := gitsrc.Resolved{DefaultBranch: "main", Source: gitsrc.Source{Spec: text, URL: "https://" + repo, Folder: r.folder,
		Follow: gitsrc.Follow{Kind: gitsrc.FollowBranch, Name: "main"}}}
	switch ref {
	case "", "main":
	case "latest":
		out.Source.Follow = gitsrc.Follow{Kind: gitsrc.FollowTags}
	default:
		return gitsrc.Resolved{}, fmt.Errorf("%s has no branch or tag %q.%w", repo, ref, wrapNothing(gitsrc.ErrNoRef))
	}
	out.Version = gitsrc.Version{Commit: tgit(s.t, r.dir, "rev-parse", "HEAD"), Subject: "Fix the week view", Committed: "2026-12-05T10:00:00Z"}
	if u := s.urls[text]; u != "" {
		out.Source.URL = u
	}
	if to := s.movedTo[text]; to != "" { // as gitsrc answers a move: where it is, and what was typed (imports_moved.go)
		out.MovedFrom = out.Source.Spec
		out.Source.URL, out.Source.Spec = to, gitsrc.SpecAt(to, r.folder)
		s.repos[out.Source.Spec] = r
	}
	return out, nil
}

// wrapNothing wraps err so that errors.Is finds it and the sentence stays
// the whole message.
type silent struct{ err error }

func (q silent) Error() string { return "" }
func (q silent) Unwrap() error { return q.err }
func wrapNothing(err error) error {
	return silent{err}
}

func (s *fakeSource) Fetch(_ context.Context, st gitsrc.Stage, src gitsrc.Source, commit string) (gitsrc.Fetched, error) {
	r := s.repos[src.Spec]
	if s.unreachable {
		return gitsrc.Fetched{}, fmt.Errorf("Couldn't reach %s: connection refused.%w", src.URL, wrapNothing(gitsrc.ErrUnreachable))
	}
	s.fetched = append(s.fetched, st.Dir)
	if _, err := os.Stat(st.Dir); err != nil {
		if err := os.MkdirAll(st.Dir, 0o755); err != nil {
			return gitsrc.Fetched{}, err
		}
		tgit(s.t, st.Dir, "init", "-q", "--bare")
	}
	tgit(s.t, st.Dir, "fetch", "-q", r.dir, "HEAD")
	spec := commit + "^{tree}"
	if src.Folder != "" {
		spec = commit + ":" + src.Folder
	}
	out := gitsrc.Fetched{Ref: gitsrc.RefNext, Version: gitsrc.Version{Commit: commit, Subject: "Fix the week view", Committed: "2026-12-05T10:00:00Z"}}
	cmd := exec.Command("git", "rev-parse", "-q", "--verify", spec)
	cmd.Dir = st.Dir
	tree, err := cmd.Output()
	if err != nil {
		return gitsrc.Fetched{}, fmt.Errorf("%s has no folder %s on main.%w", src.URL, src.Folder, wrapNothing(gitsrc.ErrNoFolder))
	}
	out.Tree = strings.TrimSpace(string(tree))
	carrier := tgit(s.t, st.Dir, "-c", "user.email=import@xbin.invalid", "-c", "user.name=xbin import", "commit-tree", out.Tree, "-m", "Import "+src.Spec+"@"+commit[:7])
	tgit(s.t, st.Dir, "update-ref", gitsrc.RefNext, carrier)
	return out, nil
}

// The fixture's sources.
const (
	srcStatic = "example.com/acme/cal"            // a static tile at the repository's root
	srcFolder = "example.com/acme/tiles/calendar" // a tile in a folder of a repository of several
	srcGo     = "example.com/acme/api"            // a tile with a Go backend
	srcNoTile = "example.com/acme/notes"          // no xbin.json, no index.html
	srcBroken = "example.com/acme/broken"         // an xbin.json that doesn't parse
	srcUses   = "example.com/acme/uses"           // uses a tile that doesn't exist here
)

func newFakeSource(t *testing.T) *fakeSource {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git on this host")
	}
	s := &fakeSource{t: t, repos: map[string]fakeRepo{}}
	s.add(srcStatic, "", map[string]string{
		"xbin.json":  `{"title":"Calendar","uses":[{"target":"` + keyVictim + `","role":"reader"}],"expose":{"roles":{"reader":"reads events"}}}`,
		"index.html": "<h1>cal</h1>\n", "lib/week.js": "export const days = 7\n"})
	s.add(srcFolder, "calendar", map[string]string{"README.md": "several tiles\n", "calendar/index.html": "<h1>folder</h1>\n",
		"mail/xbin.json": `{"runtime":"go"}`})
	s.add(srcGo, "", map[string]string{"xbin.json": `{"runtime":"go"}`, "main.go": "package main\n", "go.mod": "module api\n"})
	s.add(srcNoTile, "", map[string]string{"README.md": "nothing to run\n"})
	s.add(srcBroken, "", map[string]string{"xbin.json": `{"title":`, "index.html": "x"})
	s.add(srcUses, "", map[string]string{"xbin.json": `{"uses":[{"target":"apps/gone","role":"reader"},{"target":"res:apps/gone/db","role":"writer"}]}`, "index.html": "x"})
	return s
}

// ensureImports wires what POST /imports needs into b when a fixture hasn't:
// a source of local repositories, and a deployments plane over b's
// workspace. The tile-life hooks every creation route goes through are the
// fixture's own to install (importFx does).
func ensureImports(t *testing.T, b *Broker) *fakeSource {
	t.Helper()
	if b.ImportSource == nil {
		b.ImportSource = newFakeSource(t)
	}
	if b.ImportPlane == nil {
		dp := &deployments.Plane{Root: b.Reg.Root, Reg: b.Reg, Hub: b.Hub, IsAdmin: b.IsAdmin, MayManage: b.MayManageDeployments,
			OwnerRef: func(tile string) string {
				if b.Users == nil {
					return ""
				}
				return b.Users.Owner(tile)
			}}
		if err := dp.Boot(); err != nil {
			t.Fatal(err)
		}
		b.Reg.PinnedPrimary = dp.PinnedPrimary
		dp.MissingUses = b.MissingImportUses
		b.ImportPlane = dp
	}
	return b.ImportSource.(*fakeSource)
}

// importFx is keysFixture with imports wired as boot wires them: the plane
// behind the broker's tile-life hooks too.
func importFx(t *testing.T) (*Broker, *users.Store, *deployments.Plane, *fakeSource) {
	t.Helper()
	b, st := keysFixture(t)
	src := ensureImports(t, b)
	dp := b.ImportPlane.(*deployments.Plane)
	b.DeploymentHooks = DeploymentHooks{ResetDeploymentState: dp.ResetDeploymentState, SetAsideDeploymentState: dp.SetAsideDeploymentState,
		DeploymentLeftovers: dp.DeploymentLeftovers, RewriteDeploymentOwner: dp.RewriteDeploymentOwner, AdoptDeploymentRecord: dp.AdoptDeploymentRecord,
		DeploymentSummary: dp.PrimarySummary}
	return b, st, dp, src
}

func answerOf(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("answer %d %s: %v", w.Code, w.Body, err)
	}
	return out
}

// covers D288 — importing a static tile, by a member: the tile is theirs,
// its record governs it (the owner is assigned before the record is
// written), its directory is empty and stays so (no repository is made in
// it), the registry composes it from the import with no error text, its
// uses are filed as pending grants and its roles offered; /components and
// GET /imports say what it runs; and the code API reads the version main
// runs, read-only, with the word for why.
func TestImportStaticTile(t *testing.T) {
	b, st, dp, _ := importFx(t)
	mallory := principalFor(t, st, "mallory")
	const path = "apps/cal"

	w := call(t, b.apiImportsCreate, mallory, "POST", "/imports", `{"source":"`+srcStatic+`"}`, nil)
	if w.Code != 200 {
		t.Fatalf("POST /imports: %d %s", w.Code, w.Body)
	}
	out := answerOf(t, w)
	if out["path"] != path || out["owner"] != "user:mallory" || out["deploy"] == nil || !strings.HasPrefix(fmt.Sprint(out["checkpoint"]), "c:") {
		t.Errorf("answer: %s", w.Body)
	}
	im := out["import"].(map[string]any)
	if im["spec"] != srcStatic || im["follow"].(map[string]any)["kind"] != "branch" || im["current"].(map[string]any)["by"] != "user:mallory" {
		t.Errorf("answer's import: %v", im)
	}
	if pg := fmt.Sprint(out["pendingGrants"]); !strings.Contains(pg, keyVictim) || !strings.Contains(pg, "reader") {
		t.Errorf("pendingGrants %v, want the import's use filed", out["pendingGrants"])
	}

	if st.Owner(path) != "user:mallory" {
		t.Errorf("owner %q", st.Owner(path))
	}
	found := dp.Lookup(path)
	if found.State != deployments.RecordActive || found.Record.Owner != "user:mallory" || found.Record.Import == nil {
		t.Fatalf("the record doesn't govern the tile: state %v, %+v (%v)", found.State, found.Record, found.Err)
	}
	c, ok := b.Reg.Component(path)
	if !ok {
		t.Fatal("the tile isn't registered")
	}
	if !c.Imported || !c.Unfilled || c.ManifestErr != "" || !c.HasIndex || c.Manifest.Title != "Calendar" {
		t.Errorf("component: imported %v unfilled %v index %v, error %q", c.Imported, c.Unfilled, c.HasIndex, c.ManifestErr)
	}
	if roles, _ := c.OfferedRoles(); !reflect.DeepEqual(roles, map[string]string{"reader": "reads events"}) {
		t.Errorf("roles %v, want the import's", roles)
	}
	if !slices.ContainsFunc(b.Pending(), func(g PendingGrant) bool { return g.From == path && g.Target == keyVictim }) {
		t.Errorf("pending grants %+v, want the import's use", b.Pending())
	}
	// nothing is put into the directory: no repository, no deps/
	b.EnsureComponentRepos()
	if ents, err := os.ReadDir(c.Dir); err != nil || len(ents) != 0 {
		t.Errorf("the tile's directory holds %v (%v), want nothing", ents, err)
	}

	if info := b.importInfo(path); info == nil || info.Spec != srcStatic || len(info.Version) != 7 || info.Held || info.Update {
		t.Errorf("/components' import: %+v", info)
	}
	if info := b.importInfo(keyVictim); info != nil {
		t.Errorf("/components' import for a tile that isn't imported: %+v", info)
	}

	// GET /imports: the owner manages it; a reader sees the source and what runs
	mallory = principalFor(t, st, "mallory") // as her next request has it: the tile is hers now
	list := answerOf(t, call(t, b.apiImportsList, mallory, "GET", "/imports", "", nil))
	items := list["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("GET /imports: %v", list)
	}
	item := items[0].(map[string]any)
	if item["tile"] != path || !reflect.DeepEqual(item["can"], map[string]any{"check": true, "update": true, "settings": true}) ||
		item["state"] == nil || item["effective"].(map[string]any)["mode"] != "auto" || list["defaults"].(map[string]any)["every"] != "24h" {
		t.Errorf("the owner's item: %v", item)
	}
	if _, err := st.Upsert(users.User{ID: "rita", Role: users.RoleUser}, "password"); err != nil {
		t.Fatal(err)
	}
	if err := st.GrantTile("rita", path, users.LevelRead); err != nil {
		t.Fatal(err)
	}
	rita := principalFor(t, st, "rita")
	one := answerOf(t, call(t, b.apiImportsList, rita, "GET", "/imports?tile="+path, "", nil))
	ritem := one["items"].([]any)[0].(map[string]any)
	rimp := ritem["import"].(map[string]any)
	if rimp["spec"] != srcStatic || rimp["policy"] != nil || rimp["hold"] != nil || ritem["state"] != nil ||
		!reflect.DeepEqual(ritem["can"], map[string]any{"check": false, "update": false, "settings": false}) ||
		rimp["current"].(map[string]any)["by"] != nil {
		t.Errorf("a reader's item: %v", ritem)
	}
	if w := call(t, b.apiImportsList, rita, "GET", "/imports?tile="+keyVictim, "", nil); w.Code != 404 {
		t.Errorf("GET /imports for a tile that isn't imported: %d %s", w.Code, w.Body)
	}
	if _, err := st.Upsert(users.User{ID: "olly", Role: users.RoleUser}, "password"); err != nil {
		t.Fatal(err)
	}
	if all := answerOf(t, call(t, b.apiImportsList, principalFor(t, st, "olly"), "GET", "/imports", "", nil)); len(all["items"].([]any)) != 0 {
		t.Errorf("someone who can't read the tile lists it: %v", all)
	}

	// the code API reads the version main runs
	tree := answerOf(t, call(t, b.apiCodeTree, mallory, "GET", "/code/tree?component="+path, "", nil))
	var names []string
	for _, f := range tree["files"].([]any) {
		names = append(names, f.(map[string]any)["path"].(string))
	}
	if !reflect.DeepEqual(names, []string{"index.html", "lib/week.js", "xbin.json"}) || tree["writable"] != false || tree["readonly"] != "imported" {
		t.Errorf("/code/tree: %v", tree)
	}
	file := answerOf(t, call(t, b.apiCodeFile, mallory, "GET", "/code/file?component="+path+"&file=lib/week.js", "", nil))
	if file["content"] != "export const days = 7\n" || file["writable"] != false || file["readonly"] != "imported" || file["rev"] == "" {
		t.Errorf("/code/file: %v", file)
	}
	if w := call(t, b.apiCodeFile, mallory, "GET", "/code/file?component="+path+"&file=../../data/users.json", "", nil); w.Code == 200 {
		t.Errorf("/code/file out of the tree: %d %s", w.Code, w.Body)
	}
	put := call(t, b.apiCodeFileWrite, mallory, "PUT", "/code/file?component="+path+"&file=index.html", `{"content":"mine","base":""}`, nil)
	if pj := answerOf(t, put); put.Code != http.StatusConflict || pj["refusal"] != "imported" || !strings.Contains(fmt.Sprint(pj["error"]), srcStatic) {
		t.Errorf("PUT /code/file: %d %s", put.Code, put.Body)
	}
	if ents, _ := os.ReadDir(c.Dir); len(ents) != 0 {
		t.Errorf("a refused write left %v in the directory", ents)
	}
	if log := answerOf(t, call(t, b.apiGitLog, mallory, "GET", "/git/log?component="+path, "", nil)); log["repo"] != false {
		t.Errorf("/git/log: %v", log)
	}
	// nothing in the workspace to copy: a clone of it is refused, and makes nothing
	if w := call(t, b.apiClone, mallory, "POST", "/clone", `{"from":"`+path+`","to":"apps/cal-copy"}`, nil); w.Code != http.StatusConflict ||
		!strings.Contains(w.Body.String(), "import its source again") {
		t.Errorf("POST /clone of an imported tile: %d %s", w.Code, w.Body)
	}
	if _, err := os.Lstat(filepath.Join(b.Reg.Root, "apps", "cal-copy")); err == nil {
		t.Error("a refused clone left its directory")
	}
	// another tile's answers gain the word for why, and nothing else moved
	if err := st.GrantTile("rita", keyVictim, users.LevelRead); err != nil {
		t.Fatal(err)
	}
	other := answerOf(t, call(t, b.apiCodeTree, principalFor(t, st, "rita"), "GET", "/code/tree?component="+keyVictim, "", nil))
	if other["writable"] != false || other["readonly"] != "access" {
		t.Errorf("/code/tree of a tile she may only read: %v", other)
	}
	admin := answerOf(t, call(t, b.apiCodeTree, auth.Principal{Owner: true}, "GET", "/code/tree?component="+keyAttack, "", nil))
	if _, has := admin["readonly"]; admin["writable"] != true || has {
		t.Errorf("/code/tree for someone who may write: %v", admin)
	}
}

// covers D288 — a folder import takes the folder alone; a tile with a
// backend is refused on a host without isolation, with the sentence people
// read; both the dry run and the real one, and neither leaves anything.
func TestImportFolderAndBackend(t *testing.T) {
	b, _, dp, src := importFx(t)
	admin := auth.Principal{Owner: true}
	w := call(t, b.apiImportsCreate, admin, "POST", "/imports", `{"source":"`+srcFolder+`","path":"apps/team/cal"}`, nil)
	if w.Code != 200 {
		t.Fatalf("a folder import: %d %s", w.Code, w.Body)
	}
	it, ok := dp.ImportOf("apps/team/cal")
	if !ok || it.Import.Folder != "calendar" || it.Import.URL != "https://example.com/acme/tiles" {
		t.Fatalf("import: %+v %v", it, ok)
	}
	tree := answerOf(t, call(t, b.apiCodeTree, admin, "GET", "/code/tree?component=apps/team/cal", "", nil))
	if files := tree["files"].([]any); len(files) != 1 || files[0].(map[string]any)["path"] != "index.html" {
		t.Errorf("the folder import holds %v, want the folder's one file", tree["files"])
	}

	before := wsSnapshot(t, b.Reg.Root)
	for _, body := range []string{`{"source":"` + srcGo + `"}`, `{"source":"` + srcGo + `","dryRun":true}`} {
		w := call(t, b.apiImportsCreate, admin, "POST", "/imports", body, nil)
		if j := answerOf(t, w); w.Code != http.StatusConflict || j["refusal"] != "isolation" || j["error"] != deployments.ImportIsolationMsg {
			t.Errorf("%s: %d %s", body, w.Code, w.Body)
		}
		if d := snapshotDiff(before, wsSnapshot(t, b.Reg.Root)); len(d) > 0 {
			t.Errorf("%s changed:\n  %s", body, strings.Join(d, "\n  "))
		}
	}
	if len(src.fetched) == 0 {
		t.Error("premise: the refusals came after a fetch")
	}
}

// covers D288 — every refusal of POST /imports leaves the workspace as it
// was: the tree, the tile-names table, the deployment records, the
// checkpoint stores, the stages, the owner entry. For a member and an admin.
func TestRefusedImportLeavesNothing(t *testing.T) {
	cases := []struct {
		name, body string
		status     int
		refusal    string
		prep       func(src *fakeSource)
	}{
		{"not a repository address", `{"source":"not a repo"}`, 400, "address", nil},
		{"no such ref", `{"source":"` + srcStatic + `","follow":{"kind":"branch","name":"v9"}}`, 404, "ref", nil},
		{"the repository went away before the fetch", `{"source":"` + srcStatic + `"}`, 502, "unreachable", func(s *fakeSource) { s.unreachable = true }},
		{"not a tile", `{"source":"` + srcNoTile + `"}`, 400, "not-a-tile", nil},
		{"a manifest that doesn't parse", `{"source":"` + srcBroken + `"}`, 400, "not-a-tile", nil},
		{"uses that exist nowhere", `{"source":"` + srcUses + `"}`, 400, "uses", nil},
		{"a policy this xbind doesn't know", `{"source":"` + srcStatic + `","policy":{"mode":"sometimes"}}`, 400, "", nil},
		{"a follow that is none", `{"source":"` + srcStatic + `","follow":{"kind":"branch"}}`, 400, "", nil},
		{"a path that exists", `{"source":"` + srcStatic + `","path":"` + keyAttack + `"}`, 409, "", nil},
		{"a path with a ~", `{"source":"` + srcStatic + `","path":"apps/a~b"}`, 403, "", nil},
		{"a sealed path", `{"source":"` + srcStatic + `","path":"xbin/x"}`, 400, "", nil},
		{"an unknown field", `{"source":"` + srcStatic + `","ref":"main"}`, 400, "", nil},
	}
	for _, admin := range []bool{false, true} {
		for _, c := range cases {
			t.Run(fmt.Sprintf("admin=%v/%s", admin, c.name), func(t *testing.T) {
				b, st, _, src := importFx(t)
				who := principalFor(t, st, "mallory")
				if admin {
					who = auth.Principal{Owner: true}
				}
				if c.prep != nil {
					c.prep(src)
				}
				before, owners := wsSnapshot(t, b.Reg.Root), st.Owner("apps/cal")
				w := call(t, b.apiImportsCreate, who, "POST", "/imports", c.body, nil)
				j := answerOf(t, w)
				if w.Code != c.status || c.refusal != "" && j["refusal"] != c.refusal {
					t.Fatalf("answer %d %s, want %d %q", w.Code, w.Body, c.status, c.refusal)
				}
				if c.name == "uses that exist nowhere" && (!reflect.DeepEqual(j["missing"], []any{"apps/gone", "res:apps/gone/db"}) ||
					!strings.Contains(fmt.Sprint(j["error"]), "It can't be imported: it uses apps/gone, which doesn't exist in this workspace.")) {
					t.Errorf("the refusal: %s", w.Body)
				}
				if d := snapshotDiff(before, wsSnapshot(t, b.Reg.Root)); len(d) > 0 {
					t.Errorf("changed:\n  %s", strings.Join(d, "\n  "))
				}
				for _, p := range []string{"apps/cal", "apps/notes", "apps/broken", "apps/uses"} {
					if _, ok := b.Reg.Component(p); ok {
						t.Errorf("%s is registered", p)
					}
					if h, _ := b.Reg.NameHolder(p); h != "" {
						t.Errorf("the claim on %s stayed: %q", p, h)
					}
					if st.Owner(p) != "" && p != "apps/cal" || p == "apps/cal" && st.Owner(p) != owners {
						t.Errorf("an owner entry stayed at %s: %q", p, st.Owner(p))
					}
				}
			})
		}
	}

	// A read-only session imports nothing and dials out for nothing.
	b, st, _, src := importFx(t)
	viewAs := principalFor(t, st, "mallory")
	viewAs.Impersonator = "owner"
	for _, h := range []struct {
		name string
		do   func() *httptest.ResponseRecorder
	}{
		{"POST /imports", func() *httptest.ResponseRecorder {
			return call(t, b.apiImportsCreate, viewAs, "POST", "/imports", `{"source":"`+srcStatic+`"}`, nil)
		}},
		{"GET /imports/resolve", func() *httptest.ResponseRecorder {
			return call(t, b.apiImportsResolve, viewAs, "GET", "/imports/resolve?source="+srcStatic, "", nil)
		}},
	} {
		if w := h.do(); w.Code != http.StatusForbidden {
			t.Errorf("%s in a view-as session: %d %s", h.name, w.Code, w.Body)
		}
	}
	if len(src.fetched) != 0 {
		t.Error("a read-only session's request reached the source")
	}
	// An xbind without a source says so.
	b.ImportSource = nil
	if w := call(t, b.apiImportsCreate, auth.Principal{Owner: true}, "POST", "/imports", `{"source":"`+srcStatic+`"}`, nil); w.Code != http.StatusNotImplemented {
		t.Errorf("POST /imports without a source: %d %s", w.Code, w.Body)
	}
}

// covers D288 — a dry run answers what an import would create and makes
// nothing; resolve says what a source is before anything is asked for.
func TestImportDryRunAndResolve(t *testing.T) {
	b, st, _, _ := importFx(t)
	mallory := principalFor(t, st, "mallory")
	before := wsSnapshot(t, b.Reg.Root)

	w := call(t, b.apiImportsCreate, mallory, "POST", "/imports", `{"source":"`+srcStatic+`","dryRun":true,"policy":{"mode":"notify","wait":"24h"}}`, nil)
	j := answerOf(t, w)
	if w.Code != 200 || j["dryRun"] != true || j["path"] != "apps/cal" {
		t.Fatalf("dry run: %d %s", w.Code, w.Body)
	}
	im := j["import"].(map[string]any)
	if im["spec"] != srcStatic || im["policy"].(map[string]any)["mode"] != "notify" || len(fmt.Sprint(im["current"].(map[string]any)["commit"])) != 40 {
		t.Errorf("dry run's import: %v", im)
	}
	if pg := j["pendingGrants"].([]any); len(pg) != 1 || pg[0].(map[string]any)["target"] != keyVictim {
		t.Errorf("dry run's pendingGrants: %v", j["pendingGrants"])
	}
	for _, c := range []struct{ source, refusal string }{{srcNoTile, "not-a-tile"}, {srcUses, "uses"}, {srcGo, "isolation"}} {
		w := call(t, b.apiImportsCreate, mallory, "POST", "/imports", `{"source":"`+c.source+`","dryRun":true}`, nil)
		if answerOf(t, w)["refusal"] != c.refusal || w.Code < 400 {
			t.Errorf("dry run of %s: %d %s, want %s", c.source, w.Code, w.Body, c.refusal)
		}
	}
	if w := call(t, b.apiImportsCreate, mallory, "POST", "/imports", `{"source":"`+srcStatic+`","path":"`+keyAttack+`","dryRun":true}`, nil); w.Code != http.StatusConflict {
		t.Errorf("dry run onto a path that exists: %d %s", w.Code, w.Body)
	}

	r := answerOf(t, call(t, b.apiImportsResolve, mallory, "GET", "/imports/resolve?source="+srcStatic, "", nil))
	tile, _ := r["tile"].(map[string]any)
	if tile == nil || tile["title"] != "Calendar" || tile["runtime"] != "static" || tile["hasIndex"] != true || len(tile["uses"].([]any)) != 1 ||
		r["suggestedPath"] != "apps/cal" || r["defaultBranch"] != "main" || r["source"].(map[string]any)["spec"] != srcStatic ||
		r["notATile"] != nil || r["refused"] != nil {
		t.Errorf("resolve: %v", r)
	}
	r = answerOf(t, call(t, b.apiImportsResolve, mallory, "GET", "/imports/resolve?source="+srcNoTile, "", nil))
	if r["tile"] != nil || r["notATile"] != srcNoTile+" isn't a tile: it has no xbin.json or index.html." {
		t.Errorf("resolve of what isn't a tile: %v", r)
	}
	r = answerOf(t, call(t, b.apiImportsResolve, mallory, "GET", "/imports/resolve?source="+srcFolder, "", nil))
	if r["suggestedPath"] != "apps/calendar" || r["source"].(map[string]any)["folder"] != "calendar" || r["tile"] == nil || r["movedFrom"] != nil {
		t.Errorf("resolve of a folder: %v", r)
	}
	// a repository that moved: where it is, and what was typed (the review of 2026-12-07)
	b.ImportSource.(*fakeSource).movedTo = map[string]string{srcFolder: "https://example.com/acme/tiles-2"}
	r = answerOf(t, call(t, b.apiImportsResolve, mallory, "GET", "/imports/resolve?source="+srcFolder, "", nil))
	if r["movedFrom"] != srcFolder || r["source"].(map[string]any)["url"] != "https://example.com/acme/tiles-2" || r["source"].(map[string]any)["spec"] != "example.com/acme/tiles-2//calendar" {
		t.Errorf("resolve of a repository that moved: %v", r)
	}
	b.ImportSource.(*fakeSource).movedTo = nil
	r = answerOf(t, call(t, b.apiImportsResolve, mallory, "GET", "/imports/resolve?source="+srcGo, "", nil))
	if rf, _ := r["refused"].(map[string]any); rf == nil || rf["refusal"] != "isolation" || r["tile"].(map[string]any)["runtime"] != "go" {
		t.Errorf("resolve of a backend tile on a host without isolation: %v", r)
	}
	if w := call(t, b.apiImportsResolve, mallory, "GET", "/imports/resolve?source=nothing", "", nil); w.Code != 400 || answerOf(t, w)["refusal"] != "address" {
		t.Errorf("resolve of no address: %d %s", w.Code, w.Body)
	}
	if w := call(t, b.apiImportsResolve, mallory, "GET", "/imports/resolve", "", nil); w.Code != 400 {
		t.Errorf("resolve of nothing: %d %s", w.Code, w.Body)
	}

	if d := snapshotDiff(before, wsSnapshot(t, b.Reg.Root)); len(d) > 0 {
		t.Errorf("dry runs and looks changed the workspace:\n  %s", strings.Join(d, "\n  "))
	}
}

// covers D288 — an import over what a removed imported tile left at the
// path: the old record, its state file and its stage are set aside by the
// creation and put back when it is refused; when it goes through they are
// gone, and the new tile's own stage stands.
func TestImportOverARemovedImport(t *testing.T) {
	b, _, dp, src := importFx(t)
	admin := auth.Principal{Owner: true}
	const path = "apps/cal"
	if w := call(t, b.apiImportsCreate, admin, "POST", "/imports", `{"source":"`+srcStatic+`"}`, nil); w.Code != 200 {
		t.Fatalf("the first import: %d %s", w.Code, w.Body)
	}
	state := deployments.ImportStatePath(b.Reg.Root, path)
	if err := os.MkdirAll(filepath.Dir(state), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(state, []byte(`{"seen":[{"commit":"old"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	// the tile is removed: its directory goes, its record and store stay
	if err := os.Remove(filepath.Join(b.Reg.Root, filepath.FromSlash(path))); err != nil {
		t.Fatal(err)
	}
	_ = b.Reg.Rescan()
	if _, ok := b.Reg.Component(path); ok {
		t.Fatal("premise: the removed tile is gone from the registry")
	}
	if got := b.pathLeftovers(path, "user:mallory", "mallory"); !slices.Contains(got, "deployment record") || !slices.Contains(got, "import state") || !slices.Contains(got, "import stage") {
		t.Errorf("leftovers at the path: %v", got)
	}

	before := wsSnapshot(t, b.Reg.Root)
	src.unreachable = true
	if w := call(t, b.apiImportsCreate, admin, "POST", "/imports", `{"source":"`+srcUses+`","path":"`+path+`"}`, nil); w.Code != http.StatusBadGateway {
		t.Fatalf("premise: the second import is refused: %d %s", w.Code, w.Body)
	}
	if d := snapshotDiff(before, wsSnapshot(t, b.Reg.Root)); len(d) > 0 {
		t.Errorf("a refused import over a removed one changed:\n  %s", strings.Join(d, "\n  "))
	}
	if rec := dp.Lookup(path).Record; rec == nil || rec.Import == nil || rec.Import.Spec != srcStatic {
		t.Errorf("the removed tile's record isn't back: %+v", rec)
	}
	if _, ok := dp.ImportOf(path); ok || len(dp.Imports()) != 0 {
		t.Error("a removed tile's leftover record lists as an imported tile")
	}

	src.unreachable = false
	if w := call(t, b.apiImportsCreate, admin, "POST", "/imports", `{"source":"`+srcFolder+`","path":"`+path+`"}`, nil); w.Code != 200 {
		t.Fatalf("the second import: %d %s", w.Code, w.Body)
	}
	if it, ok := dp.ImportOf(path); !ok || it.Import.Spec != srcFolder {
		t.Errorf("the path's import: %+v %v", it, ok)
	}
	if _, err := os.Lstat(state); err == nil {
		t.Error("the removed tile's import state outlived it")
	}
	if _, err := os.Lstat(deployments.ImportStage(b.Reg.Root, path).Dir); err != nil {
		t.Errorf("the new tile's stage: %v", err)
	}
	if ents, _ := os.ReadDir(filepath.Join(b.Reg.Root, "data", "deployments")); slices.ContainsFunc(ents, func(e os.DirEntry) bool { return strings.HasPrefix(e.Name(), ".aside-") }) {
		t.Errorf("what was set aside stayed: %v", ents)
	}
}

// covers D288 D39 — an ownership transfer keeps the import: the record is
// rewritten to the new owner in the same step, so the tile never reads as
// another's and keeps serving the version it ran.
func TestImportSurvivesATransfer(t *testing.T) {
	b, st, dp, _ := importFx(t)
	mallory := principalFor(t, st, "mallory")
	const path = "apps/cal"
	if w := call(t, b.apiImportsCreate, mallory, "POST", "/imports", `{"source":"`+srcStatic+`"}`, nil); w.Code != 200 {
		t.Fatalf("POST /imports: %d %s", w.Code, w.Body)
	}
	if _, err := st.Upsert(users.User{ID: "dave", Role: users.RoleUser}, "password"); err != nil {
		t.Fatal(err)
	}
	if err := b.rewriteDeploymentOwner(path, "user:dave"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetOwner(path, "user:dave"); err != nil {
		t.Fatal(err)
	}
	found := dp.Lookup(path)
	if found.State != deployments.RecordActive || found.Record.Owner != "user:dave" || found.Record.Import == nil || found.Record.Import.Spec != srcStatic {
		t.Fatalf("after the transfer: state %v, %+v", found.State, found.Record)
	}
	_ = b.Reg.Rescan()
	if c, ok := b.Reg.Component(path); !ok || !c.Imported || c.ManifestErr != "" {
		t.Errorf("the tile after the transfer: %+v %v", c, ok)
	}
}

// covers D288 — a backup of an imported tile carries its record, import
// included, verbatim, and its checkpoint store.
func TestImportInABackup(t *testing.T) {
	b, _, _, _ := importFx(t)
	const path = "apps/cal"
	if w := call(t, b.apiImportsCreate, auth.Principal{Owner: true}, "POST", "/imports", `{"source":"`+srcStatic+`"}`, nil); w.Code != 200 {
		t.Fatalf("POST /imports: %d %s", w.Code, w.Body)
	}
	db := b.deploymentBackupFor(path)
	if db == nil || db.store == "" {
		t.Fatalf("the backup's deployment section: %+v", db)
	}
	var rec struct {
		Import struct{ Spec string }
	}
	on, err := os.ReadFile(filepath.Join(b.Reg.Root, "data", "deployments", util.TileKey(path)+".json"))
	if err != nil || string(db.record) != string(on) || json.Unmarshal(db.record, &rec) != nil || rec.Import.Spec != srcStatic {
		t.Errorf("the archived record isn't the tile's, verbatim, with its import: %s (%v)", db.record, err)
	}
	if _, err := deployments.ParseRecord(db.record, path); err != nil {
		t.Errorf("the archived record doesn't validate as a restore checks it: %v", err)
	}
}

var _ = registry.Use{}
