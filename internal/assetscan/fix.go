package assetscan

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"syscall"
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
// dir, opened once: the file read again to compare, its mode, a temp file
// beside it (exclusive, never through a link), and the rename over it. A
// directory on the way swapped for a link can't send the write out of the
// tile (sweep 2026-11-27, L2), and a name that is a link is refused, as the
// plan skipped it.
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
	fi, err := root.Lstat(rel)
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file; fix it by hand", c.File)
	}
	f, err := root.OpenFile(rel, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	now, err := io.ReadAll(io.LimitReader(f, 1<<30+1))
	f.Close()
	if err != nil {
		return err
	}
	if string(now) != string(c.Before) {
		return fmt.Errorf("%s changed since it was scanned; run again", c.File)
	}
	tmp := filepath.Join(filepath.Dir(rel), "."+filepath.Base(rel)+"."+randSuffix()+".tmp")
	w, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, fi.Mode().Perm())
	if err != nil {
		return err
	}
	fail := func(err error) error {
		w.Close()
		_ = root.Remove(tmp)
		return err
	}
	if err := w.Chmod(fi.Mode().Perm()); err != nil { // the umask narrowed the create's
		return fail(err)
	}
	if _, err := w.Write(c.After); err != nil {
		return fail(err)
	}
	if err := w.Sync(); err != nil {
		return fail(err)
	}
	if err := w.Close(); err != nil {
		_ = root.Remove(tmp)
		return err
	}
	if err := root.Rename(tmp, rel); err != nil {
		_ = root.Remove(tmp)
		return err
	}
	return nil
}

// randSuffix names a temp file no one can guess beforehand.
func randSuffix() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
