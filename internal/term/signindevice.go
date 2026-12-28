package term

// signindevice.go — "Sign in with ChatGPT" on a Codex session's own card
// (D359; docs/agent-signins.md → "Codex: sign in with
// ChatGPT"). The session's adapter runs the CLI's device-code sign-in
// itself (codex-acp's chat-gpt-device-code: sdk/acp device.go) and the login
// lands where Codex keeps it — the session's home, ~/.codex/auth.json, the
// one file the person's sessions on their own and trusted tiles share:
// never copied, nothing kept by xbind.
//
// THE GATE. Whoever enters the code first signs the sandbox's Codex in as
// themselves, and a person tricked into entering someone else's code signs
// that sandbox into their account. So:
//
//   - only the session's own person starts it or reads it (devicePerson):
//     their own signed-in session, app or device — never an admin, view-as,
//     their workspace agent, a session's or a tile's token, the root token;
//     and only on a session whose home is theirs;
//   - the page and the code exist in three places only: the adapter's url
//     elicitation (never an event — the client's PrivateURL), this file's
//     deviceSignin while the sign-in waits (wiped when it ends), and the
//     answer to the person's own request. Never the session's events, its
//     history, its row, a log line, another viewer, the workspace agent;
//   - the page is a link only when it is the provider's own
//     (DeviceSignin.DevicePage), said in the answer (device.link) for the
//     client to obey; the client checks again.
//
// It ends after the provider's code lifetime (15 minutes), on the person's
// Cancel (the adapter's account/login/cancel), or when the session ends.
// Done, the session the adapter refused to open signed out opens (the
// start's error cleared, a held brief sent) — or, one that was open, works
// again.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// DeviceState is a session's device-code sign-in as its person sees it
// (GET/POST /term/sessions/{id}/signin/device). Device is the requester's
// alone: the page, the code and whether the page is a link.
type DeviceState struct {
	State   string             `json:"state"` // none | waiting | done | failed
	Device  *sdkacp.DeviceCode `json:"device,omitempty"`
	Until   int64              `json:"until,omitempty"`   // unix ms: when the code stops working
	Error   string             `json:"error,omitempty"`   // failed: why, in the adapter's words
	Refused bool               `json:"refused,omitempty"` // failed: the provider has device codes switched off (Provider.Device.Enable says what to do)
}

// deviceSignin is the sign-in under way on a session (agentState.dev, under
// its mu) — or its outcome, until another starts.
type deviceSignin struct {
	by     string // the person's user id
	code   *sdkacp.DeviceCode
	until  time.Time
	state  string
	err    string
	refuse bool
	shown  chan struct{} // closed once the adapter gave the code, or the sign-in ended (once)
	once   sync.Once
	cancel context.CancelFunc
}

// deviceMask stands for a device code in the session's text log.
const deviceMask = "[device code]"

// mask keeps the waiting code out of a line of the session's text log (d
// may be nil; st.mu held).
func (d *deviceSignin) mask(line string) string {
	if d == nil || d.code == nil || d.code.Code == "" {
		return line
	}
	return strings.ReplaceAll(line, d.code.Code, deviceMask)
}

// show says the code came, or the sign-in ended: a start waiting answers.
func (d *deviceSignin) show() { d.once.Do(func() { close(d.shown) }) }

// deviceDriver is a driver that can run a device-code sign-in (sdk/acp's
// Client).
type deviceDriver interface {
	AuthenticateDevice(ctx context.Context, methodID string, show func(sdkacp.DeviceCode)) error
}

// deviceShowWait bounds how long a start waits for the adapter's code
// before it answers "waiting" without one (the card asks again).
var deviceShowWait = 30 * time.Second

// devicePerson: p may run a device-code sign-in on s — s's own person, as
// themselves (signinPerson: not a component's credentials, the root token,
// view-as or a read-only pass), not through their workspace agent, and s's
// home is theirs (the login lands there).
func devicePerson(p auth.Principal, s *Session) bool {
	return signinPerson(p) && p.Agent == "" && s.homeKey == HomeKey(p)
}

// deviceSession is session id, its device sign-in and its driver, when p
// may run one there (the int is the HTTP status of the refusal).
func (m *Manager) deviceSession(p auth.Principal, id string) (*Session, *agentState, *sdkacp.DeviceSignin, int, error) {
	s, st, err := m.agentOf(id)
	if err != nil {
		return nil, nil, nil, 404, err
	}
	d := st.provider.Device
	switch {
	case !devicePerson(p, s) || s.several() && m.severalBar(s, p) != "":
		// first: no hint of the code, of whether one waits, nor of which
		// coding agent someone else's session runs
		return nil, nil, nil, 403, fmt.Errorf("%w: only the session's own person signs its coding agent in, in their own signed-in session — never an admin, view-as, a workspace agent, a session's or a tile's token", ErrForbidden)
	case d == nil:
		return nil, nil, nil, 409, fmt.Errorf("%s has no device-code sign-in", st.provider.Name)
	}
	return s, st, d, 0, nil
}

// DeviceSignin starts the device-code sign-in on agent session id for p —
// or, one of theirs under way, gives its code again. It waits a while for
// the adapter's code (deviceShowWait).
func (m *Manager) DeviceSignin(p auth.Principal, id string) (DeviceState, int, error) {
	s, st, d, code, err := m.deviceSession(p, id)
	if err != nil {
		return DeviceState{}, code, err
	}
	drv, ok := st.drv.(deviceDriver)
	if !ok {
		return DeviceState{}, 409, errors.New("this session's driver can't run a device-code sign-in")
	}
	st.mu.Lock()
	cur := st.dev
	if cur != nil && cur.state == "waiting" {
		st.mu.Unlock()
		return m.deviceWait(st, cur, p.UserID), 200, nil
	}
	ttl := time.Duration(d.TTL) * time.Second
	if ttl <= 0 {
		ttl = signinLifeDefault
	}
	ctx, cancel := context.WithTimeout(context.Background(), ttl)
	dev := &deviceSignin{by: p.UserID, until: time.Now().Add(ttl), state: "waiting", shown: make(chan struct{}), cancel: cancel}
	st.dev = dev
	st.mu.Unlock()
	slog.Info("audit", "event", "signin.device.start", "user", p.UserID, "session", s.ID, "harness", st.provider.ID)
	go m.runDevice(ctx, s, st, dev, drv, d)
	return m.deviceWait(st, dev, p.UserID), 202, nil
}

// runDevice runs the sign-in to its end and keeps the outcome.
func (m *Manager) runDevice(ctx context.Context, s *Session, st *agentState, dev *deviceSignin, drv deviceDriver, d *sdkacp.DeviceSignin) {
	err := drv.AuthenticateDevice(ctx, d.Method, func(c sdkacp.DeviceCode) {
		st.mu.Lock()
		if st.dev == dev && dev.state == "waiting" {
			dev.code = &c
			if c.Code != "" { // the adapter's stderr in the session's text log, which an admin may read: never the code
				st.text = bytes.ReplaceAll(st.text, []byte(c.Code), []byte(deviceMask))
			}
		}
		st.mu.Unlock()
		dev.show()
	})
	timedOut := errors.Is(ctx.Err(), context.DeadlineExceeded)
	dev.cancel()
	st.mu.Lock()
	dev.code = nil // the code is gone with its sign-in
	switch {
	case err == nil:
		dev.state = "done"
	case dev.state == "cancelled":
	default:
		dev.state = "failed"
		dev.err, dev.refuse = deviceWhy(err, d, timedOut)
	}
	outcome := dev.state
	st.mu.Unlock()
	dev.show()
	slog.Info("audit", "event", "signin.device."+outcome, "user", dev.by, "session", s.ID, "harness", st.provider.ID)
	if err == nil {
		m.deviceOpened(s, st)
	}
}

// deviceWhy is a failed sign-in's reason for its person, and whether the
// provider refused device codes.
func deviceWhy(err error, d *sdkacp.DeviceSignin, timedOut bool) (string, bool) {
	var re *sdkacp.Error
	switch {
	case timedOut:
		return "the code expired before the sign-in finished", false
	case errors.As(err, &re):
		return re.Message, d.Refused != "" && strings.Contains(strings.ToLower(re.Message), d.Refused)
	case errors.Is(err, sdkacp.ErrEnded) || errors.Is(err, context.Canceled):
		return "the session ended", false
	}
	return err.Error(), false
}

// deviceOpened: the adapter signed in. A start it refused signed out has
// its session open now — its error cleared, the brief it holds sent; the
// row says so (needsSignin, the status went with the login), and the
// session says it signed in (a notice: no page, no code — its viewers see
// that it is signed in, as its status shows anyway).
func (m *Manager) deviceOpened(s *Session, st *agentState) {
	s.logEvent(m, agent.New(EvNotice, noticeData{Text: fmt.Sprintf("Signed in to %s. Its login is in the home this session mounts: the person's sessions there use it.", st.provider.Name), Info: true}))
	if sess, ok := st.drv.(interface{ Session() (string, bool) }); ok {
		id, loadable := sess.Session()
		st.mu.Lock()
		if st.startErr != nil && id != "" {
			st.startErr = nil
			st.acpID, st.loadable = id, loadable
		}
		st.mu.Unlock()
	}
	m.sendBrief(s)
	m.changed("rename", s)
	m.noteMade(s.loginKey(), st.provider.ID, "chatgpt", s.tile) // Settings names it, and where its Sign out runs (signinhome.go)
}

// deviceWait is dev as user sees it, once its code came (or deviceShowWait
// passed, or it ended): the code only for the person who started it.
func (m *Manager) deviceWait(st *agentState, dev *deviceSignin, user string) DeviceState {
	t := time.NewTimer(deviceShowWait)
	defer t.Stop()
	select {
	case <-dev.shown:
	case <-t.C:
	}
	return deviceView(st, dev, user)
}

func deviceView(st *agentState, dev *deviceSignin, user string) DeviceState {
	st.mu.Lock()
	defer st.mu.Unlock()
	if dev == nil {
		return DeviceState{State: "none"}
	}
	out := DeviceState{State: dev.state, Error: dev.err, Refused: dev.refuse}
	if dev.state == "cancelled" {
		out.State = "none"
	}
	if dev.state == "waiting" {
		out.Until = dev.until.UnixMilli()
		if dev.by == user && dev.code != nil {
			c := *dev.code
			out.Device = &c
		}
	}
	return out
}

// DeviceSigninState is the device-code sign-in on session id as p sees it
// (the card reads it again: a reload, the outcome).
func (m *Manager) DeviceSigninState(p auth.Principal, id string) (DeviceState, int, error) {
	_, st, _, code, err := m.deviceSession(p, id)
	if err != nil {
		return DeviceState{}, code, err
	}
	st.mu.Lock()
	dev := st.dev
	st.mu.Unlock()
	return deviceView(st, dev, p.UserID), 200, nil
}

// DeviceSigninCancel ends the device-code sign-in under way on session id
// (the adapter cancels its login). None under way: nothing to do.
func (m *Manager) DeviceSigninCancel(p auth.Principal, id string) (int, error) {
	s, st, _, code, err := m.deviceSession(p, id)
	if err != nil {
		return code, err
	}
	st.mu.Lock()
	dev := st.dev
	waiting := dev != nil && dev.state == "waiting"
	if waiting {
		dev.state, dev.code = "cancelled", nil
	}
	st.mu.Unlock()
	if waiting {
		dev.cancel()
		slog.Info("audit", "event", "signin.device.cancel", "user", p.UserID, "session", s.ID, "harness", st.provider.ID)
	}
	return 0, nil
}
