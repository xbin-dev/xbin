package tilehist

// ring.go — a tile's buckets (D384): three rings aligned to the wall clock,
// bucket index = unix / step, one slot an index modulo the ring's length. A
// slot holding another index is stale: the bucket it would be was never
// written, and reads as absent or as zero by whether xbind was observing
// then (view.go). A sample or a count goes to the current bucket of all
// three rings at once — no cascade from the fine ring to the coarse ones.

import "time"

// Range is one of the three views of a tile's history.
type Range struct {
	Name string
	Step int64 // seconds a bucket
	N    int   // buckets
}

// Ranges: 1h of 10 s buckets (memory only), 24h of 5 min, 30d of 2 h.
var Ranges = [3]Range{{"1h", 10, 360}, {"24h", 300, 288}, {"30d", 7200, 360}}

// RangeIndex is the index in Ranges of the range called name.
func RangeIndex(name string) (int, bool) {
	for i, r := range Ranges {
		if r.Name == name {
			return i, true
		}
	}
	return 0, false
}

// bucket is one step of one ring. cpu is in cores (1.0 = one core),
// memory in bytes; n counts the samples cpu and memory were summed over.
type bucket struct {
	idx      int64 // the bucket index: unix / step; 0 = never written
	n        uint32
	cpuSum   float32
	cpuMax   float32
	memSum   uint64
	memMax   uint64
	procsMax uint32
	ioR, ioW uint64
	netTx    uint64
	netRx    uint64
	req, err uint32
	durUs    uint64 // request durations, summed, microseconds
	activeMs uint32 // time any backend of the tile ran, milliseconds
	wakes    uint32
}

// empty reports a bucket with nothing in it.
func (b *bucket) empty() bool {
	return b.n == 0 && b.ioR == 0 && b.ioW == 0 && b.netTx == 0 && b.netRx == 0 && b.req == 0 &&
		b.err == 0 && b.durUs == 0 && b.activeMs == 0 && b.wakes == 0 && b.procsMax == 0
}

// add folds o's numbers into b (a loaded file's bucket into memory's).
func (b *bucket) add(o *bucket) {
	b.n += o.n
	b.cpuSum += o.cpuSum
	b.cpuMax = max(b.cpuMax, o.cpuMax)
	b.memSum += o.memSum
	b.memMax = max(b.memMax, o.memMax)
	b.procsMax = max(b.procsMax, o.procsMax)
	b.ioR += o.ioR
	b.ioW += o.ioW
	b.netTx += o.netTx
	b.netRx += o.netRx
	b.req += o.req
	b.err += o.err
	b.durUs += o.durUs
	b.activeMs += o.activeMs
	b.wakes += o.wakes
}

// ring is one range's buckets.
type ring struct {
	step int64
	b    []bucket
}

func newRing(r Range) ring { return ring{step: r.Step, b: make([]bucket, r.N)} }

// at is the bucket of index idx, emptied first when its slot holds another.
func (r *ring) at(idx int64) *bucket {
	b := &r.b[int(idx%int64(len(r.b)))]
	if b.idx != idx {
		*b = bucket{idx: idx}
	}
	return b
}

// get is the bucket of index idx if its slot holds it.
func (r *ring) get(idx int64) (*bucket, bool) {
	if idx <= 0 {
		return nil, false
	}
	b := &r.b[int(idx%int64(len(r.b)))]
	return b, b.idx == idx
}

// rings are a tile's three, Ranges' order.
type rings [3]ring

func newRings() rings {
	return rings{newRing(Ranges[0]), newRing(Ranges[1]), newRing(Ranges[2])}
}

// each calls f with the bucket of unix second t in every ring.
func (rs *rings) each(t int64, f func(b *bucket)) {
	for i := range rs {
		f(rs[i].at(t / rs[i].step))
	}
}

// unixOf is t in whole unix seconds.
func unixOf(t time.Time) int64 { return t.Unix() }
