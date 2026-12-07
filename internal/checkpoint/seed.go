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
// directory and leaves the tile's as it found it — also when it fails while
// moving, because somebody wrote a name into the folder meanwhile: what it
// had moved is removed again, what the other one wrote stays (D293). A
// killed one leaves only that directory, and the marks of what it had
// moved, which the next run removes with what they name. The files are the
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

// ErrNotEmpty: a directory to seed holds something — when it was looked at,
// or by the time the files were to be moved into it. Nothing of the seeding
// is left in it.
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
// the view repository, $C the import commit, $N the run's own directory, $M
// its marks.
//
// Moving the files into place is the one step that can meet somebody else:
// whoever has a terminal on the tile, or on the folder above it, may write a
// name into the folder while the files are being made. So each entry is
// moved only where nothing is, and marked ($M/<name>) just before: when one
// can't be moved — its name was taken meanwhile; what is there is theirs —
// every entry already moved is removed again by its mark, with the run's
// own directories, and the folder holds what the other one put there and
// nothing of ours (exit 76). The next run does the same for a run that was
// killed in that step, from the marks it left.
const seedScript = `V=$1 C=$2 N=$3 M=$3` + seedMarks + `
umask 022
unplace() {
	for k in "$1"/* "$1"/.[!.]* "$1"/..?*; do
		if [ -e "$k" ] || [ -h "$k" ]; then rm -rf -- "./${k##*/}" || return 1; fi
	done
	rm -rf -- "$1"
}
for old in ` + seedPrefix + `*` + seedMarks + `; do
	if [ -d "$old" ] && [ ! -h "$old" ]; then unplace "$old" || exit 70; fi
done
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
mkdir -- "$M" || fail 74
undo() { unplace "$M"; rm -rf -- "$N"; exit 76; }
place() {
	b=${1##*/}
	if [ -e "./$b" ] || [ -h "./$b" ]; then undo; fi
	: >"$M/$b" || undo
	mv -n -- "$1" . 2>/dev/null
	if [ -e "$1" ] || [ -h "$1" ]; then rm -f -- "$M/$b"; undo; fi
}
` + seedPlaceMark + `
for e in "$N"/* "$N"/.[!.]* "$N"/..?*; do
	if [ ! -e "$e" ] && [ ! -h "$e" ]; then continue; fi
	if [ "$e" = "$N/.git" ]; then continue; fi
	place "$e"
done
place "$N/.git"
rmdir -- "$N" || undo
rm -rf -- "$M"
hg update-index -q --refresh >/dev/null 2>&1
exit 0
`

// seedMarks ends the name of a seeding's directory of marks, beside its
// own: one empty file per entry it moved into the tile's directory, by the
// entry's name.
const seedMarks = ".m"

// seedPlaceMark is the line of seedScript after which the files made are
// moved into place (a test's racer writes just before it).
const seedPlaceMark = "# into place"

var seedStages = map[int]string{
	70: "removing what an earlier, interrupted filling left",
	71: "making the repository",
	72: "fetching the import's commits",
	73: "the view repository doesn't serve the import commit that was asked for",
	74: "writing the files",
}

// Seed fills req.WorkTree, tile's empty directory, with the files of
// req.Commit's tree and makes it a git repository on branch main at that
// commit, with the import's earlier versions behind it. The tile's view
// repository must serve req.Commit as import/main (RefreshView with
// Pins.Import): the store lock is held, so no refresh swaps it meanwhile.
// ErrNotEmpty when the directory holds anything but an interrupted
// seeding's own leftovers, or gains a name the version has while the files
// are made; then, and after any other failure, the directory holds nothing
// of the seeding.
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
		switch code, _ := confine.ExitCode(err); code {
		case 75:
			return fmt.Errorf("filling %s: %w", req.Tile, ErrNotEmpty)
		case 76: // a name was taken while the files were made: theirs stays, ours is gone again
			return fmt.Errorf("filling %s: %w: something else wrote into the folder meanwhile, and what had been written was removed again", req.Tile, ErrNotEmpty)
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
	// what a seeding killed while it moved files had put in place is its
	// own too: its marks name them, and the next seeding removes them
	placed := map[string]bool{}
	for _, e := range ents {
		if e.IsDir() && strings.HasPrefix(e.Name(), seedPrefix) && strings.HasSuffix(e.Name(), seedMarks) {
			if m, err := fsutil.OpenIn(s.Root, tile, e.Name()); err == nil {
				marks, _ := m.Readdirnames(look)
				m.Close()
				for _, n := range marks {
					placed[n] = true
				}
			}
		}
	}
	for _, e := range ents {
		if e.IsDir() && strings.HasPrefix(e.Name(), seedPrefix) || placed[e.Name()] {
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
