// tile_kids_files.go — several runs of one session on one tree of files
// (D409): the conversation and its sub-agents read, edit and run commands
// in the same directory at once, so:
//
//   - a write's and an edit's card shows what that call replaced and with
//     what, taken as the file was replaced (localWrote) — not the file as it
//     stood when the call was written and as it stands when it is told, which
//     would credit a neighbour's edit in between to it;
//   - a write replaces a file whole, so one over a file another run changed
//     since this run last saw it is refused: it would undo that change, and
//     neither would know. The refusal says whose it was; after a read the
//     same write goes through. (An edit needs none of this: it is made
//     against the file as it is now, or fails.) What another run's command
//     changed isn't known as its: then the write is made and its result says
//     the file had changed;
//   - a job's output is read from where this run got to (jobReadOff), not
//     from where another did;
//   - a sub-agent's commands end with it (tileLeftJobs).
package main

import (
	"context"
	"fmt"
	"io/fs"
	"log"
	"os"
	"strings"
	"sync"
	"time"
)

// tileChange is a file as a call replaced it.
type tileChange struct {
	old  string
	had  bool // it was there
	now  string
	text bool   // both are texts a diff can show
	tag  string // the file the call left (localMetaTag)
}

// tileFiles is what a session's runs did to its files, by path. An order,
// not a time: clock counts every look and every change.
type tileFiles struct {
	mu    sync.Mutex
	clock int64
	wrote map[string]tileWriteBy        // who changed a file last with write or edit
	seen  map[int64]map[string]tileSeen // by run
	shell map[int64]int64               // a run's last command
	off   map[[2]int64]int64            // {run, job}: how far a run that didn't start the job read it
}

type tileWriteBy struct{ run, at int64 }

type tileSeen struct {
	at  int64
	tag string // the file as it was then
}

func fileTag(path string) string {
	fi, err := os.Lstat(path) // (a file tool's path has its links followed)
	if err != nil {
		return ""
	}
	return localMetaTag(fi)
}

// saw: run has the file as it was at tag (it read it, or wrote it). Never as
// it is by now: what somebody saved since, the run hasn't seen.
func (f *tileFiles) saw(run int64, path, tag string, wrote bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.clock++
	if f.seen == nil {
		f.seen, f.wrote = map[int64]map[string]tileSeen{}, map[string]tileWriteBy{}
	}
	if f.seen[run] == nil {
		f.seen[run] = map[string]tileSeen{}
	}
	f.seen[run][path] = tileSeen{at: f.clock, tag: tag}
	if wrote {
		f.wrote[path] = tileWriteBy{run: run, at: f.clock}
	}
}

// ran: run starts a command, which may change any file.
func (f *tileFiles) ran(run int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.clock++
	if f.shell == nil {
		f.shell = map[int64]int64{}
	}
	f.shell[run] = f.clock
}

// forked: a fork has seen what the conversation it was forked from had.
func (f *tileFiles) forked(from, run int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.seen[from]) == 0 {
		return
	}
	m := make(map[string]tileSeen, len(f.seen[from]))
	for p, s := range f.seen[from] {
		m[p] = s
	}
	f.seen[run] = m
}

// before is what stands between run and a write over path (tag: the file as
// it is, "" none): the run that changed it since run last saw it (0: none), or — changed, but by no
// write or edit known here, while another run used commands — unknown.
func (f *tileFiles) before(run int64, path string) (tag string, by int64, unknown bool) {
	if tag = fileTag(path); tag == "" {
		return "", 0, false // a new file
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.seen[run][path]
	if w := f.wrote[path]; w.run != 0 && w.run != run && w.at > s.at {
		return tag, w.run, false
	}
	if s.tag == "" || s.tag == tag {
		return tag, 0, false
	}
	for r, at := range f.shell {
		if r != run && at > s.at {
			return tag, 0, true
		}
	}
	return tag, 0, false
}

// --- the tools' hooks ---------------------------------------------------------------

// tileSaw: a file tool gave the calling run a file's content, read after st.
func tileSaw(ctx context.Context, path string, st *sbxStat) {
	if ss := tileSessOf(ctx); ss != nil {
		ss.files.saw(ss.callRun(ctx), path, st.ETag, false)
	}
}

// tileRan: the calling run starts a command.
func tileRan(ctx context.Context) {
	if ss := tileSessOf(ctx); ss != nil {
		ss.files.ran(ss.callRun(ctx))
	}
}

// callRun is the run a tool call belongs to.
func (ss *tileSession) callRun(ctx context.Context) int64 {
	if r := sbxCallOf(ctx).run; r != 0 {
		return r
	}
	return ss.root
}

// tileWriteOver is a whole-file write in a session: refused when it would
// undo another run's change the calling run hasn't seen; note is what the
// result of one that is made should say. The write is made against the file
// that was looked at (its etag), so a change in between is looked at again.
func tileWriteOver(ctx context.Context, path string, write func(w sbxWrite) error) (note string, err error) {
	ss := tileSessOf(ctx)
	if ss == nil {
		return "", write(sbxWrite{Mkdirs: true})
	}
	run := ss.callRun(ctx)
	for try := 0; ; try++ {
		tag, by, unknown := ss.files.before(run, path)
		if by != 0 {
			return "", fmt.Errorf("not written: %s changed %s since you last read it, and this write would undo that. Read it, then write it again (or edit just your part)",
				ss.runName(by, run), path)
		}
		err = write(sbxWrite{Mkdirs: true, IfMatch: tag, IfNoneMatch: tag == ""})
		if sbxRefusal(err) == "precondition" && try < 3 {
			continue
		}
		if err == nil && unknown {
			note = fmt.Sprintf("\nNote: %s had changed since you last read it, probably by another agent's command, and this write replaced that version: check that nothing of it is lost.", path)
		}
		return note, err
	}
}

// runName is a run of the session in words the run reading them knows.
func (ss *tileSession) runName(run, reader int64) string {
	switch {
	case run == ss.root:
		return "the conversation you work for"
	case reader == ss.root:
		return fmt.Sprintf("your sub-agent #%d (%s)", run, ss.kidLabel(run))
	}
	return fmt.Sprintf("another sub-agent, #%d (%s),", run, ss.kidLabel(run))
}

// tileWrote is localWrote in a session: a call replaced path, read as it
// was replaced.
func tileWrote(ctx context.Context, path string, c tileChange) {
	ss := tileSessOf(ctx)
	if ss == nil {
		return
	}
	run := ss.callRun(ctx)
	ss.files.saw(run, path, c.tag, true)
	if !c.text {
		return
	}
	ss.tr.mu.Lock()
	defer ss.tr.mu.Unlock()
	if v := ss.tr.view(run); v != nil {
		if st := v.calls[toolCallOf(ctx)]; st != nil {
			st.changed = &c
		}
	}
}

// textOf is a file's bytes as a diff shows them.
func textOf(path string, fi fs.FileInfo) (string, bool) {
	if fi == nil || !fi.Mode().IsRegular() || fi.Size() > tileDiffMax {
		return "", false
	}
	b, err := os.ReadFile(path)
	if err != nil || !isTextBytes(b) {
		return "", false
	}
	return string(b), true
}

// --- jobs ---------------------------------------------------------------------------

// jobReadOff is how far run has read job j: the row's offset is of the run
// that started it; another's is kept while the process runs, from the
// output's start.
func jobReadOff(ctx context.Context, run int64, j *sbxJob) int64 {
	ss := tileSessOf(ctx)
	if ss == nil || run == j.Run {
		return j.ReadOff
	}
	ss.files.mu.Lock()
	defer ss.files.mu.Unlock()
	return ss.files.off[[2]int64{run, int64(j.Job)}]
}

func (ag *Agent) jobReadTo(ctx context.Context, run int64, j *sbxJob, off int64) {
	ss := tileSessOf(ctx)
	if ss == nil || run == j.Run {
		ag.db.jobRead(j, off)
		return
	}
	ss.files.mu.Lock()
	defer ss.files.mu.Unlock()
	if ss.files.off == nil {
		ss.files.off = map[[2]int64]int64{}
	}
	ss.files.off[[2]int64{run, int64(j.Job)}] = off
}

// tileJobLimit is how many commands may run at once: in a session each run
// has the limit to itself (eight sub-agents each run a test), and all of
// them together four times that.
func tileJobLimit(ctx context.Context, running []*sbxJob) (mine []*sbxJob, limit int) {
	ss := tileSessOf(ctx)
	if ss == nil || len(running) >= 4*maxRunningJobs {
		return running, pickInt(ss == nil, maxRunningJobs, 4*maxRunningJobs)
	}
	run := ss.callRun(ctx)
	for _, j := range running {
		if j.Run == run {
			mine = append(mine, j)
		}
	}
	return mine, maxRunningJobs
}

// tileMayKill: a sub-agent stops its own commands alone; the conversation
// any of the session's.
func tileMayKill(ctx context.Context, run *Run, j *sbxJob) error {
	if ss := tileSessOf(ctx); ss == nil || run.ParentID == 0 || j.Run == run.ID {
		return nil
	}
	return fmt.Errorf("job %d isn't yours: another agent of this session started it and is using it", j.Job)
}

func pickInt(one bool, a, b int) int {
	if one {
		return a
	}
	return b
}

// tileLeftJobs: a sub-agent ends, and the commands it left running with it
// — nobody would read them, and they hold ports and the files its siblings
// work on. They are stopped once its end is committed; its answer says
// which, so the conversation starts again what it needs.
func (e *Engine) tileLeftJobs(t *DB, run *Run, result string) string {
	ss := tileSessOf(e.base)
	if ss == nil {
		return result
	}
	jobs := t.runningJobsOf(run.ID)
	if len(jobs) == 0 {
		return result
	}
	var names []string
	for _, j := range jobs {
		if !j.FG { // a call that was cut stops its own
			names = append(names, fmt.Sprintf("job %d (%s)", j.Job, oneLineClip(j.Command, 60)))
		}
	}
	t.AfterCommit(func() {
		ss.tidy.Add(1)
		go func() {
			defer ss.tidy.Done()
			for _, j := range jobs {
				ss.stopJob(j)
			}
		}()
	})
	if p, err := t.getRun(run.ParentID); len(names) == 0 || err == nil && p.Engine == engineWorkflow {
		return result // (a workflow's script reads the answer, which may have to be JSON)
	}
	return strings.TrimSpace(result) + "\n\n[xbin: stopped with the sub-agent, which had left them running: " + strings.Join(names, ", ") + "]"
}

// stopJob stops one job of the session's.
func (ss *tileSession) stopJob(j *sbxJob) {
	ctx, cancel := context.WithTimeout(ss.eng.base, 30*time.Second)
	defer cancel()
	cfg, err := ss.db.runConfig(j.Run)
	var use *sbxUse
	if err == nil {
		ctx = withSbxCall(ctx, sbxCall{run: j.Run, name: "bash_kill"})
		use, err = ss.ag.sandboxUse(ctx, ss.root, cfg, j.Ref)
	}
	if err == nil {
		err = ss.ag.resolveExec(ctx, use, j)
	}
	if err == nil && j.Exec != "" && j.running() {
		_, err = ss.ag.stopJob(ctx, use, j, "", killGrace)
	}
	if err != nil && ctx.Err() == nil {
		log.Printf("xbin agent: stopping job %d of sub-agent #%d: %v", j.Job, j.Run, err)
	}
}
