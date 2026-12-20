package tilehist

// view.go — a tile's history as GET /tiles/runtime reads it (D384), and its
// peers as GET /tiles/runtime/peers does (D385). A bucket xbind wasn't
// observing in is absent (null); one it was, in which nothing happened, is
// zeros. A bucket in which a backend ran and no sample was taken yet (the
// first seconds after a wake-up) has its use — CPU, memory, processes —
// absent too: unknown, not zero. The 1h ring is memory only, so before this xbind's start it is
// absent whatever the files say.

import (
	"math"
	"strconv"
)

// Nums is one series, a number a bucket; NaN is null on the wire.
type Nums []float64

// MarshalJSON writes NaN as null.
func (n Nums) MarshalJSON() ([]byte, error) {
	b := make([]byte, 0, 4*len(n)+2)
	b = append(b, '[')
	for i, v := range n {
		if i > 0 {
			b = append(b, ',')
		}
		if math.IsNaN(v) {
			b = append(b, "null"...)
			continue
		}
		b = strconv.AppendFloat(b, v, 'f', -1, 64)
	}
	return append(b, ']'), nil
}

// Series are a range's numbers. cpu is in cores, memory in bytes, io and
// net in bytes a bucket, durMs the bucket's request durations summed (ms:
// durMs / req is the average), active the seconds a backend ran.
type Series struct {
	CPUAvg   Nums `json:"cpuAvg"`
	CPUMax   Nums `json:"cpuMax"`
	MemAvg   Nums `json:"memAvg"`
	MemMax   Nums `json:"memMax"`
	ProcsMax Nums `json:"procsMax"`
	IORead   Nums `json:"ioRead"`
	IOWrite  Nums `json:"ioWrite"`
	NetTx    Nums `json:"netTx"`
	NetRx    Nums `json:"netRx"`
	Req      Nums `json:"req"`
	Err      Nums `json:"err"`
	DurMs    Nums `json:"durMs"`
	Active   Nums `json:"active"`
	Wakes    Nums `json:"wakes"`
}

// View is one range of a tile's history.
type View struct {
	Tile   string    `json:"tile"`
	Range  string    `json:"range"`
	Step   int64     `json:"step"`
	T0     int64     `json:"t0"`
	N      int       `json:"n"`
	Now    int64     `json:"now"`
	Since  int64     `json:"since"`
	Series Series    `json:"series"`
	Marks  []MarkRec `json:"marks"`
	// what the route's state is made of
	LastRequest int64 `json:"-"` // unix; 0 none
	RunSince    int64 `json:"-"` // unix: since when its marks say a backend runs; 0 none
	StopSince   int64 `json:"-"` // unix: its last stop mark, when none runs; 0 unknown
	Restarts    int   `json:"-"` // exits by itself (crash, OOM) in the range
}

// View reads tile's range ri (an index of Ranges) now.
func (s *Store) View(tilePath string, ri int) View {
	now := s.clock.Now()
	rg := Ranges[ri]
	obs := s.observed(now)
	if ri == 0 {
		obs = obs[len(obs)-1:] // the 1h ring is this xbind's alone
	}
	t := s.tileFor(tilePath)
	s.loadTile(t)
	cur := now.Unix() / rg.Step
	first := cur - int64(rg.N) + 1
	v := View{Tile: tilePath, Range: rg.Name, Step: rg.Step, T0: first * rg.Step, N: rg.N, Now: now.Unix(), Since: s.since(obs)}
	cols := []*Nums{&v.Series.CPUAvg, &v.Series.CPUMax, &v.Series.MemAvg, &v.Series.MemMax, &v.Series.ProcsMax,
		&v.Series.IORead, &v.Series.IOWrite, &v.Series.NetTx, &v.Series.NetRx, &v.Series.Req, &v.Series.Err,
		&v.Series.DurMs, &v.Series.Active, &v.Series.Wakes}
	for _, c := range cols {
		*c = make(Nums, rg.N)
	}
	t.mu.Lock()
	s.accrue(t, now)
	for i := range rg.N {
		idx := first + int64(i)
		b, ok := t.r[ri].get(idx)
		if !ok {
			if !overlaps(obs, idx*rg.Step, (idx+1)*rg.Step) {
				for _, c := range cols {
					(*c)[i] = math.NaN()
				}
			}
			continue // zeros
		}
		switch {
		case b.n > 0:
			v.Series.CPUAvg[i] = round(float64(b.cpuSum)/float64(b.n), 1000)
			v.Series.MemAvg[i] = math.Round(float64(b.memSum) / float64(b.n))
			v.Series.CPUMax[i] = round(float64(b.cpuMax), 1000)
			v.Series.MemMax[i] = float64(b.memMax)
			v.Series.ProcsMax[i] = float64(b.procsMax)
		case b.activeMs > 0: // it ran, and no sample was taken in this bucket yet: its use is unknown, not zero
			for _, c := range cols[:5] {
				(*c)[i] = math.NaN()
			}
		}
		v.Series.IORead[i], v.Series.IOWrite[i] = float64(b.ioR), float64(b.ioW)
		v.Series.NetTx[i], v.Series.NetRx[i] = float64(b.netTx), float64(b.netRx)
		v.Series.Req[i], v.Series.Err[i] = float64(b.req), float64(b.err)
		v.Series.DurMs[i] = round(float64(b.durUs)/1000, 10)
		v.Series.Active[i] = round(float64(b.activeMs)/1000, 10)
		v.Series.Wakes[i] = float64(b.wakes)
	}
	v.Marks = []MarkRec{}
	for _, m := range t.marks {
		if m.Kind == KindStop {
			v.StopSince = m.T
		}
		if m.T >= v.T0 {
			v.Marks = append(v.Marks, m)
			if m.Kind == KindStop && (m.Cause == CauseCrash || m.Cause == CauseOOM) {
				v.Restarts++
			}
		}
	}
	v.LastRequest = t.lastReq
	if t.runN > 0 {
		v.RunSince, v.StopSince = t.runSince.Unix(), 0
	}
	t.mu.Unlock()
	return v
}

// since is when the history begins: the first span xbind observed.
func (s *Store) since(obs []interval) int64 {
	if len(obs) == 0 {
		return s.bootAt.Unix()
	}
	return obs[0].from
}

// overlaps reports whether [from, to) meets one of the observed spans.
func overlaps(obs []interval, from, to int64) bool {
	for _, iv := range obs {
		if iv.from < to && iv.to >= from {
			return true
		}
	}
	return false
}

func round(v, by float64) float64 { return math.Round(v*by) / by }

// Peers is tile's peers in range ri: who called it, whom it called, the
// TopPeers largest of each and one "other" for the rest.
func (s *Store) Peers(tilePath string, ri int) (in, out []PeerRow) {
	s.loadEdges()
	in, out = s.edges.peers(tilePath, ri, s.clock.Now().Unix())
	if in == nil {
		in = []PeerRow{}
	}
	if out == nil {
		out = []PeerRow{}
	}
	return in, out
}
