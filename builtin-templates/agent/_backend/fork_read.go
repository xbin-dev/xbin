// fork_read.go — a fork reading what is its source's: the messages compacted
// away before it was made, the sandbox jobs of the calls it holds, the
// session files (D410). And the other way round: what of a fork's rows is
// not its own (a digest, an answer, a trace must not claim them).
package main

import "encoding/json"

// forkOf is what run was forked from (nil: it is no fork).
func (d *DB) forkOf(run int64) *forkOrigin {
	var raw string
	if d.q.QueryRow(`SELECT COALESCE(CASE WHEN parent_id<>0 AND json_valid(config) THEN json_extract(config, '$.fork') END, '')
		FROM runs WHERE id=?`, run).Scan(&raw) != nil || raw == "" {
		return nil
	}
	f := &forkOrigin{}
	if json.Unmarshal([]byte(raw), f) != nil || f.Run == 0 {
		return nil
	}
	return f
}

// ownAfter is SQL for the last seq of run ?'s that is not its own: a
// fork's copies (-1: every message is).
const ownAfter = `COALESCE((SELECT json_extract(config, '$.fork.seq') FROM runs WHERE id=? AND parent_id<>0 AND json_valid(config)), -1)`

// ownMessages is a run's transcript without what a fork started with.
func (d *DB) ownMessages(run int64) ([]*Message, error) {
	return d.queryMessages(`WHERE run_id=? AND seq>`+ownAfter+` ORDER BY seq, id`, run, run)
}

// forkAt is the seq of the assistant message fork run was made at: up to
// there the source's transcript is its history word for word; the results
// after it are its own copies (fork_make.go).
func (d *DB) forkAt(run int64, f *forkOrigin) int {
	at := -1
	_ = d.q.QueryRow(`SELECT COALESCE(MAX(seq), -1) FROM messages WHERE run_id=? AND role='assistant' AND seq<=?`, run, f.Seq).Scan(&at)
	return at
}

// historyPart is one run's messages up to a seq, as part of another's
// history.
type historyPart struct {
	run  int64
	upto int
}

// historyOf are the runs whose rows are run's history: its own, and a
// fork's source up to where it was forked.
func (d *DB) historyOf(run int64) []historyPart {
	parts := []historyPart{{run: run, upto: int(^uint(0) >> 1)}}
	if f := d.forkOf(run); f != nil {
		parts = append(parts, historyPart{run: f.Run, upto: d.forkAt(run, f)})
	}
	return parts
}

// historyMessage is message seq of run as its model knows it: its own row,
// else — a fork, a message from before it — the source's.
func (d *DB) historyMessage(run int64, seq int) (*Message, error) {
	m, err := d.messageBySeq(run, seq)
	if err == nil {
		return m, nil
	}
	if f := d.forkOf(run); f != nil && seq <= f.Seq {
		return d.messageBySeq(f.Run, seq)
	}
	return nil, err
}

// forkJobs are the sandbox jobs of the source's calls that fork run holds
// (live: its transcript), by call: a stub names a job's number.
func (d *DB) forkJobs(run int64, live []*Message, into map[string]int) {
	f := d.forkOf(run)
	if f == nil {
		return
	}
	held := map[string]bool{}
	for _, m := range live {
		if m.Seq > f.Seq || m.Role != "tool" || m.ToolCallID == "" {
			continue
		}
		held[m.ToolCallID] = true
	}
	for call, job := range d.jobsOfCalls(f.Run) {
		if held[call] {
			into[call] = job
		}
	}
}

// filesRun is whose session files run works on: a fork's are its source's,
// read, written and counted as the source's own. (A given file is another
// matter: files_grant.go.)
func (d *DB) filesRun(run int64) int64 {
	if f := d.forkOf(run); f != nil {
		return f.Run
	}
	return run
}

// forkOrigins maps a fork's copied rows, by seq, to the source's: what the
// trace says a request's part came from.
func (d *DB) forkOrigins(f *forkOrigin) map[int]int64 {
	if f == nil {
		return nil
	}
	rows, err := d.q.Query(`SELECT seq, id FROM messages WHERE run_id=? AND seq<=? ORDER BY id`, f.Run, f.Seq)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := map[int]int64{}
	for rows.Next() {
		var seq int
		var id int64
		if rows.Scan(&seq, &id) == nil {
			out[seq] = id
		}
	}
	return out
}

// setForkSeqs is setSeqs for a fork: ids, in this order, take the numbers
// their rows have, each at least one past the one before. A repair of a
// fork's own turns then moves nothing it started with, whose numbers are
// the source's — in stubs, in the task block and for message_get.
func (d *DB) setForkSeqs(run int64, ids []int64) error {
	return d.Tx(func(t *DB) error {
		rows, err := t.q.Query(`SELECT seq FROM messages WHERE run_id=? ORDER BY seq, id`, run)
		if err != nil {
			return err
		}
		var seqs []int
		for rows.Next() {
			var n int
			if err := rows.Scan(&n); err != nil {
				rows.Close()
				return err
			}
			seqs = append(seqs, n)
		}
		rows.Close()
		last := -1
		for i, id := range ids {
			n := last + 1
			if i < len(seqs) {
				n = max(n, seqs[i])
			}
			last = n
			if _, err := t.q.Exec(`UPDATE messages SET seq=? WHERE id=? AND run_id=?`, n, id, run); err != nil {
				return err
			}
		}
		return nil
	})
}

// forkReplNote tells a fork, at the first use of its JavaScript sandbox,
// that what the conversation defined in its own isn't here. Its log isn't
// copied to be replayed: replaying it would write the files its statements
// wrote again, over what the conversation has made of them since.
func (d *DB) forkReplNote(run int64, cfg Config) string {
	if cfg.Fork == nil {
		return ""
	}
	var own, theirs int
	_ = d.q.QueryRow(`SELECT EXISTS(SELECT 1 FROM repl_log WHERE run_id=?), EXISTS(SELECT 1 FROM repl_log WHERE run_id=?)`, run, cfg.Fork.Run).Scan(&own, &theirs)
	if own != 0 || theirs == 0 {
		return ""
	}
	return "[you are a fork: this JavaScript session is your own and starts empty — the variables and functions the conversation defined aren't here; js_run the files that define what you need]"
}
