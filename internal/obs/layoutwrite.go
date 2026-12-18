package obs

// layoutwrite.go — xbind writes a person's own `layout` pref, and mends a
// stale save of it (D363; docs/protocol/workspace.md §Screens a plan
// writes).
//
// Until D363 only clients wrote the layout, whole. A line of a plan that
// changes one of the person's own screens is applied by xbind:
// UpdateOwnLayout reads the layout under the bucket's lock, changes that
// one screen (or adds one), writes it, and publishes the `prefs` event
// with no writer id, so every open client of the person reloads.
//
// A client that has not reloaded yet — a shell tab mid-edit, or an older
// shell opening a plan's new tile in the same moment (D281) — saves its
// whole stale layout and would undo the line. So xbind remembers each line
// it applied (a mendEntry: the screen, what it was before — none for a new
// one —, what the line made it, when, and the writer ids known to have
// seen it) and looks at every PUT /prefs/layout of that person's own
// bucket while they have entries (mendLayout, the rules in its comment).
// Entries live in memory: at most mendPerPerson a person, mendTTL each; an
// xbind restart forgets them (a stale tab then wins, as between two
// clients). Nothing else about PUT /prefs changes: no other key, no tile's
// bucket, no other person's.

import (
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/prefsfile"
	"github.com/xbin-dev/xbin/internal/screenlayout"
)

// LayoutPref is the person's screens' key in their own (root) bucket.
const LayoutPref = "layout"

const (
	mendPerPerson = 32               // lines remembered for one person (the oldest go first)
	mendTTL       = 24 * time.Hour   // how long one is remembered
	mendWindow    = 30 * time.Second // a save that differs from both within this is one already on its way
	mendWriters   = 16               // writer ids remembered as having seen one line
)

// LayoutChange is what a line did to one screen of a layout: its id, the
// screen before (nil: the line made it) and after.
type LayoutChange struct {
	Screen        string
	Before, After json.RawMessage
}

type mendEntry struct {
	LayoutChange
	at   time.Time
	seen []string
}

type layoutMends struct {
	mu  sync.Mutex
	by  map[string][]*mendEntry // person → the lines applied to their layout, oldest first
	now func() time.Time
}

func (o *Plane) mends() *layoutMends {
	o.prefsMu.Lock()
	defer o.prefsMu.Unlock()
	if o.mend == nil {
		o.mend = &layoutMends{by: map[string][]*mendEntry{}, now: time.Now}
	}
	return o.mend
}

// live is user's entries less the expired ones (the caller holds mu).
func (m *layoutMends) live(user string) []*mendEntry {
	now := m.now()
	es := slices.DeleteFunc(m.by[user], func(e *mendEntry) bool { return now.Sub(e.at) > mendTTL })
	if len(es) == 0 {
		delete(m.by, user)
		return nil
	}
	m.by[user] = es
	return es
}

func (m *layoutMends) remember(user string, ch LayoutChange) {
	m.mu.Lock()
	defer m.mu.Unlock()
	es := append(m.live(user), &mendEntry{LayoutChange: ch, at: m.now()})
	if len(es) > mendPerPerson {
		es = slices.Clone(es[len(es)-mendPerPerson:])
	}
	m.by[user] = es
	// …and every other person's expired ones go too: nothing grows past a day
	for u := range m.by {
		if u != user {
			m.live(u)
		}
	}
}

func (e *mendEntry) saw(w string) {
	if w == "" || slices.Contains(e.seen, w) {
		return
	}
	if e.seen = append(e.seen, w); len(e.seen) > mendWriters {
		e.seen = e.seen[1:]
	}
}

// ownBucket is the principal of user's own human session: their root
// bucket, main's.
func ownBucket(user string) auth.Principal {
	if user == prefsfile.Root {
		return auth.Principal{Owner: true}
	}
	return auth.Principal{UserID: user}
}

// UpdateOwnLayout applies a line to user's own layout pref ("root" for the
// owner under --no-auth): under the bucket's lock fn gets the stored value
// (nil: none) and answers the next one and the screen it changed; the
// value is written, the `prefs` event goes to the person's clients with no
// writer id (every one of them reloads, the one whose page approved
// included) and the change is remembered for the stale-save rule. fn's
// error writes nothing. user is the approving person's own id, never
// anyone else's: the broker's ApplyOwnScreen is the only caller.
func (o *Plane) UpdateOwnLayout(user string, fn func(cur json.RawMessage) (json.RawMessage, LayoutChange, error)) error {
	if user == "" {
		return errors.New("a layout is a person's")
	}
	path, _, err := o.prefsBucket(ownBucket(user))
	if err != nil {
		return err
	}
	mu := o.prefsLock(path)
	mu.Lock()
	defer mu.Unlock()
	m, err := prefsfile.Read(path)
	if err != nil {
		return err
	}
	next, ch, err := fn(m[LayoutPref])
	if err != nil {
		return err
	}
	m[LayoutPref] = next
	if err := prefsfile.Write(path, m); err != nil {
		return err
	}
	// remembered under the lock, once written: no save of the person's slips in between unmended
	o.mends().remember(user, ch)
	o.publishPrefs(user, prefsfile.Root, LayoutPref, "", "")
	return nil
}

// ReadOwnLayout is user's own layout pref as stored (nil: none).
func (o *Plane) ReadOwnLayout(user string) (json.RawMessage, error) {
	m, err := o.prefsRead(ownBucket(user))
	if err != nil {
		return nil, err
	}
	return m[LayoutPref], nil
}

// mendLayout is the body of a PUT /prefs/layout to user's own bucket by
// writer w, mended where it would undo a line xbind applied (D363); fixed
// false: it stands as sent. Called under the bucket's lock, only for the
// key layout of a person's own root bucket. Per remembered line, oldest
// first, on the body's screen of the line's id:
//
//  1. no writer id (the app, the mobile editor: they read just before they
//     write), or w has seen the line → the body stands; a body without
//     the screen: the person closed it, the line is forgotten;
//  2. the screen is what it was BEFORE the line, exactly (as JSON values)
//     → stale: the line's result in its place;
//  3. it has the result's mode and the same tiles in the same order → w
//     has seen it; the body stands;
//  4. the body lacks the screen: the line made it → stale, it is added;
//     the line changed one that was there → the person closed it, the
//     line is forgotten;
//  5. otherwise, within mendWindow of the apply → a save already on its
//     way: the result in its place, with any tile the body's screen has
//     that neither the before nor the result has (a tile the shell just
//     opened there); later → the person edited it without having seen the
//     result: the body stands, and w has seen it.
func (o *Plane) mendLayout(user, w string, body json.RawMessage) (json.RawMessage, bool) {
	ms := o.mends()
	ms.mu.Lock()
	defer ms.mu.Unlock()
	es := ms.live(user)
	if len(es) == 0 {
		return body, false
	}
	l, err := screenlayout.ParseLayout(body)
	if err != nil {
		return body, false // not a layout: nothing of a line's is in it to mend
	}
	fixed, forget := false, map[*mendEntry]bool{}
	for _, e := range es {
		cur, has := l.Screen(e.Screen)
		after, _ := screenlayout.ParseScreen(e.After)
		var put screenlayout.Screen
		switch {
		case w == "" || slices.Contains(e.seen, w):
			if !has {
				forget[e] = true
			}
			continue
		case has && e.Before != nil && screenlayout.Equal(mustJSON(cur), e.Before):
			put = after
		case has && screenlayout.SameTiles(cur, after):
			e.saw(w)
			continue
		case !has && e.Before == nil:
			l = l.Put(after)
			fixed = true
			continue
		case !has:
			forget[e] = true
			continue
		case ms.now().Sub(e.at) <= mendWindow:
			before, _ := screenlayout.ParseScreen(e.Before)
			put = screenlayout.KeepOpened(after, cur, before)
		default:
			e.saw(w)
			continue
		}
		if next, ok := l.With(put); ok && !screenlayout.Equal(mustJSON(cur), mustJSON(put)) {
			l, fixed = next, true
		}
	}
	if len(forget) > 0 {
		ms.by[user] = slices.DeleteFunc(es, func(e *mendEntry) bool { return forget[e] })
		ms.live(user)
	}
	if !fixed {
		return body, false
	}
	return mustJSON(l), true
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

// publishPrefs is the `prefs` event of a change to user's bucket comp
// (dep: its deployment beyond main, "") by writer w ("" xbind's own).
func (o *Plane) publishPrefs(user, comp, key, w, dep string) {
	if o.Hub == nil {
		return
	}
	o.Hub.Publish(events.Event{Type: "prefs", Component: comp, Data: prefsChange{Key: key, Writer: w,
		user: user, comp: comp, dep: dep, reach: o.prefsDeployment}})
}
