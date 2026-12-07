package broker

// imports_attach.go — the two things an imported tile's own files ask of the
// broker (D292; docs/imported-tiles.md "Changing an imported tile",
// docs/protocol/imports.md):
//
//	POST /imports/attach {tile, source, follow?, policy?, dryRun?, commit?, expect?, seq?}
//	    an existing tile starts following a repository, in place
//	GET  /imports' workTree
//	    how a tile's work tree stands to its import
//
// Attach is to a tile that exists what POST /imports is to a path: the
// source is resolved and one version of it fetched, read as an import's is
// (a tile at the folder, a backend only where tiles run isolated, uses that
// exist), and handed to the deployments plane, which deploys it to main and
// writes the record once, where the swap commits (deployments.AttachImport).
// A tile manager's act in their own session, judged before anything dials
// out; a dry run answers what main would run instead and whether that is
// what it runs now, having changed nothing a person sees.
//
// Both ask the plane through an interface of their own, so this file needs
// nothing of imports.go but what it exports to the package.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/util"
)

// ImportEditPlane is the deployments plane's side of changing an imported
// tile and of making an existing tile one (*deployments.Plane): what
// ImportHooks.ImportPlane also is, wherever the plane is wired.
type ImportEditPlane interface {
	MayAttachImport(pr auth.Principal, tile string) error
	AttachImport(ctx context.Context, pr auth.Principal, n deployments.ImportAttach) (*deployments.AttachAnswer, error)
	// WaitImport waits for a deploy the plane answered: ok when it put the
	// version on main.
	WaitImport(ctx context.Context, tile string, deploy int64) (ok bool, errText string, err error)
	// ImportWorkTree answers how tile's work tree stands to its import: from
	// the record alone, or (standing) computed now with confined git.
	ImportWorkTree(ctx context.Context, tile string, standing bool) (deployments.ImportWorkTree, bool)
}

func (b *Broker) importEditPlane() (ImportEditPlane, bool) {
	p, ok := b.ImportPlane.(ImportEditPlane)
	return p, ok
}

func (b *Broker) registerImportAttach(srv *server.Server) {
	srv.RegisterAPI("POST /imports/attach", b.apiImportsAttach)
}

// attachBody is POST /imports/attach's body.
type attachBody struct {
	Tile   string                    `json:"tile"`
	Source string                    `json:"source"`
	Follow *gitsrc.Follow            `json:"follow"`
	Policy *deployments.ImportPolicy `json:"policy"`
	DryRun bool                      `json:"dryRun"`
	// Commit is the commit the dry run answered, whole (its version.commit),
	// and Seq the seq it answered: the act installs that commit or nothing —
	// it is refused when the repository names another one by then, or the
	// record moved. Both are required on a protected primary. Expect, the
	// dry run's checkpoint id, is still compared when sent; being a short
	// id, it isn't what the review rests on.
	Commit string `json:"commit"`
	Expect string `json:"expect"`
	Seq    *int64 `json:"seq"`
	// Exact holds the look-up to the repository the source names (POST
	// /imports' exact): refused, 409 elsewhere, when it followed a move or a
	// page named another host — a line a person's agent wrote showed one.
	Exact bool `json:"exact"`
	// SignIn is a draft sign-in of the caller's: the look's and the act's
	// runs use it, and the act makes it the tile's (D296).
	SignIn string `json:"signin"`
}

// planeRefusal answers an error of the plane on an imports route: its
// sentence, its status, and its refusal word when it has one.
func planeRefusal(w http.ResponseWriter, err error) {
	var de *deployments.Error
	if !errors.As(err, &de) {
		importRefusal(w, http.StatusInternalServerError, "", err.Error())
		return
	}
	refusal := de.Refusal
	if refusal == "" && de.Msg == deployments.ImportIsolationMsg {
		refusal = "isolation"
	}
	importRefusal(w, de.Status, refusal, de.Msg)
}

// POST /imports/attach {tile, source, follow?, policy?, dryRun?, commit?,
// expect?, seq?} — make the tile at tile follow a repository, or a folder of one: its
// main runs that code from then on, and updates with it; its path, data,
// grants, deployments and files stay. Tile managers, in their own session.
//
// A dry run answers {dryRun, source, version, commit, checkpoint, same,
// changed?, impact, seq, note?, notes}: commit is the version's commit, whole
// — what the act sends back to install exactly what was shown; same says
// whether the version's files are
// exactly what main runs now (null when that can't be told: a tile without
// deployments), changed how many files differ. The act answers {deploy,
// item, notes}: the deploy that puts the version on main (0 when main ran
// that very checkpoint already), and the tile's GET /imports item once it
// follows — at once for a tile without a backend, null while a backend's
// deploy runs: follow it by its id (GET /deployments/log?tile=&id=&wait=).
// A deploy that doesn't go through leaves the tile as it was.
func (b *Broker) apiImportsAttach(w http.ResponseWriter, r *http.Request) {
	var body attachBody
	err := server.DecodeJSON(r, &body)
	tile := strings.Trim(strings.TrimSpace(body.Tile), "/")
	if err == nil && sealedRefused(w, sealedNone(tile, sealedNoImport)) {
		return
	}
	body.Source = strings.TrimSpace(body.Source)
	ref, ferr := followRef(body.Follow)
	policy, perr := attachPolicy(body.Policy)
	reviewed := strings.ToLower(strings.TrimSpace(body.Commit))
	switch {
	case err != nil || tile == "" || body.Source == "":
		server.WriteError(w, http.StatusBadRequest, "need {tile, source, follow?, policy?, dryRun?, commit?, expect?, seq?}: tile is the tile that follows, source a repository, or a folder in one", importsDocs)
		return
	case reviewed != "" && !fullCommitID(reviewed):
		server.WriteError(w, http.StatusBadRequest, "commit is the full commit id the dry run answered (its version.commit, 40 hex digits)", importsDocs)
		return
	case ferr != nil:
		server.WriteError(w, http.StatusBadRequest, ferr.Error(), importsDocs)
		return
	case perr != nil:
		server.WriteError(w, http.StatusBadRequest, perr.Error(), importsDocs)
		return
	}
	plane, ok := b.importEditPlane()
	if !b.importsWired(w, false) {
		return
	}
	if !ok {
		importRefusal(w, http.StatusNotImplemented, "", "following a repository isn't available on this xbind")
		return
	}
	p := auth.PrincipalOf(r)
	if p.ReadOnly() { // a view-as session or a preview: nothing dials out, nothing is made (D234)
		server.WriteError(w, http.StatusForbidden, "read-only: looking a repository up dials out, which a read-only session doesn't do", "/docs/auth.md")
		return
	}
	// Who asks, and whether this tile can follow a repository at all, before
	// xbind dials anywhere for them — and before it says whether it could:
	// a name that is no tile is a 404 on every xbind.
	if err := plane.MayAttachImport(p, tile); err != nil {
		planeRefusal(w, err)
		return
	}
	if !b.importsWired(w, true) {
		return
	}
	ctx, ok := b.namedSignIn(w, r, strings.TrimSpace(body.SignIn), "") // (D296)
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
	done, ok := b.dialFor(w, r) // counted and bounded, as every dial a person makes (dialgate.go)
	if !ok {
		return
	}
	defer done()
	res, err := b.ImportSource.Resolve(ctx, body.Source, ref)
	if err != nil {
		sourceErr(w, err)
		return
	}
	src := res.Source // (where the repository is: a move followed, never recorded)
	if !resolvedAsShown(w, body.Source, res, body.Exact, "follow it from the tile's Follow a git repository…, where you see where it comes from") {
		return
	}
	if !b.signInFits(w, strings.TrimSpace(body.SignIn), src.URL) { // (D296)
		return
	}
	if f := body.Follow; f != nil && f.Kind != "" && f.Kind != src.Follow.Kind {
		importRefusal(w, http.StatusBadRequest, "ref", fmt.Sprintf("%s has no %s %q to follow.", src.Spec,
			map[string]string{gitsrc.FollowBranch: "branch", gitsrc.FollowPin: "tag or commit", gitsrc.FollowTags: "version tags"}[f.Kind], f.Name))
		return
	}
	// The act installs the commit that was reviewed, or nothing: when the
	// repository names another one by now, it is looked at again. (The fetch
	// below then brings exactly that commit; a commit's id covers every byte
	// of its files, which a short checkpoint id doesn't.)
	if reviewed != "" && reviewed != res.Version.Commit {
		importRefusal(w, http.StatusConflict, "moved", fmt.Sprintf("%s names %s now, not %s, which you looked at: look at it again before %s follows it.",
			src.Spec, deployments.VersionName(res.Version), reviewed[:7], tile))
		return
	}
	// A dry run's version lands in a stage of its own, removed again; the
	// act's in the tile's, which stays when the tile follows and goes when it
	// doesn't (the plane's, for a deploy that fails later).
	stage := deployments.ImportStage(b.Reg.Root, tile)
	keep := false
	if body.DryRun {
		var done func()
		stage, done = b.tempStage()
		defer done()
	} else {
		defer func() {
			if _, follows := b.ImportPlane.ImportOf(tile); !keep && !follows {
				removeStage(stage.Dir)
			}
		}()
	}
	fetched, err := b.ImportSource.Fetch(ctx, stage, src, res.Version.Commit)
	if err != nil {
		sourceErr(w, err)
		return
	}
	fetched.Tag = cmp.Or(fetched.Tag, res.Version.Tag) // a version tag the import follows names it (the source says which)
	found, err := b.readStage(ctx, stage)
	if err != nil {
		importRefusal(w, http.StatusBadGateway, "", err.Error())
		return
	}
	if refusal, msg := b.notATile(found, sourcePlace(src)); refusal != "" {
		importRefusal(w, map[bool]int{true: http.StatusConflict, false: http.StatusBadRequest}[refusal == "isolation"], refusal, msg)
		return
	}
	if missing := b.missingTargets(tile, found.manifest.Uses, found.scope); len(missing) > 0 {
		lines := make([]string, len(missing))
		for i, t := range missing {
			lines[i] = tile + " can't follow it: it uses " + t + ", which doesn't exist in this workspace."
		}
		server.WriteJSON(w, http.StatusBadRequest, map[string]any{"error": strings.Join(lines, "\n"), "refusal": "uses", "missing": missing, "docs": importsDocs})
		return
	}
	notes := emptyIfNil(append(slices.Clone(fetched.Notes), found.notes...))
	ans, err := plane.AttachImport(ctx, p, deployments.ImportAttach{Tile: tile, Source: src, Policy: policy, Fetched: fetched, Stage: stage,
		Declares: &found.manifest, Commit: reviewed, Expect: strings.TrimSpace(body.Expect), Seq: body.Seq, DryRun: body.DryRun})
	if err != nil {
		planeRefusal(w, err)
		return
	}
	if pv := ans.Preview; pv != nil {
		out := map[string]any{"dryRun": true, "source": src, "version": fetched.Version, "commit": fetched.Commit, "checkpoint": pv.Checkpoint,
			"same": pv.Same, "impact": pv.Impact, "seq": pv.Seq, "notes": notes}
		if res.MovedFrom != "" { // what was typed redirects: source is where it is
			out["movedFrom"] = res.MovedFrom
		}
		if pv.Changed != nil {
			out["changed"] = *pv.Changed
		}
		if pv.Note != "" {
			out["note"] = pv.Note
		}
		server.WriteJSON(w, http.StatusOK, out)
		return
	}
	keep = true // the plane's from here: it removes the stage if the deploy fails
	// the draft its runs used is the tile's now (D296); while a backend's
	// deploy hasn't committed the import, the tile has none on record, and
	// the store must not take it for a deleted tile's (ImportAttaching)
	if !ans.Imported && strings.TrimSpace(body.SignIn) != "" {
		b.importAttaching.Store(tile, true)
	}
	b.keepSignIn(r, strings.TrimSpace(body.SignIn), tile)
	// The tile's files stay, and its manager links them to the repository's
	// history from the tile's terminal next: that needs a repository there.
	// Every tile is one from xbind's start or its making on (EnsureComponentRepos);
	// a folder put there by hand since isn't yet.
	if c, ok := b.Reg.Component(tile); ok && !c.Sealed {
		if err := gitInitComponent(b.Reg.Root, c.Dir); err != nil {
			slog.Debug("git init component", "path", c.Path, "err", err)
		}
	}
	out := map[string]any{"deploy": ans.Deploy, "item": nil, "notes": notes}
	if ans.Imported {
		out["item"] = b.importItemOf(r, tile)
		b.kickImports()
	} else {
		// A backend's deploy runs on: the update checker hears of the import
		// when its swap commits.
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
			defer cancel()
			defer b.importAttaching.Delete(tile)
			if ok, _, _ := plane.WaitImport(ctx, tile, ans.Deploy); ok {
				b.kickImports()
			} else if _, follows := b.ImportPlane.ImportOf(tile); !follows && b.ImportSignIns != nil && body.SignIn != "" {
				b.ImportSignIns.TileGone(tile, "the tile didn't start following its repository") // what the act gave it goes with it
			}
		}()
	}
	server.WriteJSON(w, http.StatusOK, out)
}

func (b *Broker) kickImports() {
	if b.ImportChecker != nil {
		b.ImportChecker.Kick()
	}
}

// fullCommitID: 40 lower-case hex digits.
func fullCommitID(s string) bool {
	return len(s) == 40 && strings.Trim(s, "0123456789abcdef") == ""
}

// attachPolicy checks a requested update policy as POST /imports does.
func attachPolicy(p *deployments.ImportPolicy) (deployments.ImportPolicy, error) {
	if p == nil {
		return deployments.ImportPolicy{}, nil
	}
	if m := p.Mode; m != "" && m != deployments.ImportAuto && m != deployments.ImportNotify {
		return *p, errors.New(`policy.mode is "auto", "notify" or empty (the workspace's setting)`)
	}
	if d, err := time.ParseDuration(cmp.Or(p.Wait, "0s")); err != nil || d < 0 {
		return *p, errors.New(`policy.wait is a duration ("0s", "24h", "72h") or empty (the workspace's setting)`)
	}
	return *p, nil
}

// memResponse keeps a handler's answer in memory.
type memResponse struct {
	header http.Header
	status int
	body   []byte
}

func (m *memResponse) Header() http.Header { return m.header }
func (m *memResponse) WriteHeader(s int)   { m.status = s }
func (m *memResponse) Write(p []byte) (int, error) {
	m.body = append(m.body, p...)
	return len(p), nil
}

// importItemOf is tile's item of GET /imports as r's caller reads it: the
// listing's own answer for that one tile, so the two never differ. nil when
// the listing has none for them.
func (b *Broker) importItemOf(r *http.Request, tile string) any {
	q := r.Clone(r.Context())
	q.Method, q.Body = http.MethodGet, http.NoBody
	q.URL = &url.URL{Path: "/api/xbin/imports", RawQuery: url.Values{"tile": {tile}}.Encode()}
	m := &memResponse{header: http.Header{}, status: http.StatusOK}
	b.apiImportsList(m, q)
	var out struct {
		Items []json.RawMessage `json:"items"`
	}
	if m.status != http.StatusOK || json.Unmarshal(m.body, &out) != nil || len(out.Items) != 1 {
		return nil
	}
	return out.Items[0]
}

// importWorkTree is an item's workTree of GET /imports: how the tile's work
// tree stands to its import, for a caller who may write the tile. Asked for
// one tile (?tile=) it is computed now, with confined git in the tile's
// repository; in the listing of every import it is the record's word alone
// (seeded, adopted), which reads nothing. nil when there is nothing to say.
func (b *Broker) importWorkTree(r *http.Request, tile string) any {
	plane, ok := b.importEditPlane()
	if !ok {
		return nil
	}
	one := strings.Trim(r.URL.Query().Get("tile"), "/") == tile && !util.SealedPath(tile)
	wt, ok := plane.ImportWorkTree(r.Context(), tile, one)
	if !ok {
		return nil
	}
	return wt
}
