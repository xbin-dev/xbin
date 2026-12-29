package boot

// covers D441 — turnsettle.go: a session whose turn is over says that it
// settles until what its tiles saved runs or doesn't, and its agent hears of
// it once that is so.

import (
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/xbin-dev/xbin/internal/turnhold"
)

// settleRig is a settling over what the test says is on its way.
type settleRig struct {
	*settling
	mu    sync.Mutex
	busy  map[string]bool
	heard []string
	saved [][]string
}

func newSettleRig() *settleRig {
	r := &settleRig{busy: map[string]bool{}}
	r.settling = &settling{
		saves: func(tiles []string) { r.mu.Lock(); r.saved = append(r.saved, tiles); r.mu.Unlock() },
		going: func(tile string) bool { r.mu.Lock(); defer r.mu.Unlock(); return r.busy[tile] },
		starter: func(id string) (string, string) {
			if id == "by-hand" {
				return "", ""
			}
			return "xbin/wsagent", "bob"
		},
		told: func(holder, user, kind, id string) {
			r.mu.Lock()
			r.heard = append(r.heard, holder+" "+user+" "+kind+" "+id)
			r.mu.Unlock()
		},
	}
	return r
}

func (r *settleRig) set(tile string, busy bool) { r.mu.Lock(); r.busy[tile] = busy; r.mu.Unlock() }
func (r *settleRig) said() []string             { r.mu.Lock(); defer r.mu.Unlock(); return slices.Clone(r.heard) }

func tilesHeld(tiles ...string) (out []turnhold.Held) {
	for _, t := range tiles {
		out = append(out, turnhold.Held{Tile: t})
	}
	return out
}

func TestATurnSettlesOnceItsTileRuns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newSettleRig()
		r.turn("s", tilesHeld("apps/a"), true)
		if r.of("s") {
			t.Fatal("it settles while its turn runs")
		}
		r.set("apps/a", true)
		r.turn("s", tilesHeld("apps/a"), false)
		time.Sleep(3 * time.Second)
		if !r.of("s") || len(r.said()) != 0 {
			t.Fatalf("while it is built: settles %v, told %v", r.of("s"), r.said())
		}
		r.set("apps/a", false)
		time.Sleep(settlingLook)
		synctest.Wait()
		if r.of("s") || !slices.Equal(r.said(), []string{"xbin/wsagent bob session s"}) {
			t.Fatalf("once it runs: settles %v, told %v", r.of("s"), r.said())
		}
		if len(r.saved) != 1 || !slices.Equal(r.saved[0], []string{"apps/a"}) {
			t.Fatalf("a save made at the turn's end is waited for: %v", r.saved)
		}
	})
}

// Several tiles settle once they were driven, whatever each says before.
func TestATurnOnSeveralSettlesOnceTheyWereDriven(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newSettleRig()
		r.turn("s", tilesHeld("apps/a", "apps/b"), false)
		time.Sleep(time.Second)
		if !r.of("s") {
			t.Fatal("it is over before anything was driven")
		}
		over := r.driven("s")
		r.set("apps/b", true)
		over()
		time.Sleep(time.Second)
		if !r.of("s") {
			t.Fatal("over while one of them is still built")
		}
		r.set("apps/b", false)
		time.Sleep(settlingLook)
		synctest.Wait()
		if r.of("s") || len(r.said()) != 1 {
			t.Fatalf("settles %v, told %v", r.of("s"), r.said())
		}
	})
}

func TestATurnSettlesForTwoMinutesAtMost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newSettleRig()
		r.set("apps/a", true)
		r.turn("s", tilesHeld("apps/a"), false)
		r.turn("t", tilesHeld("apps/a", "apps/b"), false) // …and one that nothing drives
		time.Sleep(settlingMax - time.Second)
		if !r.of("s") || !r.of("t") {
			t.Fatal("over before its time")
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if r.of("s") || r.of("t") || len(r.said()) != 2 {
			t.Fatalf("after two minutes: %v %v, told %v", r.of("s"), r.of("t"), r.said())
		}
	})
}

// A turn that begins while the one before settles is what the session is
// about now: nothing is told of the other.
func TestAnotherTurnEndsTheSettling(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newSettleRig()
		r.set("apps/a", true)
		r.turn("s", tilesHeld("apps/a"), false)
		r.turn("s", tilesHeld("apps/a"), true)
		synctest.Wait()
		if r.of("s") || len(r.said()) != 0 {
			t.Fatalf("in the next turn: settles %v, told %v", r.of("s"), r.said())
		}
		r.turn("s", tilesHeld("apps/a"), false)
		r.set("apps/a", false)
		time.Sleep(settlingLook)
		synctest.Wait()
		if r.of("s") || len(r.said()) != 1 {
			t.Fatalf("after it: settles %v, told %v", r.of("s"), r.said())
		}
	})
}

// A session nobody's agent started says and tells nothing of it.
func TestAPersonsOwnTurnTellsNobody(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newSettleRig()
		r.set("apps/a", true)
		r.turn("by-hand", tilesHeld("apps/a"), false)
		synctest.Wait()
		if r.of("by-hand") || len(r.said()) != 0 || len(r.saved) != 0 {
			t.Fatalf("settles %v, told %v, waited for %v", r.of("by-hand"), r.said(), r.saved)
		}
	})
}
