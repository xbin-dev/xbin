package main

// The model in disk.go says at once what may be on the disk. Here is the same
// question answered the long way round: two small file systems that do what
// ext4 and xfs do, step by step (a page cache, blocks, a log of transactions,
// writing back in the background at random moments), are cut off at random.
// What they leave must be what the model lists, no less and no more.

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// miniFS is a file system in memory. A block is a page; its content is a short
// string, "" for zeros.
type miniFS struct {
	xfs    bool
	folios bool // ext4 since Linux 6.16; neither: ext4 before
	rnd    *rand.Rand
	eager  map[[3]int]float64 // how soon a page is written, and arrives
	aim    map[[2]int]int     // file and page -> the call whose content the disk shall end with; nil: no aim
	calls  int                // the call that is being made
	past   int                // so many are finished

	// the disk
	blocks map[int]string // what is in each block
	log    []func(m *meta)
	logged int // so many of the log's entries are on the disk

	// memory
	files     map[int]*miniFile
	busy      []*miniIO // pages on their way to the disk
	waits     []miniWait
	one       [][2]int    // from and to: these entries of the log go to the disk together
	last      map[int]int // file or folder -> log entries up to its last one
	nextBlock int
	done      bool // all calls were made
}

// meta is the metadata as the log leaves it.
type meta struct {
	names map[place]int
	size  map[int]int
	block map[int]map[int]int  // file -> page -> block
	raw   map[int]map[int]bool // allocated, but not written yet: reads as zeros
}

// miniWait is a page that must be on the disk, as it was or newer, before the
// log goes past an entry.
type miniWait struct {
	at, num, n, writes int
	f                  *miniFile
}

// miniIO is a page on its way: it holds what the page held when it left.
type miniIO struct {
	num, n int
	landed bool // the data is on the disk, but nobody was told
	late   bool // nor will anybody be, before somebody waits for it
	writes int
	by     int // the call that made what it holds
	f      *miniFile
	data   string
}

type miniFile struct {
	size, diskSize int
	page           map[int][pageCells]byte
	dirty          map[int]bool
	writes         map[int]int // how often a page was changed
	by             map[int]int // the last call that did
	there          map[int]int // the newest change of it that is on the disk
	block          map[int]int
	raw            map[int]bool
}

// pageCells is the size of a page here: lengths count in cells.
const pageCells = 2

func newMini(kind string, rnd *rand.Rand) *miniFS {
	fs := &miniFS{xfs: kind == "xfs", folios: kind == "ext4 with folios", rnd: rnd, eager: map[[3]int]float64{}, blocks: map[int]string{}, files: map[int]*miniFile{}, last: map[int]int{}, nextBlock: 1}
	return fs
}

func (fs *miniFS) enter(who []int, f func(m *meta)) {
	fs.log = append(fs.log, f)
	for _, w := range who {
		fs.last[w] = len(fs.log)
	}
}

func (fs *miniFS) do(o miniOp) {
	f := fs.files[o.file]
	switch o.kind {
	case opCreate:
		fs.files[o.file] = &miniFile{page: map[int][pageCells]byte{}, dirty: map[int]bool{}, writes: map[int]int{}, by: map[int]int{}, there: map[int]int{}, block: map[int]int{}, raw: map[int]bool{}}
		fs.enter([]int{o.file, 0}, func(m *meta) {
			m.names[place{0, o.name}] = o.file
			m.block[o.file], m.raw[o.file] = map[int]int{}, map[int]bool{}
		})
	case opUnlink:
		fs.enter([]int{o.file, 0}, func(m *meta) { delete(m.names, place{0, o.name}) })
	case opRename:
		fs.enter([]int{o.file, 0}, func(m *meta) {
			delete(m.names, place{0, o.name})
			m.names[place{0, o.name2}] = o.file
		})
	case opWrite:
		for at := o.off; at < o.off+o.n; at++ { // page by page, as the kernel copies
			n := at / pageCells
			p := f.page[n]
			p[at%pageCells] = o.c
			f.page[n] = p
			f.dirty[n] = true
			f.writes[n]++
			f.by[n] = fs.calls
			if end := at + 1; (end%pageCells == 0 || end == o.off+o.n) && end > f.size {
				f.size = end
				// ext4 notes the length at once when the page has its place already;
				// with large folios it looks only at where the write ends
				if !fs.xfs && f.block[n] != 0 && (!fs.folios || end == o.off+o.n) {
					f.diskSize = end
					fs.enter([]int{o.file}, func(m *meta) { m.size[o.file] = end })
				}
			}
		}
	case opSetSize:
		fs.cut(o.file, f, o.off)
	case opSync:
		for n := range pageCount(f.size) {
			if f.dirty[n] {
				for i := fs.under(o.file, n); i >= 0; i = fs.under(o.file, n) {
					fs.arrive(i)
				}
				fs.start(o.file, f, n)
			}
		}
		for i := fs.under(o.file, -1); i >= 0; i = fs.under(o.file, -1) {
			fs.arrive(i)
		}
		fs.logged = max(fs.logged, fs.last[o.file])
	case opSyncDir:
		fs.logged = max(fs.logged, fs.last[0])
	}
}

func pageCount(size int) int { return (size + pageCells - 1) / pageCells }

func (fs *miniFS) cut(num int, f *miniFile, size int) {
	for i := fs.under(num, -1); i >= 0; i = fs.under(num, -1) {
		fs.arrive(i) // a truncation waits for what is under way
	}
	last := size / pageCells
	// ext4 mustn't drop a page that the log waits for: it is written now, or
	// this truncation goes to the disk together with the one that waits
	// (jbd2_journal_begin_ordered_truncate)
	together := -1
	for _, w := range fs.waits {
		if w.f == f && w.n >= pageCount(size) && f.there[w.n] < w.writes && f.block[w.n] != 0 {
			if fs.rnd.IntN(2) == 0 {
				if f.dirty[w.n] {
					fs.start(num, f, w.n)
					fs.arrive(len(fs.busy) - 1)
				}
			} else if together < 0 {
				together = w.at
			}
		}
	}
	if size < f.size {
		for n := range f.page {
			if n >= pageCount(size) {
				delete(f.page, n)
				delete(f.dirty, n)
			}
		}
		if in := size % pageCells; in != 0 {
			p := f.page[last]
			for i := in; i < pageCells; i++ {
				p[i] = 0
			}
			f.page[last] = p
			f.dirty[last] = true
			f.writes[last]++
			f.by[last] = fs.calls
		}
	}
	shrunk := size < f.size
	f.size, f.diskSize = size, size
	freed := []int{}
	for n := range f.block {
		if n >= pageCount(size) {
			freed = append(freed, n)
			delete(f.block, n)
			delete(f.raw, n)
		}
	}
	if !fs.xfs {
		// ext4: the length first; the blocks when the zeroed rest is there
		fs.enter([]int{num}, func(m *meta) { m.size[num] = size })
		fs.pause()
		if shrunk && size%pageCells != 0 && f.block[last] != 0 {
			fs.waits = append(fs.waits, miniWait{at: len(fs.log), num: num, n: last, f: f, writes: f.writes[last]})
		}
	}
	fs.enter([]int{num}, func(m *meta) {
		m.size[num] = size
		for _, n := range freed {
			delete(m.block[num], n)
			delete(m.raw[num], n)
		}
	})
	if together >= 0 {
		fs.one = append(fs.one, [2]int{together, len(fs.log)})
	}
}

// start sends a dirty page to the disk; it arrives later (arrive), and any
// number of them may be under way.
func (fs *miniFS) start(num int, f *miniFile, n int) {
	p := f.page[n]
	delete(f.dirty, n)
	io := &miniIO{num: num, n: n, f: f, data: string(p[:]), writes: f.writes[n], by: f.by[n]}
	fs.busy = append(fs.busy, io)
	if f.block[n] == 0 {
		b := fs.nextBlock
		fs.nextBlock++
		f.block[n], f.raw[n] = b, true
		fs.enter([]int{num}, func(m *meta) { m.block[num][n], m.raw[num][n] = b, true })
	}
	if !fs.xfs {
		fs.grow(io) // ext4: the length goes into the log before the data is there
	}
}

// grow notes the file's length up to the end of the page: the length it has
// at this moment, which xfs looks up when the write arrives (xfs_new_eof).
func (fs *miniFS) grow(io *miniIO) {
	if end := min(io.f.size, (io.n+1)*pageCells); end > io.f.diskSize {
		io.f.diskSize = end
		num := io.num
		fs.enter([]int{num}, func(m *meta) { m.size[num] = end })
	}
}

// land: the data of a write under way is on the disk. The file system hears of
// it later.
func (fs *miniFS) land(io *miniIO) {
	io.landed = true
	fs.blocks[io.f.block[io.n]] = io.data
	io.f.there[io.n] = io.writes
}

// arrive is the end of number i of the writes under way: the data is there,
// and the log is told.
func (fs *miniFS) arrive(i int) {
	io := fs.busy[i]
	fs.busy = slices.Delete(fs.busy, i, i+1)
	fs.land(io)
	fs.pause()
	if io.f.raw[io.n] {
		delete(io.f.raw, io.n)
		num, n := io.num, io.n
		fs.enter([]int{num}, func(m *meta) { delete(m.raw[num], n) })
	}
	if fs.xfs {
		fs.grow(io) // xfs: the length after the data
	}
}

// under reports whether a page of a file is under way; n < 0: any page.
func (fs *miniFS) under(num, n int) int {
	return slices.IndexFunc(fs.busy, func(io *miniIO) bool { return io.num == num && (n < 0 || io.n == n) })
}

type powerCut struct{}

// pause is a moment inside a call, or between two, at which the power may go.
func (fs *miniFS) pause() {
	if fs.rnd.IntN(12) == 0 {
		panic(powerCut{})
	}
}

// background is what the kernel does by itself between two calls. How eager
// it is with a page is drawn once for a run, so that in some runs a page is
// written at every chance and in others never, or never arrives. With an aim,
// what is newer than it wants of a page is left alone, or never arrives.
func (fs *miniFS) background() {
	eager := func(what, num, n, by int) bool {
		k := [3]int{what, num, n}
		if fs.aim != nil {
			if by > fs.aim[[2]int{num, n}] {
				return what == 0 && fs.rnd.IntN(6) == 0
			}
			return fs.rnd.IntN(2) == 0
		}
		if _, ok := fs.eager[k]; !ok {
			fs.eager[k] = []float64{0, 0.3, 0.6, 1}[fs.rnd.IntN(4)]
		}
		return fs.rnd.Float64() < fs.eager[k]
	}
	for range 2 {
		var can []miniIO
		for num, f := range fs.files {
			for n := range f.dirty {
				if fs.under(num, n) < 0 {
					can = append(can, miniIO{num: num, n: n, f: f})
				}
			}
		}
		slices.SortFunc(can, func(a, b miniIO) int { return (a.num-b.num)*100 + a.n - b.n })
		fs.rnd.Shuffle(len(can), func(i, j int) { can[i], can[j] = can[j], can[i] })
		for _, io := range can {
			if eager(0, io.num, io.n, io.f.by[io.n]) {
				fs.start(io.num, io.f, io.n)
			}
		}
		for i := 0; i < len(fs.busy); {
			switch io := fs.busy[i]; {
			case io.late || !eager(1, io.num, io.n, io.by):
				i++
			case !io.landed && fs.rnd.IntN(2) == 0:
				fs.land(io)
				io.late = fs.rnd.IntN(2) == 0
				i++
			default:
				fs.arrive(i)
			}
		}
	}
}

// left is what is found after the power came back: the log is replayed, as
// far as it had come. It moves by itself all the time, so that is anywhere
// after what somebody waited for.
func (fs *miniFS) left() string {
	fs.logged += fs.rnd.IntN(len(fs.log) - fs.logged + 1)
	for range fs.one {
		for _, o := range fs.one {
			if o[0] < fs.logged && fs.logged < o[1] {
				fs.logged = o[1]
			}
		}
	}
	for _, w := range fs.waits {
		if fs.logged > w.at && w.f.there[w.n] < w.writes && w.f.block[w.n] != 0 {
			p := w.f.page[w.n]
			fs.blocks[w.f.block[w.n]] = string(p[:])
		}
	}
	m := &meta{names: map[place]int{}, size: map[int]int{}, block: map[int]map[int]int{}, raw: map[int]map[int]bool{}}
	for _, f := range fs.log[:fs.logged] {
		f(m)
	}
	var out []string
	for p, num := range m.names {
		var s []byte
		for n := range pageCount(m.size[num]) {
			c := "\x00\x00"
			if b := m.block[num][n]; b != 0 && !m.raw[num][n] && fs.blocks[b] != "" {
				c = fs.blocks[b]
			}
			s = append(s, c...)
		}
		out = append(out, show(p.name, s[:min(len(s), m.size[num])]))
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

func show(name string, b []byte) string {
	return name + "=" + strings.ReplaceAll(string(b), "\x00", ".")
}

// miniOp is a call; offsets and lengths count in cells.
type miniOp struct {
	kind        opKind
	file        int
	name, name2 string
	off, n      int
	c           byte
}

func (o miniOp) String() string {
	return fmt.Sprintf("%v %d %s%s off %d n %d %c", o.kind, o.file, o.name, o.name2, o.off, o.n, max(o.c, '-'))
}

// real is the same call for the model, where a cell is half a page.
func (o miniOp) real() op {
	const cell = pageSize / pageCells
	r := op{kind: o.kind, file: o.file, name: o.name, name2: o.name2}
	switch o.kind {
	case opWrite:
		r.off, r.data = int64(o.off*cell), []byte(strings.Repeat(string(o.c), o.n*cell))
	case opSetSize:
		r.size = int64(o.off * cell)
	}
	return r
}

var miniKinds = []string{"ext4", "ext4 with folios", "xfs"}

// everyState lists all that the model allows at the moment d stands at, for
// each kind of file system, each with the calls that made its pages.
func everyState(t *testing.T, d *disk) map[string]map[string]map[[2]int]int {
	all := map[string]map[string]map[[2]int]int{}
	for _, k := range miniKinds {
		all[k] = map[string]map[[2]int]int{}
	}
	for journal := d.journal; journal <= d.at; journal++ {
		// count through all choices like the digits of a number, the last one
		// first: how many there are later depends on the ones before
		var digits []int
		for {
			pick := &counter{digits: digits, by: map[[2]int]int{}}
			files, _, who := d.build(journal, pick, 0, nobody)
			var out []string
			for i := range files {
				b := files[i].bytes(nil)
				var s []byte
				for at := 0; at < len(b); at += pageSize / pageCells {
					s = append(s, b[at])
				}
				out = append(out, show(files[i].path, s))
			}
			slices.Sort(out)
			for i, can := range []bool{who.ext4, who.folios, who.xfs} {
				if can {
					all[miniKinds[i]][strings.Join(out, " ")] = pick.by
				}
			}
			digits = pick.digits
			for len(digits) > 0 && digits[len(digits)-1]+1 >= pick.sizes[len(digits)-1] {
				digits = digits[:len(digits)-1]
			}
			if len(digits) == 0 {
				break
			}
			digits[len(digits)-1]++
			if len(all["ext4"]) > 200000 {
				t.Fatal("too many states")
			}
		}
	}
	return all
}

// counter picks by digits, and learns how many choices there are at each.
type counter struct {
	digits, sizes []int
	i             int
	by            map[[2]int]int // file and page -> the call that made the version picked
}

func (c *counter) next(n int) int {
	if c.i == len(c.digits) {
		c.digits = append(c.digits, 0)
	}
	c.sizes = append(c.sizes, n)
	c.i++
	return min(c.digits[c.i-1], n-1)
}
func (c *counter) page(f *file, n int, vs []version) int {
	i := c.next(len(vs))
	c.by[[2]int{f.num, n}] = vs[i].at
	return i
}

// aimOf turns the calls that made a state's pages into what a miniature can
// aim at: what was synced is whatever was there at the file's last sync.
func aimOf(by map[[2]int]int, calls []miniOp) map[[2]int]int {
	aim := map[[2]int]int{}
	for i, o := range calls {
		if o.kind == opSync {
			for n := range 8 {
				aim[[2]int{o.file, n}] = i
			}
		}
	}
	for k, at := range by {
		if _, ok := aim[k]; !ok || at >= 0 {
			aim[k] = at
		}
	}
	return aim
}
func (c *counter) length(_ *file, ls []length) int { return c.next(len(ls)) }

// scenario makes up a short row of calls that hang together.
func scenario(rnd *rand.Rand) []miniOp {
	type state struct {
		num, size int
		name      string
	}
	var files []*state
	var ops []miniOp
	next, c := 1, byte('a')
	for len(ops) < 7 {
		if len(files) == 0 || (len(files) < 2 && rnd.IntN(5) == 0) {
			f := &state{num: next, name: fmt.Sprintf("f%d", next)}
			next++
			files = append(files, f)
			ops = append(ops, miniOp{kind: opCreate, file: f.num, name: f.name})
			continue
		}
		i := rnd.IntN(len(files))
		f := files[i]
		switch rnd.IntN(10) {
		case 0:
			ops = append(ops, miniOp{kind: opUnlink, file: f.num, name: f.name})
			files = slices.Delete(files, i, i+1)
		case 1:
			to := f.name + "r"
			ops = append(ops, miniOp{kind: opRename, file: f.num, name: f.name, name2: to})
			f.name = to
		case 2:
			if f.size == 0 {
				continue
			}
			f.size = rnd.IntN(f.size)
			ops = append(ops, miniOp{kind: opSetSize, file: f.num, off: f.size})
		case 3, 4:
			ops = append(ops, miniOp{kind: opSync, file: f.num})
		case 5:
			ops = append(ops, miniOp{kind: opSyncDir})
		default:
			off := rnd.IntN(f.size + 1)
			n := 1 + rnd.IntN(3)
			ops = append(ops, miniOp{kind: opWrite, file: f.num, off: off, n: n, c: c})
			c++
			f.size = max(f.size, off+n)
		}
	}
	return ops
}

// TestModelAgainstMiniatures runs short rows of calls on both miniatures many
// times over, with the background's work and the cut at random. A state that
// a miniature leaves and the model doesn't know would be missed by every run
// of the judge; one that the model lists and a miniature never leaves, even
// when it is steered towards it, would be a false alarm.
func TestModelAgainstMiniatures(t *testing.T) {
	scenarios, most := 100, 200000
	if n, err := strconv.Atoi(os.Getenv("TORN_SCENARIOS")); err == nil {
		scenarios, most = n, 5000000
	}
	for i := range scenarios {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			rnd := rand.New(rand.NewPCG(7, uint64(i)))
			mini := scenario(rnd)
			var calls []op
			for _, o := range mini {
				calls = append(calls, o.real())
			}
			d := newDisk(nil, calls)
			for range calls {
				d.step()
			}
			all := everyState(t, d)
			lastSync := -1
			for i, o := range mini {
				if o.kind == opSync || o.kind == opSyncDir {
					lastSync = i
				}
			}
			for _, who := range miniKinds { // in a fixed order: the random numbers are the same each time
				may := all[who]
				seen := map[string]bool{}
				once := func(aim map[[2]int]int) {
					fs := newMini(who, rnd)
					fs.aim = aim
					fs.run(mini)
					s := fs.left()
					if !fs.done {
						// the power went earlier: shorter rows judge that. What is left
						// may be found after the last calls as well, unless one of them
						// was a sync. (A truncation waits for pages on their way. A state
						// that has neither of the two is older than it, and the judge
						// asks the same of it.)
						if _, ok := may[s]; ok && fs.past > lastSync {
							seen[s] = true
						}
						return
					}
					if _, ok := may[s]; !ok && !seen[s] {
						t.Errorf("%s leaves %q, which the model doesn't know\ncalls: %v", who, s, mini)
					}
					seen[s] = true
				}
				for range 3000 {
					once(nil)
				}
				for _, s := range slices.Sorted(maps.Keys(may)) {
					aim := aimOf(may[s], mini)
					for r := 0; !seen[s] && r < most; r++ {
						once(aim)
					}
					if !seen[s] {
						t.Errorf("for %s the model lists %q, which was never left in %d runs\ncalls: %v", who, s, most, mini)
					}
				}
			}
		})
	}
}

// run makes the calls, with background work between them, until the power goes.
func (fs *miniFS) run(calls []miniOp) {
	defer func() {
		if p := recover(); p != nil {
			if _, ok := p.(powerCut); !ok {
				panic(p)
			}
		}
	}()
	for i, o := range calls {
		fs.calls = i
		fs.do(o)
		fs.past = i + 1
		fs.done = i == len(calls)-1
		fs.background()
		if !fs.done {
			fs.pause()
		}
	}
}
