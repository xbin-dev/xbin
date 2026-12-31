package main

// What a disk may hold after a power cut, given all calls made before it.
//
// Assumed is a file system that keeps a journal, as ext4 with data=ordered
// (its default) and xfs do. Read in their sources (Linux 6.12 and 7.2):
//
// Data. A file is written to the disk in pages of 4,096 bytes, counted from
// its beginning. A page gets there at any time after the write and in any
// order. So after a cut each page holds what it held at the file's last
// completed sync or anything it was given since. A page that was there before
// may also be new in some of its sectors of 512 bytes and old in the others:
// drives with such sectors do that, and so does a page that is changed while
// it is on its way. One that is new to the file reads as zeros until all of
// it has arrived.
//
// Names, truncations and attributes go into one journal, in the order the
// calls were made, and a cut keeps a beginning of it: never a later one
// without an earlier one, in whatever folder. fsync and fdatasync of a file
// force the journal up to the file's own last entry in it: that is of the
// last call that changed it (its creation, a rename, a truncation, an
// allocation), or its new length, which is noted at some time between the
// write that brought it and the sync. So everything before that call or that
// write is certain, and nothing after it. The sync of a folder forces the
// journal up to the last change of that folder. (ext4_fsync_journal,
// xfs_fsync_flush_log)
//
// Lengths that a write gave. They reach the journal when the pages are
// written out, not when the write was made, so a file may have any length it
// had since the sync, or the end of any page on the way. ext4 notes the new
// length before the data is there (mpage_map_and_submit_extent, and at once
// for a write into the last block: ext4_da_do_write_end), so the new length
// and the data come independently; what was never written there is zeros,
// never somebody else's old data. But the entry is made after the write, and
// so is the one for the blocks of a page that had none: neither is there
// without everything that was in the journal before the write. Only what is
// written over pages that are there already asks the journal for nothing.
//
// Truncation. The pages behind it are given back: what was written before it
// can't come back once it is on the disk, and what was written behind it
// later can't be there without it. The page it falls into stays where it is.
// Its rest is zeroed by a write of its own, which xfs doesn't wait for.
//
// syncfs is as if a long time went by: everything is there.
//
// The two differ, and a state counts only if one of them alone can leave it:
//   - ext4 notes a length that grew within the last page at once, when that
//     page has its place on the disk, so it is as sure as a name that was made
//     at that moment; and it doesn't go on after a truncation before the
//     zeroed rest of the page is there (ext4_jbd2_inode_add_write).
//   - ext4 since Linux 6.16, with large folios, looks only at the page in which
//     a write ends: a length that grew out of the last page is noted when that
//     page or the next one is written out. A truncation that comes later waits
//     for such a page.
//   - xfs notes a length only when the write of the page that brings it has
//     arrived (xfs_end_ioend), so the last page of a file that grew is never
//     missing altogether.
// minifs_test.go holds all this against two small file systems that work step
// by step.

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"fmt"
	"hash/fnv"
	"maps"
	"slices"
	"sort"
	"strings"
)

const pageSize = 4096

// page is the content of one page. It never changes: a write makes a new one.
type page struct {
	data [pageSize]byte
	sum  uint64
}

func newPage(b []byte) *page {
	p := &page{}
	copy(p.data[:], b)
	h := fnv.New64a()
	h.Write(p.data[:])
	p.sum = h.Sum64()
	return p
}

// version is one content that a page of a file had, and that the disk may have.
type version struct {
	at int   // the call that made it; -1: it was synced, or there from the start
	p  *page // nil: zeros, nothing was written there
}

// length is one length that a file had.
type length struct {
	at   int
	size int64
	cut  bool // a truncation (or an extension by a call of its own) made it, not a write
}

// attrs are a file's mode and extended attributes from a call on.
type attrs struct {
	at    int
	mode  uint32
	xattr map[string]string
}

// file is a file or folder and everything the disk may still have of it.
type file struct {
	num    int
	folder bool
	target string // of a symbolic link

	syncedSize int64 // at its last completed sync
	synced     []*page
	size       int64 // now
	now        []*page
	vers       map[int][]version // page -> what it was given since the sync, in order
	lens       []length          // the lengths since the sync, in order
	attr       []attrs           // all of them

	entry int // the last call that changed its entry in the journal
	grew  int // the last write since the sync that made it longer or filled a hole; -1: none

	wrote  int  // the first call of the recording that made it or changed what is in it, or its time; -1: none
	marked bool // the time of that is on the disk: it was synced since
}

// place is a name in a folder.
type place struct {
	dir  int
	name string
}

// tree is which names there are, from a call on. It never changes.
type tree struct {
	at    int
	names map[place]int
}

// disk follows a recording call by call.
type disk struct {
	ops     []op
	at      int // so many calls were made
	files   map[int]*file
	trees   []tree      // after each call that changed the names
	changed map[int]int // folder -> the last call that changed its names
	journal int         // the journal's part before this call is on the disk
	sure    int         // and an entry that was made at or after this call; -1: none
	next    []int       // call -> the first call from there on that has a journal entry
	prev    []int       // call -> the last one before it, -1: none
}

// newDisk starts with what base made, all of it on the disk.
func newDisk(base, ops []op) *disk {
	root := &file{folder: true, vers: map[int][]version{}, attr: []attrs{{at: -1, mode: 0o700}}, grew: -1, wrote: -1}
	d := &disk{ops: base, files: map[int]*file{0: root}, trees: []tree{{at: -1, names: map[place]int{}}}, changed: map[int]int{}}
	for range base {
		d.step()
	}
	d.ops, d.at, d.journal, d.sure = ops, 0, 0, -1
	d.next, d.prev = make([]int, len(ops)+1), make([]int, len(ops)+1)
	d.next[len(ops)], d.prev[0] = len(ops), -1
	for i := range ops {
		if d.prev[i+1] = d.prev[i]; ops[i].journaled() {
			d.prev[i+1] = i
		}
		if d.next[len(ops)-1-i] = d.next[len(ops)-i]; ops[len(ops)-1-i].journaled() {
			d.next[len(ops)-1-i] = len(ops) - 1 - i
		}
	}
	d.trees = []tree{{at: -1, names: d.trees[len(d.trees)-1].names}}
	d.changed = map[int]int{}
	for _, f := range d.files {
		f.settle()
		f.entry, f.wrote, f.marked = -1, -1, false
		f.attr = []attrs{{at: -1, mode: f.attrAt(len(base)).mode, xattr: f.attrAt(len(base)).xattr}}
	}
	return d
}

// rest lets the time pass that a kernel takes to write everything out.
func (d *disk) rest() {
	for _, f := range d.files {
		f.settle()
	}
	d.journal, d.sure = d.at, d.at
}

// settle: all of the file's data and its length are on the disk.
func (f *file) settle() {
	f.synced, f.syncedSize = slices.Clone(f.now), f.size
	clear(f.vers)
	f.lens, f.grew = nil, -1
	f.marked = f.wrote >= 0
}

func pages(size int64) int { return int((size + pageSize - 1) / pageSize) }

// give is the page's new content, by the call at.
func (f *file) give(n, at int, p *page) {
	for len(f.now) <= n {
		f.now = append(f.now, nil)
	}
	if f.now[n] == nil {
		f.grew = at
	}
	f.now[n] = p
	f.vers[n] = append(f.vers[n], version{at, p})
}

func (f *file) write(at int, off int64, data []byte) {
	for len(data) > 0 {
		n, in := int(off/pageSize), int(off%pageSize)
		k := min(pageSize-in, len(data))
		var b [pageSize]byte
		if n < len(f.now) && f.now[n] != nil {
			b = f.now[n].data
		}
		copy(b[in:], data[:k])
		f.give(n, at, newPage(b[:]))
		off, data = off+int64(k), data[k:]
	}
	if off > f.size {
		f.size, f.grew = off, at
		f.lens = append(f.lens, length{at: at, size: off})
	}
}

func (f *file) setSize(at int, size int64) {
	f.entry = at
	if size < f.size {
		if n := pages(size); n < len(f.now) {
			f.now = slices.Clone(f.now[:n])
		}
		if in := size % pageSize; in != 0 && int(size/pageSize) < len(f.now) {
			if p := f.now[size/pageSize]; p != nil && !bytes.Equal(p.data[in:], make([]byte, pageSize-in)) {
				f.give(int(size/pageSize), at, newPage(p.data[:in]))
			}
		}
	}
	f.size = size
	f.lens = append(f.lens, length{at: at, size: size, cut: true})
}

func (f *file) attrAt(before int) attrs {
	i := sort.Search(len(f.attr), func(i int) bool { return f.attr[i].at >= before })
	return f.attr[i-1]
}

// step makes the next call.
func (d *disk) step() {
	at := d.at
	o := &d.ops[at]
	d.at++
	f := d.files[o.file]
	if f == nil {
		if o.kind != opCreate && o.kind != opMkdir && o.kind != opSymlink {
			panic(fmt.Sprintf("call %d: %v of file %d, which was never made", at, o.kind, o.file))
		}
		f = &file{num: o.file, folder: o.kind == opMkdir, target: o.target, vers: map[int][]version{}, attr: []attrs{{at: at, mode: o.mode}}, grew: -1, wrote: at}
		d.files[o.file] = f
	}
	if o.names() {
		names := make(map[place]int, len(d.trees[len(d.trees)-1].names)+1)
		for k, v := range d.trees[len(d.trees)-1].names {
			names[k] = v
		}
		switch o.kind {
		case opCreate, opMkdir, opSymlink, opLink:
			names[place{o.dir, o.name}] = o.file
		case opUnlink, opRmdir:
			delete(names, place{o.dir, o.name})
		case opRename:
			from, to := place{o.dir, o.name}, place{o.dir2, o.name2}
			if old, ok := names[to]; ok {
				d.files[old].entry = at
				if o.exchange {
					names[from] = old
				}
			}
			if !o.exchange {
				delete(names, from)
			}
			names[to] = o.file
			d.changed[o.dir2] = at
		}
		d.trees = append(d.trees, tree{at, names})
		d.changed[o.dir] = at
		f.entry = at
		return
	}
	if f.wrote < 0 && (o.kind == opWrite || o.kind == opSetSize || o.kind == opTime) {
		f.wrote = at
	}
	switch o.kind {
	case opWrite:
		f.write(at, o.off, o.data)
	case opSetSize:
		f.setSize(at, o.size)
	case opAlloc, opTime:
		f.entry = at
	case opAttr, opXattr:
		f.entry = at
		a := attrs{at: at, mode: f.attr[len(f.attr)-1].mode, xattr: map[string]string{}}
		for k, v := range f.attr[len(f.attr)-1].xattr {
			a.xattr[k] = v
		}
		switch {
		case o.kind == opAttr:
			a.mode = o.mode
		case o.data == nil:
			delete(a.xattr, o.name)
		default:
			a.xattr[o.name] = string(o.data)
		}
		f.attr = append(f.attr, a)
	case opSync:
		d.journal, d.sure = max(d.journal, f.entry+1, f.grew), max(d.sure, f.entry, f.grew)
		f.settle()
	case opSyncAll:
		d.rest()
	case opSyncDir:
		last := f.entry
		if c, ok := d.changed[o.file]; ok {
			last = max(last, c)
		}
		d.journal, d.sure = max(d.journal, last+1), max(d.sure, last)
	}
}

// treeAt is the names there are when the journal's part before a call is on
// the disk.
func (d *disk) treeAt(journal int) tree {
	i := sort.Search(len(d.trees), func(i int) bool { return d.trees[i].at >= journal })
	return d.trees[i-1]
}

// journaled reports whether a call has an entry in the journal that is made
// at once. (Those of writes come later, at a time of their own.)
func (o *op) journaled() bool {
	switch o.kind {
	case opSetSize, opAlloc, opAttr, opXattr, opTime:
		return true
	}
	return o.names()
}

// end is the first call whose entry isn't on the disk when the journal's part
// before the call journal is: what a later write needed the journal for isn't
// there either.
func (d *disk) end(journal int) int { return min(d.next[journal], d.at) }

// versions is what page n may hold, oldest first, when the journal ends
// before the call end.
func (f *file) versions(n, end int) []version {
	start := int64(n) * pageSize
	base := version{at: -1}
	if n < len(f.synced) {
		base.p = f.synced[n]
	}
	for _, l := range f.lens {
		if l.cut && l.at < end && start >= l.size {
			base = version{at: -1} // given back; the disk has zeros where nothing was written later
		}
	}
	vs := []version{base}
	there := base.p != nil // the page has a block on the disk
	for _, v := range f.vers[n] {
		ok := true
		for _, l := range f.lens {
			if l.cut && start >= l.size && (l.at < end) == (l.at > v.at) {
				ok = false // written before a truncation that is there, or after one that isn't
				break
			}
		}
		if !ok {
			continue
		}
		if !there && v.at > end {
			break // the entry for its block would be later than what is missing
		}
		there = true
		vs = append(vs, v)
	}
	return vs
}

// freed is the last truncation on the disk that gave page n back; -1: none.
func (f *file) freed(n, end int) int {
	last := -1
	for _, l := range f.lens {
		if l.cut && l.at < end && int64(n)*pageSize >= l.size {
			last = l.at
		}
	}
	return last
}

// lengths is what the file's length may be, shortest first but for the
// first, which is the oldest. at is the call that brought the length.
func (f *file) lengths(end int) []length {
	base, from := length{at: -1, size: f.syncedSize}, -1
	for _, l := range f.lens {
		if l.cut && l.at < end {
			base, from = length{at: l.at, size: l.size}, l.at
		}
	}
	ls := []length{base}
	size := base.size
	for _, l := range f.lens {
		if l.at <= from {
			continue
		}
		if l.cut || l.at > end {
			break // what came after a truncation isn't there without it, nor before an earlier entry
		}
		if l.size <= size {
			continue
		}
		for part := (size/pageSize + 1) * pageSize; part < l.size; part += pageSize {
			ls = append(ls, length{at: l.at, size: part})
		}
		ls = append(ls, l)
		size = l.size
	}
	return ls
}

// open lists the pages that may be one or the other, in order.
func (f *file) open() []int {
	ns := make([]int, 0, len(f.vers))
	for n := range f.vers {
		ns = append(ns, n)
	}
	slices.Sort(ns)
	return ns
}

// stateFile is a file as a cut left it.
type stateFile struct {
	path   string
	num    int
	folder bool
	target string
	mode   uint32
	xattr  map[string]string
	size   int64
	pages  []*page
	later  bool // it was changed during the recording, and has the time of that
}

// bytes puts the file's content together.
func (s *stateFile) bytes(buf []byte) []byte {
	buf = slices.Grow(buf[:0], int(s.size))[:s.size]
	clear(buf)
	for i, p := range s.pages {
		if p != nil && int64(i)*pageSize < s.size {
			copy(buf[i*pageSize:], p.data[:])
		}
	}
	return buf
}

// picker says which version of a page and which length a state has: an index
// into what versions and lengths answered.
type picker interface {
	page(f *file, n int, vs []version) int
	length(f *file, ls []length) int
}

// tearer is a picker that has one page arrive in part: its first sectors, or
// all but these.
type tearer interface {
	tear(f *file, n int) (sectors int, first, yes bool)
}

const sector = 512

// tornPage is a page of which some sectors are new.
func tornPage(old, new *page, sectors int, first bool) *page {
	a, b := new, old
	if !first {
		a, b = old, new
	}
	d := b.data
	copy(d[:sectors*sector], a.data[:])
	return newPage(d[:])
}

// lack is the first call that a state lacks something of; the moment of the
// cut when it lacks nothing.
type lack struct {
	any   int // names, lengths and data
	names int // names and truncations only
	all   int // anything, of whatever file: the power went, it wasn't just a kill
}

// fits says which file systems can leave a state.
type fits struct {
	ext4   bool // up to Linux 6.15
	folios bool // ext4 since then: it has large folios
	xfs    bool
}

func (f fits) nobody() bool { return f == fits{} }

func (f fits) String() string {
	var s []string
	switch {
	case f.ext4 && f.folios:
		s = append(s, "ext4")
	case f.ext4:
		s = append(s, "ext4 up to Linux 6.15")
	case f.folios:
		s = append(s, "ext4 since Linux 6.16")
	}
	if f.xfs {
		s = append(s, "xfs")
	}
	if len(s) == 0 {
		return "nobody"
	}
	return strings.Join(s, " and ")
}

// grown is a file of a state whose length ext4 may have had to note at once.
type grown struct {
	f    *file
	size int64
	by   int         // the call that brought the length
	vs   map[int]int // page -> the call that made its version, where it was asked for
}

// build puts a state together: the journal's part before the call journal,
// and pages and lengths as pick says. It also answers what the state lacks
// of the files of each group (group is -1 for a file that belongs to none),
// and which file systems can leave it.
func (d *disk) build(journal int, pick picker, groups int, group func(num int) int) (files []stateFile, lacks []lack, who fits) {
	lacks = make([]lack, groups)
	for i := range lacks {
		lacks[i] = lack{d.at, d.at, d.at}
	}
	all := d.at
	defer func() {
		for i := range lacks {
			lacks[i].all = all
		}
	}()
	miss := func(f int, at int) {
		all = min(all, at)
		if g := group(f); g >= 0 {
			lacks[g].any = min(lacks[g].any, at)
		}
	}
	for i := journal; i < d.at; i++ {
		if o := &d.ops[i]; o.names() || o.kind == opSetSize {
			miss(o.file, i)
			if g := group(o.file); g >= 0 {
				lacks[g].names = min(lacks[g].names, i)
			}
		}
	}
	end := d.end(journal)
	who = fits{true, true, true}
	// an entry made at or after the call reach is on the disk, so all that
	// were made at once before it are
	reach := max(d.prev[end], d.sure)
	var open []grown
	files = list(d.treeAt(end).names, d.files)
	for i := range files {
		s := &files[i]
		f := d.files[s.num]
		a := f.attrAt(end)
		s.mode, s.xattr = a.mode, a.xattr
		s.later = f.marked || f.wrote >= 0 && f.wrote < end // each change enters its time into the journal
		if s.folder || s.target != "" {
			continue
		}
		ls := f.lengths(end)
		k := len(ls) - 1
		if k > 0 {
			k = pick.length(f, ls)
		}
		for _, l := range f.lens { // also what couldn't be there yet
			if l.at > ls[k].at || l.at == ls[k].at && l.size > ls[k].size {
				miss(f.num, l.at)
				break
			}
		}
		s.size = ls[k].size
		s.pages = make([]*page, pages(s.size))
		cut := false
		for _, l := range f.lens {
			cut = cut || l.cut
		}
		if k > 0 {
			reach = max(reach, ls[k].at)
		}
		g := grown{f: f, size: s.size, by: ls[k].at, vs: map[int]int{}}
		for n := range s.pages {
			if !cut && len(f.vers[n]) == 0 {
				if n < len(f.synced) {
					s.pages[n] = f.synced[n]
				}
				continue
			}
			vs := f.versions(n, end)
			j := len(vs) - 1
			if j > 0 {
				j = pick.page(f, n, vs)
			}
			p := vs[j].p
			if t, ok := pick.(tearer); ok && j > 0 && p != nil && vs[j-1].p != nil {
				if k, first, yes := t.tear(f, n); yes {
					j-- // the newer one isn't there: only parts of it
					p = tornPage(vs[j].p, p, k, first)
				}
			}
			for _, v := range f.vers[n] {
				if v.at > vs[j].at && v.at > f.freed(n, end) {
					miss(f.num, v.at)
					break
				}
			}
			s.pages[n] = p
			g.vs[n] = vs[j].at
			if vs[0].p == nil && j > 0 {
				reach = max(reach, vs[1].at) // the entry for its block
			}
			if k > 0 && n == len(s.pages)-1 && (j == 0 || vs[j].at < f.before(n, ls[0].at)) {
				who.xfs = false // the write that brought the length has arrived, and it left after the last truncation
			}
		}
		if len(f.lens) > 0 {
			open = append(open, g)
		}
	}
	for _, g := range open {
		who.ext4 = who.ext4 && g.ext4(end, reach)
		who.folios = who.folios && g.folios(end, reach, d.at)
	}
	return files, lacks, who
}

// ext4 reports whether ext4 without large folios can leave the file like this
// when it also left entries that were made at or after the call reach.
func (g *grown) ext4(end, reach int) bool {
	ok, l := g.atOnce(end, reach)
	return ok && l == nil
}

// folios is the same for ext4 with large folios, when the power goes after now
// calls.
func (g *grown) folios(end, reach, now int) bool {
	f := g.f
	last := int(g.size/pageSize) - 1 // the page in front of the length
	middle := slices.ContainsFunc(f.lens, func(l length) bool { return l.at == g.by && l.size > g.size })
	if at := g.vs[last]; middle && at < g.by && (at >= 0 || g.placed(last)) {
		// The length is one in the middle of a write, noted when the page was
		// written out, and the page is still there as it was before. No later
		// truncation of it was made, for that waits until the page has arrived.
		for _, l := range f.lens {
			if l.cut && l.at > g.by && l.at < now && l.size < g.size {
				return false
			}
		}
	}
	ok, l := g.atOnce(end, reach)
	if !ok || l == nil {
		return ok
	}
	last++
	if l.size <= int64(last+1)*pageSize {
		return false
	}
	// the growth went out of the last page: it was noted when that was written
	// out next, and if that is what the disk has, before it was changed again
	at := g.vs[last]
	after := f.after(last, at)
	return at < l.at || after < 0 || after > reach
}

// placed: page n had its place on the disk at the last sync.
func (g *grown) placed(n int) bool { return n < len(g.f.synced) && g.f.synced[n] != nil }

// atOnce looks at what ext4 notes at once: the end of a write into a page that
// has its place on the disk. It answers false when the file can't be like this
// whatever the kernel, and otherwise the growth that is missing, if it should
// have been noted.
func (g *grown) atOnce(end, reach int) (ok bool, missing *length) {
	f := g.f
	from, least := -1, int64(len(f.synced))*pageSize
	for _, l := range f.lens {
		if !l.cut || l.at >= end {
			continue
		}
		// a truncation that is on the disk: the zeroed rest was waited for,
		// if the page wasn't given back after all
		if n := int(l.size / pageSize); l.size%pageSize != 0 && reach > l.at && f.freed(n, end) < l.at {
			at, ok := g.vs[n]
			if ok && at < f.before(n, l.at) && (at >= 0 || l.size < least && g.placed(n)) {
				return false, nil
			}
		}
		from, least = l.at, min(least, l.size)
	}
	last := int(g.size / pageSize)
	if g.size%pageSize == 0 {
		return true, nil // full pages only: the next length comes with a new page
	}
	// from when the page has its place, lengths within it are noted at once
	noted := g.placed(last) && int64(last)*pageSize < least
	if at, ok := g.vs[last]; ok && at >= 0 {
		noted = true
	}
	for i, l := range f.lens {
		switch {
		case l.at <= from:
		case l.cut:
			return true, nil
		case l.size == g.size:
			noted = true // a write brought this length, so the page had its place then
		case l.size > g.size: // the first growth that is missing
			if !noted || l.at >= reach {
				return true, nil
			}
			return true, &f.lens[i]
		}
	}
	return true, nil
}

// before is the call that gave page n what it held right after the call at.
func (f *file) before(n, at int) int {
	last := -1
	for _, v := range f.vers[n] {
		if v.at <= at {
			last = v.at
		}
	}
	return last
}

// after is the first call that changed page n after the call at; -1: none.
func (f *file) after(n, at int) int {
	for _, v := range f.vers[n] {
		if v.at > at {
			return v.at
		}
	}
	return -1
}

// list is the files of a tree by path, a folder before what is in it.
func list(names map[place]int, files map[int]*file) []stateFile {
	in := map[int][]place{}
	for p := range names {
		in[p.dir] = append(in[p.dir], p)
	}
	var out []stateFile
	var walk func(dir int, path string)
	walk = func(dir int, path string) {
		ps := in[dir]
		slices.SortFunc(ps, func(a, b place) int { return cmp.Compare(a.name, b.name) })
		for _, p := range ps {
			f := files[names[p]]
			out = append(out, stateFile{path: path + p.name, num: f.num, folder: f.folder, target: f.target})
			if f.folder {
				walk(f.num, path+p.name+"/")
			}
		}
	}
	walk(0, "")
	return out
}

// key tells states with other content apart.
func key(files []stateFile) [16]byte {
	h := fnv.New128a()
	var b [8]byte
	num := func(v uint64) { binary.LittleEndian.PutUint64(b[:], v); h.Write(b[:]) }
	text := func(s string) { num(uint64(len(s))); h.Write([]byte(s)) }
	names := map[int]int{} // a file with two names isn't two files
	for i := range files {
		f := &files[i]
		if _, ok := names[f.num]; !ok {
			names[f.num] = i
		}
		text(f.path)
		text(f.target)
		num(uint64(names[f.num]))
		num(uint64(f.mode))
		for _, k := range slices.Sorted(maps.Keys(f.xattr)) {
			text(k)
			text(f.xattr[k])
		}
		num(uint64(f.size)<<1 | 1)
		if f.later {
			num(1)
		}
		for _, p := range f.pages {
			if p == nil {
				num(0)
			} else {
				num(p.sum)
			}
		}
	}
	return [16]byte(h.Sum(nil))
}
