package deployments

// import_attach.go — an existing tile starts following a repository (D292):
// "Follow a git repository" on a tile that was made here. The tile keeps its
// path, data, secrets, grants, bindings, deployments and files; its main
// runs the repository's version from then on, under the lock of an imported
// tile (authz_import.go), and its directory stays the person's own — the
// record says it holds files (`seeded` with no commit: adopted), so an
// editable deployment needs no filling.
//
// A tile manager's act in their own session, reviewed as a deploy onto a
// protected primary is: a dry run says what main will run instead and
// whether the repository's version is identical to what it runs now; the act
// may name what was reviewed (commit, seq), and on a protected primary must.
//
// The act is all or nothing. The version's checkpoint is deployed to main
// through the usual build, health check and swap (how import), and the
// record changes once, where the swap commits: main's pointer, live reload
// leaving main when it followed it, and the `import` field, together. Until
// then the record is untouched — a tile without one still has none — so a
// build that doesn't go through, a refusal at the swap, or xbind stopping in
// between leaves the tile running what it ran, as it ran it. That is unlike
// every other move off the work tree, whose pointer is written at the
// request (07-runtime §8.2): here saves are held off for the deploy's
// duration by the same mark those moves set (pausing), released with the
// attempt, and a deploy that failed catches the work tree up.
//
// What the failed act made is taken back: the stage, and for a tile that had
// no record the checkpoint store it created.

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/checkpoint"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/util"
)

// ImportAttach asks that tile follow a repository.
type ImportAttach struct {
	Tile    string
	Source  gitsrc.Source  // the source, made exact
	Policy  ImportPolicy   // the tile's own update policy; empty fields take the workspace's
	Fetched gitsrc.Fetched // the version to run, fetched into Stage
	Stage   gitsrc.Stage
	// Declares is what the fetched folder's xbin.json declares, as the caller
	// read it from the stage: the plane reads the checkpoint itself wherever
	// one exists, and needs this only for the dry run of a tile without
	// deployments, which records nothing to read.
	Declares *registry.Manifest
	// Commit is the commit a dry run answered, whole, and Seq the record's
	// seq it answered: the act is refused when the fetched version is another
	// commit or the record moved since (409). On a protected primary both are
	// required (400): the commit's id is what binds the act to what was
	// reviewed. Expect, the checkpoint the dry run answered (c:…), is compared
	// too when sent; a short id, it binds nothing by itself.
	Commit string
	Expect string
	Seq    *int64
	DryRun bool
}

// AttachAnswer is AttachImport's: Preview for a dry run, else Deploy.
type AttachAnswer struct {
	Preview *AttachPreview
	// Deploy is the deploy that puts the version on main; 0 when main
	// already ran that very checkpoint, pinned, and only the record moved.
	// Imported says the tile follows the repository now: at once for a tile
	// without a backend, when the deploy's swap commits for one with.
	Deploy   int64
	Imported bool
}

// AttachPreview is what a dry run of an attach answers.
type AttachPreview struct {
	// Checkpoint is the version's checkpoint: recorded, so a diff against
	// what main runs can be asked, except for a tile without deployments,
	// where it is only named.
	Checkpoint string `json:"checkpoint"`
	// Same: the version's files are exactly what main runs now. nil when
	// that can't be told: a tile without deployments has no checkpoint of
	// what it runs, and a dry run makes none (D119c).
	Same *bool `json:"same"`
	// Changed counts the files that differ, when Same is false and the diff
	// could be measured.
	Changed *int   `json:"changed,omitempty"`
	Impact  Impact `json:"impact"`
	Seq     int64  `json:"seq"` // the record's seq this was judged at: the act's seq
	Note    string `json:"note,omitempty"`
}

// noCompareNote is the dry run's word where Same is nil.
const noCompareNote = "xbind can't tell whether the repository's version is identical to what main runs before the tile's first checkpoint. Pause live reload first to compare, or follow it as it is."

// attaches is the attach of each tile that had no record when it was asked
// for. While its deploy runs (live) the checkpoint it deploys is the one a
// tile without a record may have materialized (Plane.Materialize). Its
// attempt stays here once it ended, until the tile's next attach: a tile
// without a record has no deploy log to read it from, and whoever asked
// still follows the deploy by its id to learn how it ended (findAttempt).
type attaches struct {
	mu sync.Mutex
	m  map[string]*attachOf
}

type attachOf struct {
	a    *attempt
	live bool
}

func (x *attaches) start(tile string, a *attempt) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.m == nil {
		x.m = map[string]*attachOf{}
	}
	x.m[tile] = &attachOf{a: a, live: true}
}

func (x *attaches) end(tile string, a *attempt) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if at := x.m[tile]; at != nil && at.a == a {
		at.live = false
	}
}

func (x *attaches) is(tile, tree string) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	at := x.m[tile]
	return at != nil && at.live && tree != "" && at.a.Tree == tree
}

// attempt is tile's attach attempt id, in flight or ended; nil for any other.
func (x *attaches) attempt(tile string, id int64) *attempt {
	x.mu.Lock()
	defer x.mu.Unlock()
	if at := x.m[tile]; at != nil && at.a.ID == id {
		return at.a
	}
	return nil
}

// AttachDeploy reports whether id is the deploy of tile's attach, asked for
// while tile had no record: the one deploy such a tile's log route answers
// for (Entry finds it), running or ended.
func (p *Plane) AttachDeploy(tile string, id int64) bool {
	return p.attaching.attempt(tile, id) != nil
}

// MayAttachImport judges pr making tile follow a repository, before
// anything dials out: a tile manager in their own session, on a tile that
// isn't imported yet, whose primary is main, and that could have the
// editable deployment an imported tile is changed through. nil when pr may;
// the errors are *Error. Who asks is judged before whether the tile is
// there: someone who couldn't manage a tile at that path is told so, and
// nothing of whether one exists (D293).
func (p *Plane) MayAttachImport(pr auth.Principal, tile string) error {
	if tile == "" {
		return &Error{Status: http.StatusNotFound, Msg: "no such tile: " + tile}
	}
	_, exists := p.component(tile)
	if !exists {
		// judged as a tile without deployments is: the authority alone
		if e := p.authority(pr, acts[OpImportAttach], Subject{Tile: tile, Deployment: util.MainDeployment}); e != nil {
			return e
		}
		return &Error{Status: http.StatusNotFound, Msg: "no such tile: " + tile}
	}
	if _, err := p.Authorize(pr, OpImportAttach, p.subjectOf(tile, util.MainDeployment)); err != nil {
		return err
	}
	return p.attachable(tile, p.current(tile))
}

// attachable refuses the tiles that can't follow a repository, whoever asks:
// one whose primary isn't main (an import's primary is), and one that must
// keep a single deployment — workspace chrome, a holder of an xbin grant, a
// name with '+' — since an imported tile is changed through an editable
// deployment, which such a tile can't have.
func (p *Plane) attachable(tile string, rec *Record) error {
	policy := func(msg string) error { return &Error{Status: http.StatusConflict, Kind: KindPolicy, Msg: msg} }
	switch why := p.singleDeployment(tile); {
	case rec != nil && rec.Primary != util.MainDeployment:
		return policy(fmt.Sprintf("%s's primary is %s, and an imported tile's primary is main: make main the primary first", tile, rec.Primary))
	case why != "":
		return policy(fmt.Sprintf("%s can't follow a git repository: %s, so it can't have the editable deployment an imported tile is changed through", tile, why))
	case strings.Contains(tile, "+"):
		return policy(tile + " can't follow a git repository: its name holds '+', so it can't have the editable deployment an imported tile is changed through")
	}
	return nil
}

// AttachImport makes tile follow n.Source, running n.Fetched on main (the
// file's header says how); a dry run changes nothing a person sees and
// answers the preview. The errors are *Error: 403 for anyone but a tile
// manager in their own session; 409 with refusal imported for a tile that
// already follows a repository; 409 for a tile that can't (attachable), a
// version that can't run here, a record that moved since the dry run, a
// full queue, and while tile deployments are switched off; 400 for code that
// isn't a tile, and on a protected primary for an act that doesn't name what
// was reviewed (the dry run's commit, and its seq).
func (p *Plane) AttachImport(ctx context.Context, pr auth.Principal, n ImportAttach) (*AttachAnswer, error) {
	tile, main := n.Tile, util.MainDeployment
	if p.idx == nil {
		return nil, &Error{Status: http.StatusInternalServerError, Msg: "deployments: the plane isn't booted"}
	}
	if err := p.MayAttachImport(pr, tile); err != nil {
		return nil, err
	}
	if err := stageErr(tile, n.Stage); err != nil {
		return nil, err
	}
	g, err := p.Authorize(pr, OpImportAttach, p.subjectOf(tile, main))
	if err != nil {
		return nil, err
	}
	o, err := p.begin(g, n.DryRun)
	if err != nil {
		return nil, err
	}
	defer o.done()
	if err := o.checkSeq(n.Seq); err != nil {
		return nil, err
	}
	if err := p.Recheck(g, subjectFrom(tile, main, o.rec)); err != nil { // the record as the lock found it
		return nil, err
	}
	if err := p.attachable(tile, o.rec); err != nil {
		return nil, err
	}
	d := o.rec.Deployments[main]
	tree := n.Fetched.Tree
	prefix, err := parseExpect(n.Expect)
	switch {
	case err != nil:
		return nil, err
	case !fullTreeID(tree) || !fullTreeID(n.Fetched.Commit):
		return nil, badRequest(fmt.Sprintf("%s: the fetched version names no full commit and tree (%q, %q)", tile, n.Fetched.Commit, tree))
	case !n.DryRun && o.rec.ProtectedPrimary && (n.Commit == "" || n.Seq == nil):
		return nil, badRequest("the primary of " + tile + " is protected: name the commit you reviewed (send commit and seq)")
	case n.Commit != "" && n.Commit != n.Fetched.Commit:
		return nil, &Error{Status: http.StatusConflict, Kind: KindState, Msg: fmt.Sprintf("the version changed since you reviewed %s (now %s)", shortCommit(n.Commit), shortCommit(n.Fetched.Commit))}
	case prefix != "" && !strings.HasPrefix(tree, prefix):
		return nil, expectMismatch(n.Expect, shortTree(tree))
	}
	im := &ImportRecord{Source: n.Source, Policy: n.Policy, Current: p.versionOf(n.Fetched, o.by),
		Seeded: &ImportSeeding{At: p.stamp(), By: o.by}} // the tile's own files, adopted
	if err := im.checkImport(); err != nil {
		return nil, badRequest(err.Error())
	}
	if n.DryRun {
		return p.attachPreview(ctx, o, n, d)
	}
	if p.full(tile, main) {
		return nil, queueFull(main)
	}

	hadStore := p.store().Exists(tile)
	undo := func() { p.attachUndo(tile, hadStore) }
	if _, err := p.recordVersion(ctx, tile, n.Source, n.Fetched, n.Stage, o.by, true); err != nil {
		undo()
		return nil, opError(tile, err)
	}
	pc, err := p.attachCode(tile, n.Source, tree)
	if err != nil {
		undo()
		return nil, err
	}
	swap := &importSwap{spec: im.Spec, version: im.Current.Version, by: o.by, attach: im, was: d.Checkpoint}

	if d.Checkpoint != nil && *d.Checkpoint == tree && d.State != "failed" && p.tail(tile, main) == nil && !p.down(o.c, main) {
		// main runs this very checkpoint already, pinned: nothing is built or
		// restarted and the record alone moves — by a deploy all the same,
		// whose log entry names the version as every install's does
		// (InstallImport's own such path, D289): the first version a tile
		// followed is one it ran, and a later roll back may name it.
		a := o.newAttempt(checkpoint.HowImport, main, tree)
		a.Feed, a.imp, a.Ran, a.same = checkpoint.FeedImport, swap, ranOf(n.Source, n.Fetched), true
		if err := p.accept(ctx, tile, o.rec, a); err != nil {
			undo()
			return nil, opError(tile, err)
		}
		rec, err := p.commit(o, n.Seq, func(r *Record) error {
			r.NextDeploy = max(r.NextDeploy, a.ID+1)
			return swap.apply(p, r)
		})
		if err != nil {
			p.discard(a) // nothing moved: as an operation that didn't commit
			undo()
			return nil, opError(tile, err)
		}
		p.q.mu.Lock()
		a.Swapped, a.Phase = true, "swap"
		if t := p.q.tiles[tile]; t != nil {
			if werr := p.writeJournalLocked(tile, t); werr != nil {
				warn("journaling a swap", tile, werr)
			}
		}
		p.q.mu.Unlock()
		p.publishRecord(tile, rec, o.by, []string{"import"})
		p.primaryCodeMoved() // the registry composes an imported tile from here on
		p.syncView(ctx, tile, rec)
		p.PublishImport(tile, ImportOpImported, map[string]any{"by": o.by, "deploy": a.ID, "version": rec.Import.Current.Version})
		p.finish(a, resultOK, nil)
		return &AttachAnswer{Imported: true, Deploy: a.ID}, nil
	}

	a := o.newAttempt(checkpoint.HowImport, main, tree)
	a.Feed, a.imp, a.Ran = checkpoint.FeedImport, swap, ranOf(n.Source, n.Fetched)
	follows := d.Checkpoint == nil
	if follows {
		// What main runs is the work tree: its capture is what the deploy log
		// names as the code before, and says whether anything changes for the
		// people looking at it. One that can't be taken stops nothing.
		if res, err := p.capture(ctx, o, false); err == nil {
			a.Previous, a.same = res.Hash, res.Hash == tree
		} else {
			warn("follow a repository: the work tree's capture for the deploy log", tile, err)
		}
	}
	p.prep.put(tile, preparation{tree: tree, pc: pc})
	// a failed attempt is taken back before its end is told (finish): whoever
	// sees it failed and attaches again never meets this one's undo, which
	// would take that one's checkpoint store, stage or preparation
	a.beforeEnd = func(result string) {
		if result != resultOK {
			undo()
		}
	}
	if err := p.accept(ctx, tile, o.rec, a); err != nil {
		undo()
		return nil, opError(tile, err)
	}
	var release func()
	if follows {
		release = p.pausing.on(tile) // saves drive nothing until the swap commits, or the deploy fails
	}
	if o.state == RecordNone {
		p.attaching.start(tile, a)
	}
	finished := func() bool {
		p.attaching.end(tile, a)
		p.q.mu.Lock()
		ok := a.Result == resultOK
		p.q.mu.Unlock()
		if release != nil {
			release()
		}
		if !ok { // taken back already (beforeEnd)
			if follows {
				p.catchUp(o, main) // the saves held off meanwhile reach main
			}
			return false
		}
		if rec, _ := p.record(tile); rec != nil && rec.Import != nil {
			p.PublishImport(tile, ImportOpImported, map[string]any{"by": o.by, "deploy": a.ID, "version": rec.Import.Current.Version})
		}
		return true
	}
	// The runner deploys whenever a backend is involved, the tile's own or
	// the version's: a build that fails must fail before anything moved.
	if o.c.HasBackend() || (&registry.Component{Manifest: pc.Manifest}).HasBackend() {
		p.enqueue(a)
		go func() {
			<-a.done
			finished()
		}()
		return &AttachAnswer{Deploy: a.ID}, nil
	}
	p.q.mu.Lock()
	a.Result, a.Phase = resultRunning, "swap"
	p.q.mu.Unlock()
	if err := p.commitSwap(a); err != nil {
		p.finish(a, resultFailed, err)
		finished()
		return nil, opError(tile, err)
	}
	p.finish(a, resultOK, nil)
	if !a.identical() && a.Previous != a.Tree {
		p.publishReload(tile, main)
	}
	return &AttachAnswer{Deploy: a.ID, Imported: finished()}, nil
}

func shortCommit(c string) string {
	if len(c) > 7 {
		return c[:7]
	}
	return c
}

// attachCode reads the version's checkpoint and judges it as an import is
// judged: it must be a tile, and one this host can pin.
func (p *Plane) attachCode(tile string, src gitsrc.Source, tree string) (*registry.PinnedCode, error) {
	pc, err := p.readCode(tile, tree)
	if err != nil {
		return nil, opError(tile, err)
	}
	if why := notATile(pc, p.treeHas(tile, tree, "xbin.json")); why != "" {
		return nil, badRequest(src.Spec + " " + why)
	}
	if (&registry.Component{Manifest: pc.Manifest}).HasBackend() && !p.isIsolated() {
		return nil, &Error{Status: http.StatusConflict, Kind: KindPolicy, Msg: ImportIsolationMsg}
	}
	return pc, nil
}

// attachPreview is the dry run. A tile with deployments gets the version's
// checkpoint recorded (kept a day when nothing deploys it, as any version
// fetched for a diff) and compared with what main runs: its pinned
// checkpoint, or a capture of the work tree it follows. A tile without a
// record gets neither — a dry run never opts a tile in (D119c).
func (p *Plane) attachPreview(ctx context.Context, o *op, n ImportAttach, d *DeploymentRecord) (*AttachAnswer, error) {
	tile, main, tree := n.Tile, util.MainDeployment, n.Fetched.Tree
	if o.state == RecordNone {
		im := Impact{Data: "none", PausesLiveReload: true, Affects: "everyone", Stops: []string{}, Reloads: []string{main},
			Code: &CodeImpact{Deployment: main, From: "work-tree", To: shortTree(tree)}}
		if n.Declares != nil {
			im.Partition = p.partitionWord(o, *n.Declares)
		}
		if n.Declares != nil && (&registry.Component{Manifest: *n.Declares}).HasBackend() && !p.isIsolated() {
			return nil, &Error{Status: http.StatusConflict, Kind: KindPolicy, Msg: ImportIsolationMsg}
		}
		return &AttachAnswer{Preview: &AttachPreview{Checkpoint: shortTree(tree), Impact: im, Note: noCompareNote}}, nil
	}
	res, err := p.recordVersion(ctx, tile, n.Source, n.Fetched, n.Stage, o.by, false)
	if err != nil {
		return nil, opError(tile, err)
	}
	if _, err := p.attachCode(tile, n.Source, tree); err != nil {
		return nil, err
	}
	from, fromName := "", "work-tree"
	if d.Checkpoint != nil {
		from, fromName = *d.Checkpoint, p.shortOf(ctx, tile, *d.Checkpoint)
	} else {
		now, err := p.capture(ctx, o, true)
		if err != nil {
			return nil, opError(tile, err)
		}
		from = now.Hash
	}
	same := from == tree
	code := &CodeImpact{Deployment: main, From: fromName, To: res.ID}
	im := Impact{Data: "none", PausesLiveReload: d.Checkpoint == nil, Affects: affects(o.rec, main), Stops: []string{}, Reloads: []string{}, Code: code}
	out := &AttachPreview{Checkpoint: res.ID, Same: &same, Impact: im, Seq: o.rec.Seq}
	if !same {
		if d.Checkpoint == nil {
			code.WorkTreeAt = p.stamp()
		}
		p.measure(ctx, o.c, code, o.by, from, tree)
		if code.Files > 0 {
			out.Changed = &code.Files
		}
		out.Impact.Reloads, out.Impact.Partition = []string{main}, p.partitionPreflight(o, main, tree)
	}
	return &AttachAnswer{Preview: out}, nil
}

// partitionWord is partitionPreflight's warning for code that isn't a
// checkpoint yet: m is what it declares.
func (p *Plane) partitionWord(o *op, m registry.Manifest) string {
	q, verr := registry.ValidatePartition(m)
	_, runs, req := o.c.PartitionState()
	switch {
	case verr != nil:
		return fmt.Sprintf("%s will pause: the repository's version asks for an invalid partition mode (%v)", o.tile, verr)
	case registry.SpecOf(q) == runs:
		return ""
	case req != nil && req.Declined && registry.SpecOf(req.Spec) == registry.SpecOf(q):
		return fmt.Sprintf("the repository's version asks for partition mode %s, which a manager of %s declined: it keeps running %s", registry.SpecOf(q), o.tile, runs)
	case p.PartitionHolds != nil && !p.PartitionHolds(o.tile):
		return fmt.Sprintf("the repository's version asks for partition mode %s (%s runs %s); it holds no data, so the mode follows at once", registry.SpecOf(q), o.tile, runs)
	}
	return fmt.Sprintf("%s will pause for a partition-mode decision: the repository's version asks for %s, it runs %s and holds data — a tile manager must switch (%s) or keep the current mode",
		o.tile, registry.SpecOf(q), runs, registry.SwitchDeleting(runs, registry.SpecOf(q)))
}

// attachUndo takes back what an attach that didn't go through made: the
// stage its version was fetched into, and — for a tile that still has no
// record — what the plane holds for it in memory and the checkpoint store
// the attach created. A tile that follows a repository after all (another
// attach landed) keeps everything.
func (p *Plane) attachUndo(tile string, hadStore bool) {
	rec, held := p.record(tile)
	if rec != nil && rec.Import != nil {
		return
	}
	p.dropImportStage(tile)
	if rec != nil || held != nil {
		return
	}
	p.prep.drop(tile)
	p.forget(tile)
	if rm, ok := p.store().(storeRemover); ok && !hadStore {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if err := rm.RemoveStore(ctx, tile); err != nil {
			warn("removing the checkpoint store a refused attach made", tile, err)
		}
	}
	_ = os.Remove(filepath.Join(p.Root, ".xbin")) // only when empty: never in a workspace that ran
}
