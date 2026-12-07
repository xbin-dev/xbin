package gitsrc

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strconv"
	"strings"
)

// Entry is one entry of a fetched tree.
type Entry struct {
	Path string `json:"path"`           // relative to the folder listed, slash-separated
	Type string `json:"type"`           // "file", "dir", "link" (a symbolic link: data, never followed), "submodule"
	Size int64  `json:"size,omitempty"` // a file's or a link's size in bytes; -1 when its content was never fetched
	Exec bool   `json:"exec,omitempty"` // an executable file
}

// Listing is a bounded List.
type Listing struct {
	Entries   []Entry `json:"entries"`
	Truncated bool    `json:"truncated,omitempty"` // there was more than the bound
}

// ErrNotFetched: what was asked for is outside what the stage holds (a
// file of another folder, after a partial fetch).
var ErrNotFetched = errors.New("not fetched")

// ReadFile reads a file of a fetched commit, at most max bytes. commit is
// a full id the stage holds (an upstream commit, or a carrier: then the
// path is relative to the folder) or RefNext; p is slash-separated,
// relative to the commit's root. A folder, a link (whose target is data,
// never followed), a submodule, a file larger than max, and a file whose
// content the stage doesn't hold are errors, each saying which. It never
// dials out.
func (r *Remote) ReadFile(ctx context.Context, st Stage, commit, p string, max int) ([]byte, error) {
	if err := checkRead(commit); err != nil {
		return nil, err
	}
	clean, err := cleanFolder(p, true)
	if err != nil || clean == "" || clean != p {
		return nil, fmt.Errorf("gitsrc: %q is not a path in a repository", p)
	}
	release, err := r.lock(ctx, st)
	if err != nil {
		return nil, err
	}
	defer release()
	dir, name := path.Split(clean)
	ents, _, err := r.listTree(ctx, st, commit, strings.TrimSuffix(dir, "/"), false, 1<<20)
	if err != nil {
		return nil, err
	}
	for _, e := range ents {
		if e.Path != name {
			continue
		}
		switch e.Type {
		case "dir":
			return nil, fmt.Errorf("%s is a folder, not a file", p)
		case "link":
			return nil, fmt.Errorf("%s is a symbolic link: an import reads it as data and never follows it", p)
		case "submodule":
			return nil, fmt.Errorf("%s is a submodule, which an import never fetches", p)
		}
		if e.Size < 0 {
			return nil, fmt.Errorf("%s: %w (it is outside the folder that was fetched)", p, ErrNotFetched)
		}
		if e.Size > int64(max) {
			return nil, fmt.Errorf("%s is %s bytes, more than the %d read", p, strconv.FormatInt(e.Size, 10), max)
		}
		out, err := r.git(ctx, run{stage: st.Dir, readOnly: true, max: max + 1}, "cat-file", "blob", e.id)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p, ErrNotFetched)
		}
		return out, nil
	}
	return nil, fmt.Errorf("%s: no such file at %s", p, shortName(commit))
}

// List lists dir of a fetched commit (commit as ReadFile's; "" for its
// root), every entry beneath it, depth first, at most max of them. Paths
// are relative to dir. It never dials out.
func (r *Remote) List(ctx context.Context, st Stage, commit, dir string, max int) (Listing, error) {
	if err := checkRead(commit); err != nil {
		return Listing{}, err
	}
	if clean, err := cleanFolder(dir, true); err != nil || clean != dir {
		return Listing{}, fmt.Errorf("gitsrc: %q is not a folder in a repository", dir)
	}
	release, err := r.lock(ctx, st)
	if err != nil {
		return Listing{}, err
	}
	defer release()
	ents, more, err := r.listTree(ctx, st, commit, dir, true, max)
	if err != nil {
		return Listing{}, err
	}
	l := Listing{Entries: make([]Entry, len(ents)), Truncated: more}
	for i, e := range ents {
		l.Entries[i] = e.Entry
	}
	return l, nil
}

type entry struct {
	Entry
	id string
}

// listTree lists commit:dir (recursive: every entry beneath it), at most
// max entries. Sizes come from the objects the stage holds; an object it
// doesn't is listed with size -1.
func (r *Remote) listTree(ctx context.Context, st Stage, commit, dir string, recursive bool, max int) ([]entry, bool, error) {
	tree, err := r.folderTree(ctx, st, commit, Source{Folder: dir, Spec: shortName(commit)})
	if err != nil {
		return nil, false, err
	}
	args := []string{"ls-tree", "-z", "-l"}
	if recursive {
		args = append(args, "-r", "-t")
	}
	out, err := r.git(ctx, run{stage: st.Dir, readOnly: true, max: min(max*1200, listMax), truncate: true}, append(args, tree)...)
	if err != nil {
		// a blob the stage doesn't hold has no size to list: list without
		out, err = r.git(ctx, run{stage: st.Dir, readOnly: true, max: min(max*1200, listMax), truncate: true}, append(args[:1:1], append(args[3:], "-z", tree)...)...)
		if err != nil {
			return nil, false, fmt.Errorf("gitsrc: listing %s: %w", dir, err)
		}
	}
	recs := strings.Split(string(out), "\x00")
	more := false
	if n := len(recs); n > 0 && recs[n-1] != "" { // the output was cut inside a record
		recs, more = recs[:n-1], true
	}
	var ents []entry
	for _, rec := range recs {
		meta, p, ok := strings.Cut(rec, "\t")
		if !ok {
			continue
		}
		if len(ents) == max {
			more = true
			break
		}
		f := strings.Fields(meta) // mode type id [size]
		if len(f) < 3 {
			continue
		}
		e := entry{Entry: Entry{Path: p, Size: -1}, id: f[2]}
		switch {
		case f[0] == "040000":
			e.Type, e.Size = "dir", 0
		case f[0] == "160000":
			e.Type, e.Size = "submodule", 0
		case f[0] == "120000":
			e.Type = "link"
		default:
			e.Type, e.Exec = "file", f[0] == "100755"
		}
		if len(f) == 4 && e.Type != "dir" && e.Type != "submodule" {
			if n, err := strconv.ParseInt(f[3], 10, 64); err == nil {
				e.Size = n
			}
		}
		ents = append(ents, e)
	}
	return ents, more, nil
}

// checkRead refuses a commit name that is neither a full id nor RefNext.
func checkRead(commit string) error {
	if fullID(commit) || commit == RefNext {
		return nil
	}
	return fmt.Errorf("gitsrc: %q is not a full commit id or %s", commit, RefNext)
}

func shortName(commit string) string {
	if fullID(commit) {
		return commit[:7]
	}
	return commit
}
