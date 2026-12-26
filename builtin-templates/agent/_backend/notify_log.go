// notify_log.go — what this agent has notified, kept so it can be taken
// back (D347). Every notification it sends — a run waiting for a person, a
// turn stopped part-way, an automation's failure, a project's digest, a
// notify_user call — is a row of notify_log: its ref (the collapse id it was
// sent with), its person, the conversation it opens, whether it waits for
// them. Then:
//
//   - a conversation its person reads (POST /runs/{id}/read, or their own
//     message in it) marks theirs read in their inbox, on every device
//     (xbin.ResolveNotification … read) — a waiting one stays in the inbox,
//     as xbind keeps it, until it is resolved;
//   - a run that stops waiting for a person — answered, stopped, a new turn
//     — resolves its waiting one for everyone it reached (… resolved);
//   - a deleted conversation resolves all of its own.
//
// Only what was sent and is still live is resolved, once: nothing is asked
// of xbind for a conversation that notified nobody. On an xbind without the
// inbox (no "inbox/1"; a resolve answers ErrNotificationsUnsupported) the
// pushes stay as they were and nothing is asked again for a while — that is
// not a failure. The rows live 30 days (xbind's history), pruned as rows are
// added.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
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
  state TEXT    NOT NULL DEFAULT '',  -- '' live | read | resolved | over (a later send with its ref took it over) | unsent | refused (xbind's flood bound: unsent)
  at_ms INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS notify_log_root ON notify_log(root, user, state);
CREATE INDEX IF NOT EXISTS notify_log_run ON notify_log(run, needs, state);
CREATE INDEX IF NOT EXISTS notify_log_ref ON notify_log(ref, user, state);
CREATE INDEX IF NOT EXISTS notify_log_place ON notify_log(kind, place, at_ms);
CREATE INDEX IF NOT EXISTS notify_log_user ON notify_log(kind, user, at_ms);`

// notifyKeep is how long a row is kept: xbind's history of a person's
// notifications (docs/protocol/notifications.md §Lifetime).
const notifyKeep = 30 * 24 * time.Hour

func init() {
	schemaAdds = append(schemaAdds, func(d *DB) error { _, err := d.q.Exec(notifyLogSchema); return err })
	runStatusHooks = append(runStatusHooks, notifyStatusChanged)
	runDeletedHooks = append(runDeletedHooks, notifyRunDeleted)
}

// notifyRow is one notification as notify_log keeps it.
type notifyRow struct {
	Ref, User    string
	Root, Run    int64
	Place, Kind  string
	Asked, Level string
	Needs        bool
	State        string // '' (sent) or unsent
	AtMs         int64
}

// logNotify records n as sent, in d's handle: an earlier live row of the
// same ref and person is taken over (as xbind's collapse takes its row
// over), and rows past notifyKeep go. A handle without the feature tables
// (team: a hosted conversation's) records nothing.
func (d *DB) logNotify(n notifyRow) int64 {
	if !d.features {
		return 0
	}
	if n.AtMs == 0 {
		n.AtMs = nowMs()
	}
	_, _ = d.q.Exec(`UPDATE notify_log SET state='over' WHERE ref=? AND user=? AND state IN ('', 'read')`, n.Ref, n.User)
	var id int64
	if err := d.q.QueryRow(`INSERT INTO notify_log (ref, user, root, run, place, kind, asked, level, needs, state, at_ms)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		n.Ref, n.User, n.Root, n.Run, n.Place, n.Kind, n.Asked, n.Level, b2i(n.Needs), n.State, n.AtMs).Scan(&id); err != nil {
		log.Printf("notify log: %s to %s: %v", n.Ref, n.User, err)
		return 0
	}
	_, _ = d.q.Exec(`DELETE FROM notify_log WHERE at_ms<?`, n.AtMs-notifyKeep.Milliseconds())
	return id
}

// liveRefs is the distinct refs of the rows where (and args) lets through
// that are still live, with their people.
func (d *DB) liveRefs(where string, args ...any) []notifyRef {
	rows, err := d.q.Query(`SELECT DISTINCT ref, user FROM notify_log WHERE state='' AND `+where, args...)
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

// notifyRef is one notification of one person, by its ref.
type notifyRef struct{ ref, user string }

// notifyRead: user read the conversation root — its notifications of
// theirs that are still unread are read in their inbox, on every device.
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
		refs = t.liveRefs(`user=? AND `+where, args...)
		if len(refs) > 0 {
			_, err := t.q.Exec(`UPDATE notify_log SET state='read' WHERE state='' AND user=? AND `+where, args...)
			return err
		}
		return nil
	})
	ag.needs.resolveRefs(refs, xbin.NotificationRead)
}

// takeAsks takes run's asks down: the live notifications that wait for its
// people, and the one that offers to go on with a turn that stopped part-way
// (it waits for nobody, but a new turn is its answer as well). They read as
// resolved here from now on; the caller resolves the refs at xbind.
func (d *DB) takeAsks(runID int64) []notifyRef {
	const asks = `run=? AND (needs=1 OR kind='` + needUnfinished + `')`
	refs := d.liveRefs(asks+` OR state='read' AND `+asks, runID, runID)
	if len(refs) > 0 {
		_, _ = d.q.Exec(`UPDATE notify_log SET state='resolved' WHERE state IN ('', 'read') AND `+asks, runID)
	}
	return refs
}

// notifyStatusChanged (runStatusHooks): a run that starts a new turn or is
// stopped no longer waits for what its waiting notification asked — that
// one is resolved for everyone it reached, once this commits.
func notifyStatusChanged(t *DB, runID int64, status string) {
	switch status {
	case statusRunning, statusQueued, statusCanceled:
	default:
		return
	}
	if refs := t.takeAsks(runID); len(refs) > 0 {
		t.AfterCommit(func() { resolveLater(refs) })
	}
}

// turnBegan: a resting run starts a new turn — written past setStatus
// (startTurn, a coding agent's prompt), so past its hooks. The last turn's
// "not finished" goes before the row says it runs, and what asked its people
// is answered.
func turnBegan(t *DB, runID int64) {
	if hooksOn(t, runID) {
		judgeStatusChanged(t, runID, statusRunning)
		notifyStatusChanged(t, runID, statusRunning)
	}
}

// notifyRunDeleted (runDeletedHooks): a deleted conversation's notifications
// no longer stand — read or not, they are resolved.
func notifyRunDeleted(t *DB, runID int64) error {
	rows, err := t.q.Query(`SELECT DISTINCT ref, user FROM notify_log WHERE state IN ('', 'read') AND (root=? OR run=?)`, runID, runID)
	if err != nil {
		return nil
	}
	var refs []notifyRef
	for rows.Next() {
		var r notifyRef
		if rows.Scan(&r.ref, &r.user) == nil {
			refs = append(refs, r)
		}
	}
	rows.Close()
	if len(refs) == 0 {
		return nil
	}
	if _, err := t.q.Exec(`UPDATE notify_log SET state='resolved' WHERE state IN ('', 'read') AND (root=? OR run=?)`, runID, runID); err != nil {
		return err
	}
	t.AfterCommit(func() { resolveLater(refs) })
	return nil
}

// resolveLater resolves refs through the agent's pusher (a hook has no
// agent of its own: the project worker's, as the digests use).
func resolveLater(refs []notifyRef) {
	if ag := projAg(); ag != nil && ag.needs != nil {
		ag.needs.resolveRefs(refs, xbin.NotificationResolved)
	}
}

// resolveRefs tells xbind, in the background, that refs no longer stand
// (resolved: for everyone it reached) or were read by their person (read).
// An xbind without the inbox is asked nothing more for noInboxPause.
func (p *needsPusher) resolveRefs(refs []notifyRef, state string) {
	if p == nil || p.resolve == nil || len(refs) == 0 || p.inboxGone() {
		return
	}
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		for _, r := range refs {
			user := r.user
			if state == xbin.NotificationResolved {
				user = "" // everyone it reached (xbind keeps who holds the ref)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			err := p.resolve(ctx, user, r.ref, state)
			cancel()
			switch {
			case errors.Is(err, xbin.ErrNotificationsUnsupported):
				p.markInboxGone()
				return
			case err != nil:
				log.Printf("notify resolve: %s (%s): %v", r.ref, state, err)
			}
		}
	}()
}

// noInboxPause is how long an xbind that answered "no inbox" is asked
// nothing (an upgrade under a running agent is noticed after it).
const noInboxPause = 10 * time.Minute

func (p *needsPusher) markInboxGone() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.inboxAt, p.inboxUp = p.now(), false
}

// inboxGone: xbind said, lately, that it keeps no inbox.
func (p *needsPusher) inboxGone() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.inboxAt.IsZero() && !p.inboxUp && p.now().Sub(p.inboxAt) < noInboxPause
}

// hasInbox: xbind keeps each person's notification inbox ("inbox/1"),
// asked at most once per noInboxPause (p.probe; nil: assumed).
func (p *needsPusher) hasInbox(ctx context.Context) bool {
	p.mu.Lock()
	if !p.inboxAt.IsZero() && p.now().Sub(p.inboxAt) < noInboxPause {
		up := p.inboxUp
		p.mu.Unlock()
		return up
	}
	probe := p.probe
	p.mu.Unlock()
	up := true
	if probe != nil {
		var ok bool
		if up, ok = probe(ctx); !ok {
			return true // not known (xbind didn't answer): as if it did; asked again next time
		}
	}
	p.mu.Lock()
	p.inboxAt, p.inboxUp = p.now(), up
	p.mu.Unlock()
	return up
}

// probeInbox asks xbind's GET /whoami whether it keeps the inbox
// (features "inbox/1"); ok false: it didn't answer.
func probeInbox(ctx context.Context) (up, ok bool) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://xbin/api/xbin/whoami", nil)
	if err != nil {
		return false, false
	}
	resp, err := xbin.Client().Do(req)
	if err != nil {
		return false, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, false
	}
	var who struct {
		Features []string `json:"features"`
	}
	if json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 1<<20)).Decode(&who) != nil {
		return false, false
	}
	return hasStr(who.Features, "inbox/1"), true
}

// notifyWait waits for the pusher's background resolves (tests).
func (p *needsPusher) notifyWait() { p.wg.Wait() }
