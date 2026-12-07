package checkpoint

// importchain.go — the import commits (D292): an import's versions as git
// history a person can merge.
//
// Each version an import records keeps the stage's carrier commit (import.go:
// the folder's tree, the upstream commit's date and subject, the import's
// trailers, no parent). The chain is those commits in the order main ran
// them: the first version's import commit is its carrier itself, and every
// later one is its carrier with one line more — `parent <the import commit
// of the version main ran before>` — and not a byte else, so the same
// versions installed in the same order make the same commit ids in any store.
// refs/xbin/import/main names the import commit of the version main runs;
// the chain behind it is reachable from that one ref, which GC keeps (it
// deletes only what it lists: gc.go).
//
// The head moves in one place, ImportHead, which the plane calls whenever
// the version main runs may have moved (a swap, a creation, a boot's first
// refresh of the view). It converges: asked for the version the head already
// names, it changes nothing; for a version the chain already holds behind
// the head — main was rolled back to it — the head moves back to that
// commit, and the next version's parent is that one; for any other version
// a commit is made on top of the head. An import that existed before this
// file gets its chain from its first call: the carrier of the version main
// runs, parentless.
//
// The view repository serves the head as refs/heads/import/main (remote.go),
// and a seeded work tree starts from it (seed.go), so `git merge
// import/main` there is an ordinary merge. A purge of a checkpoint the chain
// holds restarts the chain (purge.go): its commits would keep the purged
// tree's objects.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/xbin-dev/xbin/internal/confine"
)

// importMain is the store ref of the import commit of the version main runs.
const importMain = "refs/xbin/import/main"

// ImportMainBranch is the branch the view repository serves that commit as:
// `import/main` on the xbin-deploy remote.
const ImportMainBranch = "import/main"

// ImportCommit is one commit of an import's chain.
type ImportCommit struct {
	ID       string // the import commit
	Upstream string // the commit of the source it is the import of; "" when its message names none
}

// chainScript moves the head to the import commit of upstream commit $U,
// whose carrier the version's ref keeps, and prints it. $Q is scratch. A
// commit of the chain is that version's only when it is the carrier but for
// its parent line (is: head and tail, which copy bytes as they are); a
// carrier that isn't the plain three-header commit a fetch writes is refused
// rather than copied into a chain.
const chainScript = `S=$1 U=$2 Q=$3
g() { hg --git-dir="$S" "$@"; }
unlock "$S"
C=$(g rev-parse -q --verify "` + importVersions + `$U^{commit}") || exit 70
g cat-file commit "$C" >"$Q/carrier" || exit 71
T=$(g rev-parse -q --verify "$C^{tree}") || exit 71
[ "$(head -n 1 "$Q/carrier")" = "tree $T" ] || exit 72
[ "$(sed -n '1,/^$/p' "$Q/carrier" | grep -c -v -e '^tree ' -e '^author ' -e '^committer ' -e '^$')" = 0 ] || exit 72
is() {
	g cat-file commit "$1" >"$Q/have" || return 1
	case "$(sed -n 2p "$Q/have")" in
	"parent "*) { head -n 1 "$Q/have"; tail -n +3 "$Q/have"; } | cmp -s - "$Q/carrier" ;;
	*) cmp -s "$Q/have" "$Q/carrier" ;;
	esac
}
H=$(g rev-parse -q --verify "` + importMain + `^{commit}") || H=
if [ -z "$H" ]; then
	g update-ref "` + importMain + `" "$C" || exit 74
	echo "$C"
	exit 0
fi
if is "$H"; then echo "$H"; exit 0; fi
N=
for c in $(g log --first-parent --format='%H %(trailers:key=Xbin-Import-Commit,valueonly,separator=)' "$H" | sed -n "s/ $U\$//p"); do
	if is "$c"; then N=$c; break; fi
done
if [ -z "$N" ]; then
	N=$({ head -n 1 "$Q/carrier"; printf 'parent %s\n' "$H"; tail -n +2 "$Q/carrier"; } | g hash-object -t commit -w --stdin) || exit 73
fi
g update-ref "` + importMain + `" "$N" "$H" || exit 74
echo "$N"
`

var chainStages = map[int]string{
	70: "the store doesn't keep that version's commit",
	71: "reading the version's commit",
	72: "the version's commit isn't a carrier commit as a fetch writes one",
	73: "writing the import commit",
	74: "moving the import's head",
}

// ImportHead makes tile's import head name the import commit of upstream —
// the full id of a commit of the source whose version the store recorded
// (RecordImport) — and answers that commit's id. It is the one place the
// head moves (the file's header says how), under the store lock, in one
// confined run with the store alone. It never creates a store (ErrNoStore).
func (s *Store) ImportHead(ctx context.Context, tile, upstream string) (string, error) {
	if !cleanRel(tile) || !singleLine(tile) {
		return "", fmt.Errorf("checkpoint: bad tile path %q", tile)
	}
	if !fullID(upstream) {
		return "", fmt.Errorf("import commit of %s: %q is not a full commit id", tile, upstream)
	}
	if !s.Exists(tile) {
		return "", fmt.Errorf("%s: %w", tile, ErrNoStore)
	}
	if c := s.Caps; c.Time > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.Time)
		defer cancel()
	}
	release, err := s.acquire(ctx, tile)
	if err != nil {
		return "", err
	}
	defer release()
	dir := s.Dir(tile)
	if !s.Exists(tile) {
		return "", fmt.Errorf("%s: %w", tile, ErrNoStore)
	}
	if err := pin(dir); err != nil {
		return "", err
	}
	q, err := quarantine(dir)
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(filepath.Join(dir, "quarantine"))
	res, err := s.script(ctx, confine.Cmd{Root: s.storesDir(), Dir: dir}, chainScript, dir, upstream, q) // the tile's store, named from data/checkpoints (storesDir)
	if err != nil {
		return "", fmt.Errorf("import commit of %s: %w", tile, stageError(err, chainStages))
	}
	head := strings.TrimSpace(string(res.Stdout))
	if !fullID(head) {
		return "", fmt.Errorf("import commit of %s: the run printed %q", tile, head)
	}
	return head, nil
}

const dropChainScript = `S=$1
g() { hg --git-dir="$S" "$@"; }
unlock "$S"
if g show-ref -q --verify "` + importMain + `"; then g update-ref -d "` + importMain + `" || exit 74; fi
`

// DropImportHead removes tile's import head: the tile stopped following its
// source, so nothing is served as import/main any more, and a tile that
// follows a repository again starts a chain of its own. The chain's objects
// go with the store's next collection, where no checkpoint keeps them. A
// tile without a store has nothing to drop.
func (s *Store) DropImportHead(ctx context.Context, tile string) error {
	if !cleanRel(tile) || !singleLine(tile) {
		return fmt.Errorf("checkpoint: bad tile path %q", tile)
	}
	if !s.Exists(tile) {
		return nil
	}
	release, err := s.acquire(ctx, tile)
	if err != nil {
		return err
	}
	defer release()
	if !s.Exists(tile) {
		return nil
	}
	dir := s.Dir(tile)
	if _, err := s.script(ctx, confine.Cmd{Root: s.storesDir(), Dir: dir}, dropChainScript, dir); err != nil { // the tile's store, named from data/checkpoints (storesDir)
		return fmt.Errorf("import commits of %s: %w", tile, stageError(err, chainStages))
	}
	return nil
}

// MaxImportChain bounds one read of an import's chain.
const MaxImportChain = 5000

const listChainScript = `S=$1 N=$2
g() { hg --git-dir="$S" "$@"; }
H=$(g rev-parse -q --verify "` + importMain + `^{commit}") || exit 0
g log --first-parent -n "$N" --format='%H %(trailers:key=Xbin-Import-Commit,valueonly,separator=)' "$H" || exit 71
`

// ImportChain lists tile's import commits, newest first — the head, then the
// versions main ran before it — at most max of them (MaxImportChain when max
// is out of range). None for a tile without a store or without a head. One
// confined run on the store, read-only.
func (s *Store) ImportChain(ctx context.Context, tile string, max int) ([]ImportCommit, error) {
	if !cleanRel(tile) || !singleLine(tile) {
		return nil, fmt.Errorf("checkpoint: bad tile path %q", tile)
	}
	if !s.Exists(tile) {
		return nil, nil
	}
	if max <= 0 || max > MaxImportChain {
		max = MaxImportChain
	}
	release, err := s.acquire(ctx, tile)
	if err != nil {
		return nil, err
	}
	defer release()
	if !s.Exists(tile) {
		return nil, nil
	}
	dir := s.Dir(tile)
	res, err := s.script(ctx, confine.Cmd{Dir: dir, ReadOnlyDir: true}, listChainScript, dir, fmt.Sprint(max)) // bind-ok: the tile's store, data/checkpoints/<key>.git, an entry xbind made in a directory no sandbox has
	if err != nil {
		return nil, fmt.Errorf("import commits of %s: %w", tile, stageError(err, chainStages))
	}
	var out []ImportCommit
	for _, line := range strings.Split(string(res.Stdout), "\n") {
		id, up, _ := strings.Cut(strings.TrimSpace(line), " ")
		if !fullID(id) {
			continue
		}
		if !fullID(up) {
			up = ""
		}
		out = append(out, ImportCommit{ID: id, Upstream: up})
	}
	return out, nil
}
