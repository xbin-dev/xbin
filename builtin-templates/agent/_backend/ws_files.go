// ws_files.go — session files (D379; docs/workspace-agent.md §Plans,
// "Session files"): text files of ONE workspace conversation, named by the
// model (plan.json, brief-crm.md), that it writes once and then uses or
// changes by reference — plan_propose {from}, tile_call {body_from} — so a
// large plan is dry-run, mended and proposed without being sent again. The
// owner: "dry run huge plans then quickly iterate, re-dry-run and then run
// for real without rewriting constantly"; then, of plan drafts with a tool
// of their own: "general session files make more sense, less new tools and
// more general". The tools: ws_tools_files.go.
//
// A file is the model's working copy and nothing more. What a person
// reviews is xbind's description of what was actually proposed or asked: a
// file's names are resolved again on every use, exactly as inline
// arguments', it is never shown to anyone as the plan, and nothing is
// proposed, asked or applied by writing or editing one. It holds only what
// this conversation's own tool calls hold in its transcript (file_write's
// and file_edit's arguments, an inline plan_propose's); only this
// conversation's tools read it (every query here is scoped by the run and
// its owner); and what they answer goes back into that transcript, to that
// conversation's model — which moves to another model only as the whole
// conversation does, under the orgs' rules that hold the transcript. So —
// unlike a notebook page, which other sessions read and which therefore
// carries the orgs whose data it holds (ws_notebook.go) — it carries
// nothing to another session or model, and needs no stamp.
//
// Rows in the person's own database (ws_files), never files on disk:
// nothing walks the workspace. Limits: wsSessFileBytes a file,
// wsSessFilesMax files and wsSessFilesBytes a conversation. A file a
// request was made from is HELD for that request: kept while it waits
// (wsWaitStates), deleted the moment it is decided, withdrawn, expired or
// replaced from another file (wsSettled); a file not held and not used for
// a day goes; a conversation's files go with it (wsRunDeleted). The sweep is
// SQL: on every file read and write, on each reconcile pass (ws_notify.go)
// and at start. (A development build's ws_drafts table, D379's first form,
// is left as it is, unused.)
package main

import (
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const (
	wsSessFileBytes  = 256 << 10 // a file (as xbind takes a plan's or a call's body)
	wsSessFilesMax   = 16        // files a conversation keeps
	wsSessFilesBytes = 1 << 20   // and their bytes together
	wsSessFileIdle   = 24 * time.Hour
)

// wsSessFileNameOK is what a session file may be called.
var wsSessFileNameOK = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// wsSessFileClock is the files' clock in unix ms (0: the real one) — the
// tests drive it.
var wsSessFileClock atomic.Int64

func wsSessFileNow() int64 {
	if t := wsSessFileClock.Load(); t != 0 {
		return t
	}
	return nowMs()
}

// wsSessFile is one session file: its name, its text, the request made
// from it while that waits (0: none) and when it was last used.
type wsSessFile struct {
	Name    string
	Text    string
	Bytes   int
	Request int64
	Used    int64
	Auto    bool // kept unasked (an inline plan); the model hasn't written or edited it since
}

// wsSessFileName is name as a file's name, or why it can't be one.
func wsSessFileName(name string) (string, error) {
	n := strings.TrimSpace(name)
	if !wsSessFileNameOK.MatchString(n) {
		if n == "" {
			return "", errors.New("name: the file's name (plan.json, brief-crm.md)")
		}
		return "", fmt.Errorf("name %q: lowercase letters, digits, '.', '_' and '-', starting with a letter or digit, at most 64 (plan.json, brief-crm.md)", clip(n, 70))
	}
	return n, nil
}

// wsSweepSessFiles deletes what has gone: a file not held and not used for
// a day, and a held one whose request no longer waits (wsWaitStates:
// wsSettled deletes it at once; this is for a decision this backend
// recorded without it).
func (d *DB) wsSweepSessFiles() {
	_, _ = d.q.Exec(`DELETE FROM ws_files WHERE request_id=0 AND used_ms < ?`, wsSessFileNow()-wsSessFileIdle.Milliseconds())
	_, _ = d.q.Exec(`DELETE FROM ws_files WHERE request_id<>0 AND NOT EXISTS (SELECT 1 FROM ws_requests r
		WHERE r.id=ws_files.request_id AND r.run_id=ws_files.run_id AND r.state IN (` + wsWaitStatesSQL() + `))`)
}

// wsSessFilesEnded: the request a file was held for no longer waits —
// decided, withdrawn, expired, or replaced (wsSettled).
func (d *DB) wsSessFilesEnded(runID, requestID int64) {
	_, _ = d.q.Exec(`DELETE FROM ws_files WHERE run_id=? AND request_id=?`, runID, requestID)
}

const wsSessFileCols = `name, text, bytes, request_id, used_ms, auto`

func scanSessFile(sc interface{ Scan(...any) error }) (*wsSessFile, error) {
	var f wsSessFile
	if err := sc.Scan(&f.Name, &f.Text, &f.Bytes, &f.Request, &f.Used, &f.Auto); err != nil {
		return nil, err
	}
	return &f, nil
}

// wsSessFiles are s's files (name order), swept first; text left out
// unless withText.
func (d *DB) wsSessFiles(s *wsSession) []wsSessFile {
	d.wsSweepSessFiles()
	rows, err := d.q.Query(`SELECT `+wsSessFileCols+` FROM ws_files WHERE run_id=? AND owner=? ORDER BY name`, s.Run, s.Owner)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []wsSessFile
	for rows.Next() {
		if f, err := scanSessFile(rows); err == nil {
			f.Text = ""
			out = append(out, *f)
		}
	}
	return out
}

// wsSessFileNames are s's files' names, in order.
func (d *DB) wsSessFileNames(s *wsSession) []string {
	var out []string
	for _, f := range d.wsSessFiles(s) {
		out = append(out, f.Name)
	}
	return out
}

// wsSessFileOf is s's file of that name, its use noted (it is kept a day
// from now); an error in words when this conversation has none.
func (d *DB) wsSessFileOf(s *wsSession, name string) (*wsSessFile, error) {
	n, err := wsSessFileName(name)
	if err != nil {
		return nil, err
	}
	d.wsSweepSessFiles()
	f, err := scanSessFile(d.q.QueryRow(`SELECT `+wsSessFileCols+` FROM ws_files WHERE run_id=? AND owner=? AND name=?`, s.Run, s.Owner, n))
	if errors.Is(err, sql.ErrNoRows) {
		have := " (it has none: file_write makes one)"
		if names := d.wsSessFileNames(s); len(names) > 0 {
			have = " (it has " + strings.Join(names, ", ") + ")"
		}
		return nil, fmt.Errorf("there is no session file %s in this conversation%s: a file goes once the request made from it is decided, withdrawn or expired, and after 24 h unused", n, have)
	}
	if err != nil {
		return nil, err
	}
	f.Used = wsSessFileNow()
	_, _ = d.q.Exec(`UPDATE ws_files SET used_ms=? WHERE run_id=? AND owner=? AND name=?`, f.Used, s.Run, s.Owner, n)
	return f, nil
}

// errWsSessFilesFull: the files that are held fill the conversation's room.
var errWsSessFilesFull = fmt.Errorf("this conversation's session files are full (at most %d files and %d KiB together), and those that would make room are held for requests that wait for your person: nothing was written", wsSessFilesMax, wsSessFilesBytes>>10)

// wsRoomFor makes room in s's files for a file name of size bytes, inside
// t's transaction: the files not held, unused longest, deleted until it
// fits. → their names, or errWsSessFilesFull (nothing deleted).
func (t *DB) wsRoomFor(s *wsSession, name string, size int) ([]string, error) {
	type row struct {
		name  string
		bytes int
		held  bool
	}
	rows, err := t.q.Query(`SELECT name, bytes, request_id<>0 FROM ws_files WHERE run_id=? AND owner=? AND name<>? ORDER BY used_ms, name`, s.Run, s.Owner, name)
	if err != nil {
		return nil, err
	}
	var others []row
	count, total := 1, size
	for rows.Next() {
		var r row
		if rows.Scan(&r.name, &r.bytes, &r.held) == nil {
			others = append(others, r)
			count, total = count+1, total+r.bytes
		}
	}
	rows.Close()
	var gone []string
	for _, r := range others {
		if count <= wsSessFilesMax && total <= wsSessFilesBytes {
			break
		}
		if !r.held {
			gone = append(gone, r.name)
			count, total = count-1, total-r.bytes
		}
	}
	if count > wsSessFilesMax || total > wsSessFilesBytes {
		return nil, errWsSessFilesFull
	}
	for _, n := range gone {
		if _, err := t.q.Exec(`DELETE FROM ws_files WHERE run_id=? AND owner=? AND name=?`, s.Run, s.Owner, n); err != nil {
			return nil, err
		}
	}
	return gone, nil
}

// wsPutSessFile makes or replaces s's file name with text (file_write; a
// replaced file keeps its hold). → whether it is new, its size before
// (replaced), and the files that went to make room.
func (d *DB) wsPutSessFile(s *wsSession, name, text string) (made bool, before int, gone []string, err error) {
	if len(text) > wsSessFileBytes {
		return false, 0, nil, fmt.Errorf("text: %d KiB, and a session file holds at most %d KiB: nothing was written", len(text)>>10, wsSessFileBytes>>10)
	}
	d.wsSweepSessFiles()
	err = d.Tx(func(t *DB) error {
		var b sql.NullInt64
		_ = t.q.QueryRow(`SELECT bytes FROM ws_files WHERE run_id=? AND owner=? AND name=?`, s.Run, s.Owner, name).Scan(&b)
		made, before = !b.Valid, int(b.Int64)
		var err error
		if gone, err = t.wsRoomFor(s, name, len(text)); err != nil {
			return err
		}
		now := wsSessFileNow()
		_, err = t.q.Exec(`INSERT INTO ws_files (run_id, owner, name, text, bytes, created_ms, used_ms) VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(run_id, name) DO UPDATE SET text=excluded.text, bytes=excluded.bytes, used_ms=excluded.used_ms, auto=0 WHERE ws_files.owner=excluded.owner`,
			s.Run, s.Owner, name, text, len(text), now, now)
		return err
	})
	return made, before, gone, err
}

// wsEditSessFile keeps f's changed text (file_edit): refused over the
// caps, and nothing changes. Nothing is deleted to make room for an edit.
func (d *DB) wsEditSessFile(s *wsSession, f *wsSessFile, text string) error {
	if len(text) > wsSessFileBytes {
		return fmt.Errorf("%s would be %d KiB, and a session file holds at most %d KiB: nothing was changed", f.Name, len(text)>>10, wsSessFileBytes>>10)
	}
	if others := d.wsOne(`SELECT COALESCE(SUM(bytes),0) FROM ws_files WHERE run_id=? AND owner=? AND name<>?`, s.Run, s.Owner, f.Name); int(others)+len(text) > wsSessFilesBytes {
		return fmt.Errorf("this conversation's session files would pass %d KiB together: nothing was changed", wsSessFilesBytes>>10)
	}
	f.Used = wsSessFileNow()
	res, err := d.q.Exec(`UPDATE ws_files SET text=?, bytes=?, used_ms=?, auto=0 WHERE run_id=? AND owner=? AND name=?`, text, len(text), f.Used, s.Run, s.Owner, f.Name)
	if err != nil {
		return err
	}
	if k, _ := res.RowsAffected(); k != 1 {
		return fmt.Errorf("%s is gone meanwhile (the request it was held for was decided): nothing was changed", f.Name)
	}
	f.Text, f.Bytes, f.Auto = text, len(text), false
	return nil
}

// wsKeepPlanFile keeps text — an inline plan, laid out (wsPlanFileText) —
// as a new file of s's conversation, plan-<n>.json, n never given twice in
// one conversation. nil when it isn't kept, with why ("" — over the size
// cap, which xbind refuses anyway).
func (d *DB) wsKeepPlanFile(s *wsSession, text string) (*wsSessFile, string, error) {
	if len(text) > wsSessFileBytes {
		return nil, "", nil
	}
	d.wsSweepSessFiles()
	var out *wsSessFile
	why := ""
	err := d.Tx(func(t *DB) error {
		var name string
		for {
			var n int
			if err := t.q.QueryRow(`UPDATE ws_sessions SET kept_plans=kept_plans+1 WHERE run_id=? AND owner=? RETURNING kept_plans`, s.Run, s.Owner).Scan(&n); err != nil {
				return err
			}
			name = "plan-" + strconv.Itoa(n) + ".json"
			if t.wsOne(`SELECT 1 FROM ws_files WHERE run_id=? AND name=?`, s.Run, name) != 1 { // (a name the model gave a file of its own is skipped)
				break
			}
		}
		gone, err := t.wsRoomFor(s, name, len(text))
		if errors.Is(err, errWsSessFilesFull) {
			why = "Not kept as a session file: this conversation's files are full, and those that would make room are held for requests that wait for your person."
			return nil
		}
		if err != nil {
			return err
		}
		now := wsSessFileNow()
		if _, err := t.q.Exec(`INSERT INTO ws_files (run_id, owner, name, text, bytes, auto, created_ms, used_ms) VALUES (?, ?, ?, ?, ?, 1, ?, ?)`,
			s.Run, s.Owner, name, text, len(text), now, now); err != nil {
			return err
		}
		out = &wsSessFile{Name: name, Text: text, Bytes: len(text), Used: now, Auto: true}
		if len(gone) > 0 {
			why = "(" + strings.Join(gone, ", ") + ", unused longest, made room.)"
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	return out, why, nil
}

// wsBindSessFile holds f for the request made from it — the file as the
// call used it (f.Text), whatever became of its row meanwhile: a file whose
// request is replaced from itself has that request withdrawn by xbind in
// the same step, and xbind's word of it may reach this backend (the settle,
// which deletes the file held for it) before this bind or after. Either
// order ends the same: the row is written whole, not updated. Only a
// request that no longer waits by now (decided that fast) takes the file
// with it, as its settle would have. → held.
func (d *DB) wsBindSessFile(s *wsSession, f *wsSessFile, requestID int64) bool {
	now, bound := wsSessFileNow(), false
	err := d.Tx(func(t *DB) error {
		if t.wsOne(`SELECT 1 FROM ws_requests WHERE id=? AND run_id=? AND state IN (`+wsWaitStatesSQL()+`)`, requestID, s.Run) != 1 {
			_, err := t.q.Exec(`DELETE FROM ws_files WHERE run_id=? AND owner=? AND name=?`, s.Run, s.Owner, f.Name)
			return err
		}
		if _, err := t.q.Exec(`INSERT INTO ws_files (run_id, owner, name, text, bytes, auto, request_id, created_ms, used_ms) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(run_id, name) DO UPDATE SET text=excluded.text, bytes=excluded.bytes, request_id=excluded.request_id, used_ms=excluded.used_ms WHERE ws_files.owner=excluded.owner`,
			s.Run, s.Owner, f.Name, f.Text, len(f.Text), f.Auto, requestID, now, now); err != nil {
			return err
		}
		bound = true
		return nil
	})
	if err != nil || !bound {
		return false
	}
	f.Request, f.Used = requestID, now
	return true
}

// wsRestoreSessFile keeps f again, not held, as the call holds it: its row
// went during a call that used it and made no request — the settle of the
// request it was held for landed between the call's read of the file and
// its end (that request was decided or withdrawn meanwhile). The model was
// using it, so it is kept, as any file not held is. → kept.
func (d *DB) wsRestoreSessFile(s *wsSession, f *wsSessFile) bool {
	now := wsSessFileNow()
	res, err := d.q.Exec(`INSERT INTO ws_files (run_id, owner, name, text, bytes, auto, request_id, created_ms, used_ms) VALUES (?, ?, ?, ?, ?, ?, 0, ?, ?) ON CONFLICT(run_id, name) DO NOTHING`,
		s.Run, s.Owner, f.Name, f.Text, len(f.Text), f.Auto, now, now)
	if err != nil {
		return false
	}
	if k, _ := res.RowsAffected(); k != 1 {
		return false
	}
	f.Request, f.Used = 0, now
	return true
}

// wsSessFileAge is how long ago ms was, on the files' clock, in a few
// characters: "now", "12 min", "5 h".
func wsSessFileAge(ms int64) string {
	d := time.Duration(wsSessFileNow()-ms) * time.Millisecond
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	}
	return fmt.Sprintf("%d h", int(d.Hours()))
}

// wsSessFilesShown is the most files the per-call block names.
const wsSessFilesShown = 6

// wsSessFilesLines is what the per-call block says of s's files: one line,
// nothing when there are none — each file's name, size, and the request it
// is held for or how long it has been unused (the files a sweep would
// delete are left out; listing one is not a use). Names are the model's
// own, made of wsSessFileNameOK's characters.
func (d *DB) wsSessFilesLines(s *wsSession) string {
	rows, err := d.q.Query(`SELECT name, bytes, request_id, used_ms FROM ws_files WHERE run_id=? AND owner=? AND (request_id<>0 OR used_ms >= ?) ORDER BY name`,
		s.Run, s.Owner, wsSessFileNow()-wsSessFileIdle.Milliseconds())
	if err != nil {
		return ""
	}
	defer rows.Close()
	var parts []string
	n := 0
	for rows.Next() {
		var name string
		var size int
		var req, used int64
		if rows.Scan(&name, &size, &req, &used) != nil {
			continue
		}
		if n++; n > wsSessFilesShown {
			continue
		}
		what := "unused " + wsSessFileAge(used)
		switch {
		case req != 0:
			what = "held for request " + strconv.FormatInt(req, 10)
		case what == "unused now":
			what = "just used"
		}
		parts = append(parts, fmt.Sprintf("%s %s, %s", name, humanBytes(size), what))
	}
	if n == 0 {
		return ""
	}
	if n > wsSessFilesShown {
		parts = append(parts, fmt.Sprintf("and %d more", n-wsSessFilesShown))
	}
	return "Your session files (file_read reads one): " + strings.Join(parts, "; ") + ".\n"
}
