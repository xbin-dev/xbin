package push

// waitingturns.go — what the calls of POST /notify/waiting share: whose turn
// it is on a list, and which people a tile was told can't read it.

import (
	"context"
	"errors"
	"sync"
	"time"
)

// listLocks lets one call of a list run at a time, in the order they came.
type listLocks struct {
	mu sync.Mutex
	m  map[string]*listLock
}

type listLock struct {
	turn chan struct{}
	n    int // holding it or waiting for it
}

// maxListQueue bounds the calls that hold or await one list's turn, for each
// holds its body (the SDK sends one at a time).
const maxListQueue = 8

var errListBusy = errors.New("the list has too many calls waiting")

// lock waits for key's turn: errListBusy at once where too many do, ctx's
// error when it ended first.
func (l *listLocks) lock(ctx context.Context, key string) (unlock func(), err error) {
	l.mu.Lock()
	if x := l.m[key]; x != nil && x.n >= maxListQueue {
		l.mu.Unlock()
		return nil, errListBusy
	}
	if l.m == nil {
		l.m = map[string]*listLock{}
	}
	x := l.m[key]
	if x == nil {
		x = &listLock{turn: make(chan struct{}, 1)}
		l.m[key] = x
	}
	x.n++
	l.mu.Unlock()
	leave := func() {
		l.mu.Lock()
		if x.n--; x.n == 0 {
			delete(l.m, key)
		}
		l.mu.Unlock()
	}
	select {
	case x.turn <- struct{}{}:
		return func() { <-x.turn; leave() }, nil
	case <-ctx.Done():
		leave()
		return nil, ctx.Err()
	}
}

// unreadUsers are the people tiles were told can't read them, and when. How
// many a tile may ask about is bounded, or it could find out who reads it
// without bound (POST /notify's rule); each is charged once in unreadFor, so
// a list with someone on it who left doesn't spend what new entries need.
type unreadUsers struct {
	now func() time.Time
	mu  sync.Mutex
	at  map[string]time.Time // tile \0 user
}

const (
	maxUnread = 10000
	unreadFor = time.Hour
)

// maySay reports whether tile may be told that user can't read it: it was
// lately, or charge lets it.
func (u *unreadUsers) maySay(tile, user string, charge func() bool) bool {
	key, now := tile+"\x00"+user, u.now()
	u.mu.Lock()
	defer u.mu.Unlock()
	if at, ok := u.at[key]; ok && now.Sub(at) < unreadFor {
		return true
	}
	if !charge() {
		return false
	}
	if len(u.at) >= maxUnread {
		for k, at := range u.at {
			if now.Sub(at) >= unreadFor {
				delete(u.at, k)
			}
		}
	}
	if len(u.at) < maxUnread {
		u.at[key] = now
	}
	return true
}
