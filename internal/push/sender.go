package push

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xbin-dev/xbin/internal/inbox"
)

// job is either a note to fan out to a user's devices, one sealed
// delivery to one device (a retry carries the same envelope), or a Live
// Activity push (live, activity.go).
type job struct {
	note *note
	live *liveJob

	user, deviceID, handle string
	env                    Envelope
	collapse               string
	priority               int
	background             bool // relay type "background" (agent.clear)
	quiet                  bool // passive: after everything that isn't
	attempt                int  // deliveries tried so far
	// the notification's trail (trail.go), and the inbox.clear it is (its
	// rows are marked taken back once the relay takes it)
	trail *trailRef
	clear *clearNote
}

const maxAttempts = 5

const (
	postTimeout   = 15 * time.Second // one relay post
	maxRetryAfter = time.Hour        // the longest Retry-After a retry waits for
)

// pendingFor is the longest a push is honestly on its way while xbind runs:
// every retry's longest wait (a relay's Retry-After, at most maxRetryAfter;
// the backoff is never longer), every attempt's post, and a margin for the
// queue. A trail still pending past it was cut off by a restart (it reads
// so: inbox.Push.Shown) — about 4 h 11 min.
const pendingFor = (maxAttempts-1)*maxRetryAfter + maxAttempts*postTimeout + 10*time.Minute

// Stats are the sender's counters since boot (GET /push/config).
type Stats struct {
	Queued      int    `json:"queued"`
	Sent        int64  `json:"sent"`
	Retried     int64  `json:"retried"`
	Failed      int64  `json:"failed"`
	Dropped     int64  `json:"dropped"` // the queue was full
	Limited     int64  `json:"limited"` // over a per-user or per-session limit
	LastError   string `json:"lastError,omitempty"`
	LastErrorAt int64  `json:"lastErrorAt,omitempty"`
	Since       int64  `json:"since"` // when these counts began: xbind's start (unix s)
}

// sender posts sealed envelopes to the relay from a bounded queue: callers
// never wait (a full queue drops), failures retry with backoff. Only the
// relay's own word changes a registration: 410 (APNs says the device is
// gone) removes it; 403 handle_bound / 404 handle_unknown mark it stale
// (the app renews its handle); any other refusal — a proxy's 403, a wrong
// URL's 404 — only drops the notification.
//
// Quiet notifications have a queue of their own (low), which a worker takes
// from only when the other is empty, and one worker never: they are sent
// after everything that isn't quiet, and none waits for one.
type sender struct {
	s    *Service
	q    chan job
	low  chan job
	done chan struct{}
	wg   sync.WaitGroup

	sent, retried, failed, dropped, limited atomic.Int64

	mu      sync.Mutex
	lastErr string
	lastAt  int64
	closed  bool
}

func newSender(s *Service) *sender {
	size, workers := s.o.QueueSize, s.o.Workers
	if size <= 0 {
		size = 256
	}
	if workers <= 0 {
		workers = 2
	}
	d := &sender{s: s, q: make(chan job, size), low: make(chan job, size), done: make(chan struct{})}
	for i := range workers {
		d.wg.Add(1)
		low := d.low
		if i == 0 && workers > 1 {
			low = nil
		}
		go d.run(low)
	}
	return d
}

func (d *sender) close() {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return
	}
	d.closed = true
	d.mu.Unlock()
	close(d.done)
	d.wg.Wait()
}

func (d *sender) enqueue(j job) bool {
	select {
	case <-d.done:
		return false
	default:
	}
	q := d.q
	if j.quiet || j.note != nil && j.note.row.quiet() {
		q = d.low
	}
	select {
	case q <- j:
		return true
	default:
		d.dropped.Add(1)
		return false
	}
}

func (d *sender) stats() Stats {
	d.mu.Lock()
	defer d.mu.Unlock()
	return Stats{Queued: len(d.q) + len(d.low), Sent: d.sent.Load(), Retried: d.retried.Load(), Failed: d.failed.Load(),
		Dropped: d.dropped.Load(), Limited: d.limited.Load(), LastError: d.lastErr, LastErrorAt: d.lastAt, Since: d.s.since}
}

func (d *sender) noteErr(msg string) {
	d.mu.Lock()
	d.lastErr, d.lastAt = msg, d.s.o.Now().Unix()
	d.mu.Unlock()
}

// run is a worker: what isn't quiet as it comes, and from low (nil: never)
// when there is nothing else — looked at once more after a quiet one was
// taken, for both can have come at once.
func (d *sender) run(low chan job) {
	defer d.wg.Done()
	for {
		select {
		case <-d.done:
			return
		case j := <-d.q:
			d.do(j)
			continue
		default:
		}
		select {
		case <-d.done:
			return
		case j := <-d.q:
			d.do(j)
		case j := <-low:
			for more := true; more; {
				select {
				case <-d.done:
					return
				case first := <-d.q:
					d.do(first)
				default:
					more = false
				}
			}
			d.do(j)
		}
	}
}

func (d *sender) do(j job) {
	switch {
	case j.note != nil:
		d.fanOut(*j.note)
	case j.live != nil:
		d.deliverLive(j)
	default:
		d.deliver(j)
	}
}

// fanOut seals a note to each of the user's devices that wants its kind,
// saying in its trail what became of it (trail.go).
func (d *sender) fanOut(n note) {
	s := d.s
	now := s.o.Now().Unix()
	if !s.Enabled() {
		s.trailSet(n.trail, inbox.NonePush(inbox.WhyOff, now)) // turned off since it was queued
		return
	}
	if n.tile != "" && s.muted(n.user, n.tile) {
		s.trailSet(n.trail, inbox.NonePush(inbox.WhyMuted, now))
		return
	}
	acct, ok := s.account(n.user)
	if !ok {
		s.trailSet(n.trail, inbox.NonePush(inbox.WhyNoDevice, now)) // disabled or gone: no registration stands
		return
	}
	if acct.Created > 0 {
		s.st.removeOlder(n.user, acct.Created)
	}
	if n.background && !s.relayHas(featureBackground) {
		return // a relay without background pushes: the app sweeps on its own (D241)
	}
	ws, e := s.Workspace(), s.currentEpoch()
	devs := s.devices(n.user)
	var jobs []job
	var skipped []devResult
	var icon []byte
	if about := cmp.Or(n.about, n.tile); about != "" && n.row != nil && s.o.Icon != nil && len(devs) > 0 {
		icon = s.o.Icon(about)
	}
	takers := 0
	for _, dev := range devs {
		if !kindAllowed(dev.Kinds, n.kind) {
			continue
		}
		takers++
		if dev.stale(e) {
			continue
		}
		if n.clear != nil && (dev.DeviceID != n.device || !takesInbox(dev.Kinds)) {
			continue // an inbox.clear is one registration's (inboxclear.go)
		}
		// a registration it can't be sealed for has to register again
		bad := devResult{DeviceID: dev.DeviceID, Result: inbox.WhyStale, Words: inbox.PushWords(inbox.WhyStale, ""), At: now}
		pub, err := ParsePublicKey(dev.PublicKey)
		if err != nil {
			skipped = append(skipped, bad)
			continue
		}
		var pt []byte
		if n.clear != nil {
			pt, err = n.clear.payload(ws)
		} else {
			pt, err = fitRow(Payload{V: 1, WS: ws, Kind: n.kind, Title: n.title, Body: n.body, Link: n.link, CollapseID: n.collapse, Agent: n.agent}, n.row, icon)
		}
		if err != nil {
			skipped = append(skipped, bad)
			continue
		}
		env, err := Seal(pub, dev.secret(), pt)
		if err != nil {
			d.failed.Add(1)
			d.noteErr("seal: " + err.Error())
			skipped = append(skipped, bad)
			continue
		}
		j := job{user: dev.User, deviceID: dev.DeviceID, handle: dev.Handle, env: env,
			collapse: s.relayCollapse(n.collapse), priority: n.priority, background: n.background, trail: n.trail, clear: n.clear, quiet: n.row.quiet()}
		if j.quiet {
			j.priority = 5 // APNs: when it suits the phone
		}
		if n.background {
			j.collapse, j.priority = "", 5 // APNs: a background push is priority 5
		}
		jobs = append(jobs, j)
	}
	switch {
	case len(jobs) == 0 && len(skipped) == 0 && len(devs) == 0:
		s.trailSet(n.trail, inbox.NonePush(inbox.WhyNoDevice, now)) // the registrations went since it was queued
	case len(jobs) == 0 && len(skipped) == 0 && takers == 0:
		s.trailSet(n.trail, inbox.NonePush(inbox.WhyKinds, now))
	case len(jobs) == 0 && len(skipped) == 0:
		s.trailSet(n.trail, inbox.NonePush(inbox.WhyStale, now))
	default:
		s.trailFanOut(n.trail, len(jobs), skipped)
	}
	for _, j := range jobs {
		d.deliver(j)
	}
}

// outcome of one relay post.
type outcome int

const (
	delivered outcome = iota
	retryLater
	deadHandle  // drop the registration (410)
	staleHandle // the relay refused this handle for this workspace: mark it
	refused     // drop the notification
)

func (d *sender) deliver(j job) {
	s := d.s
	cfg, _ := s.relayConfig()
	if cfg == nil {
		s.trailDevice(j.trail, j.deviceID, inbox.WhyOff, "") // turned off between two attempts
		return
	}
	push := map[string]any{"handle": j.handle, "envelope": j.env, "collapseId": j.collapse, "priority": j.priority}
	if j.background {
		push["type"] = "background"
	}
	a := d.post(cfg, push)
	msg := a.why
	j.attempt++
	switch a.out {
	case delivered:
		d.sent.Add(1)
		s.st.markSent(j.user, j.deviceID, j.handle, epoch(cfg.Key), s.o.Now().Unix())
		s.trailDevice(j.trail, j.deviceID, resultOK, "")
		if j.clear != nil {
			s.trailCleared(j.user, j.clear.ids, j.clear.via) // the phone was told to take them back
		}
	case deadHandle:
		d.failed.Add(1)
		d.noteErr(msg)
		if s.st.removeHandle(j.user, j.deviceID, j.handle) {
			s.o.Log.Info("push: device registration dropped", "user", j.user, "device", j.deviceID, "why", msg)
		}
		s.trailDevice(j.trail, j.deviceID, inbox.WhyGone, "")
	case staleHandle:
		d.failed.Add(1)
		d.noteErr(msg)
		if s.st.markRefused(j.user, j.deviceID, j.handle, a.code, epoch(cfg.Key)) {
			s.o.Log.Info("push: the relay refused a device's handle; the app must renew it", "user", j.user, "device", j.deviceID, "code", a.code)
		}
		s.trailDevice(j.trail, j.deviceID, inbox.WhyStale, "")
	case refused:
		d.failed.Add(1)
		d.noteErr(msg)
		s.o.Log.Warn("push: relay refused a notification", "why", msg)
		why, detail := a.result()
		s.trailDevice(j.trail, j.deviceID, why, detail)
	case retryLater:
		d.noteErr(msg)
		if j.attempt >= maxAttempts {
			d.failed.Add(1)
			s.o.Log.Warn("push: giving up after retries", "user", j.user, "device", j.deviceID, "why", msg)
			why, detail := a.result()
			s.trailDevice(j.trail, j.deviceID, why, detail)
			return
		}
		d.retried.Add(1)
		time.AfterFunc(max(a.wait, d.backoff(j.attempt)), func() {
			if !d.enqueue(j) { // the queue was full (or xbind stopping): this retry is lost
				s.trailDevice(j.trail, j.deviceID, inbox.WhyQueue, "")
			}
		})
	}
}

// answer is one relay post's: what to do, the relay's code, Apple's reason
// and status when the relay passed them on (D392), the wait it asked for,
// and the error line.
type answer struct {
	out          outcome
	code, reason string
	apnsStatus   int
	status       int // the relay's HTTP status (0: it was not reached)
	wait         time.Duration
	why          string
}

// result is a refusal's trail code and its detail: Apple's when the relay
// passed on Apple's reason, else the relay's code (or what was wrong).
func (a answer) result() (string, string) {
	switch {
	case a.reason != "":
		return inbox.WhyApple, a.reason
	case a.code != "":
		return inbox.WhyRelay, a.code
	case a.status == 0:
		return inbox.WhyRelay, "unreachable"
	}
	return inbox.WhyRelay, "HTTP " + strconv.Itoa(a.status)
}

func (d *sender) backoff(attempt int) time.Duration {
	if d.s.o.Backoff != nil {
		return d.s.o.Backoff(attempt)
	}
	w := 2 * time.Second
	for i := 1; i < attempt && w < 5*time.Minute; i++ {
		w *= 4
	}
	return min(w, 5*time.Minute)
}

// Relay error codes xbind acts on (relay/relay.go Err*).
const (
	relayHandleBound   = "handle_bound"
	relayHandleUnknown = "handle_unknown"
	relayBadKey        = "bad_key"
	relayBadRequest    = "bad_request"
)

// deliverLive posts one Live Activity push. The relay's word on the handle
// ends that activity's registration (or the push-to-start handle; also a
// start the relay calls a bad request — the handle is not a push-to-start
// one): an ActivityKit token dies with its activity, and the app registers
// the next one itself — no needsNewHandle round for these.
func (d *sender) deliverLive(j job) {
	s, l := d.s, j.live
	cfg, _ := s.relayConfig()
	if cfg == nil {
		return
	}
	act := l.act
	if act.Kind == agentKind && !s.relayHas(featureActivityAgent) {
		// an older relay: the tile agents' card's fields only — no count, no
		// paused (the card ends on idle); never a start of this kind (the
		// caller checked), which it would draw as a tile agent's turn
		act.Kind, act.State.Agents = "", 0
		if act.State.Phase == PhasePaused {
			act.State.Phase = PhaseIdle
		}
		if act.Event == "start" {
			return
		}
	}
	a := d.post(cfg, map[string]any{"handle": l.handle, "type": "liveactivity", "activity": act, "priority": l.priority})
	code, wait, msg := a.code, a.wait, a.why
	j.attempt++
	switch a.out {
	case delivered:
		d.sent.Add(1)
	case deadHandle, staleHandle:
		d.failed.Add(1)
		switch {
		case l.start && l.act.Kind == agentKind:
			s.st.clearAgentStartHandle(l.user, l.deviceID, l.handle)
		case l.start:
			s.st.clearStartHandle(l.user, l.deviceID, l.handle)
		default:
			s.st.removeActivity(l.user, l.deviceID, l.session, l.handle)
		}
		s.o.Log.Debug("push: a Live Activity handle is gone", "user", l.user, "device", l.deviceID, "code", code)
	case refused:
		d.failed.Add(1)
		d.noteErr(msg)
		if l.start && code == relayBadRequest {
			// a push-to-start handle the relay takes no start on (one the
			// app registered as a card's): the app registers it again
			if l.act.Kind == agentKind {
				s.st.clearAgentStartHandle(l.user, l.deviceID, l.handle)
			} else {
				s.st.clearStartHandle(l.user, l.deviceID, l.handle)
			}
		}
		s.o.Log.Warn("push: relay refused a Live Activity push", "why", msg)
	case retryLater:
		d.noteErr(msg)
		if j.attempt >= maxAttempts {
			d.failed.Add(1)
			return
		}
		d.retried.Add(1)
		time.AfterFunc(max(wait, d.backoff(j.attempt)), func() { d.enqueue(j) })
	}
}

// post sends one push to the relay (relay/README.md: POST /v1/push). The
// answer carries the relay's error code, and Apple's reason and status when
// the relay passed them on (an older relay passes none).
func (d *sender) post(cfg *RelayConfig, push map[string]any) answer {
	body, _ := json.Marshal(push)
	ctx, cancel := context.WithTimeout(context.Background(), postTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(cfg.URL, "/")+"/v1/push", bytes.NewReader(body))
	if err != nil {
		return answer{out: refused, why: err.Error()}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+cfg.Key)
	resp, err := d.s.o.HTTP.Do(req)
	if err != nil {
		return answer{out: retryLater, why: "relay: " + err.Error()}
	}
	defer resp.Body.Close()
	msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	var e struct {
		Code       string `json:"code"`
		Reason     string `json:"reason"`
		APNsStatus int    `json:"apnsStatus"`
	}
	_ = json.Unmarshal(msg, &e)
	a := answer{code: e.Code, reason: e.Reason, apnsStatus: e.APNsStatus, status: resp.StatusCode,
		why: fmt.Sprintf("relay %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))}
	if secs, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && secs > 0 {
		a.wait = min(time.Duration(secs)*time.Second, maxRetryAfter)
	}
	switch {
	case resp.StatusCode == http.StatusOK:
		return answer{out: delivered, status: resp.StatusCode}
	case resp.StatusCode == http.StatusGone:
		a.out, a.wait = deadHandle, 0
	case resp.StatusCode == http.StatusForbidden && e.Code == relayHandleBound,
		resp.StatusCode == http.StatusNotFound && e.Code == relayHandleUnknown:
		a.out, a.wait = staleHandle, 0
	case resp.StatusCode == http.StatusUnauthorized && e.Code == relayBadKey:
		a.out, a.wait = refused, 0
		a.why += " — the relay does not know this workspace's key: " + d.s.badKeyHint()
	case resp.StatusCode == http.StatusTooManyRequests, resp.StatusCode >= 500:
		a.out = retryLater
	default: // anything else — including a 403/404 that is not the relay's word: retrying cannot help
		a.out, a.wait = refused, 0
	}
	return a
}
