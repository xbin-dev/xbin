package broker

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
)

// codeapart.go — tiles that lie in the directory of the one whose files are
// asked for (GET /code/tree, /code/file, /git/diff, /git/log; a copy of it:
// POST /clone, /templates/new).
//
// Who reads a tile reads what lies in its directory, and most of what is
// registered in there is the tile's own: a page's directory, a build's
// output. But one of them may have been set apart: given an owner of its own,
// or kept from this person by name. Whoever may not read that one isn't shown
// its files through the outer tile's path either, as in a session on the
// outer tile (internal/term/nestedtiles.go).
//
// The outer tile itself goes on reading its whole directory: its pages, its
// backend and its build are what its people made of it. A terminal's or an
// agent session's token on it is its person's.

// apartSlot is the Broker's part of it.
type apartSlot struct {
	// TileApart reports whether a tile that p may not read, and that lies in
	// another tile's directory, was set apart from it (boot: State.tileApart).
	// nil: none is.
	TileApart func(p auth.Principal, tile string) bool
}

// apart are the directories beneath comp, a tile or a directory in one, that
// are tiles set apart which p may not read; comp-relative, and one in another
// of them left out. A git pathspec leaves them out (spec).
type apart []string

// codeApart is what of comp's directory p isn't shown (requireCodeRead has
// let p read comp).
func (b *Broker) codeApart(p auth.Principal, comp string) apart {
	if p.Component != "" && p.Via != "terminal" && p.Component == b.Reg.EnclosingTile(comp) {
		return nil
	}
	return b.apartIn(p, comp, func(tile string) bool {
		return b.mayReadCode(p, tile) || p.Via == "terminal" && p.CanReadTile(tile) // a terminal's person
	})
}

// copyApart is what a copy of tile from that p makes leaves out.
func (b *Broker) copyApart(p auth.Principal, from string) apart {
	return b.apartIn(p, from, func(tile string) bool { return b.attributedCanRead(p, tile) })
}

func (b *Broker) apartIn(p auth.Principal, comp string, may func(tile string) bool) (out apart) {
	if b.TileApart == nil {
		return nil
	}
	for _, c := range b.Reg.Components() {
		rel, in := strings.CutPrefix(c.Path, comp+"/")
		if in && !c.Sealed && (!may(c.Path) || b.agentHides(p, c.Path)) && b.TileApart(p, c.Path) {
			out = append(out, rel)
		}
	}
	slices.Sort(out)
	return slices.CompactFunc(out, func(a, b string) bool { return strings.HasPrefix(b, a+"/") })
}

// has reports whether rel is, or lies in, one of them.
func (a apart) has(rel string) bool {
	return slices.ContainsFunc(a, func(x string) bool { return rel == x || strings.HasPrefix(rel, x+"/") })
}

// hasFile is has for f, opened at rel in the directory comp of the workspace
// at root: also by where the links on the way to it led.
func (a apart) hasFile(root, comp, rel string, f *os.File) bool {
	if len(a) == 0 {
		return false
	}
	if a.has(rel) {
		return true
	}
	at, err := os.Readlink("/proc/self/fd/" + strconv.Itoa(int(f.Fd())))
	if err != nil {
		at = f.Name() // no Linux: by its name
	}
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	in, err := filepath.Rel(filepath.Join(root, filepath.FromSlash(comp)), at)
	return err == nil && a.has(filepath.ToSlash(in))
}

// spec is args with the pathspec that leaves them out.
func (a apart) spec(args ...string) []string {
	if len(a) == 0 {
		return args
	}
	args = append(args, "--", ".")
	for _, rel := range a {
		args = append(args, ":(exclude,literal)"+rel)
	}
	return args
}

// without is fsys, whose root the workspace's is, without them in the
// listing of the tile from.
func (a apart) without(fsys fs.FS, from string) fs.FS {
	if len(a) == 0 {
		return fsys
	}
	return apartFS{fsys, a, from}
}

type apartFS struct {
	fs.FS
	apart apart
	from  string
}

func (f apartFS) ReadDir(name string) ([]fs.DirEntry, error) {
	ents, err := fs.ReadDir(f.FS, name)
	return slices.DeleteFunc(ents, func(e fs.DirEntry) bool {
		rel, in := strings.CutPrefix(path.Join(name, e.Name()), f.from+"/")
		return in && f.apart.has(rel)
	}), err
}
