package gitsrc

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/confine"
)

// budget.go — how much a remote may make xbind keep (D293). The remote
// chooses every byte a fetch receives, and how many: one that turns hostile
// — or is taken over — streams pack data for as long as it is listened to.
// Time alone doesn't bound that (five minutes of a fast link is tens of
// gigabytes), and a stage is on the workspace's disk. So:
//
//   - One operation on a stage (a Fetch, a Publishes) may add at most
//     MaxBytes to it. The stage's packs are measured while each fetch runs —
//     one listing of objects/pack, once a second; every object a fetch
//     receives lands there (fetch.unpackLimit=1) — and a fetch past the
//     budget is ended there, with ErrTooLarge. The budget is what a tile may
//     be, twice over: a fetch can't usefully bring more than the checkpoint
//     store would admit, and the commit's other trees, a short history and
//     the pack's own framing fit in the second half.
//   - A fetch that fails leaves nothing: what git had half-received
//     (objects/pack/tmp_*, a killed git's lock files) is removed after every
//     failed run, and an operation that fails removes its stage altogether —
//     a stage is a cache of what was fetched, and a failed operation's stage
//     may hold whole packs of objects nobody asked for, which nothing would
//     ever prune (a stage runs no gc). The next fetch makes it again, at the
//     cost of fetching one version in full.
//   - A stage that already holds more than the budget is emptied before it
//     is used: a cache larger than any version is no cache.

// DefaultMaxBytes is what one operation may add to a stage where the Remote
// names no bound: twice the checkpoint store's cap on a tile's content
// (2 GiB).
const DefaultMaxBytes = 4 << 30

// watchEvery is how often a running fetch's stage is measured.
const watchEvery = time.Second

// meter is one operation's budget on a stage.
type meter struct {
	dir  string
	base int64 // the stage's packs when the operation began
	max  int64
}

// over reports whether the operation has added more than its budget.
func (m *meter) over() bool {
	return m != nil && packBytes(m.dir)-m.base > m.max
}

// packBytes is the size of everything in the stage's objects/pack: packs,
// their indexes, and what a fetch is receiving. One listing of one
// directory of xbind's own.
func packBytes(stageDir string) int64 {
	dir := filepath.Join(stageDir, "objects", "pack")
	ents, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	var n int64
	for _, e := range ents {
		if fi, err := e.Info(); err == nil && fi.Mode().IsRegular() {
			n += fi.Size()
		}
	}
	return n
}

func (r *Remote) maxBytes() int64 {
	if r.MaxBytes > 0 {
		return r.MaxBytes
	}
	return DefaultMaxBytes
}

// begin starts an operation's budget on st; the stage's lock is held, so
// there is one per stage. end forgets it.
func (r *Remote) begin(st Stage) {
	r.opMu.Lock()
	if r.ops == nil {
		r.ops = map[string]*meter{}
	}
	r.ops[st.Dir] = &meter{dir: st.Dir, base: packBytes(st.Dir), max: r.maxBytes()}
	r.opMu.Unlock()
}

func (r *Remote) end(st Stage) {
	r.opMu.Lock()
	delete(r.ops, st.Dir)
	r.opMu.Unlock()
}

func (r *Remote) meterOf(st Stage) *meter {
	r.opMu.Lock()
	defer r.opMu.Unlock()
	return r.ops[st.Dir]
}

// watched runs one fetch (run) while its stage's budget is watched: past
// it the fetch is ended, and the answer is ErrTooLarge whatever git said on
// its way down.
func (r *Remote) watched(ctx context.Context, st Stage, url string, run func(context.Context) ([]byte, error)) ([]byte, error) {
	m := r.meterOf(st)
	if m == nil {
		return run(ctx)
	}
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	every := r.watchEvery
	if every <= 0 {
		every = watchEvery
	}
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-t.C:
				if m.over() {
					stop(ErrTooLarge)
					return
				}
			}
		}
	}()
	out, err := run(ctx)
	close(done)
	if errors.Is(context.Cause(ctx), ErrTooLarge) || m.over() {
		return out, tooLarge(url, m.max)
	}
	return out, err
}

// tooLarge is the refusal of a fetch past its budget.
func tooLarge(url string, max int64) error {
	return &Error{Kind: ErrUnreachable, err: ErrTooLarge,
		Msg: "What " + url + " sends for this version is larger than a tile may be (" + confine.SizeWords(int(max)) + "): it can't be imported."}
}

// clearLeftovers removes what a git that failed or was killed mid-run left
// in a stage: its lock files — its own top-level ones (config, HEAD,
// shallow, packed-refs) and any under refs/, a handful of refs xbind made —
// and what it was receiving, objects/pack/tmp_* and objects/incoming-*
// (a pack half written is no object of anything). xbind's own directory;
// the operation that holds the stage's lock is the only one in it.
func clearLeftovers(dir string) {
	clearGitLocks(dir)
	pack := filepath.Join(dir, "objects", "pack")
	if ents, err := os.ReadDir(pack); err == nil {
		for _, e := range ents {
			if strings.HasPrefix(e.Name(), "tmp_") || strings.HasPrefix(e.Name(), ".tmp-") {
				_ = os.RemoveAll(filepath.Join(pack, e.Name()))
			}
		}
	}
	if ents, err := os.ReadDir(filepath.Join(dir, "objects")); err == nil {
		for _, e := range ents {
			if strings.HasPrefix(e.Name(), "incoming-") || strings.HasPrefix(e.Name(), "tmp_objdir-") {
				_ = os.RemoveAll(filepath.Join(dir, "objects", e.Name()))
			}
		}
	}
}
