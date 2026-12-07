package broker

// imports.go — imported tiles at the broker (D288): a tile whose code is a
// git repository's, or a folder of one, kept up to date by xbind
// (docs/imported-tiles.md, docs/protocol/imports.md).
//
//	GET  /imports/resolve?source=<text>[&ref=]   what a source is, before importing it
//	POST /imports {source, path?, owner?, follow?, policy?, dryRun?, commit?, exact?}   import it as a tile
//	GET  /imports[?tile=]                         the imported tiles the caller may read
//
// The existing one-time clone (POST /git/import, gitimport.go) is unchanged:
// it makes a local, editable tile with an origin. An import makes a tile
// with no files of its own: the directory is made empty, and the deployments
// plane pins its main to a checkpoint of one commit of the source
// (deployments.CreateImport). Creating one is a creation like any other, and
// keeps every rule of one (tilenames.go): the owner, the create authority at
// the path, one creation at a time, the names claimed, a removed tile's
// state set aside — and after any refusal the workspace is as it was.
//
// Three halves meet here, each behind an interface so that none needs the
// others to be there: the plane (ImportPlane: the record and the code), the
// source (ImportSource: resolving and fetching, internal/gitsrc) and the
// update checker (ImportChecker: what it last saw, internal/imports).
// Without the plane or the source the routes that need them answer 501;
// without the checker the listing carries the records alone.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/gitauth"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/jsonc"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/util"
)

const importsDocs = "/docs/protocol/imports.md"

// ImportPlane is the deployments plane's side of imported tiles
// (*deployments.Plane).
type ImportPlane interface {
	CreateImport(ctx context.Context, n deployments.NewImport) (*deployments.CreatedImport, error)
	Imports() []deployments.ImportedTile
	ImportOf(tile string) (deployments.ImportedTile, bool)
	ImportSummary(tile string) (deployments.ImportBrief, bool)
	MayManageImport(pr auth.Principal, tile string) error
	MayCheckImport(pr auth.Principal, tile string) error
	ImportCans(pr auth.Principal, tile string) (check, manage bool)
	// UnfilledRoot is where the files of an imported tile whose work tree
	// was never filled are read from: the materialized version main runs.
	UnfilledRoot(tile string) (root, spec, version string, ok bool, err error)
}

// ImportSource is what the broker asks of a git source: internal/gitsrc's
// Remote. Resolve makes what a person typed exact, dialing out (probes and
// one ls-remote); Fetch brings one commit of it into a stage — which it
// makes when missing — and leaves the tile's folder as a parentless commit
// at gitsrc.RefNext there.
type ImportSource interface {
	Resolve(ctx context.Context, text, ref string) (gitsrc.Resolved, error)
	Fetch(ctx context.Context, stage gitsrc.Stage, src gitsrc.Source, commit string) (gitsrc.Fetched, error)
}

// ImportChecker is what the broker asks of the update checker
// (internal/imports). Defaults is the workspace's update policy, GET
// /imports' defaults ({mode, wait, every}). Item is what it holds for one
// imported tile, a JSON object whose keys are merged into that tile's item
// (state, effective, next, …; tile, import and can stay the route's), and
// whether a version newer than the one it runs is known (/components'
// update). Kick asks it to look at the records now: a tile was just
// imported.
type ImportChecker interface {
	Defaults() any
	Item(tile string) (item any, update, ok bool)
	Kick()
}

// ImportHooks are the three halves, installed at boot (Broker embeds them);
// each nil until then.
type ImportHooks struct {
	ImportPlane   ImportPlane
	ImportSource  ImportSource
	ImportChecker ImportChecker
	ImportActs    ImportActs // the acts on an import (importacts.go); SetImportService installs it with ImportChecker
	// ImportSignIns is the workspace's sign-ins for private repositories, and
	// ImportKeys what makes their ssh keys (imports_signins.go, D296).
	ImportSignIns *gitauth.Store
	ImportKeys    ImportKeys
	// importAttaching are the tiles POST /imports/attach gave a sign-in
	// whose deploy hasn't committed the import yet (ImportAttaching).
	importAttaching sync.Map
}

func (b *Broker) registerImports(srv *server.Server) {
	srv.RegisterAPI("GET /imports/resolve", b.apiImportsResolve)
	srv.RegisterAPI("POST /imports", b.apiImportsCreate)
	srv.RegisterAPI("GET /imports", b.apiImportsList)
	b.registerImportActs(srv)
	b.registerImportSignIns(srv) // (D296)
	b.registerImportMoved(srv)   // a repository that moved (imports_moved.go)
}

// The built-in update policy, when no checker says the workspace's.
var builtinImportDefaults = map[string]string{"mode": deployments.ImportAuto, "wait": "0s", "every": "24h"}

// importRefusal answers a refusal of the imports routes: the sentence, the
// word a client acts on, and what more says of it (a refused host's marker,
// gitreach.go).
func importRefusal(w http.ResponseWriter, status int, refusal, msg string, more ...map[string]any) {
	out := map[string]any{"error": msg, "docs": importsDocs}
	if refusal != "" {
		out["refusal"] = refusal
	}
	for _, m := range more {
		for k, v := range m {
			out[k] = v
		}
	}
	server.WriteJSON(w, status, out)
}

// importsWired answers 501 while a half the route needs isn't installed.
func (b *Broker) importsWired(w http.ResponseWriter, source bool) bool {
	if b.ImportPlane == nil || source && b.ImportSource == nil {
		importRefusal(w, http.StatusNotImplemented, "", "imported tiles aren't available on this xbind")
		return false
	}
	return true
}

// mayImport is the gate of the routes that dial out before a path is known:
// whoever may create a tile — a person who can own one (resolveCreateOwner),
// an admin, or a tile holding the workspace-management grant — and never a
// read-only session. The path's own authority is judged where the path is
// (checkTileAt).
func (b *Broker) mayImport(w http.ResponseWriter, r *http.Request, ownerAsk string) bool {
	p := auth.PrincipalOf(r)
	if p.ReadOnly() { // a view-as session or a preview: nothing dials out, nothing is made (D234)
		server.WriteError(w, http.StatusForbidden, "read-only: looking a repository up dials out, which a read-only session doesn't do", "/docs/auth.md")
		return false
	}
	if b.IsAdmin(p) {
		return true
	}
	if p.Component != "" {
		if role, ok := b.governanceRole(p, "xbin"); !ok || !roleSatisfies(role, "writer", nil) {
			server.WriteError(w, http.StatusForbidden, "importing a tile from a tile needs the workspace-management grant — declare {\"target\":\"xbin\",\"role\":\"writer\"} in \"uses\" and have the owner approve it", "/docs/auth.md")
			return false
		}
		if p.UserID == "" {
			return true
		}
	}
	owner, msg := b.resolveCreateOwner(p, ownerAsk)
	if msg == "" && owner == "" && p.Component == "" {
		msg = "importing a tile needs an account that can own one"
	}
	if msg != "" {
		server.WriteError(w, http.StatusForbidden, msg, "/docs/auth.md")
		return false
	}
	return true
}

// sourceErr answers a failure of the source in its own sentence (gitsrc
// wraps each with one for people) and the status its kind has.
func sourceErr(w http.ResponseWriter, err error) {
	status, refusal, msg := sourceRefusal(err)
	more := map[string]any{}
	signInFields(more, err) // whether a sign-in could open it, or which was refused (D296)
	importRefusal(w, status, refusal, msg, reachMore(err), more)
}

func sourceRefusal(err error) (status int, refusal, msg string) {
	msg = firstLine(err.Error())
	var se *gitsrc.Error
	if errors.As(err, &se) { // a sentence written for people: whole, never cut mid-way
		msg, _, _ = strings.Cut(se.Msg, "\n")
		if len(msg) > 800 {
			msg = strings.ToValidUTF8(msg[:800], "") + "…"
		}
	}
	switch {
	case errors.Is(err, gitsrc.ErrAddress):
		return http.StatusBadRequest, "address", msg
	case errors.Is(err, gitsrc.ErrNoRef):
		return http.StatusNotFound, "ref", msg
	case errors.Is(err, gitsrc.ErrNoFolder):
		return http.StatusNotFound, "folder", msg
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return http.StatusGatewayTimeout, "unreachable", "the repository didn't answer in time: " + msg
	case errors.Is(err, gitsrc.ErrSignInUnavailable): // the vault sealed: nothing was dialed (D296)
		return http.StatusServiceUnavailable, "signin-unavailable", msg
	case errors.Is(err, gitsrc.ErrMoved): // moved again since the look-up answered: look again (imports_moved.go)
		return http.StatusConflict, "moved", msg
	case se != nil && se.HostKey:
		return http.StatusBadGateway, "host-key", msg
	}
	return http.StatusBadGateway, "unreachable", msg // gitsrc.ErrUnreachable, and whatever else a fetch met
}

// followRef is the ref a requested follow resolves with: a branch or a pin
// by its name, version tags as "latest"; "" leaves it to the source's text.
func followRef(f *gitsrc.Follow) (string, error) {
	switch {
	case f == nil || f.Kind == "" && f.Name == "":
		return "", nil
	case f.Kind == gitsrc.FollowTags && f.Name == "":
		return "latest", nil // the version tags, their prefix detected
	case f.Kind == gitsrc.FollowTags:
		return f.Name + "*", nil // the version tags of that prefix: calendar-v1.2.0 for "calendar-"
	case (f.Kind == gitsrc.FollowBranch || f.Kind == gitsrc.FollowPin) && f.Name != "":
		return f.Name, nil
	}
	return "", errors.New(`follow is {"kind":"branch","name":"<branch>"}, {"kind":"tags","name"?:"<tags' prefix>"} or {"kind":"pin","name":"<tag or commit>"}`)
}

// stageTile is what the folder a fetch left in a stage declares, read with
// confined git (D78) from the stage's own commit: nothing of it is trusted
// beyond being shown, and the import itself reads the checkpoint again.
type stageTile struct {
	hasManifest, hasIndex bool
	hasNative             bool // a native.js at its top
	manifest              registry.Manifest
	manifestErr           string
	scope                 *registry.ScopeManifest
	notes                 []string
}

const stageFileMax = 1 << 20

// readStage reads xbin.json, index.html and scope.json at the top of the
// tree at gitsrc.RefNext in st: which are there (one ls-tree), and the two
// manifests' content (cat-file of a regular file's blob; a link there is
// named and left for the import to read).
func (b *Broker) readStage(ctx context.Context, st gitsrc.Stage) (stageTile, error) {
	var out stageTile
	git := func(max int, args ...string) ([]byte, error) {
		return confine.GitBytes(ctx, confine.Cmd{Root: b.Reg.Root, Dir: st.Dir, ReadOnlyDir: true, Timeout: time.Minute,
			MaxOutput: max + 1, Truncate: true, Env: []string{"GIT_NO_LAZY_FETCH=1"}}, args...)
	}
	listing, err := git(64<<10, "ls-tree", "-z", gitsrc.RefNext, "--", "xbin.json", "index.html", "scope.json", "native.js")
	if err != nil {
		return out, fmt.Errorf("reading the fetched version: %s", firstLine(err.Error()))
	}
	mode := map[string]string{}
	for _, rec := range strings.Split(string(listing), "\x00") {
		head, name, ok := strings.Cut(rec, "\t")
		if f := strings.Fields(head); ok && len(f) == 3 && f[1] == "blob" {
			mode[name] = f[0]
		}
	}
	regular := func(name string) bool { return mode[name] == "100644" || mode[name] == "100755" }
	read := func(name string, into any) string {
		blob, err := git(stageFileMax, "cat-file", "blob", gitsrc.RefNext+":"+name)
		switch {
		case err != nil:
			return name + " can't be read"
		case len(blob) > stageFileMax:
			return fmt.Sprintf("%s is larger than %d bytes", name, stageFileMax)
		}
		if err := jsonc.Unmarshal(blob, into); err != nil {
			return name + " doesn't parse"
		}
		return ""
	}
	out.hasManifest, out.hasIndex, out.hasNative = mode["xbin.json"] != "", mode["index.html"] != "", mode["native.js"] != ""
	switch {
	case regular("xbin.json"):
		if out.manifestErr = read("xbin.json", &out.manifest); out.manifestErr != "" {
			out.manifest = registry.Manifest{}
		}
	case out.hasManifest:
		// what runs a tile follows the link to another file of the tree: the
		// tile shown here must be the one that runs, so it is no tile to
		// import (the checkpoint store refuses it too, admit_trees.go)
		out.manifestErr = "xbin.json is a symbolic link, and a tile's xbin.json must be a file"
	}
	for _, name := range []string{"scope.json", "native.js"} {
		if mode[name] != "" && !regular(name) && out.manifestErr == "" {
			out.manifestErr = name + " is a symbolic link, and a tile's " + name + " must be a file"
		}
	}
	if regular("scope.json") {
		sm := &registry.ScopeManifest{}
		if read("scope.json", sm) == "" {
			out.scope = sm
		}
	}
	return out, nil
}

// notATile says why what a stage holds can't be imported as a tile, with
// its refusal word; "" when it can. where names the place for people:
// "calendar in github.com/acme/tiles", or the repository alone.
func (b *Broker) notATile(t stageTile, where string) (refusal, msg string) {
	switch {
	case !t.hasManifest && !t.hasIndex:
		return "not-a-tile", where + " isn't a tile: it has no xbin.json or index.html."
	case t.manifestErr != "":
		return "not-a-tile", where + " can't be imported: its " + t.manifestErr + "."
	case (&registry.Component{Manifest: t.manifest}).HasBackend() && !confine.Isolated():
		return "isolation", deployments.ImportIsolationMsg
	}
	return "", ""
}

// sourcePlace names a source's place for people: the folder in the
// repository, or the repository.
func sourcePlace(src gitsrc.Source) string {
	repo := strings.TrimSuffix(src.Spec, "/"+src.Folder)
	if src.Folder == "" || repo == src.Spec {
		return src.Spec
	}
	return src.Folder + " in " + repo
}

// missingTargets are the uses of code about to become tile that exist
// nowhere in the workspace (missingUse), by target.
func (b *Broker) missingTargets(tile string, uses []registry.Use, own *registry.ScopeManifest) []string {
	var out []string
	for _, u := range uses {
		if b.missingUse(u.Target, tile, own) != "" && !slices.Contains(out, u.Target) {
			out = append(out, u.Target)
		}
	}
	return out
}

// MissingImportUses is the deployments plane's question before it installs
// a version by itself (deployments.ImportHooks.MissingUses): the targets it
// uses that exist nowhere in the workspace.
func (b *Broker) MissingImportUses(tile string, uses []registry.Use, own *registry.ScopeManifest) []string {
	return b.missingTargets(tile, uses, own)
}

func missingUsesMsg(targets []string) string {
	lines := make([]string, len(targets))
	for i, t := range targets {
		lines[i] = "It can't be imported: it uses " + t + ", which doesn't exist in this workspace."
	}
	return strings.Join(lines, "\n")
}

// tempStage is a stage for one look at a source, under the workspace's
// .xbin/imports like every stage, removed by done. Its name is a temporary
// stage's (gitsrc.Remote.TempStage's form), so the sweep at boot removes
// one a crash left behind.
func (b *Broker) tempStage() (gitsrc.Stage, func()) {
	dir := filepath.Join(b.Reg.Root, ".xbin", "imports", fmt.Sprintf("tmp-%d-%s.git", time.Now().Unix(), util.RandomToken(8)))
	return gitsrc.Stage{Dir: dir}, func() { removeStage(dir) }
}

// removeStage removes a stage this broker's own fetch made — xbind's own
// directory, under .xbin/imports — and the directories above it that it
// leaves empty. Under the stage's lock, as the source removes one: another
// request's fetch into the same tile's stage is never cut from under it
// (D293). A stage that isn't one of the workspace's, or stays held, is left.
func removeStage(dir string) {
	root := filepath.Dir(filepath.Dir(filepath.Dir(dir))) // <root>/.xbin/imports/<name>.git
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := gitsrc.New(root).RemoveStage(ctx, gitsrc.Stage{Dir: dir}); err != nil {
		slog.Warn("imports: a stage couldn't be removed", "err", firstLine(err.Error()))
	}
	_ = os.Remove(filepath.Dir(dir))               // .xbin/imports, only when empty
	_ = os.Remove(filepath.Dir(filepath.Dir(dir))) // .xbin, only when empty: never in a workspace that ran
}

// suggestPath is a free path for a tile imported from src: apps/<the
// folder's or the repository's name>, numbered when taken.
func (b *Broker) suggestPath(src gitsrc.Source) string {
	name := src.Folder
	if name == "" {
		name = strings.TrimSuffix(strings.TrimRight(src.URL, "/"), ".git")
	}
	if i := strings.LastIndexAny(name, "/:"); i >= 0 {
		name = name[i+1:]
	}
	base := "apps/" + cmp.Or(util.Slugify(name), "tile")
	for n := 1; n < 20; n++ {
		p := base
		if n > 1 {
			p = fmt.Sprintf("%s-%d", base, n)
		}
		if _, err := os.Lstat(filepath.Join(b.Reg.Root, filepath.FromSlash(p))); err != nil && b.guardNewComponentTree(p) == nil {
			return p
		}
	}
	return base
}

// tileBrief is resolve's word on the tile found at a source.
type tileBrief struct {
	Title     string         `json:"title,omitempty"`
	Runtime   string         `json:"runtime"`
	HasIndex  bool           `json:"hasIndex"`
	Uses      []registry.Use `json:"uses"`
	Partition []string       `json:"partition,omitempty"`
	Native    bool           `json:"native,omitempty"`
}

func briefOf(t stageTile) *tileBrief {
	m := t.manifest
	native := t.hasNative || m.Native != nil && m.Native.Entry != ""
	if m.Native != nil && m.Native.Off {
		native = false
	}
	out := &tileBrief{Title: m.Title, Runtime: cmp.Or(m.Runtime, "static"), HasIndex: t.hasIndex, Uses: m.Uses, Partition: m.Partition, Native: native}
	if out.Uses == nil {
		out.Uses = []registry.Use{}
	}
	return out
}

// GET /imports/resolve?source=<text>[&ref=] — what a source is, before
// anything is made: the source made exact, what it publishes, the version
// it names now, and the tile found there. It dials out (the probes and
// ls-remote of the source, then a fetch of that one commit into a stage
// that is removed again), so it is refused for a read-only session.
//
// With tile=<path> the look-up is that tile's — the Source section's
// Change… form looking up the source it would follow next — and its runs
// have the tile's scope, so its own sign-in applies as in its checks; the
// caller is then someone who may change that tile's import settings (the
// check POST /imports/settings makes), in their own session or through
// the admin tile's frame (signInPerson): never a tile's credential.
func (b *Broker) apiImportsResolve(w http.ResponseWriter, r *http.Request) {
	tile := strings.Trim(strings.TrimSpace(r.URL.Query().Get("tile")), "/")
	if tile == "" {
		if !b.importsWired(w, true) || !b.mayImport(w, r, "") {
			return
		}
	} else {
		if !b.importsWired(w, true) || sealedRefused(w, sealedNone(tile, sealedNoImport)) {
			return
		}
		if _, ok := b.signInPerson(w, auth.PrincipalOf(r)); !ok {
			return
		}
		if !importGate(w, b.ImportPlane.MayManageImport(auth.PrincipalOf(r), tile)) {
			return
		}
		if auth.PrincipalOf(r).ReadOnly() { // a GET that dials out: not from a view-as session or a preview (D234)
			server.WriteError(w, http.StatusForbidden, "read-only: looking a repository up dials out, which a read-only session doesn't do", "/docs/auth.md")
			return
		}
	}
	text := strings.TrimSpace(r.URL.Query().Get("source"))
	if text == "" { // nothing to dial: answered for anyone who may ask (a page asks this to learn the route is there)
		importRefusal(w, http.StatusBadRequest, "address", "Type a repository: github.com/owner/repo, or github.com/owner/repo/folder.")
		return
	}
	if !ownRequest(w, r) { // a GET that dials: never one a browser was made to send (dialgate.go)
		return
	}
	ctx, ok := b.namedSignIn(w, r, strings.TrimSpace(r.URL.Query().Get("signin")), tile) // a draft of the caller's, or the tile's own (D296)
	if !ok {
		return
	}
	done, ok := b.dialFor(w, r)
	if !ok {
		return
	}
	defer done()
	res, err := b.ImportSource.Resolve(ctx, text, strings.TrimSpace(r.URL.Query().Get("ref")))
	if err != nil {
		sourceErr(w, err)
		return
	}
	stage, done := b.tempStage()
	defer done()
	fetched, err := b.ImportSource.Fetch(ctx, stage, res.Source, res.Version.Commit)
	if err != nil {
		sourceErr(w, err)
		return
	}
	if fetched.Tag == "" {
		fetched.Tag = res.Version.Tag
	}
	found, err := b.readStage(ctx, stage)
	if err != nil {
		importRefusal(w, http.StatusBadGateway, "", err.Error())
		return
	}
	tags := res.Tags
	if len(tags) > 50 {
		tags = tags[:50]
	}
	// tagPrefix names the release tags' prefix (calendar- of calendar-v1.2.0)
	// whatever the source follows, so a branch's look-up can offer them too
	// (the create dialog's Follows, D290)
	out := map[string]any{"source": res.Source, "defaultBranch": res.DefaultBranch, "tags": emptyIfNil(tags), "tagPrefix": res.TagPrefix,
		"version": fetched.Version, "tile": nil, "suggestedPath": b.suggestPath(res.Source),
		"notes": emptyIfNil(append(slices.Clone(fetched.Notes), found.notes...))}
	// what an import of it would be refused for, said before anyone tries
	refusal, msg := b.notATile(found, sourcePlace(res.Source))
	if refusal == "not-a-tile" {
		out["notATile"] = msg
	} else {
		out["tile"] = briefOf(found)
	}
	if missing := b.missingTargets(out["suggestedPath"].(string), found.manifest.Uses, found.scope); refusal == "" && len(missing) > 0 {
		refusal, msg = "uses", missingUsesMsg(missing)
	}
	if refusal != "" {
		out["refused"] = map[string]string{"refusal": refusal, "error": msg}
	}
	if res.MovedFrom != "" { // what was typed redirects: source is where it is (imports_moved.go)
		out["movedFrom"] = res.MovedFrom
	}
	server.WriteJSON(w, http.StatusOK, out)
}

// importBody is POST /imports' body.
type importBody struct {
	Source string                    `json:"source"`
	Path   string                    `json:"path"`
	Owner  string                    `json:"owner"`
	Follow *gitsrc.Follow            `json:"follow"`
	Policy *deployments.ImportPolicy `json:"policy"`
	DryRun bool                      `json:"dryRun"`
	SignIn string                    `json:"signin"` // a draft sign-in of the caller's: its runs use it, and it becomes the tile's (D296)
	// Commit is the version the look-up showed (its version.commit, whole):
	// the act imports that commit or nothing — 409 moved when the source
	// names another now (imports_moved.go). "" asks nothing.
	Commit string `json:"commit"`
	// Exact holds the look-up to the repository the source names: refused
	// (409 elsewhere) when it followed a move, or a page named a repository
	// on another host — a line a person's agent wrote showed one host.
	Exact bool `json:"exact"`
}

// POST /imports {source, path?, owner?, follow?, policy?, dryRun?, signin?} — import
// a repository, or a folder of one, as a tile at path (default: resolve's
// suggestedPath). The authority is POST /create's at the path. The answer:
// {path, import, pendingGrants, notes, checkpoint, deploy}; a dry run
// answers what it would create and makes nothing.
func (b *Broker) apiImportsCreate(w http.ResponseWriter, r *http.Request) {
	var body importBody
	err := server.DecodeJSON(r, &body)
	if err == nil && sealedRefused(w, sealedNone(body.Path, sealedNoCreate)) {
		return
	}
	body.Source = strings.TrimSpace(body.Source)
	ref, ferr := followRef(body.Follow)
	switch {
	case err != nil || body.Source == "":
		server.WriteError(w, http.StatusBadRequest, "need {source, path?, owner?, follow?, policy?, dryRun?}: source is a repository, or a folder in one", importsDocs)
		return
	case ferr != nil:
		server.WriteError(w, http.StatusBadRequest, ferr.Error(), importsDocs)
		return
	}
	policy := deployments.ImportPolicy{}
	if body.Policy != nil {
		policy = *body.Policy
		if m := policy.Mode; m != "" && m != deployments.ImportAuto && m != deployments.ImportNotify {
			server.WriteError(w, http.StatusBadRequest, `policy.mode is "auto", "notify" or empty (the workspace's setting)`, importsDocs)
			return
		}
		if d, err := time.ParseDuration(cmp.Or(policy.Wait, "0s")); err != nil || d < 0 {
			server.WriteError(w, http.StatusBadRequest, `policy.wait is a duration ("0s", "24h", "72h") or empty (the workspace's setting)`, importsDocs)
			return
		}
	}
	path, normal := util.NewTilePath(body.Path) // the one form every check and the import use
	if !normal {
		server.WriteError(w, http.StatusBadRequest, util.NewTilePathRefusal(body.Path))
		return
	}
	if !b.importsWired(w, true) || !b.mayImport(w, r, body.Owner) {
		return
	}
	sctx, ok := b.namedSignIn(w, r, strings.TrimSpace(body.SignIn), "") // (D296)
	if !ok {
		return
	}
	if !body.DryRun { // the draft is this request's from its start (gitauth Claim)
		release, ok := b.claimSignIn(w, r, strings.TrimSpace(body.SignIn))
		if !ok {
			return
		}
		defer release()
	}
	r = r.WithContext(sctx)
	// A path that was given is judged before anything is asked of the
	// repository; one that wasn't follows from what the repository is.
	var owner string
	var release func()
	check := func() bool {
		var ok bool
		owner, release, ok = b.checkTileAt(w, r, path, body.Owner)
		return ok
	}
	if path != "" {
		if !check() {
			return
		}
		defer release()
	}
	done, ok := b.dialFor(w, r) // counted and bounded, as every dial a person makes (dialgate.go)
	if !ok {
		return
	}
	defer done()
	ctx := r.Context()
	res, err := b.ImportSource.Resolve(ctx, body.Source, ref)
	if err != nil {
		sourceErr(w, err)
		return
	}
	src := res.Source // (where the repository is: a move followed, never recorded)
	if !resolvedAsShown(w, body.Source, res, body.Exact, "import it from Create a new tile, Import from git") || !commitAsLooked(w, body.Commit, res, "importing it") {
		return
	}
	if !b.signInFits(w, strings.TrimSpace(body.SignIn), src.URL) { // (D296)
		return
	}
	if f := body.Follow; f != nil && f.Kind != "" && f.Kind != src.Follow.Kind {
		importRefusal(w, http.StatusBadRequest, "ref", fmt.Sprintf("%s has no %s %q to follow: it is a %s there.", src.Spec,
			map[string]string{gitsrc.FollowBranch: "branch", gitsrc.FollowPin: "tag or commit", gitsrc.FollowTags: "version tags"}[f.Kind], f.Name,
			map[string]string{gitsrc.FollowBranch: "branch", gitsrc.FollowPin: "tag or a commit", gitsrc.FollowTags: "set of version tags"}[src.Follow.Kind]))
		return
	}
	if path == "" {
		path = b.suggestPath(src)
		if !check() {
			return
		}
		defer release()
	}
	p := auth.PrincipalOf(r)
	by := "owner"
	if p.UserID != "" {
		by = "user:" + p.UserID
	}
	if body.DryRun {
		b.importDryRun(w, r, path, src, policy, res.Version, by, res.MovedFrom)
		return
	}

	dst, tc, ok := b.makeTileAt(w, r, path)
	if !ok {
		return
	}
	defer dst.Close()
	defer tc.finish()
	stage := deployments.ImportStage(b.Reg.Root, path)
	// The stage is this call's fetch's until the tile stands: a refusal
	// removes it before what was set aside is put back (a removed tile's own
	// stage among it), and so does a panic on the way.
	settled := false
	dropStage := func() {
		if !settled {
			settled = true
			removeStage(stage.Dir)
		}
	}
	defer dropStage()
	refuse := func(status int, refusal, msg string, more map[string]any) {
		dropStage()
		out := map[string]any{"error": msg, "docs": importsDocs}
		if refusal != "" {
			out["refusal"] = refusal
		}
		for k, v := range more {
			out[k] = v
		}
		tc.undoInto(out) // the claim dropped, what was moved aside put back (tilenames.go)
		server.WriteJSON(w, status, out)
	}
	fetched, err := b.ImportSource.Fetch(ctx, stage, src, res.Version.Commit)
	if err != nil {
		status, refusal, msg := sourceRefusal(err)
		more := map[string]any{}
		for k, v := range reachMore(err) {
			more[k] = v
		}
		signInFields(more, err)
		refuse(status, refusal, msg, more)
		return
	}
	if fetched.Tag == "" {
		fetched.Tag = res.Version.Tag // a fetch names a pin's tag only: the version tag the follow found is the resolve's
	}
	found, err := b.readStage(ctx, stage)
	if err == nil {
		err = tc.wrote(nil) // the tests' late refusal
	}
	if err != nil {
		refuse(http.StatusBadGateway, "", err.Error(), nil)
		return
	}
	if refusal, msg := b.notATile(found, sourcePlace(src)); refusal != "" {
		refuse(map[bool]int{true: http.StatusConflict, false: http.StatusBadRequest}[refusal == "isolation"], refusal, msg, nil)
		return
	}
	// The owner entry is written before the record: a record belongs to the
	// tile whose owner it names (D119i), and reads as another tile's until
	// the owner store agrees. A refusal puts back what was there.
	was := ""
	if b.Users != nil {
		was = b.Users.Owner(path)
		if owner != "" && owner != was {
			if err := b.Users.SetOwner(path, owner); err != nil {
				refuse(http.StatusInternalServerError, "", "the new tile's owner couldn't be recorded: "+err.Error(), nil)
				return
			}
		}
	}
	unown := func() {
		if b.Users != nil && b.Users.Owner(path) != was {
			if err := b.Users.SetOwner(path, was); err != nil {
				slog.Error("a refused import's owner entry couldn't be put back", "tile", path, "err", err)
			}
		}
	}
	created, err := b.ImportPlane.CreateImport(ctx, deployments.NewImport{Tile: path, Source: src, Policy: policy, Fetched: fetched,
		Stage: stage, By: by, Via: p.Via})
	answered := false
	defer func() {
		if !answered && created != nil { // a panic before the tile started: as a refusal (tc.finish removes the rest)
			created.Undo()
			unown()
		}
	}()
	if err != nil {
		unown()
		answered = true
		var de *deployments.Error
		switch {
		case errors.As(err, &de) && de.Status == http.StatusBadRequest:
			refuse(de.Status, "not-a-tile", de.Msg, nil)
		case errors.As(err, &de):
			refuse(de.Status, map[bool]string{true: "isolation"}[de.Msg == deployments.ImportIsolationMsg], de.Msg, nil)
		default:
			refuse(http.StatusInternalServerError, "", err.Error(), nil)
		}
		return
	}
	// Refused before anything is provisioned or started: a use that names
	// nothing in this workspace is no warning (as POST /git/import has it).
	// The tile is registered by now, so its own scope's resources resolve.
	if c, ok := b.Reg.Component(path); !ok {
		created.Undo()
		unown()
		answered = true
		refuse(http.StatusInternalServerError, "", path+" didn't register as a tile", nil)
		return
	} else if missing := b.missingTargets(path, c.Manifest.Uses, nil); len(missing) > 0 {
		created.Undo()
		unown()
		answered = true
		refuse(http.StatusBadRequest, "uses", missingUsesMsg(missing), map[string]any{"missing": missing})
		return
	}

	b.forgetRemovedTile(path) // a removed tile's cron jobs, bus subscriptions, personal binds
	if b.OnStructureChange != nil {
		b.OnStructureChange()
	}
	b.Provision()
	out := map[string]any{"path": path, "import": created.Import, "pendingGrants": b.pendingOf(path),
		"notes": emptyIfNil(append(slices.Clone(fetched.Notes), found.notes...)), "checkpoint": created.Checkpoint, "deploy": created.Deploy}
	if owner != "" {
		out["owner"] = owner
	}
	// The tile stands from here: its stage is its own, its first deploy
	// runs, and nothing after this takes it back.
	settled, answered = true, true
	tc.answer(out) // what a removed tile left there, moved aside (tilenames.go)
	// the draft its runs used is the tile's now (D296)
	b.keepSignIn(r, strings.TrimSpace(body.SignIn), path)
	created.Start()
	if b.ImportChecker != nil {
		b.ImportChecker.Kick()
	}
	server.WriteJSON(w, http.StatusOK, out)
}

// pendingOf are the grants path's code asks for that nobody approved yet.
func (b *Broker) pendingOf(path string) []registryGrantLite {
	pending := []registryGrantLite{}
	for _, g := range b.Pending() {
		if hasPrefix(g.From, path) {
			pending = append(pending, registryGrantLite{From: g.From, Target: g.Target, Role: g.Role})
		}
	}
	return pending
}

// importDryRun answers what POST /imports would create at path, having made
// nothing: every refusal of the real one that can be known without making
// the tile — a directory or a name already there, a source that isn't a
// tile, a backend without isolation, uses that exist nowhere — and then the
// record it would write and the grants its code asks for. The version is
// fetched into a stage of its own, removed again.
func (b *Broker) importDryRun(w http.ResponseWriter, r *http.Request, path string, src gitsrc.Source, policy deployments.ImportPolicy, v gitsrc.Version, by, movedFrom string) {
	if _, err := os.Lstat(filepath.Join(b.Reg.Root, filepath.FromSlash(path))); err == nil {
		server.WriteError(w, http.StatusConflict, path+" already exists")
		return
	}
	if err := b.Reg.CheckNew(path); err != nil {
		b.nameClaimRefusal(w, auth.PrincipalOf(r), path, err)
		return
	}
	ctx := r.Context()
	stage, done := b.tempStage()
	defer done()
	fetched, err := b.ImportSource.Fetch(ctx, stage, src, v.Commit)
	if err != nil {
		sourceErr(w, err)
		return
	}
	if fetched.Tag == "" {
		fetched.Tag = v.Tag
	}
	found, err := b.readStage(ctx, stage)
	if err != nil {
		importRefusal(w, http.StatusBadGateway, "", err.Error())
		return
	}
	if refusal, msg := b.notATile(found, sourcePlace(src)); refusal != "" {
		importRefusal(w, map[bool]int{true: http.StatusConflict, false: http.StatusBadRequest}[refusal == "isolation"], refusal, msg)
		return
	}
	if missing := b.missingTargets(path, found.manifest.Uses, found.scope); len(missing) > 0 {
		out := map[string]any{"error": missingUsesMsg(missing), "refusal": "uses", "missing": missing, "docs": importsDocs}
		server.WriteJSON(w, http.StatusBadRequest, out)
		return
	}
	asks := []registryGrantLite{}
	for _, u := range found.manifest.Uses {
		asks = append(asks, registryGrantLite{From: path, Target: u.Target, Role: u.Role})
	}
	rec := deployments.ImportRecord{Source: src, Policy: policy,
		Current: deployments.ImportVersion{Version: fetched.Version, By: by}}
	out := map[string]any{"dryRun": true, "path": path, "import": rec, "pendingGrants": asks,
		"notes": emptyIfNil(append(slices.Clone(fetched.Notes), found.notes...))}
	if movedFrom != "" {
		out["movedFrom"] = movedFrom
	}
	server.WriteJSON(w, http.StatusOK, out)
}

// GET /imports[?tile=] — the imported tiles the caller may read, each with
// its record's import, what the update checker last saw, the policy in
// effect and what the caller may do: {defaults, items: [{tile, import,
// state, effective, next?, can: {check, update, settings}}]}. Someone who
// may read a tile and not write it gets its source and the version it runs,
// nothing of how its updates stand.
func (b *Broker) apiImportsList(w http.ResponseWriter, r *http.Request) {
	if sealedRefused(w, sealedNone(strings.Trim(r.URL.Query().Get("tile"), "/"), sealedNoImport)) {
		return
	}
	if !b.importsWired(w, false) {
		return
	}
	p := auth.PrincipalOf(r)
	var defaults any = builtinImportDefaults
	if b.ImportChecker != nil {
		defaults = b.ImportChecker.Defaults()
	}
	items := []map[string]any{}
	add := func(it deployments.ImportedTile) {
		// what the caller could do, as the deployments state answers its can:
		// a view-as session gets the viewed person's
		check, manage := b.ImportPlane.ImportCans(p, it.Tile)
		if !check {
			im := it.Import
			items = append(items, map[string]any{"tile": it.Tile, "import": map[string]any{"spec": im.Spec, "url": im.URL, "folder": im.Folder,
				"follow": im.Follow, "current": im.Current.Version}, "can": map[string]bool{"check": false, "update": false, "settings": false}})
			return
		}
		item := map[string]any{}
		if b.ImportChecker != nil {
			if held, _, ok := b.ImportChecker.Item(it.Tile); ok {
				if raw, err := json.Marshal(held); err == nil {
					_ = json.Unmarshal(raw, &item)
				}
			}
		}
		if item == nil {
			item = map[string]any{}
		}
		if _, ok := item["state"]; !ok {
			item["state"] = map[string]any{}
		}
		withNewerTags(item)
		if _, ok := item["effective"]; !ok {
			item["effective"] = map[string]string{"mode": cmp.Or(it.Import.Policy.Mode, builtinImportDefaults["mode"]),
				"wait": cmp.Or(it.Import.Policy.Wait, builtinImportDefaults["wait"]), "every": builtinImportDefaults["every"]}
		}
		item["tile"], item["import"] = it.Tile, it.Import
		item["can"] = map[string]bool{"check": check, "update": manage, "settings": manage}
		if wt := b.importWorkTree(r, it.Tile); wt != nil { // how its work tree stands to the import (imports_attach.go, D292)
			item["workTree"] = wt
		}
		if sg := b.importSignInOf(it.Tile, it.Import.URL, manage); sg != nil { // the sign-in its runs use (D296)
			item["signin"] = sg
		}
		items = append(items, item)
	}
	reads := func(tile string) bool {
		check, _ := b.ImportPlane.ImportCans(p, tile)
		return check || b.IsAdmin(p) || p.CanReadTile(tile)
	}
	if tile := strings.Trim(r.URL.Query().Get("tile"), "/"); tile != "" {
		it, ok := b.ImportPlane.ImportOf(tile)
		if !ok || !reads(tile) || b.importHidden(tile) || b.agentHides(p, tile) {
			importRefusal(w, http.StatusNotFound, "", tile+" isn't an imported tile")
			return
		}
		add(it)
	} else {
		for _, it := range b.ImportPlane.Imports() {
			if reads(it.Tile) && !b.importHidden(it.Tile) && !b.agentHides(p, it.Tile) {
				add(it)
			}
		}
	}
	server.WriteJSON(w, http.StatusOK, map[string]any{"defaults": defaults, "items": items})
}

// importHidden: tile is no row — it isn't a registered tile any more (its
// directory went; the record is a leftover), or it is a sealed path.
func (b *Broker) importHidden(tile string) bool {
	_, ok := b.Reg.Component(tile)
	return !ok || util.SealedPath(tile)
}

// ImportInfo answers /components' import entry for tile (the server's
// ImportSummaryPolicy): {spec, version, update?, held?}; nil for a tile
// that isn't imported.
func (b *Broker) importInfo(tile string) *server.ImportInfo {
	if b.ImportPlane == nil {
		return nil
	}
	brief, ok := b.ImportPlane.ImportSummary(tile)
	if !ok {
		return nil
	}
	out := &server.ImportInfo{Spec: brief.Spec, Version: brief.Version, Held: brief.Held}
	if b.ImportChecker != nil {
		_, out.Update, _ = b.ImportChecker.Item(tile)
	}
	return out
}

// ---- the code API on an imported tile whose work tree was never filled ----

// unfilledImport is where comp's files are read from when comp is an
// imported tile whose work tree was never filled: the materialized version
// its main runs, and the source for the reader's words. ok false for every
// other component. Only the tile itself: its directory holds nothing, so no
// directory inside it is a component.
func (b *Broker) unfilledImport(comp string) (root, spec string, ok bool, err error) {
	if b.ImportPlane == nil {
		return "", "", false, nil
	}
	root, spec, _, ok, err = b.ImportPlane.UnfilledRoot(comp)
	return root, spec, ok, err
}

// unfilledTile reports the source of tile when it is an imported tile whose
// work tree was never filled.
func (b *Broker) unfilledTile(tile string) (spec string, ok bool) {
	if b.ImportPlane == nil {
		return "", false
	}
	it, imported := b.ImportPlane.ImportOf(tile)
	if !imported || it.Import.Seeded != nil {
		return "", false
	}
	return it.Import.Spec, true
}

// importedNoEdit is the refusal of a write into an imported tile that has
// no files of its own.
func importedNoEdit(tile, spec string) string {
	return tile + " runs " + spec + " and has no files of its own to edit: create an editable deployment to change it here, or get your change into the repository."
}

// noFilesToCopy refuses a copy of an imported tile whose directory was never
// filled — a clone, a template's instantiation: there is nothing in the
// workspace to copy, and a tile like it is made by importing its source.
func noFilesToCopy(tile string) string {
	return tile + " is imported and has no files of its own to copy: import its source again at the new path instead"
}
