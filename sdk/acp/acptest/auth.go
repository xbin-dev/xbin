package acptest

// initialize and signing in: the plain agent's single "api-key" method
// that accepts anything, and --require-login's three (terminal, API key,
// device code), shaped like claude-agent-acp's and codex-acp's.

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// initializeResult is acp.InitializeResult with the agent's side of the
// auth methods (type, args, _meta), which the client's types don't carry.
type initializeResult struct {
	ProtocolVersion   int                    `json:"protocolVersion"`
	AgentCapabilities *acp.AgentCapabilities `json:"agentCapabilities,omitempty"`
	AuthMethods       []authMethod           `json:"authMethods,omitempty"`
	AgentInfo         *acp.Info              `json:"agentInfo,omitempty"`
	Meta              map[string]any         `json:"_meta,omitempty"`
}

type authMethod struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Type        string         `json:"type,omitempty"` // "" (the agent signs in) | "terminal"
	Args        []string       `json:"args,omitempty"` // terminal: the agent's own argv for its sign-in
	Meta        map[string]any `json:"_meta,omitempty"`
}

// clientCaps notes what initialize says the client takes.
func (f *fake) clientCaps(params json.RawMessage) {
	var p struct {
		Caps struct {
			Elicitation struct {
				URL json.RawMessage `json:"url"`
			} `json:"elicitation"`
			Meta map[string]any `json:"_meta"`
		} `json:"clientCapabilities"`
	}
	_ = json.Unmarshal(params, &p)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.elicitURL = len(p.Caps.Elicitation.URL) > 0 && string(p.Caps.Elicitation.URL) != "null"
	f.termAuth = p.Caps.Meta["terminal-auth"] == true
}

func (f *fake) initialize() initializeResult {
	res := initializeResult{ProtocolVersion: 1, AgentInfo: &acp.Info{Name: "fakeacp", Version: "1"},
		AgentCapabilities: &acp.AgentCapabilities{LoadSession: true, // session/load replays a canned history (resume tests)
			PromptCapabilities: &acp.PromptCapabilities{Image: true, EmbeddedContext: true}}, // as the real adapters do
		AuthMethods: []authMethod{{ID: "api-key", Name: "API key"}}}
	if f.o.RequireLogin {
		login := authMethod{ID: "fake-login", Name: "Fake login", Description: "Run the fake agent's sign-in in a terminal",
			Type: "terminal", Args: []string{"login"}}
		f.mu.Lock()
		if f.termAuth && len(f.o.Self) > 0 {
			login.Meta = map[string]any{"terminal-auth": map[string]any{"command": f.o.Self[0],
				"args": append(append([]string{}, f.o.Self[1:]...), "login"), "label": "Fake login"}}
		}
		f.mu.Unlock()
		res.AuthMethods = []authMethod{login,
			{ID: "fake-api-key", Name: "API key", Description: "Use an API key to authenticate", Meta: map[string]any{"api-key": map[string]any{"provider": "fake"}}},
			{ID: "fake-device", Name: "Fake (device code)", Description: "Sign in by opening a verification page and entering a one-time code"}}
	}
	if f.o.Steer {
		res.Meta = map[string]any{"steering": map[string]any{"supported": true}}
	}
	if f.analystMode() { // analyst.go: an analysis session, nothing else
		res.Meta = map[string]any{"analyst": map[string]any{"v": 1}}
		return res
	}
	if f.o.Trace != "" { // trace.go
		if res.Meta == nil {
			res.Meta = map[string]any{}
		}
		res.Meta["trace"] = map[string]any{"v": 1, "analyses": 1}
	}
	return res
}

// authenticate signs in with one of --require-login's methods (any other
// method, or any without the flag, answers {}, as the plain agent always did).
func (f *fake) authenticate(m *acp.Message) (any, *acp.Error) {
	if !f.o.RequireLogin {
		return map[string]any{}, nil
	}
	var p struct {
		MethodID string                     `json:"methodId"`
		Meta     map[string]json.RawMessage `json:"_meta"`
	}
	_ = json.Unmarshal(m.Params, &p)
	switch p.MethodID {
	case "fake-api-key":
		// codex-acp's shape, {apiKey}, or gemini-cli's, the key itself:
		// the credentials file says which came
		var key struct {
			APIKey string `json:"apiKey"`
		}
		shape := "object"
		if json.Unmarshal(p.Meta["api-key"], &key.APIKey) == nil {
			shape = "string"
		} else {
			_ = json.Unmarshal(p.Meta["api-key"], &key)
		}
		switch key.APIKey {
		case "":
			return nil, &acp.Error{Code: acp.CodeInvalidParams, Message: "no key"}
		case "bad":
			return nil, &acp.Error{Code: acp.CodeInternal, Message: "invalid API key"}
		}
		if f.o.CodexAuth { // codex: the key in auth.json, and in memory from now on
			if err := f.codexSignIn(key.APIKey); err != nil {
				return nil, &acp.Error{Code: acp.CodeInternal, Message: err.Error()}
			}
			return map[string]any{}, nil
		}
		if err := f.signIn("fake-api-key:" + shape); err != nil {
			return nil, &acp.Error{Code: acp.CodeInternal, Message: err.Error()}
		}
		return map[string]any{}, nil
	case "fake-device":
		f.mu.Lock()
		ok := f.elicitURL
		f.mu.Unlock()
		if !ok {
			return nil, &acp.Error{Code: acp.CodeInvalidRequest, Message: "device code needs URL elicitation"}
		}
		if f.deviceHome().refuse { // as codex-acp 2.15.0 relays the app-server's refusal
			return nil, &acp.Error{Code: acp.CodeInternal, Message: "Internal error: device code login is not enabled for this Codex server"}
		}
		cancel := make(chan struct{})
		f.mu.Lock()
		f.devCancel, f.devID = cancel, string(m.ID)
		f.mu.Unlock()
		go f.device(m.ID, cancel)
		return nil, nil // answered when the sign-in completes
	case "fake-login":
		return nil, &acp.Error{Code: acp.CodeInvalidParams, Message: "fake-login signs in in a terminal: run the agent with `login`"}
	}
	return map[string]any{}, nil
}

// device is the device-code sign-in, as codex-acp 2.15.0 runs it: the URL
// and the code go to the client in a url elicitation (codex's words with
// --codex-auth), and the sign-in completes DeviceDelay after the client
// accepts it — the login written where the CLI keeps it (with
// --codex-auth a ChatGPT login in auth.json), elicitation/complete, then
// the answer. A declined question, or the client's $/cancel_request for
// the authenticate, cancels it: $HOME/.fakeacp/login-cancelled says so
// (codex-acp's account/login/cancel), and the authenticate is answered as
// codex-acp answers it.
func (f *fake) device(id json.RawMessage, cancel chan struct{}) {
	defer func() {
		f.mu.Lock()
		if f.devCancel == cancel {
			f.devCancel, f.devID = nil, ""
		}
		f.mu.Unlock()
	}()
	elicitation, msg := "fake-device-1", "Enter code FAKE-1234 at https://example.invalid/device"
	o := f.deviceHome()
	page := o.url
	if page == "" {
		page = "https://example.invalid/device"
	}
	if f.o.CodexAuth {
		elicitation, msg = "fake-login-7f3a", "Sign in to ChatGPT and enter this code: FAKE-12345"
	}
	var res struct {
		Action string `json:"action"`
	}
	err := f.conn.Call(acp.MElicitCreate, map[string]any{"mode": "url", "requestId": id, "elicitationId": elicitation,
		"url": page, "message": msg}, &res)
	if err != nil || res.Action != "accept" {
		f.loginCancelled()
		_ = f.conn.Reply(id, nil, &acp.Error{Code: acp.CodeAuthRequired, Message: "Sign-in did not complete"})
		return
	}
	wait := time.Second
	switch d := o.delay; {
	case d > 0:
		wait = d
	case d < 0:
		wait = 0
	}
	select {
	case <-cancel:
		f.loginCancelled()
		_ = f.conn.Reply(id, nil, &acp.Error{Code: acp.CodeRequestCancelled, Message: "Request cancelled"})
		return
	case <-f.after(wait):
	}
	if err := f.deviceSignIn(); err != nil {
		_ = f.conn.Reply(id, nil, &acp.Error{Code: acp.CodeInternal, Message: err.Error()})
		return
	}
	_ = f.conn.Notify(acp.MElicitComplete, map[string]any{"elicitationId": elicitation})
	_ = f.conn.Reply(id, map[string]any{}, nil)
}

// deviceOpts is how a device sign-in goes: the flags (--device-url,
// --device-refuse, --device-ms), each overridden by
// $HOME/.fakeacp/device.json where that file says it — {"url": "<page>",
// "refuse": true, "ms": N} — read at each sign-in: a harness that runs one
// xbind for several cases (a foreign page, a refusal) sets it per person's
// home, as account.json turns the account on.
type deviceOpts struct {
	url    string
	refuse bool
	delay  time.Duration
}

func (f *fake) deviceHome() deviceOpts {
	o := deviceOpts{url: f.o.DeviceURL, refuse: f.o.DeviceRefuse, delay: f.o.DeviceDelay}
	b, err := os.ReadFile(filepath.Join(f.getenv("HOME"), ".fakeacp", "device.json"))
	if err != nil {
		return o
	}
	var h struct {
		URL    *string `json:"url"`
		Refuse *bool   `json:"refuse"`
		MS     *int    `json:"ms"`
	}
	if json.Unmarshal(b, &h) != nil {
		return o
	}
	if h.URL != nil {
		o.url = *h.URL
	}
	if h.Refuse != nil {
		o.refuse = *h.Refuse
	}
	if h.MS != nil && *h.MS >= 0 {
		o.delay = time.Duration(*h.MS) * time.Millisecond
		if *h.MS == 0 {
			o.delay = -1
		}
	}
	return o
}

// after is a channel that fires once d passed (the scripts' timer when a
// test stands one in: at once then).
func (f *fake) after(d time.Duration) <-chan time.Time {
	if f.o.wait != nil || d <= 0 {
		f.sleep(d)
		c := make(chan time.Time, 1)
		c <- time.Now()
		return c
	}
	return time.After(d)
}

// deviceSignIn keeps the login a device code brought: a ChatGPT login in
// codex's auth.json (--codex-auth), else the fake's credentials file.
func (f *fake) deviceSignIn() error {
	if !f.o.CodexAuth {
		return f.signIn("fake-device")
	}
	f.fileMu.Lock()
	defer f.fileMu.Unlock()
	if f.stopped {
		return errors.New("the agent stopped")
	}
	file := f.codexFile()
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	// a ChatGPT login's shape, its tokens fake JWTs (three dot-joined parts)
	b, _ := json.MarshalIndent(map[string]any{"auth_mode": "chatgpt", "OPENAI_API_KEY": nil, "tokens": map[string]any{
		"id_token": FakeJWT, "access_token": FakeJWT, "refresh_token": "rt_fake-refresh", "account_id": "fake-account"}}, "", "  ")
	if err := os.WriteFile(file, append(b, '\n'), 0o600); err != nil {
		return err
	}
	f.mu.Lock()
	f.codexKey = "chatgpt"
	f.mu.Unlock()
	return nil
}

// FakeJWT is the token --codex-auth's device sign-in writes: shaped like a
// JWT (a consumer's masking is tested on it), signing nothing.
const FakeJWT = "eyJhbGciOiJub25lIn0.eyJmYWtlIjp0cnVlfQ.ZmFrZS1zaWduYXR1cmU"

// deviceCancelled is the client's $/cancel_request: the device sign-in
// under way, when it names that authenticate, ends.
func (f *fake) deviceCancelled(params json.RawMessage) {
	var p struct {
		RequestID json.RawMessage `json:"requestId"`
	}
	if json.Unmarshal(params, &p) != nil {
		return
	}
	f.mu.Lock()
	c := f.devCancel
	if c != nil && f.devID == string(p.RequestID) {
		f.devCancel, f.devID = nil, ""
	} else {
		c = nil
	}
	f.mu.Unlock()
	if c != nil {
		close(c)
	}
}

// loginCancelled leaves $HOME/.fakeacp/login-cancelled: the device sign-in
// was cancelled (codex-acp's account/login/cancel).
func (f *fake) loginCancelled() {
	f.fileMu.Lock()
	defer f.fileMu.Unlock()
	if f.stopped {
		return
	}
	dir := filepath.Join(f.getenv("HOME"), ".fakeacp")
	if os.MkdirAll(dir, 0o700) == nil {
		_ = os.WriteFile(filepath.Join(dir, "login-cancelled"), []byte("cancelled\n"), 0o600)
	}
}

// requireLogin refuses a prompt while signed out (--require-login), as
// Claude does: the sign-out status, then -32000.
func (f *fake) requireLogin() *acp.Error {
	if !f.o.RequireLogin {
		return nil
	}
	if f.o.CodexAuth {
		return f.codexSignedOut()
	}
	switch tok := f.envToken(); {
	case strings.Contains(tok, "refused"): // a credential in the env outranks $HOME, refused or not
		_ = f.conn.Notify(acp.MAuthStatus, map[string]any{"authStatus": map[string]any{"kind": "none"}})
		// the token echoed, as a careless adapter's error might: a consumer's redaction is tested on it
		return &acp.Error{Code: acp.CodeAuthRequired, Message: "Authentication required: OAuth token has been revoked (" + tok + ")"}
	case strings.Contains(tok, "invalid"):
		// a token the vendor's API refuses, answered as claude-agent-acp 0.81.1
		// answers it (measured 2026-11-29 against api.anthropic.com with a
		// bogus token): not -32000 — the API's 401 as an internal error, with
		// the adapter's errorKind (0.117.1 answers -32000 instead, which
		// "refused" plays)
		_ = f.conn.Notify(acp.MAuthStatus, map[string]any{"authStatus": map[string]any{"kind": "none"}})
		return &acp.Error{Code: acp.CodeInternal, Message: "Internal error: Failed to authenticate. API Error: 401 OAuth access token is invalid.",
			Data: json.RawMessage(`{"errorKind":"authentication_failed"}`)}
	case tok != "":
		return nil
	}
	f.mu.Lock()
	in := f.signedIn
	f.mu.Unlock()
	if !in && f.credentials() { // a terminal sign-in since
		f.mu.Lock()
		f.signedIn, in = true, true
		f.mu.Unlock()
	}
	if in {
		return nil
	}
	_ = f.conn.Notify(acp.MAuthStatus, map[string]any{"authStatus": map[string]any{"kind": "none"}})
	return &acp.Error{Code: acp.CodeAuthRequired, Message: "Authentication required: sign in with fake-login, fake-api-key or fake-device"}
}

func (f *fake) signIn(method string) error {
	f.fileMu.Lock()
	err := errors.New("the agent stopped")
	if !f.stopped {
		err = writeCredentials(f.getenv("HOME"), method)
	}
	f.fileMu.Unlock()
	if err != nil {
		return err
	}
	f.mu.Lock()
	f.signedIn = f.credentials()
	f.mu.Unlock()
	return nil
}

// envToken is the credential Claude Code would take from its environment
// (--require-login): CLAUDE_CODE_OAUTH_TOKEN, else ANTHROPIC_API_KEY ("":
// none). One that holds "refused" is refused at every prompt.
func (f *fake) envToken() string {
	if t := f.getenv("CLAUDE_CODE_OAUTH_TOKEN"); t != "" {
		return t
	}
	return f.getenv("ANTHROPIC_API_KEY")
}

// probeStatus is what claude-agent-acp 0.81's `claude auth status` probe
// pushes once a session opens while an OAuth token in the environment signs
// Claude Code in: loggedIn but no subscription it can name, which it maps
// to kind "none" — though every turn works (--require-login only). 0.117.1
// pushes kind "account" ("Claude subscription", "OAuth token") instead; the
// fake keeps the older adapter's word, the one a consumer must not believe.
func (f *fake) probeStatus() {
	if f.o.RequireLogin && f.getenv("CLAUDE_CODE_OAUTH_TOKEN") != "" {
		_ = f.conn.Notify(acp.MAuthStatus, map[string]any{"authStatus": map[string]any{"kind": "none"}})
	}
}

// account is which sign-in a turn uses: "token …<last 4>" for one in the
// environment, "home" for $HOME's, "none".
func (f *fake) account() string {
	if f.o.CodexAuth {
		f.mu.Lock()
		k := f.codexKey
		f.mu.Unlock()
		switch k {
		case "":
			return "none"
		case "chatgpt": // a ChatGPT login (the device code's): the subscription, as codex-acp reports it — not a key
			return "home"
		}
		return "key …" + k[max(0, len(k)-4):]
	}
	if t := f.envToken(); t != "" {
		return "token …" + t[max(0, len(t)-4):]
	}
	if f.credentials() {
		return "home"
	}
	return "none"
}

// --- --codex-auth: codex's sign-in (0.156; 0.177.4 the same) -------------------

// codexFile is codex's auth.json.
func (f *fake) codexFile() string {
	if h := f.getenv("CODEX_HOME"); h != "" {
		return filepath.Join(h, "auth.json")
	}
	return filepath.Join(f.getenv("HOME"), ".codex", "auth.json")
}

// codexStartKey is the key auth.json holds at start ("" none) — "chatgpt"
// for a ChatGPT login there (a device code's, another session's in the
// same home).
func (f *fake) codexStartKey() string {
	b, err := os.ReadFile(f.codexFile())
	if err != nil {
		return ""
	}
	var a struct {
		Key  string `json:"OPENAI_API_KEY"`
		Mode string `json:"auth_mode"`
		PAT  string `json:"personal_access_token"`
	}
	_ = json.Unmarshal(b, &a)
	switch {
	case a.Key == "" && a.Mode == "chatgpt":
		return "chatgpt"
	case a.Key == "" && a.Mode == "personalAccessToken":
		return a.PAT // AccessTokenLogin's
	}
	return a.Key
}

// codexSignIn keeps key as codex's file store does — auth.json — and in
// memory, where it stays when the file goes.
func (f *fake) codexSignIn(key string) error {
	f.fileMu.Lock()
	defer f.fileMu.Unlock()
	if f.stopped {
		return errors.New("the agent stopped")
	}
	file := f.codexFile()
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	// as codex writes it: pretty-printed, so `"auth_mode": "apikey"` with its space
	b, _ := json.MarshalIndent(map[string]any{"auth_mode": "apikey", "OPENAI_API_KEY": key, "tokens": nil}, "", "  ")
	if err := os.WriteFile(file, append(b, '\n'), 0o600); err != nil {
		return err
	}
	f.mu.Lock()
	f.codexKey = key
	f.mu.Unlock()
	return nil
}

// codexSignedOut refuses (the sign-out status, then -32000) while no key
// signs the agent in.
func (f *fake) codexSignedOut() *acp.Error {
	f.mu.Lock()
	in := f.codexKey != ""
	f.mu.Unlock()
	if in {
		return nil
	}
	_ = f.conn.Notify(acp.MAuthStatus, map[string]any{"authStatus": map[string]any{"kind": "none"}})
	return &acp.Error{Code: acp.CodeAuthRequired, Message: "Authentication required: sign in with an API key"}
}

// credentials reports whether $HOME/.fakeacp/credentials exists.
func (f *fake) credentials() bool {
	_, err := os.Stat(credentialsFile(f.getenv("HOME")))
	return err == nil
}

func credentialsFile(home string) string { return filepath.Join(home, ".fakeacp", "credentials") }

// writeCredentials records a sign-in (how, never a secret).
func writeCredentials(home, method string) error {
	file := credentialsFile(home)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	b, _ := json.Marshal(map[string]string{"method": method})
	return os.WriteFile(file, append(b, '\n'), 0o600)
}
