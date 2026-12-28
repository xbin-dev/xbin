package broker

// tiledelete_wipe.go — the wipe of a deleted tile (D352; plans/tile-delete.md
// §The wipe): one loop with one one-shot timer to the earliest time a record
// asks for. Each pass is one listing of data/deleted/ (never a walk, nothing
// per save or request): a record whose wipe fell due is begun — deleted →
// wiping under its lock, so a restore racing it loses or wins whole — and
// its steps run (tiledelete_wipesteps.go), keys first; a record a step
// failed in is tried again with backoff. The service keeps nothing but the
// records: a restart reads them again and goes on.
//
// The owner's decision on a wipe overdue at a start: one that was already
// due when xbind started waits 24 hours from that start (OverdueSince),
// and its admins and managers are told at once, so someone who relied on
// the week can still restore or postpone it. A wipe asked at once while
// xbind runs (POST …/wipe, POST /tiles/delete {wipe: "now"}) is not
// overdue: it begins in the request.
//
// Routes (docs/protocol/tile-wipe.md):
//
//	POST /tiles/deleted/{id}/wipe {confirm}       a workspace admin: the wipe begins now (202)
//	POST /tiles/deleted/{id}/postpone {days}      a workspace admin: the wipe days later

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/tiledelete"
)

// tileWipeDocs is the protocol page every refusal of the wipe's and the
// archive's routes points at.
const tileWipeDocs = "/docs/protocol/tile-wipe.md"

// WipeClock is how the wipe service reads the time and sets its timer
// (tests drive it).
type WipeClock interface {
	Now() time.Time
	NewTimer(d time.Duration) WipeTimer
}

// WipeTimer is a one-shot timer.
type WipeTimer interface {
	C() <-chan time.Time
	Stop() bool
}

// hostWipeClock is the host's clock, shifted by Offset — the test knob
// XBIN_TEST_WIPE_CLOCK (boot), zero everywhere else.
type hostWipeClock struct{ offset time.Duration }

func (c hostWipeClock) Now() time.Time { return time.Now().Add(c.offset) }

func (c hostWipeClock) NewTimer(d time.Duration) WipeTimer { return hostTimer{time.NewTimer(d)} }

type hostTimer struct{ t *time.Timer }

func (t hostTimer) C() <-chan time.Time { return t.t.C }
func (t hostTimer) Stop() bool          { return t.t.Stop() }

// WipeOptions configure the service (boot).
type WipeOptions struct {
	Clock WipeClock // nil: the host's
	// Offset shifts the host's clock (XBIN_TEST_WIPE_CLOCK, tests only).
	Offset time.Duration
}

const (
	wipeMaxSleep = time.Hour // a pass at least this often
	// wipeDownloadWait: a wipe that falls due while its archive is being
	// downloaded waits for the download this long at most, then cuts it
	wipeDownloadWait = 24 * time.Hour
	// wipeSoon: the "wiped tomorrow" notice, this long before
	wipeSoon = 24 * time.Hour
)

// wipeBackoff is the wait before a failed wipe is tried again, by how many
// times it failed in a row.
func wipeBackoff(failures int) time.Duration {
	steps := []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour}
	if failures-1 < len(steps) {
		return steps[max(failures-1, 0)]
	}
	return 6 * time.Hour
}

// wipeService is a broker's wipe loop.
type wipeService struct {
	b     *Broker
	clock WipeClock

	mu       sync.Mutex
	cond     *sync.Cond
	running  bool
	started  time.Time // this xbind's start, as the service's clock read it
	marked   bool      // the first pass marked what was overdue at the start
	kicked   bool
	parked   bool
	parkedAt time.Time
	refused  map[string]bool // records whose targets aren't their own: said once
	kick     chan struct{}
	ctx      context.Context
	cancel   context.CancelFunc
	done     chan struct{}
}

var wipeServices sync.Map // *Broker → *wipeService

func (b *Broker) wipes() *wipeService {
	v, _ := wipeServices.LoadOrStore(b, newWipeService(b, nil))
	return v.(*wipeService)
}

func newWipeService(b *Broker, clock WipeClock) *wipeService {
	if clock == nil {
		clock = hostWipeClock{}
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &wipeService{b: b, clock: clock, kick: make(chan struct{}, 1), ctx: ctx, cancel: cancel, done: make(chan struct{}), refused: map[string]bool{}}
	s.cond = sync.NewCond(&s.mu)
	s.started = clock.Now().UTC()
	return s
}

// wipeNow is the service's time.
func (b *Broker) wipeNow() time.Time { return b.wipes().clock.Now().UTC() }

// StartTileWipes starts the wipe loop (boot, after RecoverTileDeletes).
func (b *Broker) StartTileWipes(o WipeOptions) {
	clock := o.Clock
	if clock == nil {
		clock = hostWipeClock{offset: o.Offset}
	}
	s := newWipeService(b, clock)
	if v, loaded := wipeServices.LoadOrStore(b, s); loaded {
		old := v.(*wipeService)
		old.mu.Lock()
		was := old.running
		old.mu.Unlock()
		if was {
			return
		}
		wipeServices.Store(b, s)
	}
	if o.Offset != 0 {
		slog.Warn("tile wipes: the wipe service's clock is shifted (XBIN_TEST_WIPE_CLOCK) — a test knob; never set it on a workspace with data", "offset", o.Offset)
	}
	s.mu.Lock()
	s.running = true
	s.mu.Unlock()
	go s.loop()
}

// StopTileWipes stops the loop and waits for it: a step under way is cut
// at its next check and left as written — the next start goes on.
func (b *Broker) StopTileWipes() {
	v, ok := wipeServices.Load(b)
	if !ok {
		return
	}
	s := v.(*wipeService)
	s.cancel()
	s.mu.Lock()
	running := s.running
	s.cond.Broadcast()
	s.mu.Unlock()
	if running {
		<-s.done
	}
}

// KickTileWipes makes the loop look at the records now.
func (b *Broker) KickTileWipes() { b.wipes().kickNow() }

func (s *wipeService) kickNow() {
	s.mu.Lock()
	s.kicked = true
	s.cond.Broadcast()
	s.mu.Unlock()
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// SettleTileWipes returns once the loop waits for a timer the clock hasn't
// reached, with no kick pending — or ctx ends. For tests.
func (b *Broker) SettleTileWipes(ctx context.Context) error {
	s := b.wipes()
	stop := context.AfterFunc(ctx, func() {
		s.mu.Lock()
		s.cond.Broadcast()
		s.mu.Unlock()
	})
	defer stop()
	s.mu.Lock()
	defer s.mu.Unlock()
	for !(s.parked && !s.kicked && s.clock.Now().Before(s.parkedAt)) {
		if err := ctx.Err(); err != nil {
			return err
		}
		s.cond.Wait()
	}
	return nil
}

func (s *wipeService) loop() {
	defer close(s.done)
	for {
		s.mu.Lock()
		s.kicked = false // the pass to come covers every kick so far
		s.mu.Unlock()
		wake := s.b.wipePass(s.ctx)
		now := s.clock.Now()
		if wake.IsZero() || wake.Sub(now) > wipeMaxSleep {
			wake = now.Add(wipeMaxSleep)
		}
		d := max(wake.Sub(now), 0)
		t := s.clock.NewTimer(d)
		s.mu.Lock()
		s.parked, s.parkedAt = true, now.Add(d)
		s.cond.Broadcast()
		s.mu.Unlock()
		for waiting := true; waiting; {
			select {
			case <-s.ctx.Done():
				t.Stop()
				return
			case <-t.C():
				waiting = false
			case <-s.kick:
				s.mu.Lock()
				waiting = !s.kicked
				s.mu.Unlock()
				if !waiting {
					t.Stop()
				}
			}
		}
		s.mu.Lock()
		s.parked = false
		s.cond.Broadcast()
		s.mu.Unlock()
	}
}

// wipePass looks at every record once (one listing of data/deleted): marks
// what was overdue at this xbind's start (the first pass only), sends what
// a record's time asks for, begins and runs every wipe that is due or was
// begun, and answers the earliest time a record asks to be looked at again
// (zero: none).
func (b *Broker) wipePass(ctx context.Context) time.Time {
	s := b.wipes()
	area := b.tdel().area
	recs, _ := area.List()
	slices.Reverse(recs) // oldest first
	s.mu.Lock()
	first, start := !s.marked, s.started
	s.marked = true
	s.mu.Unlock()
	var wake time.Time
	soonest := func(t time.Time) {
		if !t.IsZero() && (wake.IsZero() || t.Before(wake)) {
			wake = t
		}
	}
	for _, rec := range recs {
		if ctx.Err() != nil {
			return wake
		}
		if rec.Check() != nil {
			continue
		}
		now := s.clock.Now().UTC()
		switch rec.State {
		case tiledelete.Wiping:
			if rec.Wipe != nil && rec.Wipe.NextTry.After(now) {
				soonest(rec.Wipe.NextTry)
				continue
			}
			soonest(b.runWipe(ctx, rec.ID))
		case tiledelete.Deleted:
			if err := rec.CheckWipeTargets(); err != nil {
				s.mu.Lock()
				said := s.refused[rec.ID]
				s.refused[rec.ID] = true
				s.mu.Unlock()
				if !said {
					slog.Error("tile wipe: a record names something not its own; it is never wiped — an admin must look", "id", rec.ID, "err", err)
				}
				continue
			}
			if first {
				if r, err := area.Transition(rec.ID, []tiledelete.State{tiledelete.Deleted}, func(r *tiledelete.Record) error {
					if !tiledelete.MarkOverdue(r, start) {
						return errUnchanged
					}
					return nil
				}); err == nil {
					rec = r
					slog.Warn("tile wipe: due when xbind started — it waits 24 hours from the start", "tile", rec.Tile, "id", rec.ID, "until", tiledelete.Due(rec))
					b.publishDeleted("grace", rec)
					b.tellGrace(rec)
				}
			}
			due := tiledelete.Due(rec)
			if due.After(now) {
				soonest(due)
				if due.Sub(now) <= wipeSoon {
					b.tellSoon(rec)
				} else {
					soonest(due.Add(-wipeSoon))
				}
				continue
			}
			if b.archiveRunning(rec.ID) && now.Before(due.Add(wipeDownloadWait)) {
				soonest(now.Add(time.Minute)) // a download of its archive runs: the wipe waits for it (a day at most)
				continue
			}
			if _, err := b.beginWipe(rec.ID, nil, false); err != nil {
				var es *tiledelete.ErrState
				if !errors.As(err, &es) {
					slog.Error("tile wipe: couldn't begin", "tile", rec.Tile, "id", rec.ID, "err", err)
					soonest(now.Add(time.Minute))
				}
				continue
			}
			soonest(b.runWipe(ctx, rec.ID))
		}
	}
	return wake
}

var errUnchanged = errors.New("unchanged")

// beginWipe takes record id from deleted to wiping — compare-and-set under
// its lock: of a restore, a postpone and a wipe racing for it exactly one
// wins — by who (nil: the schedule); now: asked at once (AskNow). What
// overwriting means on each holding root is decided here, once. A download
// of its archive is cut (asked at once) — the schedule waited for it.
func (b *Broker) beginWipe(id string, who *tiledelete.Who, now bool) (*tiledelete.Record, error) {
	at := b.wipeNow()
	rec, err := b.tdel().area.Transition(id, []tiledelete.State{tiledelete.Deleted}, func(r *tiledelete.Record) error {
		if err := r.CheckWipeTargets(); err != nil {
			return err
		}
		by := tiledelete.Who{Via: "schedule", At: at}
		if who != nil {
			by = *who
		}
		if now {
			tiledelete.AskNow(r, by, at)
		}
		w := &tiledelete.Wipe{By: by, Began: at, Steps: []tiledelete.WipeStep{}}
		for _, h := range r.Holds {
			w.Shred = append(w.Shred, tiledelete.Viability(b.Reg.Root, h))
		}
		r.State, r.Wipe = tiledelete.Wiping, w
		return nil
	})
	if err != nil {
		return rec, err
	}
	slog.Warn("tile wipe: begun", "tile", rec.Tile, "id", id, "by", rec.Wipe.By.Name(), "via", rec.Wipe.By.Via)
	b.cutArchives(id)
	b.publishDeleted("wiping", rec)
	b.wipes().kickNow()
	return rec, nil
}

// runWipe runs record id's wipe on from where it stands and answers when
// to look again (zero: it ended — the record is gone — or isn't wiping).
// A step that fails leaves the record wiping, its error and next try
// written, said to its admins and managers; one a test killed is left as a
// crash leaves it.
func (b *Broker) runWipe(ctx context.Context, id string) time.Time {
	area := b.tdel().area
	rec, err := area.Load(id)
	if err != nil || rec.State != tiledelete.Wiping || rec.Wipe == nil {
		return time.Time{}
	}
	err = b.wipeSteps(ctx, rec)
	switch {
	case err == nil:
		return time.Time{}
	case errors.Is(err, errTestCrash), ctx.Err() != nil:
		return time.Time{}
	}
	now := b.wipeNow()
	var failed *tiledelete.Record
	failed, serr := area.Transition(id, []tiledelete.State{tiledelete.Wiping}, func(r *tiledelete.Record) error {
		r.Wipe.Error, r.Wipe.FailedAt = err.Error(), now
		r.Wipe.Failures++
		r.Wipe.NextTry = now.Add(wipeBackoff(r.Wipe.Failures))
		return nil
	})
	if serr != nil {
		slog.Error("tile wipe: a step failed, and the failure couldn't be written", "id", id, "err", err, "write", serr)
		return now.Add(wipeBackoff(1))
	}
	slog.Error("tile wipe: a step failed; tried again later", "tile", failed.Tile, "id", id, "err", err, "next", failed.Wipe.NextTry, "keysGone", failed.Wipe.KeysGone)
	b.publishDeleted("wipe-failed", failed)
	b.tellFailed(failed)
	return failed.Wipe.NextTry
}

// ---- routes ----

type wipeBody struct {
	Confirm string `json:"confirm"`
}

// loadForAdmin is record id for a workspace admin's act on it, the 404 and
// 403 written otherwise.
func (b *Broker) loadForAdmin(w http.ResponseWriter, r *http.Request, what string) (auth.Principal, *tiledelete.Record, bool) {
	p, ok := b.deletePerson(w, r, true)
	if !ok {
		return p, nil, false
	}
	rec, err := b.tdel().area.Load(r.PathValue("id"))
	if err != nil || !b.mayRestore(p, rec) {
		server.WriteError(w, http.StatusNotFound, "no such deleted tile", tileWipeDocs)
		return p, nil, false
	}
	if !b.IsAdmin(p) {
		server.WriteError(w, http.StatusForbidden, what+" is a workspace admin's act", tileWipeDocs)
		return p, nil, false
	}
	return p, rec, true
}

// POST /tiles/deleted/{id}/wipe {confirm} — the wipe begins now.
func (b *Broker) apiTileWipe(w http.ResponseWriter, r *http.Request) {
	p, rec, ok := b.loadForAdmin(w, r, "wiping a deleted tile's data now")
	if !ok {
		return
	}
	var body wipeBody
	if err := server.DecodeJSON(r, &body); err != nil {
		server.WriteError(w, http.StatusBadRequest, "need {confirm}", tileWipeDocs)
		return
	}
	if body.Confirm != rec.Tile {
		server.WriteJSON(w, http.StatusConflict, map[string]any{"error": "wiping can't be undone: type the tile's path to confirm: " + rec.Tile,
			"confirm": rec.Tile, "docs": tileWipeDocs})
		return
	}
	who := whoOf(p, b.wipeNow())
	got, err := b.beginWipe(rec.ID, &who, true)
	var es *tiledelete.ErrState
	switch {
	case errors.As(err, &es):
		server.WriteJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "state": es.State, "docs": tileWipeDocs})
		return
	case errors.Is(err, tiledelete.ErrNotFound):
		server.WriteError(w, http.StatusNotFound, "no such deleted tile", tileWipeDocs)
		return
	case err != nil:
		server.WriteError(w, http.StatusInternalServerError, err.Error(), tileWipeDocs)
		return
	}
	server.WriteJSON(w, http.StatusAccepted, map[string]any{"id": got.ID, "tile": got.Tile, "state": got.State, "wipe": b.wipeView(got)})
}

type postponeBody struct {
	Days int `json:"days"`
}

// POST /tiles/deleted/{id}/postpone {days} — the wipe days later.
func (b *Broker) apiTilePostpone(w http.ResponseWriter, r *http.Request) {
	p, rec, ok := b.loadForAdmin(w, r, "postponing a wipe")
	if !ok {
		return
	}
	var body postponeBody
	if err := server.DecodeJSON(r, &body); err != nil || body.Days < 1 || body.Days > tiledelete.MaxPostponeDays {
		server.WriteError(w, http.StatusBadRequest, fmt.Sprintf("need {days: 1..%d}", tiledelete.MaxPostponeDays), tileWipeDocs)
		return
	}
	now := b.wipeNow()
	got, err := b.tdel().area.Transition(rec.ID, []tiledelete.State{tiledelete.Deleted}, func(r *tiledelete.Record) error {
		return tiledelete.PostponeBy(r, body.Days, whoOf(p, now), now)
	})
	var es *tiledelete.ErrState
	switch {
	case errors.As(err, &es):
		server.WriteJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "state": es.State, "docs": tileWipeDocs})
		return
	case err != nil:
		server.WriteError(w, http.StatusInternalServerError, err.Error(), tileWipeDocs)
		return
	}
	slog.Warn("tile wipe: postponed", "tile", got.Tile, "id", got.ID, "by", whoOf(p, now).Name(), "days", body.Days, "until", got.WipeAt)
	b.publishDeleted("postponed", got)
	b.toldDone(got, toldSoon, toldGrace)
	b.wipes().kickNow()
	server.WriteJSON(w, http.StatusOK, map[string]any{"id": got.ID, "tile": got.Tile, "state": got.State, "wipe": b.wipeView(got)})
}

// wipeView is a record's wipe as the routes answer it: {at, overdueSince?,
// state, error?, nextTry?, keysGone?, shred: {viable, why}}; nil for a record
// that waits for no wipe.
func (b *Broker) wipeView(r *tiledelete.Record) map[string]any {
	st := tiledelete.WipeState(r)
	if st == "" {
		return nil
	}
	v := map[string]any{"state": st}
	switch r.State {
	case tiledelete.Deleted:
		v["at"] = tiledelete.Due(r)
		if !r.OverdueSince.IsZero() {
			v["overdueSince"] = r.OverdueSince
		}
		var sh []tiledelete.Shred
		for _, h := range r.Holds {
			sh = append(sh, tiledelete.Viability(b.Reg.Root, h))
		}
		ok, why := tiledelete.Combined(sh)
		v["shred"] = map[string]any{"viable": ok, "why": why}
	case tiledelete.Wiping:
		v["at"], v["began"], v["by"] = r.Wipe.Began, r.Wipe.Began, r.Wipe.By
		ok, why := tiledelete.Combined(r.Wipe.Shred)
		v["shred"] = map[string]any{"viable": ok, "why": why}
		v["keysGone"] = r.Wipe.KeysGone
		if r.Wipe.Error != "" {
			v["error"], v["nextTry"], v["failures"] = r.Wipe.Error, r.Wipe.NextTry, r.Wipe.Failures
		}
		done := 0
		for _, s := range r.Wipe.Steps {
			if s.Done {
				done++
			}
		}
		v["steps"] = map[string]int{"done": done, "of": len(wipePlan(r))}
	}
	return v
}

// wipeAlerts are the admins' alerts of the wipes: a failed one (crit, with
// its reason and next try), one in its grace (warn), one due within a day
// (warn), a record no wipe can act on (crit). A pure function of the
// records (one listing).
func wipeAlerts(recs []*tiledelete.Record, now time.Time) []Alert {
	var out []Alert
	for _, r := range recs {
		switch tiledelete.WipeState(r) {
		case tiledelete.WipeFailed:
			keys := "its keys are not all destroyed yet"
			if r.Wipe.KeysGone {
				keys = "its keys are destroyed (its data is unreadable)"
			}
			out = append(out, Alert{Level: "crit", Kind: "tile-wipe", Tile: r.Tile, Message: fmt.Sprintf(
				"the wipe of the deleted tile %s failed (%s): %s; tried again at %s (record %s)", r.Tile, r.Wipe.Error, keys,
				r.Wipe.NextTry.Format(time.RFC3339), r.ID)})
		case tiledelete.WipeGrace:
			out = append(out, Alert{Level: "warn", Kind: "tile-wipe", Tile: r.Tile, Message: fmt.Sprintf(
				"the deleted tile %s was due to be wiped when xbind started: it waits until %s — restore it or postpone the wipe before then (record %s)",
				r.Tile, tiledelete.Due(r).Format(time.RFC3339), r.ID)})
		case tiledelete.WipeScheduled:
			if err := r.CheckWipeTargets(); err != nil {
				out = append(out, Alert{Level: "crit", Kind: "tile-wipe", Tile: r.Tile, Message: err.Error() + " — an admin must look at " + strings.Join(r.Holds, ", ")})
			} else if due := tiledelete.Due(r); due.Sub(now) <= wipeSoon && r.WipeNow == nil {
				out = append(out, Alert{Level: "warn", Kind: "tile-wipe", Tile: r.Tile, Message: fmt.Sprintf(
					"the deleted tile %s is wiped at %s (record %s)", r.Tile, due.Format(time.RFC3339), r.ID)})
			}
		}
	}
	return out
}

// envWipeClock reads XBIN_TEST_WIPE_CLOCK (boot): the offset the wipe
// service's clock runs at, for tests of the schedule. Not a duration: none.
func envWipeClock() time.Duration {
	d, err := time.ParseDuration(strings.TrimPrefix(os.Getenv("XBIN_TEST_WIPE_CLOCK"), "+"))
	if err != nil {
		return 0
	}
	return d
}

// EnvWipeOptions are the service's options from the environment (boot).
func EnvWipeOptions() WipeOptions { return WipeOptions{Offset: envWipeClock()} }
