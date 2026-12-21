package inbox

// read.go — what a person reads of their rows: a view of the inbox or of
// history, filtered and paged (GET /notifications); the changes since a
// cursor, for an app's sweep (?since=); the counts; one row.

import (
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
		var rows []*Row
		if q.View != ViewHistory {
			live, err := p.loadLive()
			if err != nil {
				return err
			}
			rows = append(rows, live...)
		}
		if q.View == ViewHistory || q.View == ViewAll {
			err := p.hist.ForEach(func(_, v []byte) error {
				if r, err := s.decode(v); err == nil {
					rows = append(rows, r)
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
		page.Counts, err = p.counts()
		return err
	})
	return page, err
}

// Sweep is the changes since a cursor.
type Sweep struct {
	// Items are the rows changed after the cursor, in change order — each
	// as it is now, whatever its state (what an app removes from the
	// phone: read, dismissed, resolved, expired).
	Items []Row  `json:"items"`
	Seq   uint64 `json:"seq"`            // the next call's ?since=
	More  bool   `json:"more,omitempty"` // more changes follow: call again from seq
	// Reset: the cursor is older than rows since deleted, whose last change
	// it never saw. Items are then every live row: a notification the app
	// shows that isn't among them unread (or waiting) is gone.
	Reset  bool   `json:"reset,omitempty"`
	Counts Counts `json:"counts"`
}

// Since is user's changes after the cursor since (0: from the start).
func (s *Store) Since(user string, since uint64, limit int) (Sweep, error) {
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
		var err error
		if out.Counts, err = p.counts(); err != nil {
			return err
		}
		out.Seq = p.m.Seq
		if since < p.m.Pruned {
			out.Reset = true
			rows, err := p.loadLive()
			if err != nil {
				return err
			}
			rows = slices.Clone(rows)
			slices.SortFunc(rows, func(a, b *Row) int { return cmp.Compare(a.Seq, b.Seq) })
			for _, r := range rows {
				out.Items = append(out.Items, s.shown(*r))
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
				out.Items = append(out.Items, s.shown(*r))
			}
		}
		return nil
	})
	return out, err
}

// Counts are user's counts.
func (s *Store) Counts(user string) (Counts, error) {
	c, _, err := s.CountsAt(user)
	return c, err
}

// CountsAt is Counts and the person's change counter.
func (s *Store) CountsAt(user string) (Counts, uint64, error) {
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
		var err error
		c, err = p.counts()
		seq = p.m.Seq
		return err
	})
	return c, seq, err
}

// Get is one of user's rows.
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

// Live reports whether user holds a live row of (sender, tile, ref).
func (s *Store) Live(user, sender, tile, ref string) bool {
	if s == nil || ref == "" {
		return false
	}
	live := false
	_ = s.viewDB(func(tx *bolt.Tx) error {
		if p := s.personR(tx, user); p != nil {
			r := p.getRef(sender, tile, ref)
			live = r != nil && r.State.Live()
		}
		return nil
	})
	return live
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
