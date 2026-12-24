package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// longLog is a log of n turns with every kind of card the cut finder
// knows: a thought, a message run, a plan, a tool call and its updates, a
// permission request and its answer, a turn end with its files.changed.
func longLog(n int) []Event {
	var out []Event
	for i := 1; i <= n; i++ {
		t := fmt.Sprintf("t%d", i%3) // ids come back in later turns (new calls)
		out = append(out,
			ev(EvMessageDelta, map[string]any{"role": "user", "text": fmt.Sprintf("prompt %d", i)}),
			ev(EvStatus, map[string]any{"status": "running"}),
			ev(EvThoughtDelta, map[string]any{"text": "hm"}),
			ev(EvThoughtDelta, map[string]any{"text": strings.Repeat("m", i%7)}),
			ev(EvMessageDelta, map[string]any{"role": "agent", "messageId": fmt.Sprintf("m%d", i), "text": "a"}),
			ev(EvMessageDelta, map[string]any{"role": "agent", "messageId": fmt.Sprintf("m%d", i), "text": "b"}),
			ev(EvPlan, map[string]any{"entries": []any{}}),
			ev(EvToolCall, map[string]any{"id": t, "kind": "edit", "status": "pending"}),
			ev(EvPermissionRequest, map[string]any{"pid": fmt.Sprintf("p%d", i)}),
			ev(EvPermissionResolved, map[string]any{"pid": fmt.Sprintf("p%d", i), "optionId": "ok"}),
			ev(EvToolUpdate, map[string]any{"id": t, "outputDelta": "x\n"}),
			ev(EvToolUpdate, map[string]any{"id": t, "status": "completed"}),
			ev(EvPlan, map[string]any{"entries": []any{}}),
			ev(EvTurnEnd, map[string]any{"turn": i, "stopReason": "end_turn", "usage": map[string]int{"used": i}}),
			ev(evFilesChanged, map[string]any{"turn": i, "changes": []any{}}),
			ev(EvStatus, map[string]any{"status": "idle", "options": []any{map[string]any{"id": "model", "currentValue": fmt.Sprint(i)}}}),
		)
	}
	return out
}

func wire(t *testing.T, evs []Event) []string {
	t.Helper()
	out := make([]string, len(evs))
	for i, e := range evs {
		b, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		out[i] = string(b)
	}
	return out
}

// walk reads every page from the tail to the oldest, checks each starts at
// a cut of the whole log and its header is the whole log's state there,
// and returns the events oldest first and the oldest page.
func walk(t *testing.T, all []Event, page func(before uint64) Page, limit int) ([]Event, Page) {
	t.Helper()
	ms := make([]evMeta, len(all))
	idx := map[uint64]int{}
	for i, e := range all {
		ms[i], idx[e.Seq] = metaOf(e), i
	}
	safe := safeCuts(ms, Open{})
	var got []Event
	before := uint64(0)
	for n := 0; ; n++ {
		if n > len(all)+2 {
			t.Fatal("the pages never end")
		}
		p := page(before)
		got = append(append([]Event{}, p.Events...), got...)
		if len(p.Events) > 0 && p.Events[0].Type != EvGap {
			i, ok := idx[p.Events[0].Seq]
			if !ok || !safe[i] {
				t.Fatalf("a page starts at seq %d, not a cut of the whole log", p.Events[0].Seq)
			}
			if want := stateBefore(all[:i]); string(p.State.Status) != string(want.Status) || p.State.Turn != want.Turn || string(p.State.Usage) != string(want.Usage) {
				t.Fatalf("the page at %d: state %s/%d, the whole log's %s/%d", p.Events[0].Seq, p.State.Status, p.State.Turn, want.Status, want.Turn)
			}
		}
		if !p.HasOlder {
			return got, p
		}
		if p.NextBefore == 0 || (before > 0 && p.NextBefore >= before) {
			t.Fatalf("nextBefore %d after before %d", p.NextBefore, before)
		}
		before = p.NextBefore
	}
}

// The ring keeps a fraction of a long session; the journal keeps it all:
// paging from the tail to the top gives every event logged, byte for byte,
// each page at a cut of the whole log — while the session runs, and from
// the directory once it ended.
func TestJournalKeepsWhatTheRingDrops(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "s1.events")
	l := NewLog(40, 0)
	j, err := StartJournal(dir, l, JournalOptions{Segment: 2 << 10})
	if err != nil {
		t.Fatal(err)
	}
	var logged []Event
	for i, e := range longLog(60) {
		logged = append(logged, l.Append(e))
		if i%16 == 15 {
			j.Sync() // a writer that keeps up (a tight loop outruns it: TestJournalBackPressure)
		}
	}
	j.Sync()
	if ring, _ := l.Since(0); len(ring) > 40 || ring[0].Seq == 1 {
		t.Fatalf("the ring holds %d events from %d: it should have trimmed", len(ring), ring[0].Seq)
	}
	if segs, _ := j.view(); len(segs) < 5 {
		t.Fatalf("%d segments: the test means several", len(segs))
	}
	want := wire(t, logged)
	for _, lim := range []int{7, 30, 200} {
		got, oldest := walk(t, logged, func(b uint64) Page { return l.PageKept(j, PageAsk{Before: b, Limit: lim}, Open{}) }, lim)
		if g := wire(t, got); strings.Join(g, "\n") != strings.Join(want, "\n") {
			t.Fatalf("limit %d, live: %d events paged, %d logged", lim, len(g), len(want))
		}
		if oldest.Truncated {
			t.Fatalf("limit %d: the oldest page says truncated (%s)", lim, oldest.TruncatedBy)
		}
	}
	// a reader the kept log is not for gets the ring, truncated as before
	if p := l.Page(PageAsk{Limit: 1000}, Open{}); p.HasOlder || !p.Truncated || p.TruncatedBy != CutRing {
		t.Fatalf("the ring alone: %+v", p)
	}
	j.Close()
	for _, lim := range []int{7, 200} {
		got, _ := walk(t, logged, func(b uint64) Page {
			p, ok := KeptPage(dir, PageAsk{Before: b, Limit: lim})
			if !ok {
				t.Fatal("no kept log")
			}
			return p
		}, lim)
		if g := wire(t, got); strings.Join(g, "\n") != strings.Join(want, "\n") {
			t.Fatalf("limit %d, ended: %d events paged, %d logged", lim, len(g), len(want))
		}
	}
	if p, _ := KeptPage(dir, PageAsk{Limit: 10}); p.Last != logged[len(logged)-1].Seq || p.Next != p.Last {
		t.Fatalf("the ended tail page: next %d last %d", p.Next, p.Last)
	}
	if _, ok := KeptPage(filepath.Join(t.TempDir(), "none"), PageAsk{Limit: 10}); ok {
		t.Fatal("a page of no kept log")
	}
}

// Past its cap the oldest segments go: the oldest page says so ("cap");
// a journal that began after the ring had trimmed says "ring".
func TestJournalCapAndLateStart(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "s.events")
	l := NewLog(40, 0)
	j, err := StartJournal(dir, l, JournalOptions{Segment: 2 << 10, Cap: 8 << 10})
	if err != nil {
		t.Fatal(err)
	}
	for i, e := range longLog(60) {
		l.Append(e)
		if i%16 == 15 {
			j.Sync()
		}
	}
	j.Close()
	p := Page{HasOlder: true}
	for before := uint64(0); p.HasOlder; before = p.NextBefore {
		if p, _ = KeptPage(dir, PageAsk{Before: before, Limit: 50}); !p.HasOlder && (!p.Truncated || p.TruncatedBy != CutCap || p.Events[0].Seq == 1) {
			t.Fatalf("the oldest page past the cap: %+v", p)
		}
	}
	late := NewLog(10, 0)
	for _, e := range longLog(3) {
		late.Append(e)
	}
	dir2 := filepath.Join(t.TempDir(), "late.events")
	j2, err := StartJournal(dir2, late, JournalOptions{})
	if err != nil {
		t.Fatal(err)
	}
	late.Append(ev(EvStatus, map[string]any{"status": "idle"}))
	j2.Close()
	if p, _ := KeptPage(dir2, PageAsk{Limit: 1000}); p.HasOlder || !p.Truncated || p.TruncatedBy != CutRing {
		t.Fatalf("a journal begun late: %+v", p)
	}
	if _, err := StartJournal(dir2, late, JournalOptions{}); err != ErrJournalExists {
		t.Fatalf("a second journal in one directory: %v", err)
	}
}

// A crash mid-append leaves a torn last line (and maybe garbage): readers
// skip what does not parse.
func TestJournalTornLines(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "s.events")
	l := NewLog(0, 0)
	j, err := StartJournal(dir, l, JournalOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var logged []Event
	for _, e := range longLog(3) {
		logged = append(logged, l.Append(e))
	}
	j.Close()
	segs := listSegments(dir)
	path := filepath.Join(dir, segName(segs[len(segs)-1].first))
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("\x00\x00not json\n{\"seq\":9999,\"type\":\"status\",\"da")
	_ = f.Close()
	p, _ := KeptPage(dir, PageAsk{Limit: 1000})
	if g, w := wire(t, p.Events), wire(t, logged); strings.Join(g, "\n") != strings.Join(w, "\n") || p.Last != logged[len(logged)-1].Seq {
		t.Fatalf("a torn tail: %d events, last %d", len(p.Events), p.Last)
	}
}

// A writer that cannot keep up never stalls Append: the ring grows to
// holdFactor × its bounds, then trims what was never written — the page
// across it carries a gap event {from, to} — and nothing else is lost.
func TestJournalBackPressure(t *testing.T) {
	gate := make(chan struct{})
	var paused atomic.Bool
	journalHook = func(s journalStep) {
		if s == stepFlush && paused.Load() {
			<-gate
			paused.Store(false)
		}
	}
	t.Cleanup(func() { journalHook = nil })
	dir := filepath.Join(t.TempDir(), "s.events")
	l := NewLog(10, 0)
	j, err := StartJournal(dir, l, JournalOptions{})
	if err != nil {
		t.Fatal(err)
	}
	src := longLog(12) // 192 events
	var logged []Event
	for _, e := range src[:32] {
		logged = append(logged, l.Append(e))
		j.Sync()
	}
	paused.Store(true)
	for i, e := range src[32:] {
		logged = append(logged, l.Append(e))
		if ring, _ := l.Since(0); i < 40 && ring[0].Seq > 33 {
			t.Fatalf("event %d: the ring trimmed what the journal has not written (from %d)", 32+i, ring[0].Seq)
		}
	}
	if ring, _ := l.Since(0); len(ring) != 40 {
		t.Fatalf("the ring held %d events: it grows to 4 × its bound, then trims", len(ring))
	}
	close(gate)
	j.Sync()
	if ring, _ := l.Since(0); len(ring) != 10 {
		t.Fatalf("the writer caught up: the ring is back to its bound, not %d", len(ring))
	}
	var got []Event
	p := Page{HasOlder: true}
	for before := uint64(0); p.HasOlder; before = p.NextBefore {
		p = l.PageKept(j, PageAsk{Before: before, Limit: 30}, Open{})
		got = append(append([]Event{}, p.Events...), got...)
	}
	var gaps []string
	n := 0
	for _, e := range got {
		if e.Type == EvGap {
			gaps = append(gaps, fmt.Sprintf("%d %s", e.Seq, e.Data))
			continue
		}
		if b, _ := json.Marshal(e); string(b) != string(mustJSON(t, logged[e.Seq-1])) {
			t.Fatalf("event %d differs from what was logged", e.Seq)
		}
		n++
	}
	if len(gaps) != 1 || gaps[0] != `33 {"from":33,"to":152}` || n != len(logged)-120 || p.Truncated {
		t.Fatalf("gaps %v, %d of %d events, truncated %v", gaps, n, len(logged), p.Truncated)
	}
	j.Close()
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// A disk that refuses the journal stops it: the ring trims as before, and
// its oldest page says the disk refused.
func TestJournalDiskRefused(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes into a read-only directory")
	}
	gate := make(chan struct{})
	var once sync.Once
	journalHook = func(s journalStep) {
		if s == stepFlush {
			once.Do(func() { <-gate })
		}
	}
	t.Cleanup(func() { journalHook = nil })
	dir := filepath.Join(t.TempDir(), "s.events")
	l := NewLog(10, 0)
	j, err := StartJournal(dir, l, JournalOptions{})
	if err != nil {
		t.Fatal(err)
	}
	journalHook = nil
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	close(gate)
	l.Append(ev(EvStatus, map[string]any{"status": "idle"}))
	j.Sync()
	if j.Err() == nil {
		t.Fatal("the journal wrote into a read-only directory")
	}
	for _, e := range longLog(5) {
		l.Append(e)
	}
	if ring, _ := l.Since(0); len(ring) != 10 {
		t.Fatalf("a stopped journal still holds the ring: %d events", len(ring))
	}
	if p := l.PageKept(j, PageAsk{Limit: 1000}, Open{}); !p.Truncated || p.TruncatedBy != CutDisk {
		t.Fatalf("the disk refused: %+v", p)
	}
	j.Close()
}

// Pages read while the session appends: every page is consecutive events
// (or a gap), its next page ends where it starts, and nothing races. The
// reads are waited for, not counted after: every few appends wait until a
// walk from the tail that began after them has ended (counted, the appends
// could all be done before a reader ran, on a loaded CPU pair). Which step
// of the writer's a read meets is forced in TestJournalReadsAtEveryStep.
func TestJournalConcurrentReads(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "s.events")
	l := NewLog(30, 0)
	j, err := StartJournal(dir, l, JournalOptions{Segment: 1 << 10})
	if err != nil {
		t.Fatal(err)
	}
	src := longLog(80)
	done := make(chan struct{})
	var step, walked atomic.Uint64 // the appends made; the most a whole walk began after
	var bad atomic.Bool
	wake := make(chan struct{}, 1)
	signal := func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
	// pageOK checks one page read before `before`
	pageOK := func(p Page, before uint64) bool {
		for i := 1; i < len(p.Events); i++ {
			if g := p.Events[i-1]; g.Type == EvGap { // a hole the ring trimmed before the writer came (back-pressure)
				var d struct{ From, To uint64 }
				if json.Unmarshal(g.Data, &d) != nil || d.From != g.Seq || p.Events[i].Seq != d.To+1 {
					t.Errorf("a gap %s at %d, then %d", g.Data, g.Seq, p.Events[i].Seq)
					return false
				}
				continue
			}
			if p.Events[i].Seq != p.Events[i-1].Seq+1 {
				t.Errorf("a page skips from %d (%s) to %d (%s) [%d events from %d]", p.Events[i-1].Seq, p.Events[i-1].Type, p.Events[i].Seq, p.Events[i].Type, len(p.Events), p.Events[0].Seq)
				return false
			}
		}
		if n := len(p.Events); before > 0 && n > 0 && p.Events[n-1].Seq != before-1 && !(p.Events[n-1].Type == EvGap && strings.HasSuffix(string(p.Events[n-1].Data), fmt.Sprintf(`"to":%d}`, before-1))) {
			t.Errorf("the page before %d ends at %d", before, p.Events[len(p.Events)-1].Seq)
			return false
		}
		return true
	}
	var wg sync.WaitGroup
	for r := 0; r < 4; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-done:
					return
				default:
				}
				began := step.Load()
				before := uint64(0)
				for k := 0; k < 8; k++ { // the ring and the journal's newest segments: where the writer is
					p := l.PageKept(j, PageAsk{Before: before, Limit: 25}, Open{})
					if !pageOK(p, before) {
						bad.Store(true)
						signal()
						return
					}
					if !p.HasOlder {
						break
					}
					before = p.NextBefore
				}
				for w := walked.Load(); w < began && !walked.CompareAndSwap(w, began); w = walked.Load() {
				}
				signal()
			}
		}()
	}
	for i, e := range src {
		l.Append(e)
		if i%16 == 15 {
			j.Sync()
		}
		if i%16 == 7 { // between two Syncs: the writer is likely writing still
			step.Store(uint64(i + 1))
			for walked.Load() < uint64(i+1) && !bad.Load() {
				<-wake
			}
		}
	}
	close(done)
	wg.Wait()
	j.Close()
}

// The order forced, at every state a page can read a kept log in: at each
// step of the writer's (a flush begun, a new segment's file made but not
// listed, listed with none of its events, a batch in its segment while the
// ring holds it still), and with the writer appending, rotating and
// trimming the ring between a page's view of the ring and its view of the
// journal. Every walk from the tail to the top is at cuts of the whole log
// and gives every event appended before it, byte for byte: a page reads the
// older end or the newer one, never one torn between them.
func TestJournalReadsAtEveryStep(t *testing.T) {
	steps, resume := make(chan journalStep), make(chan struct{})
	journalHook = func(s journalStep) { steps <- s; <-resume }
	t.Cleanup(func() { journalHook, pageKeptHook = nil, nil })
	dir := filepath.Join(t.TempDir(), "s.events")
	l := NewLog(10, 0) // a batch (16 events) outgrows it: what it trims must have been written
	j, err := StartJournal(dir, l, JournalOptions{Segment: 1 << 10})
	if err != nil {
		t.Fatal(err)
	}
	var logged []Event
	// walkTo walks the live session's pages and wants the first n events logged
	walkTo := func(what string, lim, n int) {
		t.Helper()
		got, _ := walk(t, logged, func(b uint64) Page { return l.PageKept(j, PageAsk{Before: b, Limit: lim}, Open{}) }, lim)
		if g, w := wire(t, got), wire(t, logged[:n]); strings.Join(g, "\n") != strings.Join(w, "\n") {
			t.Fatalf("%s, limit %d: %d events paged, %d appended", what, lim, len(g), len(w))
		}
	}
	seen := map[journalStep]int{}
	// drive runs f (a Sync, the Close) and, at each step the writer takes
	// meanwhile, holds the writer there while every page is read
	drive := func(f func()) {
		t.Helper()
		ended := make(chan struct{})
		go func() { f(); close(ended) }()
		for {
			select {
			case s := <-steps:
				seen[s]++
				for _, lim := range []int{7, 25} {
					walkTo(fmt.Sprintf("at step %d, %d appended", s, len(logged)), lim, len(logged))
				}
				resume <- struct{}{}
			case <-ended:
				return
			}
		}
	}
	src := longLog(12) // 6 turns, then one for each page m below
	for i, e := range src[:6*16] {
		logged = append(logged, l.Append(e)) // (the writer waits at its step for the next drive)
		if i%16 == 15 {
			drive(j.Sync)
		}
	}
	// the reader's gap: between page m's view of the ring and its view of
	// the journal, a turn is appended and written — segments rotate, the
	// ring trims past what page m viewed of it
	for m := 1; m <= 6; m++ {
		n, calls := len(logged), 0
		pageKeptHook = func() {
			if calls++; calls != m {
				return
			}
			for _, e := range src[len(logged):][:16] { // the next turn
				logged = append(logged, l.Append(e))
			}
			drive(j.Sync)
		}
		walkTo(fmt.Sprintf("the writer moved on in page %d", m), 7, n)
		pageKeptHook = nil
	}
	drive(j.Close)
	if seen[stepFlush] == 0 || seen[stepCreated] == 0 || seen[stepListed] == 0 || seen[stepWritten] == 0 {
		t.Fatalf("steps read at: %v", seen)
	}
}

// A window that starts in the middle of a log finds only cuts the whole
// log has — over every suffix of the shared transcripts and the long log.
func TestMidCutsAreCutsOfTheWholeLog(t *testing.T) {
	logs := map[string][]Event{"long": logOf(longLog(12)...)}
	files, _ := filepath.Glob("../../sdk/acp/testdata/transcripts/*.json")
	for _, f := range files {
		if strings.Count(filepath.Base(f), ".") > 1 {
			continue // its .blocks/.records/.agtt companions
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var d struct{ Events []Event }
		if err := json.Unmarshal(b, &d); err != nil || len(d.Events) == 0 {
			t.Fatalf("%s: %v", f, err)
		}
		logs[filepath.Base(f)] = d.Events
	}
	if len(logs) < 5 {
		t.Fatalf("%d logs: the shared transcripts are missing", len(logs))
	}
	for name, evs := range logs {
		ms := make([]evMeta, len(evs))
		for i, e := range evs {
			ms[i] = metaOf(e)
		}
		whole := safeCuts(ms, Open{})
		found := 0
		for k := 1; k < len(evs); k++ {
			for i, ok := range safeCutsFrom(ms[k:], Open{}, true) {
				if ok && !whole[k+i] {
					t.Fatalf("%s: a window from %d finds a cut at %d the whole log does not have", name, k, k+i)
				}
				if ok {
					found++
				}
			}
		}
		if found == 0 {
			t.Errorf("%s: no window found any cut", name)
		}
	}
}
