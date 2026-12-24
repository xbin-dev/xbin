// sandbox_edit_lock.go — edits of one file, one after another.
//
// A model changes a file in several places with several edit calls in one
// step, and they run at once; so do two sub-agents' in one directory. Each
// reads the file, puts its text in and writes it back if it is still what
// was read: beside three others most are refused, and the model reads the
// file again to do the same edits a second time. In this process they wait
// for one another instead; the precondition stays, for what somebody else
// changes.
package main

import (
	"context"
	"sync"
)

type pathLocks struct {
	mu   sync.Mutex
	held map[string]chan struct{} // closed when it is let go
}

// editLocks are by sandbox and file.
var editLocks pathLocks

// lock waits for key (or ctx) and returns what lets it go.
func (l *pathLocks) lock(ctx context.Context, key string) (unlock func(), err error) {
	for {
		l.mu.Lock()
		if l.held == nil {
			l.held = map[string]chan struct{}{}
		}
		busy, ok := l.held[key]
		if !ok {
			mine := make(chan struct{})
			l.held[key] = mine
			l.mu.Unlock()
			return func() {
				l.mu.Lock()
				delete(l.held, key)
				l.mu.Unlock()
				close(mine)
			}, nil
		}
		l.mu.Unlock()
		select {
		case <-busy:
		case <-ctx.Done():
			return nil, context.Cause(ctx)
		}
	}
}
