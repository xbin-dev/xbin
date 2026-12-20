// ws_announce.go — what a turn files is announced when the turn ends (xbin
// D383; docs/protocol/delegation.md §To be announced).
//
// The model may withdraw or replace what it files until its turn ends
// (D265), and xbin's chrome holds the turn's filings till then (D381); the
// phone's notification of one offered Deny and Allow once three seconds
// after filing — a person could decide what was about to change. xbind
// keeps no record of turns: this backend runs them. So:
//
//   - a filing made by a tool call of a running turn carries the mark
//     (`?announce=turn`, wsFilingPath): xbind lists it at once and holds
//     its notification. What the person's own clicks file here — a brief's
//     Start, an edited brief asked again, a start confirmed on its card that
//     xbind wants approved after all — is made by no turn: no mark, notified
//     at filing as before;
//   - its row says it waits to be announced (ws_requests.announce) only
//     when xbind's answer carries announceBy: an xbind before D383 reads no
//     mark and notifies at filing, and then there is nothing to announce;
//   - when the turn ends — however: answered, finished, an error, the cap,
//     a cancel or an interrupt (turnEndHooks: endTurnTx, stopRun, a coding
//     agent's end; a halt cancels the run) — or parks on its person
//     (waiting_input: an ask, a tool's approval), one POST
//     /delegate/announce names what it filed so (wsAnnounceDue);
//   - a row stays marked until xbind took the word, so one that didn't
//     reach xbind goes at the conversation's next turn end, or from the
//     next backend at its start (wsAnnounceLeft): a turn survives a handoff
//     — the successor carries it on, and its end announces from the same
//     rows — and a backend that never comes back is what xbind's bound
//     (10 minutes after filing) is for. A pause or a switch-off is xbind's
//     to announce: the gate refuses this backend everything then.
package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// wsAnnounceMark is the query a turn's filing carries.
const wsAnnounceMark = "announce=turn"

// wsAnnounceMax is the most ids one announcement names (xbind's bound).
const wsAnnounceMax = 64

func init() {
	turnEndHooks = append(turnEndHooks, func(t *DB, run *Run, _, _, _ string) { wsAnnounceDue(t, run.ID) })
	runStatusHooks = append(runStatusHooks, func(t *DB, runID int64, status string) {
		if status == statusWaiting { // parked on its person: the agent waits, and changes nothing until they answer
			wsAnnounceDue(t, runID)
		}
	})
}

// wsTurnFiling: a filing made under ctx is a running turn's — a tool call of
// the turn makes it, and the turn may still withdraw or replace it.
func wsTurnFiling(ctx context.Context) bool { return toolCallOf(ctx) != "" }

// wsFilingPath is a filing route's path, with the mark when ctx is a turn's.
func wsFilingPath(ctx context.Context, path string) string {
	if !wsTurnFiling(ctx) {
		return path
	}
	if strings.Contains(path, "?") {
		return path + "&" + wsAnnounceMark
	}
	return path + "?" + wsAnnounceMark
}

// wsAnnounced is what xbind answered an announcement: the ids that were
// this conversation's own, and the rest.
type wsAnnounced struct {
	Requests   []string `json:"requests"`
	Changesets []string `json:"changesets"`
	Unknown    []string `json:"unknown"`
}

// wsAnnounceDue: run's turn ended, or parked on its person — what it filed
// to be announced is, once the transaction that says so commits. The rows
// are read here, inside it: a filing of a turn that starts right after is
// that turn's.
func wsAnnounceDue(t *DB, runID int64) {
	if !wsMode() || t == nil {
		return
	}
	ids := scanIDs(t.q.Query(`SELECT id FROM ws_requests WHERE run_id=? AND announce=1 ORDER BY id`, runID))
	if len(ids) == 0 {
		return
	}
	t.AfterCommit(func() {
		if ag := projAg(); ag != nil {
			go ag.wsAnnounce(runID, ids)
		}
	})
}

// wsAnnounce tells xbind that the turn which filed rows ids of run is over,
// under the conversation's handle. A row is unmarked once xbind took the
// word, or refused it for good (an id not this handle's, a route an older
// xbind doesn't serve); one that didn't reach xbind stays marked for the
// next turn end or the next backend.
func (ag *Agent) wsAnnounce(runID int64, ids []int64) {
	s, err := ag.db.wsSession(runID)
	if err != nil || s.Handle == "" {
		return // no handle to say it under: xbind's bound announces it
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for len(ids) > 0 {
		n := min(len(ids), wsAnnounceMax)
		part := ids[:n]
		ids = ids[n:]
		var reqs, sets []string
		var marked []int64
		for _, id := range part {
			r, err := ag.db.wsReq(id)
			if err != nil || wsLocalRef(r.Ref) {
				continue
			}
			marked = append(marked, id)
			if r.Kind == wsReqChangeSet {
				sets = append(sets, r.Ref)
			} else {
				reqs = append(reqs, r.Ref)
			}
		}
		if len(marked) == 0 {
			continue
		}
		if _, err := wsX.Announce(ctx, s.Handle, reqs, sets); err != nil && !wsAnnounceSettled(err) {
			return // not reached: the rows stay marked
		}
		for _, id := range marked {
			_, _ = ag.db.q.Exec(`UPDATE ws_requests SET announce=0 WHERE id=?`, id)
		}
	}
}

// wsAnnounceSettled: xbind answered the announcement so that sending it
// again changes nothing — a refusal of the call itself (a route an older
// xbind doesn't serve, a handle it no longer knows, the agent stopped:
// then xbind announces it itself).
func wsAnnounceSettled(err error) bool {
	var de *xbin.DelegateError
	return errors.Is(err, errWsUnavailable) || errors.As(err, &de) && de.Status >= 400 && de.Status < 500 && de.Status != http.StatusTooManyRequests
}

// wsAnnounceLeft announces, at this backend's start, what a turn that has
// ended filed and nobody announced — the previous backend stopped between
// the turn's end and its word. A turn still running is carried on here,
// and its end announces it.
func (ag *Agent) wsAnnounceLeft() {
	runs := scanIDs(ag.db.q.Query(`SELECT DISTINCT q.run_id FROM ws_requests q JOIN runs r ON r.id = q.run_id
		WHERE q.announce=1 AND r.status NOT IN ('running','awaiting','sleeping','queued','blocked')`))
	for _, run := range runs {
		ag.wsAnnounce(run, scanIDs(ag.db.q.Query(`SELECT id FROM ws_requests WHERE run_id=? AND announce=1 ORDER BY id`, run)))
	}
}
