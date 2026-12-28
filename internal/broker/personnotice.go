package broker

// personnotice.go — xbind's own notices to a person about what is theirs: a
// tile's partition mode to decide, a consent asked for, a credential made
// for them, an import, their data deleted (D347, D438;
// docs/protocol/notifications.md §xbind's own). Each is a row in their
// inbox and a push, at the level of what it asks: quiet for what they may
// pick up when they like; normal for what they must know; important, and
// waiting for them, for what is stuck on them.
//
// What isn't quiet stands before them until it is done, so whoever tells
// one says when it is (noticeDone), from wherever it gets done. The two race
// — a request made and withdrawn, an update that fails and then goes
// through — so each kind is told and ended under a lock, by what is true
// then (noticeTurn). NoticeStands is the net under it: what a restart or a
// lost word left standing is ended at the person's next read.

import (
	"strings"
	"sync"

	"github.com/xbin-dev/xbin/internal/registry"
)

// PersonNotice is one notice to one person.
type PersonNotice struct {
	User, Tile        string // Tile "": an account's
	Kind, Title, Body string
	Link              string // workspace-relative
	Ref               string // what noticeDone names; a later notice of the same takes its row over
	Quiet             bool   // something finished, or is there to pick up
	Important         bool   // acting late costs them
	Needs             bool   // it waits for them
	Unpushed          bool   // its row alone: a push of its kind went out a moment ago
}

// SetPartitionNotice installs how a notice is told: the person's inbox row
// and its push (boot: the push plane). It wins over SetPartitionPush.
func (b *Broker) SetPartitionNotice(notice func(PersonNotice)) {
	w := b.partitionWiring()
	w.mu.Lock()
	w.notice = notice
	w.mu.Unlock()
}

// SetNoticeDone installs how a notice is ended: the row of tile's ref, of
// user or of everyone who was told ("").
func (b *Broker) SetNoticeDone(done func(user, tile, ref string)) {
	w := b.partitionWiring()
	w.mu.Lock()
	w.done = done
	w.mu.Unlock()
}

// tellPerson tells n.
func (b *Broker) tellPerson(n PersonNotice) {
	w := b.partitionWiring()
	w.mu.Lock()
	push, notice := w.push, w.notice
	w.mu.Unlock()
	switch {
	case notice != nil:
		notice(n)
	case push != nil && !n.Unpushed:
		push(n.User, n.Kind, n.Title, n.Body, n.Link, n.Ref)
	}
}

// noticeDone ends what was told of tile under ref: it is done. user "":
// for everyone who was told, for who did it isn't always who was.
func (b *Broker) noticeDone(user, tile, ref string) {
	w := b.partitionWiring()
	w.mu.Lock()
	done := w.done
	w.mu.Unlock()
	if done != nil {
		done(user, tile, ref)
	}
}

// noticeTurns is one lock a broker: a notice is told, or ended, by what is
// true while it is held.
var noticeTurns sync.Map // *Broker → *sync.Mutex

func (b *Broker) noticeTurn() (unlock func()) {
	v, _ := noticeTurns.LoadOrStore(b, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// The refs, by kind.
func switchRef(tile string) string      { return "partition-switch:" + tile }
func consentRef(from, to string) string { return "partition-consent:" + consentKey(from, to) }
func credentialRef(id string) string    { return "credential:" + id }
func importRef(tile string) string      { return "import:" + tile }

// modeSettled brings the notices about tile's partition mode in line with
// what is recorded now: a request that waits is told to the tile's managers
// (told: a new one came), and once none does, theirs are done — whoever
// decided it, from wherever, or the code that withdrew it.
func (b *Broker) modeSettled(tile string, told func()) {
	defer b.noticeTurn()()
	if b.modeWaits(tile) {
		if told != nil {
			told()
		}
		return
	}
	b.noticeDone("", tile, switchRef(tile))
}

// modeWaits reports whether tile's recorded mode has a request nobody has
// decided.
func (b *Broker) modeWaits(tile string) bool {
	pm := b.parts
	if pm == nil {
		return false
	}
	pm.mu.Lock()
	defer pm.mu.Unlock()
	rec := pm.recs[tile]
	return rec != nil && rec.Request != nil
}

// NoticeStands answers whether the waiting notice of user's about tile under
// ref still waits; known false: not one of these, or it can't be told.
func (b *Broker) NoticeStands(user, tile, ref string) (stands, known bool) {
	switch {
	case ref == switchRef(tile):
		c, ok := b.Reg.Component(tile)
		if !ok {
			return false, true
		}
		st, _, req := c.PartitionState()
		return st == registry.PartitionPending && req != nil && !req.Declined, true
	case strings.HasPrefix(ref, "credential:"):
		_, ok := b.heldCredentialOf(user, strings.TrimPrefix(ref, "credential:"))
		return ok, true
	case strings.HasPrefix(ref, "partition-consent:"):
		from, to, ok := consentEdgeOf(strings.TrimPrefix(ref, "partition-consent:"))
		if !ok {
			return false, false
		}
		if !b.Policies().PartitionConsent {
			return false, true // the workspace asks nobody any more
		}
		if _, there := b.Reg.Component(from); !there {
			return false, true
		}
		if _, there := b.Reg.Component(to); !there {
			return false, true
		}
		return !b.consentHolds(user, from, to), true
	}
	return false, false
}
