package tilehist

// persist.go — what of a tile's history outlives xbind (D384): the 24h and
// 30d rings, the marks and the last request in .xbin/hist/<CompKey>.bin;
// the edge table and when xbind was observing in .xbin/hist/edges.bin.
// A versioned binary of varints, a CRC-32 at its end, written atomically
// (same-dir temp, fsync, rename) by one timer at most every FlushEvery and
// only for what changed since, and once more at Close. A file is read the
// first time it is needed — a read of the tile's history, or its next
// write, which merges memory's buckets onto the file's — never at boot,
// never by listing the directory. A file of an unknown version, a damaged
// or truncated one, is an empty history, logged once.

import (
	"encoding/binary"
	"errors"
	"hash/crc32"
	"math"
	"os"
	"sort"
	"sync"
	"time"
)

const (
	tileMagic  = "XBTH"
	edgesMagic = "XBTE"
	version    = 1
)

// interval is a span xbind was observing (unix seconds).
type interval struct{ from, to int64 }

// maxIntervals bounds the observed spans kept (a restart a day for a year
// and more).
const maxIntervals = 512

type diskState struct {
	mu          sync.Mutex // one flush at a time; guards the fields below
	edgesLoaded bool
	uptime      []interval // before this xbind's start, oldest first
	stopMu      sync.Mutex // a leaf lock: armFlush runs under a tile's
	flushStop   func() bool
}

// armFlush arms the flush timer if it isn't.
func (s *Store) armFlush() {
	if s.root == "" || s.flushArmed.Load() || s.closed.Load() {
		return
	}
	if !s.flushArmed.CompareAndSwap(false, true) {
		return
	}
	stop := s.clock.AfterFunc(FlushEvery, func() {
		s.flushArmed.Store(false)
		s.Flush()
	})
	s.disk.stopMu.Lock()
	s.disk.flushStop = stop
	s.disk.stopMu.Unlock()
}

// Flush writes every tile whose history changed since its last write, and
// edges.bin when the edge table changed or a tile was written (which keeps
// its span of observation current). The timer calls it.
//
// Close flushes too, so this xbind's span of observation ends at its
// shutdown — but a run that changed nothing writes nothing: a boot and a
// stop leave the workspace as they found it, and that idle span reads
// absent.
func (s *Store) Flush() {
	if s.root == "" {
		return
	}
	s.disk.mu.Lock()
	defer s.disk.mu.Unlock()
	s.flushHighs() // the server's own (highs.go)
	s.mu.RLock()
	tiles := make([]*tile, 0, len(s.tiles))
	for _, t := range s.tiles {
		tiles = append(tiles, t)
	}
	s.mu.RUnlock()
	wrote := false
	for _, t := range tiles {
		t.mu.Lock()
		dirty := t.dirty
		t.mu.Unlock()
		if !dirty {
			continue
		}
		wrote = true
		s.loadTile(t)
		t.mu.Lock()
		s.accrue(t, s.clock.Now())
		data := encodeTile(t)
		t.dirty = false
		t.mu.Unlock()
		if err := s.write(s.tileFile(t.path), data); err != nil {
			s.logOnce(s.tileFile(t.path)+"#write", "tile history: writing", "err", err)
			t.mu.Lock()
			t.dirty = true
			t.mu.Unlock()
		}
	}
	s.edges.mu.Lock()
	edgesDirty := s.edges.dirty
	s.edges.mu.Unlock()
	if !wrote && !edgesDirty {
		return
	}
	s.loadEdgesLocked()
	s.edges.mu.Lock()
	data := s.encodeEdgesLocked()
	s.edges.dirty = false
	s.edges.mu.Unlock()
	if err := s.write(s.edgesFile(), data); err != nil {
		s.logOnce(s.edgesFile()+"#write", "tile history: writing the edges", "err", err)
		s.edges.mu.Lock()
		s.edges.dirty = true
		s.edges.mu.Unlock()
	}
}

// Close ends the tick and the timer and writes what changed (xbind's
// shutdown, after the backends stopped and their marks were made).
func (s *Store) Close() {
	if s == nil || !s.closed.CompareAndSwap(false, true) {
		return
	}
	s.samp.mu.Lock()
	if s.samp.stop != nil {
		s.samp.stop()
	}
	s.samp.armed = false
	onTick := s.samp.onTick
	s.samp.mu.Unlock()
	s.disk.stopMu.Lock()
	if s.disk.flushStop != nil {
		s.disk.flushStop()
	}
	s.disk.stopMu.Unlock()
	if onTick != nil {
		onTick(s.clock.Now(), Snapshot{}) // what it has counted since the last tick
	}
	s.Flush()
}

// loadTile merges t's file into memory the first time t is needed.
func (s *Store) loadTile(t *tile) {
	t.mu.Lock()
	done := t.loaded || s.root == ""
	t.loaded = true
	t.mu.Unlock()
	if done {
		return
	}
	path := s.tileFile(t.path)
	data, err := s.read(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			s.logOnce(path, "tile history: unreadable, starting empty", "err", err)
		}
		return
	}
	ft, err := decodeTile(data)
	if err != nil {
		s.logOnce(path, "tile history: damaged or of another version, starting empty", "err", err)
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for i := 1; i < 3; i++ {
		for _, b := range ft.r[i].b {
			if b.idx == 0 {
				continue
			}
			slot := &t.r[i].b[int(b.idx%int64(len(t.r[i].b)))]
			switch {
			case slot.idx == b.idx:
				slot.add(&b)
			case slot.idx < b.idx:
				*slot = b
			}
		}
	}
	marks := append(append([]MarkRec(nil), ft.marks...), t.marks...)
	if len(marks) > MaxMarks {
		marks = marks[len(marks)-MaxMarks:]
	}
	t.marks = marks
	t.lastReq = max(t.lastReq, ft.lastReq)
}

// loadEdges merges edges.bin into memory the first time it is needed.
func (s *Store) loadEdges() {
	s.disk.mu.Lock()
	defer s.disk.mu.Unlock()
	s.loadEdgesLocked()
}

func (s *Store) loadEdgesLocked() {
	if s.disk.edgesLoaded || s.root == "" {
		s.disk.edgesLoaded = true
		return
	}
	s.disk.edgesLoaded = true
	path := s.edgesFile()
	data, err := s.read(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			s.logOnce(path, "tile history: unreadable edges, starting empty", "err", err)
		}
		return
	}
	up, edges, err := decodeEdges(data)
	if err != nil {
		s.logOnce(path, "tile history: damaged or of another version edges, starting empty", "err", err)
		return
	}
	s.disk.uptime = up
	s.edges.mu.Lock()
	for k, e := range edges {
		s.edges.mergeLocked(k, e)
	}
	s.edges.mu.Unlock()
}

// observed is every span xbind was observing, this one last (up to now).
func (s *Store) observed(now time.Time) []interval {
	s.loadEdges()
	s.disk.mu.Lock()
	defer s.disk.mu.Unlock()
	out := append([]interval(nil), s.disk.uptime...)
	return append(out, interval{s.bootAt.Unix(), now.Unix()})
}

// ---- encoding ----

type enc struct{ b []byte }

func (e *enc) u(v uint64)  { e.b = binary.AppendUvarint(e.b, v) }
func (e *enc) i(v int64)   { e.b = binary.AppendVarint(e.b, v) }
func (e *enc) s(v string)  { e.u(uint64(len(v))); e.b = append(e.b, v...) }
func (e *enc) f(v float32) { e.u(uint64(math.Round(float64(v) * 1000))) } // milli-units

func (e *enc) seal() []byte {
	return binary.LittleEndian.AppendUint32(e.b, crc32.ChecksumIEEE(e.b))
}

var errDamaged = errors.New("damaged")

type dec struct {
	b   []byte
	err error
}

func (d *dec) u() uint64 {
	if d.err != nil {
		return 0
	}
	v, n := binary.Uvarint(d.b)
	if n <= 0 {
		d.err = errDamaged
		return 0
	}
	d.b = d.b[n:]
	return v
}

func (d *dec) i() int64 {
	if d.err != nil {
		return 0
	}
	v, n := binary.Varint(d.b)
	if n <= 0 {
		d.err = errDamaged
		return 0
	}
	d.b = d.b[n:]
	return v
}

func (d *dec) s() string {
	n := d.u()
	if d.err != nil || n > uint64(len(d.b)) || n > 4096 {
		d.err = errDamaged
		return ""
	}
	v := string(d.b[:n])
	d.b = d.b[n:]
	return v
}

func (d *dec) f() float32 { return float32(float64(d.u()) / 1000) }

// open checks magic, version and checksum, and returns the body's reader.
func open(data []byte, magic string) (*dec, error) {
	if len(data) < len(magic)+1+4 || string(data[:len(magic)]) != magic {
		return nil, errDamaged
	}
	if data[len(magic)] != version {
		return nil, errors.New("unknown version")
	}
	body, sum := data[:len(data)-4], binary.LittleEndian.Uint32(data[len(data)-4:])
	if crc32.ChecksumIEEE(body) != sum {
		return nil, errDamaged
	}
	return &dec{b: body[len(magic)+1:]}, nil
}

// field bits of a bucket on disk: only fields that aren't zero are written.
const (
	fN = 1 << iota
	fCPUSum
	fCPUMax
	fMemSum
	fMemMax
	fProcs
	fIOR
	fIOW
	fTx
	fRx
	fReq
	fErr
	fDur
	fActive
	fWakes
)

func encodeBucket(e *enc, b *bucket) {
	var m uint64
	set := func(bit uint64, nz bool) {
		if nz {
			m |= bit
		}
	}
	set(fN, b.n != 0)
	set(fCPUSum, b.cpuSum != 0)
	set(fCPUMax, b.cpuMax != 0)
	set(fMemSum, b.memSum != 0)
	set(fMemMax, b.memMax != 0)
	set(fProcs, b.procsMax != 0)
	set(fIOR, b.ioR != 0)
	set(fIOW, b.ioW != 0)
	set(fTx, b.netTx != 0)
	set(fRx, b.netRx != 0)
	set(fReq, b.req != 0)
	set(fErr, b.err != 0)
	set(fDur, b.durUs >= 50)       // kept in 100 µs
	set(fActive, b.activeMs >= 50) // kept in 100 ms
	set(fWakes, b.wakes != 0)
	e.u(m)
	for _, f := range []struct {
		bit uint64
		v   uint64
	}{{fN, uint64(b.n)}, {fMemSum, b.memSum}, {fMemMax, b.memMax}, {fProcs, uint64(b.procsMax)},
		{fIOR, b.ioR}, {fIOW, b.ioW}, {fTx, b.netTx}, {fRx, b.netRx}, {fReq, uint64(b.req)}, {fErr, uint64(b.err)},
		{fDur, (b.durUs + 50) / 100}, {fActive, (uint64(b.activeMs) + 50) / 100}, {fWakes, uint64(b.wakes)}} {
		if m&f.bit != 0 {
			e.u(f.v)
		}
	}
	if m&fCPUSum != 0 {
		e.f(b.cpuSum)
	}
	if m&fCPUMax != 0 {
		e.f(b.cpuMax)
	}
}

func decodeBucket(d *dec, b *bucket) {
	m := d.u()
	get := func(bit uint64) uint64 {
		if m&bit != 0 {
			return d.u()
		}
		return 0
	}
	b.n = uint32(get(fN))
	b.memSum, b.memMax, b.procsMax = get(fMemSum), get(fMemMax), uint32(get(fProcs))
	b.ioR, b.ioW, b.netTx, b.netRx = get(fIOR), get(fIOW), get(fTx), get(fRx)
	b.req, b.err, b.durUs = uint32(get(fReq)), uint32(get(fErr)), get(fDur)*100
	b.activeMs, b.wakes = uint32(get(fActive)*100), uint32(get(fWakes))
	if m&fCPUSum != 0 {
		b.cpuSum = d.f()
	}
	if m&fCPUMax != 0 {
		b.cpuMax = d.f()
	}
}

// sortedBuckets is a ring's written buckets, oldest first.
func sortedBuckets(r *ring) []*bucket {
	var out []*bucket
	for i := range r.b {
		if b := &r.b[i]; b.idx != 0 && !b.empty() {
			out = append(out, b)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].idx < out[j].idx })
	return out
}

func encodeRing(e *enc, r *ring) {
	bs := sortedBuckets(r)
	e.u(uint64(len(bs)))
	var prev int64
	for _, b := range bs {
		e.i(b.idx - prev)
		prev = b.idx
		encodeBucket(e, b)
	}
}

func decodeRing(d *dec, r *ring) {
	n := d.u()
	if n > uint64(len(r.b)) {
		d.err = errDamaged
		return
	}
	var idx int64
	for range n {
		idx += d.i()
		var b bucket
		decodeBucket(d, &b)
		if d.err != nil || idx <= 0 {
			d.err = errDamaged
			return
		}
		b.idx = idx
		*r.at(idx) = b
	}
}

var markKinds = []string{KindStart, KindStop, KindWake}
var markCauses = []string{CauseRequest, CauseCron, CauseBus, CauseAlwaysOn, CauseDeploy, CauseReload, CauseRetry,
	CauseTerminal, CauseManual, CauseIdle, CauseCrash, CauseOOM, CauseStop}

func indexOf(list []string, v string) uint64 {
	for i, x := range list {
		if x == v {
			return uint64(i)
		}
	}
	return uint64(len(list))
}

func at(list []string, i uint64) (string, bool) {
	if i >= uint64(len(list)) {
		return "", false
	}
	return list[i], true
}

// encodeTile is t's file (t.mu held): the 24h and 30d rings, the marks and
// the last request.
func encodeTile(t *tile) []byte {
	e := &enc{b: append([]byte(tileMagic), version)}
	e.i(t.lastReq)
	encodeRing(e, &t.r[1])
	encodeRing(e, &t.r[2])
	// the callers marks name, each once, then the marks by index (0: none)
	var bys []string
	byIdx := map[string]uint64{}
	for _, m := range t.marks {
		if _, ok := byIdx[m.By]; !ok && m.By != "" {
			bys = append(bys, m.By)
			byIdx[m.By] = uint64(len(bys))
		}
	}
	e.u(uint64(len(bys)))
	for _, by := range bys {
		e.s(by)
	}
	e.u(uint64(len(t.marks)))
	var prev int64
	for _, m := range t.marks {
		e.i(m.T - prev)
		prev = m.T
		e.u(indexOf(markKinds, m.Kind))
		e.u(indexOf(markCauses, m.Cause))
		e.u(byIdx[m.By])
	}
	return e.seal()
}

func decodeTile(data []byte) (*tile, error) {
	d, err := open(data, tileMagic)
	if err != nil {
		return nil, err
	}
	t := &tile{r: newRings()}
	t.lastReq = d.i()
	decodeRing(d, &t.r[1])
	decodeRing(d, &t.r[2])
	nb := d.u()
	if nb > MaxMarks {
		return nil, errDamaged
	}
	bys := []string{""}
	for range nb {
		bys = append(bys, d.s())
	}
	n := d.u()
	if n > MaxMarks {
		return nil, errDamaged
	}
	var ts int64
	for range n {
		ts += d.i()
		k, ok1 := at(markKinds, d.u())
		c, ok2 := at(markCauses, d.u())
		by, ok3 := at(bys, d.u())
		if d.err != nil || !ok1 || !ok2 || !ok3 {
			return nil, errDamaged
		}
		t.marks = append(t.marks, MarkRec{T: ts, Kind: k, Cause: c, By: by})
	}
	if d.err != nil || len(d.b) != 0 {
		return nil, errDamaged
	}
	return t, nil
}

// encodeEdgesLocked is edges.bin (edges.mu held): the observed spans, this
// one up to now included, then every edge.
func (s *Store) encodeEdgesLocked() []byte {
	e := &enc{b: append([]byte(edgesMagic), version)}
	up := append(append([]interval(nil), s.disk.uptime...), interval{s.bootAt.Unix(), s.clock.Now().Unix()})
	if len(up) > maxIntervals {
		up = up[len(up)-maxIntervals:]
	}
	e.u(uint64(len(up)))
	for _, iv := range up {
		e.i(iv.from)
		e.i(iv.to - iv.from)
	}
	keys := make([]edgeKey, 0, len(s.edges.m))
	for k := range s.edges.m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return lessKey(keys[i], keys[j]) })
	e.u(uint64(len(keys)))
	for _, k := range keys {
		ed := s.edges.m[k]
		e.s(k.from)
		e.s(k.to)
		e.u(uint64(k.kind))
		e.i(ed.last)
		for _, r := range ed.rings() {
			var bs []ebucket
			for _, b := range r {
				if b.idx != 0 && !b.zero() {
					bs = append(bs, b)
				}
			}
			sort.Slice(bs, func(i, j int) bool { return bs[i].idx < bs[j].idx })
			e.u(uint64(len(bs)))
			for _, b := range bs {
				e.i(b.idx)
				e.u(uint64(b.req))
				e.u(uint64(b.err))
				e.u(uint64(b.conns))
				e.u(uint64(b.denied))
				e.u(b.bytes)
			}
		}
	}
	return e.seal()
}

func decodeEdges(data []byte) ([]interval, map[edgeKey]*edge, error) {
	d, err := open(data, edgesMagic)
	if err != nil {
		return nil, nil, err
	}
	n := d.u()
	if n > maxIntervals {
		return nil, nil, errDamaged
	}
	var up []interval
	for range n {
		from := d.i()
		up = append(up, interval{from, from + d.i()})
	}
	n = d.u()
	if n > MaxEdges {
		return nil, nil, errDamaged
	}
	edges := map[edgeKey]*edge{}
	for range n {
		k := edgeKey{from: d.s(), to: d.s()}
		k.kind = uint8(d.u())
		ed := &edge{last: d.i()}
		for _, r := range ed.rings() {
			m := d.u()
			if m > uint64(len(r)) {
				return nil, nil, errDamaged
			}
			for range m {
				idx := d.i()
				c := edgeCounts{req: uint32(d.u()), err: uint32(d.u()), conns: uint32(d.u()), denied: uint32(d.u()), bytes: d.u()}
				if idx <= 0 {
					return nil, nil, errDamaged
				}
				r[int(idx%int64(len(r)))] = ebucket{idx: idx, edgeCounts: c}
			}
		}
		if d.err != nil || k.from == "" || k.to == "" || (k.kind != kindAPI && k.kind != kindEgress) {
			return nil, nil, errDamaged
		}
		edges[k] = ed
	}
	if d.err != nil || len(d.b) != 0 {
		return nil, nil, errDamaged
	}
	return up, edges, nil
}
