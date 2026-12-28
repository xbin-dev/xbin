package inbox

// store.go — one person's rows in the file: their bucket, its counters,
// moving a row between the inbox (live) and history (hist), the indexes
// that follow it, and the pruning every touch of the person runs. Nothing
// here visits another person.

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"encoding/json"
	"slices"

	bolt "go.etcd.io/bbolt"
)

// personMeta is a person's counters.
type personMeta struct {
	Seq     uint64 `json:"seq"`
	Pruned  uint64 `json:"pruned,omitempty"` // the highest seq of a deleted row: an older sweep cursor resets
	Live    int    `json:"live"`
	Hist    int    `json:"hist"`
	Swept   int64  `json:"swept,omitempty"`   // the last age sweep of history
	Created int64  `json:"created,omitempty"` // the account's creation stamp these rows belong to
	// Muted is the push plane's muted tiles as this store last wrote or
	// read them (prefs.go): a difference is a change an older xbind made.
	Muted    []string `json:"muted,omitempty"`
	Mirrored bool     `json:"mirrored,omitempty"`
	// Pointer is when the person found the inbox's page (pointer.go): the
	// alert that names it isn't raised for them after.
	Pointer int64 `json:"pointer,omitempty"`
}

// person is one person's bucket inside a transaction.
type person struct {
	s    *Store
	tx   *bolt.Tx
	user string
	now  int64

	b                     *bolt.Bucket
	live, hist, refs, seq *bolt.Bucket
	m                     personMeta
	dirty                 bool

	rows    []*Row // the live rows once loaded (loadLive), kept in step by save/del
	loaded  bool
	added   []string     // ids this transaction added
	changed []string     // ids whose state or content changed
	cleared []ClearedRow // rows whose alert goes from the phones (event.go: the clearing push)
	op      string       // the event's op ("" = by what changed)
	final   Tally        // the counts at commit (the event's)
	phone   *bool        // hasPhone, once asked
}

func personKey(user string) []byte { return []byte("p/" + user) }

// personR opens user's bucket for reading; nil when they have none.
func (s *Store) personR(tx *bolt.Tx, user string) *person {
	if tx == nil {
		return nil // no file yet
	}
	b := tx.Bucket(personKey(user))
	if b == nil {
		return nil
	}
	p := &person{s: s, tx: tx, user: user, now: s.o.Now().Unix(), b: b,
		live: b.Bucket(bLive), hist: b.Bucket(bHist), refs: b.Bucket(bRefs), seq: b.Bucket(bSeq)}
	if v := b.Get(kMeta); v != nil {
		_ = json.Unmarshal(v, &p.m)
	}
	return p
}

// personW opens (creating) user's bucket for writing. created is the
// account's stamp: rows of an earlier account with the id go first.
func (s *Store) personW(tx *bolt.Tx, user string, created int64) (*person, error) {
	if p := s.personR(tx, user); p != nil {
		switch {
		case p.m.Created == 0 && created > 0: // a stamp it was made without: adopted
			p.m.Created, p.dirty = created, true
			return p, nil
		case created <= p.m.Created:
			return p, nil
		}
		if err := s.dropPerson(tx, p); err != nil { // an earlier account with the id
			return nil, err
		}
	}
	b, err := tx.CreateBucket(personKey(user))
	if err != nil {
		return nil, err
	}
	p := &person{s: s, tx: tx, user: user, now: s.o.Now().Unix(), b: b, dirty: true}
	p.m.Created = created
	for _, sub := range []struct {
		dst  **bolt.Bucket
		name []byte
	}{{&p.live, bLive}, {&p.hist, bHist}, {&p.refs, bRefs}, {&p.seq, bSeq}} {
		if *sub.dst, err = b.CreateBucket(sub.name); err != nil {
			return nil, err
		}
	}
	return p, nil
}

// dropPerson deletes p's bucket and their refusers entries.
func (s *Store) dropPerson(tx *bolt.Tx, p *person) error {
	ru := tx.Bucket(bRefUsers)
	if p.refs != nil {
		c := p.refs.Cursor()
		for k, _ := c.First(); k != nil; k, _ = c.Next() {
			if err := ru.Delete(refUserKey(k, p.user)); err != nil {
				return err
			}
		}
	}
	return tx.DeleteBucket(personKey(p.user))
}

// flush writes p's counters when they changed.
func (p *person) flush() error {
	if !p.dirty {
		return nil
	}
	raw, err := json.Marshal(&p.m)
	if err != nil {
		return err
	}
	p.dirty = false
	return p.b.Put(kMeta, raw)
}

func refKey(sender, tile, ref string) []byte {
	return []byte(sender + "\x00" + tile + "\x00" + ref)
}

func refUserKey(ref []byte, user string) []byte {
	k := make([]byte, 0, len(ref)+1+len(user))
	k = append(k, ref...)
	k = append(k, 0)
	return append(k, user...)
}

func seqKey(n uint64) []byte {
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], n)
	return b[:]
}

func (s *Store) decode(raw []byte) (*Row, error) {
	s.decoded.Add(1)
	var r Row
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, err
	}
	r.before()
	return &r, nil
}

// get finds a row by id, in the inbox or history.
func (p *person) get(id string) *Row {
	for _, b := range []*bolt.Bucket{p.live, p.hist} {
		if v := b.Get([]byte(id)); v != nil {
			if r, err := p.s.decode(v); err == nil {
				return r
			}
		}
	}
	return nil
}

// getRef finds the row of (sender, tile, ref).
func (p *person) getRef(sender, tile, ref string) *Row {
	if ref == "" {
		return nil
	}
	id := p.refs.Get(refKey(sender, tile, ref))
	if id == nil {
		return nil
	}
	return p.get(string(id))
}

// loadLive reads the live rows (at most Limits.Live and the one being
// added: bounded).
func (p *person) loadLive() ([]*Row, error) {
	if p.loaded {
		return p.rows, nil
	}
	p.rows = p.rows[:0]
	err := p.live.ForEach(func(_, v []byte) error {
		r, err := p.s.decode(v)
		if err != nil {
			return nil // a row this xbind can't read is left alone
		}
		p.rows = append(p.rows, r)
		return nil
	})
	p.loaded = err == nil
	return p.rows, err
}

// save writes r after a change: a new seq, the bucket its state belongs in
// (was: its state before, "" for a new row), the indexes.
func (p *person) save(r *Row, was State) error {
	if r.Seq != 0 {
		if err := p.seq.Delete(seqKey(r.Seq)); err != nil {
			return err
		}
	}
	p.m.Seq++
	r.Seq = p.m.Seq
	p.dirty = true
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	id := []byte(r.ID)
	to, from := p.hist, p.live
	if r.State.Live() {
		to, from = p.live, p.hist
	}
	if was != "" && was.Live() != r.State.Live() {
		if err := from.Delete(id); err != nil {
			return err
		}
	}
	if err := to.Put(id, raw); err != nil {
		return err
	}
	if err := p.seq.Put(seqKey(r.Seq), id); err != nil {
		return err
	}
	switch {
	case was == "":
		p.count(r.State.Live(), +1)
		if r.Ref != "" {
			rk := refKey(r.Sender, r.Tile, r.Ref)
			if err := p.refs.Put(rk, id); err != nil {
				return err
			}
			if err := p.tx.Bucket(bRefUsers).Put(refUserKey(rk, p.user), nil); err != nil {
				return err
			}
		}
		p.added = append(p.added, r.ID)
	case was.Live() != r.State.Live():
		p.count(was.Live(), -1)
		p.count(r.State.Live(), +1)
		p.changed = append(p.changed, r.ID)
	default:
		p.changed = append(p.changed, r.ID)
	}
	if p.loaded {
		i := slices.IndexFunc(p.rows, func(x *Row) bool { return x.ID == r.ID })
		switch {
		case r.State.Live() && i >= 0:
			p.rows[i] = r
		case r.State.Live():
			p.rows = append(p.rows, r)
		case i >= 0:
			p.rows = slices.Delete(p.rows, i, i+1)
		}
	}
	return nil
}

func (p *person) count(live bool, d int) {
	if live {
		p.m.Live += d
	} else {
		p.m.Hist += d
	}
	p.dirty = true
}

// del deletes r (from history: pruning) and its index entries.
func (p *person) del(r *Row) error {
	id := []byte(r.ID)
	b := p.hist
	if r.State.Live() {
		b = p.live
	}
	if err := b.Delete(id); err != nil {
		return err
	}
	if err := p.dropCalls(r.ID); err != nil {
		return err
	}
	if err := p.dropPicture(r.ID); err != nil {
		return err
	}
	if r.Seq != 0 {
		if err := p.seq.Delete(seqKey(r.Seq)); err != nil {
			return err
		}
		p.m.Pruned = max(p.m.Pruned, r.Seq)
	}
	if r.Ref != "" {
		rk := refKey(r.Sender, r.Tile, r.Ref)
		if cur := p.refs.Get(rk); bytes.Equal(cur, id) {
			if err := p.refs.Delete(rk); err != nil {
				return err
			}
			if err := p.tx.Bucket(bRefUsers).Delete(refUserKey(rk, p.user)); err != nil {
				return err
			}
		}
	}
	p.count(r.State.Live(), -1)
	return nil
}

// setState moves r to state st (by via), now.
func (p *person) setState(r *Row, st State, via string) error {
	was := *r
	r.State, r.At, r.Via = st, p.now, via
	return p.change(r, &was, via)
}

// change writes r, was it before the change via made to it, and notes when
// its alert goes from the person's phones: it was there and isn't to be any
// more — done, expired, put away on a phone, a quiet one read or put away
// anywhere. One that isn't quiet, dismissed on the web, stays on them: what
// a phone shows is put away on a phone.
func (p *person) change(r, was *Row, via string) error {
	if err := p.save(r, was.State); err != nil {
		return err
	}
	web := via == ViaWeb && r.State == Dismissed && was.Level != Quiet
	if was.onPhone() && !(r.State == Unread && r.away(App) == 0) && !web {
		p.cleared = append(p.cleared, ClearedRow{ID: r.ID, Via: via})
	}
	return nil
}

// needsPrune reports what prune would change, read only: so a read that
// finds nothing to do never opens a write.
func (p *person) needsPrune() (bool, error) {
	lim := p.s.o.Limits
	if p.m.Live > lim.Live || p.m.Hist > lim.History || p.m.Hist > 0 && p.now-p.m.Swept >= 86400 {
		return true, nil
	}
	rows, err := p.loadLive()
	if err != nil {
		return false, err
	}
	for _, r := range rows {
		if st, _ := p.lapsed(r); st != "" {
			return true, nil
		}
	}
	return false, nil
}

// lapsed is the state a live row has reached by itself, and by whom (via):
// expired past its expires; dismissed a week after it was read or, a quiet
// one nobody opened, sent (one that waits stays); and one put away on the
// web by a person who has no phone here any more. Time ends no other.
func (p *person) lapsed(r *Row) (State, string) {
	ttl := int64(p.s.o.Limits.ReadTTL.Seconds())
	switch {
	case r.Expires > 0 && p.now >= r.Expires:
		return Expired, ViaAuto
	case r.lasts() && r.away(Web) != 0 && !p.hasPhone():
		return Dismissed, ViaWeb
	case r.lasts(), r.Needs:
	case r.State == Read && r.At+ttl <= p.now, r.State == Unread && r.Updated+ttl <= p.now:
		return Dismissed, ViaAuto
	}
	return "", ""
}

// keep is how long a row is kept in an inbox past its bound: the lowest
// goes first.
func (r *Row) keep() int {
	switch {
	case r.Needs:
		return 4
	case !r.lasts():
		return 0
	case r.Away != nil:
		return 1
	case r.Opened != 0:
		return 2
	}
	return 3
}

// prune brings p within its bounds: lapsed rows to history, the inbox's
// oldest past Limits.Live to history, history's oldest past
// Limits.History deleted (down to 95 % of it, so a person at the bound
// doesn't rescan history on every send), and once a day history's rows
// older than Limits.HistoryTTL (and pictures an older xbind left without
// their rows).
func (p *person) prune() error {
	lim := p.s.o.Limits
	rows, err := p.loadLive()
	if err != nil {
		return err
	}
	for _, r := range slices.Clone(rows) {
		if st, via := p.lapsed(r); st != "" {
			if err := p.setState(r, st, via); err != nil {
				return err
			}
		}
	}
	if p.m.Live > lim.Live {
		rows := slices.Clone(p.rows)
		slices.SortFunc(rows, func(a, b *Row) int { // the least kept first, then the oldest
			return cmp.Or(a.keep()-b.keep(), cmpRow(b, a))
		})
		for _, r := range rows {
			if p.m.Live <= lim.Live {
				break
			}
			if err := p.setState(r, Dismissed, ViaLimit); err != nil {
				return err
			}
		}
	}
	if p.m.Hist > lim.History {
		keep := lim.History - lim.History/20
		var gone []*Row
		c := p.hist.Cursor()
		for k, v := c.First(); k != nil && p.m.Hist-len(gone) > keep; k, v = c.Next() {
			if r, err := p.s.decode(v); err == nil {
				gone = append(gone, r)
			} else {
				gone = append(gone, &Row{ID: string(k), State: Dismissed})
			}
		}
		for _, r := range gone {
			if err := p.del(r); err != nil {
				return err
			}
		}
	}
	if p.m.Hist > 0 && p.now-p.m.Swept >= 86400 {
		var gone []*Row
		ttl := int64(lim.HistoryTTL.Seconds())
		err := p.hist.ForEach(func(k, v []byte) error {
			if r, err := p.s.decode(v); err == nil && r.At+ttl <= p.now {
				gone = append(gone, r)
			}
			return nil
		})
		if err != nil {
			return err
		}
		for _, r := range gone {
			if err := p.del(r); err != nil {
				return err
			}
		}
		p.m.Swept, p.dirty = p.now, true
		return p.prunePictures()
	}
	return nil
}

// cmpRow orders rows newest first: by updated, then id.
func cmpRow(a, b *Row) int {
	switch {
	case a.Updated != b.Updated:
		if a.Updated > b.Updated {
			return -1
		}
		return 1
	case a.ID > b.ID:
		return -1
	case a.ID < b.ID:
		return 1
	}
	return 0
}

// counts are p's numbers from the live rows.
func (p *person) counts() (Tally, error) {
	if p == nil {
		return Tally{}, nil
	}
	rows, err := p.loadLive()
	if err != nil {
		return Tally{}, err
	}
	return tallyOf(rows), nil
}

// view runs fn on user's bucket (nil when they have none) in a read
// transaction, unless their rows need pruning or belong to an earlier
// account: then in a write that prunes first (and publishes what it
// changed). Every read of a person goes through here.
func (s *Store) view(user string, fn func(p *person) error) error {
	created, _ := s.account(user)
	var stale bool
	err := s.viewDB(func(tx *bolt.Tx) error {
		p := s.personR(tx, user)
		if p != nil {
			need, err := p.needsPrune()
			if err != nil {
				return err
			}
			if need || created > p.m.Created && p.m.Created != 0 {
				stale = true
				return nil
			}
		}
		return fn(p)
	})
	if err != nil || !stale {
		return err
	}
	_, err = s.update(user, created, func(p *person) error {
		if err := p.prune(); err != nil {
			return err
		}
		return fn(p)
	})
	return err
}

// update runs fn on user's bucket in a write transaction, created if need
// be; it prunes after fn, writes the counters, and once committed
// publishes the notifications event for what changed. It answers the
// person's counts at the commit.
func (s *Store) update(user string, created int64, fn func(p *person) error) (Tally, error) {
	var p *person
	err := s.updateDB(func(tx *bolt.Tx) error {
		var err error
		if p, err = s.personW(tx, user, created); err != nil {
			return err
		}
		if err := fn(p); err != nil {
			return err
		}
		if err := p.prune(); err != nil {
			return err
		}
		if err := p.flush(); err != nil {
			return err
		}
		p.final, err = p.counts()
		return err
	})
	if err != nil {
		return Tally{}, err
	}
	s.announce(p)
	return p.final, nil
}

// account is Options.Account (every user, created 0, without one).
func (s *Store) account(user string) (int64, bool) {
	if s.o.Account == nil {
		return 0, true
	}
	return s.o.Account(user)
}
