package registry

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/jsonc"
)

// scan.go — how a rescan reads a tile's directory.
//
// A tile's directory is written from inside sandboxes, and the scan runs on
// the host at boot and on every change, so three things hold:
//
//   - What is read is read in the directory the scan opened. Each directory
//     that may be a tile is opened once, from the workspace root without
//     any symbolic link (fsutil.Dir), and its scope.json, xbin.json and
//     index.html are looked up beneath that descriptor: a directory its
//     tile's writers exchange with a link while the scan runs is the
//     directory, or is not a tile — never what the link leads to.
//   - Search permission is enough. The descriptor is opened O_PATH, so a
//     directory xbind may enter but not list (mode 0311, another uid's
//     0711) is a tile as it always was: manifests were read by their names.
//   - Only an answer removes a tile (fsutil.Classify): nothing is there,
//     xbind may not enter, or the path is longer than xbind can name. A
//     directory or a manifest that could not be read for a reason that says
//     nothing — out of descriptors, an I/O error, a FUSE server gone — keeps
//     what the scan before read of it (tileRead), says so on the tile and in
//     the log, and is decided by the next scan. A transient error never
//     takes a workspace's backends down. A directory that could not be
//     opened or listed so is PENDING for the tile names (tilenamespending.go):
//     what is beneath it is decided when a scan reads it. A file in a
//     directory that opened is its tile writers' to make unreadable (a
//     socket, a link to a dead mount): it marks nothing.
//
// And it is cheap: the walk lists every directory anyway, so only those
// whose listing shows one of the three names are opened at all.

// fileRead is one manifest as a scan read it: its content, or why xbind
// refuses the file that is there, or — neither — its absence; mod is its
// modification time, from the stat the read makes anyway (D323).
type fileRead struct {
	b   []byte
	err string
	mod time.Time
}

func (f fileRead) there() bool { return f.b != nil || f.err != "" }

// tileRead is what a scan read of one directory. born and indexMod come
// from the lookups the read makes anyway (the directory's birth time, from
// the search check; index.html's modification time, from its stat): the
// admin console's "created" and part of its "last change" (D323), at no
// cost beyond the scan's.
type tileRead struct {
	scope, man fileRead
	hasIndex   bool
	born       time.Time
	indexMod   time.Time
}

// modified is the latest modification time of the tile's xbin.json and
// index.html as this read found them.
func (t tileRead) modified() time.Time {
	if t.indexMod.After(t.man.mod) {
		return t.indexMod
	}
	return t.man.mod
}

func (t tileRead) empty() bool { return !t.scope.there() && !t.man.there() && !t.hasIndex }

// the names a tile's directory is known by, as bits
const (
	sawScope = 1 << iota
	sawManifest
	sawIndex
	sawAll = sawScope | sawManifest | sawIndex
)

func nameBit(name string) uint8 {
	switch name {
	case "scope.json":
		return sawScope
	case "xbin.json":
		return sawManifest
	case "index.html":
		return sawIndex
	}
	return 0
}

// scan is one Rescan's reading of the workspace.
type scan struct {
	r      *Registry
	comps  map[string]*Component
	scopes map[string]*ScopeManifest
	pinned map[string]*PinnedCode

	dirs   []string         // every directory walked, in the walk's order
	names  map[string]uint8 // directory → which of the three names its listing showed
	nolist map[string]error // directory → why it could not be listed
	prev   map[string]tileRead
	reads  map[string]tileRead
	kept   []string // "<tile>: <why>" for each directory kept as the scan before read it

	opened     int               // directories opened (tests: the scan opens only what may be a tile)
	rootFailed bool              // the workspace root could not be opened: nothing was read
	pending    map[string]string // directory → why it could not be opened or listed, for a reason that says nothing
	unlistedAs map[string]fsutil.Lookup
}

func (r *Registry) newScan(comps map[string]*Component, scopes map[string]*ScopeManifest, pinned map[string]*PinnedCode) *scan {
	return &scan{r: r, comps: comps, scopes: scopes, pinned: pinned,
		names: map[string]uint8{}, nolist: map[string]error{}, prev: r.reads, reads: map[string]tileRead{},
		pending: map[string]string{}, unlistedAs: map[string]fsutil.Lookup{}}
}

func (sc *scan) saw(dir, name string) {
	if b := nameBit(name); b != 0 {
		sc.names[dir] |= b
	}
}

func (sc *scan) unlisted(dir string, err error) { sc.nolist[dir] = err }

// openDir opens directory rel of the workspace (tests put an error in its
// place).
var openDir = func(root *fsutil.Dir, rel string) (*fsutil.Dir, error) { return root.Dir(rel) }

// openRoot opens the workspace root for a scan (tests put an error in its
// place).
var openRoot = fsutil.OpenDir

// read reads every directory the walk found that may be a tile, and what
// the scan before knew beneath a directory that could not be listed.
func (sc *scan) read() {
	root, err := openRoot(sc.r.Root)
	if err != nil {
		sc.rootFailed = true
		sc.pending["."] = "the workspace root could not be opened (" + errText(err) + ")"
		// nothing can be looked up: every tile stays as it was read last
		for rel, tr := range sc.prev {
			sc.build(rel, tr, "the workspace root could not be opened: "+errText(err))
		}
		sc.report()
		return
	}
	defer root.Close()
	for dir, lerr := range sc.nolist {
		sc.unlistedAs[dir] = sc.whyUnlisted(root, dir, lerr)
	}
	done := map[string]bool{}
	for _, rel := range sc.dirs {
		done[rel] = true
		want := sc.names[rel]
		if as, unlisted := sc.unlistedAs[rel]; unlisted {
			if as == fsutil.NothingThere || as == fsutil.Unnameable {
				continue // nothing is there, or nothing xbind can name (v0.3.79's walk skipped it alike)
			}
			want = sawAll // entered, not listed: asked by name, as it always was
		}
		if want != 0 {
			sc.dir(root, rel, want)
		} else if _, pinned := sc.r.pinnedPrimary(rel); pinned {
			sc.build(rel, tileRead{}, "") // no work tree of its own: the primary's code is the component
		}
	}
	// Beneath a directory that could not be listed the walk found nothing:
	// what the scan before knew there is asked by name (a tile in a
	// directory xbind may only enter is still one), and the workspace root
	// itself is such a directory when it could not be listed.
	var under []string
	for dir, as := range sc.unlistedAs {
		if as == fsutil.NothingThere || as == fsutil.Unnameable {
			continue
		}
		prefix := dir + "/"
		if dir == "." {
			prefix = ""
		}
		for rel := range sc.prev {
			if !done[rel] && strings.HasPrefix(rel, prefix) {
				done[rel] = true
				under = append(under, rel)
			}
		}
	}
	sort.Strings(under)
	for _, rel := range under {
		sc.dir(root, rel, sawAll)
	}
	sc.report()
}

// whyUnlisted is what the walk's failure to list dir says (fsutil.Classify).
// The walk lists by path, through whatever link a tile's writers put on it
// meanwhile (one to a dead mount answers ENOTCONN): a failure that says
// nothing is asked again of the directory reached without a link, and only
// when that fails alike is dir pending.
func (sc *scan) whyUnlisted(root *fsutil.Dir, dir string, lerr error) fsutil.Lookup {
	as := fsutil.Classify(lerr)
	if as != fsutil.SaysNothing {
		return as
	}
	var err error
	if dir == "." {
		err = root.Listable()
	} else if d, oerr := openDir(root, dir); oerr != nil {
		err = oerr
	} else {
		err = d.Listable()
		d.Close()
	}
	switch {
	case err == nil: // listed now: what is beneath it kept as the scan before read it, until the next scan walks it
	case fsutil.Answers(err):
		return fsutil.Classify(err)
	default:
		sc.pending[dir] = "it could not be listed (" + errText(lerr) + ")"
	}
	return fsutil.SaysNothing
}

// dir reads directory rel through its own descriptor and builds what it
// holds.
func (sc *scan) dir(root *fsutil.Dir, rel string, want uint8) {
	prev := sc.prev[rel]
	sc.opened++
	d, err := openDir(root, rel)
	switch {
	case err == nil:
	case fsutil.Gone(err):
		return // no directory reached without a link is there (any more): no tile
	case fsutil.Answers(err):
		return // beneath a directory xbind may not enter, or past what it can name: no tile for xbind, as at v0.3.79
	default:
		if _, unlisted := sc.pending[rel]; !unlisted {
			sc.pending[rel] = "its directory could not be opened (" + errText(err) + ")"
		}
		sc.build(rel, prev, "its directory could not be opened ("+errText(err)+")")
		return
	}
	defer d.Close()
	searchable, born := d.SearchableBorn()
	if !searchable {
		// Opened for search alone, a directory xbind may not enter opens all
		// the same, and every name asked in it answers "permission denied":
		// a lost+found, a database's own 0700 directory, a directory made
		// 0000 would each read as a manifest that is there and unreadable —
		// a broken tile and, for scope.json, a scope that takes the tiles
		// beneath it out of their own. Nothing can be known in it, and
		// nothing is: no tile, no scope, whatever the scan before read.
		return
	}
	tr := tileRead{born: born}
	var why []string
	note := func(w string) {
		if w != "" {
			why = append(why, w)
		}
	}
	if want&sawScope != 0 {
		var w string
		tr.scope, w = readManifest(d, "scope.json", prev.scope)
		note(w)
	}
	if want&sawManifest != 0 {
		var w string
		tr.man, w = readManifest(d, "xbin.json", prev.man)
		note(w)
	}
	if want&sawIndex != 0 {
		ok, mod, err := d.ExistsMod("index.html")
		if err != nil && !fsutil.Denied(err) {
			ok, mod = prev.hasIndex, prev.indexMod
			note("index.html could not be looked at (" + errText(err) + ")")
		}
		tr.hasIndex, tr.indexMod = ok, mod
	}
	sc.build(rel, tr, strings.Join(why, "; "))
}

// readManifest reads name, one of a tile's manifests, beneath its opened
// directory d, as the file at that name (sweep 2026-11-27, M1): an in-tree
// link (xbin.json → conf/xbin.json) is read, as a checkpoint's is, one that
// leaves the directory (to another tile's manifest, /dev/zero, the host) is
// not; the open never blocks (a FIFO), only a regular file is read, and at
// most manifestMax bytes of it. Nothing there, or a directory, is absence.
// A file that is there and refused is an error in words for the tile's
// ManifestErr — never the file's content or a host path. Any other failure
// says nothing about the file: prev, what the scan before read, stands, and
// kept says why (a file never read before is refused with that reason).
func readManifest(d *fsutil.Dir, name string, prev fileRead) (fr fileRead, kept string) {
	unknown := func(err error) (fileRead, string) {
		if fsutil.Denied(err) {
			// an answer, not a failure to look: the file is there and xbind
			// may not read it. The tile says so; what an earlier scan read
			// of the file is not kept in its place (it would stand for as
			// long as the mode does, whatever the file holds by then)
			return fileRead{err: name + " can't be read: " + errText(err)}, ""
		}
		why := name + " could not be read (" + errText(err) + ")"
		if prev.there() {
			return prev, why
		}
		return fileRead{err: name + " can't be read: " + errText(err)}, ""
	}
	f, err := d.Open(name)
	switch {
	case err == nil:
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.ENOTDIR):
		return fileRead{}, ""
	case errors.Is(err, fsutil.ErrEscapes):
		return fileRead{err: name + " leaves the tile through a symbolic link: not read"}, ""
	case errors.Is(err, fsutil.ErrNotRegular):
		return fileRead{err: name + " is not a regular file: not read"}, ""
	default:
		return unknown(err)
	}
	defer f.Close()
	var mod time.Time
	if fi, err := f.Stat(); err == nil {
		if fi.IsDir() {
			return fileRead{}, ""
		}
		mod = fi.ModTime()
	}
	b, err := io.ReadAll(io.LimitReader(f, manifestMax+1))
	switch {
	case err != nil:
		return unknown(err)
	case len(b) > manifestMax:
		return fileRead{err: fmt.Sprintf("%s is larger than %d bytes: not read", name, manifestMax)}, ""
	}
	if b == nil {
		b = []byte{}
	}
	return fileRead{b: b, mod: mod}, ""
}

// errText is err without the host path it names.
func errText(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		err = pe.Err
	}
	return err.Error()
}

// build makes the scope and the component of directory rel from what was
// read of it. kept, when not empty, says why this is (in part) what the
// scan before read: the tile carries it, and the scan logs it.
func (sc *scan) build(rel string, tr tileRead, kept string) {
	if !tr.empty() {
		sc.reads[rel] = tr
	}
	if tr.scope.there() {
		sm := &ScopeManifest{}
		if tr.scope.err != "" {
			sm.addErr(rel, tr.scope.err) // still a scope, with nothing in it; why, on its tiles
		} else if err := jsonc.Unmarshal(tr.scope.b, sm); err == nil {
			sm.dropInvalidResources(rel) // names steer paths (resnames.go, D118)
		} else {
			sm = &ScopeManifest{} // still a scope; error surfaces on component
		}
		sc.scopes[rel] = sm
	}
	c := &Component{Path: rel, Dir: filepath.Join(sc.r.Root, filepath.FromSlash(rel))}
	hasManifest, parsed := false, false
	if tr.man.there() {
		hasManifest = true
		if tr.man.err == "" {
			parsed = c.readManifest(tr.man.b)
		} else {
			// a manifest that can't be read is one that doesn't parse
			c.ManifestErr, c.partition.unread = tr.man.err, "its xbin.json can't be read"
		}
	}
	c.HasIndex = tr.hasIndex
	if hasManifest || c.HasIndex {
		c.Native, c.NativeErr = c.resolveNative()
		c.Mobile = c.resolveMobile(c.Native)
		sc.comps[rel] = c
	}
	if pc, ok := sc.r.pinnedPrimary(rel); ok {
		// The primary is pinned: the component is its code, kept while the
		// work tree has no valid manifest (D119e).
		sc.comps[rel], sc.pinned[rel] = composePinned(c, pc, parsed || !hasManifest && c.HasIndex), pc
	}
	cc := sc.comps[rel]
	if cc != nil {
		cc.Born, cc.Modified = tr.born, tr.modified() // the work tree's directory and files, whatever code a pinned primary runs
	}
	if cc != nil && len(cc.Manifest.Deps) > 0 && !cc.Unfilled { // (an imported tile's empty directory gets no deps/ links: importview.go)
		if why := depsProblem(sc.r.Root, rel); why != "" { // what deps.Reconcile refuses, once per scan
			cc.addErr(why)
		}
	}
	if kept != "" {
		sc.kept = append(sc.kept, rel+": "+kept)
		if cc != nil {
			if sc.prev[rel].empty() { // (nothing was read before: nothing is kept)
				cc.addErr("this scan read the tile only in part — " + kept)
			} else {
				cc.addErr("this scan read the tile only in part — " + kept + " — and keeps what the scan before read of it")
			}
		}
	}
}

func (c *Component) addErr(why string) {
	if c.ManifestErr != "" {
		c.ManifestErr += "; "
	}
	c.ManifestErr += why
}

// report logs what this scan kept from the one before.
func (sc *scan) report() {
	if len(sc.kept) == 0 {
		return
	}
	first := sc.kept
	if len(first) > 5 {
		first = first[:5]
	}
	slog.Warn("registry: a scan could not read every tile; what the scan before read of them is kept, and the next scan decides",
		"tiles", len(sc.kept), "first", strings.Join(first, " | "))
}
