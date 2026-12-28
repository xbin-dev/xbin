// notify_wire.go — what the pusher says to xbind about what was sent before:
// that it is done, or was seen (xbin.ResolveNotification), in the order it
// happened, and until xbind has heard it.
//
//   - Everything about one collapse id goes one after another (inLine): a
//     slow "it is done" of the last question never lands on the next one.
//   - An end xbind didn't take is owed (notify_log.owed): asked again a few
//     times, and when this agent next starts (notifyBoot). A notification
//     that isn't quiet has no other way out but the person's own hand.
//   - An xbind without the inbox (no "inbox/1") is asked nothing for a
//     while: that is not a failure. One before D438 ("inbox/1" alone) has
//     every notification end when it is seen, and keeps a quiet one off the
//     phone: the levels there are the ones it always had (autoLevel).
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

// What xbind keeps of a person's notifications (its features).
const (
	inboxNone = 0 // no inbox: a push, no levels
	inboxOne  = 1 // inbox/1: seen anywhere, it is over
	inboxTwo  = 2 // inbox/2 (D438): what isn't quiet stands until it is done or put away
)

// notifyRef is one notification of one person, by its ref. only: it is over
// for this person alone (they put its conversation away), not for everyone it
// reached.
type notifyRef struct {
	ref, user string
	only      bool
}

// inLine takes a place in the line of everything said about refs: wait
// returns once what came before is over, leave lets the next one go.
func (p *needsPusher) inLine(refs ...string) (wait, leave func()) {
	mine := make(chan struct{})
	var before []chan struct{}
	p.mu.Lock()
	if p.lines == nil {
		p.lines = map[string]chan struct{}{}
	}
	for _, r := range refs {
		if c := p.lines[r]; c != nil && c != mine {
			before = append(before, c)
		}
		p.lines[r] = mine
	}
	p.mu.Unlock()
	return func() {
			for _, c := range before {
				<-c
			}
		}, func() {
			p.mu.Lock()
			for _, r := range refs {
				if p.lines[r] == mine {
					delete(p.lines, r)
				}
			}
			p.mu.Unlock()
			close(mine)
		}
}

// resolveLater resolves refs through the agent's pusher (a hook has no
// agent of its own: the project worker's, as the digests use).
func resolveLater(refs []notifyRef) {
	if ag := projAg(); ag != nil && ag.needs != nil {
		ag.needs.resolveRefs(refs, xbin.NotificationResolved)
	}
}

// resolveRefs tells xbind, in the background, that refs are done (resolved)
// or were seen by their person (read). An xbind without the inbox is asked
// nothing more for noInboxPause.
func (p *needsPusher) resolveRefs(refs []notifyRef, state string) { p.tell(refs, state, 0) }

// notifyRetry is when an end xbind didn't take is said again; after the last
// it waits for this agent's next start.
var notifyRetry = []time.Duration{10 * time.Second, time.Minute, 10 * time.Minute}

func (p *needsPusher) tell(refs []notifyRef, state string, try int) {
	if p == nil || p.resolve == nil || len(refs) == 0 || p.inboxGone() {
		return
	}
	names := make([]string, len(refs))
	for i, r := range refs {
		names[i] = r.ref
	}
	if state == xbin.NotificationResolved {
		p.forget(names...) // the same thing again is news again
	}
	wait, leave := p.inLine(names...)
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		defer leave()
		wait()
		var left []notifyRef
		said := map[notifyRef]bool{}
		for _, r := range refs {
			if state == xbin.NotificationResolved && !r.only {
				r.user = "" // everyone it reached (xbind keeps who holds the ref)
			}
			if said[r] || try > 0 && !p.log.owes(r) {
				continue // said; or sent again meanwhile: it stands anew
			}
			said[r] = true
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			err := p.resolve(ctx, r.user, r.ref, state)
			cancel()
			switch {
			case errors.Is(err, xbin.ErrNotificationsUnsupported):
				p.markInboxGone()
				return
			case err != nil:
				log.Printf("notify resolve: %s (%s): %v", r.ref, state, err)
				if state == xbin.NotificationResolved {
					left = append(left, r)
				}
			case state == xbin.NotificationResolved:
				p.log.paid(r)
			}
		}
		if len(left) > 0 && p.log != nil && try < len(notifyRetry) {
			time.AfterFunc(notifyRetry[try], func() { p.tell(left, state, try+1) })
		}
	}()
}

// owes: xbind hasn't heard yet that r is over (for everyone: r.user "").
func (d *DB) owes(r notifyRef) bool {
	var n int
	if d == nil {
		return false
	}
	_ = d.q.QueryRow(`SELECT count(*) FROM notify_log WHERE ref=? AND (?='' OR user=?) AND owed=1`, r.ref, r.user, r.user).Scan(&n)
	return n > 0
}

// paid: xbind heard that r is over.
func (d *DB) paid(r notifyRef) {
	if d != nil {
		_, _ = d.q.Exec(`UPDATE notify_log SET owed=0 WHERE ref=? AND (?='' OR user=?) AND owed=1`, r.ref, r.user, r.user)
	}
}

// owed is every end xbind hasn't heard of.
func (d *DB) owed() []notifyRef {
	return scanRefs(d.q.Query(`SELECT DISTINCT ref, user FROM notify_log WHERE owed=1`))
}

// noInboxPause is how long an xbind that answered "no inbox" is asked
// nothing (an upgrade under a running agent is noticed after it).
const noInboxPause = 10 * time.Minute

func (p *needsPusher) markInboxGone() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.inboxAt, p.inboxRev = p.now(), inboxNone
}

// inboxGone: xbind said, lately, that it keeps no inbox.
func (p *needsPusher) inboxGone() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.inboxAt.IsZero() && p.inboxRev == inboxNone && p.now().Sub(p.inboxAt) < noInboxPause
}

// inbox is what xbind keeps of a person's notifications, asked at most once
// per noInboxPause (p.probe; nil, or no answer: today's).
func (p *needsPusher) inbox(ctx context.Context) int {
	p.mu.Lock()
	if !p.inboxAt.IsZero() && p.now().Sub(p.inboxAt) < noInboxPause {
		rev := p.inboxRev
		p.mu.Unlock()
		return rev
	}
	probe, was, known := p.probe, p.inboxRev, !p.inboxAt.IsZero()
	p.mu.Unlock()
	rev := inboxTwo
	if probe != nil {
		var ok bool
		if rev, ok = probe(ctx); !ok { // xbind didn't answer: as it was; asked again next time
			if known {
				return was
			}
			return inboxTwo
		}
	}
	p.mu.Lock()
	p.inboxAt, p.inboxRev = p.now(), rev
	p.mu.Unlock()
	return rev
}

// inboxNow is inbox as last heard, without asking (never asked: today's).
func (p *needsPusher) inboxNow() int {
	if p == nil {
		return inboxNone
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.inboxAt.IsZero() {
		return inboxTwo
	}
	return p.inboxRev
}

// probeInbox asks xbind's GET /whoami what it keeps (features "inbox/1",
// "inbox/2"); ok false: it didn't answer.
func probeInbox(ctx context.Context) (rev int, ok bool) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://xbin/api/xbin/whoami", nil)
	if err != nil {
		return 0, false
	}
	resp, err := xbin.Client().Do(req)
	if err != nil {
		return 0, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, false
	}
	var who struct {
		Features []string `json:"features"`
	}
	if json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 1<<20)).Decode(&who) != nil {
		return 0, false
	}
	return inboxOf(who.Features), true
}

func inboxOf(features []string) int {
	switch {
	case hasStr(features, "inbox/2"):
		return inboxTwo
	case hasStr(features, "inbox/1"):
		return inboxOne
	}
	return inboxNone
}

// notifyWait waits for the pusher's background resolves (tests).
func (p *needsPusher) notifyWait() { p.wg.Wait() }
