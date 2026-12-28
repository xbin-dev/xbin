package inbox

// prefs.go — a person's notification preferences (D347): a cap per source
// (all, normal, quiet, off), quiet hours, and how a phone delivers quiet
// rows. Stored in the person's bucket. A muted tile (GET|PUT /push/prefs,
// the push plane's push.json) is a tile capped quiet: the two are kept in
// step through the MuteMirror, both ways — a change an older xbind made to
// push.json while it ran (a downgrade, then this one again) is taken over
// on the person's next touch, and every change here is written back there,
// so a downgrade finds today's mutes.

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	bolt "go.etcd.io/bbolt"
)

// Caps: how far a source's rows may go.
const (
	CapAll    = "all"    // as sent (the default; never stored)
	CapNormal = "normal" // important is stored as normal
	CapQuiet  = "quiet"  // everything is stored quiet and never pushed (a muted tile)
	CapOff    = "off"    // nothing is stored or pushed
)

// QuietHours is when normal rows should not buzz a phone (stored; the push
// plane does not act on it yet).
type QuietHours struct {
	From string `json:"from"`         // "HH:MM"
	To   string `json:"to"`           // "HH:MM" (before From: past midnight)
	TZ   string `json:"tz,omitempty"` // IANA zone ("": UTC)
}

// Prefs are a person's preferences.
type Prefs struct {
	Sources    map[string]string `json:"sources"`              // source → normal | quiet | off
	QuietHours *QuietHours       `json:"quietHours,omitempty"` // none: absent
	PhoneQuiet string            `json:"phoneQuiet,omitempty"` // how a phone shows quiet rows: silent | none (not at all); "" they never chose: silent
}

// How a phone shows a quiet row (Prefs.PhoneQuiet).
const (
	PhoneSilent = "silent" // without a sound or a banner
	PhoneNone   = "none"   // not at all
)

// phoneQuiet is p's PhoneQuiet as it applies.
func (p Prefs) phoneQuiet() string {
	if p.PhoneQuiet == PhoneNone {
		return PhoneNone
	}
	return PhoneSilent
}

// Cap is source's cap.
func (p Prefs) Cap(source string) string {
	if c := p.Sources[source]; c != "" {
		return c
	}
	return CapAll
}

// mutedTiles are the tiles p caps quiet or off: the push plane's mutes.
func (p Prefs) mutedTiles() []string {
	var out []string
	for src, c := range p.Sources {
		if (c == CapQuiet || c == CapOff) && src != SenderXbin && src != SenderWSAgent {
			out = append(out, src)
		}
	}
	slices.Sort(out)
	return out
}

const maxSources = 1000

// Validate checks p as a person sends it and drops "all" entries.
func (p *Prefs) Validate() error {
	if len(p.Sources) > maxSources {
		return fmt.Errorf("sources: at most %d", maxSources)
	}
	clean := map[string]string{}
	for src, c := range p.Sources {
		key := strings.Trim(src, "/")
		if !validSource(key) {
			return fmt.Errorf("sources: %q is not a source (a tile path, xbin or wsagent)", src)
		}
		switch c {
		case CapAll, "":
		case CapNormal, CapQuiet, CapOff:
			clean[key] = c
		default:
			return fmt.Errorf("sources[%q]: %q is not a cap (all, normal, quiet, off)", src, c)
		}
	}
	p.Sources = clean
	if q := p.QuietHours; q != nil {
		if !hhmm(q.From) || !hhmm(q.To) {
			return errors.New(`quietHours: {from, to} as "HH:MM", tz an IANA zone`)
		}
		if q.TZ != "" {
			if _, err := time.LoadLocation(q.TZ); err != nil || len(q.TZ) > 64 {
				return fmt.Errorf("quietHours.tz: %q is not a time zone this xbind knows", q.TZ)
			}
		}
	}
	switch p.PhoneQuiet {
	case "", PhoneNone, PhoneSilent:
	default:
		return errors.New("phoneQuiet: none | silent")
	}
	return nil
}

func validSource(s string) bool {
	if s == "" || len(s) > 256 || strings.ContainsAny(s, "\x00\n\r\\") {
		return false
	}
	for _, seg := range strings.Split(s, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

func hhmm(s string) bool {
	t, err := time.Parse("15:04", s)
	return err == nil && t.Format("15:04") == s
}

// MuteMirror is the push plane's muted tiles (push.json). Its methods are
// called inside the store's transactions and must not call the store.
type MuteMirror interface {
	MutedTiles(user string) []string
	SetMutedTiles(user string, tiles []string) error
}

type mirrorBox struct{ m MuteMirror }

// SetMirror installs the push plane's mutes (boot).
func (s *Store) SetMirror(m MuteMirror) {
	if s != nil {
		s.mirror.Store(&mirrorBox{m})
	}
}

func (s *Store) mirrorOf() MuteMirror {
	if b := s.mirror.Load(); b != nil {
		return b.m
	}
	return nil
}

// storedPrefs reads p's prefs as stored.
func (p *person) storedPrefs() Prefs {
	out := Prefs{Sources: map[string]string{}}
	if p == nil {
		return out
	}
	if v := p.b.Get(kPrefs); v != nil {
		_ = json.Unmarshal(v, &out)
		if out.Sources == nil {
			out.Sources = map[string]string{}
		}
	}
	return out
}

// reconcile takes over what an older xbind changed in the push plane's
// mutes since this store last saw them: a tile muted there is capped quiet
// here (unless it is off), one unmuted there loses its quiet or off cap.
// changed: the prefs (or the snapshot) must be written.
func reconcile(pr Prefs, m personMeta, muted []string) (Prefs, bool) {
	var snap []string
	if m.Mirrored {
		snap = m.Muted
	}
	changed := !m.Mirrored
	for _, t := range muted {
		if !slices.Contains(snap, t) {
			changed = true
			if c := pr.Cap(t); c != CapQuiet && c != CapOff {
				pr.Sources[t] = CapQuiet
			}
		}
	}
	for _, t := range snap {
		if !slices.Contains(muted, t) {
			changed = true
			if c := pr.Cap(t); c == CapQuiet || c == CapOff {
				delete(pr.Sources, t)
			}
		}
	}
	return pr, changed
}

// prefs is p's prefs with the mirror's changes taken over; in a write
// transaction they are stored. stale (read transactions): a write must
// take them over first.
func (p *person) prefs(write bool) (pr Prefs, stale bool, err error) {
	pr = p.storedPrefs()
	if p == nil {
		return pr, false, nil
	}
	mirror := p.s.mirrorOf()
	if mirror == nil {
		return pr, false, nil
	}
	muted := mirror.MutedTiles(p.user)
	pr, changed := reconcile(pr, p.m, muted)
	if !changed {
		return pr, false, nil
	}
	if !write {
		return pr, true, nil
	}
	return pr, false, p.putPrefs(pr, false)
}

// putPrefs stores pr and, with push, writes its mutes to the push plane.
func (p *person) putPrefs(pr Prefs, push bool) error {
	raw, err := json.Marshal(pr)
	if err != nil {
		return err
	}
	if err := p.b.Put(kPrefs, raw); err != nil {
		return err
	}
	muted := pr.mutedTiles()
	if push {
		if m := p.s.mirrorOf(); m != nil {
			if err := m.SetMutedTiles(p.user, muted); err != nil {
				return err
			}
		}
	}
	if muted == nil {
		muted = []string{}
	}
	p.m.Muted, p.m.Mirrored, p.dirty = muted, true, true
	return nil
}

// Prefs are user's preferences.
func (s *Store) Prefs(user string) (Prefs, error) {
	if s == nil {
		return Prefs{}, ErrOff
	}
	var out Prefs
	stale := false
	err := s.viewDB(func(tx *bolt.Tx) error {
		p := s.personR(tx, user)
		if p == nil {
			pr := Prefs{Sources: map[string]string{}}
			if m := s.mirrorOf(); m != nil {
				if muted := m.MutedTiles(user); len(muted) > 0 {
					stale = true
					return nil
				}
			}
			out = pr
			return nil
		}
		var err error
		out, stale, err = p.prefs(false)
		return err
	})
	if err != nil || !stale {
		return out, err
	}
	created, _ := s.account(user)
	_, err = s.update(user, created, func(p *person) error {
		var err error
		out, _, err = p.prefs(true)
		return err
	})
	return out, err
}

// SetPrefs replaces user's preferences (Validate first) and writes the
// mutes they imply to the push plane.
func (s *Store) SetPrefs(user string, pr Prefs) error {
	if s == nil {
		return ErrOff
	}
	created, _ := s.account(user)
	_, err := s.update(user, created, func(p *person) error {
		p.op = opPrefs
		return p.putPrefs(pr, true)
	})
	return err
}

// SetMutedTiles is PUT /push/prefs: tiles is the whole list of muted
// tiles. A listed tile is capped quiet (one capped off stays off); a tile
// capped quiet or off that isn't listed loses its cap; the other caps stay.
func (s *Store) SetMutedTiles(user string, tiles []string) (Prefs, error) {
	if s == nil {
		return Prefs{}, ErrOff
	}
	created, _ := s.account(user)
	var out Prefs
	_, err := s.update(user, created, func(p *person) error {
		pr, _, err := p.prefs(true)
		if err != nil {
			return err
		}
		for src, c := range pr.Sources {
			if (c == CapQuiet || c == CapOff) && src != SenderXbin && src != SenderWSAgent && !slices.Contains(tiles, src) {
				delete(pr.Sources, src)
			}
		}
		for _, t := range tiles {
			if pr.Cap(t) != CapOff {
				pr.Sources[t] = CapQuiet
			}
		}
		p.op = opPrefs
		out = pr
		return p.putPrefs(pr, true)
	})
	return out, err
}

// MutedTiles is GET /push/prefs's list: the tiles user capped quiet or off.
func (s *Store) MutedTiles(user string) ([]string, error) {
	pr, err := s.Prefs(user)
	if err != nil {
		return nil, err
	}
	out := pr.mutedTiles()
	if out == nil {
		out = []string{}
	}
	return out, nil
}

// CapOf is user's cap for source ("all" on a nil store).
func (s *Store) CapOf(user, source string) string {
	if s == nil {
		return CapAll
	}
	pr, err := s.Prefs(user)
	if err != nil {
		return CapAll
	}
	return pr.Cap(source)
}

// Known is one source the person has rows from (GET /notifications/prefs).
type Known struct {
	Source string `json:"source"`
	Sender string `json:"sender"`
	Tile   string `json:"tile,omitempty"`
	Last   int64  `json:"last"` // the newest row's updated
	Rows   int    `json:"rows"`
}

// Known lists the sources of user's rows (inbox and history), newest first.
func (s *Store) Known(user string) ([]Known, error) {
	if s == nil {
		return nil, ErrOff
	}
	by := map[string]*Known{}
	err := s.view(user, func(p *person) error {
		if p == nil {
			return nil
		}
		for _, b := range []*bolt.Bucket{p.live, p.hist} {
			err := b.ForEach(func(_, v []byte) error {
				r, err := s.decode(v)
				if err != nil {
					return nil
				}
				k := by[r.Source]
				if k == nil {
					k = &Known{Source: r.Source, Sender: r.Sender}
					if r.Sender == SenderTile {
						k.Tile = r.Tile
					}
					by[r.Source] = k
				}
				k.Last, k.Rows = max(k.Last, r.Updated), k.Rows+1
				return nil
			})
			if err != nil {
				return err
			}
		}
		return nil
	})
	out := make([]Known, 0, len(by))
	for _, k := range by {
		out = append(out, *k)
	}
	slices.SortFunc(out, func(a, b Known) int {
		if a.Last != b.Last {
			if a.Last > b.Last {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Source, b.Source)
	})
	return out, err
}
