package xbin

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
)

// Waiting is one thing that waits for one person, as it is now
// (NotifyWaiting).
type Waiting struct {
	User string // who it waits for; a thing that waits for two is on the list twice
	// Key is the thing's id (A–Z a–z 0–9 . _ : -, at most 64), with no date
	// and no count in it: another key is another thing, and is told.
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

// NotifyWaiting tells people what waits for them: everything of this list
// that does at this moment, for everyone. xbind works out the rest. What is
// new is told, once, and stays in front of its person, on the web and on
// their phones; what was on the list already stays as it is, put away or
// not, with a changed title, body or link changed in place; what isn't on
// it any more is done, and goes from every screen.
//
// So build the list from the tile's own data in one function, and call that
// after every change and from the timer. Nothing else keeps track:
//
//	func (a *app) tellWaiting(ctx context.Context) error {
//		reqs, err := a.load()
//		if err != nil {
//			return err // not known isn't "nothing waits"
//		}
//		var waiting []xbin.Waiting
//		for _, q := range reqs {
//			if q.State == "open" {
//				waiting = append(waiting, xbin.Waiting{User: q.Approver, Key: q.ID,
//					Title: "Approve or reject " + q.Name, Link: "#requests/" + q.ID})
//			}
//		}
//		return xbin.NotifyWaiting(ctx, "approvals", waiting)
//	}
//
// list names what waits (A–Z a–z 0–9 . _ -, at most 32), one for each kind of
// thing and not one a day; an empty one ends all of it. Call it from the
// backend; a person's partition says what waits for its person.
//
// A thing that couldn't be told costs the others nothing: the error is then
// a *WaitingError which names each, and why. An xbind before this call tells
// nobody and the error wraps ErrNotificationsUnsupported.
func NotifyWaiting(ctx context.Context, list string, waiting []Waiting) error {
	// one call of a list at a time, so that they reach xbind in the order
	// they were made: the last one said is what holds
	t, _ := waitingTurns.LoadOrStore(list, make(chan struct{}, 1))
	turn := t.(chan struct{})
	select {
	case turn <- struct{}{}:
		defer func() { <-turn }()
	case <-ctx.Done():
		return ctx.Err()
	}
	things := make([]map[string]any, len(waiting)) // (none is [], which says that nothing waits)
	pictures := false
	for i, x := range waiting {
		things[i] = x.wire()
		pictures = pictures || len(x.Picture) > 0
	}
	code, msg, err := waitingPost(ctx, list, things)
	if err == nil && code == http.StatusRequestEntityTooLarge && pictures {
		for i, x := range waiting { // what waits before what it looks like
			if len(x.Picture) > 0 {
				delete(things[i], "picture")
			}
		}
		code, msg, err = waitingPost(ctx, list, things)
	}
	switch {
	case err != nil:
		return err
	case code/100 == 2:
		var out struct {
			Refused []WaitingRefused `json:"refused"`
		}
		if json.Unmarshal(msg, &out) == nil && len(out.Refused) > 0 {
			return &WaitingError{List: list, Refused: out.Refused}
		}
		return nil
	case code == http.StatusNotFound || code == http.StatusMethodNotAllowed:
		return fmt.Errorf("%w for lists of what waits (%d): it is older than NotifyWaiting, and told nobody", ErrNotificationsUnsupported, code)
	case code == http.StatusTooManyRequests:
		return fmt.Errorf("%w: %s", ErrNotifyRateLimited, errorText(msg))
	}
	return fmt.Errorf("notify waiting: %d: %s", code, errorText(msg))
}

var waitingTurns sync.Map // list → chan struct{} of one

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
	// Later: nothing is wrong with it (too many new ones at once); the next
	// call tells it.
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

func (x Waiting) wire() map[string]any {
	m := map[string]any{"user": x.User, "key": x.Key, "title": x.Title}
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

// waitingPost is POST /notify/waiting, and what it answered.
func waitingPost(ctx context.Context, list string, things []map[string]any) (code int, msg []byte, err error) {
	b, err := json.Marshal(map[string]any{"list": list, "waiting": things})
	if err != nil {
		return 0, nil, err
	}
	resp, err := notifyCall(ctx, "http://xbin/api/xbin/notify/waiting", b)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	msg, _ = io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, msg, nil
}
