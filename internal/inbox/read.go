package inbox

// read.go — what a person reads of their rows: a view of the inbox or of
// history, filtered and paged (GET /notifications); the changes since a
// cursor, for an app's sweep (?since=); the counts; one row.

import (
	"bytes"
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	bolt "go.etcd.io/bbolt"
)

// Views of GET /notifications.
const (
	ViewInbox   = "inbox"   // live rows: unread and read
	ViewHistory = "history" // dismissed, resolved and expired rows
	ViewAll     = "all"
)

// Query is a list's filters.
type Query struct {
	On     Surface // whose view: rows put away there are its history
	View   string
	Source string
	Tile   string
	Group  string
	Level  Level
	Needs  bool // only rows that wait on the person
	Unread bool // only unread rows
	Cursor string
	Limit  int
}

// Page is a list's answer.
type Page struct {
	Items  []Row  `json:"items"`
	Counts Counts `json:"counts"`
	Cursor string `json:"cursor,omitempty"` // the next page's ?cursor=; absent on the last
	Seq    uint64 `json:"seq"`
}

// Page sizes.
const (
	DefaultLimit = 100
	MaxLimit     = 500
)

func (q Query) matches(r *Row) bool {
	return (q.Source == "" || r.Source == q.Source) && (q.Tile == "" || r.Tile == q.Tile) &&
		(q.Group == "" || r.Group != nil && r.Group.Key == q.Group) && (q.Level == "" || r.Level == q.Level) &&
		(!q.Needs || r.Needs) && (!q.Unread || r.State == Unread)
}

// cursorOf names the place after r.
func cursorOf(r *Row) string { return strconv.FormatInt(r.Updated, 10) + "." + r.ID }

// parseCursor reads a cursor ("" is the start).
func parseCursor(c string) (*Row, error) {
	if c == "" {
		return nil, nil
	}
	at, id, ok := strings.Cut(c, ".")
	n, err := strconv.ParseInt(at, 10, 64)
	if !ok || err != nil || !validID(id) {
		return nil, fmt.Errorf("cursor: %q is not one this list gave", c)
	}
	return &Row{Updated: n, ID: id}, nil
}

// List is a page of user's rows, newest first (by updated).
func (s *Store) List(user string, q Query) (Page, error) {
	if s == nil {
		return Page{}, ErrOff
	}
	after, err := parseCursor(q.Cursor)
	if err != nil {
		return Page{}, err
	}
	if q.Limit <= 0 {
		q.Limit = DefaultLimit
	}
	q.Limit = min(q.Limit, MaxLimit)
	s.standsPass(user)
	page := Page{Items: []Row{}}
	err = s.view(user, func(p *person) error {
		if p == nil {
			return nil
		}
		live, err := p.loadLive()
		if err != nil {
			return err
		}
		var rows []*Row
		take := func(r *Row) { // as q.On has it: one put away there is of its history
			if x := r.On(q.On); q.View == ViewAll || x.State.Live() == (q.View != ViewHistory) {
				rows = append(rows, &x)
			}
		}
		for _, r := range live {
			take(r)
		}
		if q.View == ViewHistory || q.View == ViewAll {
			err := p.hist.ForEach(func(_, v []byte) error {
				if r, err := s.decode(v); err == nil {
					take(r)
				}
				return nil
			})
			if err != nil {
				return err
			}
		}
		rows = slices.DeleteFunc(rows, func(r *Row) bool { return !q.matches(r) })
		slices.SortFunc(rows, cmpRow)
		if after != nil {
			i, _ := slices.BinarySearchFunc(rows, after, cmpRow)
			for i < len(rows) && cmpRow(rows[i], after) <= 0 {
				i++
			}
			rows = rows[i:]
		}
		if len(rows) > q.Limit {
			rows = rows[:q.Limit]
			page.Cursor = cursorOf(rows[len(rows)-1])
		}
		for _, r := range rows {
			page.Items = append(page.Items, s.shown(*r))
		}
		page.Seq = p.m.Seq
		t, err := p.counts()
		page.Counts = t.On(q.On)
		return err
	})
	return page, err
}

// Sweep is the changes since a cursor.
type Sweep struct {
	// Items are the rows changed after the cursor, in change order — each
	// as it is now, whatever its state (what an app removes from the
	// phone: a quiet one read, dismissed there, resolved, expired).
	Items []Row  `json:"items"`
	Seq   uint64 `json:"seq"`            // the next call's ?since=
	More  bool   `json:"more,omitempty"` // more changes follow: call again from seq
	// Reset: the cursor is older than rows since deleted, whose last change
	// it never saw. Items are then every live row: a notification the app
	// shows that isn't among them unread (or waiting) is gone.
	Reset  bool   `json:"reset,omitempty"`
	Counts Counts `json:"counts"`
}

// Since is SinceOn the web.
func (s *Store) Since(user string, since uint64, limit int) (Sweep, error) {
	return s.SinceOn(user, Web, since, limit)
}

// SinceOn is user's changes after the cursor since (0: from the start), as
// surface on has the rows.
func (s *Store) SinceOn(user string, on Surface, since uint64, limit int) (Sweep, error) {
	if s == nil {
		return Sweep{}, ErrOff
	}
	if limit <= 0 {
		limit = MaxLimit
	}
	limit = min(limit, 1000)
	s.standsPass(user)
	out := Sweep{Items: []Row{}}
	err := s.view(user, func(p *person) error {
		if p == nil {
			return nil
		}
		t, err := p.counts()
		if err != nil {
			return err
		}
		out.Counts, out.Seq = t.On(on), p.m.Seq
		if since < p.m.Pruned {
			out.Reset = true
			rows, err := p.loadLive()
			if err != nil {
				return err
			}
			rows = slices.Clone(rows)
			slices.SortFunc(rows, func(a, b *Row) int { return cmp.Compare(a.Seq, b.Seq) })
			for _, r := range rows {
				out.Items = append(out.Items, s.shown(r.On(on)))
			}
			return nil
		}
		c := p.seq.Cursor()
		for k, id := c.Seek(seqKey(since + 1)); k != nil; k, id = c.Next() {
			if len(out.Items) == limit {
				out.More, out.Seq = true, out.Items[len(out.Items)-1].Seq
				return nil
			}
			if r := p.get(string(id)); r != nil {
				out.Items = append(out.Items, s.shown(r.On(on)))
			}
		}
		return nil
	})
	return out, err
}

// Counts are user's counts on the web.
func (s *Store) Counts(user string) (Counts, error) {
	c, _, err := s.CountsOn(user, Web)
	return c, err
}

// CountsOn is user's counts on surface on, and their change counter.
func (s *Store) CountsOn(user string, on Surface) (Counts, uint64, error) {
	if s == nil {
		return Counts{}, 0, ErrOff
	}
	s.standsPass(user)
	var c Counts
	var seq uint64
	err := s.view(user, func(p *person) error {
		if p == nil {
			return nil
		}
		t, err := p.counts()
		c, seq = t.On(on), p.m.Seq
		return err
	})
	return c, seq, err
}

// Get is one of user's rows as it is stored: put away on one surface, it is
// still unread (Row.On is a surface's view of it).
func (s *Store) Get(user, id string) (Row, bool) {
	if s == nil || !validID(id) {
		return Row{}, false
	}
	var out *Row
	_ = s.viewDB(func(tx *bolt.Tx) error {
		if p := s.personR(tx, user); p != nil {
			out = p.get(id)
		}
		return nil
	})
	if out == nil {
		return Row{}, false
	}
	return s.shown(*out), true
}

// Told are user's rows of (sender, tile) whose ref begins with prefix, the
// newest first, whatever became of them (none once history has let them go).
func (s *Store) Told(user, sender, tile, prefix string) ([]Row, error) {
	if s == nil || user == "" || prefix == "" {
		return nil, nil
	}
	var out []Row
	err := s.viewDB(func(tx *bolt.Tx) error {
		p := s.personR(tx, user)
		if p == nil {
			return nil
		}
		from := refKey(sender, tile, prefix)
		c := p.refs.Cursor()
		for k, id := c.Seek(from); k != nil && bytes.HasPrefix(k, from); k, id = c.Next() {
			if r := p.get(string(id)); r != nil {
				if st, _ := p.lapsed(r); st == Expired {
					r.State = Expired
				}
				out = append(out, *r)
			}
		}
		return nil
	})
	slices.SortFunc(out, func(a, b Row) int { return cmpRow(&a, &b) })
	return out, err
}

// StateOf is the state of user's row of (sender, tile, ref), as stored; "":
// there is none.
func (s *Store) StateOf(user, sender, tile, ref string) State {
	if s == nil || ref == "" {
		return ""
	}
	var st State
	_ = s.viewDB(func(tx *bolt.Tx) error {
		if p := s.personR(tx, user); p != nil {
			if r := p.getRef(sender, tile, ref); r != nil {
				st = r.State
			}
		}
		return nil
	})
	return st
}

// LiveRefs are the refs of user's live rows of sender and tile.
func (s *Store) LiveRefs(user, sender, tile string) []string {
	if s == nil {
		return nil
	}
	var out []string
	_ = s.viewDB(func(tx *bolt.Tx) error {
		p := s.personR(tx, user)
		if p == nil {
			return nil
		}
		rows, err := p.loadLive()
		for _, r := range rows {
			if r.Sender == sender && r.Tile == tile && r.Ref != "" {
				out = append(out, r.Ref)
			}
		}
		return err
	})
	return out
}
