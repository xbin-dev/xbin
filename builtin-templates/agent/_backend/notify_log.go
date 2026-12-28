// notify_log.go — what this agent has notified, kept so it can end what it
// said (D347, D438). Every notification it sends — a run waiting for a
// person, a turn that stopped or finished while nobody looked, an
// automation's failure, a project's digest, a notify_user call — is a row of
// notify_log: its ref (the collapse id it was sent with), its person, the
// conversation it opens, whether it waits for them, the level xbind keeps it
// at. Then:
//
//   - a conversation its person reads (POST /runs/{id}/read, or their own
//     message in it) is told to xbind as seen (xbin.ResolveNotification …
//     read): that ends a quiet one, and only marks any other opened. Seeing
//     a thing isn't doing it;
//   - what isn't quiet ends when it is done, and nowhere else here: which is
//     when is said for each kind in notify_ends.go;
//   - the person's own hand puts it away in xbind, which tells nobody.
//
// Only what was sent and still stands is ended, once, and xbind is told
// until it has heard (notify_wire.go): nothing is asked of it for a
// conversation that notified nobody. The rows live 30 days (xbind's
// history), pruned as rows are added; one that stands is kept.
package main

import (
	"database/sql"
	"log"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

const notifyLogSchema = `CREATE TABLE IF NOT EXISTS notify_log (
  id    INTEGER PRIMARY KEY,
  ref   TEXT    NOT NULL,             -- the collapse id it was sent with (its row's ref in the person's inbox)
  user  TEXT    NOT NULL,             -- the person
  root  INTEGER NOT NULL DEFAULT 0,   -- the conversation it opens (0: a project's page)
  run   INTEGER NOT NULL DEFAULT 0,   -- the run whose waiting it is about (needs:<run>; 0 none)
  place TEXT    NOT NULL DEFAULT '',  -- notify_user's budget place: c<root>, or the automation (schedule:<id>, …)
  kind  TEXT    NOT NULL,             -- notify, or the push's kind (question, approval, failed, pr-ready, …)
  asked TEXT    NOT NULL DEFAULT '',  -- notify_user: the level the model asked
  level TEXT    NOT NULL,             -- the level it was sent at ('' not sent)
  needs INTEGER NOT NULL DEFAULT 0,   -- it waits for the person
  state TEXT    NOT NULL DEFAULT '',  -- '' live | pending (raised, to be sent) | sending (both live too) | read (seen) | resolved (done) | over (a later send with its ref took it over) | unsent | refused (xbind's flood bound: unsent)
  at_ms INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS notify_log_root ON notify_log(root, user, state);
CREATE INDEX IF NOT EXISTS notify_log_run ON notify_log(run, needs, state);
CREATE INDEX IF NOT EXISTS notify_log_ref ON notify_log(ref, user, state);
CREATE INDEX IF NOT EXISTS notify_log_place ON notify_log(kind, place, at_ms);
CREATE INDEX IF NOT EXISTS notify_log_user ON notify_log(kind, user, at_ms);`

// notifyLogMore are the columns since D438 (an older build writes rows
// without them: each has a default that says "not known").
var notifyLogMore = []string{
	`title TEXT NOT NULL DEFAULT ''`,    // what it said, for what still stands (standingNote)
	`call TEXT NOT NULL DEFAULT ''`,     // notify_user: the call, whose card says how it is (noteOnCard)
	`kept TEXT NOT NULL DEFAULT ''`,     // the level xbind stored it at ('' not known: level)
	`fp TEXT NOT NULL DEFAULT ''`,       // what it is about: another question of the same run is another thing
	`ended_by TEXT NOT NULL DEFAULT ''`, // who ended it: a person, 'agent' (notify_user done), '' (it came about)
	`ended_ms INTEGER NOT NULL DEFAULT 0`,
	`owed INTEGER NOT NULL DEFAULT 0`, // it is over and xbind hasn't heard (notify_wire.go)
}

// keptSQL is the level a row is kept at in the person's inbox.
const keptSQL = `(CASE WHEN kept='' THEN level ELSE kept END)`

// notifyKeep is how long a row is kept: xbind's history of a person's
// notifications (docs/protocol/notifications.md §Lifetime).
const notifyKeep = 30 * 24 * time.Hour

func init() {
	schemaAdds = append(schemaAdds, func(d *DB) error {
		if _, err := d.q.Exec(notifyLogSchema); err != nil {
			return err
		}
		for _, c := range notifyLogMore {
			_, _ = d.q.Exec(`ALTER TABLE notify_log ADD COLUMN ` + c) // fails harmlessly when there
		}
		return nil
	})
}

// notifyRow is one notification as notify_log keeps it.
type notifyRow struct {
	Ref, User    string
	Root, Run    int64
	Place, Kind  string
	Asked, Level string
	Kept         string // as xbind stored it
	Title, FP    string
	Call         string // notify_user: the call
	Needs        bool
	State        string
	AtMs         int64
}

// The states of a row before it was sent: with what raised it, in the same
// transaction, so that whatever ends it from then on finds it; and on its way.
const (
	notePending = "pending"
	noteSending = "sending"
)

// logNotify writes n's row, in d's handle, before it is sent (n.State;
// settleNotify says what became of it), and rows past notifyKeep go. A handle
// without the feature tables (team: a hosted conversation's) records nothing.
func (d *DB) logNotify(n notifyRow) int64 {
	if !d.features {
		return 0
	}
	if n.AtMs == 0 {
		n.AtMs = nowMs()
	}
	var id int64
	if err := d.q.QueryRow(`INSERT INTO notify_log (ref, user, root, run, place, kind, asked, level, kept, title, fp, needs, state, at_ms)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		n.Ref, n.User, n.Root, n.Run, n.Place, n.Kind, n.Asked, n.Level, n.Kept, n.Title, n.FP, b2i(n.Needs), n.State, n.AtMs).Scan(&id); err != nil {
		log.Printf("notify log: %s to %s: %v", n.Ref, n.User, err)
		return 0
	}
	d.pruneNotes(n.AtMs)
	return id
}

// claimNote takes the pending row id to be sent as n; false: what it says
// ended meanwhile.
func (d *DB) claimNote(id int64, n notifyRow) bool {
	res, err := d.q.Exec(`UPDATE notify_log SET state=?, level=?, needs=?, title=?, fp=? WHERE id=? AND state='pending'`,
		noteSending, n.Level, b2i(n.Needs), n.Title, n.FP, id)
	if err != nil {
		return false
	}
	k, _ := res.RowsAffected()
	return k > 0
}

// dropNote: the pending row id isn't sent (it was told already).
func (d *DB) dropNote(id int64) {
	if id != 0 {
		_, _ = d.q.Exec(`DELETE FROM notify_log WHERE id=? AND state='pending'`, id)
	}
}

// takeOver: the send with ref to user whose row is id takes the earlier ones
// over, as xbind's collapse does — and stands, whatever those were about to be
// told.
func (d *DB) takeOver(ref, user string, id int64) {
	_, _ = d.q.Exec(`UPDATE notify_log SET state='over' WHERE ref=? AND user=? AND id<? AND `+liveNote, ref, user, id)
	_, _ = d.q.Exec(`UPDATE notify_log SET owed=0 WHERE ref=? AND user=? AND id<? AND owed=1`, ref, user, id)
}

// pruneNotes drops the rows past notifyKeep — what stands only after a year:
// it may still be ended, and nobody tells this agent what the person put away.
func (d *DB) pruneNotes(at int64) {
	_, _ = d.q.Exec(`DELETE FROM notify_log WHERE at_ms<? AND (at_ms<? OR owed=0 AND NOT (`+liveNote+` AND `+keptSQL+`<>?))`,
		at-notifyKeep.Milliseconds(), at-(365*24*time.Hour).Milliseconds(), xbin.NotificationQuiet)
}

// scanRefs reads (ref, user) rows.
func scanRefs(rows *sql.Rows, err error) []notifyRef {
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []notifyRef
	for rows.Next() {
		var r notifyRef
		if rows.Scan(&r.ref, &r.user) == nil {
			out = append(out, r)
		}
	}
	return out
}

// notifyRead: user read the conversation root — xbind is told that its
// notifications of theirs were seen, once each: a quiet one is over with it,
// any other stands on, marked opened (D438; on an xbind before it, over too).
// The caller is the person themselves (never an admin viewing as them).
func (ag *Agent) notifyRead(root int64, user string) { ag.notifyReadWhere(user, `root=?`, root) }

// notifyReadWhere is notifyRead for the rows where (and args) lets
// through: an automation's runs, read together (handleAutomationRead).
func (ag *Agent) notifyReadWhere(user, where string, args ...any) {
	if ag == nil || ag.needs == nil || ag.needs.resolve == nil || !person(user) || !ag.db.features {
		return
	}
	args = append([]any{user}, args...)
	var refs []notifyRef
	_ = ag.db.Tx(func(t *DB) error {
		refs = scanRefs(t.q.Query(`SELECT DISTINCT ref, user FROM notify_log WHERE state='' AND user=? AND `+where, args...))
		if len(refs) > 0 {
			_, err := t.q.Exec(`UPDATE notify_log SET state='read' WHERE state='' AND user=? AND `+where, args...)
			return err
		}
		return nil
	})
	ag.needs.resolveRefs(refs, xbin.NotificationRead)
}
