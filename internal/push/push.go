package push

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/inbox"
	"github.com/xbin-dev/xbin/sdk/acp"
)

// Notification kinds. A device registers the kinds it wants; a registered
// kind matches itself and every kind under it ("agent" matches
// "agent.turn", "tile" matches "tile.alert"). No kinds = everything.
const (
	KindAgentPermission = "agent.permission" // an ACP permission.request
	KindAgentQuestion   = "agent.question"   // an ACP elicitation.request
	KindAgentTurn       = "agent.turn"       // an ACP turn.end
	KindTile            = "tile"             // POST /api/xbin/notify (tile.<kind> when the tile names one)
	KindTest            = "test"             // POST /api/xbin/push/test — always delivered
)

// OwnerUser is the user key of the bootstrap owner token (no user id), the
// same fallback terminal homes use.
const OwnerUser = "owner"

// Limits are the xbind-side rate limits. Tile bounds POST /notify per
// calling tile (a backend) or per tile and person (a frontend or terminal,
// which notify only the person using them — a bucket of their own, so a
// reader can't exhaust the backend's); past it, TileQuiet more (the same
// keys) are stored quiet and never pushed, and past both a call is
// refused (flood.go; a zero TileQuiet refuses past Tile); User what every
// tile together sends one user; Agent what agent sessions send one user and Session what one
// session raises — a budget of their own, so tiles cannot starve a
// permission request; Test the user's own POST /push/test; Register the
// user's POST /devices/push. User, Agent and Test count relay posts — a
// notification costs one per device it goes to — so the workspace's relay
// budget, shared by everyone, bounds what one person can spend of it.
// Activities bounds a person's Live Activity registrations (one per agent
// turn the app shows), ActivityPush the updates one activity gets (a state
// change each; starts and ends are not counted — a turn has one of each).
type Limits struct {
	Tile, TileQuiet, User, Agent, Session, Test, Register Rate
	// Waiting bounds the new entries of a tile's lists of what waits
	// (waiting.go): a bucket of its own, for a morning's check finds many at
	// once, each is told once, and past it none may go quiet.
	Waiting                  Rate
	Activities, ActivityPush Rate
}

// DefaultLimits are the limits when Options.Limits is zero.
var DefaultLimits = Limits{
	Tile: Rate{PerHour: 120, Burst: 20},
	// the inbox's quiet budget for one source (inbox.DefaultBudgets.Quiet)
	TileQuiet: Rate{PerHour: 120, Burst: 120},
	Waiting:   Rate{PerHour: 120, Burst: 100},
	User:      Rate{PerHour: 240, Burst: 40},
	Agent:     Rate{PerHour: 240, Burst: 40},
	Session:   Rate{PerHour: 120, Burst: 20},
	Test:      Rate{PerHour: 60, Burst: 10},
	Register:  Rate{PerHour: 30, Burst: 10},
	// Live Activities (activity.go)
	Activities:   Rate{PerHour: 240, Burst: 30},
	ActivityPush: Rate{PerHour: 240, Burst: 30},
}

// Account is what the push plane needs to know about a user.
type Account struct {
	Exists   bool
	Disabled bool
	Created  int64 // unix; registrations older than this belong to an earlier account with the id
}

// Options configure a Service.
type Options struct {
	Dir string // where push.json lives (data/push)
	// RelayURL / RelayKey come from XBIN_PUSH_RELAY / XBIN_PUSH_RELAY_KEY.
	// Both set: the relay is configured by the environment and the admin
	// route is read-only. URL alone: the relay an admin's opt-in uses when
	// it names none.
	RelayURL, RelayKey string
	// CanRead reports whether user may read tile (false for unknown or
	// disabled users) — the gate on POST /notify.
	CanRead func(user, tile string) bool
	// Account looks a user up (nil: every user exists and is enabled).
	// Nothing is pushed to a disabled user, a deleted user's registrations
	// go, and so do registrations older than the account.
	Account func(user string) Account
	// Live reports whether the login a registration was made with (its
	// Session, a credential generation) still lives for user (OwnerUser for
	// the bootstrap owner) — without counting as its activity. Registrations
	// of ended logins go. nil: every login lives (no auth to ask).
	Live func(user, gen string) bool
	// IsAdmin gates the relay configuration routes.
	IsAdmin func(auth.Principal) bool
	HTTP    *http.Client
	Now     func() time.Time
	Limits  Limits
	// Backoff is the wait before retry attempt n (1-based); nil = 2s·4ⁿ⁻¹,
	// at most 5 min. A relay's Retry-After wins when longer.
	Backoff func(attempt int) time.Duration
	// Grace holds an agent permission request or question this long before
	// pushing it, so one answered at once (a session rule, a user at the
	// desk) raises nothing. 0 = 3s; negative = no hold.
	Grace     time.Duration
	QueueSize int // pending notifications before new ones are dropped (0 = 256)
	Workers   int // concurrent relay posts (0 = 2)
	// KeyCheck is how often StartKeyCheck asks the relay whether it still
	// knows the key in force (0 = daily; negative = never).
	KeyCheck time.Duration
	// Session looks an agent session up for Live Activities (activity.go):
	// whose it is and its status. nil: no activity can be registered.
	Session func(id string) (SessionInfo, bool)
	// StartAfter is how long a turn runs before xbind starts its Live
	// Activity by push on devices that show none (0 = 30s; negative =
	// never).
	StartAfter time.Duration
	// AgentBadge is the person's count for the workspace agent's
	// notifications (what waits for them; agent.go). nil: 0.
	AgentBadge func(user string) int
	// AgentPicture reads what the person's workspace agent is doing, for
	// its Live Activity (agentactivity.go). nil: no such card.
	AgentPicture func(user string) AgentPicture
	// AgentIdleGrace is how long the workspace agent's card stays up with
	// nothing working or waiting before it ends (0 = 2 min); AgentCoalesce
	// how long changes gather into one update (0 = 500 ms; tests: < 0 at
	// once).
	AgentIdleGrace, AgentCoalesce time.Duration
	// Inbox is the people's notification inbox (D347, inbox.go): every
	// notification's row is written there first. nil: none (pushes alone,
	// as before).
	Inbox *inbox.Store
	// Watching reports whether one of user's own clients follows agent
	// session's events right now (GET /term/sessions/{id}/events?follow=1):
	// a turn that ends while they watch is born read in the inbox. nil:
	// nobody watches.
	Watching func(user, session string) bool
	// Icon is tile's icon as a push carries it: a small PNG (nil: none);
	// asked by the sender's workers, never on a route's path. nil: no icons.
	Icon func(tile string) []byte
	// Pictures is what a picture a tile sends needs of the rest of xbind
	// (picture.go).
	Pictures Pictures
	// Acts is what a press of a notification's button needs of the rest of
	// xbind (act.go).
	Acts Acts
	Log  *slog.Logger
}

// SessionInfo is what the push plane needs of an agent session.
type SessionInfo struct {
	Owner  string // the push user key (a user id, or OwnerUser)
	Status string // starting | idle | running | waiting_permission | cancelling | error | exited
	Name   string // its name ("" when it has none): the inbox group's title
}

// Service is the push plane of one workspace.
type Service struct {
	o     Options
	st    *store
	snd   *sender
	tile  *limiter
	quiet *limiter // past tile: stored quiet (flood.go); nil: refused
	user  *limiter
	agent *limiter
	sess  *limiter
	self  *limiter
	reg   *limiter
	// POST /notify/resolve and /notify/waiting, per tile (and person for a
	// frontend, a partition)
	resolveLim *limiter
	// a tile's lists of what waits (waiting.go): whose turn it is, what is new
	// on them, and whom the tile was told can't read it
	lists   listLocks
	waitNew *limiter
	unread  unreadUsers
	// the agent sessions' inbox rows, written in order off the event pump
	// (later); nil without an inbox
	work     chan func()
	workDone chan struct{}
	// the inbox's clearing pushes, per registration (inboxclear.go)
	clr *clears

	actReg  *limiter
	actPush *limiter

	// pictures: how many are decoded at once, and who fetches their links how
	// often; hints: the last thing each tile was told of how it notifies
	// (picture.go)
	decoding chan struct{}
	links    *linkLimit
	hints    hints

	mu   sync.Mutex
	held map[string]*time.Timer // agent requests inside their grace period
	// ends: the agent sessions whose last turn's end has a row, which the
	// next turn ends
	ends map[string]struct{}
	told turnTold // sessions whose turn notified their person (turntold.go)

	lmu   sync.Mutex
	turns map[string]*liveSession // agent sessions followed for Live Activities (activity.go)
	ended map[string]endedRef     // push-started activities whose turn ended before their token came (activity.go)

	// the relay's features (agent.go relayHas): what it listed, when, for
	// which key
	fmu     sync.Mutex
	feats   map[string]bool
	featAt  time.Time
	featKey string

	// the workspace agents' Live Activities (agentactivity.go), per person
	amu    sync.Mutex
	agents map[string]*agentLive

	// the last key check (StartKeyCheck): when, and what went wrong ("" ok)
	keyAt  int64
	keyErr string
	done   chan struct{}
	closed sync.Once

	// the notifications' trails (trail.go): the rows' later writes, the
	// registrations' last failures for the admin, when the counters began;
	// onTrail hears of every change (tests), testWait is POST /push/test's
	// bound (tests: their own)
	tw       *trailWriter
	emu      sync.Mutex
	errs     []pushError
	since    int64
	onTrail  func(user, id string, t inbox.Push)
	testWait func() <-chan time.Time

	// the buttons being carried out (act.go): cancelled and waited for at
	// Close; actWait is how long a press waits for its answer (tests: their
	// own)
	acts    sync.WaitGroup
	actCtx  context.Context
	actStop context.CancelFunc
	actWait func() <-chan time.Time
}

// New opens the store and starts the sender.
func New(o Options) (*Service, error) {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.HTTP == nil {
		o.HTTP = &http.Client{Timeout: 20 * time.Second}
	}
	if o.Limits == (Limits{}) {
		o.Limits = DefaultLimits
	}
	if o.Grace == 0 {
		o.Grace = 3 * time.Second
	}
	if o.CanRead == nil {
		o.CanRead = func(string, string) bool { return false }
	}
	if o.IsAdmin == nil {
		o.IsAdmin = func(p auth.Principal) bool { return p.IsAdmin() }
	}
	st, err := openStore(o.Dir)
	if err != nil {
		return nil, err
	}
	s := &Service{o: o, st: st, held: map[string]*time.Timer{}, ends: map[string]struct{}{}, decoding: make(chan struct{}, maxDecoding), links: newLinkLimit(o.Now), turns: map[string]*liveSession{}, done: make(chan struct{}), agents: map[string]*agentLive{},
		actReg: newLimiter(o.Limits.Activities, o.Now), actPush: newLimiter(o.Limits.ActivityPush, o.Now), ended: map[string]endedRef{},
		tile: newLimiter(o.Limits.Tile, o.Now), quiet: quietLimiter(o.Limits.TileQuiet, o.Now), user: newLimiter(o.Limits.User, o.Now), agent: newLimiter(o.Limits.Agent, o.Now),
		sess: newLimiter(o.Limits.Session, o.Now), self: newLimiter(o.Limits.Test, o.Now), reg: newLimiter(o.Limits.Register, o.Now),
		resolveLim: newLimiter(Rate{PerHour: 1200, Burst: 120}, o.Now),
		waitNew:    newLimiter(o.Limits.Waiting, o.Now), unread: unreadUsers{now: o.Now, at: map[string]time.Time{}}}
	s.since = o.Now().Unix()
	o.Inbox.SetPushStale(pendingFor) // a pending trail older was cut off by a restart (a nil inbox: no-op)
	s.tw = newTrailWriter(s)
	s.testWait = func() <-chan time.Time { return time.After(testBound) }
	s.actCtx, s.actStop = context.WithCancel(context.Background())
	s.actWait = func() <-chan time.Time { return time.After(actAnswer) }
	s.snd = newSender(s)
	s.clr = newClears(s)
	st.gone = func(d []Device) { go s.registrationsGone(d) }
	if o.Inbox != nil {
		s.work, s.workDone = make(chan func(), 4096), make(chan struct{})
		go s.inboxWork()
		go s.runClears()
		o.Inbox.OnCleared(s.inboxCleared) // rows read or put away elsewhere: inbox.clear
	}
	return s, nil
}

// Close stops the sender and the key check; queued notifications are
// dropped.
func (s *Service) Close() {
	s.closed.Do(func() { close(s.done) })
	s.mu.Lock()
	for k, t := range s.held {
		t.Stop()
		delete(s.held, k)
	}
	s.mu.Unlock()
	s.lmu.Lock()
	for _, ls := range s.turns {
		ls.stopTimers()
	}
	s.lmu.Unlock()
	s.actStop()
	s.acts.Wait() // what a button cut off came to is written (before the inbox closes)
	s.clr.close()
	if s.workDone != nil {
		<-s.workDone // the rows queued are written (before the inbox closes)
	}
	s.snd.close()
	s.tw.close()    // the trails gathered for rows are written (before the inbox closes)
	s.st.flushNow() // and the log with the push state
}

// Workspace is this workspace's push id, the `ws` of every payload.
func (s *Service) Workspace() string { return s.st.workspace() }

// storedRelay is the relay configuration in force or kept: the
// environment's, else the admin's (Off when the admin turned push off).
func (s *Service) storedRelay() (c *RelayConfig, source string) {
	if s.o.RelayURL != "" && s.o.RelayKey != "" {
		return &RelayConfig{URL: s.o.RelayURL, Key: s.o.RelayKey}, "env"
	}
	if c := s.st.relay(); c != nil {
		return c, "admin"
	}
	return nil, ""
}

// relayConfig is the relay in force: nil while push is off.
func (s *Service) relayConfig() (c *RelayConfig, source string) {
	c, src := s.storedRelay()
	if c == nil || c.Off {
		return nil, ""
	}
	return c, src
}

// Enabled reports whether a relay is configured.
func (s *Service) Enabled() bool { c, _ := s.relayConfig(); return c != nil }

// epoch names the relay workspace a key belongs to — every handle that
// delivered under one epoch is bound to it at the relay. A hash of the key,
// never the key.
func epoch(key string) string {
	if key == "" {
		return ""
	}
	h := sha256.Sum256([]byte("xbin-push-epoch\x00" + key))
	return b64.EncodeToString(h[:12])
}

// currentEpoch is the epoch of the stored relay (even while off: the apps
// may renew their handles before push comes back).
func (s *Service) currentEpoch() string {
	c, _ := s.storedRelay()
	if c == nil {
		return ""
	}
	return epoch(c.Key)
}

// StartKeyCheck asks the relay, now and then every Options.KeyCheck
// (daily), whether it still knows the key in force (GET /v1/workspace).
// The relay deletes keys nobody uses (relay/README.md §Capacity), and a
// workspace may wait weeks for its first device: each check counts as a
// use, and a key the relay forgot shows in GET /push/config (keyError) and
// the log at once instead of at the first push.
func (s *Service) StartKeyCheck() {
	every := s.o.KeyCheck
	if every == 0 {
		every = 24 * time.Hour
	}
	if every < 0 {
		return
	}
	go func() {
		for {
			s.checkKey()
			select {
			case <-s.done:
				return
			case <-time.After(every):
			}
		}
	}()
}

func (s *Service) checkKey() {
	c, _ := s.relayConfig()
	if c == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_, code, err := s.probeKey(ctx, c.URL, c.Key)
	if err == nil {
		s.readFeatures(c) // what the relay can do (agent.go): read with the key check
	}
	msg := ""
	switch {
	case code == http.StatusUnauthorized:
		msg = "the relay does not know this workspace's key — " + s.badKeyHint()
		s.snd.noteErr(msg)
		s.o.Log.Warn("push: the relay does not know this workspace's key; no notification can be delivered", "relay", c.URL, "fix", s.badKeyHint())
	case err != nil:
		msg = "checking the key with the relay: " + err.Error()
		s.o.Log.Info("push: could not check the relay key", "relay", c.URL, "err", err)
	}
	s.mu.Lock()
	s.keyAt, s.keyErr = s.o.Now().Unix(), msg
	s.mu.Unlock()
}

// badKeyHint says how to recover from a relay that forgot the key, by
// where the key comes from.
func (s *Service) badKeyHint() string {
	if _, src := s.storedRelay(); src == "env" {
		return "mint a new key (POST <relay>/v1/workspaces) and set XBIN_PUSH_RELAY_KEY to it (docs/config.md)"
	}
	return "PUT /api/xbin/push/config {rotate:true} registers anew (every app then renews its handle on its own)"
}

// ForgetDevice drops a device's registration (device login calls it when a
// device is revoked). False when it had none.
func (s *Service) ForgetDevice(user, deviceID string) bool { return s.st.remove(user, deviceID) }

// ForgetUser drops a user's registrations and preferences, and their
// notifications (the account is gone).
func (s *Service) ForgetUser(user string) {
	s.st.removeUser(user, true)
	if err := s.o.Inbox.ForgetUser(user); err != nil {
		s.o.Log.Warn("inbox: a deleted account's notifications", "user", user, "err", err)
	}
}

// SignedOut drops a user's registrations and keeps their preferences
// ("sign out everywhere", a disabled account): a device the user no longer
// holds must not keep reading their notifications. The app registers again
// when the user signs back in. Returns how many went.
func (s *Service) SignedOut(user string) int { return s.st.removeUser(user, false) }

// live reports whether d's login still lives: an enrolled device's own
// registration always (its removal drops it), another login's while that
// login does.
func (s *Service) live(d Device) bool {
	return d.Session == "" || s.o.Live == nil || s.o.Live(d.User, d.Session)
}

// devices is the user's registrations whose logins still live; the others
// are dropped on the way.
func (s *Service) devices(user string) []Device {
	all := s.st.devices(user)
	out := all[:0]
	dead := false
	for _, d := range all {
		if s.live(d) {
			out = append(out, d)
		} else {
			dead = true
		}
	}
	if dead {
		s.st.removeIf(func(d Device) bool { return d.User == user && !s.live(d) })
	}
	return out
}

// pruneDead drops every registration whose login ended (the admin views).
func (s *Service) pruneDead() { s.st.removeIf(func(d Device) bool { return !s.live(d) }) }

// HasPhone reports whether user has a phone registered here: the inbox's
// second surface (inbox.Options.Phone). Asked inside its transactions: it
// changes nothing and calls nothing of the inbox's.
func (s *Service) HasPhone(user string) bool {
	return s != nil && slices.ContainsFunc(s.st.devices(user), s.live)
}

// account resolves a user for delivery: false for unknown or disabled
// users. An unknown user's registrations are dropped on the way.
func (s *Service) account(user string) (Account, bool) {
	if s.o.Account == nil || user == OwnerUser {
		return Account{Exists: true}, true
	}
	a := s.o.Account(user)
	if !a.Exists {
		if s.st.hasDevices(user) {
			s.st.removeUser(user, true)
		}
		return a, false
	}
	return a, !a.Disabled
}

// UserKey is the push identity of a human principal: the user id, or
// "owner" for the bootstrap token. False for element (tile) principals.
func UserKey(p auth.Principal) (string, bool) {
	switch {
	case p.Component != "":
		return "", false
	case p.UserID != "":
		return p.UserID, true
	case p.Owner:
		return OwnerUser, true
	}
	return "", false
}

// note is one notification to one user, before it is fanned out to their
// devices and sealed.
type note struct {
	user, tile string // tile: the source tile, for mutes ("" = none)
	about      string // the tile it is about, whose icon it carries ("" = tile)
	kind       string
	title      string
	body       string
	link       string
	collapse   string
	priority   int
	agent      RawJSON // Payload.Agent (agent.go)
	background bool    // a background push (agent.clear): nothing shown
	row        *rowRef // the inbox row it is (inbox.go); nil: none
	// an inbox.clear (inboxclear.go): what it names, and the one
	// registration (its device id) it goes to
	clear  *clearNote
	device string
	// its trail (trail.go); nil: none kept (a clear, a background push)
	trail *trailRef
}

func kindAllowed(kinds []string, k string) bool {
	if k == KindTest || len(kinds) == 0 {
		return true
	}
	for _, want := range kinds {
		if want == k || strings.HasPrefix(k, want+".") {
			return true
		}
	}
	return false
}

// Payload size bounds: the sealed payload must fit the relay's envelope
// limit (3200 base64url characters of ciphertext ≈ 2384 bytes of JSON).
// The fields an older app reads are fitted to maxPlain exactly as before;
// the inbox row's fields (D347) go in the room left up to maxSealed, and
// are left out, the group first, when there is none.
const (
	maxTitle  = 120  // runes
	maxBody   = 1000 // runes
	maxLink   = 512  // bytes
	maxPlain  = 2300 // bytes of payload JSON
	maxSealed = 2384 // bytes of payload JSON the relay's envelope holds (3200 base64url − the GCM tag)
	maxAgent  = 1600 // bytes of Payload.Agent
)

func marshalPayload(p Payload) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(p); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

func cut(s string, runes int) string {
	if utf8.RuneCountInString(s) <= runes {
		return s
	}
	r := []rune(s)
	return string(r[:max(runes-1, 0)]) + "…"
}

// fit truncates a payload until its JSON fits maxPlain.
func fit(p Payload) ([]byte, error) {
	_, b, err := fitted(p)
	return b, err
}

// fitted is fit with the payload it fitted.
func fitted(p Payload) (Payload, []byte, error) {
	p.Title, p.Body = cut(p.Title, maxTitle), cut(p.Body, maxBody)
	if len(p.Agent) > maxAgent {
		p.Agent = "" // (cannot happen with our own fields: agent.go keeps them small)
	}
	if len(p.Link) > maxLink {
		p.Link = ""
	}
	for {
		b, err := marshalPayload(p)
		if err != nil || len(b) <= maxPlain {
			return p, b, err
		}
		switch n := utf8.RuneCountInString(p.Body); {
		case n > 1:
			p.Body = cut(p.Body, n*3/4)
		case p.Body != "":
			p.Body = ""
		case utf8.RuneCountInString(p.Title) > 1:
			p.Title = cut(p.Title, utf8.RuneCountInString(p.Title)*3/4)
		default:
			return p, b, nil // nothing left to cut (cannot happen with our own fields)
		}
	}
}

// fitRow is a payload fitted as before (fit) with the inbox row's fields
// and icon, its tile's, added in the room left up to maxSealed. What there
// is no room for is left out, the least missed first: the icon, the group's
// title, the picture with whom it shows, the buttons (all of them: a button
// missing would be a different question), the group, the badge, the level,
// the id with the count.
func fitRow(p Payload, r *rowRef, icon []byte) ([]byte, error) {
	p, b, err := fitted(p)
	if err != nil || r == nil {
		return b, err
	}
	p.ID, p.Level, p.Count, p.Actions, p.Picture = r.id, r.level, r.count, r.actions, r.picture
	if r.group != nil {
		p.Group = &PayloadGroup{Key: r.group.Key, Title: cut(r.group.Title, 64)}
	}
	badge := r.badge
	p.Badge = &badge
	if r.person != "" {
		p.Person = &PayloadPerson{Name: r.person}
	}
	if len(icon) > 0 {
		p.Icon = base64.StdEncoding.EncodeToString(icon)
	}
	for _, leave := range []func(){
		func() { p.Icon = "" },
		func() {
			if p.Group != nil {
				p.Group.Title = ""
			}
		},
		func() { p.Picture, p.Person = "", nil },
		func() { p.Actions = "" },
		func() { p.Group = nil },
		func() { p.Badge = nil },
		func() { p.Level = "" },
		func() { p.ID, p.Count = "", 0 },
	} {
		out, err := marshalPayload(p)
		if err != nil || len(out) <= maxSealed {
			return out, err
		}
		leave()
	}
	return marshalPayload(p)
}

// relayCollapse is the collapse id the relay (and APNs) see: a hash, so
// neither learns session ids or tile paths.
func (s *Service) relayCollapse(c string) string {
	if c == "" {
		return ""
	}
	h := sha256.Sum256([]byte(s.Workspace() + "\x00" + c))
	return b64.EncodeToString(h[:24])
}

// enqueue hands a note to the sender without blocking.
func (s *Service) enqueue(n note) bool { return s.snd.enqueue(job{note: &n}) }

// tileBase names a tile in notification text: its last path element.
func tileBase(tile string) string {
	if tile == "" {
		return "workspace"
	}
	return path.Base(tile)
}

// AgentEvent is the ACP session hook (wired next to the /ws/events
// publisher): a permission request, a question or a turn end becomes the
// session owner's inbox row (D347) and a push to their devices. Requests
// wait out the grace period and are dropped when answered within it; one
// answered later resolves its row. Never blocks. others: a session's tiles
// beside tile, its first, which stands for it: its title says how many.
func (s *Service) AgentEvent(user, session, tile string, ev agent.Event, others ...string) {
	s.activityEvent(user, session, ev)
	told := ev.Type == agent.EvTurnEnd && s.told.take(session) // any end takes it: the next turn starts unmarked (turntold.go)
	switch ev.Type {
	case agent.EvStatus:
		s.turnBegan(user, session, tile, ev)
		return
	case agent.EvPermissionResolved, agent.EvElicitResolved:
		// may release a held request, or resolve its row (below)
	case agent.EvPermissionRequest, agent.EvElicitRequest, agent.EvTurnEnd:
		if s.o.Inbox == nil && (!s.Enabled() || !s.st.hasDevices(user)) {
			return
		}
		if _, ok := s.account(user); !ok {
			return // disabled (or gone): nothing reaches their devices
		}
	default:
		return // the pump calls this for every event: stay cheap
	}
	if user == "" || session == "" {
		return
	}
	var d struct {
		PID        json.RawMessage `json:"pid"`
		EID        json.RawMessage `json:"eid"`
		Message    string          `json:"message"`
		StopReason string          `json:"stopReason"`
		ToolCall   struct {
			Title string `json:"title"`
		} `json:"toolCall"`
		Meta *struct {
			Title string `json:"title"`
		} `json:"meta"`
	}
	_ = json.Unmarshal(ev.Data, &d)
	link := "agent/" + session
	base := tileBase(tile)
	if len(others) > 0 {
		base += " and " + strconv.Itoa(len(others)) + " more"
	}
	switch ev.Type {
	case agent.EvPermissionRequest:
		what := d.ToolCall.Title
		if d.Meta != nil && d.Meta.Title != "" {
			what = d.Meta.Title
		}
		need := acp.Need{Kind: acp.NeedApproval} // the words every surface uses (sdk/acp summary.go)
		if what == "" {
			what = need.Text()
		}
		id := "agent:" + session + ":perm:" + rawID(d.PID)
		s.hold(id, note{user: user, tile: tile, kind: KindAgentPermission, title: need.Heading() + " — " + base, body: what, link: link, collapse: id}, session)
	case agent.EvPermissionResolved:
		s.release(user, tile, "agent:"+session+":perm:"+rawID(d.PID))
	case agent.EvElicitRequest:
		need := acp.Need{Kind: acp.NeedQuestion}
		msg := d.Message
		if msg == "" {
			msg = need.Text()
		}
		id := "agent:" + session + ":q:" + rawID(d.EID)
		s.hold(id, note{user: user, tile: tile, kind: KindAgentQuestion, title: need.Heading() + " — " + base, body: msg, link: link, collapse: id}, session)
	case agent.EvElicitResolved:
		s.release(user, tile, "agent:"+session+":q:"+rawID(d.EID))
	case agent.EvTurnEnd:
		title, body, level := "Agent finished — "+base, "The turn is done.", inbox.Quiet
		switch d.StopReason {
		case "cancelled":
			return // the user stopped it themselves
		case "end_turn", "":
			if told {
				return // its own notify_user reached them and opens this session: each thing once (turntold.go)
			}
		case "error":
			title, body, level = "Agent stopped — "+base, "The turn ended with an error.", inbox.Normal
		default:
			title, body, level = "Agent stopped — "+base, "Stop reason: "+d.StopReason, inbox.Normal
		}
		n := note{user: user, tile: tile, kind: KindAgentTurn, title: title, body: body, link: link, collapse: turnRef(session)}
		watched := s.o.Watching != nil && s.o.Watching(user, session) // now, as it ends
		s.mu.Lock()                                                   // its row before any resolve of it: the next turn's start (turnBegan)
		s.ends[session] = struct{}{}
		queued := s.later(func() { s.agentNote(n, session, level, false, watched) })
		s.mu.Unlock()
		if !queued {
			s.agentNote(n, session, level, false, watched)
		}
	}
}

// turnRef is the ref of a session's turn's end.
func turnRef(session string) string { return "agent:" + session + ":turn" }

// turnBegan ends what was said of session's last turn when the next one
// starts: "finished" is picked up, "stopped" is being tried again. Called for
// every status event: it reads one only while there is such a row.
func (s *Service) turnBegan(user, session, tile string, ev agent.Event) {
	if s.o.Inbox == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.ends[session]; !ok {
		return
	}
	var d struct {
		Status string `json:"status"`
	}
	if json.Unmarshal(ev.Data, &d) != nil || !busyStatus(d.Status) {
		return
	}
	delete(s.ends, session)
	s.later(func() {
		if _, err := s.o.Inbox.Resolve(user, inbox.SenderXbin, tile, []string{turnRef(session)}, inbox.Resolved); err != nil {
			s.o.Log.Warn("inbox: the end of an agent session's last turn", "session", session, "err", err)
		}
	})
}

// agentNote writes an agent session's note's row (sender xbin, the
// session's group, at level; a turn's end its person was watching is told as
// seen), then pushes it within the agent budgets. n.tile names the session's
// tile for the row and the icon only: a tile's mute never silenced its agent
// sessions.
func (s *Service) agentNote(n note, session string, level inbox.Level, needs, watched bool) {
	gate := s.gate(n.user, n.kind)
	res, ref, _ := s.addRow(inbox.Note{User: n.user, Sender: inbox.SenderXbin, Tile: n.tile, Group: s.sessionGroup(session, n.tile),
		Ref: n.collapse, Kind: n.kind, Title: n.title, Body: n.body, Link: n.link, Level: level, Needs: needs,
		Read: watched, SourceTitle: "xbin", Push: &gate})
	if res.Off {
		return
	}
	held := ""
	if !res.Push {
		held = inbox.WhyMuted // the person capped xbind's quiet
	}
	t := rowTrail(res, gate, held, s.o.Now().Unix())
	n.about, n.tile, n.row = n.tile, "", ref
	n.trail = s.trailStart(n.user, res.ID, n.kind, inbox.SenderXbin, t, false, false)
	if !res.Push {
		return
	}
	s.agentPush(n, session, t)
}

// later runs fn on the inbox worker (inboxWork): the agent sessions' rows
// are written off the event pump, which must never wait on the disk, and
// in the order of the calls — a request's row before the resolve of its
// answer (callers that need the order call it under s.mu). false: no
// inbox, so no worker; the caller runs fn itself.
func (s *Service) later(fn func()) bool {
	if s.work == nil {
		return false
	}
	select {
	case <-s.done:
	case s.work <- fn:
	default:
		s.o.Log.Warn("inbox: the agent sessions' rows are behind; one is dropped (its push too)")
	}
	return true
}

// inboxWork runs what later queued, one at a time, until Close; what is
// queued then is run before it returns.
func (s *Service) inboxWork() {
	defer close(s.workDone)
	for {
		select {
		case fn := <-s.work:
			fn()
		case <-s.done:
			for {
				select {
				case fn := <-s.work:
					fn()
				default:
					return
				}
			}
		}
	}
}

func rawID(r json.RawMessage) string {
	var s string
	if json.Unmarshal(r, &s) == nil {
		return s
	}
	return strings.Trim(string(r), `"`)
}

// hold keeps a request or a question its grace, then tells its person: it
// waits for them.
func (s *Service) hold(id string, n note, session string) {
	if s.o.Grace < 0 {
		s.mu.Lock()
		queued := s.later(func() { s.agentNote(n, session, inbox.Important, true, false) })
		s.mu.Unlock()
		if !queued {
			s.agentNote(n, session, inbox.Important, true, false)
		}
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if t := s.held[id]; t != nil {
		t.Stop()
	}
	s.held[id] = time.AfterFunc(s.o.Grace, func() {
		s.mu.Lock()
		_, still := s.held[id]
		delete(s.held, id)
		queued := still && s.later(func() { s.agentNote(n, session, inbox.Important, true, false) }) // under s.mu: before any resolve of it
		s.mu.Unlock()
		if still && !queued {
			s.agentNote(n, session, inbox.Important, true, false)
		}
	})
}

// release drops a request answered within its grace, or resolves the row
// of one answered later (queued after the row's write: both under s.mu).
func (s *Service) release(user, tile, id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t := s.held[id]; t != nil {
		t.Stop()
		delete(s.held, id)
		return
	}
	s.later(func() {
		if _, err := s.o.Inbox.Resolve(user, inbox.SenderXbin, tile, []string{id}, inbox.Resolved); err != nil {
			s.o.Log.Warn("inbox: an answered request's row", "ref", id, "err", err)
		}
	})
}

// agentPush applies the session and per-user agent limits (a limited agent
// push is dropped, not queued) and enqueues — when its trail t (at its
// gate) says it is on its way. Tiles have a budget of their own
// (Limits.User) and cannot spend this one. The user's agent budget is
// charged per device the push goes to.
func (s *Service) agentPush(n note, session string, t inbox.Push) {
	if t.State != inbox.PushPending {
		return // push off, no registration…: the trail says so
	}
	if ok, _ := s.sess.allowFor(session, 1, n.row.quiet()); !ok {
		s.snd.limited.Add(1)
		s.o.Log.Debug("push: agent session rate-limited", "session", session)
		s.trailSet(n.trail, inbox.NonePush(inbox.WhyBudget, s.o.Now().Unix()))
		return
	}
	s.spend(n, s.agent, n.user, t.Devices)
}

// wants reports whether any of the user's usable registrations takes kind.
func (s *Service) wants(user, kind string) bool { return s.posts(user, kind) > 0 }

// posts is how many relay posts a note of kind to user makes: one per
// usable registration that takes it.
func (s *Service) posts(user, kind string) int {
	e, n := s.currentEpoch(), 0
	for _, d := range s.devices(user) {
		if !d.stale(e) && kindAllowed(d.Kinds, kind) {
			n++
		}
	}
	return n
}
