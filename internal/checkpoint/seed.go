package checkpoint

// seed.go — filling an imported tile's directory from its import (D292). An
// imported tile's work tree starts empty; the first deployment that follows
// it needs files there. Seed writes the files of the version main runs and
// makes the directory a git repository on branch main whose tip is that
// version's import commit — the commit the view repository serves as
// import/main (importchain.go) — so that bringing a later version in is `git
// fetch xbin-deploy && git merge import/main`: a fast-forward while nobody
// changed anything, an ordinary merge after.
//
// One confined run, with the tile's directory read-write and its view
// repository read-only: never the store. The view holds only what the tile's
// writers may fetch (remote.go), so a run that writes where they write is
// given nothing they couldn't have, whatever is planted in the directory
// while it runs. Nothing dials out.
//
// The run works in a directory of its own inside the tile's
// (.xbin-seed-<random>), and moves what it made up one level only once all
// of it is there, the repository last. A run that fails removes that
// directory and leaves the tile's as it found it; a killed one leaves only
// that directory, which the next run removes. The files are the
// checkpoint's bytes: in-tree .gitattributes say nothing while they are
// written (the store's own attributes line, for the one checkout), as
// nothing of them is applied where main's files are extracted.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/util"
)

// seedPrefix names a seeding's own directory inside the tile's: a dot name
// the registry's scan never enters, removed by the run that made it or by
// the next one.
const seedPrefix = ".xbin-seed-"

// ErrNotEmpty: a directory to seed holds something. Nothing was written.
var ErrNotEmpty = errors.New("the tile's folder isn't empty")

// SeedRequest fills an imported tile's directory from its import.
type SeedRequest struct {
	Tile string
	// WorkTree is the tile's directory: absolute, <root>/<tile>, existing.
	WorkTree string
	// Commit is the import commit the tile's view repository serves as
	// import/main (Pins.Import): the tip of the repository made.
	Commit string
}

// seedScript runs in the tile's directory, by relative names only: the
// directory is the one the sandbox was given (or, without one, the one
// opened beneath the workspace root), whatever its path names by now. $V is
// the view repository, $C the import commit, $N the run's own directory.
const seedScript = `V=$1 C=$2 N=$3
umask 022
for old in ` + seedPrefix + `*; do
	if [ -d "$old" ] && [ ! -h "$old" ]; then rm -rf -- "$old" || exit 70; fi
done
[ -z "$(ls -A .)" ] || exit 75
mkdir -- "$N" || exit 71
fail() { rm -rf -- "$N"; exit "$1"; }
hg init -q --template= -b main "$N" || fail 71
w() { hg -C "$N" "$@"; }
hg -c protocol.file.allow=always -C "$N" fetch -q --no-tags --no-write-fetch-head --no-recurse-submodules --no-auto-gc --update-head-ok \
	"$V" "+refs/heads/` + ImportMainBranch + `:refs/heads/main" || fail 72
[ "$(w rev-parse -q --verify 'refs/heads/main^{commit}')" = "$C" ] || fail 73
mkdir -p "$N/.git/info" || fail 74
printf '%s' "$A" >"$N/.git/info/attributes" || fail 74
w reset -q --hard || fail 74
rm -f -- "$N/.git/info/attributes"
rmdir -- "$N/.git/info" 2>/dev/null
for e in "$N"/* "$N"/.[!.]* "$N"/..?*; do
	if [ ! -e "$e" ] && [ ! -h "$e" ]; then continue; fi
	if [ "$e" = "$N/.git" ]; then continue; fi
	mv -n -- "$e" . || exit 76
done
mv -n -- "$N/.git" . || exit 76
rmdir -- "$N" || exit 76
hg update-index -q --refresh >/dev/null 2>&1
exit 0
`

var seedStages = map[int]string{
	70: "removing what an earlier, interrupted filling left",
	71: "making the repository",
	72: "fetching the import's commits",
	73: "the view repository doesn't serve the import commit that was asked for",
	74: "writing the files",
	76: "moving the files into place (something else wrote into the folder meanwhile)",
}

// Seed fills req.WorkTree, tile's empty directory, with the files of
// req.Commit's tree and makes it a git repository on branch main at that
// commit, with the import's earlier versions behind it. The tile's view
// repository must serve req.Commit as import/main (RefreshView with
// Pins.Import): the store lock is held, so no refresh swaps it meanwhile.
// ErrNotEmpty when the directory holds anything but an interrupted
// seeding's own directory; then, and after any other failure before the
// files are moved into place, the directory is as it was.
func (s *Store) Seed(ctx context.Context, req SeedRequest) error {
	if !cleanRel(req.Tile) || !singleLine(req.Tile) {
		return fmt.Errorf("checkpoint: bad tile path %q", req.Tile)
	}
	if !fullID(req.Commit) {
		return fmt.Errorf("filling %s: %q is not a full commit id", req.Tile, req.Commit)
	}
	if wt := filepath.Clean(req.WorkTree); !filepath.IsAbs(req.WorkTree) || wt != filepath.Join(s.Root, filepath.FromSlash(req.Tile)) {
		return fmt.Errorf("filling %s: %q is not the tile's directory", req.Tile, req.WorkTree)
	}
	if c := s.Caps; c.Time > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.Time)
		defer cancel()
	}
	release, err := s.acquire(ctx, req.Tile)
	if err != nil {
		return err
	}
	defer release()
	view := s.ViewDir(req.Tile)
	if !exists(filepath.Join(view, "HEAD")) {
		return fmt.Errorf("filling %s: the tile has no view repository", req.Tile)
	}
	// The tile's directory from the workspace root, never through a link
	// (D257): this run writes the directory it runs in.
	_, err = s.script(ctx, confine.Cmd{Root: s.Root, Dir: req.WorkTree,
		Binds: []sandbox.Bind{confine.RO(view)}, // bind-ok: the tile's view repository, data/checkpoints/<key>.view.git, xbind's own in a directory no sandbox has
		Env:   []string{"A=" + storeAttributes},
	}, seedScript, view, req.Commit, seedPrefix+util.RandomToken(8))
	if err != nil {
		if code, ok := confine.ExitCode(err); ok && code == 75 {
			return fmt.Errorf("filling %s: %w", req.Tile, ErrNotEmpty)
		}
		return fmt.Errorf("filling %s: %w", req.Tile, stageError(err, seedStages))
	}
	if head := workTreeHead(req.WorkTree, req.Tile); head != req.Commit {
		return fmt.Errorf("filling %s: the repository's HEAD is %q, not the import commit %s", req.Tile, head, req.Commit)
	}
	return nil
}

// Strangers lists what tile's directory holds besides what a seeding itself
// leaves behind — at most max names, sorted, and whether there are more —
// read beneath the workspace root without following a link: one listing of
// one directory, nothing inside its entries. An imported tile's directory
// holds nothing until it is filled, so every name is one somebody else put
// there.
func (s *Store) Strangers(tile string, max int) (names []string, more bool, err error) {
	if !cleanRel(tile) || !singleLine(tile) {
		return nil, false, fmt.Errorf("checkpoint: bad tile path %q", tile)
	}
	f, err := fsutil.OpenIn(s.Root, tile, ".")
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	const look = 256 // enough to name a few; a full directory is "more"
	ents, err := f.ReadDir(look)
	if err != nil && len(ents) == 0 {
		if errors.Is(err, io.EOF) {
			return nil, false, nil
		}
		return nil, false, err
	}
	for _, e := range ents {
		if e.IsDir() && strings.HasPrefix(e.Name(), seedPrefix) {
			continue
		}
		names = append(names, e.Name())
	}
	sort.Strings(names)
	if len(names) > max {
		return names[:max], true, nil
	}
	return names, len(ents) == look, nil
}
