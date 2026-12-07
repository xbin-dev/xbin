package checkpoint

// import.go — the import feed (D288): a checkpoint recorded from a stage, a
// bare repository xbind owns that holds one fetched version of a git source
// (internal/gitsrc), where the work-tree feed (capture.go) reads a tile's
// directory. The checkpoint is the tree of the commit a stage ref names — the
// tile's folder at that version — and nothing of the tile's directory is
// read: an imported tile's is empty.
//
// Two confined runs around admission, as a capture's. Run 1 reads the stage
// read-only: the ref's commit, which must hold the tree the caller named and
// have no parent, and that tree's listing — through the stage's objects as an
// alternate, so nothing is copied before the tree is admitted. Admission is
// the capture's (admit.go, the same caps). Run 2 packs the objects the store
// lacks into a quarantine, moves them in (moveObjects), and writes the
// retention and view commits. The git view of an import checkpoint is the
// tree itself: a commit holds no ignored files.
//
// It doesn't touch the store's persistent index (that caches the work tree's
// stat data) and spends none of the tile's capture rate: xbind decides when
// an import is recorded, not a person's requests.
//
// What the checkpoint was recorded from — the source, the commit, the folder
// — is kept twice. Its retention commit carries them as trailers, which
// Checkpoint.Import reads back: the first version recorded with that tree.
// And each recorded version keeps the stage's commit itself (the carrier:
// the tree, the upstream commit's date and subject, the import's trailers)
// at refs/xbin/import/versions/<upstream commit>, so two versions with the
// same tree — a commit that changed another folder of the repository — are
// both known, and the chain of import commits can be built from them. GC
// drops a version's ref with its checkpoint (gc.go).

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// FeedImport names checkpoints recorded from an import's stage.
const FeedImport = "import"

// importVersions is the ref namespace of the versions an import recorded:
// each names the stage's commit for one upstream commit.
const importVersions = "refs/xbin/import/versions/"

// ImportVersionRef is the store ref that keeps the commit recorded for
// upstream commit (its full id): the carrier the stage held, whose tree is
// the checkpoint.
func ImportVersionRef(commit string) string { return importVersions + commit }

// MaxImportSubject bounds the subject kept with an import checkpoint, in bytes.
const MaxImportSubject = 200

// ImportFacts are what an import checkpoint was recorded from, and the
// version a deploy-log entry of how import installed (LogEntry.Ran). The
// deployments plane's journal keeps them as JSON.
type ImportFacts struct {
	Source    string    `json:"source"`             // the source's canonical spec, as people read it: github.com/acme/tiles/calendar
	Commit    string    `json:"commit"`             // the upstream commit, its full id
	Folder    string    `json:"folder,omitempty"`   // the tile's folder in the repository, slash-separated; "" is its root
	Tag       string    `json:"tag,omitempty"`      // the version tag that names the commit, when one does
	Subject   string    `json:"subject,omitempty"`  // the first line of the commit's message, at most MaxImportSubject bytes
	Committed time.Time `json:"committed,omitzero"` // the commit's own committer date, its author's word; zero when unknown
}

// Kept is f as a checkpoint and a deploy-log entry keep it: the subject's
// first line, bounded (subjectLine), the date to the second in UTC.
func (f ImportFacts) Kept() ImportFacts {
	f.Subject = subjectLine(f.Subject)
	f.Committed = f.Committed.UTC().Truncate(time.Second)
	return f
}

func (f *ImportFacts) clone() *ImportFacts {
	if f == nil {
		return nil
	}
	c := *f
	return &c
}

// importFormat continues knownFormat with an import checkpoint's trailers.
const importFormat = `%00%(trailers:key=Xbin-Import-Source,valueonly,separator=)%00%(trailers:key=Xbin-Import-Commit,valueonly,separator=)%00%(trailers:key=Xbin-Import-Folder,valueonly,separator=)%00%(trailers:key=Xbin-Import-Tag,valueonly,separator=)%00%(trailers:key=Xbin-Import-Subject,valueonly,separator=)%00%(trailers:key=Xbin-Import-Committed,valueonly,separator=)`

// importFields is how many fields importFormat prints.
const importFields = 6

// trailers writes f's trailers into a retention commit's message; nothing
// for a checkpoint of another feed.
func (f *ImportFacts) trailers(b *strings.Builder) {
	if f == nil {
		return
	}
	put := func(k, v string) {
		if v != "" {
			b.WriteString("Xbin-Import-" + k + ": " + v + "\n")
		}
	}
	put("Source", f.Source)
	put("Commit", f.Commit)
	put("Folder", f.Folder)
	put("Tag", f.Tag)
	put("Subject", f.Subject)
	if !f.Committed.IsZero() {
		put("Committed", f.Committed.UTC().Format(time.RFC3339))
	}
}

// parseImportFacts reads importFormat's fields; nil unless they name a
// source and a commit.
func parseImportFacts(f []string) *ImportFacts {
	if len(f) != importFields || f[0] == "" || !fullID(f[1]) {
		return nil
	}
	out := &ImportFacts{Source: f[0], Commit: f[1], Folder: f[2], Tag: f[3], Subject: f[4]}
	if t, err := time.Parse(time.RFC3339, f[5]); err == nil {
		out.Committed = t.UTC()
	}
	return out
}

// ImportRequest asks for a checkpoint of one version in a stage.
type ImportRequest struct {
	Tile string // the tile path: the store's key and the Xbin-Tile trailer
	// Stage is the stage's directory, absolute and under the workspace root:
	// a bare repository xbind owns. It is read, never written.
	Stage string
	Ref   string // the stage's ref whose commit holds the tree (gitsrc.RefNext)
	Tree  string // the tree that commit must hold, its full id: the checkpoint's
	ImportFacts
	By string // who acts: "xbind", or the person's ref; the Xbin-By trailer
	// Create lets the record create the tile's store: creating an import
	// does; nothing else may (ErrNoStore).
	Create bool
}

func (r *ImportRequest) check(root string) error {
	bad := func(what string) error { return fmt.Errorf("import checkpoint of %s: %s", r.Tile, what) }
	switch {
	case !cleanRel(r.Tile) || !singleLine(r.Tile):
		return fmt.Errorf("checkpoint: bad tile path %q", r.Tile)
	case r.By == "" || !singleLine(r.By):
		return bad(fmt.Sprintf("bad actor %q", r.By))
	case !fullID(r.Tree):
		return bad(fmt.Sprintf("%q is not a full tree id", r.Tree))
	case !refNameOK(r.Ref):
		return bad(fmt.Sprintf("%q is not a ref name", r.Ref))
	case !fullID(r.Commit):
		return bad(fmt.Sprintf("%q is not a full commit id", r.Commit))
	case r.Source == "" || len(r.Source) > 2048 || !trailerValueOK(r.Source):
		return bad("the source isn't a single line of at most 2048 bytes")
	case r.Folder != "" && (!cleanRel(r.Folder) || !trailerValueOK(r.Folder)):
		return bad(fmt.Sprintf("bad folder %q", r.Folder))
	case len(r.Tag) > 256 || !trailerValueOK(r.Tag):
		return bad(fmt.Sprintf("bad tag %q", r.Tag))
	}
	stage := filepath.Clean(r.Stage)
	if !filepath.IsAbs(r.Stage) || stage != r.Stage || !strings.HasPrefix(stage, filepath.Clean(root)+string(filepath.Separator)) {
		return bad("the stage must be a clean absolute path under the workspace root")
	}
	if fi, err := os.Lstat(stage); err != nil || !fi.IsDir() {
		return bad("the stage is not a directory")
	}
	r.ImportFacts = r.ImportFacts.Kept()
	return nil
}

// subjectLine is what is kept of a commit's subject: its first line,
// control characters dropped, at most MaxImportSubject bytes on a rune
// boundary. It is the repository's author's text: a trailer value, never
// more.
func subjectLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == utf8.RuneError {
			return -1
		}
		return r
	}, s)
	if len(s) > MaxImportSubject {
		s = s[:MaxImportSubject]
		for !utf8.ValidString(s) { // a rune torn by the cut
			s = s[:len(s)-1]
		}
	}
	return strings.TrimSpace(s)
}

// importScript is run 1. $G is the stage, read as a repository only to
// resolve its ref, with the hardened flags over its config; its objects are
// read through the alternates the run's environment names, so the tree is
// listed where it lies and nothing is copied before admission. A commit with
// a parent is refused: a carrier has none, and the store keeps the commit. A
// tree the store holds already was admitted when it was recorded.
const importScript = `S=$1 G=$2 Q=$3 R=$4 T=$5
g() { hg --git-dir="$S" "$@"; }
unlock "$S"
C=$(hg --git-dir="$G" rev-parse -q --verify "$R^{commit}") || exit 70
[ "$(g rev-parse -q --verify "$C^{tree}")" = "$T" ] || exit 71
if g cat-file commit "$C" | sed '/^$/q' | grep -q '^parent '; then exit 72; fi
g for-each-ref --format='` + knownFormat + `' refs/xbin/checkpoints/ >"$Q/known" || exit 73
if g show-ref -q --verify "refs/xbin/checkpoints/$T"; then echo "$C held"; exit 0; fi
g ls-tree -r -t -l -z "$T" >"$Q/listing" || exit 74
` + treesScript + `echo "$C new"
`

// importRecordScript is run 2. The objects of the carrier commit that the
// store alone lacks are packed into the quarantine — read from the stage,
// which is an alternate only inside that step — and moved in; the store is
// then asked, alone, for every object of the commit. A new tree gets its
// retention and view commits (the view is the tree itself); the version's
// ref is set in the same transaction.
const importRecordScript = `S=$1 G=$2 Q=$3 T=$4 C=$5 U=$6
g() { hg --git-dir="$S" "$@"; }
q() { ( GIT_OBJECT_DIRECTORY="$Q/objects" GIT_ALTERNATE_OBJECT_DIRECTORIES="$S/objects:$G/objects"; export GIT_OBJECT_DIRECTORY GIT_ALTERNATE_OBJECT_DIRECTORIES; g "$@" ); }
unlock "$S"
q rev-list --objects --no-object-names "$C" >"$Q/all" || exit 75
g cat-file --batch-check='%(objectname) %(objecttype)' <"$Q/all" >"$Q/have" || exit 75
sed -n 's/ missing$//p' <"$Q/have" >"$Q/need"
if [ -s "$Q/need" ]; then
	mkdir -p "$Q/objects/pack" || exit 76
	q pack-objects -q "$Q/objects/pack/pack" <"$Q/need" >/dev/null || exit 76
fi
` + moveObjects + `g rev-list --objects --no-object-names "$C" >/dev/null || exit 77
[ "$(g rev-parse -q --verify "$C^{tree}")" = "$T" ] || exit 77
: >"$Q/tx"
if ! g show-ref -q --verify "refs/xbin/checkpoints/$T"; then
	RC=$(g commit-tree -F "$Q/msg" "$T") || exit 82
	VC=$(g commit-tree -F "$Q/view.msg" "$T") || exit 82
	printf 'create refs/xbin/checkpoints/%s %s\nupdate refs/xbin/views/%s %s\n' "$T" "$RC" "$T" "$VC" >>"$Q/tx"
fi
printf 'update ` + importVersions + `%s %s\n' "$U" "$C" >>"$Q/tx"
g update-ref --stdin <"$Q/tx" || exit 83
echo ok
`

var importStages = map[int]string{
	70: "finding the fetched version in the stage",
	71: "the stage's commit doesn't hold the tree that was asked for",
	72: "the stage's commit has a parent, and an import's carrier commit has none",
	73: "listing checkpoints",
	74: "listing the tree",
	75: "finding the objects the store lacks",
	76: "packing the version's objects",
	77: "the store doesn't hold the whole version after the move",
	80: "moving objects into the store",
	81: "moving objects into the store",
	82: "writing the checkpoint commits",
	83: "writing the checkpoint refs",
}

// RecordImport records the tree of the commit req.Ref names in req.Stage as
// a checkpoint of req.Tile, feed import: the tile's store lock, then two
// confined runs around admission, within Caps.Time. It spends none of the
// tile's capture rate and leaves the store's persistent index alone. A
// refused tree (a *Refusal: the caps, tree hygiene, a submodule) leaves the
// store unchanged, and a refused first record leaves no store at all. A tree
// the store holds already is that checkpoint, whatever fed it (New false);
// the version's commit is kept either way (ImportVersionRef).
func (s *Store) RecordImport(ctx context.Context, req ImportRequest) (Result, error) {
	if err := req.check(s.Root); err != nil {
		return Result{}, err
	}
	if !req.Create && !s.Exists(req.Tile) { // nothing is read at all: checked again under the lock
		return Result{}, fmt.Errorf("%s: %w", req.Tile, ErrNoStore)
	}
	c := s.Caps
	if c.Time > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.Time)
		defer cancel()
	}
	release, err := s.acquire(ctx, req.Tile)
	if err != nil {
		return Result{}, err
	}
	defer release()

	dir := s.Dir(req.Tile)
	had := s.Exists(req.Tile)
	if !had && !req.Create {
		return Result{}, fmt.Errorf("%s: %w", req.Tile, ErrNoStore)
	}
	undo := func() {
		if !had {
			s.uncreate(dir)
		}
	}
	if !had {
		err = s.create(ctx, dir)
	} else {
		err = pin(dir)
	}
	if err != nil {
		undo()
		return Result{}, err
	}
	q, err := quarantine(dir)
	if err != nil {
		undo()
		return Result{}, err
	}
	defer os.RemoveAll(filepath.Join(dir, "quarantine"))
	res, err := s.recordImport(ctx, dir, q, req, c)
	if err != nil {
		undo()
		return Result{}, err
	}
	return res, nil
}

func (s *Store) recordImport(ctx context.Context, dir, q string, req ImportRequest, c Caps) (Result, error) {
	fail := func(err error) (Result, error) {
		return Result{}, fmt.Errorf("import checkpoint of %s: %w", req.Tile, stageError(err, importStages))
	}
	// The stage is xbind's own, under .xbin: named from the workspace root
	// all the same, and never followed through a link.
	stage := []sandbox.Bind{confine.ROIn(s.Root, req.Stage)}
	res, err := s.script(ctx, confine.Cmd{
		Root: s.storesDir(), Dir: dir, Binds: stage, // the tile's store, named from data/checkpoints (storesDir)
		Env: []string{"GIT_OBJECT_DIRECTORY=" + filepath.Join(q, "objects"),
			"GIT_ALTERNATE_OBJECT_DIRECTORIES=" + filepath.Join(dir, "objects") + string(os.PathListSeparator) + filepath.Join(req.Stage, "objects"),
			"GIT_NO_LAZY_FETCH=1"}, // a partial stage is never completed from here: every object of the tree is in it, or the run fails
	}, importScript, dir, req.Stage, q, req.Ref, req.Tree)
	if err != nil {
		return fail(err)
	}
	out := strings.Fields(string(res.Stdout))
	if len(out) != 2 || !fullID(out[0]) || (out[1] != "held" && out[1] != "new") {
		return fail(fmt.Errorf("the stage's reading printed %q", bytes.TrimSpace(res.Stdout)))
	}
	carrier, held := out[0], out[1] == "held"
	kb, err := readQuarantine(q, "known", 64<<20)
	if err != nil {
		return fail(err)
	}
	known := parseKnown(kb)
	m, ok := known[req.Tree]
	if held != ok {
		return fail(fmt.Errorf("%s is %s and the store's list disagrees", req.Tree, out[1]))
	}
	if !held {
		listing, err := readQuarantine(q, "listing", 256<<20)
		if err != nil {
			if errors.Is(err, errTooLarge) {
				return Result{}, &Refusal{Tile: req.Tile, Rule: RuleEntries, Detail: "the tree's listing is over 256 MiB", Hint: sizeHint}
			}
			return fail(err)
		}
		if links := (&pass{listing: listing}).gitlinks(); len(links) > 0 {
			return Result{}, &Refusal{Tile: req.Tile, Rule: RuleEmbedded, Detail: "git submodules, which an import doesn't bring",
				Paths: firstPaths(links), Hint: "the repository must hold those files itself"}
		}
		// The trees as their bytes are, before the listing is believed: a
		// tree git never writes lists one thing and checks out another
		// (admit_trees.go).
		trees, err := readQuarantine(q, "trees", 256<<20)
		if err != nil {
			if errors.Is(err, errTooLarge) {
				return Result{}, &Refusal{Tile: req.Tile, Rule: RuleEntries, Detail: "the tree's folders are over 256 MiB", Hint: sizeHint}
			}
			return fail(err)
		}
		if r := admitTrees(req.Tile, req.Tree, trees); r != nil {
			return Result{}, r
		}
		if _, r := admit(req.Tile, listing, c); r != nil {
			return Result{}, r
		}
		facts := req.ImportFacts
		m = meta{at: s.now().UTC().Truncate(time.Second), by: req.By, feed: FeedImport, imp: &facts}
		known[req.Tree] = m
		msg, viewMsg := commitMessages(req.Tile, req.Tree, shortID(req.Tree, known), m)
		if err := os.WriteFile(filepath.Join(q, "msg"), []byte(msg), 0o600); err != nil {
			return fail(err)
		}
		if err := os.WriteFile(filepath.Join(q, "view.msg"), []byte(viewMsg), 0o600); err != nil {
			return fail(err)
		}
	}
	date := "@" + strconv.FormatInt(s.now().Unix(), 10) + " +0000"
	if !held {
		date = "@" + strconv.FormatInt(m.at.Unix(), 10) + " +0000"
	}
	res, err = s.script(ctx, confine.Cmd{Root: s.storesDir(), Dir: dir, Binds: stage, Env: []string{ // the tile's store, named from data/checkpoints (storesDir)
		"GIT_AUTHOR_NAME=xbin", "GIT_AUTHOR_EMAIL=xbin@localhost", "GIT_AUTHOR_DATE=" + date,
		"GIT_COMMITTER_NAME=xbin", "GIT_COMMITTER_EMAIL=xbin@localhost", "GIT_COMMITTER_DATE=" + date,
		"GIT_NO_LAZY_FETCH=1",
	}}, importRecordScript, dir, req.Stage, q, req.Tree, carrier, req.Commit)
	if err != nil {
		return fail(err)
	}
	if strings.TrimSpace(string(res.Stdout)) != "ok" {
		return fail(fmt.Errorf("recording printed %q", bytes.TrimSpace(res.Stdout)))
	}
	s.remember(req.Tile, known)
	return Result{Checkpoint: m.checkpoint(req.Tree, known), New: !held}, nil
}

// Remove removes everything the store keeps for tile: its store, its view
// repository and its materialized trees, under the store lock, and the
// directories that held them once they are empty. It is the undo of a
// creation that made the store and was then refused (an import whose code
// can't be used): never for a tile a deployment record governs.
func (s *Store) Remove(ctx context.Context, tile string) error {
	if !cleanRel(tile) || !singleLine(tile) {
		return fmt.Errorf("checkpoint: bad tile path %q", tile)
	}
	release, err := s.acquire(ctx, tile)
	if err != nil {
		return err
	}
	defer release()
	trees := s.TreesDir(tile)
	var first error
	for _, d := range []string{s.Dir(tile), s.ViewDir(tile), s.viewTmp(tile), s.viewOld(tile), trees} {
		if err := os.RemoveAll(d); err != nil && first == nil {
			first = fmt.Errorf("removing the checkpoint store of %s: %w", tile, err)
		}
	}
	handedOut.Range(func(k, _ any) bool {
		if root := k.(string); filepath.Dir(root) == trees {
			handedOut.Delete(root)
		}
		return true
	})
	s.forget(tile)
	s.parent.Lock()
	_ = os.Remove(s.storesDir())       // only when empty
	_ = os.Remove(filepath.Dir(trees)) // .xbin/deploy, only when empty
	s.parent.Unlock()
	return first
}
