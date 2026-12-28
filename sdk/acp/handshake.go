package acp

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"sort"
	"strings"
	"time"
)

// handshakeTimeout bounds initialize and session/new: an adapter that never
// answers (a broken install, a hung login) becomes a status error instead of
// a session stuck at "starting".
const handshakeTimeout = 90 * time.Second

func (c *Client) handshake() error {
	c.setStatus(StatusStarting, "")
	ctx, cancel := context.WithTimeout(context.Background(), handshakeTimeout)
	defer cancel()
	caps := c.opts.Caps
	if caps == nil {
		d := DefaultCaps()
		caps = &d
	}
	var init InitializeResult
	if err := c.conn.CallCtx(ctx, MInitialize, InitializeParams{
		ProtocolVersion:    ProtocolVersion,
		ClientCapabilities: *caps,
		ClientInfo:         &Info{Name: "xbin", Version: c.cfg.Version},
	}, &init); err != nil {
		return fmt.Errorf("initialize: %w", deadlineHint(err, "answer initialize"))
	}
	c.mu.Lock()
	c.agentInfo = init.AgentInfo
	c.loadable = init.AgentCapabilities != nil && init.AgentCapabilities.LoadSession
	if init.AgentCapabilities != nil && init.AgentCapabilities.PromptCapabilities != nil {
		c.promptCaps = *init.AgentCapabilities.PromptCapabilities
	}
	c.moreDirs = init.AgentCapabilities != nil && init.AgentCapabilities.SessionCapabilities != nil &&
		init.AgentCapabilities.SessionCapabilities.AdditionalDirectories != nil
	c.steering = steeringSupported(init.Meta)
	c.traceV = TraceVersion(init.Meta)
	c.authMethods = init.AuthMethods
	c.initialized = true
	c.mu.Unlock()
	c.noteAccountCaps(init.AgentCapabilities) // auth/status, quota/status (accountclient.go)
	if init.ProtocolVersion != ProtocolVersion {
		c.logf("agent speaks protocol version %d, we speak %d — continuing", init.ProtocolVersion, ProtocolVersion)
	}
	// No authenticate call: the CLI authenticates itself from its own $HOME
	// (in xbind the same per-user home a shell terminal gets), so a login
	// done once in a terminal serves every agent session. If the home holds
	// no login, session/new returns -32000 and we surface how to sign in
	// (an embedder may sign in through the agent instead: Authenticate).
	err := c.openSession(ctx)
	if err != nil && c.awaitsKey() && IsAuthRequired(err) {
		// it reads no key from its environment at start: handed over through
		// its own API-key method (credential.go), the session opens now
		if c.keySignIn(ctx, err) {
			err = c.openSession(ctx)
		} else {
			c.refusedCredential("the agent took no saved key: " + err.Error())
		}
	}
	if err == nil {
		c.askAccount() // its account and plan usage, once (accountclient.go)
	}
	return err
}

// openSession is session/new (or session/load for cfg.ResumeID), then the
// requested mode and options; idle once open.
func (c *Client) openSession(ctx context.Context) error {
	var sess SessionNewResult
	dirs := c.sessionDirs()
	if c.cfg.ResumeID != "" {
		// resume: reopen the agent's earlier session — it streams the prior
		// turns back as session/update (they land in the log like live ones,
		// Wire.Replay set), then the session continues. Only an agent that
		// said loadSession.
		if !c.loadable {
			return ErrResumeUnsupported
		}
		var ld SessionLoadResult
		c.replaying.Store(true) // cleared by the read loop on the load's answer
		err := c.withMeta(func(meta map[string]any) error {
			return c.conn.CallCtx(ctx, MSessionLoad, SessionLoadParams{SessionID: c.cfg.ResumeID, Cwd: c.cfg.Cwd, AdditionalDirectories: dirs,
				MCPServers: c.mcpServers(), Meta: meta}, &ld)
		})
		if err != nil {
			c.replaying.Store(false)
			if re := (*Error)(nil); errors.As(err, &re) && !IsAuthRequired(err) && !IsAuthRefused(err) {
				// the agent's own answer, not a sign-out: what it reopens from wasn't there for it
				return fmt.Errorf("session/load: %w — %w", err, ErrNotReopened)
			}
			return fmt.Errorf("session/load: %w", c.authHint(deadlineHint(err, "reopen the session")))
		}
		sess = SessionNewResult{SessionID: c.cfg.ResumeID, Modes: ld.Modes, ConfigOptions: ld.ConfigOptions}
	} else if err := c.withMeta(func(meta map[string]any) error {
		return c.conn.CallCtx(ctx, MSessionNew, SessionNewParams{Cwd: c.cfg.Cwd, AdditionalDirectories: dirs, MCPServers: c.mcpServers(), Meta: meta}, &sess)
	}); err != nil {
		return fmt.Errorf("session/new: %w", c.authHint(deadlineHint(err, "open a session")))
	}
	c.mu.Lock()
	c.sessionID = sess.SessionID
	c.modes = sess.Modes
	c.options = sess.ConfigOptions
	c.mu.Unlock()
	// No mode asked for is the catalog's default, set as any other: the
	// adapter's own pick is not it (claude-agent-acp 0.117.1 opens a new
	// session in "auto", which lets a model decide its asks, where the
	// catalog's default asks before acting). A provider with no default
	// (opencode, gemini, one the catalog lacks) opens as it opens itself.
	want := c.cfg.Mode
	if want == "" {
		want = c.cfg.Provider.DefaultMode
	}
	if want != "" && (sess.Modes == nil || sess.Modes.CurrentModeID != want) && !modeOptionIs(sess.ConfigOptions, want) {
		frames := c.modeFramesNow()
		if err := c.conn.Call(MSessionSetMode, SetModeParams{SessionID: sess.SessionID, ModeID: want}, nil); err != nil {
			if c.cfg.Strict { // not "in the agent's own mode instead"
				return fmt.Errorf("the session can't be put in mode %s (%v): it isn't started in another", want, err)
			}
			c.logf("set_mode %s: %v", want, err)
		} else if !c.tookMode(want, frames) {
			got := c.Mode()
			c.logf("set_mode %s: the agent is in %s instead", want, got)
			if c.cfg.Strict && !c.cfg.Provider.Safe(got) { // a mode the catalog can't vouch for: default-deny
				return fmt.Errorf("the session can't be put in mode %s: the agent is in %s instead", want, got)
			}
		}
	}
	// requested settings (a model, an effort) — applied after the CLI has
	// loaded its own config, so they win over the home's defaults
	for _, id := range sortedOptionIDs(c.cfg.Options) {
		if cur, ok := c.option(id); !ok || cur.CurrentValue == c.cfg.Options[id] {
			if !ok {
				c.logf("option %s: the agent does not offer it", id)
			}
			continue
		} else if c.cfg.Strict && cur.Category != "model" && cur.Category != "thought_level" {
			return fmt.Errorf("option %s (category %q) is not one this session may be started with: only a model and a thinking level are", id, cur.Category)
		} else if cur.Category == "mode" && c.cfg.SkipModeOptions {
			c.logf("option %s: it is the agent's mode — not set as an option", id)
			continue
		}
		if err := c.setOption(ctx, id, c.cfg.Options[id]); err != nil {
			c.logf("set option %s=%s: %v", id, c.cfg.Options[id], err)
		}
	}
	c.setStatus(StatusIdle, "")
	return nil
}

// sessionDirs are Config.Dirs for session/new and session/load: nil for an
// agent that didn't advertise additionalDirectories (an agent may refuse a
// field it doesn't know), which the log says once.
func (c *Client) sessionDirs() []string {
	if len(c.cfg.Dirs) == 0 {
		return nil
	}
	c.mu.Lock()
	more := c.moreDirs
	c.mu.Unlock()
	if !more {
		c.logf("the agent takes no additional directories: %d not sent", len(c.cfg.Dirs))
		return nil
	}
	return append([]string(nil), c.cfg.Dirs...)
}

// mcpServers is Config.MCPServers for session/new and session/load: a list,
// never null (the field is required), and no server's args or env null
// either (an agent may refuse a null where the schema says array).
func (c *Client) mcpServers() []any {
	out := make([]any, 0, len(c.cfg.MCPServers))
	for _, s := range c.cfg.MCPServers {
		if s.Args == nil {
			s.Args = []string{}
		}
		if s.Env == nil {
			s.Env = []EnvVar{}
		}
		out = append(out, s)
	}
	return out
}

// modeOptionIs: the session has no modes of its own, and its config option
// of category mode is already at mode.
func modeOptionIs(opts []ConfigOption, mode string) bool {
	for _, o := range opts {
		if o.Category == "mode" && optionOffers(o, mode) {
			return o.CurrentValue == mode
		}
	}
	return false
}

// optionOffers: value is one of o's values.
func optionOffers(o ConfigOption, value string) bool {
	for _, v := range o.Options {
		if v.Value == value {
			return true
		}
	}
	return false
}

// option finds one of the agent's config options by id.
func (c *Client) option(id string) (ConfigOption, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, o := range c.options {
		if o.ID == id {
			return o, true
		}
	}
	return ConfigOption{}, false
}

// setOption is the wire call, bounded by ctx; the response carries the
// refreshed list.
func (c *Client) setOption(ctx context.Context, id, value string) error {
	c.mu.Lock()
	sid := c.sessionID
	c.mu.Unlock()
	var res SetConfigResult
	if err := c.conn.CallCtx(ctx, MSessionSetConfig, SetConfigParams{SessionID: sid, ConfigID: id, Value: value}, &res); err != nil {
		return err
	}
	c.mu.Lock()
	if len(res.ConfigOptions) > 0 {
		c.options = res.ConfigOptions
	} else { // an agent that answers {} — apply locally
		for i := range c.options {
			if c.options[i].ID == id {
				c.options[i].CurrentValue = value
			}
		}
	}
	c.mu.Unlock()
	return nil
}

// SetOption changes a session setting for the clients: the refreshed
// options ride a status event. ctx bounds the agent's answer.
func (c *Client) SetOption(ctx context.Context, id, value string) error {
	if _, ok := c.option(id); !ok {
		if id == "mode" && c.hasMode(value) { // no "mode" config option: the older session/set_mode
			return c.setModeLive(ctx, value)
		}
		return fmt.Errorf("the agent offers no option %q", id)
	}
	if err := c.setOption(ctx, id, value); err != nil {
		return err
	}
	c.emit(c.optionsEvent())
	return nil
}

func (c *Client) hasMode(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.modes == nil {
		return false
	}
	for _, m := range c.modes.AvailableModes {
		if m.ID == id {
			return true
		}
	}
	return false
}

// setModeLive switches the permission mode mid-session (session/set_mode)
// and tells the clients through a status {currentMode}.
func (c *Client) setModeLive(ctx context.Context, mode string) error {
	c.mu.Lock()
	sid := c.sessionID
	c.mu.Unlock()
	frames := c.modeFramesNow()
	if err := c.conn.CallCtx(ctx, MSessionSetMode, SetModeParams{SessionID: sid, ModeID: mode}, nil); err != nil {
		return err
	}
	if c.tookMode(mode, frames) {
		c.emit(c.partialStatus(map[string]any{"currentMode": mode}))
	}
	return nil
}

func (c *Client) modeFramesNow() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.modeFrames
}

// tookMode records mode as the session's after the agent answered a
// session/set_mode for it — unless the agent reported its mode in a
// current_mode_update while the call was out (frames: the count before it
// was sent): that is the mode in effect, which need not be the one asked
// for (claude-agent-acp 0.117.1 answers "auto" on a model without it with
// "acceptEdits", reported before its answer). It reports whether the
// session is in mode now.
func (c *Client) tookMode(mode string, frames uint64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.modeFrames != frames && c.modes != nil && c.modes.CurrentModeID != mode {
		return false
	}
	if c.modes != nil {
		c.modes.CurrentModeID = mode
	}
	// an agent that speaks its modes as a config option of category mode
	// (opencode) takes set_mode too: its option says so now
	for i := range c.options {
		if c.options[i].Category == "mode" && optionOffers(c.options[i], mode) {
			c.options[i].CurrentValue = mode
		}
	}
	return true
}

// optionsEvent is a status event with the current options.
func (c *Client) optionsEvent() Event {
	c.mu.Lock()
	opts := append([]ConfigOption(nil), c.options...)
	c.mu.Unlock()
	return c.partialStatus(map[string]any{"options": opts})
}

// steeringSupported reads initialize's _meta.steering.supported (the
// steering extension's advertisement: claude-agent-acp, codex-acp).
func steeringSupported(meta map[string]any) bool {
	st, _ := meta["steering"].(map[string]any)
	ok, _ := st["supported"].(bool)
	return ok
}

// signedOut: initialize answered, no session, the agent said it is not
// signed in — what Authenticate recovers from (ClientOptions.AwaitLogin).
func (c *Client) signedOut() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.initialized && c.sessionID == "" && c.authNeeded
}

func sortedOptionIDs(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// deadlineHint names a handshake timeout for the operator.
func deadlineHint(err error, what string) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("the agent did not %s within %s — its log (GET …/log) has the adapter's output", what, handshakeTimeout)
	}
	return err
}

// authError is the agent's auth-required error with the person's next step:
// its text is the hint, and it unwraps to the agent's *Error.
type authError struct {
	text string
	err  *Error
}

func (e *authError) Error() string { return e.text }
func (e *authError) Unwrap() error { return e.err }

// authHint turns the agent's -32000 — or its word that the vendor refused
// its credential (IsAuthRefused) — into the person's next step
// (ClientOptions.AuthHint, else how to sign the CLI in) and marks the
// session signed out; any other error is returned as is.
func (c *Client) authHint(err error) error {
	var re *Error
	if !(IsAuthRequired(err) || IsAuthRefused(err)) || !errors.As(err, &re) {
		return err
	}
	c.mu.Lock()
	c.authNeeded = true // signed out until a turn succeeds (prompt.go)
	c.mu.Unlock()
	if !c.awaitsKey() { // the agent refused while it held the host's credential (credential.go)
		c.refusedCredential(re.Message)
	}
	hint := defaultAuthHint
	if c.opts.AuthHint != nil {
		hint = c.opts.AuthHint
	}
	return &authError{text: hint(c.cfg, re.Message), err: re}
}

// defaultAuthHint is the agent's message and the one sign-in sentence
// (authstate.go).
func defaultAuthHint(cfg Config, msg string) string { return msg + ": " + cfg.Provider.SignInHint("") }

// withMeta opens a session with the provider's _meta, and once more without
// the settings in it for a Claude Code that takes none: the adapter refuses
// the whole session then ("… is too old: it cannot take a session's MCP
// servers and settings over stdin"), where CLAUDE_CODE_EXECUTABLE names one
// before 2.1.328. What the settings say is worth less than the session.
func (c *Client) withMeta(open func(meta map[string]any) error) error {
	meta := c.cfg.Provider.SessionMeta
	err := open(meta)
	if err == nil || !strings.Contains(err.Error(), "settings over stdin") {
		return err
	}
	cc, _ := meta["claudeCode"].(map[string]any)
	opts, _ := cc["options"].(map[string]any)
	if _, has := opts["settings"]; !has {
		return err
	}
	opts = maps.Clone(opts)
	delete(opts, "settings")
	cc, meta = maps.Clone(cc), maps.Clone(meta)
	cc["options"], meta["claudeCode"] = opts, cc
	c.logf("this Claude Code takes no settings of a session's: opened without them (%v)", err)
	return open(meta)
}
