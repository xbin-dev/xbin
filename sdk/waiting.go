package xbin

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Waiting is one thing that waits for one person, as it is now
// (NotifyWaiting).
type Waiting struct {
	User string // who it waits for; a thing that waits for two is on the list twice
	// Key is the thing's id, with no date and no count in it: another key is
	// another thing, and is told.
	Key   string
	Title string // what they can do about it: "Approve deploy v2.3 to prod?"
	Body  string // the one or two facts they need
	Link  string // where they do it, in this tile: "#approvals/17"

	// The rest is as in UserNotification, and stays what it was when the
	// thing was told.
	Actions           []NotificationAction // its buttons
	Level             string               // "": NotificationImportant; NotificationNormal when it can wait
	Kind              string
	Group, GroupTitle string
	Picture           []byte // sent with every call: prefer PicturePath
	PicturePath       string
	Person            string
}

// NotifyWaiting tells people what waits for them, now: everything that
// waiting, the list's function, returns (Waits has what becomes of it). A
// list that is declared with Waits is said by itself; this is for a change
// it wouldn't hear of within a minute (a goroutine's, a socket's), and for a
// backend that doesn't use Serve, which calls it after every change and from
// its timer.
//
//	err := xbin.NotifyWaiting(ctx, "approvals", a.waiting)
//
// The function is called when it is this call's turn on the list, so what it
// reads is never older than a list sent before it; calls that wait for their
// turn together become one. So don't hold a lock that it takes when you call
// NotifyWaiting: the call then answers an error after a few seconds, and
// sends the list once the lock is free. The function's own error is
// returned, and nothing is sent.
//
// It goes on when ctx is cancelled (a handler's is, when its page closes),
// and a list that xbind couldn't take, or not all of (too much at once, a
// restart), is said again by itself, the function called anew: the error is
// for your log. Call it from the backend; a person's partition says what
// waits for its person.
//
// A thing that couldn't be told costs the others nothing: the error is then
// a *WaitingError which names each, and why. An xbind before this call tells
// nobody and the error wraps ErrNotificationsUnsupported.
func NotifyWaiting(ctx context.Context, list string, waiting func(context.Context) ([]Waiting, error)) error {
	if waiting == nil {
		return errors.New("notify waiting: needs the function that says what waits")
	}
	l := listOf(list)
	return l.wait(l.call(context.WithoutCancel(ctx), waiting))
}

var waitingLists sync.Map // name → *waitingList

func listOf(name string) *waitingList {
	v, _ := waitingLists.LoadOrStore(name, &waitingList{name: name, turn: make(chan struct{}, 1)})
	return v.(*waitingList)
}

// waitingList is the turns of one list's calls: one builds and sends, at
// most one waits to, and whoever comes meanwhile shares that one, which
// builds later than now.
type waitingList struct {
	name string
	turn chan struct{} // held by the call that builds and sends

	mu    sync.Mutex
	next  *waitingCall // waits for its turn
	since time.Time    // when the function now running was called (zero: none is)
	again *time.Timer  // the call of its own after one that xbind didn't take
	// notBefore: xbind said when
	notBefore time.Time

	// what xbind took last, and when; by who has the turn
	took   [sha256.Size]byte
	tookAt time.Time
}

type waitingCall struct {
	ctx   context.Context
	build func(context.Context) ([]Waiting, error)
	tries int // calls of the list's own before it, since the tile's last
	// differs: sent only where it differs from what xbind took last (Waits);
	// a call of the tile's that shares it is sent whatever it says
	differs bool
	done    chan struct{}
	err     error // once done
}

// How long a call waits: for the function that builds the list, before it
// says that it may be stuck; for all of it. And how long one may take. And
// when a list that wasn't taken whole is said again: at first, and at the
// most, twice as long after each time.
var (
	waitingPatience  = 5 * time.Second
	waitingLimit     = time.Minute
	waitingAgain     = 5 * time.Second
	waitingAgainMost = 10 * time.Minute
)

// call is a call that builds later than now: the one that waits for its turn
// already, by the function given last, or a new one.
func (l *waitingList) call(ctx context.Context, build func(context.Context) ([]Waiting, error)) *waitingCall {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.callLocked(ctx, build, 0)
}

func (l *waitingList) callLocked(ctx context.Context, build func(context.Context) ([]Waiting, error), tries int) *waitingCall {
	if l.again != nil { // this one says it
		l.again.Stop()
		l.again = nil
	}
	if l.next == nil {
		l.next = &waitingCall{done: make(chan struct{})}
		go l.run(l.next)
	}
	l.next.ctx, l.next.build, l.next.tries, l.next.differs = ctx, build, tries, false
	return l.next
}

// later has the list said again by itself after a call that xbind didn't
// take, or not all of: too much at once, or xbind wasn't there (it restarts).
// What is done would stand before people until the tile's next call, which
// may be tomorrow's. least: xbind's own word on when. A call of the tile's
// comes in its place.
func (l *waitingList) later(c *waitingCall, least time.Duration) {
	in := waitingAgain
	for i := 0; i < c.tries && in < waitingAgainMost; i++ {
		in *= 2
	}
	in = max(min(in, waitingAgainMost), least)
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.next != nil || c.ctx.Err() != nil {
		return // one builds later than this did already; or the tile stops
	}
	var t *time.Timer
	t = time.AfterFunc(in, func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.again == t { // (else a call came as it went off)
			l.callLocked(c.ctx, c.build, c.tries+1)
		}
	})
	l.again, l.notBefore = t, time.Now().Add(least)
}

func (l *waitingList) run(c *waitingCall) {
	l.turn <- struct{}{}
	l.mu.Lock()
	l.next = nil                  // what changes from here on needs a call after this one
	build, from := c.build, c.ctx // (nobody changes c from here on)
	l.since = time.Now()
	l.mu.Unlock()
	ctx, cancel := context.WithTimeout(from, waitingLimit)
	defer cancel()
	things, err := l.built(ctx, build)
	l.mu.Lock()
	l.since = time.Time{}
	l.mu.Unlock()
	if sum := sumOf(things); err == nil && !(c.differs && sum == l.took && time.Since(l.tookAt) < waitsWhole) {
		var again bool
		var least time.Duration
		l.tookAt = time.Time{}
		if again, least, err = sendWaiting(ctx, l.name, things); again {
			l.later(c, least)
		} else if x := (*WaitingError)(nil); err == nil || errors.As(err, &x) { // (what is wrong with a thing stays wrong until it changes)
			l.took, l.tookAt = sum, time.Now()
		}
	}
	c.err = err
	<-l.turn
	close(c.done)
}

// built is what the function returns; it runs on a goroutine of the SDK's,
// where a panic would end the tile.
func (l *waitingList) built(ctx context.Context, build func(context.Context) ([]Waiting, error)) (things []Waiting, err error) {
	defer func() {
		if v := recover(); v != nil {
			log.Printf("xbin: what waits (%s): its function panicked: %v\n%s", l.name, v, debug.Stack())
			things, err = nil, fmt.Errorf("notify waiting: the function of the list %q panicked: %v", l.name, v)
		}
	}()
	return build(ctx)
}

// wait waits for c, but not for ever: a function that takes a lock its
// caller holds returns only once the caller did.
func (l *waitingList) wait(c *waitingCall) error {
	t := time.NewTicker(waitingPatience / 5)
	defer t.Stop()
	for start := time.Now(); ; {
		select {
		case <-c.done:
			return c.err
		case <-t.C:
		}
		l.mu.Lock()
		stuck := !l.since.IsZero() && time.Since(l.since) >= waitingPatience && time.Since(start) >= waitingPatience
		l.mu.Unlock()
		switch {
		case stuck:
			return fmt.Errorf("notify waiting: the function of the list %q hasn't returned in %v. Does it take a lock that you hold while you call NotifyWaiting? Release it first. The list is sent once the function returns", l.name, waitingPatience)
		case time.Since(start) >= 2*waitingLimit:
			return fmt.Errorf("notify waiting: the list %q isn't sent after %v: xbind doesn't answer", l.name, 2*waitingLimit)
		}
	}
}

// sendWaiting says the whole list to xbind. again: the same call may do
// better later, not before least.
func sendWaiting(ctx context.Context, list string, waiting []Waiting) (again bool, least time.Duration, err error) {
	things := make([]map[string]any, len(waiting)) // (none is [], which says that nothing waits)
	pictures := false
	for i, x := range waiting {
		things[i] = x.wire()
		pictures = pictures || len(x.Picture) > 0
	}
	code, msg, least, err := waitingPost(ctx, list, things)
	if err == nil && code == http.StatusRequestEntityTooLarge && pictures {
		for i, x := range waiting { // what waits before what it looks like
			if len(x.Picture) > 0 {
				delete(things[i], "picture")
			}
		}
		code, msg, least, err = waitingPost(ctx, list, things)
	}
	switch {
	case err != nil: // (no answer: it may restart)
		return true, 0, err
	case code/100 == 2:
		var out struct {
			Refused    []WaitingRefused `json:"refused"`
			RetryAfter int              `json:"retryAfter"`
		}
		if json.Unmarshal(msg, &out) == nil && len(out.Refused) > 0 {
			given := map[string]string{}
			for _, x := range waiting {
				given[wireKey(x.Key)] = x.Key
			}
			for i, r := range out.Refused {
				again = again || r.Later
				if k, ok := given[r.Key]; ok {
					out.Refused[i].Key = k // as the tile has it
				}
			}
			return again, time.Duration(out.RetryAfter) * time.Second, &WaitingError{List: list, Refused: out.Refused}
		}
		return false, 0, nil
	case code == http.StatusNotFound || code == http.StatusMethodNotAllowed:
		return false, 0, fmt.Errorf("%w for lists of what waits (%d): it is older than NotifyWaiting, and told nobody", ErrNotificationsUnsupported, code)
	case code == http.StatusTooManyRequests:
		return true, least, fmt.Errorf("%w: %s", ErrNotifyRateLimited, errorText(msg))
	}
	return code >= 500, least, fmt.Errorf("notify waiting: %d: %s", code, errorText(msg))
}

// WaitingError says which things of a list weren't told; every other was, or
// stands as it was.
type WaitingError struct {
	List    string
	Refused []WaitingRefused
}

// WaitingRefused is one of them.
type WaitingRefused struct {
	User string `json:"user"`
	Key  string `json:"key"`
	Why  string `json:"why"`
	// Later: nothing is wrong with it (too many new ones at once); it is told
	// by a next call, which NotifyWaiting makes by itself.
	Later bool `json:"later"`
}

func (e *WaitingError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "notify waiting: %d of the list %q not told: ", len(e.Refused), e.List)
	for i, r := range e.Refused {
		if i == 3 {
			fmt.Fprintf(&b, "; and %d more", len(e.Refused)-i)
			break
		}
		if i > 0 {
			b.WriteString("; ")
		}
		fmt.Fprintf(&b, "%s for %s: %s", r.Key, r.User, r.Why)
	}
	return b.String()
}

// Is reports ErrNotifyRateLimited where the next call tells what is missing.
func (e *WaitingError) Is(target error) bool {
	if !errors.Is(target, ErrNotifyRateLimited) {
		return false
	}
	for _, r := range e.Refused {
		if r.Later {
			return true
		}
	}
	return false
}

// wireKey is key as xbind takes one: 1–64 of A–Z a–z 0–9 . _ : -. Any other
// (a path, an address, one that is too long) is written in those, with a hash
// of the whole so that two of them stay two.
func wireKey(key string) string {
	bad := func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._:-", r))
	}
	if key == "" || len(key) <= 64 && !strings.ContainsFunc(key, bad) {
		return key
	}
	sum := sha256.Sum256([]byte(key))
	safe := strings.Map(func(r rune) rune {
		if bad(r) {
			return '-'
		}
		return r
	}, key)
	return safe[:min(len(safe), 47)] + "-" + hex.EncodeToString(sum[:8])
}

func (x Waiting) wire() map[string]any {
	m := map[string]any{"user": x.User, "key": wireKey(x.Key), "title": x.Title}
	for k, v := range map[string]string{"body": x.Body, "link": x.Link, "level": x.Level, "kind": x.Kind, "picture": x.PicturePath} {
		if v != "" {
			m[k] = v
		}
	}
	if x.Group != "" {
		m["group"] = map[string]string{"key": x.Group, "title": x.GroupTitle}
	}
	if len(x.Actions) > 0 {
		m["actions"] = actionsWire(x.Actions)
	}
	if len(x.Picture) > 0 {
		m["picture"] = "data:;base64," + base64.StdEncoding.EncodeToString(x.Picture)
	}
	if x.Person != "" {
		m["person"] = map[string]string{"name": x.Person}
	}
	return m
}

// waitingPost is POST /notify/waiting, and what it answered (least: its
// Retry-After).
func waitingPost(ctx context.Context, list string, things []map[string]any) (code int, msg []byte, least time.Duration, err error) {
	b, err := json.Marshal(map[string]any{"list": list, "waiting": things})
	if err != nil {
		return 0, nil, 0, err
	}
	resp, err := notifyCall(ctx, "http://xbin/api/xbin/notify/waiting", b)
	if err != nil {
		return 0, nil, 0, err
	}
	defer resp.Body.Close()
	msg, _ = io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	secs, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
	return resp.StatusCode, msg, time.Duration(secs) * time.Second, nil
}
