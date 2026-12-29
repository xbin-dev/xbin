// docroom.go — the memory that the processes which read documents
// (docproc.go) have together, and who gets it when there isn't enough for
// everybody. A tile has 2 GiB by default and holds everybody's conversations.
//
//   - A reader takes what its document's size asks for (docMem) before the
//     file is loaded: one that waits costs nothing.
//   - Who comes first is served first, people before the agents' tools. Those
//     have roomTools together at the most (one by itself may have more), so
//     that a person who opens a file finds some.
//   - A workbook that somebody scrolls counts for what it really takes. Those
//     that nobody is asking anything are ended when that lets the next in the
//     line begin (bookShelf.makeWay), and left alone when it wouldn't.
//   - Waiting has a time of its own, and reading another: nobody's document
//     is said to be too slow because others' were. Who leaves waits no more.
//   - A reading that has had readFair goes on only while nobody waits.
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
	readMost  = 640 << 20 // what one reader may take: the largest file there may be, and as many cells as are read of one, fit
)

var readFair = 20 * time.Second // of one reading, whoever waits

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

type docWant struct {
	n    int
	tool bool
	ok   chan struct{}
}

var docRoom = &docRoomT{size: roomSize}

// take waits for n bytes, no longer than t.wait (then others are being read:
// errDocBusy) and not once ctx is done.
func (r *docRoomT) take(ctx context.Context, n int, t docTurn) error {
	w := &docWant{min(n, r.size), t.tool, make(chan struct{})}
	r.mu.Lock()
	r.line = append(r.line, w)
	r.nextLocked()
	r.mu.Unlock()
	select {
	case <-w.ok:
		return nil
	default:
		books.makeWay()
	}
	late := time.NewTimer(t.wait)
	defer late.Stop()
	err := error(errDocBusy)
	select {
	case <-w.ok:
		return nil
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
		r.addLocked(-w.n, w.tool)
	}
	r.nextLocked()
	r.mu.Unlock()
	books.makeWay()
	return err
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

func (r *docRoomT) addLocked(n int, tool bool) {
	if r.taken += n; tool {
		r.tools += n
	}
}

func (r *docRoomT) nextLocked() {
	for {
		i := r.firstLocked()
		if i < 0 || r.taken+r.line[i].n > r.size { // (nobody goes past the first: it would never fit)
			return
		}
		w := r.line[i]
		r.addLocked(w.n, w.tool)
		close(w.ok)
		r.line = slices.Delete(r.line, i, i+1)
	}
}

// firstLocked is whose turn is next (-1: nobody's): a person's, or else a
// tool's, but for one that has to wait for other tools.
func (r *docRoomT) firstLocked() int {
	if i := slices.IndexFunc(r.line, func(w *docWant) bool { return !w.tool }); i >= 0 {
		return i
	}
	return slices.IndexFunc(r.line, func(w *docWant) bool { return r.tools == 0 || r.tools+w.n <= roomTools })
}

// lacks is how much the next in the line still needs (0: nobody waits).
func (r *docRoomT) lacks() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i := r.firstLocked(); i >= 0 {
		return max(0, r.line[i].n-(r.size-r.taken))
	}
	return 0
}

// waits: somebody is in the line.
func (r *docRoomT) waits() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.line) > 0
}

// reading is a context for one reading: it ends after t.read, and when
// somebody waits, after readFair, or at once if left says that nobody is
// there for it any more. done is to be called when it is over.
func reading(ctx context.Context, t docTurn, left func() bool) (_ context.Context, done func()) {
	ctx, end := context.WithCancelCause(ctx)
	ctx, cancel := context.WithTimeoutCause(ctx, t.read, errDocSlow)
	from := time.Now()
	look := time.AfterFunc(100*time.Millisecond, func() { // (most are over by then)
		for ctx.Err() == nil {
			if docRoom.waits() && (time.Since(from) > readFair || left()) {
				end(errDocSlow)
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
// fault, it is asked once more.
func docOnce(ctx context.Context, f docFile, t docTurn, op string, args, out any) (file []byte, err error) {
	if f.mem == 0 {
		f.mem = docMem(len(f.data))
	}
	for range 2 {
		if file, err = docAsk(ctx, f, t, op, args, out); !errors.Is(err, errDocShort) {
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
