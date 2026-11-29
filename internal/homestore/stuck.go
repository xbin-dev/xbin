package homestore

import (
	"errors"
	"fmt"
	"sort"
	"time"
)

// stuck.go — what could not be ended.
//
// Ending a hold kills its init and its gocryptfs and waits for them to be
// reaped (sandbox.Hold.End). Where that fails — a process stuck in the
// kernel, on a disk that does not answer — something that may hold a
// home's key is still alive, and three things have to stay true:
//
//   - a seal that leaves it does not say "sealed" (Seal returns an error
//     for as long as anything is stuck, whoever failed to end it: the seal
//     itself, an open that raced it, a creation, an earlier release);
//   - nothing serves that account's volume again until it is gone — a
//     second gocryptfs on one cipher directory is two writers of one
//     filesystem (Acquire and Create refuse: ErrHoldStuck);
//   - it is not forgotten: every question looks again, and the entry goes
//     only when its process is seen to be gone. An admin is shown the
//     list (Stuck, Problems).

// ErrHoldStuck: something of this account's that may hold its home's key
// — an earlier hold, or the gocryptfs of its home's creation — could not
// be ended and is still there.
var ErrHoldStuck = errors.New("an earlier hold of this home could not be ended")

// stuckHold is one of them.
type stuckHold struct {
	a     Account
	gone  <-chan struct{} // closed once its process is gone
	err   error
	since time.Time
}

// StuckHold is what an admin is shown of one.
type StuckHold struct {
	Account Account
	Since   time.Time
	Why     string
}

// noteStuck records that something of a's could not be ended; gone closes
// once it is.
func (s *Store) noteStuck(a Account, gone <-chan struct{}, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.stuck[a.volume()]; !ok { // (the first reason stays: it is the older)
		s.stuck[a.volume()] = &stuckHold{a: a, gone: gone, err: err, since: s.clock()}
	}
}

// stillStuckLocked drops the entries whose process has gone since and
// answers the rest (s.mu held).
func (s *Store) stillStuckLocked() []*stuckHold {
	var out []*stuckHold
	for vol, st := range s.stuck {
		select {
		case <-st.gone:
			delete(s.stuck, vol)
		default:
			out = append(out, st)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].a.volume() < out[j].a.volume() })
	return out
}

// checkStuck refuses a's open or creation while something of a's that
// could not be ended is still there (looked at now).
func (s *Store) checkStuck(a Account) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.stuck[a.volume()]
	if st == nil {
		return nil
	}
	select {
	case <-st.gone:
		delete(s.stuck, a.volume())
		return nil
	default:
	}
	return fmt.Errorf("%w: %v. It is not opened again until that process is gone (it has been there since %s)",
		ErrHoldStuck, st.err, st.since.UTC().Format("2006-01-02 15:04:05 UTC"))
}

// stuckErr is every hold that is still stuck, as one error (nil: none).
func (s *Store) stuckErr() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var errs []error
	for _, st := range s.stillStuckLocked() {
		errs = append(errs, st.err)
	}
	return errors.Join(errs...)
}

// Stuck lists what could not be ended and is still there.
func (s *Store) Stuck() []StuckHold {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []StuckHold
	for _, st := range s.stillStuckLocked() {
		out = append(out, StuckHold{Account: st.a, Since: st.since, Why: st.err.Error()})
	}
	return out
}

// Problems are the standing conditions an admin has to see, each a
// sentence: what could not be ended, and a record that cannot be read
// (homes are then judged by what is on the disk — StateOf). Looked at when
// asked; nothing here is remembered beyond its cause.
func (s *Store) Problems() []string {
	var out []string
	for _, st := range s.Stuck() {
		out = append(out, st.Why)
	}
	s.recMu.Lock()
	_, err := s.readRecord()
	s.recMu.Unlock()
	if err != nil {
		out = append(out, fmt.Sprintf("xbind's record of the homes it keeps encrypted (%s) cannot be read: %v. Homes are judged by what is on the disk meanwhile; restore the file from a backup of data/ — xbind does not rewrite it", s.recordPath(), err))
	}
	return out
}
