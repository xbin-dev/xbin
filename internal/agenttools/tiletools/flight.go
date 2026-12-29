package tiletools

// flight.go — operations that outlast a call. Some MCP clients give up on
// a tool call after about 60 seconds (Codex's default) and ACP gives no
// way to raise it, so a tool answers within its wait. A deploy, a promote,
// a roll back, the build of a new deployment or a job run now can take
// longer: such an operation is a flight, keyed by the session, the tool
// and its target. Its request phase (the dry run and the request, which may
// capture a checkpoint) runs in a goroutine of its own; once xbind accepted
// a deploy, whichever call is there waits on it through the deploy log
// (GET /deployments/log?id=&wait=). A call that runs out of wait answers
// what is known so far; the same call again joins the flight and never
// starts a second operation. A flight ends when a call has answered its
// result.
//
// A call cancelled by its client (notifications/cancelled, relayed by the
// agent host) stops at once. If it started the flight and xbind has
// accepted nothing yet, the request phase is cancelled with it — the same
// as interrupting `bx` before it sent the request; a deploy xbind already
// accepted goes on, as it does after `bx` is interrupted.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/agenttools"
	"github.com/xbin-dev/xbin/internal/auth"
)

// flightTTL is how long a flight nobody came back for is kept.
const flightTTL = 30 * time.Minute

// prepMax bounds a flight's request phase (bx waits 20 minutes on a deploy;
// its request is far quicker).
const prepMax = 20 * time.Minute

// flight is one operation in progress.
type flight struct {
	key   string
	what  string // "a deploy of the work tree onto dev", for the sentences
	args  string // the arguments that started it, canonical
	again string // the call that joins it: "tile_deploy to=dev"
	busy  string // what its request phase is doing, said while it runs
	start time.Time
	stop  context.CancelFunc // cancels the request phase
	done  chan struct{}      // closed when the request phase has ended

	// Set before done closes: the answer, when the request phase is the
	// whole operation (refused, nothing to do, done); else the deploy xbind
	// accepted and what composes the answer once it has finished.
	res    *agenttools.Result
	tile   string
	entry  depEntry
	finish func(ctx context.Context, p auth.Principal, e depEntry) agenttools.Result
	given  func()
}

// prep is what a request phase hands its flight.
type prep struct {
	res    *agenttools.Result // the whole answer, or
	tile   string             // the tile and
	entry  *depEntry          // the deploy xbind accepted (queued or running), and
	finish func(ctx context.Context, p auth.Principal, e depEntry) agenttools.Result
	given  func() // called when a call has answered res (nil: nothing)
	// ended is called once res is there, whether a call waits for it or not
	// (nil: nothing); forget ends the flight, whose answer nobody comes for.
	ended func(forget func())
}

func done(r agenttools.Result) prep { return prep{res: &r} }

// fly runs the operation run under key, or joins the one in flight there,
// and answers within budget. args is the call's arguments, canonical; what
// and again word the operation and the call that joins it, busy what its
// request phase does while it runs ("" for the preparing of a deploy).
func (t *tools) fly(ctx context.Context, p auth.Principal, key, what, args, again, busy string, budget time.Duration,
	run func(ctx context.Context) prep) agenttools.Result {
	deadline := t.now().Add(budget)
	f, joined := t.flightAt(key, what, args, again, busy, run)
	var note string
	if joined {
		note = fmt.Sprintf("Joined %s that this session started %s ago; no second one was started.", f.what, words(t.now().Sub(f.start)))
		if f.args != args {
			note += " Your new request was not sent: call again once this one has finished."
		}
		note += "\n"
	}
	// the request phase
	timer := time.NewTimer(max(time.Until(deadline), 0))
	defer timer.Stop()
	select {
	case <-f.done:
	case <-ctx.Done():
		if !joined {
			select {
			case <-f.done:
			default:
				f.stop() // nothing accepted yet: the operation stops with the call
				t.land(f)
			}
		}
		return agenttools.Errorf("cancelled")
	case <-timer.C:
		return t.stillRunning(f, nil, note)
	}
	if f.res != nil {
		t.land(f)
		if f.given != nil {
			f.given()
		}
		r := *f.res
		r.Text = note + r.Text
		return r
	}
	// the deploy xbind accepted
	e, err := t.waitEntry(ctx, p, f.tile, f.entry, deadline)
	switch {
	case ctx.Err() != nil:
		return agenttools.Errorf("cancelled")
	case err != nil:
		return agenttools.Errorf("%s%s was accepted (deploy %d), but reading how it went failed: %v. Read it with tile_deployment action=log id=%d.", note, f.what, f.entry.ID, err, f.entry.ID)
	case e.running():
		return t.stillRunning(f, &e, note)
	}
	t.land(f)
	r := f.finish(ctx, p, e)
	r.Text = note + r.Text
	return r
}

// flightAt is the flight at key: the one in flight (joined), or a new one
// whose request phase it starts.
func (t *tools) flightAt(key, what, args, again, busy string, run func(ctx context.Context) prep) (*flight, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	for k, f := range t.flights { // a flight nobody came back for
		if now.Sub(f.start) > flightTTL {
			select {
			case <-f.done:
				delete(t.flights, k)
			default:
			}
		}
	}
	if f := t.flights[key]; f != nil {
		return f, true
	}
	ctx, stop := context.WithTimeout(context.Background(), prepMax)
	f := &flight{key: key, what: what, args: args, again: again, busy: busy, start: now, stop: stop, done: make(chan struct{})}
	t.flights[key] = f
	go func() {
		defer stop()
		pr := run(ctx)
		defer func() {
			close(f.done)
			if pr.ended != nil {
				pr.ended(func() { t.land(f) })
			}
		}()
		switch {
		case pr.res != nil:
			f.res, f.given = pr.res, pr.given
		case pr.entry == nil || pr.finish == nil:
			r := agenttools.Errorf("%s: xbind's answer named no deploy and no result", what)
			f.res = &r
		default:
			f.tile, f.entry, f.finish = pr.tile, *pr.entry, pr.finish
		}
	}()
	return f, false
}

// land ends f: its answer has been given.
func (t *tools) land(f *flight) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.flights[f.key] == f {
		delete(t.flights, f.key)
	}
}

// stillRunning is the answer of a call whose wait ran out: what runs, how
// far it got, and the call that gets the rest.
func (t *tools) stillRunning(f *flight, e *depEntry, note string) agenttools.Result {
	took := words(t.now().Sub(f.start))
	facts := map[string]any{"running": true, "operation": f.what, "seconds": int(t.now().Sub(f.start) / time.Second), "again": f.again}
	var text string
	if e == nil {
		busy := firstNonEmpty(f.busy, "is still being prepared (a checkpoint of the work tree can take a while)")
		text = fmt.Sprintf("%s%s %s; %s so far.", note, upper(f.what), busy, took)
	} else {
		phase := e.Result
		if e.Phase != "" {
			phase += ", phase " + e.Phase
		}
		text = fmt.Sprintf("%s%s is still running: deploy %d, %s (%s so far).", note, upper(f.what), e.ID, phase, took)
		facts["deploy"] = e
	}
	text += fmt.Sprintf("\nCall %s again (the same arguments) to keep waiting: it joins this one and starts nothing new.", f.again)
	if e != nil {
		text += fmt.Sprintf(" Or read it with tile_deployment action=log id=%d.", e.ID)
	}
	return result(text, facts)
}

// waitEntry waits until deploy e of tile has finished or deadline came,
// asking the deploy log (which holds an answer up to 25 s); the attempt as
// it stands then.
func (t *tools) waitEntry(ctx context.Context, p auth.Principal, tile string, e depEntry, deadline time.Time) (depEntry, error) {
	for e.running() {
		left := deadline.Sub(t.now())
		if left < time.Second {
			// one look without waiting, so the answer says where it stands
			if got, err := t.entryNow(ctx, p, tile, e.ID, 0); err == nil {
				e = got
			}
			return e, nil
		}
		wait := min(25, int(left/time.Second))
		cctx, cancel := context.WithTimeout(ctx, time.Duration(wait+5)*time.Second)
		got, err := t.entryNow(cctx, p, tile, e.ID, wait)
		cancel()
		if ctx.Err() != nil {
			return e, ctx.Err()
		}
		if err != nil {
			return e, err
		}
		e = got
	}
	return e, nil
}

// entryNow is deploy id of tile, held up to wait seconds until it finishes.
func (t *tools) entryNow(ctx context.Context, p auth.Principal, tile string, id int64, wait int) (depEntry, error) {
	q := url.Values{"tile": {tile}, "id": {strconv.FormatInt(id, 10)}, "wait": {strconv.Itoa(wait)}}
	r := t.get(ctx, p, "/api/xbin/deployments/log", q, maxBody)
	if !r.ok() {
		return depEntry{}, r.err()
	}
	var ans struct {
		Entry *depEntry `json:"entry"`
	}
	if json.Unmarshal(r.body, &ans) != nil || ans.Entry == nil {
		return depEntry{}, fmt.Errorf("xbind's deploy log answered no entry for deploy %d", id)
	}
	return *ans.Entry, nil
}

// canon is a call's arguments, canonical (wait_seconds and dry_run aside:
// they don't change the operation).
func canon(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// upper is s with its first letter upper case.
func upper(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
