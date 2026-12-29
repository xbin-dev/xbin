package server

import (
	"fmt"
	"log/slog"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/inbox"
	"github.com/xbin-dev/xbin/internal/term"
)

// delegatepush.go — the workspace agent's notifications (D241;
// plans/wsagent/ios-stage2.md §3). One notification a thing that waits for
// the person — a request, a change set — in xbind's words, never the
// agent's; the same thing's notifications collapse; and when the thing no
// longer waits (decided anywhere, withdrawn, expired) they are taken back.
//
// It follows delegateEvent: every op that names a request or a set is read
// again here, so whatever made the change — the person's decision on the
// web or in the app, the agent's withdrawal, a switch that withdraws
// everything — clears what stood for it. A request waits out a grace
// (delegatePushGrace) first: one decided at once, at a desk, raises
// nothing. Past the person's budget (delegatePushBurst, then one a
// delegatePushRefill) single notifications stop and one summary goes out
// when the budget allows. In memory: after a restart the app's own sweep
// (on foreground and background refresh) takes back what is stale.
//
// What the agent filed in the middle of its turn, to be announced (D383;
// delegation/announce.go), gets its inbox row as any other, but its push
// waits — owed — until the agent announces it at its turn's end (POST
// /delegate/announce), the agent stops (paused, held, switched off: it can
// no longer say so), or the bound passes and xbind announces it itself.
// Then the push goes as it would have at filing: after the grace, if the
// thing still waits. Withdrawn, replaced or decided meanwhile: nothing.

// AgentPush is one notification about a person's workspace agent. Agent is
// the sealed payload's `agent` member (native/spec/push.md §2): the
// request's or set's fields the app draws the notification and its actions
// from; the push plane adds its version and the person's badge.
type AgentPush struct {
	Kind, Title, Body, Link, Collapse string
	Agent                             map[string]any
	Priority                          int
	// Row is the thing's inbox row (D347): its id, level, group and the
	// badge ride the payload. nil: none.
	Row *inbox.Result
}

// AgentTrails keep the push trail of the workspace agent's rows (D391;
// the push plane's, internal/push trail.go): Born is the trail a row is
// born with — its gate, or held until the agent's turn ends (turn) — and
// Held says what became of a notification held back or dropped here
// (why: turn, budget, resolved). Either nil: none kept.
type AgentTrails struct {
	Born func(user, kind string, turn bool) *inbox.Push
	Held func(user string, row *inbox.Result, kind, why string)
}

// trailHeld tells the push plane what became of the notification of row
// (none: nothing to say it on).
func (s *Server) trailHeld(user string, row *inbox.Result, kind, why string) {
	if s.AgentTrail.Held != nil && row != nil && row.Stored {
		s.AgentTrail.Held(user, row, kind, why)
	}
}

// viaNotification is the only `via` a decision may name: the person made
// it from a notification's action on their device.
const viaNotification = "notification"

const (
	delegatePushGrace  = 3 * time.Second
	delegatePushBurst  = 12
	delegatePushRefill = time.Minute // one more notification
)

// The collapse ids (the relay and APNs see a hash of each).
const (
	collapseRequest = "agent-approval:"
	collapseSet     = "agent-changeset:"
	collapseSummary = "agent-approval" // the one summary past the budget
)

type delegatePushes struct {
	mu      sync.Mutex
	grace   time.Duration         // tests: < 0 sends at once
	pushed  map[string]bool       // user\x00collapse → its notification went out and stands
	held    map[string]dpushTimer // user\x00collapse → waiting out the grace
	expire  map[string]dpushTimer // user\x00collapse → read again when it expires
	budget  map[string]*actBucket // user → notifications left
	summary map[string]dpushTimer // user → a summary waits for the budget
	// later: user\x00collapse → filed to be announced (D383), its bound's
	// timer: while it is armed the thing's push is held. owed: the push
	// that waits for the announcement, its row written.
	later   map[string]dpushTimer
	owed    map[string]owedPush
	sending map[string]bool // user\x00collapse → its push is being sent now
	// tests: a clock they drive — now, and timers that fire when it
	// passes them (nil: the wall clock, time.AfterFunc)
	clock   func() time.Time
	afterFn func(time.Duration, func()) dpushTimer
}

// dpushTimer is a timer the push plane armed: time.AfterFunc's, or the
// clock a test drives.
type dpushTimer interface{ Stop() bool }

// owedPush is a push held for its announcement (D383): the thing's inbox
// row as it was written, and whether the person's settings let it push.
type owedPush struct {
	row  *inbox.Result
	push bool
	kind string
}

func (d *delegatePushes) init() {
	if d.pushed == nil {
		d.pushed, d.held, d.expire = map[string]bool{}, map[string]dpushTimer{}, map[string]dpushTimer{}
		d.budget, d.summary = map[string]*actBucket{}, map[string]dpushTimer{}
		d.later, d.owed, d.sending = map[string]dpushTimer{}, map[string]owedPush{}, map[string]bool{}
	}
}

func (d *delegatePushes) now() time.Time {
	if d.clock != nil {
		return d.clock()
	}
	return time.Now()
}

func (d *delegatePushes) after(dur time.Duration, f func()) dpushTimer {
	if d.afterFn != nil {
		return d.afterFn(dur, f)
	}
	return time.AfterFunc(dur, f)
}

func pushKey(user, collapse string) string { return user + "\x00" + collapse }

// collapseOf is the collapse id of what op ("request" | "changeset") id is.
func collapseOf(op, id string) string {
	if op == "changeset" {
		return collapseSet + id
	}
	return collapseRequest + id
}

// delegatePushFollow reads again what op names for user and brings their
// notifications in line: one that waits is pushed (after the grace), one
// that doesn't any more is taken back. The Live Activity follows too.
func (s *Server) delegatePushFollow(user, op, id string) {
	if user == "" {
		return
	}
	if s.AgentChanged != nil {
		s.AgentChanged(user)
	}
	if s.AgentPush == nil && s.Inbox == nil || s.Delegation == nil {
		return
	}
	switch {
	case op == "request" && id != "":
		key := collapseRequest + id
		if r, found := s.Delegation.Request(user, id); found && r.State == delegation.Pending {
			s.dpushLater(user, op, id, r.AnnounceBy)
			s.dpushArm(user, key, func() { s.dpushSendRequest(user, id) })
			return
		}
		s.dpushClear(user, []string{key})
	case op == "changeset" && id != "":
		key := collapseSet + id
		if cs, found := s.Delegation.ChangeSet(user, id); found && cs.Open() {
			s.dpushLater(user, op, id, cs.AnnounceBy)
			s.dpushArm(user, key, func() { s.dpushSendSet(user, id) })
			return
		}
		s.dpushClear(user, []string{key})
	case op == "request", op == "changeset", op == "state":
		if op == "state" {
			s.dpushStopped(user) // paused, held, switched off: what waited to be announced is, now
		}
		s.dpushSweep(user) // many at once (a switch withdrew everything)
	}
}

// dpushLater holds the push of what op id names while it waits to be
// announced (D383): by is when xbind announces it itself (zero: it isn't
// marked — nothing is held). It arms the bound once; a mark whose time
// already passed (xbind was down) is announced now.
func (s *Server) dpushLater(user, op, id string, by time.Time) {
	if by.IsZero() {
		return
	}
	d := &s.dpush
	k := pushKey(user, collapseOf(op, id))
	d.mu.Lock()
	d.init()
	if d.later[k] != nil {
		d.mu.Unlock()
		return
	}
	left := by.Sub(d.now())
	if left <= 0 {
		d.mu.Unlock()
		s.dpushUnmark(user, op, id) // nothing held: the caller's arm sends it after the grace
		return
	}
	var t dpushTimer
	t = d.after(left, func() { // the bound: nobody announced it, so xbind does
		d.mu.Lock()
		if d.later[k] == t {
			delete(d.later, k)
		}
		d.mu.Unlock()
		s.dpushUnmark(user, op, id)
		s.delegatePushFollow(user, op, id)
	})
	d.later[k] = t
	d.mu.Unlock()
}

// dpushUnmark clears op id's announce mark in the store, as xbind's own
// announcement (the bound passed, or the agent stopped).
func (s *Server) dpushUnmark(user, op, id string) {
	reqs, sets := []string{id}, []string(nil)
	if op == "changeset" {
		reqs, sets = nil, reqs
	}
	if _, _, _, err := s.Delegation.Announce(user, reqs, sets, delegation.Anyone); err != nil {
		slog.Warn("delegation: what waited to be announced can't be marked announced", "user", user, "id", id, "err", err)
	}
}

// dpushAnnounced: op id was announced (its mark cleared in the store) —
// what held its push goes, and its notification follows as it would have
// at filing.
func (s *Server) dpushAnnounced(user, op, id string) {
	d := &s.dpush
	k := pushKey(user, collapseOf(op, id))
	d.mu.Lock()
	d.init()
	if t := d.later[k]; t != nil {
		t.Stop()
		delete(d.later, k)
	}
	d.mu.Unlock()
	s.delegatePushFollow(user, op, id)
}

// dpushStopped: when the person's agent may not act now — paused, held,
// workspace agents off — its turn has ended, and the gate refuses it the
// announcement: xbind announces what it filed to be announced, now.
func (s *Server) dpushStopped(user string) {
	if refusal, _ := s.decideRefusal(user, ""); refusal == "" {
		return
	}
	d := &s.dpush
	d.mu.Lock()
	d.init()
	var keys []string
	prefix := user + "\x00"
	for k := range d.later {
		if strings.HasPrefix(k, prefix) {
			keys = append(keys, strings.TrimPrefix(k, prefix))
		}
	}
	d.mu.Unlock()
	slices.Sort(keys)
	for _, key := range keys {
		op, id := "request", strings.TrimPrefix(key, collapseRequest)
		if strings.HasPrefix(key, collapseSet) {
			op, id = "changeset", strings.TrimPrefix(key, collapseSet)
		}
		s.dpushUnmark(user, op, id)
		s.dpushAnnounced(user, op, id)
	}
}

// dpushRecall brings back the hold of a thing marked to be announced that
// this xbind keeps no timer for — filed before it restarted (D383): a read
// of the person's list, or of the request by its agent, re-arms its bound
// (or announces it, when that passed). Nothing is walked: only what the
// read holds.
func (s *Server) dpushRecall(user, op, id string, by time.Time, waits bool) {
	if by.IsZero() || !waits || s.AgentPush == nil && s.Inbox == nil {
		return
	}
	d := &s.dpush
	d.mu.Lock()
	d.init()
	armed := d.later[pushKey(user, collapseOf(op, id))] != nil
	d.mu.Unlock()
	if !armed {
		s.delegatePushFollow(user, op, id)
	}
}

// dpushArm holds a notification for key the grace, then sends it unless
// one stands or is held already.
func (s *Server) dpushArm(user, key string, send func()) {
	d := &s.dpush
	d.mu.Lock()
	d.init()
	k := pushKey(user, key)
	if d.pushed[k] || d.held[k] != nil {
		d.mu.Unlock()
		return
	}
	grace := d.grace
	if grace == 0 {
		grace = delegatePushGrace
	}
	if grace < 0 {
		d.mu.Unlock()
		send()
		return
	}
	d.held[k] = d.after(grace, func() {
		d.mu.Lock()
		delete(d.held, k)
		d.mu.Unlock()
		send()
	})
	d.mu.Unlock()
}

func (s *Server) dpushSendRequest(user, id string) {
	r, found := s.Delegation.Request(user, id)
	if !found || r.State != delegation.Pending {
		return
	}
	s.dpushDeliver(user, s.requestPush(r), r.Expires, func() { s.delegatePushFollow(user, "request", id) })
}

func (s *Server) dpushSendSet(user, id string) {
	cs, found := s.Delegation.ChangeSet(user, id)
	if !found || !cs.Open() {
		return
	}
	s.dpushDeliver(user, s.setPush(cs), cs.Expires, func() { s.delegatePushFollow(user, "changeset", id) })
}

// dpushDeliver writes n's inbox row and sends n — or, while the thing waits
// to be announced (D383), keeps the push owed: the row is there at once
// (the person's lists and counts don't wait for the agent's turn), the
// notification on their device does. An owed push goes on the next
// delivery after the announcement, with the row's counts as they are then.
func (s *Server) dpushDeliver(user string, n AgentPush, expires time.Time, onExpire func()) {
	d := &s.dpush
	k := pushKey(user, n.Collapse)
	d.mu.Lock()
	d.init()
	o, owed := d.owed[k]
	delete(d.owed, k)
	turn := d.later[k] != nil // its row is born held for the agent's turn (D383)
	d.mu.Unlock()
	push := o.push
	if owed {
		n.Row = o.row
		if n.Row != nil && s.Inbox != nil {
			row := *n.Row
			if c, err := s.Inbox.Counts(user); err == nil {
				row.Counts = c // the badge as it is now, not when the row was written
			}
			n.Row = &row
		}
	} else {
		push = s.dpushRow(user, &n, expires, turn)
	}
	d.mu.Lock()
	if d.later[k] != nil { // its agent's turn still runs: the push waits for its end
		d.owed[k] = owedPush{row: n.Row, push: push, kind: n.Kind}
		d.mu.Unlock()
		if push && (owed || !turn) { // a row not born held says so now (D391)
			s.trailHeld(user, n.Row, n.Kind, inbox.WhyTurn)
		}
		return
	}
	if !push || d.pushed[k] || d.sending[k] { // (a delivery that raced another — an announcement in the filing's grace: one notification)
		d.mu.Unlock()
		return
	}
	d.sending[k] = true
	d.mu.Unlock()
	s.dpushSend(user, n, expires, onExpire)
	d.mu.Lock()
	delete(d.sending, k)
	d.mu.Unlock()
}

// dpushRow writes the thing's inbox row (D347) — every thing that waits
// gets one, whatever the push budget — unless one stands for it already
// (the thing read again by a later op), or did until its person put it away.
// push false: nothing more to do.
func (s *Server) dpushRow(user string, n *AgentPush, expires time.Time, turn bool) (push bool) {
	if s.Inbox == nil {
		return s.AgentPush != nil
	}
	switch st := s.Inbox.StateOf(user, inbox.SenderWSAgent, "", n.Collapse); {
	case st == inbox.Dismissed:
		return false // they put it away: the same thing isn't told again
	case st.Live():
		return s.AgentPush != nil
	}
	var gate *inbox.Push // born with its push trail: its gate, or held for its agent's turn (D391)
	if s.AgentTrail.Born != nil {
		gate = s.AgentTrail.Born(user, n.Kind, turn)
	}
	res, err := s.Inbox.Add(inbox.Note{User: user, Sender: inbox.SenderWSAgent, Group: inbox.WSAgentGroup(), Ref: n.Collapse,
		Kind: n.Kind, Title: n.Title, Body: n.Body, Link: n.Link, Level: inbox.Important, Needs: true, Expires: expires, // it waits for them: it stands until they decide, or it expires
		Push: gate})
	if err == nil && res.Stored {
		n.Row = &res
	}
	return s.AgentPush != nil && (err != nil || res.Push)
}

// dpushSend sends n within the person's budget (past it: the summary,
// later), and reads the thing again when it expires.
func (s *Server) dpushSend(user string, n AgentPush, expires time.Time, onExpire func()) {
	if s.AgentPush == nil {
		return
	}
	if !s.dpushBudget(user, false) {
		s.trailHeld(user, n.Row, n.Kind, inbox.WhyBudget) // one summary goes later
		s.dpushSummaryLater(user)
		return
	}
	n.Agent["badge"] = s.agentBadge(user)
	sent, limited := s.AgentPush(user, n)
	switch {
	case limited:
		s.dpushSummaryLater(user)
		return
	case !sent:
		return // nobody to tell: nothing stands to take back
	}
	s.dpushBudget(user, true)
	d := &s.dpush
	d.mu.Lock()
	k := pushKey(user, n.Collapse)
	d.pushed[k] = true
	if t := d.expire[k]; t != nil {
		t.Stop()
	}
	if left := expires.Sub(d.now()) + time.Second; left > 0 && left < 8*24*time.Hour {
		d.expire[k] = d.after(left, onExpire)
	}
	d.mu.Unlock()
}

// dpushBudget reports whether user may get one more notification now;
// take spends it.
func (s *Server) dpushBudget(user string, take bool) bool {
	d := &s.dpush
	d.mu.Lock()
	defer d.mu.Unlock()
	d.init()
	now := time.Now()
	b := d.budget[user]
	if b == nil {
		b = &actBucket{tokens: delegatePushBurst, at: now}
		d.budget[user] = b
	}
	b.tokens = min(float64(delegatePushBurst), b.tokens+float64(now.Sub(b.at))/float64(delegatePushRefill))
	b.at = now
	if b.tokens < 1 {
		return false
	}
	if take {
		b.tokens--
	}
	return true
}

// dpushSummaryLater sends one "N things wait" once the budget allows —
// never more than one at a time.
func (s *Server) dpushSummaryLater(user string) {
	d := &s.dpush
	d.mu.Lock()
	defer d.mu.Unlock()
	d.init()
	if d.summary[user] != nil {
		return
	}
	d.summary[user] = d.after(delegatePushRefill, func() {
		d.mu.Lock()
		delete(d.summary, user)
		d.mu.Unlock()
		s.dpushSummary(user)
	})
}

func (s *Server) dpushSummary(user string) {
	n := s.agentWaiting(user)
	if n == 0 {
		return
	}
	if !s.dpushBudget(user, false) {
		s.dpushSummaryLater(user)
		return
	}
	push := AgentPush{Kind: "agent.approval", Title: "Your workspace agent waits for you",
		Body: fmt.Sprintf("%d things wait for you. Open your agent to see each.", n),
		Link: "xbin/agent#needs", Collapse: collapseSummary, Agent: map[string]any{"summary": map[string]any{"waiting": n}}, Priority: 10}
	s.dpushSend(user, push, time.Now().Add(24*time.Hour), func() { s.delegatePushFollow(user, "state", "") })
}

// dpushClear takes back the notifications of keys that stand (a held one
// just doesn't go), and resolves their inbox rows.
func (s *Server) dpushClear(user string, keys []string) {
	if s.Inbox != nil {
		var refs []string
		for _, k := range keys {
			if k != collapseSummary {
				refs = append(refs, k)
			}
		}
		if _, err := s.Inbox.Resolve(user, inbox.SenderWSAgent, "", refs, inbox.Resolved); err != nil {
			slog.Warn("inbox: the workspace agent's rows that no longer wait", "user", user, "err", err)
		}
	}
	d := &s.dpush
	d.mu.Lock()
	d.init()
	var gone []string
	var never []owedPush // held for the agent's turn, and it no longer waits: never sent
	for _, key := range keys {
		k := pushKey(user, key)
		if t := d.held[k]; t != nil {
			t.Stop()
			delete(d.held, k)
		}
		if t := d.expire[k]; t != nil {
			t.Stop()
			delete(d.expire, k)
		}
		if t := d.later[k]; t != nil { // (D383) it no longer waits: nothing to announce
			t.Stop()
			delete(d.later, k)
		}
		if o, ok := d.owed[k]; ok && o.push {
			never = append(never, o)
		}
		delete(d.owed, k)
		if d.pushed[k] {
			delete(d.pushed, k)
			gone = append(gone, key)
		}
	}
	d.mu.Unlock()
	for _, o := range never {
		s.trailHeld(user, o.row, o.kind, inbox.WhyResolved)
	}
	if len(gone) > 0 && s.AgentClear != nil {
		s.AgentClear(user, gone, s.agentBadge(user))
	}
}

// dpushSweep reads again everything that stands or is held for user.
func (s *Server) dpushSweep(user string) {
	d := &s.dpush
	d.mu.Lock()
	d.init()
	var keys []string
	prefix := user + "\x00"
	for k := range d.pushed {
		if strings.HasPrefix(k, prefix) {
			keys = append(keys, strings.TrimPrefix(k, prefix))
		}
	}
	for k := range d.held {
		if strings.HasPrefix(k, prefix) {
			keys = append(keys, strings.TrimPrefix(k, prefix))
		}
	}
	for k := range d.later { // waiting to be announced (D383)
		if strings.HasPrefix(k, prefix) && !slices.Contains(keys, strings.TrimPrefix(k, prefix)) {
			keys = append(keys, strings.TrimPrefix(k, prefix))
		}
	}
	d.mu.Unlock()
	// and the rows of things nothing was pushed for (no device, past the budget)
	for _, ref := range s.Inbox.LiveRefs(user, inbox.SenderWSAgent, "") {
		if !slices.Contains(keys, ref) {
			keys = append(keys, ref)
		}
	}
	var stale []string
	for _, key := range keys {
		switch {
		case strings.HasPrefix(key, collapseRequest):
			if r, ok := s.Delegation.Request(user, strings.TrimPrefix(key, collapseRequest)); !ok || r.State != delegation.Pending {
				stale = append(stale, key)
			}
		case strings.HasPrefix(key, collapseSet):
			if cs, ok := s.Delegation.ChangeSet(user, strings.TrimPrefix(key, collapseSet)); !ok || !cs.Open() {
				stale = append(stale, key)
			}
		case key == collapseSummary:
			if s.agentWaiting(user) == 0 {
				stale = append(stale, key)
			}
		}
	}
	if len(stale) > 0 {
		s.dpushClear(user, stale)
	}
}

// shown is req as a's caller may read it: where and how the person decided
// — from a notification, on which of their devices — is theirs, never the
// agent's or its page's (review finding 7; D241).
func (a delegateActor) shown(req delegation.Request) delegation.Request {
	if !a.own {
		req.DecidedFrom, req.DecidedDevice = "", ""
	}
	return req
}

// ---- the words (xbind's; never the agent's) ----

// tileDisplay is xbind's name for a tile: its manifest's title, else the
// last part of its path.
func (s *Server) tileDisplay(tile string) string {
	if tile == "" {
		return ""
	}
	if s.Reg != nil {
		if comp, ok := s.Reg.Component(tile); ok {
			if t := comp.Manifest.DisplayTitle(); t != "" {
				return t
			}
		}
	}
	return path.Base(tile)
}

// requestPush is r's notification: the title and body xbind writes for its
// kind (an older app shows these), and the request's own fields for the
// app — the call itself only where the lock screen may offer Allow once
// (delegation.LockScreenOffer), never the agent's summary.
func (s *Server) requestPush(r delegation.Request) AgentPush {
	// the title is xbind's alone; the tile's name is its author's words, so it
	// stands in the body quoted as the tile's own (review finding 5)
	name := s.tileDisplay(r.Tile)
	quoted := quotedTileName(name, r.Tile)
	title, body := "Approval needed", ""
	switch r.Kind {
	case delegation.KindSession:
		body = "Your workspace agent wants to start a tile agent in the tile " + quoted + "."
		if n := len(r.Tiles); n > 1 {
			body = fmt.Sprintf("Your workspace agent wants to start an agent on %d tiles: %s and %d more.", n, quoted, n-1)
		}
	case delegation.KindTemplate:
		body = "Your workspace agent wants to create a tile."
	case delegation.KindWeb:
		body = "Your workspace agent wants to read a web page. Open to see the address."
	case delegation.KindMCP:
		body = "Your workspace agent wants to use a tool of the tile " + quoted + "."
	case delegation.KindEnd: // (D321) how many, never which: the names are the sheet's
		body = "Your workspace agent wants to end " + plural(len(endSessionIDs(r)), "of your open sessions", "of your open sessions") + "."
	default:
		body = "Your workspace agent wants to change something in the tile " + quoted + "."
	}
	if r.Kind != delegation.KindWeb {
		body += " Open to see exactly what."
	}
	req := map[string]any{"id": r.ID, "kind": r.Kind, "tile": r.Tile, "tileName": name, "expires": r.Expires.Unix(), "offer": ""}
	if len(r.Tiles) > 1 {
		req["tiles"] = len(r.Tiles) // how many: which, the sheet says
	}
	if ok, _ := delegation.LockScreenOffer(r); ok {
		req["offer"] = "once"
		req["method"], req["target"], req["contentType"] = r.Method, r.Target, r.ContentType
		req["body"], req["bodySize"], req["bodySha256"] = r.Body, r.BodySize, r.BodySHA256
	}
	return AgentPush{Kind: "agent.approval", Title: title, Body: body, Link: "xbin/agent#r=" + r.ID,
		Collapse: collapseRequest + r.ID, Agent: map[string]any{"request": req}, Priority: 10}
}

// setPush is cs's notification: a plan, admin changes, or another person's
// ask for an admin's changes.
func (s *Server) setPush(cs delegation.ChangeSet) AgentPush {
	n, warned := len(cs.Items), 0
	for _, it := range cs.Items {
		if len(it.Warnings) > 0 {
			warned++
		}
	}
	title := "Admin changes proposed"
	body := fmt.Sprintf("Your workspace agent proposes %s. Nothing is applied until you approve.", plural(n, "admin change", "admin changes"))
	switch {
	case cs.From != "":
		// the asker's id first and apart, the display name after it, quoted
		// and escaped (delegation.AccountWords): a display name can't pass
		// for another account's id where an admin decides on it
		who := cs.From
		if s.Auth != nil && s.Auth.Users != nil {
			if u, ok := s.Auth.Users.Get(cs.From); ok {
				who = delegation.AccountWords(cs.From, u.Name)
			}
		}
		title = who + " asks for an admin's changes"
		body = fmt.Sprintf("%s wait for an admin. Nothing is applied until an admin approves.", plural(n, "change", "changes"))
	case cs.Plan:
		title = "A plan to review"
		body = fmt.Sprintf("Your workspace agent proposes a plan of %s. Nothing is applied until you approve.", plural(n, "step", "steps"))
	}
	set := map[string]any{"id": cs.ID, "items": n, "warned": warned, "plan": cs.Plan, "asks": cs.From != "", "expires": cs.Expires.Unix()}
	danger := cs.Danger()
	if len(danger) > 0 && cs.From == "" {
		// a plan that disables or deletes a tile (D353): its words say what is
		// asked, and the app offers Review only — it is approved on the full
		// review, never from a notification
		title, body = dangerPushWords(danger)
		set["danger"] = map[bool]string{true: "delete", false: "disable"}[slices.ContainsFunc(danger, func(it delegation.ChangeItem) bool { return it.Kind == delegation.KindTileDelete })]
	}
	return AgentPush{Kind: "agent.changeset", Title: title, Body: body, Link: "xbin/agent#cs=" + cs.ID,
		Collapse: collapseSet + cs.ID, Agent: map[string]any{"changeset": set}, Priority: 10}
}

// dangerPushWords are the title and body of a plan that disables or deletes
// a tile: xbind's, naming what is asked ("wants to delete the tile apps/x —
// open to review"), a delete first.
func dangerPushWords(danger []delegation.ChangeItem) (title, body string) {
	var dels, offs []string
	for _, it := range danger {
		if it.Kind == delegation.KindTileDelete {
			dels = append(dels, delegation.TileOf(it.ChangeOp))
		} else {
			offs = append(offs, delegation.TileOf(it.ChangeOp))
		}
	}
	tiles := func(ts []string) string {
		if len(ts) == 1 {
			return "the tile " + ts[0]
		}
		if len(ts) > 3 {
			return fmt.Sprintf("the tiles %s and %d more", strings.Join(ts[:2], ", "), len(ts)-2)
		}
		return "the tiles " + strings.Join(ts[:len(ts)-1], ", ") + " and " + ts[len(ts)-1]
	}
	var asks []string
	if len(dels) > 0 {
		asks = append(asks, "delete "+tiles(dels))
	}
	if len(offs) > 0 {
		asks = append(asks, "disable "+tiles(offs))
	}
	verb := map[bool]string{true: "delete", false: "disable"}[len(dels) > 0]
	return "Danger: your agent wants to " + verb + " a tile", "Your workspace agent wants to " + strings.Join(asks, ", and to ") + " — open to review."
}

// quotedTileName is a name someone else chose — a tile's title, a person's
// name — as a notification shows it: quoted, on one line, at most 32
// characters; one that is empty, hides or reorders text, or breaks a line
// gives way to fallback's last part (the tile's path, the person's id).
func quotedTileName(name, fallback string) string {
	n := strings.TrimSpace(name)
	if n == "" || delegation.HidesText(n) || strings.ContainsAny(n, "\n\r\t\u2028\u2029\u0085") {
		n = path.Base(fallback)
	}
	if r := []rune(n); len(r) > 32 {
		n = strings.TrimSpace(string(r[:31])) + "…"
	}
	return "“" + n + "”"
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// ---- what waits, and what runs ----

// agentWaiting is what waits for user because of their agent: pending
// requests and open change sets.
func (s *Server) agentWaiting(user string) int {
	if s.Delegation == nil {
		return 0
	}
	pend, _ := s.Delegation.Requests(user, true)
	sets, _ := s.Delegation.ChangeSets(user)
	n := len(pend)
	for _, cs := range sets {
		if cs.Open() {
			n++
		}
	}
	return n
}

// agentSessions counts user's agent sessions (tile agents, coding agents):
// those that wait for them, and those their workspace agent started that
// are working.
func (s *Server) agentSessions(user string) (waiting, working int) {
	if s.Term == nil {
		return 0, 0
	}
	for _, si := range s.Term.ListFor(term.HomeKey(auth.Principal{UserID: user}), "", nil) {
		if si.Kind != term.KindAgent {
			continue
		}
		switch {
		case si.Pending > 0 || si.Questions > 0 || si.Status == "waiting_permission":
			waiting++
		case si.Origin == term.OriginAgent && (si.Status == "running" || si.Status == "starting" || si.Status == "cancelling"):
			working++
		}
	}
	return waiting, working
}

// agentBadge is the person's count for this workspace (a payload's
// `agent.badge`): what their agent waits on them for, and their agent
// sessions that wait for them.
func (s *Server) agentBadge(user string) int {
	waiting, _ := s.agentSessions(user)
	return s.agentWaiting(user) + waiting
}

// AgentPicture is what the person's workspace agent is doing, for its Live
// Activity (internal/push agentactivity.go): whether they have one that may
// act (an agent given, workspace agents on, not held), paused, what waits
// for them (the badge), and how many tile agents it started are working.
type AgentPicture struct {
	Has, Paused     bool
	Pending, Agents int
}

// AgentPictureOf reads user's picture now.
func (s *Server) AgentPictureOf(user string) AgentPicture {
	if s.Delegation == nil || user == "" {
		return AgentPicture{}
	}
	ws := s.Delegation.Workspace()
	st := s.Delegation.State(user)
	pic := AgentPicture{Has: ws.Enabled && s.personHasAgent(user), Paused: st.Paused}
	if !pic.Has {
		return pic
	}
	waiting, working := s.agentSessions(user)
	pic.Pending, pic.Agents = s.agentWaiting(user)+waiting, working
	return pic
}

// AgentBadgeOf is agentBadge for the push plane.
func (s *Server) AgentBadgeOf(user string) int { return s.agentBadge(user) }

// personHasAgent: user was given an agent on this xbind and it isn't held.
func (s *Server) personHasAgent(user string) bool {
	h := s.agentHolder()
	if h == "" || !s.userHasAgent(user, h) {
		return false
	}
	if s.AgentHeld != nil {
		if kind, _ := s.AgentHeld(); kind != "" {
			return false
		}
	}
	return true
}
