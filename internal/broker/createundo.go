package broker

// createundo.go — what a creation route's late refusal takes back of the new
// tile's tree (tileClaim.undo, tilenames.go): a scaffold, a builtin or a
// template whose write fails midway (ENOSPC, EDQUOT, EIO), a clone whose
// uses don't resolve. Only what the route's writer added goes; never
// anything that was there before.

import (
	"errors"
	"io/fs"
	"os"
	pathpkg "path"
	"slices"

	"github.com/xbin-dev/xbin/internal/fsutil"
)

// treeWrite is a creation route's hold on the new tile's directory from
// before its writer runs: made, the directory this call made (makeTileDir),
// held open — everything in it is the writer's; or, for a directory that was
// there (adoptRefusal let the route make a tile of it), before, what it held.
type treeWrite struct {
	root, path string
	made       *os.Root
	borrowed   bool     // made is the route's to close
	parents    []string // the directories above it this call made, deepest first
	before     map[string]bool
}

// prepareTree makes path's directory for a creation route's writer
// (makeTileDir), or records what the directory at path holds when one is
// there already.
func prepareTree(root, path string) (*treeWrite, error) {
	tw := &treeWrite{root: root, path: path}
	for p := pathpkg.Dir(path); p != "."; p = pathpkg.Dir(p) {
		if d, err := fsutil.OpenRootIn(root, p); err == nil {
			d.Close()
			break
		} else if !errors.Is(err, fs.ErrNotExist) {
			break // a link, a file: makeTileDir refuses it
		}
		tw.parents = append(tw.parents, p)
	}
	r, err := makeTileDir(root, path)
	switch {
	case err == nil:
		tw.made = r
		return tw, nil
	case !errors.Is(err, errTileDirExists):
		return nil, err
	}
	d, err := fsutil.OpenRootIn(root, path)
	if err != nil {
		return nil, tileDirErr(err)
	}
	defer d.Close()
	if tw.before, err = treeEntries(d); err != nil {
		return nil, err
	}
	return tw, nil
}

// madeTree is the treeWrite of a directory a route made itself (clone, git
// import: makeTileDir).
func madeTree(root, path string, dst *os.Root) *treeWrite {
	return &treeWrite{root: root, path: path, made: dst, borrowed: true}
}

// treeEntries lists every entry beneath d, by slash path, following no link
// (a directory xbind can't list is one entry, with nothing beneath it).
func treeEntries(d *os.Root) (map[string]bool, error) {
	out := map[string]bool{}
	err := fs.WalkDir(d.FS(), ".", func(p string, _ fs.DirEntry, err error) error {
		if p != "." {
			out[p] = true
		}
		if err != nil && p != "." {
			return fs.SkipDir
		}
		return err
	})
	return out, err
}

// undo removes what the writer added: everything in a directory this call
// made and then the directory (removeTileDir: through its own descriptor,
// the name only while empty or a link); in a directory that was there, each
// entry that is new since prepareTree, deepest first, a directory only once
// empty. A file the writer replaced keeps what it wrote.
func (tw *treeWrite) undo() error {
	if tw == nil {
		return nil
	}
	if tw.made != nil {
		errs := []error{removeTileDir(tw.made, tw.root, tw.path)}
		tw.close()
		for _, p := range tw.parents { // made for it: each goes while empty
			if pr, err := fsutil.OpenRootIn(tw.root, pathpkg.Dir(p)); err == nil {
				if err := pr.Remove(pathpkg.Base(p)); err != nil && !errors.Is(err, fs.ErrNotExist) {
					errs = append(errs, err)
				}
				pr.Close()
			}
		}
		return errors.Join(errs...)
	}
	d, err := fsutil.OpenRootIn(tw.root, tw.path)
	if err != nil {
		return err // gone, or a link now: nothing is removed through it
	}
	defer d.Close()
	now, err := treeEntries(d)
	var added []string
	for p := range now {
		if !tw.before[p] {
			added = append(added, p)
		}
	}
	slices.Sort(added)
	slices.Reverse(added) // a directory's entries before it
	errs := []error{err}
	for _, p := range added {
		errs = append(errs, d.Remove(p))
	}
	return errors.Join(errs...)
}

// close releases the made directory (the route went through, or it is
// removed).
func (tw *treeWrite) close() {
	if tw != nil && tw.made != nil {
		if !tw.borrowed {
			tw.made.Close()
		}
		tw.made = nil
	}
}
