// Package inbox is the notification inbox xbind keeps for each person
// (D347, docs/protocol/notifications.md). Every notification a person gets
// becomes a row of theirs: a tile's POST /notify, an agent session's
// permission request, question or turn end, a scheduled job's run, the
// workspace agent's notices, xbind's own partition and account notices. A
// row persists, has a level (quiet, normal, important) and a state —
// unread, read, dismissed, or resolved or expired. A quiet one is read or
// dismissed everywhere at once; one that isn't stands until its sender says
// it is done or the person puts it away, on the web and on their phones each
// for itself (surface.go, D438).
//
// The store is one bbolt file, data/inbox/inbox.db, xbind's own (no sandbox
// mounts data/, D78). bbolt because the repo already keeps its other
// bounded, per-person boxes of small items in it (partition mail,
// internal/broker partitionmail.go), and because rows change one at a time
// — a send, a collapse, a read — while a person holds up to 2,300 of them:
// the per-person JSON files of delegation and agentprefs would rewrite all
// of them on every notification and every read mark. Opening the file is
// one mmap: nothing walks the workspace or every person at boot, and a
// person's rows are read, pruned and expired only when that person's inbox
// is touched (an add, a read, a state change).
//
//	meta            {schema}
//	p/<user>        a person: meta (their counters and the account stamp),
//	                prefs, and the buckets live, hist (rows by id: ids sort
//	                in creation order), refs ((sender, tile, ref) → id),
//	                seq (change counter → id, for an app's sweep), calls
//	                (id → what its buttons do: actions.go, never answered)
//	                and pics (id → its picture: picture.go)
//	refusers        sender \0 tile \0 ref \0 user — who holds a row of a
//	                ref, so a tile's backend can resolve it for everyone who
//	                got it without visiting every person
//	waiting         what waits for people by their tiles' lists: whom a tile
//	                told of what (waiting.go)
//	piclinks        a picture link's hash → whose picture it opens, until
//	                when; piclinkends the same by that time (picture.go)
//
// The schema is 1 since the first version. What rows and buckets gained
// since is additive: an older xbind ignores it, and drops from a row what it
// doesn't know when it writes that row. How a row from before reads now is
// decided as it is decoded (surface.go before): nothing walks.
//
// A store that can't be opened leaves xbind without the inbox (said in its
// log): every sender goes on as before (pushes are unchanged), and the
// inbox routes answer 503. A nil *Store is that: every method is a no-op.
package inbox

import (
	"crypto/rand"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	bolt "go.etcd.io/bbolt"

	"github.com/xbin-dev/xbin/internal/events"
)

// Feature is the feature word of the inbox (GET /devices/push → features,
// GET /whoami → features): an app or shell that sees it uses the routes.
const Feature = "inbox/1"

// FeatureAttention is the word for D438's rules: what ends a row, each
// surface's own state and counts, pictures, quiet pushes.
const FeatureAttention = "inbox/2"

// Features are the inbox's words, in order.
var Features = []string{Feature, FeatureAttention}

// Docs is the protocol page every refusal points at.
const Docs = "/docs/protocol/notifications.md"

// Level is how much a notification asks of the person.
type Level string

const (
	Quiet     Level = "quiet"     // something finished: in the list, not counted, on a phone without a sound
	Normal    Level = "normal"    // the person must act or must know: it stands, counted (what a sender that names none sends)
	Important Level = "important" // normal that also breaks through a Focus and stands first
)

// ParseLevel reads a sender's level ("" is normal).
func ParseLevel(s string) (Level, bool) {
	switch Level(s) {
	case "", Normal:
		return Normal, true
	case Quiet, Important:
		return Level(s), true
	}
	return "", false
}

func (l Level) rank() int {
	switch l {
	case Quiet:
		return 0
	case Important:
		return 2
	}
	return 1
}

// State is where a row is in its life.
type State string

const (
	Unread    State = "unread"
	Read      State = "read"
	Dismissed State = "dismissed" // by the person (or xbind past a bound: via auto | limit)
	Resolved  State = "resolved"  // its source said it no longer stands
	Expired   State = "expired"   // its sender's expires passed
)

// Live reports a row in the inbox (unread or read); the others are history.
func (s State) Live() bool { return s == Unread || s == Read }

// Senders: who wrote a row.
const (
	SenderTile    = "tile"    // a tile's backend or frontend (POST /notify)
	SenderXbin    = "xbin"    // xbind's own: agent sessions, scheduled jobs, partition and account notices
	SenderWSAgent = "wsagent" // the person's workspace agent, in xbind's words (D241)
)

// Via: who changed a row's state.
const (
	ViaWeb    = "web"    // the person, from a browser (or any login that is not a device's)
	ViaSource = "source" // the sender (POST /notify/resolve, xbind's own senders)
	ViaAuto   = "auto"   // xbind: a read row's week, an expiry
	ViaLimit  = "limit"  // xbind: past the live bound
	ViaWatch  = "watch"  // born read: the person was watching (an agent turn's end)
	ViaDevice = "device" // one of the person's phones, when which isn't known (surface.go On)
)

// Group is the place inside the source a row belongs to — a conversation,
// an agent session, a job — what the web groups by and the phone threads.
type Group struct {
	Key   string `json:"key"`
	Title string `json:"title,omitempty"`
}

// WSAgentGroup is the workspace agent's rows' group (sender wsagent).
func WSAgentGroup() *Group { return &Group{Key: "xbin/agent", Title: "Your workspace agent"} }

// Row is one notification of one person, as the routes answer it. Times
// are unix seconds.
type Row struct {
	ID     string `json:"id"`
	Sender string `json:"sender"`
	// Source is the key the person's caps use (GET /notifications/prefs):
	// the tile for a tile's rows, else the sender ("xbin", "wsagent").
	Source string `json:"source"`
	Tile   string `json:"tile,omitempty"`
	Group  *Group `json:"group,omitempty"`
	Ref    string `json:"ref,omitempty"`
	Kind   string `json:"kind"`
	Title  string `json:"title"`
	Body   string `json:"body,omitempty"`
	Link   string `json:"link,omitempty"`
	Level  Level  `json:"level"`
	// Asked is the sender's level when xbind stored the row lower, Why
	// says why and with what numbers; Limited marks a budget's lowering
	// (the person's own cap isn't one).
	Asked   Level  `json:"asked,omitempty"`
	Limited bool   `json:"limited,omitempty"`
	Why     string `json:"why,omitempty"`
	Needs   bool   `json:"needs,omitempty"`
	Expires int64  `json:"expires,omitempty"`
	State   State  `json:"state"`
	// Away is where the person put it away while it stands elsewhere, and
	// Opened when they first opened it, on either (surface.go).
	Away    *Away  `json:"away,omitempty"`
	Opened  int64  `json:"opened,omitempty"`
	At      int64  `json:"at"`            // when the state was set
	Via     string `json:"via,omitempty"` // web | device:<id> | source | auto | limit | watch
	Created int64  `json:"created"`
	Updated int64  `json:"updated"`
	Count   int    `json:"count"` // sends collapsed into it
	Seq     uint64 `json:"seq"`   // the person's change counter at its last change
	// Push is what became of its push (D391, trail.go); absent on a row made
	// before it, and on one whose sender gave none yet.
	Push *Push `json:"push,omitempty"`
	// Actions are its buttons (a tile's, D423) and Acted what became of the
	// one pressed (actions.go).
	Actions []Action `json:"actions,omitempty"`
	Acted   *Acted   `json:"acted,omitempty"`
	// Picture is where its person reads the picture its tile sent with it
	// ("": none; they see the tile's icon), Person whom it shows (picture.go).
	Picture string  `json:"picture,omitempty"`
	Person  *Person `json:"person,omitempty"`
}

// pushable reports a row the push plane may have pushed, where the row has
// no trail to say (one from before D391, when no quiet row was): any but a
// quiet one, unless a budget lowered it to that.
func (r *Row) pushable() bool { return r.Level != Quiet || r.Limited && r.Asked != "" }

// onPhone reports a row whose alert may be on the person's phones: unread,
// not put away there, and by its trail, where it has one, pushed or still on
// its way.
func (r *Row) onPhone() bool {
	switch {
	case r.State != Unread || r.away(App) != 0:
		return false
	case r.Push != nil: // (held for its agent's turn: never sent yet)
		return r.Push.State == PushPushed || r.Push.State == PushPending && r.Push.Why != WhyTurn
	}
	return r.pushable()
}

// Note is what a sender hands Add.
type Note struct {
	User    string
	Sender  string
	Tile    string
	Group   *Group
	Ref     string // a later note with the same (sender, tile, ref) replaces the row
	Kind    string
	Title   string
	Body    string
	Link    string
	Level   Level // "" = normal
	Needs   bool
	Expires time.Time
	// Read: the person was watching as it happened (a turn's end). A quiet
	// one is born read and isn't pushed; one that isn't quiet is born opened.
	Read bool
	// Governance: the person's caps don't apply (partition and account
	// notices, which ignore a tile's mute today).
	Governance bool
	// SourceTitle names the source in xbind's words ("N more from …").
	SourceTitle string
	// Flood: its sender is past the push plane's flood bound (D347,
	// push.Limits.TileQuiet): stored quiet whatever it asked — never
	// pushed, waiting for nobody, marked limited — with these words (the
	// person's) as its why. "" none.
	Flood string
	// Push is the push plane's trail for it were it pushed — its gate:
	// push off, no phone… or on its way (trail.go). The row is born with it,
	// or with why it isn't pushed. nil: born without one (the plane writes
	// it later, or never).
	Push *Push
	// Actions are its buttons (actions.go: a tile's POST /notify alone), and
	// TileIs tells the tile that sends them from another made at its path.
	Actions []Button
	TileIs  string
	// QuietWhy is the trail's code of one its sender keeps from the phones:
	// what it made quiet for a budget of its own, or tells too often to push
	// (WhyBudget). "": it is pushed as its level is.
	QuietWhy string
	// List is the tile's list it is on, under ListKey (waiting.go: Ref is the
	// list's for it): that its person was told is kept with the row. nil: it
	// is on none.
	List    *List
	ListKey string
	// Picture is the picture its tile sent, as xbind encoded it (nil: none),
	// and Person whom it shows ("": nobody).
	Picture *Picture
	Person  string
}

// Result is what Add did.
type Result struct {
	// Stored: a row holds it. False when the person turned the source
	// off (Off), and on a nil store.
	Stored bool
	Off    bool
	ID     string
	Level  Level // the row's
	Group  *Group
	// Told and ToldLimited are what the sender is told: the person's cap
	// for it and its own budgets — never what other senders spent of the
	// person's (a person-wide cap lowers Level, not Told).
	Told        Level
	ToldLimited bool
	// Push: the push plane may send it. False for a source the person capped
	// quiet or off (a muted tile), a quiet row they watched happen, one the
	// sender made quiet for a budget (Note.QuietWhy) or that goes into the
	// hour's "N more", every quiet one where they want none on their phone
	// (Prefs.PhoneQuiet), and a row past its sender's flood bound.
	Push bool
	// Counts are the person's after it, as their phones have them.
	Counts Counts
	// Trail is the row's push trail as stored (nil: none).
	Trail *Push
	// Count and Actions are the row's, for the push that carries its buttons.
	Count   int
	Actions []Action
	// PictureLink opens the row's picture for a day without a sign-in
	// (LinkedPicture); "" when it has none or isn't pushed.
	PictureLink string
}

// Counts are a person's numbers on one surface (Tally): what they put away
// there is in none of them.
type Counts struct {
	Unread    int `json:"unread"`    // rows that stand: live, not quiet
	Needs     int `json:"needs"`     // live rows that wait for the person
	Important int `json:"important"` // important rows that stand
	// Badge is what an app's badge shows, whichever surface asks: live rows
	// that stand on their phones or wait for the person there (each once).
	Badge int `json:"badge"`
	// Web and App are Unread on each surface.
	Web int `json:"web"`
	App int `json:"app"`
}

// Limits bound a person's rows.
type Limits struct {
	Live       int           // rows in the inbox (300); past it the oldest go to history (via limit)
	History    int           // rows in history (2000); past it the oldest are deleted
	ReadTTL    time.Duration // a read row goes to history after it, and a quiet one nobody opened (7 days); needs rows stay
	HistoryTTL time.Duration // a history row is deleted after it (30 days)
}

// DefaultLimits are D347's.
var DefaultLimits = Limits{Live: 300, History: 2000, ReadTTL: 7 * 24 * time.Hour, HistoryTTL: 30 * 24 * time.Hour}

// Options configure a Store.
type Options struct {
	Dir     string // data/inbox
	Now     func() time.Time
	Hub     *events.Hub // the notifications event (nil: none)
	Limits  Limits
	Budgets Budgets
	// Account answers whether user is an account rows may be kept for, and
	// when it was created: rows kept before that belong to an earlier
	// account with the id and go (nil: every user, created 0).
	Account func(user string) (created int64, ok bool)
	// Phone answers whether user has a phone registered here: without one,
	// put away on the web is put away (nil: nobody has). Asked inside a
	// transaction: it must not call the store.
	Phone func(user string) bool
	// Stands answers whether xbind's own waiting row r still waits (its
	// session still asks, its request is still pending); known false: no
	// opinion. Asked on a person's reads, at most every StandsEvery, for
	// their live needs rows of senders xbin and wsagent: what a restart or
	// a lost event left standing is resolved then (nil: never asked).
	Stands      func(user string, r Row) (stands, known bool)
	StandsEvery time.Duration // 0 = 30 s
	Log         *slog.Logger
}

// Store is the inbox. A nil *Store is a workspace without one.
type Store struct {
	o Options

	// the file, opened at Open when it exists and created by the first
	// write when it doesn't (openDB); nil until then and after Close
	dbmu   sync.Mutex
	dbp    atomic.Pointer[bolt.DB]
	closed bool

	bud *budgets

	mirror atomic.Pointer[mirrorBox]

	idmu   sync.Mutex
	lastMs int64
	ctr    uint32

	smu     sync.Mutex
	checked map[string]time.Time // user → last Stands pass

	cleared atomic.Pointer[func(Cleared)] // OnCleared's hook (event.go)

	decoded atomic.Int64 // rows decoded since Open (tests: nothing at boot)

	pushStale atomic.Int64 // seconds a pending push trail stays believed (trail.go SetPushStale)
}

var (
	bMeta     = []byte("meta")
	bRefUsers = []byte("refusers")
	bLive     = []byte("live")
	bHist     = []byte("hist")
	bRefs     = []byte("refs")
	bSeq      = []byte("seq")
	kSchema   = []byte("schema")
	kMeta     = []byte("meta")
	kPrefs    = []byte("prefs")
)

const schema = "1"

// Open opens the store under o.Dir. An existing file is opened at once and
// nothing is written to it (a boot changes nothing on disk); a missing one
// is created by the first write — a workspace nobody was notified in, or
// whose people never touched their inbox, keeps no file.
func Open(o Options) (*Store, error) {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Limits == (Limits{}) {
		o.Limits = DefaultLimits
	}
	if o.Budgets == (Budgets{}) {
		o.Budgets = DefaultBudgets
	}
	if o.StandsEvery == 0 {
		o.StandsEvery = 30 * time.Second
	}
	s := &Store{o: o, bud: newBudgets(o.Budgets, o.Now), checked: map[string]time.Time{}}
	if _, err := s.openDB(false); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) path() string { return filepath.Join(s.o.Dir, "inbox.db") }

// openDB is the file: nil (and no error) when it doesn't exist and create
// is false. A file of a schema this xbind doesn't read is refused, never
// written.
func (s *Store) openDB(create bool) (*bolt.DB, error) {
	if db := s.dbp.Load(); db != nil {
		return db, nil
	}
	s.dbmu.Lock()
	defer s.dbmu.Unlock()
	if db := s.dbp.Load(); db != nil {
		return db, nil
	}
	if s.closed {
		return nil, ErrOff
	}
	if _, err := os.Stat(s.path()); errors.Is(err, fs.ErrNotExist) {
		if !create {
			return nil, nil
		}
		if err := os.MkdirAll(s.o.Dir, 0o700); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	db, err := bolt.Open(s.path(), 0o600, &bolt.Options{Timeout: 5 * time.Second})
	if err != nil {
		return nil, err
	}
	ready := false
	err = db.View(func(tx *bolt.Tx) error {
		m := tx.Bucket(bMeta)
		if m == nil {
			return nil
		}
		if v := m.Get(kSchema); v != nil && string(v) != schema {
			return fmt.Errorf("inbox: the store is of schema %q, this xbind reads %q", v, schema)
		}
		ready = m.Get(kSchema) != nil && tx.Bucket(bRefUsers) != nil
		return nil
	})
	if err == nil && !ready { // a new file: its schema and top buckets, once
		err = db.Update(func(tx *bolt.Tx) error {
			m, err := tx.CreateBucketIfNotExists(bMeta)
			if err != nil {
				return err
			}
			if err := m.Put(kSchema, []byte(schema)); err != nil {
				return err
			}
			_, err = tx.CreateBucketIfNotExists(bRefUsers)
			return err
		})
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	s.dbp.Store(db)
	return db, nil
}

// viewDB runs fn in a read transaction; with no file yet, fn(nil): nobody
// has rows.
func (s *Store) viewDB(fn func(tx *bolt.Tx) error) error {
	db, err := s.openDB(false)
	if err != nil {
		return err
	}
	if db == nil {
		return fn(nil)
	}
	return db.View(fn)
}

// updateDB runs fn in a write transaction, the file created if need be.
func (s *Store) updateDB(fn func(tx *bolt.Tx) error) error {
	db, err := s.openDB(true)
	if err != nil {
		return err
	}
	return db.Update(fn)
}

// Close closes the file; the store answers ErrOff after.
func (s *Store) Close() error {
	if s == nil {
		return nil
	}
	s.dbmu.Lock()
	defer s.dbmu.Unlock()
	s.closed = true
	if db := s.dbp.Swap(nil); db != nil {
		return db.Close()
	}
	return nil
}

// ErrOff is a nil store's answer where one is needed.
var ErrOff = errors.New("the notification inbox is unavailable on this xbind (its store could not be opened: see xbind's log)")

var b32 = base32.HexEncoding.WithPadding(base32.NoPadding)

// newID is a row id: "n_" and 20 base32hex characters of 48 bits of
// milliseconds, 16 of a counter and 32 random — ids sort in creation order.
func (s *Store) newID() string {
	s.idmu.Lock()
	ms := s.o.Now().UnixMilli()
	if ms <= s.lastMs {
		ms = s.lastMs
		s.ctr++
		if s.ctr > 0xffff {
			ms++
			s.ctr = 0
		}
	} else {
		s.ctr = 0
	}
	s.lastMs = ms
	ctr := s.ctr
	s.idmu.Unlock()
	var b [12]byte
	binary.BigEndian.PutUint64(b[:8], uint64(ms)<<16|uint64(ctr))
	_, _ = rand.Read(b[8:])
	return "n_" + strings.ToLower(b32.EncodeToString(b[:]))
}

// validID reports a well-formed row id.
func validID(id string) bool {
	if len(id) != 22 || !strings.HasPrefix(id, "n_") {
		return false
	}
	for _, c := range id[2:] {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'v') {
			return false
		}
	}
	return true
}

// Caps on a row's text (the push payload's, internal/push).
const (
	maxTitle      = 120 // runes
	maxBody       = 1000
	maxLink       = 512 // bytes
	maxKind       = 64
	maxRef        = 160
	maxGroupKey   = 64
	maxGroupTitle = 120
)

// clean drops control characters but newlines and tabs, and cuts s to n runes.
func clean(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if r < 0x20 || r == 0x7f || r == ' ' || r == ' ' {
			return -1
		}
		return r
	}, s)
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}

// oneLine is clean for a title: no line breaks.
func oneLine(s string, n int) string {
	return clean(strings.Join(strings.Fields(strings.ReplaceAll(s, "\t", " ")), " "), n)
}

// SourceOf is the key a row's caps go by: the tile for a tile's rows, else
// the sender — one place to change (D347: xbind's rows about a tile, its
// agent sessions and jobs, are capped as "xbin", as a tile's mute never
// silenced its agent sessions).
func SourceOf(sender, tile string) string {
	if sender == SenderTile {
		return tile
	}
	return sender
}
