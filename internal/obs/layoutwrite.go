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
// one —, what the line made it, when its plan's apply ended, and who has
// read the layout since) and looks at every PUT /prefs/layout of that
// person's own bucket while they have entries (mendLayout, the rule in its
// comment). Who has seen a line is decided by the reads (prefsReadNoting),
// never by what a save holds. Entries live in memory: at most
// mendPerPerson a person, mendTTL each; an xbind restart forgets them (a
// stale tab then wins, as between two clients). Nothing else about PUT
// /prefs changes: no other key, no tile's bucket, no other person's.

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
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
	// mendPerPerson: lines remembered for one person, the oldest going
	// first. A person approves a few screen lines a day; 32 is a busy
	// day's, and bounds what one person holds (each line keeps two
	// screens). A line dropped is no longer mended: a stale save then
	// undoes it, as before D363.
	mendPerPerson = 32
	// mendTTL: how long a line is remembered. A tab left open without a
	// reload (overnight, on a laptop closed over the shell) saves its stale
	// layout at its next edit, often the next morning; a day covers that,
	// and nothing is held longer.
	mendTTL = 24 * time.Hour
	// mendWindow: from the apply's end, how long a save that differs from
	// the screen before the line, by a client that has not seen the line,
	// is taken for one already on its way — the older shell's D281 save of
	// the tile it opened once the Apply answered, a tab's save mid-edit —
	// and mended. Such a save arrives within seconds; a minute leaves room
	// for a slow link and a busy machine. Later, it is the person's own
	// edit, made without a reload, and stands.
	mendWindow = 60 * time.Second
	// readGrace: a read noted by session (no writer id) counts only once
	// the apply ended this long ago. It says that some tab of that login or
	// device reloaded, not which: in these first seconds an older shell's
	// save that was already on its way (D281's, sent the moment the Apply
	// answers) must not be excused by another tab's read. The price: an
	// edit in these seconds by an older shell that did reload is mended as
	// a stale one.
	readGrace = 5 * time.Second
	// mendReaders: the readers remembered on one line, the newest kept —
	// more than a person's open tabs and devices. A reader dropped counts
	// as not having seen the line again: its next save is judged as one
	// made in ignorance of it.
	mendReaders = 16
)

// LayoutChange is what a line did to one screen of a layout: its id, the
// screen before (nil: the line made it) and after.
type LayoutChange struct {
	Screen        string
	Before, After json.RawMessage
}

type mendEntry struct {
	LayoutChange
	at      time.Time // when its plan's apply ended (until told: when it was written)
	readers []string  // who read the layout since, the newest last: "tab <writer id>" or a session (sessionOf)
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

// noteRead: reader read user's layout — it has seen every line of theirs.
func (m *layoutMends) noteRead(user, reader string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, e := range m.live(user) {
		e.read(reader)
	}
}

// read notes reader as having seen the line, as the newest; past
// mendReaders the oldest is dropped.
func (e *mendEntry) read(reader string) {
	if reader == "" {
		return
	}
	e.readers = append(slices.DeleteFunc(e.readers, func(r string) bool { return r == reader }), reader)
	if len(e.readers) > mendReaders {
		e.readers = slices.Clone(e.readers[len(e.readers)-mendReaders:])
	}
}

// seenBy: the client saving — writer w under session k, at now — has seen
// the line: its writer id read the layout since, or its session did and
// the apply ended more than readGrace ago.
func (e *mendEntry) seenBy(w, k string, now time.Time) bool {
	return w != "" && slices.Contains(e.readers, readerOf(w, "")) ||
		k != "" && slices.Contains(e.readers, k) && now.Sub(e.at) > readGrace
}

// readerOf is how a client is noted as a reader: by its writer id w
// (X-Prefs-Writer: that tab exactly), else by its session k.
func readerOf(w, k string) string {
	if w != "" {
		return "tab " + w
	}
	return k
}

// sessionOf is the session a person's own human session p reads and saves
// under: the app's enrolled device (DeviceID, whichever session it signs
// in with), else its login (a Gen "s.<handle>": a browser login and every
// tab of it — the shell's page by its frame token too, which carries its
// login's generation —, or the app's session before it enrols). A login
// with the owner token — its generation is the token's, shared by every
// such login — and one with neither are the person. human false: p is no
// person's own human session — a tile's, an agent's, a terminal's, the
// owner token as a bearer (bx, a script), a view-as or a preview — and its
// read is never noted.
func sessionOf(p auth.Principal) (k string, human bool) {
	switch {
	case p.Agent != "" || p.ReadOnly():
		return "", false
	case p.Component == prefsfile.Root && p.LoginFrame(): // the shell's page, by the frame token its login was handed
	case p.Component != "" || !slices.Contains([]string{"session", "device", "app", "cookie", "dev"}, p.Via):
		return "", false
	}
	switch {
	case p.DeviceID != "":
		return "device " + p.DeviceID, true
	case strings.HasPrefix(p.Gen, "s."):
		return "login " + p.Gen, true
	}
	return "person", true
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
	// remembered under the lock, once written: no save or read of the person's slips in between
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

// prefsReadNoting is p's bucket as prefsRead answers it. When the answer
// carries the person's own layout (a GET /prefs, or a GET /prefs/layout:
// layout) to their own human session, the reader is noted on each of
// their lines: by its writer id where the request carries
// X-Prefs-Writer, else by its session (sessionOf). The bucket is read
// under its lock, where lines are written and remembered, so a line
// written after the file was read is never noted as seen.
func (o *Plane) prefsReadNoting(r *http.Request, p auth.Principal, layout bool) (map[string]json.RawMessage, error) {
	k, human := sessionOf(p)
	if !layout || !human {
		return o.prefsRead(p)
	}
	path, _, err := o.prefsBucket(p)
	if err != nil {
		return nil, err
	}
	mu := o.prefsLock(path)
	mu.Lock()
	defer mu.Unlock()
	m, err := prefsfile.Read(path)
	if _, has := m[LayoutPref]; err == nil && has {
		user, _ := prefsKeys(p)
		o.mends().noteRead(user, readerOf(writerOf(r), k))
	}
	return m, err
}

// layoutApplyEnded is told by the server when a change set's apply ends,
// whichever way (Server.LayoutApplyEnded), with its approver and when it
// began: the lines written to the approver's layout since then count from
// now. The page that pressed Apply acts (an older shell opens the plan's
// new tile and saves, D281) only once the whole Apply answered, which slow
// later lines can put well after the screen line. A line whose apply never
// tells its end keeps the time of its own write.
func (o *Plane) layoutApplyEnded(approver auth.Principal, began time.Time) {
	user, _ := prefsKeys(approver)
	m := o.mends()
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	for _, e := range m.live(user) {
		if !e.at.Before(began) {
			e.at = now
		}
	}
}

// mendLayout is the body of a PUT /prefs/layout to user's own bucket by
// writer w (X-Prefs-Writer; "" none) under session k (sessionOf; "" none),
// mended where it would undo a line xbind applied (D363); fixed false: it
// stands as sent. Called under the bucket's lock, only for the key layout
// of a person's own root bucket. Per remembered line, oldest first, on the
// body's screen of the line's id:
//
//  0. no writer id and no session of a person's (a script, `bx` with a
//     token): a tool's deliberate write, not a client that follows the
//     layout and can be behind it → as a client that has seen the line;
//  1. the client has seen the line (seenBy) → the body stands; a body
//     without the screen: the person closed it, the line is forgotten;
//  2. it has not, and the body lacks the screen: the line made it → the
//     result is added; it was there before → the person closed it, the
//     line is forgotten;
//  3. it has not, and the screen is exactly what it was before the line
//     (as JSON values) → the line's result in its place;
//  4. it has not, and the screen differs from the before: within
//     mendWindow of the apply's end → a save already on its way: the
//     result in its place, with any tile the body's screen has that
//     neither the before nor the result has (a tile the shell just opened
//     there); later → the person's own edit: the body stands, and this
//     client has seen the line from now on (its writer id, or its session
//     when it sent none).
func (o *Plane) mendLayout(user, w, k string, body json.RawMessage) (json.RawMessage, bool) {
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
	now := ms.now()
	fixed, forget := false, map[*mendEntry]bool{}
	for _, e := range es {
		cur, has := l.Screen(e.Screen)
		after, _ := screenlayout.ParseScreen(e.After)
		var put screenlayout.Screen
		switch {
		case w == "" && k == "", e.seenBy(w, k, now): // 0, 1
			if !has {
				forget[e] = true
			}
			continue
		case !has && e.Before == nil: // 2, made by the line
			l, fixed = l.Put(after), true
			continue
		case !has: // 2, closed
			forget[e] = true
			continue
		case screenlayout.Equal(mustJSON(cur), e.Before): // 3
			put = after
		case now.Sub(e.at) <= mendWindow: // 4, on its way
			before, _ := screenlayout.ParseScreen(e.Before)
			put = screenlayout.KeepOpened(after, cur, before)
		default: // 4, later
			e.read(readerOf(w, k))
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
