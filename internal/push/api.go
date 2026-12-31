package push

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/inbox"
	"github.com/xbin-dev/xbin/internal/picture"
	"github.com/xbin-dev/xbin/internal/server"
)

// The HTTP surface (docs/protocol.md §/api/xbin, "Push"). The routes are
// mounted by internal/boot/push.go.

const docs = "/docs/protocol.md"

var (
	deviceIDRe = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)
	handleRe   = regexp.MustCompile(`^[A-Za-z0-9_-]{8,128}$`)
	kindRe     = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{0,63}$`)
	tileKindRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	collapseRe = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,64}$`)
	groupRe    = regexp.MustCompile(`^[A-Za-z0-9._:=/-]{1,64}$`)
)

func fail(w http.ResponseWriter, code int, msg string) { server.WriteError(w, code, msg, docs) }

func tooMany(w http.ResponseWriter, wait time.Duration, msg string) {
	w.Header().Set("Retry-After", strconv.Itoa(int(wait/time.Second)+1))
	fail(w, http.StatusTooManyRequests, msg)
}

// decode reads a JSON body leniently: a newer app or SDK may send fields an
// older xbind does not know.
func decode(r *http.Request, v any) error {
	defer r.Body.Close()
	return json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(v)
}

func (s *Service) human(w http.ResponseWriter, r *http.Request) (string, bool) {
	user, ok := UserKey(auth.PrincipalOf(r))
	if !ok {
		fail(w, http.StatusForbidden, "push registrations and preferences belong to a signed-in person (the app's device session), not a tile")
	}
	return user, ok
}

type deviceView struct {
	User     string   `json:"user,omitempty"` // the admin listing only
	DeviceID string   `json:"deviceId"`
	Kinds    []string `json:"kinds"`
	Created  int64    `json:"created"`
	Updated  int64    `json:"updated"`
	LastSent int64    `json:"lastSent,omitempty"`
	// NeedsNewHandle: the relay will not deliver to this handle for this
	// workspace any more (it is bound to an earlier relay registration of
	// the workspace, or the relay no longer knows it) — the app creates a
	// fresh handle at the relay and registers again.
	NeedsNewHandle bool   `json:"needsNewHandle,omitempty"`
	RelayError     string `json:"relayError,omitempty"` // handle_bound | handle_unknown
	// SecretID names the secret its pushes are sealed with beside its X25519
	// key (exchange.go); absent: the key alone
	SecretID string `json:"secretId,omitempty"`
	// Live Activities (activity.go): a push-to-start handle is registered;
	// the agent sessions an activity is registered for
	PushToStart bool     `json:"pushToStart,omitempty"`
	Activities  []string `json:"activities,omitempty"`
	// the workspace agent's card (D241): a push-to-start handle for it, and
	// whether the card is registered (it is not among Activities)
	AgentStart    bool `json:"agentStart,omitempty"`
	AgentActivity bool `json:"agentActivity,omitempty"`
	// what its notifications did (D391, trail.go): the last try, its result
	// (ok or a code) and words, and the counts accepted and not
	LastTry    int64  `json:"lastTry,omitempty"`
	LastResult string `json:"lastResult,omitempty"`
	LastWords  string `json:"lastWords,omitempty"`
	Sent       int64  `json:"sent,omitempty"`
	Failed     int64  `json:"failed,omitempty"`
}

func view(d Device, epoch string) deviceView {
	k := d.Kinds
	if k == nil {
		k = []string{}
	}
	v := deviceView{DeviceID: d.DeviceID, Kinds: k, Created: d.Created, Updated: d.Updated, LastSent: d.LastSent,
		PushToStart: d.StartHandle != ""}
	v.AgentStart = d.AgentStartHandle != ""
	if d.Secret != nil {
		v.SecretID = d.Secret.ID
	}
	v.LastTry, v.LastResult, v.LastWords, v.Sent, v.Failed = d.LastTry, d.LastResult, d.LastWords, d.Sent, d.Failed
	for _, a := range d.Activities {
		if a.Session == AgentSession {
			v.AgentActivity = true
			continue
		}
		v.Activities = append(v.Activities, a.Session)
	}
	if d.stale(epoch) {
		v.NeedsNewHandle, v.RelayError = true, d.RelayErr
		if v.RelayError == "" || d.ErrEpoch != epoch {
			v.RelayError = "handle_bound" // delivered under an earlier relay registration
		}
	}
	return v
}

// APIRegister is POST /devices/push {deviceId, handle, publicKey, kinds?,
// startHandle?, exchange?}: the app registers (or refreshes) where this
// user's pushes go (startHandle: the relay's Live Activity handle of its
// push-to-start token, "" to remove it, absent to keep it — activity.go;
// exchange: a new secret is wanted, the answer's exchange is the workspace's
// half of it — exchange.go). The
// registration is bound to the login making it (Device): a device session
// registers under its own device id only (403 otherwise); any other login's
// registration ends with that login, and can't take over an enrolled
// device's (409).
func (s *Service) APIRegister(w http.ResponseWriter, r *http.Request) {
	user, ok := s.human(w, r)
	if !ok {
		return
	}
	p := auth.PrincipalOf(r)
	var body struct {
		DeviceID    string   `json:"deviceId"`
		Handle      string   `json:"handle"`
		PublicKey   string   `json:"publicKey"`
		Kinds       []string `json:"kinds"`
		StartHandle *string  `json:"startHandle"`
		// the push-to-start handle of the workspace agent's card (D241)
		AgentStartHandle *string `json:"agentStartHandle"`
		Exchange         string  `json:"exchange"`
	}
	if decode(r, &body) != nil {
		fail(w, http.StatusBadRequest, "need {deviceId, handle, publicKey, kinds?}")
		return
	}
	switch {
	case !deviceIDRe.MatchString(body.DeviceID):
		fail(w, http.StatusBadRequest, "deviceId: 1–128 of A–Z a–z 0–9 . _ : -")
		return
	case !handleRe.MatchString(body.Handle):
		fail(w, http.StatusBadRequest, "handle: the relay's handle (base64url)")
		return
	case len(body.Kinds) > 32:
		fail(w, http.StatusBadRequest, "kinds: at most 32")
		return
	case body.StartHandle != nil && *body.StartHandle != "" && (!handleRe.MatchString(*body.StartHandle) || *body.StartHandle == body.Handle):
		fail(w, http.StatusBadRequest, "startHandle: the relay's Live Activity handle for the push-to-start token")
		return
	case body.AgentStartHandle != nil && *body.AgentStartHandle != "" && (!handleRe.MatchString(*body.AgentStartHandle) ||
		*body.AgentStartHandle == body.Handle || body.StartHandle != nil && *body.AgentStartHandle == *body.StartHandle):
		fail(w, http.StatusBadRequest, "agentStartHandle: the relay's Live Activity handle for the workspace agent card's push-to-start token")
		return
	}
	pub, err := ParsePublicKey(body.PublicKey)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	var kinds []string
	for _, k := range body.Kinds {
		if !kindRe.MatchString(k) {
			fail(w, http.StatusBadRequest, fmt.Sprintf("kinds: %q is not a kind (agent, agent.permission, agent.question, agent.turn, tile, tile.<kind>)", k))
			return
		}
		if !slices.Contains(kinds, k) {
			kinds = append(kinds, k)
		}
	}
	session := p.Gen // a login's registration ends with it
	if p.Via == "device" {
		if p.DeviceID == "" || body.DeviceID != p.DeviceID {
			fail(w, http.StatusForbidden, fmt.Sprintf("a device session registers under its own device id (%q): that is the id removing the device drops", p.DeviceID))
			return
		}
		session = "" // the enrolled device's own: it goes with the device
	} else if session == "" {
		fail(w, http.StatusForbidden, "this sign-in can't hold a push registration (no login to bind it to)")
		return
	}
	// every registration is a relay post per notification, and a new handle
	// re-arms one the relay refused: bounded per person
	if ok, wait := s.reg.allow(user); !ok {
		tooMany(w, wait, "too many push registrations; try later")
		return
	}
	var enc string
	var next *Secret
	if body.Exchange != "" {
		if enc, next, err = exchange(body.Exchange); err != nil {
			fail(w, http.StatusBadRequest, "exchange: an X-Wing public key (ML-KEM-768 and X25519), 1216 bytes, base64url")
			return
		}
	}
	d, err := s.st.upsert(Device{User: user, DeviceID: body.DeviceID, Session: session, Handle: body.Handle,
		PublicKey: b64.EncodeToString(pub), Kinds: kinds, NextSecret: next}, s.o.Now().Unix(), body.StartHandle, body.AgentStartHandle)
	if errors.Is(err, errDeviceBound) {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "could not store the registration: "+err.Error())
		return
	}
	out := map[string]any{"device": view(d, s.currentEpoch()), "workspace": s.Workspace(), "enabled": s.Enabled()}
	if enc != "" {
		out["exchange"] = enc
	}
	server.WriteJSON(w, http.StatusOK, out)
}

// APIList is GET /devices/push?secrets=: the caller's registrations. The app
// looks at every launch and says with it which secrets it holds (by id,
// comma-separated); that decides what its own registration's pushes are
// sealed with (Device.holds).
func (s *Service) APIList(w http.ResponseWriter, r *http.Request) {
	user, ok := s.human(w, r)
	if !ok {
		return
	}
	// What a registration is sealed with changes on the word of its own
	// login alone, with no other trace: so each change is in the log, and
	// one that leaves the X25519 key alone is a warning (the phone was
	// restored, an older app was put back, or somebody else has its session).
	for _, d := range s.st.phoneHolds(user, auth.PrincipalOf(r), strings.Split(r.URL.Query().Get("secrets"), ",")) {
		if d.Secret != nil {
			s.o.Log.Info("push: a phone's notifications are sealed with another secret", "user", d.User, "device", d.DeviceID, "secret", d.Secret.ID)
		} else {
			s.o.Log.Warn("push: a phone doesn't name the secret its notifications were sealed with; they are sealed to its X25519 key alone until it makes another",
				"user", d.User, "device", d.DeviceID)
		}
	}
	out := []deviceView{}
	e := s.currentEpoch()
	for _, d := range s.devices(user) {
		out = append(out, view(d, e))
	}
	server.WriteJSON(w, http.StatusOK, map[string]any{"workspace": s.Workspace(), "enabled": s.Enabled(), "devices": out,
		"features": s.features()})
}

// Features are what this xbind's push plane does beyond push.md's first
// version, for the app to feature-detect (GET /devices/push): the
// workspace agent's notifications, their actions' rule, its Live Activity
// (D241), the secret pushes are sealed with (exchange.go) — and "inbox/1"
// (inbox.Feature) while the notification inbox is up (D347).
var Features = []string{"agent-push/1", "agent-actions/1", "agent-activity/1", "push-secret/1"}

// APIUnregister is DELETE /devices/push/{deviceId}.
func (s *Service) APIUnregister(w http.ResponseWriter, r *http.Request) {
	user, ok := s.human(w, r)
	if !ok {
		return
	}
	if !s.st.remove(user, r.PathValue("deviceId")) {
		fail(w, http.StatusNotFound, "no push registration for that device")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// APIPrefs is GET /push/prefs: the muted tiles — with the inbox (D347),
// the tiles the person capped quiet or off there.
func (s *Service) APIPrefs(w http.ResponseWriter, r *http.Request) {
	user, ok := s.human(w, r)
	if !ok {
		return
	}
	if s.o.Inbox != nil {
		if muted, err := s.o.Inbox.MutedTiles(user); err == nil {
			server.WriteJSON(w, http.StatusOK, Prefs{MutedTiles: muted})
			return
		}
	}
	server.WriteJSON(w, http.StatusOK, s.st.prefs(user))
}

// APISetPrefs is PUT /push/prefs {mutedTiles}: replaces the caller's
// preferences.
func (s *Service) APISetPrefs(w http.ResponseWriter, r *http.Request) {
	user, ok := s.human(w, r)
	if !ok {
		return
	}
	var p Prefs
	if decode(r, &p) != nil || len(p.MutedTiles) > 1000 {
		fail(w, http.StatusBadRequest, "need {mutedTiles: [tile path, …]} (at most 1000)")
		return
	}
	var clean []string
	for _, t := range p.MutedTiles {
		t = strings.Trim(t, "/")
		if t == "" || len(t) > 256 || strings.ContainsAny(t, "\x00\n\r") {
			fail(w, http.StatusBadRequest, fmt.Sprintf("mutedTiles: %q is not a tile path", t))
			return
		}
		if !slices.Contains(clean, t) {
			clean = append(clean, t)
		}
	}
	slices.Sort(clean)
	if s.o.Inbox != nil { // a muted tile is one capped quiet (D347): the inbox writes push.json too
		if _, err := s.o.Inbox.SetMutedTiles(user, clean); err != nil {
			fail(w, http.StatusInternalServerError, err.Error())
			return
		}
		muted, _ := s.o.Inbox.MutedTiles(user)
		server.WriteJSON(w, http.StatusOK, Prefs{MutedTiles: muted})
		return
	}
	if err := s.st.setPrefs(user, Prefs{MutedTiles: clean}); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	server.WriteJSON(w, http.StatusOK, s.st.prefs(user))
}

// notifier resolves who may call POST /notify: a tile's backend (instance
// token) notifies any reader of the tile; its frontend (frame token) or a
// shell in it (terminal token) acts for the person using it and may notify
// only them — else any reader could send pushes "from the tile" to anyone.
// A person's partition of a partitioned tile acts for its person, so its
// backend notifies only them too (plans/partitions/06 §8, PD-27); the
// global instance keeps the backend's rule. self is that person ("" for a
// backend).
func notifier(p auth.Principal) (tile, self string, ok bool) {
	if p.Component == "" {
		return "", "", false
	}
	switch {
	case p.Via == "instance":
		if id, isUser := p.Partition.User(); isUser {
			return p.Component, id, true
		}
		return p.Component, "", true
	case p.UserID != "":
		return p.Component, p.UserID, true
	case p.Via == "frame" || p.Via == "terminal":
		return p.Component, OwnerUser, true // the bootstrap owner's (or the tile's own) token
	}
	return "", "", false
}

// APINotify is POST /notify {user, title, body?, link?, kind?, collapseId?,
// level?, group?, expires?, needs?, actions?, picture?, person?} for tile backends: a notification to a
// person who can read the calling tile — their inbox row (D347) and a push.
// A tile's frontend may notify only the person using it.
func (s *Service) APINotify(w http.ResponseWriter, r *http.Request) { s.notify(w, r, nil) }

// notify is POST /notify; h holds the notifications of a deployment that
// isn't its tile's primary (held.go), nil holds none.
func (s *Service) notify(w http.ResponseWriter, r *http.Request, h *Holder) {
	p := auth.PrincipalOf(r)
	tile, self, ok := notifier(p)
	if !ok {
		fail(w, http.StatusForbidden, "notify is called by a tile's backend: the notification names the tile it comes from")
		return
	}
	var body struct {
		User       string `json:"user"`
		Title      string `json:"title"`
		Body       string `json:"body"`
		Link       string `json:"link"`
		Kind       string `json:"kind"`
		CollapseID string `json:"collapseId"`
		notifyFields
		Actions []notifyAction `json:"actions"`
	}
	if over, err := decodeNotify(r, &body); over {
		fail(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("the body is over %d MB: a picture is at most %d KB", maxNotifyBody>>20, picture.SmallBytes>>10))
		return
	} else if err != nil {
		fail(w, http.StatusBadRequest, "need {user, title, body?, link?, kind?, collapseId?, level?, group?, expires?, needs?, actions?, picture?, person?}")
		return
	}
	user := strings.TrimPrefix(strings.TrimSpace(body.User), "user:")
	if user == "" {
		user = self // a caller that notifies one person needn't name them
	}
	title := strings.TrimSpace(body.Title)
	link, linkOK := tileLink(body.Link)
	lvl, grp, exp, fieldErr := body.notifyFields.parse(s.o.Now())
	buttons, actionErr := parseActions(body.Actions, tile, s.o.Acts.known)
	switch {
	case fieldErr != "":
		fail(w, http.StatusBadRequest, fieldErr)
		return
	case actionErr != "":
		fail(w, http.StatusBadRequest, actionErr)
		return
	case user == "" || len(user) > 64:
		fail(w, http.StatusBadRequest, "user: the id of the person to notify")
		return
	case title == "":
		fail(w, http.StatusBadRequest, "title: required")
		return
	case !linkOK:
		fail(w, http.StatusBadRequest, "link: relative to the tile (#fragment, ?query or a path inside it)")
		return
	case body.Kind != "" && !tileKindRe.MatchString(body.Kind):
		fail(w, http.StatusBadRequest, "kind: 1–32 of a–z 0–9 -")
		return
	case body.CollapseID != "" && !collapseRe.MatchString(body.CollapseID):
		fail(w, http.StatusBadRequest, "collapseId: 1–64 of A–Z a–z 0–9 . _ : -")
		return
	case self != "" && user != self && p.Partition.IsUser() && p.Via == "instance":
		fail(w, http.StatusForbidden, "a person's partition notifies only its person ("+self+"); notify others from the tile's global instance")
		return
	case self != "" && user != self:
		fail(w, http.StatusForbidden, "a tile's frontend can notify only the person using it; notify others from the tile's backend")
		return
	}
	// a deployment that isn't the tile's primary never pushes (D127h)
	if dep, err := h.held(p, tile); err != nil {
		writeHeldErr(w, err)
		return
	} else if dep != "" {
		h.hold(tile, dep, user, title)
		server.WriteJSON(w, http.StatusAccepted, map[string]any{"ok": true, "suppressed": true})
		return
	}
	var res inbox.Result
	better := ""   // how it could be better, for the tile's author (hintOf)
	floodWhy := "" // the caller's words when the flood bound stored it quiet (flood.go)
	accepted := func() {
		out := map[string]any{"ok": true}
		if res.Stored { // the row; told only what this tile's own budget and the person's cap for it made of it
			out["id"], out["level"] = res.ID, res.Told
			if res.ToldLimited {
				out["limited"] = true
			}
			if floodWhy != "" && res.Told == inbox.Quiet && lvl != inbox.Quiet {
				out["why"] = floodWhy
			}
		}
		if better != "" && res.Stored {
			out["hint"] = better
			s.hints.put(tile, better)
		}
		server.WriteJSON(w, http.StatusAccepted, out)
	}
	// muted, without an inbox: nothing is sent and nothing is charged (with
	// one, a muted tile's notification is a quiet row: below)
	if s.o.Inbox == nil && s.st.muted(user, tile) {
		s.trailMuted(user, noteKind(body.Kind), tile) // no row to say it on: the person's log does
		accepted()
		return
	}
	// the tile's budget next: refused calls spend it too, so a tile cannot
	// probe who reads it without bound. A frontend or terminal (which
	// notifies only its own person) has a bucket per tile and person: a
	// reader holding the tile's frame token can't spend the backend's. Past
	// it, a bounded number more are stored quiet, never pushed (flood.go).
	budget := tile
	if self != "" {
		budget = tile + "\x00" + self
	}
	ok, over, wait := s.floodAdmit(budget, s.o.Inbox != nil && !auth.HoldsDelegation(tile))
	if !ok {
		tooMany(w, wait, s.floodRefusal())
		return
	}
	if !s.o.CanRead(user, tile) {
		fail(w, http.StatusForbidden, "that user cannot read this tile")
		return
	}
	// the person's own workspace agent: xbind's words, its own kinds (agent.go)
	if s.notifyHolder(w, p, tile, user, body.Kind, body.Body, link) {
		return
	}
	n := note{user: user, tile: tile, kind: noteKind(body.Kind), title: title, body: body.Body, link: "c/" + tile + "/" + link}
	// a tile agent session's notify_user, through the door (door.go): it
	// opens the session and joins its group — the person and the rest were
	// judged above as its terminal's own POST /notify
	door, isDoor := doorOf(r, p, tile)
	if isDoor {
		n.link, grp = "agent/"+door.session, s.sessionGroup(door.session, tile)
		buttons = nil // an agent's words; what a button does is the tile's to offer
	}
	if body.CollapseID != "" {
		n.collapse = "tile:" + tile + ":" + body.CollapseID
	}
	// its picture before its row: what can't be used is left out and said,
	// and never costs the notification (picture.go)
	var pic *inbox.Picture
	person := ""
	if !isDoor {
		why := ""
		if !over {
			pic, why = s.takePicture(r.Context(), p, tile, body.notifyFields)
		}
		person = body.notifyFields.personName()
		better = hintOf(lvl, body.Needs, link, body.CollapseID, len(buttons), why)
	}
	// the row first (D347): kept whether push is on or not; the person's
	// cap for the tile (a mute is quiet) and the sender's own quiet decide
	// whether it is pushed — nothing else changes what a phone gets. It is
	// born with its push trail (D391, trail.go): what the push would be
	// (the gate), or why it isn't pushed; the caller is told none of it
	flood := ""
	if over {
		flood, floodWhy = s.floodWords(tileBase(tile))
	}
	gate, quietWhy := s.gate(user, n.kind), ""
	if isDoor && door.held {
		quietWhy = inbox.WhyBudget // the door's own budget made it quiet
	}
	res, n.row, _ = s.addRow(inbox.Note{User: user, Sender: inbox.SenderTile, Tile: tile, Group: grp, Ref: body.CollapseID,
		Kind: n.kind, Title: title, Body: body.Body, Link: n.link, Level: lvl, Needs: body.Needs, Expires: exp,
		SourceTitle: tileBase(tile), Flood: flood, Push: &gate, QuietWhy: quietWhy,
		Picture: pic, Person: person, Actions: buttons, TileIs: s.o.Acts.tileIs(tile, len(buttons) > 0)})
	if isDoor && s.reached(res, lvl) {
		s.told.mark(door.session) // its turn's end raises no "Agent finished" (turntold.go)
	}
	held := ""
	switch {
	case over:
		held = inbox.WhyBudget
	case !res.Push && lvl == inbox.Quiet && quietWhy != "":
		held = quietWhy
	case !res.Push, s.o.Inbox != nil && !res.Stored && s.muted(user, tile):
		held = inbox.WhyMuted
	}
	if res.Off { // the person turned the tile off: no row, the log says it
		s.trailMuted(user, n.kind, tile)
		accepted()
		return
	}
	s.pushRow(n, tile, res, gate, held)
	accepted()
}

// noteKind is a tile notification's kind: tile, or tile.<kind> when the tile
// names one.
func noteKind(k string) string {
	if k == "" {
		return KindTile
	}
	return KindTile + "." + k
}

// tileLink validates a link relative to the tile: a fragment, a query, or
// a path inside it — never a scheme, an absolute path or a way out. Path
// segments are checked percent-decoded: a URL parser resolves %2e%2e as
// "..", so "%2e%2e/%2e%2e/login" would leave the tile.
func tileLink(l string) (string, bool) {
	if l == "" {
		return "", true
	}
	if len(l) > 400 || strings.HasPrefix(l, "/") {
		return "", false
	}
	for _, c := range l {
		if c < 0x20 || c == 0x7f || c == '\\' || c == ' ' {
			return "", false
		}
	}
	head := l
	if i := strings.IndexAny(l, "/?#"); i >= 0 {
		head = l[:i]
	}
	if strings.Contains(head, ":") {
		return "", false
	}
	p := l
	if i := strings.IndexAny(l, "?#"); i >= 0 {
		p = l[:i]
	}
	for _, seg := range strings.Split(p, "/") {
		dec, err := url.PathUnescape(seg)
		if err != nil || dec == ".." || dec == "." || strings.ContainsAny(dec, "/\\") {
			return "", false
		}
	}
	return l, true
}
