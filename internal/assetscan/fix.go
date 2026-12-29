package assetscan

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"syscall"

	"github.com/xbin-dev/xbin/internal/fsutil"
)

// Change is one file the codemod rewrites.
type Change struct {
	File   string    // tile-relative
	Before []byte    // the file as read
	After  []byte    // the file as it would be written
	Edits  []Finding // the references replaced, in file order
}

// Plan scans tile (at dir) and returns, per file, the rewrite of every
// fixable reference (Finding.Fix != ""), plus the report the plan came from
// (its non-fixable findings are what a human must look at).
func Plan(dir, tile string, opt Options) ([]Change, Report, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, Report{Component: tile, Findings: []Finding{}}, err
	}
	defer root.Close()
	return PlanRoot(root, tile, opt)
}

// PlanRoot is Plan of the tile whose directory root is — the root ApplyRoot
// then writes the plan through, so both name one directory whatever is
// swapped between them.
func PlanRoot(root *os.Root, tile string, opt Options) ([]Change, Report, error) {
	rep, err := ScanRoot(root, tile, opt)
	if err != nil {
		return nil, rep, err
	}
	byFile := map[string][]Finding{}
	for _, f := range rep.Findings {
		if f.Fix != "" {
			byFile[f.File] = append(byFile[f.File], f)
		}
	}
	files := make([]string, 0, len(byFile))
	for f := range byFile {
		files = append(files, f)
	}
	sort.Strings(files)
	var out []Change
	for _, rel := range files {
		if fi, err := root.Lstat(filepath.FromSlash(rel)); err != nil || !fi.Mode().IsRegular() {
			continue // a symlinked file is fixed at its target, which the scan also visits
		}
		edits := byFile[rel]
		before, err := readIn(root, rel, 1<<30)
		if err != nil {
			return nil, rep, err
		}
		after := make([]byte, 0, len(before))
		prev := 0
		for _, e := range edits { // sorted by start (scanFile)
			if e.start < prev || e.end > len(before) || string(before[e.start:e.end]) != e.Ref {
				return nil, rep, fmt.Errorf("%s changed while planning; run again", rel)
			}
			after = append(after, before[prev:e.start]...)
			after = append(after, e.Fix...)
			prev = e.end
		}
		after = append(after, before[prev:]...)
		out = append(out, Change{File: rel, Before: before, After: after, Edits: edits})
	}
	return out, rep, nil
}

// Apply writes a plan's changes atomically, keeping each file's mode. A file
// that changed since it was planned is refused (nothing of it is written).
//
// `bx fix assets --write` runs where the person running it can write the
// tile — on the host, as an admin — while the tile's writers may be
// changing it from a sandbox. So every step happens inside one os.Root of
// dir, opened once, as fsutil.WriteAt writes: the file read again to compare,
// its mode, a temp file beside it (exclusive, never through a link) that
// takes its place, and what comes out compared once more, so a save in that
// moment stays. A directory on the way swapped for a link can't send the
// write out of the tile (sweep 2026-11-27, L2), and a name that is a link is
// refused, as the plan skipped it.
func Apply(dir string, changes []Change) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	return ApplyRoot(root, changes)
}

// ApplyRoot is Apply through root — the one PlanRoot planned from.
func ApplyRoot(root *os.Root, changes []Change) error {
	for _, c := range changes {
		if err := applyOne(root, c); err != nil {
			return err
		}
	}
	return nil
}

func applyOne(root *os.Root, c Change) error {
	rel := filepath.FromSlash(c.File)
	dir, err := root.OpenRoot(filepath.Dir(rel))
	if err != nil {
		return err
	}
	defer dir.Close()
	return fsutil.WriteAt(dir, filepath.Base(rel), c.After, fsutil.WriteInOpts{Check: func(dir *os.Root, name string, fi os.FileInfo) error {
		if fi == nil {
			return &os.PathError{Op: "open", Path: c.File, Err: os.ErrNotExist}
		}
		if !fi.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular file; fix it by hand", c.File)
		}
		f, err := dir.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
		if err != nil {
			return err
		}
		defer f.Close()
		now, err := io.ReadAll(io.LimitReader(f, 1<<30+1))
		if err != nil {
			return err
		}
		if string(now) != string(c.Before) {
			return fmt.Errorf("%s changed since it was scanned; run again", c.File)
		}
		return nil
	}})
}
