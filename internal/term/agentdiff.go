package term

// Snapshot diffs for agent sessions (D77): what a tool call and a turn
// changed in the tile, from git trees. An adapter's own diff content covers
// only its edit tools; a shell write — `sed -i`, a python heredoc, a code
// generator — carries none, and a model asked to describe one guesses. So,
// like Cline, opencode and Codex, the daemon snapshots the work tree
// (`add -A` + `write-tree`) when a turn starts and whenever a tool call
// finishes, and diffs consecutive trees.
//
// The tile's own repository is never used: the sandboxed agent can write its
// .git/config, and a git reading it runs whatever core.fsmonitor or filter it
// names. Everything lives in a private git dir (index, objects, config) with
// no system or global config; the tile is only the work tree (its .gitignore
// files still apply — data, not config). The user's repo, index and HEAD are
// untouched. And like every tool xbind runs on tile data, git runs confined
// (D78, internal/confine): the private dir read-write, the tile read-only.

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// EvFilesChanged is the snapshot diff event: {toolCallId? | turn?, changes,
// patch} (docs/protocol.md §Agent session events).
const EvFilesChanged = "files.changed"

const (
	toolPatchCap = 64 << 10 // a tool's patch text; the log ring is 8 MiB
	turnPatchCap = 192 << 10
	maxChanges   = 200
)

// diffTimeout bounds one confined git run of the snapshotter: a snapshot
// slower than this turns diffs off for the session. A var for the tests.
var diffTimeout = 8 * time.Second

// defaultExcludes are skipped on top of the tile's .gitignore: dependency
// and cache trees nobody wants hashed on every tool call.
const defaultExcludes = "node_modules/\n.venv/\nvenv/\n__pycache__/\n*.pyc\n.next/\n.cache/\n.pnpm-store/\ntarget/\n.gradle/\n.DS_Store\n"

// FileChange is one path in a files.changed event.
type FileChange struct {
	// Tile: whose file it is, in a session on several tiles (Path is
	// relative to it); absent in a session on one.
	Tile    string `json:"tile,omitempty"`
	Path    string `json:"path"`
	OldPath string `json:"oldPath,omitempty"` // a rename's source
	Status  string `json:"status"`            // added | modified | deleted | renamed | typechange
	Add     int    `json:"add"`
	Del     int    `json:"del"`
	Binary  bool   `json:"binary,omitempty"`
}

type diffJob struct {
	what string   // "base" | "tool" | "turn" | "sync"
	id   string   // tool call id
	also []string // a silent tool job: the calls merged into it after id, sharing its snapshot (enqueue)
	emit bool     // tool: report it (an edit tool reports its own diff)
	turn int64
	done chan struct{} // sync: closed when the jobs before it ran
	at   time.Time     // when it was queued (a session on several tiles: agentdiff_several.go)
}

// The queue's bounds (enqueue). A var for the tests.
var (
	// reportMax: the reporting tool jobs that wait at most; a call's past
	// it is snapshotted as a silent one (its changes show in the turn's
	// summary), never dropped — a dropped job's changes went to the next
	// job's diff, a neighbour's.
	reportMax = 128
	// mergeMax: the calls one silent job's snapshot serves at most (each
	// is a range the full-patch route keeps: maxDiffRanges).
	mergeMax = maxDiffRanges
	// queueMax: the jobs that wait in all; past it — turns ending faster
	// than a snapshot runs — the session's diffs go off, said in the log,
	// as when a snapshot fails: never a turn's summary silently missing.
	queueMax = 1024
)

// key names a tool's or a turn's job in snapper.pending: a job that may
// log a files.changed. A tool job that reports nothing (emit false: an
// edit tool reports its own diff, a read or a search changes nothing worth
// a card) has none — its snapshot only advances the tree, and a page must
// not wait for an event that never comes (no cut after its call while it
// is queued: a page of hundreds of events past its limit).
func (j diffJob) key() string {
	switch j.what {
	case "tool":
		if !j.emit {
			return ""
		}
		return "tool:" + j.id
	case "turn":
		return "turn:" + strconv.FormatInt(j.turn, 10)
	}
	return ""
}

// snapper is one session's snapshotter: an ordered worker, so snapshots
// happen in event order off the pump.
type snapper struct {
	root      string // the workspace root, which work lies in: work is bound from it, never through a link (git)
	work      string // the tile (the work tree)
	gitDir    string // private
	emit      func(agent.Event)
	queue     []diffJob     // the jobs waiting, oldest first; under mu
	reports   int           // the reporting tool jobs in queue; under mu
	wake      chan struct{} // a job was queued, or the snapper closed (one token)
	mu        sync.Mutex
	closed    bool
	off       bool                 // a snapshot failed, or the queue passed queueMax: no more diffs this session
	ranges    map[string]diffRange // "tool:<id>" | "turn:<n>" → its trees, for the full patch (agentdiff_full.go); under mu
	pending   map[string]int       // "tool:<id>" | "turn:<n>" → its snapshots that may report, not yet run (a page never cuts across one; diffJob.key); under mu
	expecting string               // expect's mark for the event being logged (pump goroutine only)
	rorder    []string             // ranges' keys, oldest first (the bound)
	kinds     map[string]string    // tool id → kind (pump goroutine only)
	open      map[string]*openCall // the calls that may write, while they run (pump goroutine only)
	settled   map[string]bool      // tool ids already snapshotted
	prev      string               // the last tree
	base      string               // the turn's starting tree
	full      chan struct{}        // one full diff at a time (agentdiff_full.go)
	stopped   chan struct{}        // closed once the worker is done and the private dir removed
	severalSnaps
}

// newSnapper starts a snapshotter for a tile that is a git repo (each tile
// is its own, plans/lifecycle.md); nil when it isn't or git is unusable.
// work is the session's directory, in the workspace root.
func newSnapper(root, work string, emit func(agent.Event)) *snapper {
	s := idleSnapper(root, work, emit)
	if s == nil {
		return nil
	}
	go s.run()
	s.enqueue(diffJob{what: "base"})
	return s
}

// idleSnapper is a snapshotter whose worker is not started (newSnapper
// starts it; the tests step it, job by job).
func idleSnapper(root, work string, emit func(agent.Event)) *snapper {
	if _, err := os.Stat(filepath.Join(work, ".git")); err != nil {
		return nil
	}
	gd, err := os.MkdirTemp("", "xbin-agentdiff-")
	if err != nil {
		return nil
	}
	s := &snapper{root: root, work: work, gitDir: gd, emit: emit, wake: make(chan struct{}, 1), kinds: map[string]string{}, settled: map[string]bool{},
		ranges: map[string]diffRange{}, pending: map[string]int{}, full: make(chan struct{}, 1), stopped: make(chan struct{})}
	ctx, cancel := context.WithTimeout(context.Background(), diffTimeout)
	defer cancel()
	if _, err := s.git(ctx, "init", "-q", "--bare", gd); err != nil || os.WriteFile(filepath.Join(gd, "xbin-excludes"), []byte(defaultExcludes), 0o600) != nil {
		os.RemoveAll(gd)
		return nil
	}
	return s
}

// git runs git on the private dir with the tile as work tree, confined and
// hardened (confine.Git: no system/global config, no fsmonitor, no hooks);
// no external diff or textconv either — the private config defines none.
//
// The work tree is the session's directory, which the session itself — and
// the person's terminal on the tile — may replace with a link at any time
// in the session's life: it is bound from the workspace root without
// following one (confine.ROIn, D257). Bound by its path, a directory above
// it turned into a link to the workspace root made the next snapshot read
// xbind's data/, or another person's home, and the turn's patch carried
// their files. A link in the way fails the snapshot, and the session's
// diffs go off (run).
func (s *snapper) git(ctx context.Context, args ...string) ([]byte, error) {
	return s.gitShown(ctx, 0, args...)
}

// gitShown is git for an answer only shown — a card's patch, its list of
// files — of which max bytes are kept, cut there with no error and git
// left to run to its end (confine's Truncate). git (max 0) is for what is
// decided on: past confine's default bound the run fails.
func (s *snapper) gitShown(ctx context.Context, max int, args ...string) ([]byte, error) {
	full := append([]string{"--git-dir=" + s.gitDir, "--work-tree=" + s.work,
		"-c", "core.excludesFile=" + filepath.Join(s.gitDir, "xbin-excludes"), "-c", "core.quotePath=false",
		"-c", "core.autocrlf=false", "-c", "gc.auto=0"}, args...)
	if len(args) > 0 && args[0] == "init" {
		full = args
	}
	// bind-ok: Dir is the snapshotter's own directory, made by MkdirTemp (0700, a random name in xbind's temp directory)
	out, err := confine.GitCmd(ctx, confine.Cmd{Dir: s.gitDir, Binds: []sandbox.Bind{confine.ROIn(s.root, s.work)}, Timeout: diffTimeout,
		MaxOutput: max, Truncate: max > 0}, full...)
	return []byte(out), err
}

// changesMax bounds the file lists a card reads (name-status, numstat):
// room for maxChanges records whatever their paths (a path git can add is
// under 4 KiB; a rename's record holds two), so a list cut there holds the
// first maxChanges whole. A var for the tests.
var changesMax = maxChanges*(2*4096+16) + 4096

// enqueue queues a job for the worker, never waiting (the pump calls it:
// the event log must not wait on git). The worker snapshots the work tree
// when it reaches a job, so a job still queued when the next call ends is
// snapshotted after that call's changes too: two silent calls in a row
// (edit, read, search…: snapshotted only to advance the tree) need one
// snapshot, and the second merges into the first while it waits — a burst
// of 300 edit calls is a few snapshots, not 300 (on a sandboxed xbind
// about 60 ms each), and every call of a merged job has its range, the
// snapshot it shared (what they changed together; a call's own is in it).
// A reporting call's job, a turn's, a turn's base and a sync are never
// merged, so the tree a reporting call diffs from is the one after the job
// before it, as unmerged. Nothing is dropped below the bounds (reportMax,
// queueMax): a turn's end always has its job.
func (s *snapper) enqueue(j diffJob) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	j.at = time.Now()
	if j.what == "tool" && j.emit && s.reports >= reportMax {
		j.emit = false // its changes in the turn's summary; its neighbours' diffs stay theirs
	}
	if n := len(s.queue); j.what == "tool" && !j.emit && n > 0 {
		if t := &s.queue[n-1]; t.what == "tool" && !t.emit && len(t.also) < mergeMax-1 {
			t.also, t.at = append(t.also, j.id), j.at
			return
		}
	}
	if len(s.queue) >= queueMax {
		if !s.off {
			slog.Warn("agent diffs off for this session: snapshots fell too far behind", "tile", s.work, "queued", len(s.queue))
			s.off = true
		}
		if j.done != nil {
			close(j.done) // a sync has nothing to wait for
		}
		return
	}
	s.queue = append(s.queue, j)
	if j.what == "tool" && j.emit {
		s.reports++
	}
	if k := j.key(); k != "" {
		s.pending[k]++
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// take is the oldest queued job, without waiting (false: none).
func (s *snapper) take() (diffJob, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.queue) == 0 {
		return diffJob{}, false
	}
	j := s.queue[0]
	s.queue[0] = diffJob{}
	if s.queue = s.queue[1:]; len(s.queue) == 0 {
		s.queue = nil
	}
	if j.what == "tool" && j.emit {
		s.reports--
	}
	return j, true
}

// queued is how many jobs wait.
func (s *snapper) queued() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.queue)
}

// expect marks the snapshot an event is about to ask for (observe enqueues
// it) BEFORE the event is logged: a page of the log (agent.Open) must not be
// cut between a tool call's end and the files.changed its snapshot reports.
// The pump goroutine, like observe, which drops the mark once the job holds
// its own.
func (s *snapper) expect(e agent.Event) {
	if s == nil {
		return
	}
	if k := s.jobFor(e).key(); k != "" {
		s.mu.Lock()
		s.pending[k]++
		s.mu.Unlock()
		s.expecting = k
	}
}

// settle drops a pending mark (the job ran, was dropped, or never came).
func (s *snapper) settle(k string) {
	if k == "" {
		return
	}
	s.mu.Lock()
	if s.pending[k]--; s.pending[k] <= 0 {
		delete(s.pending, k)
	}
	s.mu.Unlock()
}

// Open is what a page must keep open: the calls and turns whose snapshot
// is still to be reported.
func (s *snapper) Open() agent.Open {
	o := agent.Open{Tools: map[string]bool{}, Turns: map[uint64]bool{}}
	if s == nil {
		return o
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for k := range s.pending {
		if id, ok := strings.CutPrefix(k, "tool:"); ok {
			o.Tools[id] = true
		} else if n, err := strconv.ParseUint(strings.TrimPrefix(k, "turn:"), 10, 64); err == nil {
			o.Turns[n] = true
		}
	}
	return o
}

// turnStart snapshots the base of a turn (the user may have edited between
// turns — that is not the agent's) before the prompt is sent, waiting for it
// up to wait (a snapshot of a small tile takes milliseconds; a slow one must
// not hold the prompt).
func (s *snapper) turnStart(wait time.Duration) {
	if s == nil {
		return
	}
	s.enqueue(diffJob{what: "base"})
	s.syncFor(wait)
}

// observe watches the logged events (the pump goroutine): a tool call's
// terminal status snapshots, a turn's end snapshots and summarises.
func (s *snapper) observe(e agent.Event) {
	if s == nil {
		return
	}
	j := s.jobFor(e)
	switch e.Type {
	case agent.EvToolCall, agent.EvToolUpdate:
		var d struct {
			ID, Kind, Parent string
			Subagent         bool
		}
		if json.Unmarshal(e.Data, &d) == nil && d.ID != "" && d.Kind != "" {
			s.kinds[d.ID] = d.Kind
		}
		if j.what == "" {
			s.running(d.ID, d.Parent, s.kinds[d.ID], d.Subagent)
			return
		}
		delete(s.open, j.id)
		s.settled[j.id] = true
	case agent.EvTurnEnd:
		s.kinds, s.open, s.settled = map[string]string{}, nil, map[string]bool{} // ids may be reused next turn
	}
	if j.what != "" {
		s.enqueue(j)
	}
	if s.expecting != "" { // expect's mark: the queued job (if any) holds its own now
		s.settle(s.expecting)
		s.expecting = ""
	}
}

// openCall is a call that may write, while it runs, or a subagent's card:
// whose work it is (thread: the subagent call it is under, "" the agent's
// own; a card's is its own), and whether another thread's call ran at the
// same time. The trees say what changed between two moments, not who did it:
// with a sub-agent's command and its neighbour's running together, each
// card would claim both. A shared call reports nothing, and what it changed
// shows in the turn's summary.
type openCall struct {
	thread string
	card   bool
	shared bool
}

// running notes that call id runs.
func (s *snapper) running(id, parent, kind string, card bool) {
	if id == "" || s.settled[id] || s.open[id] != nil || !card && kind != "execute" && kind != "edit" && kind != "delete" && kind != "move" {
		return
	}
	c := &openCall{thread: parent, card: card}
	if card {
		c.thread = id
	}
	for _, o := range s.open {
		if o.thread != c.thread && !(o.card && c.card) {
			o.shared = o.shared || !c.card // a card at work changes nothing by itself: its calls do
			c.shared = c.shared || !o.card
		}
	}
	if s.open == nil {
		s.open = map[string]*openCall{}
	}
	s.open[id] = c
}

// jobFor is the snapshot an event asks for: a tool call's terminal status
// (once per call), a turn's end; the zero job for anything else. A tool
// job's emit is decided here, so expect (before the event is logged) and
// observe (after) agree on whether it may report — on the call's kind as
// of this event: its own, else the latest its earlier events named.
func (s *snapper) jobFor(e agent.Event) diffJob {
	switch e.Type {
	case agent.EvToolCall, agent.EvToolUpdate:
		var d struct{ ID, Kind, Status string }
		if json.Unmarshal(e.Data, &d) != nil || d.ID == "" {
			return diffJob{}
		}
		switch d.Status {
		case "completed", "failed", "cancelled":
			if !s.settled[d.ID] {
				k := d.Kind
				if k == "" {
					k = s.kinds[d.ID]
				}
				// edit/delete/move calls carry their own diff; a read or a search
				// changes nothing worth a card (still snapshotted: the tree advances)
				emit := k != "edit" && k != "delete" && k != "move" && k != "read" && k != "search"
				if c := s.open[d.ID]; c != nil && c.shared {
					emit = false // whose the changes are can't be told
				}
				return diffJob{what: "tool", id: d.ID, emit: emit}
			}
		}
	case agent.EvTurnEnd:
		var d struct{ Turn int64 }
		_ = json.Unmarshal(e.Data, &d)
		return diffJob{what: "turn", turn: d.Turn}
	}
	return diffJob{}
}

// syncFor waits until the queued jobs ran, at most d.
func (s *snapper) syncFor(d time.Duration) {
	done := make(chan struct{})
	s.enqueue(diffJob{what: "sync", done: done})
	select {
	case <-done:
	case <-time.After(d):
	}
}

// close stops the worker (nothing is emitted after) and removes the private dir.
func (s *snapper) close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	select { // the worker runs what is queued, then stops
	case s.wake <- struct{}{}:
	default:
	}
}

// discard is close for a daemon on its way out: the worker is not waited
// for past wait (it may have snapshots queued), and the private dir goes
// now — xbind is not there to remove it later.
func (s *snapper) discard(wait time.Duration) {
	if s == nil {
		return
	}
	s.close()
	select {
	case <-s.stopped:
	case <-time.After(wait):
	}
	s.removeDirs()
}

func (s *snapper) run() {
	defer close(s.stopped)
	defer s.removeDirs()
	for {
		if j, ok := s.take(); ok {
			s.do(j)
			continue
		}
		s.mu.Lock()
		closed := s.closed
		s.mu.Unlock()
		if closed {
			return
		}
		<-s.wake
	}
}

// do runs one job (the worker goroutine).
func (s *snapper) do(j diffJob) {
	if j.what == "sync" {
		close(j.done)
		return
	}
	s.mu.Lock()
	off := s.off
	s.mu.Unlock()
	if off {
		s.settle(j.key())
		return
	}
	if len(s.beside) > 0 {
		s.doEach(j)
		return
	}
	tree, err := s.snapshot()
	if err != nil {
		slog.Warn("agent diffs off for this session: snapshot failed", "tile", s.work, "err", err)
		s.mu.Lock()
		s.off = true
		s.mu.Unlock()
		s.settle(j.key())
		return
	}
	from := s.prev
	s.prev = tree
	switch j.what {
	case "base":
		s.base = tree
	case "tool":
		if from != "" && from != tree {
			// remembered before it is reported: a client asks for the
			// full patch when it sees the event
			s.remember("tool:"+j.id, from, tree)
			for _, id := range j.also {
				s.remember("tool:"+id, from, tree)
			}
			if j.emit {
				s.report(map[string]any{"toolCallId": j.id}, from, tree, toolPatchCap)
			}
		}
	case "turn":
		if s.base != "" && s.base != tree {
			s.remember("turn:"+strconv.FormatInt(j.turn, 10), s.base, tree)
			s.report(map[string]any{"turn": j.turn}, s.base, tree, turnPatchCap)
		}
		s.base = tree
	}
	s.settle(j.key()) // reported (logged) or nothing to report
}

func (s *snapper) snapshot() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), diffTimeout)
	defer cancel()
	if _, err := s.git(ctx, "add", "-A", "--ignore-errors", "."); err != nil {
		// --ignore-errors: an unreadable file is skipped, but git still exits 1
		if ctx.Err() != nil {
			return "", err
		}
	}
	out, err := s.git(ctx, "write-tree")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// report emits files.changed for from→to: the per-file list (status and
// line counts, uncapped up to maxChanges) and the patch (capped).
//
// Each step is a confined git run with a budget of its own (diffTimeout):
// on a loaded machine a run takes seconds, and steps that shared one
// budget left the last ones without — a card with no counts and an empty
// patch, read as nothing written. A step that fails never reads as "no
// changes": a list that couldn't be made is a card with an error, counts
// or a patch that couldn't be made mark the patch truncated (a client then
// asks GET …/diff for it).
func (s *snapper) report(d map[string]any, from, to string, capBytes int) {
	changes, counted, err := s.changes(from, to)
	if err != nil {
		d["changes"] = []FileChange{}
		d["patch"] = map[string]any{"format": "git_patch", "text": "", "truncated": true}
		d["error"] = "the changed files could not be listed: " + err.Error()
		s.emitUnlessClosed(d)
		return
	}
	if len(changes) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), diffTimeout)
	defer cancel()
	patch, perr := s.gitShown(ctx, capBytes+1, "diff-tree", "-r", "-M", "-p", "--no-color", "--no-ext-diff", "--no-textconv", from, to)
	truncated := perr != nil || !counted
	if len(patch) > capBytes {
		patch, truncated = patch[:capBytes], true
		if i := bytes.LastIndexByte(patch, '\n'); i > 0 {
			patch = patch[:i+1]
		}
	}
	d["changes"] = changes
	d["patch"] = map[string]any{"format": "git_patch", "text": string(patch), "truncated": truncated}
	s.emitUnlessClosed(d)
}

func (s *snapper) emitUnlessClosed(d map[string]any) {
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if !closed {
		s.emit(agent.New(EvFilesChanged, d))
	}
}

// changes lists from→to's files with their line counts; counted is false
// when the counts couldn't be read (the list stands, its counts are 0).
func (s *snapper) changes(from, to string) (out []FileChange, counted bool, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), diffTimeout)
	defer cancel()
	ns, err := s.gitShown(ctx, changesMax, "diff-tree", "-r", "-M", "-z", "--name-status", from, to)
	if err != nil {
		return nil, false, err
	}
	idx := map[string]int{}
	f := strings.Split(strings.TrimSuffix(string(ns), "\x00"), "\x00")
	for i := 0; i < len(f) && len(out) < maxChanges; i++ {
		st := f[i]
		if st == "" || i+1 >= len(f) {
			continue
		}
		c := FileChange{Path: f[i+1]}
		i++
		switch st[0] {
		case 'A':
			c.Status = "added"
		case 'D':
			c.Status = "deleted"
		case 'T':
			c.Status = "typechange"
		case 'R', 'C':
			if i+1 >= len(f) {
				continue
			}
			c.OldPath, c.Path, c.Status = c.Path, f[i+1], "renamed"
			i++
		default:
			c.Status = "modified"
		}
		idx[c.Path] = len(out)
		out = append(out, c)
	}
	nctx, ncancel := context.WithTimeout(context.Background(), diffTimeout)
	defer ncancel()
	num, err := s.gitShown(nctx, changesMax, "diff-tree", "-r", "-M", "-z", "--numstat", from, to)
	if err != nil {
		return out, false, nil
	}
	// "add\tdel\tpath\0", or "add\tdel\t\0old\0new\0" for a rename; "-" = binary.
	// The records come in name-status's order: only as many are read as
	// it listed, so a record changesMax cut into is never one of them.
	f = strings.Split(string(num), "\x00")
	for i, n := 0, 0; i < len(f) && n < len(out); i++ {
		parts := strings.SplitN(f[i], "\t", 3)
		if len(parts) != 3 {
			continue
		}
		n++
		path := parts[2]
		if path == "" && i+2 < len(f) {
			path = f[i+2]
			i += 2
		}
		j, ok := idx[path]
		if !ok {
			continue
		}
		if parts[0] == "-" {
			out[j].Binary = true
			continue
		}
		out[j].Add, _ = strconv.Atoi(parts[0])
		out[j].Del, _ = strconv.Atoi(parts[1])
	}
	return out, true, nil
}
