package acp

// A device-code sign-in driven for one person: the adapter signs its CLI in
// (ACP authenticate on Provider.Device.Method — codex-acp's
// chat-gpt-device-code) and hands the client the page to open and the
// one-time code as a url elicitation. Whoever enters the code first signs
// the CLI in as themselves, so the page and the code are the requester's
// alone: an embedder that sets ClientOptions.PrivateURL never sees a url
// elicitation as an event (none reaches the event stream, State or
// PendingElicitations). During AuthenticateDevice the one url question goes
// to its show callback, accepted; at any other time one is declined, as it
// was before url elicitations were advertised. Cancelling the call's
// context withdraws the sign-in ($/cancel_request on the authenticate, which
// codex-acp answers with account/login/cancel).

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"unicode"
)

// DeviceSignin is a provider's device-code sign-in (Provider.Device): the
// auth method that runs it, what a client calls it, the provider's own page
// (DevicePage: the only url a client shows as a link), how long a code lives,
// and the provider's own words a client repeats. Shared: read-only.
type DeviceSignin struct {
	Method string `json:"method"` // the adapter's auth method id
	Label  string `json:"label"`  // the button: "Sign in with ChatGPT"
	Page   string `json:"page"`   // the device page, exactly: scheme, host, path
	TTL    int    `json:"ttl"`    // seconds a code lives (the CLI's own word)
	// Warn is the CLI's own warning, said beside the code; Enable what to do
	// when the provider refuses device codes (Refused, lower case, in the
	// adapter's error: the account or workspace has them switched off).
	Warn    string `json:"warn"`
	Enable  string `json:"enable"`
	Refused string `json:"refused"`
}

// DeviceCode is one device-code sign-in's page and code, as the adapter's
// url elicitation gave them: the requester's alone, never an event.
type DeviceCode struct {
	URL     string `json:"url"`
	Code    string `json:"code,omitempty"` // the one-time code, read from Message ("" when it reads otherwise)
	Message string `json:"message"`        // the adapter's own words
	Link    bool   `json:"link"`           // URL is the provider's own device page (DevicePage): a link; otherwise plain text
}

// ErrDeviceBusy: a device-code sign-in is already under way on this client.
var ErrDeviceBusy = errors.New("a device-code sign-in is already under way")

// DevicePage reports whether raw is d's device page and nothing else:
// https, no user part, the host exactly (no port, no other case), the path
// exactly, no query, no fragment. Anything else a client shows as plain
// text, never as a link — a url from an adapter is only as trustworthy as
// the sandbox it runs in.
func (d *DeviceSignin) DevicePage(raw string) bool {
	if d == nil || d.Page == "" || raw == "" || strings.TrimSpace(raw) != raw {
		return false
	}
	want, err := url.Parse(d.Page)
	if err != nil {
		return false
	}
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.User == nil && u.Opaque == "" &&
		u.Host == want.Host && u.Port() == "" && u.Path == want.Path && u.RawPath == "" &&
		!u.ForceQuery && u.RawQuery == "" && u.Fragment == "" && !strings.Contains(raw, "#")
}

// DeviceCodeOf reads the one-time code from an adapter's message — the words
// after its last colon, codex-acp's "Sign in to ChatGPT and enter this code:
// <code>" — when they are one short run of letters, digits and dashes; ""
// otherwise (a client then shows the message as it came).
func DeviceCodeOf(message string) string {
	i := strings.LastIndex(message, ":")
	if i < 0 {
		return ""
	}
	code := strings.TrimSpace(message[i+1:])
	if len(code) < 4 || len(code) > 24 {
		return ""
	}
	for _, r := range code {
		if r > unicode.MaxASCII || !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-') {
			return ""
		}
	}
	return code
}

// deviceRun is the device-code sign-in under way (Client.dev, under c.mu).
type deviceRun struct {
	show  func(DeviceCode)
	shown bool
}

// AuthenticateDevice signs the agent in with the device-code method methodID
// (Provider.Device.Method), for one person: the url question the adapter
// asks during it goes to show — once, on its own goroutine, accepted — and
// to nothing else (ClientOptions.PrivateURL keeps every url question out of
// the events). It returns when the sign-in completes (nil: signed in, the
// session opened when the start awaited it — as Authenticate), fails, or
// ctx ends: the adapter is then told to withdraw it ($/cancel_request), and
// ctx's error returned. An adapter already signed in answers at once, show
// never called. One at a time per client (ErrDeviceBusy).
func (c *Client) AuthenticateDevice(ctx context.Context, methodID string, show func(DeviceCode)) error {
	c.mu.Lock()
	closed, init, busy := c.closed, c.initialized, c.dev != nil
	if !busy && !closed && init {
		c.dev = &deviceRun{show: show}
	}
	c.mu.Unlock()
	switch {
	case closed:
		return ErrEnded
	case !init:
		return ErrNotReady
	case busy:
		return ErrDeviceBusy
	}
	defer func() {
		c.mu.Lock()
		c.dev = nil
		c.mu.Unlock()
	}()
	if !c.elicitURL() || !c.opts.PrivateURL {
		return errors.New("acp: a device-code sign-in needs url elicitations advertised and kept private (ClientOptions.Caps, PrivateURL)")
	}
	id := c.conn.newID()
	_, err := c.conn.callID(ctx, id, MAuthenticate, AuthenticateParams{MethodID: methodID})
	if err != nil {
		if ctx.Err() != nil { // withdrawn: the adapter cancels the login it started
			_ = c.conn.Notify(MCancelRequest, map[string]any{"requestId": id})
		}
		return err
	}
	return c.authenticated()
}

// privateURL is a url question under ClientOptions.PrivateURL: the device
// code of the AuthenticateDevice under way, handed to its show and accepted
// — or declined (none under way, or its question came already). Never an
// event.
func (c *Client) privateURL(rawURL, message string) (any, *Error) {
	c.mu.Lock()
	d := c.dev
	ok := d != nil && !d.shown
	if ok {
		d.shown = true
	}
	c.mu.Unlock()
	if !ok {
		return map[string]string{"action": "decline"}, nil
	}
	dc := DeviceCode{URL: rawURL, Message: message, Code: DeviceCodeOf(message), Link: c.cfg.Provider.Device.DevicePage(rawURL)}
	go d.show(dc)
	return map[string]string{"action": "accept"}, nil
}

// deviceOffer is the status's login.device: the provider's device sign-in,
// while this client can run it — url questions advertised and private, the
// adapter offering the method, the agent running and staying so (a start
// refused signed out keeps it only under AwaitLogin or AwaitDevice).
func (c *Client) deviceOffer() *DeviceSignin {
	d := c.cfg.Provider.Device
	if d == nil || !c.opts.PrivateURL || !c.elicitURL() {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || (c.sessionID == "" && !c.opts.AwaitLogin && !c.opts.AwaitDevice) {
		return nil
	}
	for _, m := range c.authMethods {
		if m.ID == d.Method {
			return d
		}
	}
	return nil
}

// awaitDevice: AwaitDevice, and this client can drive the provider's
// device sign-in (its method offered once initialize answered).
func (c *Client) awaitDevice() bool {
	d := c.cfg.Provider.Device
	if !c.opts.AwaitDevice || d == nil || !c.opts.PrivateURL || !c.elicitURL() {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, m := range c.authMethods {
		if m.ID == d.Method {
			return true
		}
	}
	return false
}
