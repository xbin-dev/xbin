package push

// status.go — a person's view of their phone notifications (D391,
// docs/protocol/devices.md §Push notifications): GET /push/status (whether
// push is on, their registrations with each one's last result, their log)
// and POST /push/test, which waits for each registration's answer. Both are
// the person's own: never a tile's credential, an admin viewing as someone,
// a preview or a person's workspace agent.

import (
	"net/http"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/inbox"
	"github.com/xbin-dev/xbin/internal/server"
)

// testBound is how long POST /push/test waits for the registrations'
// answers, all together.
const testBound = 10 * time.Second

// person is the push key of the caller when it is a person in their own
// session (inbox.PersonOf: no tile, no view-as, no preview, no delegate);
// else a 403.
func (s *Service) person(w http.ResponseWriter, r *http.Request) (string, bool) {
	user, ok := inbox.PersonOf(auth.PrincipalOf(r))
	if !ok {
		fail(w, http.StatusForbidden, "phone notifications are a signed-in person's own, read in their own session (not a tile's, not viewed as someone)")
	}
	return user, ok
}

// statusWords is the status sentence: push off (for one who can't turn it
// on, who can), no phone registered, every one needing a new handle, or
// on. (Configured by the environment, push is always on.)
func (s *Service) statusWords(user string, admin bool) (why, words string) {
	switch {
	case !s.Enabled() && admin:
		return inbox.WhyOff, "Phone notifications are off for this workspace." // the page offers the switch
	case !s.Enabled():
		return inbox.WhyOff, "Phone notifications are off for this workspace. A workspace admin turns them on."
	}
	switch g := s.gate(user, KindTest); g.Why {
	case inbox.WhyNoDevice:
		return g.Why, "Phone notifications are on for this workspace; none of your phones is registered here."
	case inbox.WhyStale:
		return g.Why, "Phone notifications are on for this workspace; your phone has to register again (it does when the app next opens)."
	}
	return "", "Phone notifications are on for this workspace."
}

// APIStatus is GET /push/status: the caller's phone notifications —
// whether push is on (why, words), whether they may turn it on (admin), their
// registrations and the last of their log.
func (s *Service) APIStatus(w http.ResponseWriter, r *http.Request) {
	user, ok := s.person(w, r)
	if !ok {
		return
	}
	_, src := s.storedRelay()
	admin := s.o.IsAdmin(auth.PrincipalOf(r)) && src != "env"
	why, words := s.statusWords(user, admin)
	devs := []deviceView{}
	e := s.currentEpoch()
	for _, d := range s.devices(user) {
		devs = append(devs, view(d, e))
	}
	server.WriteJSON(w, http.StatusOK, map[string]any{"enabled": s.Enabled(), "why": why, "words": words, "workspace": s.Workspace(),
		"admin": admin, "devices": devs, "log": s.logShown(user, statusLog)})
}

// refuse is a 409 with its code (off | no-device | stale).
func refuse(w http.ResponseWriter, code, msg string) {
	server.WriteJSON(w, http.StatusConflict, map[string]string{"error": msg, "code": code, "docs": docs})
}

// testResult is one registration's answer to a test notification.
type testResult struct {
	DeviceID string `json:"deviceId"`
	Result   string `json:"result"` // ok | a code | pending (no answer within the bound)
	Words    string `json:"words"`
}

// APITest is POST /push/test: a test notification to the caller's
// registrations (kinds don't filter it). It waits for each one's answer —
// testBound at most, all together — and says them: 202 {devices, results,
// words}. 409 {code} when push is off (off), nothing is registered
// (no-device), or every registration needs a new handle (stale).
func (s *Service) APITest(w http.ResponseWriter, r *http.Request) {
	user, ok := s.person(w, r)
	if !ok {
		return
	}
	g := s.gate(user, KindTest)
	switch g.Why {
	case inbox.WhyOff:
		refuse(w, g.Why, "push is off on this workspace (an admin turns it on: PUT /api/xbin/push/config)")
		return
	case inbox.WhyStale:
		refuse(w, g.Why, "every registered device needs a new relay handle (needsNewHandle)")
		return
	case inbox.WhyNoDevice:
		refuse(w, g.Why, "no device is registered for push")
		return
	}
	n := g.Devices
	if ok, wait := s.self.allowN(user, n); !ok { // a relay post per device
		tooMany(w, wait, "too many test notifications; try later")
		return
	}
	ref := s.trailStart(user, "", KindTest, inbox.SenderXbin, g, false, true)
	if !s.handOver(note{user: user, kind: KindTest, title: "xbin", body: "Test notification — push works.", trail: ref}) {
		fail(w, http.StatusServiceUnavailable, "the push queue is full; try later")
		return
	}
	select {
	case <-ref.settled:
	case <-s.testWait():
	case <-r.Context().Done():
		return
	}
	e, _ := s.st.entry(ref)
	results := []testResult{}
	answered := map[string]bool{}
	for _, d := range e.Devices {
		results = append(results, testResult{DeviceID: d.DeviceID, Result: d.Result, Words: d.Words})
		answered[d.DeviceID] = true
	}
	if !e.done { // the ones the bound ran out on
		ep := s.currentEpoch()
		for _, d := range s.devices(user) {
			if !answered[d.DeviceID] && !d.stale(ep) {
				results = append(results, testResult{DeviceID: d.DeviceID, Result: inbox.PushPending, Words: inbox.NoAnswerWords})
			}
		}
	}
	server.WriteJSON(w, http.StatusAccepted, map[string]any{"devices": n, "results": results, "words": e.Push.Words})
}
