package tilehist

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// t0 is a time on every ring's grid (a multiple of 2 h).
var t0 = time.Unix(1766253600, 0)

// rig is a store over a temporary workspace whose reads and writes are
// counted.
type rig struct {
	*Store
	clock  *fakeClock
	root   string
	mu     sync.Mutex
	reads  []string
	writes []string
}

func newRig(t *testing.T, root string, at time.Time) *rig {
	t.Helper()
	if root == "" {
		root = t.TempDir()
	}
	r := &rig{clock: newFakeClock(at), root: root}
	r.Store = New(root, r.clock)
	read, write := r.Store.read, r.Store.write
	r.Store.read = func(p string) ([]byte, error) {
		r.mu.Lock()
		r.reads = append(r.reads, filepath.Base(p))
		r.mu.Unlock()
		return read(p)
	}
	r.Store.write = func(p string, data []byte) error {
		r.mu.Lock()
		r.writes = append(r.writes, filepath.Base(p))
		r.mu.Unlock()
		return write(p, data)
	}
	return r
}

func (r *rig) counts() (reads, writes int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.reads), len(r.writes)
}

func isNull(v float64) bool { return math.IsNaN(v) }

func TestBucketsAlignedAbsentVersusZero(t *testing.T) {
	root := t.TempDir()
	a := newRig(t, root, t0)
	a.clock.Advance(5 * time.Second)
	a.Request("apps/x", PeerPeople, 200, 20*time.Millisecond, 0)
	a.clock.Advance(10 * time.Minute) // xbind runs for 10 min 5 s
	a.Close()

	// down for an hour, then up again
	b := newRig(t, root, t0.Add(10*time.Minute+5*time.Second+time.Hour))
	b.clock.Advance(4 * time.Minute)
	b.Request("apps/x", PeerPeople, 503, 40*time.Millisecond, 0)
	v := b.View("apps/x", 1) // 24h, 5 min buckets
	at := func(sec int64) int { return int((sec - v.T0) / v.Step) }
	i0 := at(t0.Unix())
	if v.Series.Req[i0] != 1 || v.Series.Err[i0] != 0 || v.Series.DurMs[i0] != 20 {
		t.Fatalf("the first xbind's bucket: req %v err %v dur %v", v.Series.Req[i0], v.Series.Err[i0], v.Series.DurMs[i0])
	}
	if got := v.Series.Req[i0+1]; got != 0 || isNull(got) {
		t.Fatalf("observed and idle: want 0, got %v", got)
	}
	if !isNull(v.Series.Req[i0+3]) || !isNull(v.Series.CPUAvg[i0+5]) {
		t.Fatalf("while xbind was down: want null, got %v %v", v.Series.Req[i0+3], v.Series.CPUAvg[i0+5])
	}
	if !isNull(v.Series.Req[i0-1]) {
		t.Fatalf("before any history: want null, got %v", v.Series.Req[i0-1])
	}
	last := v.N - 1
	if v.Series.Req[last] != 1 || v.Series.Err[last] != 1 {
		t.Fatalf("this xbind's bucket: req %v err %v", v.Series.Req[last], v.Series.Err[last])
	}
	if v.Since != t0.Unix() {
		t.Fatalf("since: want %d (the first span), got %d", t0.Unix(), v.Since)
	}
	// the 1h ring is memory only: the first xbind's buckets are absent
	h := b.View("apps/x", 0)
	if !isNull(h.Series.Req[0]) || h.Series.Req[h.N-1] != 1 {
		t.Fatalf("1h: before this start null, then this xbind's: %v … %v", h.Series.Req[0], h.Series.Req[h.N-1])
	}
	if h.T0%10 != 0 || (h.Now-h.T0)/10 != int64(h.N-1) {
		t.Fatalf("1h grid: t0 %d now %d", h.T0, h.Now)
	}
}

func TestRingsAgree(t *testing.T) {
	r := newRig(t, "", t0)
	src := &fakeSource{}
	r.SetSource(src.snap)
	r.Mark("apps/x", KindWake, CauseRequest, PeerPeople)
	for i := range 2 * 60 * 6 { // two hours of ticks
		src.add("apps/x", "leaf", int64(i)*1_500_000, int64(i)*1000, int64(i)*2000, 100<<20+int64(i%7)<<20, int64(3+i%4))
		if i%3 == 0 {
			r.Request("apps/x", PeerPeople, 200+300*(i%2), time.Duration(i)*time.Millisecond, 10)
		}
		r.clock.Advance(Tick)
	}
	r.Mark("apps/x", KindStop, CauseIdle, "")
	tl := r.existing("apps/x")
	tl.mu.Lock()
	defer tl.mu.Unlock()
	sum := func(ri int, from, to int64) bucket {
		var out bucket
		for idx := from / Ranges[ri].Step; idx < to/Ranges[ri].Step; idx++ {
			if b, ok := tl.r[ri].get(idx); ok {
				out.add(b)
			}
		}
		return out
	}
	now := r.Now().Unix()
	for from := now - 3600 + 300 - (now % 300); from+300 <= now; from += 300 {
		fine, coarse := sum(0, from, from+300), sum(1, from, from+300)
		if !agree(fine, coarse) {
			t.Fatalf("1h vs 24h at %d:\n%+v\n%+v", from, fine, coarse)
		}
	}
	from := t0.Unix()
	fine, coarse := sum(1, from, from+7200), sum(2, from, from+7200)
	if !agree(fine, coarse) || coarse.req == 0 || coarse.n == 0 || coarse.activeMs == 0 {
		t.Fatalf("24h vs 30d:\n%+v\n%+v", fine, coarse)
	}
}

// agree compares two sums of buckets, cpu within float rounding.
func agree(a, b bucket) bool {
	a.idx, b.idx = 0, 0
	if math.Abs(float64(a.cpuSum-b.cpuSum)) > 1e-3*math.Max(1, float64(a.cpuSum)) {
		return false
	}
	a.cpuSum, b.cpuSum = 0, 0
	return a == b
}

type fakeSource struct {
	mu   sync.Mutex
	r    []Reading
	net  []NetReading
	busy bool
	run  []string
}

func (f *fakeSource) add(tile, src string, cpu, rch, wch, mem, pids int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.r = []Reading{{Tile: tile, Source: src, CPUUsec: cpu, RChar: rch, WChar: wch, Mem: mem, Pids: pids}}
	f.busy, f.run = true, []string{tile}
}

func (f *fakeSource) snap() Snapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	return Snapshot{Readings: f.r, Net: f.net, Running: f.run, Busy: f.busy}
}

func TestSampleDeltasAndTheTickChain(t *testing.T) {
	r := newRig(t, "", t0)
	src := &fakeSource{}
	r.SetSource(src.snap)
	if r.TickArmed() {
		t.Fatal("a tick armed before anything ran")
	}
	src.add("apps/x", "leaf", 0, 0, 0, 64<<20, 2)
	r.Wake()
	if !r.TickArmed() {
		t.Fatal("Wake armed no tick")
	}
	r.clock.Advance(Tick) // t0+10: first reading, no rates yet
	src.add("apps/x", "leaf", 5_000_000, 4096, 8192, 128<<20, 5)
	r.clock.Advance(Tick) // t0+20: 5 s of CPU in 10 s = 0.5 cores
	v := r.View("apps/x", 0)
	i := int((t0.Unix() + 10 - v.T0) / 10)
	if v.Series.CPUAvg[i] != 0.5 || v.Series.MemMax[i] != 128<<20 || v.Series.ProcsMax[i] != 5 || v.Series.IORead[i] != 4096 || v.Series.IOWrite[i] != 8192 {
		t.Fatalf("bucket of t0+10: cpu %v mem %v procs %v io %v/%v", v.Series.CPUAvg[i], v.Series.MemMax[i], v.Series.ProcsMax[i], v.Series.IORead[i], v.Series.IOWrite[i])
	}
	if v.Series.MemMax[i-1] != 64<<20 || v.Series.CPUAvg[i-1] != 0 {
		t.Fatalf("bucket of t0: %v %v", v.Series.MemMax[i-1], v.Series.CPUAvg[i-1])
	}
	// nothing runs: the chain ends
	src.mu.Lock()
	src.r, src.busy, src.run = nil, false, nil
	src.mu.Unlock()
	n := r.Ticks()
	r.clock.Advance(Tick)
	if r.TickArmed() || r.Ticks() != n+1 {
		t.Fatalf("the tick after the last run: armed %v, ticks %d → %d", r.TickArmed(), n, r.Ticks())
	}
	r.clock.Advance(time.Hour)
	if r.Ticks() != n+1 || r.clock.pending() != 0 {
		t.Fatalf("ticks while nothing runs: %d, timers %d", r.Ticks()-n-1, r.clock.pending())
	}
}

func TestActiveTimeAndWakes(t *testing.T) {
	r := newRig(t, "", t0)
	r.clock.Advance(3 * time.Second)
	r.Mark("apps/x", KindWake, CauseRequest, "apps/y")
	r.clock.Advance(24 * time.Second)
	r.Mark("apps/x", KindStop, CauseIdle, "")
	r.clock.Advance(time.Minute)
	v := r.View("apps/x", 0)
	i := int((t0.Unix() - v.T0) / 10)
	if a := v.Series.Active[i : i+4]; a[0] != 7 || a[1] != 10 || a[2] != 7 || a[3] != 0 {
		t.Fatalf("active seconds: %v", a)
	}
	if v.Series.Wakes[i] != 1 {
		t.Fatalf("wakes: %v", v.Series.Wakes[i])
	}
	if len(v.Marks) != 2 || v.Marks[0] != (MarkRec{T: t0.Unix() + 3, Kind: KindWake, Cause: CauseRequest, By: "apps/y"}) || v.Marks[1].Cause != CauseIdle {
		t.Fatalf("marks: %+v", v.Marks)
	}
	if v.RunSince != 0 {
		t.Fatalf("stopped, yet running since %d", v.RunSince)
	}
	if want := t0.Unix() + 27; v.StopSince != want {
		t.Fatalf("stopped since %d, want its stop mark's %d", v.StopSince, want)
	}
	// it ran in those buckets and no sample was taken: its use there is unknown (null), not zero — and zero where
	// it didn't run
	for k, s := range map[string]Nums{"cpuAvg": v.Series.CPUAvg, "cpuMax": v.Series.CPUMax, "memAvg": v.Series.MemAvg,
		"memMax": v.Series.MemMax, "procsMax": v.Series.ProcsMax} {
		if !isNull(s[i]) || !isNull(s[i+1]) || !isNull(s[i+2]) || s[i+3] != 0 {
			t.Errorf("%s where it ran unsampled, then idle: %v, want null null null 0", k, s[i:i+4])
		}
	}
	if v.Series.Req[i] != 0 || v.Series.IORead[i] != 0 {
		t.Errorf("the counts of an unsampled bucket: req %v io %v, want 0", v.Series.Req[i], v.Series.IORead[i])
	}
	// running again: no stop to speak of
	r.Mark("apps/x", KindWake, CauseRequest, "people")
	if v := r.View("apps/x", 0); v.RunSince == 0 || v.StopSince != 0 {
		t.Errorf("running again: running since %d, stopped since %d", v.RunSince, v.StopSince)
	}
}

func TestMarksBound(t *testing.T) {
	r := newRig(t, "", t0)
	for i := range MaxMarks + 50 {
		r.clock.Advance(time.Second)
		kind := KindStart
		if i%2 == 1 {
			kind = KindStop
		}
		r.Mark("apps/x", kind, CauseReload, "")
	}
	tl := r.existing("apps/x")
	if len(tl.marks) != MaxMarks || tl.marks[0].T != t0.Unix()+51 || tl.marks[MaxMarks-1].T != t0.Unix()+MaxMarks+50 {
		t.Fatalf("marks: %d, first %d, last %d", len(tl.marks), tl.marks[0].T-t0.Unix(), tl.marks[len(tl.marks)-1].T-t0.Unix())
	}
}

func TestEdgeTableBoundEvictsLeastRecentlySeen(t *testing.T) {
	r := newRig(t, "", t0)
	r.edges.max = 8
	for i := range 8 {
		r.clock.Advance(time.Second)
		r.Request("apps/x", "apps/p"+string(rune('a'+i)), 200, 0, 0)
	}
	r.clock.Advance(time.Second)
	r.Request("apps/x", "apps/pa", 200, 0, 0) // seen again: now the newest
	r.clock.Advance(time.Second)
	r.Request("apps/x", "apps/new1", 200, 0, 0) // drops pb, the least recently seen
	r.clock.Advance(time.Second)
	r.Request("apps/x", "apps/new2", 200, 0, 0) // drops pc
	in, _ := r.Peers("apps/x", 0)
	got := map[string]bool{}
	for _, p := range in {
		got[p.Peer] = true
	}
	if len(r.edges.m) != 8 || got["apps/pb"] || got["apps/pc"] || !got["apps/pa"] || !got["apps/new1"] || !got["apps/new2"] {
		t.Fatalf("after eviction (%d edges): %v", len(r.edges.m), got)
	}
}

func TestTopTenThenOther(t *testing.T) {
	r := newRig(t, "", t0)
	for i := range 13 {
		for range i + 1 {
			r.Request("apps/x", "apps/p"+string(rune('a'+i)), 200, 0, 100)
		}
	}
	r.Request("apps/x", PeerPeople, 500, 0, 0)
	in, out := r.Peers("apps/x", 0)
	if len(out) != 0 || len(in) != TopPeers+1 {
		t.Fatalf("rows: in %d out %d", len(in), len(out))
	}
	if in[0].Peer != "apps/pm" || in[0].Req != 13 || val(in[0].Bytes) != 1300 {
		t.Fatalf("largest first: %+v", in[0])
	}
	o := in[TopPeers]
	// left over: pc (3), pb (2), pa (1), people (1 request, 1 error)
	if o.Peer != PeerOther || o.Req != 7 || o.Err != 1 || val(o.Bytes) != 600 || o.Kind != "api" {
		t.Fatalf("other: %+v", o)
	}
}

func TestPersistRoundTrip(t *testing.T) {
	root := t.TempDir()
	a := newRig(t, root, t0)
	a.Mark("apps/x", KindWake, CauseCron, "")
	a.clock.Advance(20 * time.Minute)
	a.Request("apps/x", "apps/y", 200, 1500*time.Microsecond, 42)
	a.Request("apps/x", PeerAgents, 502, time.Millisecond, 0)
	a.sampleAt(a.Now(), Snapshot{Net: []NetReading{{Tile: "apps/x", Source: "relay", To: PeerInternet, Conns: 3, Denied: 1, Tx: 100, Rx: 900}}})
	a.clock.Advance(time.Minute)
	a.Mark("apps/x", KindStop, CauseOOM, "")
	before := a.View("apps/x", 1)
	beforeMonth := a.View("apps/x", 2)
	inA, outA := a.Peers("apps/x", 1)
	a.Close()

	b := newRig(t, root, a.Now())
	after := b.View("apps/x", 1)
	if !sameSeries(before.Series, after.Series) || !sameSeries(beforeMonth.Series, b.View("apps/x", 2).Series) {
		t.Fatalf("series differ after a restart:\n%s\n%s", js(before.Series), js(after.Series))
	}
	if js(before.Marks) != js(after.Marks) || after.LastRequest != before.LastRequest || after.Restarts != 1 {
		t.Fatalf("marks or state differ:\n%s\n%s", js(before.Marks), js(after.Marks))
	}
	inB, outB := b.Peers("apps/x", 1)
	if js(inA) != js(inB) || js(outA) != js(outB) || len(inB) != 2 || len(outB) != 1 {
		t.Fatalf("peers differ:\n%s %s\n%s %s", js(inA), js(outA), js(inB), js(outB))
	}
	if outB[0].Peer != PeerInternet || val(outB[0].Conns) != 3 || val(outB[0].Denied) != 1 || val(outB[0].Bytes) != 1000 || outB[0].Kind != "egress" {
		t.Fatalf("egress row: %s", js(outB[0]))
	}
	fi, err := os.Stat(b.tileFile("apps/x"))
	if err != nil || fi.Size() > 40<<10 {
		t.Fatalf("history file: %v %v", fi, err)
	}
}

func js(v any) string { b, _ := json.Marshal(v); return string(b) }

func sameSeries(a, b Series) bool { return js(a) == js(b) }

func TestDamagedOrUnknownFilesStartEmpty(t *testing.T) {
	root := t.TempDir()
	a := newRig(t, root, t0)
	a.Request("apps/x", PeerPeople, 200, 0, 0)
	a.Request("apps/y", PeerPeople, 200, 0, 0)
	a.Close()
	px, py := a.tileFile("apps/x"), a.tileFile("apps/y")
	data, _ := os.ReadFile(px)
	if err := os.WriteFile(px, data[:len(data)/2], 0o600); err != nil { // truncated
		t.Fatal(err)
	}
	data, _ = os.ReadFile(py)
	data[len(tileMagic)] = version + 1 // a later xbind's
	if err := os.WriteFile(py, data, 0o600); err != nil {
		t.Fatal(err)
	}
	b := newRig(t, root, t0.Add(time.Minute))
	for _, p := range []string{"apps/x", "apps/y"} {
		v := b.View(p, 1)
		for i, n := range v.Series.Req {
			if n > 0 {
				t.Fatalf("%s: a damaged file's request at %d", p, i)
			}
		}
		b.View(p, 1) // read once, logged once
	}
	for _, p := range []string{px, py} {
		if _, ok := b.logged.Load(p); !ok {
			t.Fatalf("%s: not logged", p)
		}
	}
	if reads, _ := b.counts(); reads != 3 { // two tiles and edges.bin, each once
		t.Fatalf("reads: %d (%v)", reads, b.reads)
	}
}

func TestWritesOnlyWhenChangedAtMostEveryTenMinutes(t *testing.T) {
	r := newRig(t, "", t0)
	if reads, writes := r.counts(); reads != 0 || writes != 0 {
		t.Fatalf("New touched the disk: %d reads, %d writes", reads, writes)
	}
	for range 50 {
		r.Request("apps/x", PeerPeople, 200, 0, 0)
		r.clock.Advance(time.Second)
	}
	if reads, writes := r.counts(); reads != 0 || writes != 0 {
		t.Fatalf("the hot path touched the disk: %d reads, %d writes", reads, writes)
	}
	r.clock.Advance(FlushEvery - 50*time.Second)
	if _, writes := r.counts(); writes != 2 { // the tile's file and edges.bin
		t.Fatalf("after 10 min: %d writes (%v)", writes, r.writes)
	}
	r.clock.Advance(3 * FlushEvery)
	if _, writes := r.counts(); writes != 2 {
		t.Fatalf("nothing changed, yet %d writes", writes)
	}
	r.Request("apps/x", PeerPeople, 200, 0, 0)
	r.clock.Advance(FlushEvery - time.Second)
	if _, writes := r.counts(); writes != 2 {
		t.Fatalf("written before 10 min passed: %d", writes)
	}
	r.clock.Advance(time.Second)
	if _, writes := r.counts(); writes != 4 {
		t.Fatalf("after the second change: %d writes", writes)
	}
	r.Request("apps/x", PeerPeople, 200, 0, 0)
	r.Close() // what changed since is written at once
	if _, writes := r.counts(); writes != 6 || r.writes[5] != "edges.bin" {
		t.Fatalf("at close: %v", r.writes)
	}
	idle := newRig(t, "", t0)
	idle.Close()
	if reads, writes := idle.counts(); reads != 0 || writes != 0 {
		t.Fatalf("a run that changed nothing: %d reads, %d writes", reads, writes)
	}
}

func TestLazyLoad(t *testing.T) {
	root := t.TempDir()
	a := newRig(t, root, t0)
	a.Request("apps/x", "apps/y", 200, 0, 0)
	a.Close()
	b := newRig(t, root, t0.Add(time.Minute))
	if reads, _ := b.counts(); reads != 0 {
		t.Fatalf("New read %d files", reads)
	}
	b.Request("apps/x", "apps/y", 200, 0, 0)
	b.Mark("apps/x", KindStart, CauseDeploy, "")
	if reads, _ := b.counts(); reads != 0 {
		t.Fatalf("counting read %d files", reads)
	}
	v := b.View("apps/x", 1)
	if reads, _ := b.counts(); reads != 2 {
		t.Fatalf("the first view read %v", b.reads)
	}
	if v.Series.Req[v.N-1] != 2 {
		t.Fatalf("memory's and the file's requests merged: %v", v.Series.Req[v.N-1])
	}
	b.View("apps/x", 2)
	b.Peers("apps/x", 0)
	if reads, _ := b.counts(); reads != 2 {
		t.Fatalf("read again: %v", b.reads)
	}
	if ents, _ := os.ReadDir(filepath.Join(root, ".xbin", "hist")); len(ents) != 2 {
		t.Fatalf("hist/: %d files", len(ents))
	}
}

func TestForgetRemovesTheFileAndEdges(t *testing.T) {
	root := t.TempDir()
	r := newRig(t, root, t0)
	r.Request("apps/x", "apps/y", 200, 0, 0)
	r.Request("apps/z", "apps/x", 200, 0, 0)
	r.Flush()
	r.Forget("apps/x")
	if _, err := os.Stat(r.tileFile("apps/x")); !os.IsNotExist(err) {
		t.Fatalf("file kept: %v", err)
	}
	for k := range r.edges.m {
		if k.from == "apps/x" || k.to == "apps/x" {
			t.Fatalf("edge kept: %+v", k)
		}
	}
	if in, _ := r.Peers("apps/y", 0); len(in) != 0 {
		t.Fatalf("y's peers: %+v", in)
	}
	v := r.View("apps/x", 0)
	if v.Series.Req[v.N-1] != 0 {
		t.Fatal("a deleted tile's requests came back")
	}
}

func TestNumsJSON(t *testing.T) {
	if got := js(Nums{1, math.NaN(), 0.25}); got != "[1,null,0.25]" {
		t.Fatal(got)
	}
	if !strings.HasPrefix(js(View{}), `{"tile"`) {
		t.Fatal(js(View{}))
	}
}

func BenchmarkRequest(b *testing.B) {
	s := New("", nil)
	s.Request("apps/x", "apps/y", 200, time.Millisecond, 10)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s.Request("apps/x", "apps/y", 200, time.Millisecond, 10)
	}
}

// A tile busy in every bucket of both kept rings, with every mark taken,
// stays under the 40 KB budget on disk.
func TestBusyTileFileUnderBudget(t *testing.T) {
	r := newRig(t, "", t0)
	tl := r.tileFor("apps/a-tile-with-a-long-name/inside")
	for ri := 1; ri < 3; ri++ {
		rg := Ranges[ri]
		cur := t0.Unix() / rg.Step
		for i := range int64(rg.N) {
			b := tl.r[ri].at(cur - i)
			k := uint64(rg.Step / 10) // samples a bucket
			b.n = uint32(k)
			b.cpuSum, b.cpuMax = float32(k)*1.734, 3.999
			b.memSum, b.memMax = k*1_500_000_000, 1_900_000_000
			b.procsMax = 120
			b.ioR, b.ioW, b.netTx, b.netRx = k*50_000_000, k*20_000_000, k*9_000_000, k*80_000_000
			b.req, b.err, b.durUs = uint32(k*400), uint32(k), k*400*35_000
			b.activeMs, b.wakes = uint32(rg.Step*1000), 3
		}
	}
	for i := range MaxMarks {
		tl.marks = appendMark(tl.marks, MarkRec{T: t0.Unix() + int64(i)*97, Kind: KindWake, Cause: CauseRequest, By: "apps/some-caller-tile/with/depth"})
	}
	data := encodeTile(tl)
	t.Logf("a busy tile's history file: %d bytes", len(data))
	if len(data) >= 40<<10 {
		t.Fatalf("%d bytes, over the 40 KB budget", len(data))
	}
	back, err := decodeTile(data)
	if err != nil || len(back.marks) != MaxMarks {
		t.Fatalf("decode: %v", err)
	}
}
