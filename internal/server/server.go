// Package server is xbind's front door: route table, auth middleware, login
// flow, static component serving (with the single sanctioned HTML transform),
// and the /api/xbin/* core API. Endpoint reference: docs/protocol.md.
package server

import (
	"bufio"
	"context"
	"html"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xbin-dev/xbin/internal/agentprefs"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/branding"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/harness"
	"github.com/xbin-dev/xbin/internal/httpgz"
	"github.com/xbin-dev/xbin/internal/mcpclient"
	"github.com/xbin-dev/xbin/internal/preview"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/signins"
	"github.com/xbin-dev/xbin/internal/tempdemo"
	"github.com/xbin-dev/xbin/internal/term"
	"github.com/xbin-dev/xbin/internal/util"
	"github.com/xbin-dev/xbin/internal/webfetch"
	"github.com/xbin-dev/xbin/internal/wssettings"
)

type Server struct {
	Reg  *registry.Registry
	Auth *auth.Auth
	Hub  *events.Hub
	Term *term.Manager
	// AppTunnel is the xbin app's iroh tunnel (tunnelgate.go, D204); nil: none.
	AppTunnel AppTunnel

	WebFS      fs.FS    // core elements + vendored deps, served at /vendor/
	vendorSums sync.Map // WebFS path → its content hash (vendor.go: the ETag, a font's version)
	DocsFS     fs.FS    // builder docs, served at /docs/
	Version    string   // the running xbind build id (commit/describe), for /status
	// Brand is the workspace's title + icon (D76, branding.go): what an admin
	// set from the admin tile, shown by the shell and the sign-in pages. nil
	// (tests) = xbin's own.
	Brand *branding.Store
	// Settings is the workspace settings file (D175, wssettings.go); nil = none.
	Settings *wssettings.Store
	// AdminFrameDriver is the person the admin tile's frame stands in for
	// (the broker's); nil: none does. imports.allowHosts is written by them.
	AdminFrameDriver func(auth.Principal) (auth.Principal, bool)
	// Delegation is what xbind keeps for people's workspace agents — the
	// switches, approvals, change sets and the audit log (delegate.go;
	// internal/delegation); nil = the closed state: nothing is approved.
	Delegation *delegation.Store
	// a plan's lines that wait (planwait.go): the people who have one, and
	// the lock under which one is applied or ended — at most once
	waitMu      sync.Mutex
	waitUsers   map[string]bool
	waitsLoaded bool
	// PlanStarter, when set, opens the session of a plan's agent.start
	// line in place of POST /term/sessions — after every check of the line
	// passed (a workspace without terminals: tests of plans). → the
	// session's id, or the refusal's status and words.
	PlanStarter func(ctx context.Context, p auth.Principal, body []byte) (session string, status int, refusal string)
	// AgentPolicy answers the orgs' agent rules and people's agent
	// preferences for the delegate gate; nil refuses (delegation.NoPolicy).
	AgentPolicy delegation.Policy
	// AgentPush tells a person, on their devices, about their workspace
	// agent: something waits for them (a request, a change set) — one
	// notification a thing, in xbind's words (delegatepush.go, D241).
	// sent: it went to at least one device; limited: over the push plane's
	// own limit. nil = no push.
	AgentPush func(user string, n AgentPush) (sent, limited bool)
	// AgentClear takes back what such notifications said: the things they
	// were about no longer wait (decided, withdrawn, expired). nil = none.
	AgentClear func(user string, collapses []string, badge int)
	// AgentChanged says a person's agent picture may have changed (what
	// waits, what runs, the switches): the push plane's Live Activity reads
	// it again (AgentPicture). nil = nobody follows it.
	AgentChanged func(user string)
	// AgentWorked says a person's workspace agent called its model (the LLM
	// connector's holder rule): its turn runs. nil = nobody follows it.
	AgentWorked func(user string)
	// ChangeSets previews admin change-set operations (changeset.go: the
	// broker's); nil = change sets can't be proposed.
	ChangeSets ChangePreviewer
	// PeopleChanged, if set, is what an access change made here ends with
	// (the broker's usersEvent): who gets a workspace agent is access
	// (agentwho.go).
	PeopleChanged func()
	// AgentHeld, if set, says why the agent can't run right now ("" when it
	// can): kind "older" (its data was written by a newer xbin), "locked"
	// (the vault is locked: people's partitions can't open) or
	// "unavailable", with xbind's reason. GET /delegate/state answers it as
	// held, for the chrome's state in place of the page (agentwho.go).
	AgentHeld func() (kind, why string)
	// AgentHolder, if set, names the sealed component whose page is people's
	// workspace agent in this workspace ("" none): what GET /delegate/state
	// answers as agent — the frame xbin's chrome puts below its header
	// (agentpage.go, D232). Boot's assignment, from the sealed-component
	// table; nil: this xbind ships no agent.
	AgentHolder func() string
	// HostAgent, if set, answers the host's rule for workspace agents (the
	// deployment file's workspaceAgent key; agenthost.go, D237); nil: none.
	HostAgent func() HostAgentRule
	// HostAgentFile keeps what the host's rule wrote, to take back exactly
	// that when the rule changes (agenthost.go); "" = in memory alone.
	HostAgentFile string
	hostRec       *hostAgentRecord // its contents, guarded by hostAgentMu
	// DelegationDev: xbind runs with --dev or --no-auth. Approving admin
	// change sets then needs no recent sign-in, and under --no-auth — where
	// nobody signs in — the implicit owner answers for the person a
	// delegation route names (delegateapi.go). Never set in production.
	DelegationDev bool
	delegateRT    delegateRuntime // the gate's rate limit and running calls
	dpush         delegatePushes  // the workspace agent's notifications: held, sent, cleared (delegatepush.go)
	mcpExt        mcpExtRuntime   // xbind's sessions with outside MCP servers (mcpext.go)
	docsIx        docsIndex       // the docs search index, built at first use (docsapi.go)
	// delegationGate is the off-switch check (SetDelegationGate, DelegationOff)
	delegationGate func(holder, user string) error
	// AgentPrefs is the people's agent preferences (D229, agentprefsapi.go);
	// nil = none.
	AgentPrefs *agentprefs.Store
	// Signins is the coding-agent sign-ins xbind holds for each person, and
	// SigninFlows the guided sign-ins under way (D230, agentsignins.go);
	// nil = none. SigninsAvail answers whether this xbind keeps any (it
	// needs sandboxes, a development workspace excepted); nil = it does.
	Signins      *signins.Store
	SigninFlows  *signins.Flows
	SigninsAvail func() SigninsAvailability
	Harnesses    *harness.Service          // the coding agents' managed versions (D339, harnessapi.go); nil-safe: unavailable
	AdminShell   func(auth.Principal) bool // the broker's: the shell an admin drives, which posts an alert's dismissal with its own token
	// SigninSourcePlanned is the broker's: where the code of a tile a plan
	// is about to create at path for owner comes from, for user (D230).
	SigninSourcePlanned func(user, path, owner string) signins.Source
	// AgentLevel answers the level of a tile's API a person's workspace
	// agent may use as it is in force (the broker's: the manifest's, never
	// above what was last approved), and the raise its manifest asks for;
	// nil: the manifest's own value.
	AgentLevel func(c *registry.Component) (inForce, requested string)
	// AgentWorld answers tiles' orgs, the orgs' model rules, the connection
	// view and the screens for agent sessions (the broker); nil: no orgs.
	AgentWorld AgentWorld
	// HolderNotify tells a holder's backend, in its person's partition, that
	// something it waits on changed (kind, id only); nil: nobody is told.
	HolderNotify func(holder, user, kind, id string)
	// WebFetch is the fetcher a workspace agent's web reads go through
	// (delegateweb.go): nil is the real one; tests give a resolver and a
	// local server's address. Its Check is always the server's.
	WebFetch *webfetch.Fetcher
	// MCPClient is the client outside MCP servers are spoken to with
	// (mcpext.go, D240): nil is the real one; tests give a resolver and
	// their server's CA.
	MCPClient *mcpclient.Client
	// OwnHost reports a hostname this workspace's tiles are published at
	// (ingress): a workspace agent's fetch never names one. nil: none.
	OwnHost func(host string) bool

	// ComponentAPI serves /api/<component-path>/… (runner-backed reverse
	// proxy). The request it receives has the caller principal in context.
	ComponentAPI http.Handler
	// SealedGateOff switches the sealed route gate (sealedclass.go) off.
	// Tests only: the gate is the early answer, never the boundary, and the
	// boundary is tested without it. Nothing sets it from a flag, a file or
	// the environment.
	SealedGateOff bool
	// TempDemo: a temporary demo workspace's state (firstrun_demo.go, D304); nil: not one.
	TempDemo *tempdemo.State
	// BackendState answers a tile's primary backend's state for /components
	// (D196: idle, building, starting, healthy, failed; "" when never run).
	// nil (tests): no row carries one.
	BackendState func(tile string) string
	// TileBackend answers the runner's row of a tile's primary backend for
	// GET /delegate/tile (D246) — false while none runs. nil (tests): the
	// read says nothing of a backend.
	TileBackend func(tile string) (TileBackendRow, bool)
	// AgentModelWindow answers the model the workspace agent's role resolves
	// to and its context window (0 unknown) — for the admin's view of the
	// context budget (D246, delegatebudget.go). nil: not said.
	AgentModelWindow func(ctx context.Context) (model string, window int)

	// Pol is what the broker decides for the server (see Policy): admin
	// status, tile owners, bus visibility, interface meta, sandbox tokens,
	// code grants on the static plane. Installed by the broker at boot
	// (InstallPolicy); nil ⇒ NoopPolicy, the single-user server.
	Pol Policy

	// Overlay is a directory whose files shadow the workspace's on the /c/
	// static plane (--dev-overlay, dev only): `make dev` points it at the
	// repo's workspace-template/ so the shell and admin tile are served from
	// source without copying them into devws/. Serve-only — manifests
	// (xbin.json, scope.json) are never overlaid, because the registry reads
	// the real tree and an overlaid manifest would disagree with grants,
	// chrome and inject state. Empty = off.
	Overlay string

	// TrustedProxies are the reverse-proxy IPs/CIDRs whose X-Forwarded-For
	// header is honored when resolving client IPs (login throttle, session
	// IP attribution, the /c/ warm-IP gate). Empty = trust nobody: the peer
	// IP is always authoritative.
	TrustedProxies []netip.Prefix

	// ExternalURL is the console's public base URL (--external-url), e.g.
	// https://xbin.corp.example — the stable address an OIDC redirect URI is
	// registered under; also preferred for printed login/invite links. Empty
	// on tunnel-only deployments (SSO then refuses to start).
	ExternalURL string

	// TileAssets is the tile asset gating mode (--tile-assets, tileassets.go):
	// "" or "legacy" (today's credential-less subresource rule), "tokens"
	// (path-scoped asset tokens) or "origins" (a per-tile origin under
	// TilesDomain, tileorigin.go). TilesDomain is the parent domain of the
	// tile origins (--tiles-domain, optionally with a :port).
	TileAssets  string
	TilesDomain string

	// LLMKey resolves an LLM key to the marker principal its request runs
	// as (llmkey.go); installed by the LLM connector, nil = no key is valid.
	LLMKey func(token string) (auth.Principal, bool)

	// OnDeviceSignedOut, if set, is called after an enrolled device's app
	// session signed itself out (POST /logout with its bearer,
	// devicelogin.go), so per-device state — its push registration — ends
	// with it. Installed at boot.
	OnDeviceSignedOut func(userID, deviceID string)
	// OnOwnerTokenRotated, if set, is called after the owner token was
	// rotated (POST /auth-rotate-token): what devices registered with the old
	// token — the owner's push registrations — ends with it.
	OnOwnerTokenRotated func()

	// SSO runtime state (sso.go): the cached discovered OIDC issuer and the
	// boot-random HMAC key signing the one-shot login-state cookie.
	ssoMu       sync.Mutex
	ssoProv     *ssoProvider
	ssoStateKey []byte

	// Preview renders pages as a person sees them (preview.go); nil = off.
	Preview     *preview.Service
	previewBase string

	apiMux        *http.ServeMux // /api/xbin/… extensions (broker, grants, vault)
	apiPatterns   []string       // every RegisterAPI pattern, in order (the route inventory)
	corePatterns  []string       // the top-level mux patterns Handler mounted
	loginThrottle *loginThrottle
	demoMu        sync.Mutex // one demo account is made, once (firstrun_demo.go)

	// publicAPI: RegisterPublicAPI patterns, reached without a principal
	// (devicelogin.go).
	publicAPI map[string]bool
}

// RegisterAPI mounts a handler under /api/xbin/. Pattern is a ServeMux
// pattern rooted at "/" (e.g. "GET /kv/{res}/{key...}"). Called before Start.
func (s *Server) RegisterAPI(pattern string, h http.HandlerFunc) {
	if s.apiMux == nil {
		s.apiMux = http.NewServeMux()
	}
	s.apiMux.HandleFunc(pattern, h)
	s.apiPatterns = append(s.apiPatterns, pattern)
}

// APIRoutes returns every pattern mounted with RegisterAPI so far, in
// registration order — the inventory the route-drift test
// (internal/apicheck) reconciles against openapi.go and the protocol
// reference (docs/protocol.md and its topic pages, docs/protocol/*.md).
func (s *Server) APIRoutes() []string { return slices.Clone(s.apiPatterns) }

// CoreRoutes returns the top-level mux patterns the last Handler() call
// mounted (login, /c/, /vendor/, /docs/, /api/, the WebSockets).
func (s *Server) CoreRoutes() []string { return slices.Clone(s.corePatterns) }

func (s *Server) Handler() http.Handler {
	s.loginThrottle = newLoginThrottle()
	mux := http.NewServeMux()
	s.corePatterns = nil
	handle := func(pattern string, h http.Handler) {
		s.corePatterns = append(s.corePatterns, pattern)
		mux.Handle(pattern, h)
	}
	handleFunc := func(pattern string, h http.HandlerFunc) { handle(pattern, h) }

	handleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	handleFunc("GET /login", s.handleLogin)
	handleFunc("POST /login", s.handleLogin)
	handleFunc("POST /login/invite", s.handleInviteRedeem)
	handleFunc("GET /login/sso", s.handleSSOStart)             // SSO: to the IdP (sso.go)
	handleFunc("GET /login/sso/callback", s.handleSSOCallback) // SSO: back from it
	handleFunc("POST /logout", s.handleLogout)
	s.registerDeviceLogin(handleFunc) // device + app sign-in (devicelogin.go)

	handle("GET /{$}", s.authed(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// the shell, with the link's query: /?tile=…&session=… is how /xbin/agent opens a session (D267's Sign in…)
		to := "/c/root/"
		if r.URL.RawQuery != "" {
			to += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, to, http.StatusFound)
	})))

	handle("/c/", s.withAssetTokens(s.authedStatic(http.HandlerFunc(s.handleComponentStatic))))
	// /vendor/ is UNAUTHENTICATED on purpose: it's xbind's own shipped code
	// (core elements, vendored libs — public by nature), and sandboxed/
	// credential-less tile frames must load xbin-client.js, lit, and
	// theme.css as bare subresources, which carry no credentials by design.
	handle("GET /vendor/", http.HandlerFunc(s.handleVendor))
	handle("GET /docs/", s.authed(http.HandlerFunc(s.handleDocs)))
	handle("GET "+PersonPagePath, s.authed(http.HandlerFunc(s.handlePersonPage)))     // the partitions page, top-level only (personpage.go)
	handle("GET "+LimitsPagePath, s.authed(http.HandlerFunc(s.handleLimitsPage)))     // the tile limits page, likewise (limitspage.go)
	handle("GET "+DevicesPagePath, s.authed(http.HandlerFunc(s.handleDevicesPage)))   // the devices page (devicespage.go, D204)
	handle("GET "+SystemPagePath, s.authed(http.HandlerFunc(s.handleSystemPage)))     // the system components page (systempage.go, D227)
	handle("GET "+LLMPagePath, s.authed(http.HandlerFunc(s.handleLLMPage)))           // the LLM connector's page (llmpage.go, D226)
	handle("GET "+AgentPagePath, s.authed(http.HandlerFunc(s.handleAgentPage)))       // the workspace agent's chrome (agentpage.go, D232)
	handle("GET "+SettingsPagePath, s.authed(http.HandlerFunc(s.handleSettingsPage))) // the settings window as a page (settingspage.go, D341)

	handle("/api/", s.authedAPI(http.HandlerFunc(s.handleAPI)))

	handle("GET /ws/term", s.authedTerminal(http.HandlerFunc(s.Term.ServeWS)))
	handle("DELETE /ws/term", s.authedTerminal(http.HandlerFunc(s.handleTermKill)))
	handle("DELETE /ws/term/env", s.authedTerminal(http.HandlerFunc(s.handleTermReset)))
	handle("GET /ws/term/env", s.authedTerminal(http.HandlerFunc(s.handleTermEnv)))
	handle("GET /ws/events", s.authed(http.HandlerFunc(s.handleEventsWS)))

	s.registerCoreAPI()
	s.registerPreviewAPI() // previews (preview.go, D234)
	s.registerBrandingAPI()
	// gzip for what asks for it (D303); not on the gateway socket, where a tile's backend is a process on this host
	return logRequests(httpgz.Handler(s.tunnelGate(s.tileOrigins(nullOriginCORS(mux))), auth.OnGateway)) // tunnelgate.go: the app tunnel (D204)
}

// nullOriginCORS lets sandboxed tile frames talk to their APIs at all. A
// fetch() from an opaque origin sends Origin: null, and without CORS headers
// the browser blocks the response (and preflights any request carrying the
// frame-token header) — so without this, xbin.fetch fails outright in every
// sandboxed tile. Granting ACAO:null is safe here: tile requests carry no
// ambient credentials (the cookie is dropped from tile contexts; a genuinely
// cross-site caller's cookie isn't sent under SameSite=Lax), so the frame
// token remains the only way to read anything — as designed (ND8).
//
// A tile page that speaks MCP to a bound provider (the builtin chat tile's
// streamable-HTTP client) sends the protocol's own headers after its
// initialize — Mcp-Session-Id, MCP-Protocol-Version, and Last-Event-ID to
// resume a stream — and reads the session id the server answers with: the
// preflight allows them and the answer exposes that one.
func nullOriginCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") != "null" {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Vary", "Origin")
		w.Header().Set("Access-Control-Allow-Origin", "null")
		w.Header().Set("Access-Control-Expose-Headers", "Mcp-Session-Id, "+SealedReloadHeader)
		if r.Method == http.MethodOptions {
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, "+auth.FrameTokenHeader+", Mcp-Session-Id, MCP-Protocol-Version, Last-Event-ID, "+SealedCodeHeader)
			w.Header().Set("Access-Control-Max-Age", "600")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// authed requires any valid principal and stores it in the request context.
// An unauthenticated browser navigation is redirected to the login page; API
// clients get a 401.
//
// Browser-plane isolation (plans/auth.md §6): the session cookie proves the
// HUMAN, and humans act from chrome (the shell, chrome-flagged components) —
// never from inside a tile frame. A request showing the opaque-origin tile
// fingerprint (Fetch Metadata) has its cookie dropped before resolution, so
// a tile omitting its frame token cannot ride the ambient cookie into other
// tiles' APIs or admin endpoints.
func (s *Server) authed(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if auth.TileContext(r) {
			r = auth.WithoutCookie(r)
		}
		p, ok, why := s.Auth.Authenticate(r)
		if !ok {
			if why != auth.RefuseNone { // the app tunnel's transport gate (tunnelgate.go)
				writeTunnelRefusal(w, why)
				return
			}
			if r.Method == http.MethodGet && strings.Contains(r.Header.Get("Accept"), "text/html") {
				http.Redirect(w, r, loginURLFor(r), http.StatusFound) // a deep-link page carries ?next= (loginnext.go)
				return
			}
			if onLLMPlane(r) { // OpenAI clients show an OpenAI-shaped error (llmkey.go)
				writeLLMUnauthorized(w, "no valid credential: the LLM connector takes an xbin sign-in, a bound tile's credential or an LLM key")
				return
			}
			http.Error(w, "unauthorized — sign in at /login", http.StatusUnauthorized)
			return
		}
		if s.admit(w, r, p) {
			next.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), p)))
		}
	})
}

// admit is what authed asks of a principal once a credential resolved to
// it, before anything serves the request: false when it answered r itself
// (a refusal).
func (s *Server) admit(w http.ResponseWriter, r *http.Request, p auth.Principal) bool {
	// An admin viewing as a user reads everything the user reads and
	// changes nothing (impersonate.go).
	if p.ReadOnly() && !readOnlyAllowed(r, p) {
		refuseReadOnly(w, r)
		return false
	}
	if s.sealedViewAs(r, p) { // a view-as session opens nothing of a sealed component (sealed.go)
		refuseSealedViewAs(w, r)
		return false
	}
	// A sealed component's page holds a viewer's token: its own backend
	// and nothing of xbind's or another tile's (sealed.go).
	if SealedViewer(p) && !s.sealedViewerAllowed(r, p) {
		refuseSealedViewer(w, r, p)
		return false
	}
	return true
}

// ServeAPIAs serves r, a request for xbind's own API (/api/xbin/…), as p —
// exactly as the API serves it once a credential authenticated as p: the
// admission authed makes, then every gate and handler behind /api/. It is
// for xbind's own callers acting for a credential they hold, never a wider
// one: the door's tools (D343) pass what the agent session's terminal
// token authenticates as at that moment (auth.TerminalPrincipal), so a tool
// is judged as the same `bx` command from that session. Nothing in r
// authenticates it: its credentials are ignored, and so is any X-XBin-*
// header it carries.
func (s *Server) ServeAPIAs(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	if !strings.HasPrefix(r.URL.Path, "/api/xbin/") {
		WriteError(w, http.StatusBadRequest, "ServeAPIAs serves xbind's own API (/api/xbin/…) only")
		return
	}
	for k := range r.Header {
		if k == "Authorization" || k == "Cookie" || strings.HasPrefix(http.CanonicalHeaderKey(k), "X-Xbin-") {
			r.Header.Del(k)
		}
	}
	if s.admit(w, r, p) {
		s.handleAPI(w, r.WithContext(auth.WithPrincipal(r.Context(), p)))
	}
}

// authedStatic is authed for the /c/ static plane, with one addition: a
// credential-less request carrying the opaque-origin Fetch-Metadata
// fingerprint of a sandboxed tile subresource load (module scripts, CSS,
// images — no cookie, no Referer, no attachable headers) is let through
// with an empty principal — but only from a recently-authenticated source
// IP, since the fingerprint alone is spoofable by any non-browser client
// (plans/auth.md §6). handleComponentStatic re-checks the same
// tileSubresource rule as the authorization. Chrome trees always require a
// real principal.
func (s *Server) authedStatic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if auth.TileContext(r) {
			r = auth.WithoutCookie(r)
		}
		p, ok := s.Auth.FromRequest(r)
		if !ok {
			rel := strings.TrimPrefix(r.URL.Path, "/c/")
			_, cleaned, err := util.SafeJoin(s.Reg.Root, rel)
			if err == nil {
				if owner := s.owningComponent(cleaned); !isChrome(owner) && s.tileSubresourceAuthed(r) {
					next.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{})))
					return
				} else if !isChrome(owner) && s.strictAssets() && !isNavigation(r) {
					http.Error(w, strictAssetRefusal, http.StatusUnauthorized)
					return
				}
			}
			if r.Method == http.MethodGet && strings.Contains(r.Header.Get("Accept"), "text/html") {
				http.Redirect(w, r, "/login", http.StatusFound)
				return
			}
			http.Error(w, "unauthorized — sign in at /login", http.StatusUnauthorized)
			return
		}
		if s.sealedViewAs(r, p) { // nor does a view-as session load its page (sealed.go)
			refuseSealedViewAs(w, r)
			return
		}
		// a sealed component's viewer loads its own page's files (sealed.go)
		if SealedViewer(p) && !s.sealedViewerAllowed(r, p) {
			refuseSealedViewer(w, r, p)
			return
		}
		next.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), p)))
	})
}

// authedTerminal additionally requires terminal (root-shell) permission
// (plans/multi-user.md): the root token, admins, or a user explicitly flagged.
func (s *Server) authedTerminal(next http.Handler) http.Handler {
	return s.authed(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := auth.PrincipalOf(r)
		if !p.CanTerminal() {
			http.Error(w, "terminal access is admin-only (root shell)", http.StatusForbidden)
			return
		}
		if p.ReadOnly() { // a shell is a write, whatever the verb
			http.Error(w, readOnlyMsg, http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	}))
}

// handleTermKill ends a terminal session by id (?session=). The UI uses it to
// restart a session under a new network scope (DELETE /ws/term).
func (s *Server) handleTermKill(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("session")
	if !s.Term.CanTouch(id, auth.PrincipalOf(r)) {
		http.Error(w, "session belongs to another user", http.StatusForbidden)
		return
	}
	if id == "" || !s.Term.Kill(id) {
		http.Error(w, "no such session", http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, value string) {
	http.SetCookie(w, &http.Cookie{
		Name: s.Auth.SessionCookieName(r), Value: value, Path: "/", // __Host- in origins mode (auth/tilebinding.go)
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: s.Auth.SessionCookieSecure(r),
		MaxAge: int((30 * 24 * time.Hour).Seconds()),
	})
}

// clearSessionCookie expires the session cookie on r.
func (s *Server) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: s.Auth.SessionCookieName(r), Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: s.Auth.SessionCookieSecure(r)})
}

// handleLogin: GET serves the login page (username/password), and the
// `?token=` bootstrap sets the root/admin cookie. POST authenticates a user.
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if s.Auth.NoAuth() {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	if r.Method == http.MethodPost {
		s.handleLoginPost(w, r)
		return
	}
	if tok := r.URL.Query().Get("token"); tok != "" {
		if s.Auth.TokenLoginDisabled() {
			http.Error(w, "token login is disabled — sign in with your account", http.StatusForbidden)
			return
		}
		if !s.Auth.IsOwnerToken(tok) {
			http.Error(w, "bad token", http.StatusForbidden)
			return
		}
		s.setSessionCookie(w, r, s.linkSession(r, tok)) // the root token as the cookie; a temporary demo's account instead (firstrun_demo.go)
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	if tok := r.URL.Query().Get("invite"); tok != "" {
		s.serveInvitePage(w, r, tok, "")
		return
	}
	if tk := r.URL.Query().Get("impersonate"); tk != "" {
		s.handleImpersonateRedeem(w, r, tk)
		return
	}
	if tk := r.URL.Query().Get("ticket"); tk != "" { // the app's signed-in browser handoff (webticket.go)
		s.handleWebTicketRedeem(w, r, tk)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	s.clearKeptSignedOut(w, r) // reached signed out: nothing kept stays (D299)
	// the workspace's title/icon, or xbin's (D76); the person's theme (D184)
	page := themed(s.brandPage(loginPageHTML, " — sign in"), r)
	// SSO button — rendered only when configured AND startable (external-url
	// set). Label is admin-config, HTML-escaped.
	sso := ""
	if s.SSOReady() {
		sso = `<a class="sso" href="` + html.EscapeString(ssoStartURL(r)) + `">` + html.EscapeString(SSOButtonLabel(s.ssoConfig())) +
			`</a><div class="or">or</div>`
	}
	page = strings.ReplaceAll(page, "{{SSO}}", sso)
	// Callback errors arrive as fixed codes, mapped server-side — never
	// attacker text.
	errHTML := ""
	if msg := ssoErrText(r.URL.Query().Get("sso_err")); msg != "" {
		errHTML = pageAlert("error", html.EscapeString(msg))
	}
	page = strings.ReplaceAll(page, "{{ERR}}", errHTML)
	// SSO-only mode: the form stays (the page can't know who is typing —
	// admins may still use it) but says who it is for.
	note := ""
	if s.Auth.Users != nil && s.Auth.Users.PasswordLoginDisabled() {
		note = pageAlert("info", `Password sign-in is reserved for workspace admins — everyone else uses `+
			html.EscapeString(SSOButtonLabel(s.ssoConfig()))+`.`)
	}
	page = strings.ReplaceAll(page, "{{PWNOTE}}", note+s.demoLoginNote()+loginNextField(r)) // ?next= rides the form (loginnext.go); a demo's way back (firstrun_demo.go)
	_, _ = w.Write([]byte(page))
}

// serveInvitePage renders the set-your-password page for an invite link
// (D22). The token is only VERIFIED here — consumption happens on POST. When
// the visitor is already signed in, the page says so: redeeming replaces the
// current session and consumes the single-use link, so an admin "testing"
// the link they minted shouldn't stumble into burning it.
func (s *Server) serveInvitePage(w http.ResponseWriter, r *http.Request, tok, errMsg string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if s.Auth.Users == nil {
		http.Error(w, "invalid or expired invite", http.StatusForbidden)
		return
	}
	u, ok := s.Auth.Users.InviteUser(tok)
	if !ok {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(themed(s.brandPage(inviteBadHTML, " — invite"), r)))
		return
	}
	page := strings.ReplaceAll(themed(s.brandPage(invitePageHTML, " — welcome"), r), "{{USER}}", htmlEscape(u.ID))
	page = strings.ReplaceAll(page, "{{TOKEN}}", htmlEscape(tok))
	errHTML := ""
	if errMsg != "" {
		errHTML = pageAlert("error", htmlEscape(errMsg))
	}
	page = strings.ReplaceAll(page, "{{ERR}}", errHTML)
	warnHTML := ""
	if p, ok := s.Auth.FromRequest(r); ok && (p.User != nil || p.Owner) {
		who := "the workspace owner"
		if p.User != nil {
			who = htmlEscape(p.User.ID)
		}
		warnHTML = pageAlert("warning", `You are signed in as <b>`+who+
			`</b> — setting this password signs you out and uses up this single-use link. Meant for someone else? Close this page and send them the URL instead.`)
	}
	page = strings.ReplaceAll(page, "{{WARN}}", warnHTML)
	_, _ = w.Write([]byte(page))
}

// handleInviteRedeem consumes an invite: sets the invitee's first password
// and signs them in (D22). Throttled like login; single-use; no self-signup —
// the account already exists, admin-created.
func (s *Server) handleInviteRedeem(w http.ResponseWriter, r *http.Request) {
	if !s.loginThrottle.allow(s.ClientIP(r)) {
		http.Error(w, "too many attempts, slow down", http.StatusTooManyRequests)
		return
	}
	_ = r.ParseForm()
	tok, pass := r.FormValue("invite"), r.FormValue("password")
	if s.Auth.Users == nil || tok == "" {
		http.Error(w, "invalid or expired invite", http.StatusForbidden)
		return
	}
	if pass != r.FormValue("password2") {
		s.serveInvitePage(w, r, tok, "passwords don't match")
		return
	}
	u, err := s.Auth.Users.RedeemInvite(tok, pass)
	if err != nil {
		s.loginThrottle.fail(s.ClientIP(r))
		s.serveInvitePage(w, r, tok, err.Error())
		return
	}
	s.loginThrottle.ok(s.ClientIP(r))
	s.touchLogin(u.ID, "invite")
	s.setSessionCookie(w, r, s.Auth.NewSession(u.ID, s.ClientIP(r)))
	http.Redirect(w, r, "/", http.StatusFound)
}

// touchLogin stamps the last sign-in (admin-console offboarding signal);
// never blocks a login.
func (s *Server) touchLogin(id, via string) {
	if err := s.Auth.Users.TouchLogin(id, via); err != nil {
		slog.Warn("login: last-login stamp failed", "user", id, "err", err)
	}
}

// passwordLoginRefused is the SSO-only mode message (D53): shown only after
// a CORRECT password, so it reveals nothing about unknown accounts.
const passwordLoginRefused = "password sign-in is disabled for this account — use single sign-on"

func (s *Server) handleLoginPost(w http.ResponseWriter, r *http.Request) {
	if !s.loginThrottle.allow(s.ClientIP(r)) {
		http.Error(w, "too many attempts, slow down", http.StatusTooManyRequests)
		return
	}
	_ = r.ParseForm()
	user, pass := r.FormValue("username"), r.FormValue("password")
	if s.Auth.Users == nil {
		http.Error(w, "invalid credentials", http.StatusUnauthorized)
		return
	}
	u, ok := s.Auth.Users.Verify(user, pass)
	if !ok {
		s.loginThrottle.fail(s.ClientIP(r))
		// Generic error — never reveal whether the username exists.
		http.Error(w, "invalid credentials", http.StatusUnauthorized)
		return
	}
	// SSO-only mode: non-admins sign in through the IdP only; admins keep
	// the password as the break-glass path when the IdP is misconfigured.
	if s.Auth.Users.PasswordLoginDisabled() && !u.IsAdmin() {
		http.Error(w, passwordLoginRefused, http.StatusForbidden)
		return
	}
	s.loginThrottle.ok(s.ClientIP(r))
	s.touchLogin(u.ID, "password")
	s.setSessionCookie(w, r, s.Auth.NewSession(u.ID, s.ClientIP(r)))
	http.Redirect(w, r, loginNext(r.FormValue("next")), http.StatusFound)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if s.bearerLogout(w, r) { // the app signing out (devicelogin.go)
		return
	}
	if c, err := s.Auth.SessionCookie(r); err == nil {
		// Signing out of a view-as session returns the admin to themselves
		// rather than to the login page (impersonate.go).
		if restore, owner, ok := s.Auth.StopImpersonation(c.Value); ok {
			if s.restoreAdminCookie(w, r, restore, owner) {
				http.Redirect(w, r, "/", http.StatusFound)
				return
			}
			http.Redirect(w, r, "/login", http.StatusFound)
			return
		}
		s.Auth.DropSession(c.Value)
	}
	s.clearSessionCookie(w, r)
	clearKept(w) // what the browser kept to revalidate goes with the session (D299)
	http.Redirect(w, r, "/login", http.StatusFound)
}

// handleAPI routes /api/xbin/* to the core+extension mux and everything else
// to the component reverse proxy.
func (s *Server) handleAPI(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/")
	if !strings.HasPrefix(rest, util.SealedPrefix) && rest != "xbin" && util.SealedPath(rest) {
		// /api//xbin/<name>/…, /api/./xbin/…: a sealed component's API has
		// one address (util.SealedPath sees every spelling; the proxy
		// would forgive this one)
		WriteError(w, http.StatusBadRequest, sealedSpelling, SealedDocs)
		return
	}
	if s.sealedOwned(rest) && s.ComponentAPI != nil {
		// /api/xbin/<name>/… of a sealed component is its backend's, as
		// /api/<tile>/… is a tile's (sealed.go); no route of xbind's own
		// begins with a sealed name (SealedAPIClash, checked at boot).
		if s.sealedStale(w, r, rest) {
			return // a page of another release's code: told to reload (sealed.go)
		}
		s.ComponentAPI.ServeHTTP(w, r)
		return
	}
	if rest == "xbin" || strings.HasPrefix(rest, "xbin/") {
		r2 := r.Clone(r.Context())
		if !xbinInner(r.URL, r2.URL) {
			http.NotFound(w, r)
			return
		}
		if dotSegment(r2.URL.Path) {
			// encoded (%2E): a plain one never gets here, the outer mux
			// redirects it. Handlers never see "." or ".." as a segment.
			WriteJSON(w, http.StatusBadRequest, map[string]string{
				"error": "the path has an encoded dot segment", "refusal": "invalid"})
			return
		}
		var h http.Handler = s.apiMux
		dep, deny := s.classGate(r2) // non-primary principals: default-deny (deployclass.go)
		if deny == nil {
			r2, deny = s.partitionGate(r2) // a person's partition: default-deny too (partitionclass.go)
		}
		// what a sealed component has no such thing as (sealedclass.go):
		// the same answer whoever asks, so it goes before the others'
		if d := s.sealedGate(r2); d != nil {
			deny = d
		}
		if deny != nil {
			h = deny
		}
		if auth.PrincipalOf(r).Via == "instance" { // a backend's call, which its health check reads (auth/instancecalls.go)
			_, pattern := s.apiMux.Handler(r2)
			defer s.Auth.TrackInstanceCall(r, instanceRoute(r.Method, pattern))()
		}
		if auditable(r.Method, r2.URL.Path) {
			aw := &auditWriter{ResponseWriter: w, status: http.StatusOK}
			h.ServeHTTP(aw, r2)
			// Who changed workspace governance, and did it take. Data-plane
			// writes (prefs/kv) are excluded as noise; see auditable. A
			// view-as session names the admin behind it too, and a tile
			// credential the deployment it acts in, when that isn't main.
			p := auth.PrincipalOf(r)
			args := []any{"who", p.From(), "method", r.Method, "path", r2.URL.Path, "status", aw.status}
			if p.Impersonator != "" {
				args = append(args, "impersonator", p.Impersonator)
			}
			if dep != "" {
				args = append(args, "deployment", dep)
			}
			slog.Info("audit", args...)
			return
		}
		h.ServeHTTP(w, r2)
		return
	}
	if s.ComponentAPI == nil {
		http.Error(w, `{"error":"component backends not enabled"}`, http.StatusNotImplemented)
		return
	}
	s.ComponentAPI.ServeHTTP(w, r)
}

// instanceRoute names a backend's call to xbind's API by its route pattern
// ("PUT /api/xbin/cron/jobs"), never by the path's data (a kv key, a vault
// name): what a failed start's message says the backend was waiting on.
func instanceRoute(method, pattern string) string {
	if pattern == "" {
		return method + " /api/xbin (no such route)"
	}
	if _, p, ok := strings.Cut(pattern, " "); ok {
		return method + " /api/xbin" + p
	}
	return method + " /api/xbin" + pattern
}

// xbinInner sets in's Path and RawPath to what follows /api/xbin in u, both
// cut from the escaped path, so they stay one path. The inner mux routes on
// EscapedPath: a RawPath left as the outer one no longer encodes Path, so it
// would be dropped and an encoded "/" (x%2Fstop) routed as a separator.
// false when the escaped path's first two segments aren't api and xbin (a
// "/" encoded inside the prefix): a 404, as http.StripPrefix answers.
func xbinInner(u, in *url.URL) bool {
	segs := strings.SplitN(u.EscapedPath(), "/", 4) // "", api, xbin, rest
	if len(segs) < 3 || segs[0] != "" {
		return false
	}
	for i, want := range []string{"api", "xbin"} {
		if s, err := url.PathUnescape(segs[i+1]); err != nil || s != want {
			return false
		}
	}
	raw := "/"
	if len(segs) == 4 {
		raw += segs[3]
	}
	p, err := url.PathUnescape(raw)
	if err != nil {
		return false
	}
	in.Path, in.RawPath = p, ""
	if raw != in.EscapedPath() { // only a non-default encoding is kept
		in.RawPath = raw
	}
	return true
}

// dotSegment reports a "." or ".." segment in a decoded path. Before the
// inner path kept its encoding, the inner mux cleaned such a path into a
// redirect, so no /api/xbin handler has ever had to refuse one.
func dotSegment(p string) bool {
	for _, s := range strings.Split(p, "/") {
		if s == "." || s == ".." {
			return true
		}
	}
	return false
}

func (s *Server) handleEventsWS(w http.ResponseWriter, r *http.Request) {
	serveEventsWS(w, r, s.Hub, s.eventFilter(auth.PrincipalOf(r)))
}

// eventFilter decides which hub events one /ws/events subscriber receives.
func (s *Server) eventFilter(p auth.Principal) events.Filter {
	tile := s.credentialTile(p) // once, outside the hub's lock (deployaudience.go)
	return func(e events.Event) bool {
		if e.Partition != "" && e.Type != "bus" && !s.partitionEventFor(p, tile, e) {
			return false // a person's partition's own (partitionevents.go); then the type's rules
		}
		// pr events name a component that has PR activity — D40 visibility:
		// only subscribers who can read that tile see them.
		if e.Type == "pr" {
			return p.IsAdmin() || p.CanReadTile(e.Component)
		}
		if e.Type == "term" || e.Type == "session" { // per-user: the owner's browsers, and admins (D73/D74)
			return s.termEventVisible(p, e)
		}
		if e.Type == "deployments" {
			return s.deploymentsEventFor(p, tile, e)
		}
		// prefs: per-user, not even admins — the bucket owner's own clients; and
		// any event whose data names its audience (the partitions event's ops)
		if v, ok := e.Data.(interface{ VisibleTo(auth.Principal) bool }); ok || e.Type == "prefs" {
			return ok && v.VisibleTo(p)
		}
		if e.Type != "bus" {
			return true
		}
		if p.IsAdmin() && e.Partition == "" && !util.SealedTarget(e.Topic) { // a partition's bus: no blanket pass (G2); nor a sealed component's (its bus is its backend's alone, D227)
			return true
		}
		return s.policy().BusAllows(p, e)
	}
}

// Cumulative HTTP traffic counters (all routes), exposed by /status for the
// shell's status footer — the client deltas two polls into req/s + MB/s.
var (
	reqCount    atomic.Int64
	respBytes   atomic.Int64
	trafficBoot = time.Now()
)

// countingWriter tallies response bytes while passing streaming interfaces
// through (Flush for SSE; Hijack for proxied WebSocket upgrades).
type countingWriter struct{ http.ResponseWriter }

func (c *countingWriter) Write(b []byte) (int, error) {
	n, err := c.ResponseWriter.Write(b)
	respBytes.Add(int64(n))
	return n, err
}

// Unwrap lets http.ResponseController reach the connection through the
// counter: a handler that streams sets a deadline on each write (the LLM
// connector's relay), so a client that stops reading doesn't pin it.
func (c *countingWriter) Unwrap() http.ResponseWriter { return c.ResponseWriter }

func (c *countingWriter) Flush() {
	if f, ok := c.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}
func (c *countingWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if h, ok := c.ResponseWriter.(http.Hijacker); ok {
		return h.Hijack()
	}
	return nil, nil, http.ErrNotSupported
}

// auditable reports whether a core-API call is a workspace-governance mutation
// worth an audit line: any state-changing method, minus the high-frequency
// data plane (prefs, kv) that would just be noise. So user/grant/lifecycle/
// vault/create/token changes are logged with actor + outcome; per-tile state
// writes are not.
func auditable(method, path string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
	default:
		return false
	}
	// The element data plane (prefs/kv/blob/bus, partition mail) is
	// high-frequency and not governance — exclude it so the audit stream
	// stays signal.
	for _, dp := range []string{"/prefs", "/kv/", "/blob/", "/bus/", "/partitions/mail", "/llm/v1/"} { // …and model calls (metered, not audited)
		if strings.HasPrefix(path, dp) {
			return false
		}
	}
	// Driving an agent session (prompt/cancel/permission answers) is the
	// same plane: creating and ending one stays audited.
	if strings.HasPrefix(path, "/term/sessions/") && (strings.HasSuffix(path, "/prompt") || strings.HasSuffix(path, "/queue") || strings.Contains(path, "/queue/") || strings.HasSuffix(path, "/cancel") || strings.HasSuffix(path, "/options") || strings.Contains(path, "/permissions/") || strings.Contains(path, "/elicitations/")) {
		return false
	}
	return !sandboxDataPlane(method, path)
}

// sandboxDataPlane: driving a tile sandbox (D120) — its commands, their
// input, signals and resizes, file writes, tar uploads and copies — is the
// same plane as an agent session's drive routes. Definitions, lifecycle,
// snapshots and the policy stay audited.
func sandboxDataPlane(method, path string) bool {
	seg := strings.Split(strings.Trim(path, "/"), "/")
	if len(seg) < 2 || seg[0] != "sandboxes" {
		return false
	}
	switch {
	case len(seg) == 2:
		return method == http.MethodPost && seg[1] == "copy"
	case len(seg) == 3:
		return (method == http.MethodPost && (seg[2] == "run" || seg[2] == "execs")) ||
			(method == http.MethodPut && seg[2] == "tar")
	case len(seg) == 4 && seg[2] == "files":
		return method == http.MethodPut && seg[3] == "content" ||
			method == http.MethodPost && (seg[3] == "mkdir" || seg[3] == "remove" || seg[3] == "move")
	case len(seg) == 5 && seg[2] == "execs":
		return method == http.MethodPost && (seg[4] == "stdin" || seg[4] == "signal" || seg[4] == "resize")
	}
	return false
}

// auditWriter records the response status for an audit line (bytes/streaming
// don't matter here — audited endpoints return small JSON).
type auditWriter struct {
	http.ResponseWriter
	status int
}

func (a *auditWriter) WriteHeader(code int) {
	a.status = code
	a.ResponseWriter.WriteHeader(code)
}
func (a *auditWriter) Unwrap() http.ResponseWriter { return a.ResponseWriter } // deadlines, flushes and httpgz.Pass reach through

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		reqCount.Add(1)
		next.ServeHTTP(&countingWriter{w}, r)
		if strings.HasPrefix(r.URL.Path, "/ws/") {
			return // long-lived; logged at close by their handlers
		}
		slog.Debug("http", "m", r.Method, "path", redactAssetToken(r.URL.Path), "dur", time.Since(start).Round(time.Millisecond))
	})
}
