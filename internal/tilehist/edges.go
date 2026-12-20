package tilehist

// edges.go — the edge table (D385): who calls whom, and whose network goes
// through whom. One bounded table of MaxEdges edges, the least recently
// seen dropped for a new one; each edge counts in three coarse rings (12 ×
// 5 min, 24 × 1 h, 30 × 1 d), so a range's numbers are the sum of its
// ring's buckets inside it.

import (
	"sort"
	"sync"
)

// MaxEdges bounds the table.
const MaxEdges = 4096

const (
	kindAPI    uint8 = 1 // a request the proxy forwarded
	kindEgress uint8 = 2 // network through a provider tile, or the tile's own relay
)

func kindName(k uint8) string {
	if k == kindEgress {
		return "egress"
	}
	return "api"
}

// edgeRanges are the coarse rings, Ranges' order: the 1h range sums 5 min
// buckets, 24h hourly ones, 30d daily ones.
var edgeRanges = [3]Range{{"1h", 300, 12}, {"24h", 3600, 24}, {"30d", 86400, 30}}

type edgeKey struct {
	from, to string
	kind     uint8
}

// edgeCounts are what one bucket of an edge holds.
type edgeCounts struct {
	req, err      uint32
	conns, denied uint32
	bytes         uint64
}

func (c *edgeCounts) add(o edgeCounts) {
	c.req += o.req
	c.err += o.err
	c.conns += o.conns
	c.denied += o.denied
	c.bytes += o.bytes
}

func (c edgeCounts) zero() bool { return c == edgeCounts{} }

type ebucket struct {
	idx int64
	edgeCounts
}

type edge struct {
	last int64 // unix seconds it was last seen
	r5m  [12]ebucket
	r1h  [24]ebucket
	r1d  [30]ebucket
}

// rings are the edge's three as slices, edgeRanges' order.
func (e *edge) rings() [3][]ebucket { return [3][]ebucket{e.r5m[:], e.r1h[:], e.r1d[:]} }

func (e *edge) addAt(sec int64, c edgeCounts) {
	for i, r := range e.rings() {
		idx := sec / edgeRanges[i].Step
		b := &r[int(idx%int64(len(r)))]
		if b.idx != idx {
			*b = ebucket{idx: idx}
		}
		b.add(c)
	}
	e.last = max(e.last, sec)
}

// sum is the edge's numbers in range ri up to now: its ring's buckets
// inside the range's last span.
func (e *edge) sum(ri int, now int64) edgeCounts {
	var out edgeCounts
	r, er := e.rings()[ri], edgeRanges[ri]
	cur := now / er.Step
	for i := range r {
		if b := &r[i]; b.idx > cur-int64(len(r)) && b.idx <= cur {
			out.add(b.edgeCounts)
		}
	}
	return out
}

type edgeTable struct {
	mu    sync.Mutex
	m     map[edgeKey]*edge
	dirty bool
	max   int // MaxEdges; tests lower it
}

func (t *edgeTable) init() {
	t.m = map[edgeKey]*edge{}
	t.max = MaxEdges
}

// add counts c on edge k at sec, making the edge (and, at the bound,
// dropping the least recently seen one) when it is new.
func (t *edgeTable) add(k edgeKey, sec int64, c edgeCounts) {
	if k.from == "" || k.to == "" {
		return
	}
	t.mu.Lock()
	e := t.m[k]
	if e == nil {
		e = t.makeLocked(k)
	}
	e.addAt(sec, c)
	t.dirty = true
	t.mu.Unlock()
}

// makeLocked makes edge k, evicting the least recently seen one at the bound.
func (t *edgeTable) makeLocked(k edgeKey) *edge {
	if len(t.m) >= t.max {
		var oldK edgeKey
		var old *edge
		for ek, e := range t.m {
			if old == nil || e.last < old.last || e.last == old.last && lessKey(ek, oldK) {
				oldK, old = ek, e
			}
		}
		delete(t.m, oldK)
	}
	e := &edge{}
	t.m[k] = e
	return e
}

func lessKey(a, b edgeKey) bool {
	if a.from != b.from {
		return a.from < b.from
	}
	if a.to != b.to {
		return a.to < b.to
	}
	return a.kind < b.kind
}

// merge folds edge e read from the file into the table: a bucket memory
// also holds adds up; the bound applies as for a new edge.
func (t *edgeTable) mergeLocked(k edgeKey, e *edge) {
	cur := t.m[k]
	if cur == nil {
		if len(t.m) >= t.max {
			return // memory's edges are newer than the file's
		}
		t.m[k] = e
		return
	}
	for i, r := range e.rings() {
		mr := cur.rings()[i]
		for _, b := range r {
			if b.idx == 0 {
				continue
			}
			slot := &mr[int(b.idx%int64(len(mr)))]
			switch {
			case slot.idx == b.idx:
				slot.add(b.edgeCounts)
			case slot.idx < b.idx:
				*slot = b
			}
		}
	}
	cur.last = max(cur.last, e.last)
}

// forget drops every edge to or from tile; it reports whether one went.
func (t *edgeTable) forget(tile string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := len(t.m)
	for k := range t.m {
		if k.from == tile || k.to == tile {
			delete(t.m, k)
		}
	}
	if len(t.m) != n {
		t.dirty = true
		return true
	}
	return false
}

// PeerRow is one peer of a tile in a range (GET /tiles/runtime/peers).
// Egress rows count connections, denied ones and bytes; req and err are 0.
type PeerRow struct {
	Peer   string `json:"peer"`
	Name   string `json:"name,omitempty"`
	Hidden bool   `json:"hidden,omitempty"`
	Kind   string `json:"kind"`
	Req    int64  `json:"req"`
	Err    int64  `json:"err"`
	Bytes  *int64 `json:"bytes,omitempty"`
	Conns  *int64 `json:"conns,omitempty"`
	Denied *int64 `json:"denied,omitempty"`
	Last   int64  `json:"last"`
}

// TopPeers is how many peers a list names before the rest is one "other".
const TopPeers = 10

// peers is tile's in and out edges in range ri, the TopPeers largest of
// each, then one row "other" for the rest.
func (t *edgeTable) peers(tile string, ri int, now int64) (in, out []PeerRow) {
	t.mu.Lock()
	for k, e := range t.m {
		if k.to != tile && k.from != tile {
			continue
		}
		c := e.sum(ri, now)
		if c.zero() {
			continue
		}
		if k.to == tile {
			in = append(in, rowOf(k.from, k.kind, c, e.last))
		}
		if k.from == tile {
			out = append(out, rowOf(k.to, k.kind, c, e.last))
		}
	}
	t.mu.Unlock()
	return topRows(in), topRows(out)
}

func rowOf(peer string, kind uint8, c edgeCounts, last int64) PeerRow {
	r := PeerRow{Peer: peer, Kind: kindName(kind), Last: last}
	if kind == kindEgress {
		r.Conns, r.Bytes = num(int64(c.conns)), num(int64(c.bytes))
		if peer == PeerInternet {
			r.Denied = num(int64(c.denied))
		}
		return r
	}
	r.Req, r.Err = int64(c.req), int64(c.err)
	if c.bytes > 0 {
		r.Bytes = num(int64(c.bytes))
	}
	return r
}

func num(v int64) *int64 { return &v }

func val(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

// weight orders rows: requests and connections first, then bytes.
func weight(r PeerRow) (int64, int64) { return r.Req + val(r.Conns), val(r.Bytes) }

// topRows sorts rows, largest first, and folds all past TopPeers into one
// row "other" (its kind that of the rows it holds, "api" when mixed).
func topRows(rows []PeerRow) []PeerRow {
	sort.Slice(rows, func(i, j int) bool {
		a1, a2 := weight(rows[i])
		b1, b2 := weight(rows[j])
		if a1 != b1 {
			return a1 > b1
		}
		if a2 != b2 {
			return a2 > b2
		}
		if rows[i].Peer != rows[j].Peer {
			return rows[i].Peer < rows[j].Peer
		}
		return rows[i].Kind < rows[j].Kind
	})
	if len(rows) <= TopPeers {
		return rows
	}
	o := PeerRow{Peer: PeerOther, Kind: rows[TopPeers].Kind}
	for _, r := range rows[TopPeers:] {
		if r.Kind != o.Kind {
			o.Kind = "api"
		}
		o.Req += r.Req
		o.Err += r.Err
		if r.Bytes != nil {
			o.Bytes = num(val(o.Bytes) + *r.Bytes)
		}
		if r.Conns != nil {
			o.Conns = num(val(o.Conns) + *r.Conns)
		}
		if r.Denied != nil {
			o.Denied = num(val(o.Denied) + *r.Denied)
		}
		o.Last = max(o.Last, r.Last)
	}
	return append(rows[:TopPeers:TopPeers], o)
}
