package delegation

// replace.go — an agent taking back or changing what it filed (D265).
//
// An approval binds exact content, so a person's agent never edits what
// waits for its person: it WITHDRAWS it, or REPLACES it — files a new
// request (a new proposal) that names the one it replaces, and xbind
// withdraws that one in the same step, under the same lock, before anyone
// can read the two side by side. Nothing the person decided of the old one
// carries over: its approved, unused ticket ends with it. Only what still
// waits for the person is withdrawn or replaced — a request pending,
// approved and unused, or a start that failed and may be tried again; a
// proposal nobody decided — and only the agent's own: filed by the same
// agent (holder) for the same person. What it replaces is said in xbind's
// words (Replacement.Line), never the agent's.

import (
	"fmt"
	"time"
)

// Replacement is what a request or a proposal replaced: the earlier one's
// id and when it was filed, and xbind's sentence for the person.
type Replacement struct {
	ID      string    `json:"id"`
	Created time.Time `json:"created"`
	Line    string    `json:"line"`
}

// xbind's words for a replacement, shown on the person's sheet and review.
const (
	ReplacesRequestLine = "This replaces an earlier request from your agent, which is now withdrawn: nothing you allowed for that one carries over."
	ReplacesSetLine     = "This replaces an earlier proposal from your agent, which is now withdrawn."
)

// NotOpenError: the request or proposal a withdrawal or a replacement names
// no longer waits for its person — State says what became of it. It is
// ErrNotPending (a request) or ErrSetNotOpen (a change set).
type NotOpenError struct {
	ID, State string
	Decided   time.Time
	set       bool
}

func (e *NotOpenError) Error() string {
	what := "request"
	if e.set {
		what = "proposal"
	}
	return fmt.Sprintf("%s %s no longer waits for its person: it is %s", what, e.ID, e.State)
}

func (e *NotOpenError) Is(target error) bool {
	return e.set && target == ErrSetNotOpen || !e.set && target == ErrNotPending
}

// withdrawable reports a request that still waits for its person: pending,
// approved and not used yet, or a start that failed and they may try again.
func withdrawable(r Request) bool {
	return r.State == Pending || r.State == Approved || r.State == Failed && r.Failure != nil && r.Failure.Retry
}

// agentsOwn: r was filed by agent ("" — the person themselves — owns every
// one of theirs).
func agentsOwn(r Request, agent string) bool { return agent == "" || r.Agent == agent }

// withdrawIn takes doc's request id back for agent ("" the person): the
// one step both a withdrawal and a replacement make.
func (s *Store) withdrawIn(doc *requestsDoc, id, agent, by string) (*Request, error) {
	for i := range doc.Requests {
		r := &doc.Requests[i]
		if r.ID != id {
			continue
		}
		if !agentsOwn(*r, agent) {
			break // another agent's: no request of this one's
		}
		if !withdrawable(*r) {
			return r, &NotOpenError{ID: r.ID, State: r.State, Decided: r.Decided}
		}
		r.State, r.Body, r.Decided, r.ReplacedBy = Withdrawn, "", s.now().UTC().Truncate(time.Second), by
		return r, nil
	}
	return nil, ErrNoRequest
}

// replaceSetIn withdraws sets' open proposal id of agent, for the set that
// replaces it (by): only the agent's own proposal for its person — never a
// copy of someone's ask, an undo set the person made, or another agent's.
func (s *Store) replaceSetIn(sets []ChangeSet, id, agent string) (ChangeSet, error) {
	for _, cs := range sets {
		if cs.ID != id {
			continue
		}
		if cs.From != "" || cs.Agent == "" || cs.Agent != agent {
			break
		}
		if !cs.Open() {
			return cs, &NotOpenError{ID: cs.ID, State: cs.State, Decided: cs.Decided, set: true}
		}
		return cs, nil
	}
	return ChangeSet{}, ErrNoChangeSet
}
