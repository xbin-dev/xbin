package main

import (
	"context"
	"slices"
	"sort"
	"strings"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// fakeSessions is the person's open sessions beyond the tile agents the
// fake knows (f.agents: this agent's when Mine, another agent's when their
// origin is "agent", else the person's own coding agent), as xbind's
// GET /delegate/term-sessions and POST /delegate/term-sessions/end answer
// them (D321): their terminals, the limit, what the conversation can't
// see, each session's times, and what an end ended.
type fakeSessions struct {
	terms      []wsOpenSession     // the person's terminals (and any row a test adds as it is)
	limit      int                 // 0: 32
	notListed  int                 // sessions on tiles the conversation isn't connected to
	io         map[string]string   // a session's last I/O (RFC 3339); none: now
	ticked     map[string][]string // a request's ids the person left ticked (nil: all)
	ended      []string            // what ends ended, in order
	startsOver bool                // a session given more tiles doesn't keep its conversation
	busy       map[string]int      // tile → coding-agent sessions of others that work there now
}

// term adds a terminal of the person's on tile, last active at.
func (f *fakeXbin) term(id, tile, name string, at time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sess.terms = append(f.sess.terms, wsOpenSession{ID: id, Tile: tile, Kind: "terminal", By: "person", Name: name, Started: at.Add(-time.Hour).UTC().Format(time.RFC3339),
		LastIO: at.UTC().Format(time.RFC3339)})
}

// lastIO sets session id's last I/O.
func (f *fakeXbin) lastIO(id string, at time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sess.io == nil {
		f.sess.io = map[string]string{}
	}
	f.sess.io[id] = at.UTC().Format(time.RFC3339)
}

// tick is the person's approval of end request id with only ids ticked.
func (f *fakeXbin) tick(id string, ids ...string) {
	f.mu.Lock()
	if f.sess.ticked == nil {
		f.sess.ticked = map[string][]string{}
	}
	f.sess.ticked[id] = ids
	f.mu.Unlock()
	f.decide(id, "approved")
}

// openRows are the person's open sessions as xbind lists them, oldest id first.
func (f *fakeXbin) openRows() []wsOpenSession {
	var out []wsOpenSession
	ids := make([]string, 0, len(f.agents))
	for id := range f.agents {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	now := time.Now().UTC().Format(time.RFC3339)
	for _, id := range ids {
		a := f.agents[id]
		if !a.live() {
			continue
		}
		by := "person"
		switch {
		case a.Mine:
			by = "this agent"
		case a.Origin == "agent":
			by = "another agent"
		}
		status := map[string]string{"running": "running", "idle": "idle", "starting": "starting"}[a.Status]
		if a.waits() {
			status = "waiting_permission"
		}
		io := now
		if v := f.sess.io[id]; v != "" {
			io = v
		}
		out = append(out, wsOpenSession{ID: id, Tile: a.Tile, Tiles: a.Tiles, Kind: "agent", Provider: a.Provider, ProviderName: orStr(a.Name, a.Provider), By: by, Started: io, LastIO: io,
			Status: status, Working: a.Status == "running" && !a.waits(), Waits: a.waits(), Pending: a.Pending, Questions: a.Questions, NeedsSignin: a.NeedsSignin})
	}
	return append(out, f.sess.terms...)
}

func (f *fakeXbin) TermSessions(_ context.Context, sid string) (wsOpenSessions, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, err := f.handle(sid); err != nil {
		return wsOpenSessions{}, err
	}
	f.note("TermSessions")
	rows := f.openRows()
	limit := f.sess.limit
	if limit == 0 {
		limit = 32
	}
	return wsOpenSessions{Sessions: rows, Open: len(rows) + f.sess.notListed, Limit: limit, NotListed: f.sess.notListed}, nil
}

// endJudge is xbind's judgement of an end: each id as the conversation may
// end it — or the refusal of one it can't see.
func (f *fakeXbin) endJudge(e wsEnd) (own, others, busy []wsOpenSession, err error) {
	rows := f.openRows()
	for _, id := range e.IDs {
		i := slices.IndexFunc(rows, func(o wsOpenSession) bool { return o.ID == id })
		if i < 0 {
			return nil, nil, nil, &xbin.DelegateError{Status: 404, Refusal: "session", Message: "no open session " + id + " among the ones of alice's this conversation can see"}
		}
		o := rows[i]
		if o.By == "this agent" {
			own = append(own, o)
		} else {
			others = append(others, o)
		}
		if (o.Working || o.Waits || o.Status == "starting") && !e.EvenIfWorking {
			busy = append(busy, o)
		}
	}
	return own, others, busy, nil
}

// endOne ends session o: a tile agent leaves the directory, a terminal goes.
func (f *fakeXbin) endOne(o wsOpenSession) {
	if a := f.agents[o.ID]; a != nil {
		a.Status = "ended"
	}
	f.sess.terms = slices.DeleteFunc(f.sess.terms, func(t wsOpenSession) bool { return t.ID == o.ID })
	f.sess.ended = append(f.sess.ended, o.ID)
}

func (f *fakeXbin) EndSessions(_ context.Context, sid string, e wsEnd, ticket string, dry bool) (wsEnded, *wsDry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, err := f.handle(sid); err != nil {
		return wsEnded{}, nil, err
	}
	own, others, busy, err := f.endJudge(e)
	if err != nil {
		return wsEnded{}, nil, err
	}
	if dry {
		d := &wsDry{Allowed: len(busy) == 0, Class: "act", SideEffect: true, NeedsApproval: len(others) > 0}
		if len(busy) > 0 {
			d.Refusal, d.Error = "working", "a session works now"
		}
		return wsEnded{}, d, nil
	}
	var out wsEnded
	add := func(o wsOpenSession) {
		out.Ended = append(out.Ended, wsEndedRow{ID: o.ID, Tile: o.Tile, Kind: o.Kind, By: o.By, Interrupted: map[bool]string{true: "a turn was running"}[o.Working]})
		f.endOne(o)
	}
	if ticket == "" {
		switch {
		case len(others) > 0:
			return wsEnded{}, nil, &xbin.DelegateError{Status: 403, Refusal: "needs-approval", Message: "nothing was ended: ending a session alice opened needs alice's approval"}
		case len(busy) > 0:
			return wsEnded{}, nil, &xbin.DelegateError{Status: 409, Refusal: "working", Message: "nothing was ended: a session is working now"}
		}
		for _, o := range own {
			add(o)
		}
		f.note("EndSessions %s", strings.Join(e.IDs, ","))
		return out, nil, nil
	}
	r := f.requests[ticket]
	c := endCall(e)
	switch {
	case r == nil || r.State != "approved" || r.used:
		return wsEnded{}, nil, &xbin.DelegateError{Status: 403, Refusal: "ticket", Message: "the ticket isn't approved, or was used"}
	case r.Kind != "end" || r.call.Path != c.Path || string(r.call.Body) != string(c.Body):
		return wsEnded{}, nil, &xbin.DelegateError{Status: 403, Refusal: "ticket", Message: "the ticket was approved for another call"}
	}
	r.used, r.State = true, "used"
	ticked := f.sess.ticked[ticket]
	rows := f.openRows()
	for _, id := range e.IDs {
		i := slices.IndexFunc(rows, func(o wsOpenSession) bool { return o.ID == id })
		switch {
		case ticked != nil && !slices.Contains(ticked, id):
			out.Skipped = append(out.Skipped, struct {
				ID   string `json:"id"`
				Why  string `json:"why"`
				Said string `json:"said"`
			}{id, "kept", "alice unticked it"})
		case i < 0:
			out.Skipped = append(out.Skipped, struct {
				ID   string `json:"id"`
				Why  string `json:"why"`
				Said string `json:"said"`
			}{id, "gone", "it ended meanwhile"})
		default:
			add(rows[i])
		}
	}
	out.Request = ticket
	f.note("EndSessions %s ticket=%s", strings.Join(e.IDs, ","), ticket)
	return out, nil, nil
}

func (f *fakeXbin) AskEnd(ctx context.Context, sid string, e wsEnd, summary string) (wsRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	own, _, busy, err := f.endJudge(e)
	switch {
	case err != nil:
		return wsRequest{}, err
	case len(own) > 0:
		return wsRequest{}, &xbin.DelegateError{Status: 400, Message: "your agent opened " + own[0].ID + " itself: end it without asking"}
	case len(busy) > 0:
		return wsRequest{}, &xbin.DelegateError{Status: 409, Refusal: "working", Message: "a session works now"}
	}
	return f.ask(ctx, sid, endCall(e), "end", summary)
}
