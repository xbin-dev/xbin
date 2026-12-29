// docroom.go — the memory that the processes which read documents
// (docproc.go) have together, and who gets it when there isn't enough for
// everybody. A tile has 2 GiB by default and holds everybody's conversations.
//
//   - A reader takes what its document's size asks for (docMem) before the
//     file is loaded: one that waits costs nothing.
//   - Who comes first is served first; a person goes before tools of agents
//     that came up to roomLead earlier, not before all of them: with a few
//     people at large workbooks somebody nearly always waits.
//   - Tools have roomTools together at the most (one by itself may have more),
//     so that a person who opens a file finds some. One that has to wait for
//     others holds back the tools after it, and no person.
//   - A workbook that somebody scrolls counts for what it really takes, also
//     towards what another sheet of it needs. Those that nobody is asking
//     anything are ended when that lets the next in the line begin
//     (bookShelf.makeWay), and left alone when it wouldn't.
//   - Waiting has a time of its own, and reading another: nobody's document
//     is said to be too slow because others' were. Who leaves waits no more,
//     and a tool call that waits holds up no other call (leaveToolSlot).
//   - A reading that has had readFair goes on only while nobody waits for what
//     it has, and is said to have made way. A person's makes way for people.
//   - A PDF is read in the backend itself, one at a time (docs_pdf.go). It
//     waits for none of this, and counts while it is open.
package main

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"
)

const (
	roomSize  = 1 << 30
	roomTools = 640 << 20
	roomLead  = 10 * time.Second
	readMost  = 640 << 20 // what one reader may take: the largest file there may be, and as many cells as are read of one, fit
)

var readFair = 15 * time.Second // of one reading, whoever waits (some seconds less than a person does)

// docMem is what the reader of a document may take: a small file that wants
// a gigabyte is one that was made to. (A million cells are 2 MB in a file at
// the least, and take 280 MB while they are read.)
func docMem(size int) int { return min(readMost, 288<<20+32*size) }

// docTurn is how long somebody waits for a document's turn, how long its
// reading may take then, and whether it is an agent's tool that asks.
type docTurn struct {
	wait, read time.Duration
	tool       bool
}

var (
	personsTurn = docTurn{wait: 20 * time.Second, read: 25 * time.Second}
	toolsTurn   = docTurn{wait: 40 * time.Second, read: 70 * time.Second, tool: true} // (a tool call has two minutes)
)

type docRoomT struct {
	mu    sync.Mutex
	size  int
	taken int
	tools int // of taken: the tools'
	line  []*docWant
}

// docShare is what somebody who comes more than once has of the room (its
// lock).
type docShare struct {
	n   int // what counts for them now
	due int // how many were given more for it, and don't have it in hand yet
}

type docWant struct {
	n    int       // how much there is to be in all,
	has  *docShare // …with what is there already (nil: nothing)
	more int       // what it was given
	tool bool
	at   time.Time
	ok   chan struct{}
}

var docRoom = &docRoomT{size: roomSize}

// take waits for n bytes, no longer than t.wait (then others are being read:
// errDocBusy) and not once ctx is done.
func (r *docRoomT) take(ctx context.Context, n int, t docTurn) error {
	_, err := r.takeMore(ctx, nil, n, t)
	return err
}

// takeMore is take for one that has something already, and is what that was
// short of n when its turn came. Until inHand its share is due.
func (r *docRoomT) takeMore(ctx context.Context, has *docShare, n int, t docTurn) (more int, err error) {
	w := &docWant{n: min(n, r.size), has: has, tool: t.tool, at: time.Now(), ok: make(chan struct{})}
	r.mu.Lock()
	r.line = append(r.line, w)
	r.nextLocked()
	r.mu.Unlock()
	select {
	case <-w.ok:
		return w.more, nil
	default:
		leaveToolSlot(ctx)
		books.makeWay()
	}
	late := time.NewTimer(t.wait)
	defer late.Stop()
	err = errDocBusy
	select {
	case <-w.ok:
		return w.more, nil
	case <-late.C:
	case <-ctx.Done():
		if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
			err = ctx.Err()
		}
	}
	r.mu.Lock()
	if i := slices.Index(r.line, w); i >= 0 {
		r.line = slices.Delete(r.line, i, i+1)
	} else { // (it came as this gave up)
		r.addLocked(-w.more, w.tool)
		if has != nil {
			has.due--
		}
	}
	r.nextLocked()
	r.mu.Unlock()
	books.makeWay()
	return 0, err
}

// give gives n bytes back. Who does that when a reading is over calls
// books.makeWay after it: the next in the line may need a little more.
func (r *docRoomT) give(n int, tool bool) { r.add(-min(n, r.size), tool) }

// add counts n bytes more, or fewer. What a reader takes already is counted
// even where that is more than there is: nobody new comes in until it isn't.
func (r *docRoomT) add(n int, tool bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.addLocked(n, tool)
	r.nextLocked()
}

// counts has n bytes count that nobody waited for, until over is called.
func (r *docRoomT) counts(n int) (over func()) {
	r.add(n, false)
	return func() { r.add(-n, false); books.makeWay() }
}

func (r *docRoomT) addLocked(n int, tool bool) {
	if r.taken += n; tool {
		r.tools += n
	}
}

// set has a share count for n from now on.
func (r *docRoomT) set(has *docShare, n int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.addLocked(n-has.n, false)
	has.n = n
	r.nextLocked()
}

// inHand: who was given more for a share has it in hand now, or doesn't want
// it any more.
func (r *docRoomT) inHand(has *docShare) {
	r.mu.Lock()
	has.due--
	r.mu.Unlock()
}

func (r *docRoomT) isDue(has *docShare) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return has.due > 0
}

func (w *docWant) needs() int {
	if w.has != nil {
		return max(0, w.n-w.has.n)
	}
	return w.n
}

// lacksLocked is how much too little there is for w.
func (r *docRoomT) lacksLocked(w *docWant) int {
	if n := w.needs(); n > 0 {
		return max(0, r.taken+n-r.size)
	}
	return 0
}

func (r *docRoomT) nextLocked() {
	for {
		i := r.firstLocked()
		if i < 0 || r.lacksLocked(r.line[i]) > 0 { // (nobody goes past the first: it would never fit)
			return
		}
		w := r.line[i]
		w.more = w.needs()
		r.addLocked(w.more, w.tool)
		if w.has != nil {
			w.has.due++
		}
		close(w.ok)
		r.line = slices.Delete(r.line, i, i+1)
	}
}

// firstLocked is whose turn is next (-1: nobody's).
func (r *docRoomT) firstLocked() int {
	person, tool := -1, -1
	for i, w := range r.line {
		switch {
		case w.needs() == 0: // (what somebody else reads now is what it waits for)
			return i
		case w.tool && tool < 0:
			tool = i
		case !w.tool && person < 0:
			person = i
		}
	}
	if tool >= 0 && r.tools > 0 && r.tools+r.line[tool].needs() > roomTools {
		tool = -1
	}
	if person < 0 || tool >= 0 && r.line[person].at.Sub(r.line[tool].at) > roomLead {
		return tool
	}
	return person
}

// next is how much the next in the line still lacks (0: nobody waits, or
// tools for each other), and its share.
func (r *docRoomT) next() (lacks int, has *docShare) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i := r.firstLocked(); i >= 0 {
		return r.lacksLocked(r.line[i]), r.line[i].has
	}
	return 0, nil
}

// pressed: somebody waits for what a reading has, and not for a moment only.
// For a person's that is another person, a tool having the time to wait for
// its end; for one that nobody is there for any more (left) it is anybody, at
// once.
func (r *docRoomT) pressed(tool, left bool) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	waits := slices.ContainsFunc(r.line, func(w *docWant) bool {
		return left || (tool || !w.tool) && time.Since(w.at) > time.Second
	})
	if tool || !waits {
		return waits
	}
	i := r.firstLocked()
	return i >= 0 && r.lacksLocked(r.line[i]) > 0
}

// reading is a context for one reading: it ends after t.read, and where
// somebody waits for what it has (pressed), after readFair, or at once if
// left says that nobody is there for it any more. done is to be called when
// it is over.
func reading(ctx context.Context, t docTurn, left func() bool) (_ context.Context, done func()) {
	ctx, end := context.WithCancelCause(ctx)
	ctx, cancel := context.WithTimeoutCause(ctx, t.read, errDocSlow)
	from := time.Now()
	look := time.AfterFunc(100*time.Millisecond, func() { // (most are over by then)
		for ctx.Err() == nil {
			if gone := left(); (gone || time.Since(from) > readFair) && docRoom.pressed(t.tool, gone) {
				end(errDocGaveWay)
				return
			}
			select {
			case <-ctx.Done():
			case <-time.After(100 * time.Millisecond):
			}
		}
	})
	return ctx, func() { look.Stop(); cancel(); end(nil) }
}

// docOnce asks one thing about a document, in a process that ends with the
// answer. Where the tile was short of memory or threads, not the document at
// fault, it is asked once more; a tool's too where it made way. (A page asks
// again by itself.)
func docOnce(ctx context.Context, f docFile, t docTurn, op string, args, out any) (file []byte, err error) {
	if f.mem == 0 {
		f.mem = docMem(len(f.data))
	}
	for range 2 {
		if file, err = docAsk(ctx, f, t, op, args, out); !errors.Is(err, errDocShort) && !(t.tool && errors.Is(err, errDocGaveWay)) {
			break
		}
	}
	return file, err
}

func docAsk(ctx context.Context, f docFile, t docTurn, op string, args, out any) ([]byte, error) {
	if err := docRoom.take(ctx, f.mem, t); err != nil {
		return nil, err
	}
	defer func() {
		docRoom.give(f.mem, t.tool)
		books.makeWay()
	}()
	ctx, done := reading(ctx, t, func() bool { return false })
	defer done()
	p, err := startDoc(ctx, f)
	if err != nil {
		return nil, err
	}
	defer p.close()
	return p.ask(ctx, op, args, out)
}
