package main

// Which states are made of a recording. At each moment between two calls: all
// that wasn't synced is there; nothing of it is; one thing of it is missing;
// one thing of it is there alone; one file is all old or all new; and random
// mixtures. "Thing" is a page, a file's length, or the end of the journal of
// names. Where that is too many a fixed share is taken of each kind, spread
// evenly over the recording, so the rare kinds aren't drowned by a thousand
// pages of one large transaction.

import (
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"slices"
	"strings"
)

type newest struct{}

func (newest) page(_ *file, _ int, vs []version) int { return len(vs) - 1 }
func (newest) length(_ *file, ls []length) int       { return len(ls) - 1 }

type oldest struct{}

func (oldest) page(*file, int, []version) int { return 0 }
func (oldest) length(*file, []length) int     { return 0 }

// but is all as base says, except one page (or the length: page -1) of one
// file, which is version to; -1: the newest.
type but struct {
	base         picker
	file, pg, to int
}

func (b but) page(f *file, n int, vs []version) int {
	if f.num != b.file || n != b.pg {
		return b.base.page(f, n, vs)
	}
	if b.to < 0 {
		return len(vs) - 1
	}
	return min(b.to, len(vs)-1)
}

func (b but) length(f *file, ls []length) int {
	if f.num != b.file || b.pg != -1 {
		return b.base.length(f, ls)
	}
	if b.to < 0 {
		return len(ls) - 1
	}
	return min(b.to, len(ls)-1)
}

// apart is all as base says, except all of one file, which is as other says.
type apart struct {
	base, other picker
	file        int
}

func (a apart) page(f *file, n int, vs []version) int {
	if f.num == a.file {
		return a.other.page(f, n, vs)
	}
	return a.base.page(f, n, vs)
}

func (a apart) length(f *file, ls []length) int {
	if f.num == a.file {
		return a.other.length(f, ls)
	}
	return a.base.length(f, ls)
}

// part is everything new, but of one page only some sectors.
type part struct {
	but
	sectors int
	first   bool
}

func (p part) tear(f *file, n int) (int, bool, bool) {
	return p.sectors, p.first, f.num == p.file && n == p.pg
}

// mixed takes the newest with the chance p, otherwise any.
type mixed struct {
	rnd *rand.Rand
	p   float64
}

func (m mixed) pick(n int) int {
	if m.rnd.Float64() < m.p {
		return n - 1
	}
	return m.rnd.IntN(n)
}

func (m mixed) page(_ *file, _ int, vs []version) int { return m.pick(len(vs)) }
func (m mixed) length(_ *file, ls []length) int       { return m.pick(len(ls)) }

// span is the contents a database may have, as numbers of its bounds.
type span struct {
	Lo, Hi int
}

// state is one thing that may be on the disk after the power went.
type state struct {
	files       []stateFile
	first, last int    // the moments at which it may have gone
	allow       []span // for each database
	safe        []int  // and the last of its bounds that no power cut could have taken
	how         string
	kind        string // of the cut: class.kind
	half        bool   // a write was cut in the middle: only a kill of the program does that to it
}

// class groups the cuts that are alike.
type class struct {
	kind, part, where, during string
}

// one is a cut that can be made: a class and how to make it.
type one struct {
	class
	journal int
	pick    picker
	how     func() string
	half    int // so many bytes of the call that comes next were done
}

// cutter makes the states of a recording.
type cutter struct {
	r      *recording
	roles  map[int]role
	mixes  int // random mixtures at each moment
	seed   uint64
	later  bool // what was recorded happened some time after what was there before
	states map[[16]byte]*state
	order  [][16]byte
}

// role is what a file of the ciphertext folder is.
type role struct {
	db   int    // -1: no database's
	part string // database, journal, log, shm, volume, program, other
	name string
}

func (r *recording) rolesOf() map[int]role {
	paths := map[int]string{0: ""} // of the folders
	roles := map[int]role{0: {-1, "folder", "/"}}
	for _, l := range [][]op{r.base, r.ops} {
		for i := range l {
			o := &l[i]
			dir, name := o.dir, o.name
			switch o.kind {
			case opCreate, opMkdir, opSymlink:
			case opRename:
				dir, name = o.dir2, o.name2
			default:
				continue
			}
			p := paths[dir] + name
			if o.kind == opMkdir || roles[o.file].part == "folder" {
				paths[o.file] = p + "/"
				roles[o.file] = role{-1, "folder", p}
				continue
			}
			if _, ok := roles[o.file]; ok && r.plain[p] == "" {
				continue
			}
			roles[o.file] = r.roleOf(p, name)
		}
	}
	return roles
}

func (r *recording) roleOf(path, name string) role {
	plain, ok := r.plain[path]
	switch {
	case ok:
		for i, d := range r.dbs {
			for suffix, part := range map[string]string{"": "database", "-journal": "journal", "-wal": "log", "-shm": "shm"} {
				if plain == d.path+suffix {
					return role{i, part, plain}
				}
			}
		}
		return role{-1, "other", plain}
	case strings.HasPrefix(name, "gocryptfs.conf"), name == "gocryptfs.diriv", strings.HasPrefix(name, "gocryptfs.longname."):
		return role{-1, "volume", name}
	case strings.HasPrefix(name, "gocryptfs."):
		return role{-1, "program", name}
	}
	return role{-1, "other", name}
}

// group is the database that a file counts for when it is asked what a state
// lacks. The shm file doesn't: SQLite never relies on it.
func (c *cutter) group(num int) int {
	if r := c.roles[num]; r.part != "shm" {
		return r.db
	}
	return -1
}

// during is the step of the workload that a moment falls into.
func (r *recording) during(at int) string {
	for i := len(r.stmts) - 1; i >= 0; i-- {
		if s := &r.stmts[i]; s.begin < at {
			return s.what
		}
	}
	return "start"
}

// say is a sentence that is only put together when somebody asks for it.
func say(format string, args ...any) func() string {
	return func() string { return fmt.Sprintf(format, args...) }
}

// ways lists the cuts at the moment d stands at. same: nothing changed since
// the moment before that anybody would see, so only what comes next can differ.
func (c *cutter) ways(d *disk, same bool, yield func(one)) {
	if !same {
		c.powerCuts(d, yield)
	}
	c.halfWrites(d, yield)
}

func (c *cutter) powerCuts(d *disk, yield func(one)) {
	during := c.r.during(d.at)
	yield(one{class: class{"all there", "", "", during}, journal: d.at, pick: newest{}, how: say("all of it is there")})
	yield(one{class: class{"nothing there", "", "", during}, journal: d.journal, pick: oldest{}, how: say("nothing of what wasn't synced is there")})
	points := []int{d.at}
	for i := d.journal; i < d.at; i++ {
		o := &d.ops[i]
		if o.names() || o.kind == opSetSize || o.kind == opAttr || o.kind == opXattr || o.kind == opTime {
			points = append(points, i)
			what := fmt.Sprintf("the journal of names ends before call %d (%v of %s)", i, o.kind, c.roles[o.file].name)
			yield(one{class: class{"names cut", c.roles[o.file].part, "new", during}, journal: i, pick: newest{}, how: say("%s, all else is there", what)})
			yield(one{class: class{"names cut", c.roles[o.file].part, "old", during}, journal: i, pick: oldest{}, how: say("%s, nothing else is there", what)})
		}
	}
	if len(points) > 1 {
		yield(one{class: class{"nothing there", "", "names", during}, journal: d.at, pick: oldest{}, how: say("the names are there, nothing else of what wasn't synced is")})
	}
	nums := make([]int, 0, len(d.files))
	for n, f := range d.files {
		if len(f.vers) > 0 || len(f.lens) > 0 {
			nums = append(nums, n)
		}
	}
	slices.Sort(nums)
	for _, num := range nums {
		f := d.files[num]
		role := c.roles[num]
		if len(nums) > 1 {
			yield(one{class: class{"file old", role.part, "", during}, journal: d.at, pick: apart{newest{}, oldest{}, num}, how: say("all is there but what was written to %s", role.name)})
			yield(one{class: class{"file new", role.part, "", during}, journal: d.at, pick: apart{oldest{}, newest{}, num}, how: say("nothing is there but what was written to %s", role.name)})
		}
		if ls := f.lengths(d.at); len(ls) > 1 {
			for i := range ls[:len(ls)-1] {
				where := "between"
				if i == 0 {
					where = "old"
				}
				yield(one{class: class{"length old", role.part, where, during}, journal: d.at, pick: but{newest{}, num, -1, i}, how: say("all is there but the length of %s, which is %d and not %d", role.name, ls[i].size, ls[len(ls)-1].size)})
			}
			yield(one{class: class{"length new", role.part, "", during}, journal: d.at, pick: but{oldest{}, num, -1, -1}, how: say("nothing is there but the length of %s", role.name)})
		}
		open := f.open()
		for i, n := range open {
			vs := f.versions(n, d.at)
			where := "middle"
			switch {
			case n == 0:
				where = "first page"
			case i == 0:
				where = "first of them"
			case i == len(open)-1:
				where = "last of them"
			}
			if n < len(f.synced) {
				where += ", synced before"
			}
			for j := range vs[:len(vs)-1] {
				kind := "page old"
				if j > 0 {
					kind = "page between"
				}
				yield(one{class: class{kind, role.part, where, during}, journal: d.at, pick: but{newest{}, num, n, j}, how: say("all is there but page %d of %s, which is version %d of %d", n, role.name, j, len(vs)-1)})
			}
			if last := len(vs) - 1; last > 0 && vs[last].p != nil && vs[last-1].p != nil {
				k := 1 + (d.at+n)%(pageSize/sector-1) // some place, the same each time
				first := (d.at+n)%2 == 0
				which := map[bool]string{true: "first", false: "last"}[first]
				if !first {
					k = pageSize/sector - k
				}
				yield(one{class: class{"page torn", role.part, where, during}, journal: d.at, pick: part{but{newest{}, num, n, -1}, k, first}, how: say("all is there but page %d of %s, of which only the %s sectors arrived (%d)", n, role.name, which, map[bool]int{true: k, false: pageSize/sector - k}[first])})
			}
			if len(vs) > 1 {
				yield(one{class: class{"page new", role.part, where, during}, journal: d.at, pick: but{oldest{}, num, n, -1}, how: say("nothing is there but page %d of %s", n, role.name)})
			}
		}
	}
	if len(nums) > 0 {
		for i := range c.mixes {
			seed := uint64(d.at)<<8 | uint64(i)
			rnd := rand.New(rand.NewPCG(c.seed, seed))
			p := []float64{0, 0.5, 0.9}[i%3]
			journal := d.at
			if len(points) > 1 && i%2 == 1 {
				journal = points[rnd.IntN(len(points))]
			}
			yield(one{class: class{"mixture", "", "", during}, journal: journal, pick: mixed{rnd, p}, how: say("a random mixture (%d)", i)})
		}
	}
}

// halfWrites are the ways to stop the next call, if it is a write, after some
// of its pages.
func (c *cutter) halfWrites(d *disk, yield func(one)) {
	if d.at < len(d.ops) && d.ops[d.at].kind == opWrite {
		o := &d.ops[d.at]
		role := c.roles[o.file]
		var ends []int // the ends of pages within it
		for end := (o.off/pageSize + 1) * pageSize; end < o.off+int64(len(o.data)); end += pageSize {
			ends = append(ends, int(end-o.off))
		}
		for i, n := range ends {
			where := "middle"
			if i == 0 {
				where = "first"
			} else if i == len(ends)-1 {
				where = "last"
			}
			yield(one{class: class{"write cut", role.part, where, c.r.during(d.at + 1)}, journal: d.at, pick: newest{}, half: n, how: say("the next write, %d bytes at %d of %s, was stopped after %d", len(o.data), o.off, role.name, n)})
		}
	}
}

// walk goes through the recording and calls at for each moment. same: see ways.
func (c *cutter) walk(at func(d *disk, same bool)) {
	d := newDisk(c.r.base, c.r.ops)
	rests := c.r.rests
	from := 0
	if len(rests) > 0 {
		from = rests[0]
	}
	for i := 0; ; i++ {
		for len(rests) > 0 && rests[0] == i {
			d.rest()
			rests = rests[1:]
		}
		if i >= from {
			at(d, i > from && d.ops[i-1].kind == opAlloc) // what a fallocate changes nobody sees
		}
		if i == len(c.r.ops) {
			return
		}
		d.step()
	}
}

// make makes the states, no more than about most.
func (c *cutter) make(most int) []*state {
	counts := map[class]int{}
	c.walk(func(d *disk, same bool) {
		c.ways(d, same, func(w one) { counts[w.class]++ })
	})
	quota := share(counts, most)
	seen := map[class]int{}
	c.states = map[[16]byte]*state{}
	c.walk(func(d *disk, same bool) {
		c.ways(d, same, func(w one) {
			i, n, q := seen[w.class], counts[w.class], quota[w.class]
			seen[w.class]++
			if (i+1)*q/n != i*q/n { // q of n, evenly spread
				c.add(d, w)
			}
		})
	})
	out := make([]*state, 0, len(c.order))
	for _, k := range c.order {
		out = append(out, c.states[k])
	}
	return out
}

// share deals most out over the classes: each gets the same, and what one
// doesn't need goes to the others.
func share(counts map[class]int, most int) map[class]int {
	cs := make([]class, 0, len(counts))
	for c := range counts {
		cs = append(cs, c)
	}
	slices.SortFunc(cs, func(a, b class) int {
		if counts[a] != counts[b] {
			return counts[a] - counts[b]
		}
		return strings.Compare(fmt.Sprint(a), fmt.Sprint(b))
	})
	quota := map[class]int{}
	for i, c := range cs {
		q := min(counts[c], max(1, most/(len(cs)-i)))
		quota[c] = q
		most = max(0, most-q)
	}
	return quota
}

// add makes a state. One that another cut left as well is kept once, and must
// then be right for both.
func (c *cutter) add(d *disk, w one) {
	if w.half > 0 {
		o := d.ops[d.at]
		o.data = o.data[:w.half]
		d = d.with(o)
		w.journal = d.at
	}
	files, lacks, who := d.build(w.journal, w.pick, len(c.r.dbs), c.group)
	if who.nobody() {
		return // each file by itself can be so, but not all of them at once
	}
	for i := range files {
		files[i].later = files[i].later && c.later
	}
	s := &state{files: files, first: d.at, last: d.at, kind: w.kind, half: w.half > 0}
	if s.half {
		s.first, s.last = d.at-1, d.at-1
	}
	for i := range c.r.dbs {
		s.allow = append(s.allow, c.r.allowed(i, s.first, lacks[i], c.synced(d.ops, d.at, i)))
		cut := lacks[i]
		cut.all = -1 // also where everything is there, as after a kill
		s.safe = append(s.safe, c.r.allowed(i, s.first, cut, c.answered(d, i)).Lo)
	}
	next := "the end"
	if s.first < len(c.r.ops) {
		o := &c.r.ops[s.first]
		next = fmt.Sprintf("%v of %s", o.kind, c.roles[o.file].name)
	}
	s.how = fmt.Sprintf("in %q, before call %d (%s): %s", w.during, s.first, next, w.how())
	if !s.half {
		s.how += fmt.Sprintf(" (left by %v)", who)
	}
	k := key(files)
	old := c.states[k]
	if old == nil {
		c.states[k] = s
		c.order = append(c.order, k)
		return
	}
	old.first, old.last = min(old.first, s.first), max(old.last, s.last)
	for i := range old.allow {
		old.safe[i] = max(old.safe[i], s.safe[i])
		old.allow[i].Lo = max(old.allow[i].Lo, s.allow[i].Lo)
		old.allow[i].Hi = min(old.allow[i].Hi, s.allow[i].Hi)
	}
}

// with is the disk after one more call o, which wasn't recorded. d stays as it is.
func (d *disk) with(o op) *disk {
	e := *d
	e.files = make(map[int]*file, len(d.files))
	for n, f := range d.files {
		if n == o.file {
			g := *f
			g.now, g.lens = slices.Clone(f.now), slices.Clone(f.lens)
			g.vers = make(map[int][]version, len(f.vers))
			for p, vs := range f.vers {
				g.vers[p] = slices.Clone(vs)
			}
			f = &g
		}
		e.files[n] = f
	}
	e.ops = append(slices.Clone(d.ops[:d.at]), o)
	e.next = append(slices.Clone(d.next[:d.at]), d.at+1, d.at+1)
	e.prev = append(slices.Clone(d.prev[:d.at+1]), d.prev[d.at])
	for i := range e.next {
		e.next[i] = min(e.next[i], d.at+1)
	}
	e.step()
	return &e
}

// synced is the last completed sync of the log of database i before call at.
func (c *cutter) synced(ops []op, at, i int) int {
	for at--; at >= 0; at-- {
		switch o := &ops[at]; o.kind {
		case opSync:
			if r := c.roles[o.file]; r.db == i && r.part == "log" {
				return at
			}
		case opSyncAll:
			return at
		}
	}
	return -1
}

// answered is the last sync of the log of database i that was answered too: what
// the program does right after it, in a file of its own, belongs to it.
func (c *cutter) answered(d *disk, i int) int {
	own := func(n int) bool { return c.roles[d.ops[n].file].part == "program" || d.ops[n].kind == opSyncDir }
	at := c.synced(d.ops, d.at, i)
	busy := at >= 0 && d.at < len(d.ops) && own(d.at)
	for n := at + 1; busy && n < d.at; n++ {
		busy = own(n)
	}
	if busy {
		return c.synced(d.ops, at, i)
	}
	return at
}

// allowed says what database i may hold after a cut at the moment at, in a
// state that lacks l. A transaction that was told as done must be there
// unless SQLite itself promises less: with NORMAL and a log it is only sure
// against a power cut when the log was synced, but against a kill at once.
// One whose commit began may be there or not.
func (r *recording) allowed(i, at int, l lack, logSynced int) span {
	var s span
	for n, b := range r.dbs[i].bounds {
		if n == 0 {
			continue
		}
		if b.begin < at {
			s.Hi = n
		}
		if b.end > at {
			continue
		}
		if b.sure == atOnce ||
			b.sure == withNames && l.names >= b.end ||
			b.sure == atCheckpoint && (logSynced >= b.end || l.all >= at) {
			s.Lo = n
		}
	}
	return s
}

// seedOf is a number that is always the same for a name.
func seedOf(name string) uint64 {
	h := fnv.New64a()
	h.Write([]byte(name))
	return h.Sum64()
}
