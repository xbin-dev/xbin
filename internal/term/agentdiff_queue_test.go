package term

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/agent"
)

// queueRig is a snapshotter whose worker is stepped by the test (idle
// until drain), on a git tile, and the files.changed it reported.
type queueRig struct {
	t    *testing.T
	s    *snapper
	work string
	got  []map[string]any
}

func newQueueRig(t *testing.T) *queueRig {
	t.Helper()
	r := &queueRig{t: t, work: t.TempDir()}
	gitRepo(t, r.work)
	r.s = idleSnapper(r.work, r.work, func(e agent.Event) {
		var d map[string]any
		_ = json.Unmarshal(e.Data, &d)
		r.got = append(r.got, d) // the worker is the test's goroutine (drain)
	})
	if r.s == nil {
		t.Fatal("no snapper for a git tile")
	}
	t.Cleanup(func() { r.s.close(); _ = os.RemoveAll(r.s.gitDir) })
	return r
}

// drain runs the queued jobs, as the worker does, until none is left.
func (r *queueRig) drain() {
	for {
		j, ok := r.s.take()
		if !ok {
			return
		}
		r.s.do(j)
	}
}

func (r *queueRig) write(name string) {
	r.t.Helper()
	p := filepath.Join(r.work, name)
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(name+"\n"), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// call logs a tool call and its end as the pump does (expect, log,
// observe), writing the files in between: what the call changed.
func (r *queueRig) call(id, kind string, files ...string) {
	for _, e := range []agent.Event{
		ev(agent.EvToolCall, map[string]any{"id": id, "kind": kind, "status": "in_progress"}),
		ev(agent.EvToolUpdate, map[string]any{"id": id, "status": "completed"}),
	} {
		if e.Type == agent.EvToolUpdate {
			for _, f := range files {
				r.write(f)
			}
		}
		r.s.expect(e)
		r.s.observe(e)
	}
}

func (r *queueRig) turnEnd(n int) {
	e := ev(agent.EvTurnEnd, map[string]any{"turn": n, "stopReason": "end_turn"})
	r.s.expect(e)
	r.s.observe(e)
}

// reported is the paths of the files.changed for a turn (turn > 0) or a
// call, and how many such events came.
func (r *queueRig) reported(turn int, call string) (paths []string, n int) {
	for _, d := range r.got {
		if (turn > 0 && d["turn"] == float64(turn)) || (call != "" && d["toolCallId"] == call) {
			n++
			b, _ := json.Marshal(d["changes"])
			var cs []FileChange
			_ = json.Unmarshal(b, &cs)
			for _, c := range cs {
				paths = append(paths, c.Path)
			}
		}
	}
	sort.Strings(paths)
	return paths, n
}

func burstFiles(n int) []string {
	var out []string
	for i := 1; i <= n; i++ {
		out = append(out, fmt.Sprintf("a/f%03d.go", i))
	}
	sort.Strings(out)
	return out
}

// A turn's summary is its own, however far the snapshots are behind: a turn
// of 300 quick edit calls (the scripted agent's `long 300` on a sandboxed
// xbind, where a snapshot takes about 60 ms) filled the queue, so the turn's
// own job was dropped — no "files changed this turn" — and the next turn's
// start with it, so the next turn's summary listed both turns' files. Here
// the worker does not run until the burst, its turn's end and the next
// turn's start are all logged: the failing order, with no timing.
func TestSnapperTurnSummaryAfterABurst(t *testing.T) {
	r := newQueueRig(t)
	r.s.enqueue(diffJob{what: "base"}) // the session's start
	r.drain()
	files := burstFiles(300)
	for i, f := range files {
		r.call(fmt.Sprintf("long%d", i+1), "edit", f)
	}
	r.turnEnd(1)
	r.s.turnStart(0) // the next prompt, at once: its base is queued (not waited for)
	if n := r.s.queued(); n != 4 || len(r.s.queue[0].also) != len(files)-1 {
		t.Fatalf("a burst of 300 silent calls left %d jobs queued; want 4 (the burst merged in one, the turn, the next base and its sync)", n)
	}
	r.drain()
	// (a card lists maxChanges files; the turn's full patch holds them all)
	if got, n := r.reported(1, ""); n != 1 || strings.Join(got, ",") != strings.Join(files[:maxChanges], ",") {
		t.Fatalf("turn 1's summary: %d events, %d files (%v…); want one, listing the turn's first %d files", n, len(got), head(got), maxChanges)
	}
	if patch, _, err := r.s.fullDiff(context.Background(), "turn:1", ""); err != nil || strings.Count(string(patch), "\ndiff --git ")+1 != len(files) {
		t.Fatalf("turn 1's full patch: %v, %d files; want its %d", err, strings.Count(string(patch), "\ndiff --git ")+1, len(files))
	}
	r.call("x1", "execute", "b.txt")
	r.drain()
	if got, n := r.reported(0, "x1"); n != 1 || strings.Join(got, ",") != "b.txt" {
		t.Fatalf("the shell call's files.changed: %d events, %v; want b.txt alone", n, head(got))
	}
	r.turnEnd(2)
	r.drain()
	if got, n := r.reported(2, ""); n != 1 || strings.Join(got, ",") != "b.txt" {
		t.Fatalf("turn 2's summary: %d events, %d files (%v…); want b.txt alone — not turn 1's files", n, len(got), head(got))
	}
	// the full patch of a burst call: the merged snapshot it shared holds its own file
	patch, _, err := r.s.fullDiff(context.Background(), "tool:long7", "a/f007.go")
	if err != nil || !strings.Contains(string(patch), "+a/f007.go") {
		t.Fatalf("GET …/diff?toolCallId=long7&path=a/f007.go: %v %q", err, patch)
	}
}

func head(s []string) []string { return s[:min(len(s), 3)] }

// A reporting call between silent ones keeps its own diff: silent calls
// merge only with the silent call queued just before them, never across a
// call that reports, so its diff starts at the tree of the job before it.
// (The worker reads the disk when it reaches a job: here each call's files
// are written before the job that should hold them runs, as when the
// snapshots keep up.)
func TestSnapperReportingCallAmongSilentOnes(t *testing.T) {
	r := newQueueRig(t)
	r.s.enqueue(diffJob{what: "base"})
	r.drain()
	r.call("a1", "edit", "a1.txt")
	r.call("a2", "read")
	r.call("a3", "edit", "a3.txt")
	r.call("x1", "execute") // its write comes once the silent ones' snapshot ran
	r.call("c1", "edit")
	r.call("c2", "search")
	if n, o := r.s.queued(), r.s.Open(); n != 3 || len(o.Tools) != 1 || !o.Tools["x1"] {
		t.Fatalf("queued %d (want a1+a2+a3, x1, c1+c2); open %+v (want x1 alone)", n, o)
	}
	step := func() {
		j, ok := r.s.take()
		if !ok {
			t.Fatal("nothing queued")
		}
		r.s.do(j)
	}
	step() // a1, a2, a3: one snapshot
	r.write("x1.txt")
	step() // x1
	r.write("c1.txt")
	r.write("c2.txt")
	step() // c1, c2
	r.turnEnd(1)
	r.drain()
	if got, n := r.reported(0, "x1"); n != 1 || strings.Join(got, ",") != "x1.txt" {
		t.Fatalf("x1's files.changed: %d events, %v; want x1.txt alone", n, got)
	}
	if got, n := r.reported(1, ""); n != 1 || strings.Join(got, ",") != "a1.txt,a3.txt,c1.txt,c2.txt,x1.txt" {
		t.Fatalf("the turn's summary: %d events, %v", n, got)
	}
	if _, n := r.reported(0, "a1"); n != 0 {
		t.Fatal("a silent call reported")
	}
	for id, want := range map[string]string{"a1": "a1.txt,a3.txt", "a2": "a1.txt,a3.txt", "a3": "a1.txt,a3.txt", "x1": "x1.txt", "c1": "c1.txt,c2.txt", "c2": "c1.txt,c2.txt"} {
		patch, _, err := r.s.fullDiff(context.Background(), "tool:"+id, "")
		var got []string
		for _, l := range strings.Split(string(patch), "\n") {
			if f, ok := strings.CutPrefix(l, "+++ b/"); ok {
				got = append(got, f)
			}
		}
		sort.Strings(got)
		if err != nil || strings.Join(got, ",") != want {
			t.Fatalf("GET …/diff?toolCallId=%s: %v %v; want %s (the snapshot it shared)", id, err, got, want)
		}
	}
	if o := r.s.Open(); len(o.Tools)+len(o.Turns) != 0 {
		t.Fatalf("open after the worker ran: %+v", o)
	}
}

// The queue is bounded and never drops a turn's job: past reportMax a
// reporting call's job is snapshotted as a silent one (its changes in the
// turn's summary; no page waits for it), and past queueMax the session's
// diffs go off, with every mark and sync let go.
func TestSnapperQueueBounds(t *testing.T) {
	was, wasQ := reportMax, queueMax
	reportMax, queueMax = 3, 8
	defer func() { reportMax, queueMax = was, wasQ }()
	r := newQueueRig(t)
	r.s.enqueue(diffJob{what: "base"})
	r.drain()
	for i := 1; i <= 6; i++ {
		r.call(fmt.Sprintf("x%d", i), "execute", fmt.Sprintf("x%d.txt", i))
	}
	r.turnEnd(1)
	o := r.s.Open()
	if n := r.s.queued(); n != 5 || len(o.Tools) != 3 || !o.Turns[1] {
		t.Fatalf("queued %d (want x1, x2, x3, x4+x5+x6 as silent, the turn); open %+v", n, o)
	}
	r.drain()
	if got, n := r.reported(1, ""); n != 1 || len(got) != 6 {
		t.Fatalf("the turn's summary: %d events, %v; want its 6 files", n, got)
	}
	for _, id := range []string{"x4", "x5", "x6"} {
		if _, n := r.reported(0, id); n != 0 {
			t.Fatalf("%s reported past the bound", id)
		}
	}
	// a log that ends turns faster than a snapshot runs: off, not a summary silently missing
	for n := 2; n <= 12; n++ {
		r.turnEnd(n)
	}
	done := make(chan struct{})
	r.s.enqueue(diffJob{what: "sync", done: done})
	select {
	case <-done:
	default:
		t.Fatal("a sync past the bound waits for nothing")
	}
	r.drain()
	r.s.mu.Lock()
	off, pend := r.s.off, len(r.s.pending)
	r.s.mu.Unlock()
	if !off || pend != 0 || r.s.queued() != 0 {
		t.Fatalf("past queueMax: off %v, %d marks left, %d queued", off, pend, r.s.queued())
	}
}

// covers D409 — sub-agents at work at once: a command that ran while
// another thread's did reports no changes (they could be either's), nor
// does the card of one that ended while another worked; a command that ran
// alone reports its own, and the turn's summary has everything.
func TestAgentDiffSharedCallsClaimNothing(t *testing.T) {
	r := newQueueRig(t)
	r.s.enqueue(diffJob{what: "base"})
	r.drain()
	step := func(id string, d map[string]any, files ...string) {
		for _, f := range files {
			r.write(f)
		}
		typ := agent.EvToolUpdate
		if d["kind"] != nil {
			typ = agent.EvToolCall
		}
		d["id"] = id
		e := ev(typ, d)
		r.s.expect(e)
		r.s.observe(e)
		r.drain()
	}
	run := func(id, parent string) {
		step(id, map[string]any{"kind": "execute", "status": "in_progress", "parent": parent})
	}
	done := func(id string, files ...string) { step(id, map[string]any{"status": "completed"}, files...) }
	card := func(id string) {
		step(id, map[string]any{"kind": "other", "status": "in_progress", "subagent": true})
	}
	card("A")
	card("B")
	run("a1", "A")
	done("a1", "alone.txt") // only A works: its own
	run("a2", "A")
	run("b1", "B")
	done("a2", "a2.txt", "maybe-b.txt")
	done("b1", "b1.txt")
	done("A", "b-between.txt")
	run("own", "")
	done("own", "own.txt") // B's card is open, but nothing of B runs
	run("b2", "B")
	done("b2", "b2.txt")
	done("B")
	r.s.observe(ev(agent.EvTurnEnd, map[string]any{"turn": 1}))
	r.drain()
	var got []string
	for _, d := range r.got {
		var files []string
		for _, c := range d["changes"].([]any) {
			files = append(files, c.(map[string]any)["path"].(string))
		}
		sort.Strings(files)
		who := "turn"
		if id, ok := d["toolCallId"].(string); ok {
			who = id
		}
		got = append(got, who+": "+strings.Join(files, " "))
	}
	want := []string{"a1: alone.txt", "own: own.txt", "b2: b2.txt", "turn: a2.txt alone.txt b-between.txt b1.txt b2.txt maybe-b.txt own.txt"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("reported\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
