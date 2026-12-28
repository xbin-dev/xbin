package inbox

// state.go — rows change state: the person reads, dismisses and restores
// (POST /notifications/read|dismiss|restore, …/{id}/read); a source says
// a row was seen there or no longer stands (resolve: POST /notify/resolve,
// xbind's own senders); xbind checks its own waiting rows against what
// still waits (Options.Stands); an account goes.

import (
	"bytes"
	"slices"
	"strings"

	bolt "go.etcd.io/bbolt"
)

// Op is a person's change.
type Op string

const (
	OpRead    Op = "read"    // opened: a quiet row is read, everywhere; any other stands on
	OpDismiss Op = "dismiss" // put away: a quiet row everywhere, any other where the person is
	OpRestore Op = "restore" // back where the person is: a quiet row read
)

// Selector picks a person's rows: by ids, or by every filter given
// (source, tile and group together), or all.
type Selector struct {
	IDs []string `json:"ids,omitempty"`
	// Seen is, by id, the send the person saw (Row.Count): a row sent again
	// since is another notification, and is left as it is. An id without one
	// is taken as it is.
	Seen   map[string]int `json:"seen,omitempty"`
	Source string         `json:"source,omitempty"`
	Tile   string         `json:"tile,omitempty"`
	Group  string         `json:"group,omitempty"`
	All    bool           `json:"all,omitempty"`
}

// MaxIDs bounds the ids of one call.
const MaxIDs = 500

// Empty reports a selector that picks nothing.
func (sel Selector) Empty() bool {
	return len(sel.IDs) == 0 && sel.Source == "" && sel.Tile == "" && sel.Group == "" && !sel.All
}

func (sel Selector) matches(r *Row) bool {
	if len(sel.IDs) > 0 {
		return slices.Contains(sel.IDs, r.ID)
	}
	if sel.All {
		return true
	}
	return (sel.Source == "" || r.Source == sel.Source) && (sel.Tile == "" || r.Tile == sel.Tile) &&
		(sel.Group == "" || r.Group != nil && r.Group.Key == sel.Group)
}

// SetState applies op to the rows sel picks, by via (web | device:<id>),
// which is also where (surface.go apply). It answers how many changed and
// the counts after, there.
func (s *Store) SetState(user string, sel Selector, op Op, via string) (int, Counts, uint64, error) {
	if s == nil {
		return 0, Counts{}, 0, ErrOff
	}
	created, _ := s.account(user)
	n := 0
	var seq uint64
	counts, err := s.update(user, created, func(p *person) error {
		var rows []*Row
		switch {
		case len(sel.IDs) > 0:
			for _, id := range sel.IDs {
				if r := p.get(id); r != nil && !(sel.Seen[id] > 0 && r.Count > sel.Seen[id]) {
					rows = append(rows, r)
				}
			}
		default:
			if op == OpRestore {
				err := p.hist.ForEach(func(_, v []byte) error {
					if r, err := s.decode(v); err == nil && sel.matches(r) {
						rows = append(rows, r)
					}
					return nil
				})
				if err != nil {
					return err
				}
			}
			live, err := p.loadLive() // (a restore: those put away here alone are live)
			if err != nil {
				return err
			}
			for _, r := range live {
				if sel.matches(r) {
					rows = append(rows, r)
				}
			}
		}
		for _, r := range rows {
			was := *r
			if !p.apply(r, op, via) {
				continue
			}
			if err := p.change(r, &was, via); err != nil {
				return err
			}
			n++
		}
		seq = p.m.Seq
		return nil
	})
	return n, counts.On(SurfaceOf(via)), seq, err
}

// Resolve is a source's word on its rows of user: state Read (seen at the
// source: a quiet row is read, any other is marked opened and stands) or
// Resolved (the thing is done: a live row goes to history, and one its
// person had put away says so there). It answers how many changed.
func (s *Store) Resolve(user, sender, tile string, refs []string, state State) (int, error) {
	if s == nil || user == "" || len(refs) == 0 {
		return 0, nil
	}
	// most resolves find nothing (an answered request whose row was never
	// made): look first, write only when there is something to change
	found := false
	err := s.viewDB(func(tx *bolt.Tx) error {
		p := s.personR(tx, user)
		if p == nil {
			return nil
		}
		for _, ref := range refs {
			if r := p.getRef(sender, tile, ref); r != nil && p.resolve(r, state) {
				found = true
				return nil
			}
		}
		return nil
	})
	if err != nil || !found {
		return 0, err
	}
	created, _ := s.account(user)
	n := 0
	_, err = s.update(user, created, func(p *person) error {
		for _, ref := range refs {
			r := p.getRef(sender, tile, ref)
			if r == nil {
				continue
			}
			was := *r
			if !p.resolve(r, state) {
				continue
			}
			if err := p.change(r, &was, ViaSource); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	return n, err
}

// resolve is a source's word on r: whether it changed it.
func (p *person) resolve(r *Row, state State) bool {
	switch {
	case state == Resolved && (r.State.Live() || r.State == Dismissed && r.Level != Quiet):
		// (one its person put away first: history says how it ended, and what is
		// done isn't theirs to put back by mistake)
		r.State, r.At, r.Via = Resolved, p.now, ViaSource
	case state == Read && r.State == Unread && r.Level == Quiet:
		r.State, r.At, r.Via, r.Opened = Read, p.now, ViaSource, p.now
	case state == Read && r.State == Unread && r.Opened == 0:
		r.Opened = p.now
	default:
		return false
	}
	return true
}

// ResolveAll is Resolve for everyone who holds a row of these refs (a
// tile's backend resolving for all it notified): the refusers index names
// them, so nobody else is visited. It answers how many rows changed.
func (s *Store) ResolveAll(sender, tile string, refs []string, state State) (int, error) {
	if s == nil || len(refs) == 0 {
		return 0, nil
	}
	users := map[string]bool{}
	err := s.viewDB(func(tx *bolt.Tx) error {
		if tx == nil {
			return nil
		}
		c := tx.Bucket(bRefUsers).Cursor()
		for _, ref := range refs {
			prefix := append(refKey(sender, tile, ref), 0)
			for k, _ := c.Seek(prefix); k != nil && bytes.HasPrefix(k, prefix); k, _ = c.Next() {
				users[string(k[len(prefix):])] = true
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	total := 0
	for u := range users {
		n, err := s.Resolve(u, sender, tile, refs, state)
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}

// Stuck picks the rows that aren't quiet (ResolveGroup): a run that went
// well ends what was said of the ones that didn't, and leaves what others
// that did had to say.
func Stuck(r Row) bool { return r.Level != Quiet }

// ResolveGroup resolves user's live rows of sender and tile in group that
// which picks (nil: all).
func (s *Store) ResolveGroup(user, sender, tile, group string, which func(Row) bool) (int, error) {
	if s == nil || user == "" || group == "" {
		return 0, nil
	}
	pick := func(r *Row) bool {
		return r.Sender == sender && r.Tile == tile && r.Group != nil && r.Group.Key == group && (which == nil || which(*r))
	}
	found := false
	err := s.viewDB(func(tx *bolt.Tx) error {
		p := s.personR(tx, user)
		if p == nil {
			return nil
		}
		rows, err := p.loadLive()
		found = slices.ContainsFunc(rows, pick)
		return err
	})
	if err != nil || !found {
		return 0, err
	}
	created, _ := s.account(user)
	n := 0
	_, err = s.update(user, created, func(p *person) error {
		rows, err := p.loadLive()
		if err != nil {
			return err
		}
		for _, r := range slices.Clone(rows) {
			if pick(r) {
				if err := p.setState(r, Resolved, ViaSource); err != nil {
					return err
				}
				n++
			}
		}
		return nil
	})
	return n, err
}

// ForgetUser deletes user's rows and preferences (the account is gone).
func (s *Store) ForgetUser(user string) error {
	if s == nil || user == "" {
		return nil
	}
	s.smu.Lock()
	delete(s.checked, user)
	s.smu.Unlock()
	if db, err := s.openDB(false); err != nil || db == nil {
		return err // no file: nobody has rows
	}
	return s.updateDB(func(tx *bolt.Tx) error {
		if p := s.personR(tx, user); p != nil {
			return s.dropPerson(tx, p)
		}
		return nil
	})
}

// standsPass asks Options.Stands about user's live waiting rows of xbind
// and the workspace agent, at most every StandsEvery, and resolves the
// ones that no longer wait.
func (s *Store) standsPass(user string) {
	if s.o.Stands == nil {
		return
	}
	now := s.o.Now()
	s.smu.Lock()
	if at, ok := s.checked[user]; ok && now.Sub(at) < s.o.StandsEvery {
		s.smu.Unlock()
		return
	}
	s.checked[user] = now
	if len(s.checked) > 4096 { // bounded: people seen within the interval
		for u, at := range s.checked {
			if now.Sub(at) >= s.o.StandsEvery {
				delete(s.checked, u)
			}
		}
	}
	s.smu.Unlock()
	var cands []Row
	_ = s.viewDB(func(tx *bolt.Tx) error {
		p := s.personR(tx, user)
		if p == nil {
			return nil
		}
		rows, err := p.loadLive()
		for _, r := range rows {
			if r.Needs && (r.Sender == SenderXbin || r.Sender == SenderWSAgent) {
				cands = append(cands, *r)
			}
		}
		return err
	})
	var gone []Row
	for _, r := range cands {
		if stands, known := s.o.Stands(user, r); known && !stands {
			gone = append(gone, r)
		}
	}
	if len(gone) == 0 {
		return
	}
	created, _ := s.account(user)
	_, _ = s.update(user, created, func(p *person) error {
		for _, g := range gone {
			r := p.get(g.ID)
			if r == nil || r.Seq != g.Seq || !r.State.Live() {
				continue // it moved meanwhile: its sender's word is newer
			}
			if err := p.setState(r, Resolved, ViaSource); err != nil {
				return err
			}
		}
		return nil
	})
}

// RefPrefix reports whether ref starts with one of prefixes (a Stands
// answer by kind of ref).
func RefPrefix(ref string, prefixes ...string) (string, bool) {
	for _, pre := range prefixes {
		if rest, ok := strings.CutPrefix(ref, pre); ok {
			return rest, true
		}
	}
	return "", false
}
