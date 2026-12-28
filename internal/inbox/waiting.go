package inbox

// waiting.go — a tile's lists of what waits for people (POST
// /notify/waiting, docs/protocol/notifications.md §What waits). A tile says
// everything of one name that waits at this moment; what is new is a row
// (Add with Note.List), and who was told what is kept here, beside the rows,
// so that it holds however long the thing waits: a row its person put away
// goes to history and in time is deleted, and the thing isn't new again.
//
//	waiting   tile \0 g|p \0 list \0 user \0 key → {of, sum, created}
//
// One prefix is one list, so a call visits the people it names and those who
// were told of it, and nobody else. g|p: a person's partition of a
// partitioned tile has lists of its own, or the global instance, which
// doesn't see the partitions' data, would end what they said.
//
// Its rows have refs no tile can name (Ref: "~" begins none of a tile's), so
// a list and a notification of the same key never touch each other.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	bolt "go.etcd.io/bbolt"
)

var bWaiting = []byte("waiting")

// List is one of a tile's lists of what waits.
type List struct {
	Tile string
	Own  bool   // said by a person's partition of it
	Name string // (no \0 and no ":": it is part of keys and refs)
	Of   string // which tile it is at its path (Note.TileIs): another made there later told nobody
}

func (l List) scope() string {
	if l.Own {
		return "p"
	}
	return "g"
}

// Ref is the ref of the row of key on l.
func (l List) Ref(key string) string { return "~w:" + l.scope() + ":" + l.Name + ":" + key }

func (l List) prefix() []byte { return []byte(l.Tile + "\x00" + l.scope() + "\x00" + l.Name + "\x00") }

func (l List) key(user, key string) []byte {
	return append(l.prefix(), user+"\x00"+key...)
}

// Listed is one thing on a list as it reads now, for one person.
type Listed struct{ User, Key, Title, Body, Link string }

// sum tells whether what a thing says changed since.
func (x Listed) sum() string {
	h := sha256.Sum256([]byte(x.Title + "\x00" + x.Body + "\x00" + x.Link))
	return hex.EncodeToString(h[:12])
}

// listMark is what is kept of one thing a person was told of.
type listMark struct {
	Of      string `json:"of,omitempty"`
	Sum     string `json:"sum"`
	Created int64  `json:"created,omitempty"` // the account's stamp: another with its id was told nothing
}

// OnList is one thing a person was told of on a list. Known: they were, by
// this tile and as this account; else it only is to go, or be told as new.
type OnList struct {
	User, Key string
	Known     bool
	sum       string
}

// Same reports whether x says what it said when it was last written.
func (o OnList) Same(x Listed) bool { return o.sum == x.sum() }

// ListOf is what people were told of on l: of user alone, or of everyone
// ("").
func (s *Store) ListOf(l List, user string) ([]OnList, error) {
	if s == nil {
		return nil, ErrOff
	}
	var out []OnList
	err := s.viewDB(func(tx *bolt.Tx) error {
		if tx == nil || tx.Bucket(bWaiting) == nil {
			return nil
		}
		prefix := l.prefix()
		if user != "" {
			prefix = l.key(user, "")
		}
		c := tx.Bucket(bWaiting).Cursor()
		for k, v := c.Seek(prefix); k != nil && bytes.HasPrefix(k, prefix); k, v = c.Next() {
			u, key, ok := strings.Cut(string(k[len(l.prefix()):]), "\x00")
			var m listMark
			if !ok || json.Unmarshal(v, &m) != nil {
				continue
			}
			created, there := s.account(u)
			out = append(out, OnList{User: u, Key: key, sum: m.Sum, Known: there && m.Of == l.Of && m.Created == created})
		}
		return nil
	})
	return out, err
}

// Lists are the names of tile's lists people were told of something on, at
// most most of them: one seek each, whatever is on them.
func (s *Store) Lists(tile string, own bool, most int) ([]string, error) {
	if s == nil {
		return nil, ErrOff
	}
	var out []string
	err := s.viewDB(func(tx *bolt.Tx) error {
		if tx == nil || tx.Bucket(bWaiting) == nil {
			return nil
		}
		prefix := []byte(tile + "\x00" + List{Own: own}.scope() + "\x00")
		c := tx.Bucket(bWaiting).Cursor()
		for k, _ := c.Seek(prefix); k != nil && bytes.HasPrefix(k, prefix) && len(out) < most; {
			name, _, _ := strings.Cut(string(k[len(prefix):]), "\x00")
			out = append(out, name)
			k, _ = c.Seek(append(bytes.Clone(prefix), name+"\x01"...))
		}
		return nil
	})
	return out, err
}

// putMark notes, in the write that makes its row, that x's person was told.
func (p *person) putMark(l List, x Listed) error {
	b, err := p.tx.CreateBucketIfNotExists(bWaiting)
	if err != nil {
		return err
	}
	created, _ := p.s.account(p.user)
	raw, err := json.Marshal(listMark{Of: l.Of, Sum: x.sum(), Created: created})
	if err != nil {
		return err
	}
	return b.Put(l.key(p.user, x.Key), raw)
}

// Relist writes what changed of l for user since they were told: in place
// what says something else now (its title, body and link: the row stays
// where it is, put away or not, opened or not, and nobody is told anything),
// and done what is on it no more: its row is resolved, and the key is new
// when it is back.
func (s *Store) Relist(l List, user string, changed []Listed, done []string) error {
	if s == nil {
		return ErrOff
	}
	if len(changed) == 0 && len(done) == 0 {
		return nil
	}
	forget := func(tx *bolt.Tx) error {
		b := tx.Bucket(bWaiting)
		for _, key := range done {
			if b == nil {
				break
			}
			if err := b.Delete(l.key(user, key)); err != nil {
				return err
			}
		}
		return nil
	}
	created, there := s.account(user)
	if !there { // their rows went with the account
		return s.updateDB(forget)
	}
	_, err := s.update(user, created, func(p *person) error {
		for _, key := range done {
			r := p.getRef(SenderTile, l.Tile, l.Ref(key))
			if r == nil {
				continue
			}
			if was := *r; p.resolve(r, Resolved) {
				if err := p.change(r, &was, ViaSource); err != nil {
					return err
				}
			}
		}
		for _, x := range changed {
			if err := p.putMark(l, x); err != nil {
				return err
			}
			r := p.getRef(SenderTile, l.Tile, l.Ref(x.Key))
			if r == nil {
				continue // (put away so long ago that its row is gone)
			}
			title, body, link := texts(x.Title, x.Body, x.Link)
			if r.Title == title && r.Body == body && r.Link == link {
				continue
			}
			r.Title, r.Body, r.Link = title, body, link
			if err := p.save(r, r.State); err != nil {
				return err
			}
		}
		return forget(p.tx)
	})
	return err
}
