package server

import (
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/gpu"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/util"
)

// registerCoreAPI mounts the always-present /api/xbin/* endpoints. Broker,
// grants, and vault endpoints are added by their packages via RegisterAPI.
func (s *Server) registerCoreAPI() {
	s.RegisterAPI("GET /status", s.apiStatus)
	s.RegisterAPI("POST /auth-rotate-token", s.apiRotateToken)
	s.RegisterAPI("GET /components", s.apiComponents)
	s.RegisterAPI("GET /components/{path...}", s.apiComponent)
	s.RegisterAPI("GET /gpus", s.apiGPUs)
	s.RegisterAPI("GET /frame-token", s.apiFrameToken)
	s.RegisterAPI("POST /path-tickets", s.apiPathTicket) // a tile page's link into its own API prefix (pathticket.go, D135)
	s.RegisterAPI("GET /tile-assets", s.apiTileAssets)   // strict asset gating's detection (tileassetsapi.go)
	s.RegisterAPI("GET /openapi.json", s.apiOpenAPI)
	s.RegisterAPI("POST /impersonate", s.apiImpersonate)          // view as user (impersonate.go)
	s.RegisterAPI("POST /impersonate/stop", s.apiImpersonateStop) // …and back
	s.registerDelegationAPI()                                     // people's workspace agents: switches, approvals, change sets, the log (delegateapi.go, D228)
	s.registerTermAPI()                                           // the session directory (termsessions.go, D73)
	s.registerNativeAPI()                                         // the workspace's native-runtime switch (native.go)
	s.registerChromeAPI()                                         // admin-approved chrome (chrome.go, D118)
	s.registerWorkspaceSettingsAPI()                              // base auto-update, … (wssettings.go, D175)
	s.registerFirstRunAPI()                                       // the first-run sheet: bootstrap state, the session swap (firstrun.go, D237)
	s.registerTileIconAPI()                                       // tile icons: the PNGs xbind makes of icon.svg/icon.png (tileicon.go, D368)
}

// apiGPUs lists the host GPUs available for gpu:* grants / the terminal picker.
func (s *Server) apiGPUs(w http.ResponseWriter, r *http.Request) {
	if !s.admin(r) {
		apiErr(w, http.StatusForbidden, "admin only")
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"gpus": gpu.Inventory()})
}

func WriteJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// WriteError writes the built-in API's error shape — {"error": msg}, plus
// "docs": the page to read when one is given (docs/protocol.md "Errors").
// Every non-2xx answer of /api/xbin/* goes through here; the shape is a
// wire contract (docs/compat.md rule 2), so it never grows a field
// silently.
func WriteError(w http.ResponseWriter, code int, msg string, docs ...string) {
	m := map[string]string{"error": msg}
	if len(docs) > 0 && docs[0] != "" {
		m["docs"] = docs[0]
	}
	WriteJSON(w, code, m)
}

// WriteOK writes {"ok":"true"} — the historical success shape of the
// mutating endpoints (a string, not a bool; kept as is for old clients).
func WriteOK(w http.ResponseWriter) {
	WriteJSON(w, http.StatusOK, map[string]string{"ok": "true"})
}

// DecodeJSON decodes a request body strictly — unknown fields are errors,
// so a misspelled key is a 400 instead of a silently ignored setting — and
// closes it. Handlers that must accept unknown fields (bodies produced by
// older clients) decode by hand.
func DecodeJSON(r *http.Request, v any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func apiErr(w http.ResponseWriter, code int, msg string) {
	WriteError(w, code, msg, "/docs/protocol.md")
}

// admin reports whether the request's principal may use admin-capable
// endpoints (owner, or xbin:admin via the installed Policy).
func (s *Server) admin(r *http.Request) bool {
	p := auth.PrincipalOf(r)
	if p.Owner {
		return true
	}
	return s.policy().IsAdmin(p)
}

// apiRotateToken swaps the owner token (admin). The new token is returned
// exactly once to the caller; the old one — including any historically leaked
// copy (pre-terminal-token agent transcripts) — stops authenticating
// immediately, for bearer calls and owner-token cookies alike.
func (s *Server) apiRotateToken(w http.ResponseWriter, r *http.Request) {
	if !s.admin(r) {
		apiErr(w, http.StatusForbidden, "admin only")
		return
	}
	if s.Auth.OpenedByLink(auth.PrincipalOf(r)) { // a temporary demo's account, in through the link this ends (auth/link.go)
		apiErr(w, http.StatusConflict, "you are signed in through the sign-in link, and rotating the token ends that sign-in: give your account a password (admin console, user management), sign in with it at /login, and rotate from there")
		return
	}
	tok, err := s.Auth.RotateOwnerToken()
	if err != nil {
		apiErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	slog.Warn("owner token rotated", "by", auth.PrincipalOf(r).From())
	if s.OnOwnerTokenRotated != nil {
		s.OnOwnerTokenRotated() // the owner's per-device state (push registrations) goes with the old token
	}
	WriteJSON(w, http.StatusOK, map[string]string{"token": tok})
}

func (s *Server) apiStatus(w http.ResponseWriter, r *http.Request) {
	if !s.admin(r) {
		apiErr(w, http.StatusForbidden, "admin only")
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{
		"components": len(s.Reg.Components()),
		"terminals":  s.Term.List(),
		"version":    s.Version, // running xbind build commit
		"host":       hostStats(s.Reg.Root),
		"traffic": map[string]any{
			"reqs": reqCount.Load(), "bytesOut": respBytes.Load(),
			"uptimeSec": int64(time.Since(trafficBoot).Seconds()),
		},
	})
}

type componentInfo struct {
	Path string `json:"path"`
	// Title and Icon are the manifest's, cleaned (D194): what the shell and
	// the app call the tile beside its path. Absent when it gives none.
	Title    string `json:"title,omitempty"`
	Icon     string `json:"icon,omitempty"`
	Scope    string `json:"scope,omitempty"`
	Runtime  string `json:"runtime,omitempty"`
	HasIndex bool   `json:"hasIndex"`
	Template bool   `json:"template,omitempty"` // a blueprint, not a live tile
	// Sealed marks a component whose code is xbind's own (sealed.go): it
	// has no source to open, edit, clone, deploy or delete.
	Sealed      bool     `json:"sealed,omitempty"`
	State       string   `json:"state,omitempty"` // lifecycle; "" = enabled (offloaded/disabled hidden by clients)
	Roles       any      `json:"roles,omitempty"`
	Uses        any      `json:"uses,omitempty"`
	Deps        []string `json:"deps,omitempty"`
	ManifestErr string   `json:"manifestError,omitempty"`
	Owner       string   `json:"owner,omitempty"` // "user:<id>" | "org:<id>" | "" (D24)
	// Agent is the manifest's "agent" when it narrows what a person's
	// workspace agent may use of the tile's API: "off" | "read". Absent: full.
	Agent string `json:"agent,omitempty"`
	// AgentRequested: the level the manifest asks for when that is more than
	// Agent, the one in force — a raise waiting for someone who manages the tile.
	AgentRequested string `json:"agentRequested,omitempty"`
	// Chrome marks trusted workspace chrome (plans/auth.md §6): bx-frame does
	// NOT sandbox these frames — they act as the signed-in human.
	Chrome bool `json:"chrome,omitempty"`
	// ChromeRequested: the manifest says `chrome: true` but no workspace
	// admin approved it (D118), so the tile runs sandboxed like any other
	// until one does (PUT /chrome, bx chrome approve).
	ChromeRequested bool `json:"chromeRequested,omitempty"`
	// Sandbox lists the `sandbox` tokens this component's grants unlock beyond
	// the base set (ND11: cap:open-links → allow-popups allow-popups-to-
	// escape-sandbox). bx-frame appends them to its iframe attribute; the CSP
	// header of the component's documents carries the same list. Absent for
	// chrome and for tiles holding no such grant.
	Sandbox []string `json:"sandbox,omitempty"`
	// Native is the tile's native app UI ({entry}), absent when it has none
	// (docs/elements.md §Native app UI): the xbin app opens such a tile from
	// its runtime document, /c/<path>/?native=1.
	Native *nativeInfo `json:"native,omitempty"`
	// Mobile is the usable part of the tile's "mobile" key (D348): its card
	// entry, proposed card size, inner screens and pack files, and what
	// was left out (problem). Absent when the manifest has none.
	Mobile *registry.MobileInfo `json:"mobile,omitempty"`
	// Origin is the tile's own origin under --tile-assets=origins
	// (tileorigin.go): bx-frame loads the tile there, sandboxed WITH
	// allow-same-origin and without credentialless. Absent in other modes
	// and for chrome.
	Origin string `json:"origin,omitempty"`
	// Deployments is the primary summary of a tile with a deployment record
	// ({primary, pinned, protected}, deployserve.go): the same for every
	// caller who sees the row. runtime, hasIndex, native, chrome and template
	// above describe the primary's code; manifestError, roles, uses and deps
	// the work tree. Deployments are never rows.
	Deployments *deploymentsSummary `json:"deployments,omitempty"`
	// Import marks an imported tile (D288, importsummary.go): {spec,
	// version, update?, held?}. For one, roles, uses and deps above are the
	// import's — the code its primary runs — with what a filled work tree
	// adds. Absent for every other tile.
	Import *ImportInfo `json:"import,omitempty"`
	// Partition is the tile's partition mode and PartitionErr why its
	// request is invalid; both absent for a tile that neither asks for nor
	// records one (partitionrow.go).
	Partition    *partitionInfo `json:"partition,omitempty"`
	PartitionErr string         `json:"partitionError,omitempty"`
	// Backend is the primary backend's state while it isn't simply serving
	// or asleep (D196): {state: building | starting | failed}, so a window
	// opened mid-build says so before the next event. Absent otherwise.
	Backend *backendInfo `json:"backend,omitempty"`

	// IconImage is the content tag of the tile's picture (GET /tile-icon
	// serves it): its own icon.svg or icon.png (D368), or when it has no
	// usable one the fallback xbind draws from its title (D369). IconOwn:
	// the picture is the tile's own file.
	IconImage string `json:"iconImage,omitempty"`
	IconOwn   bool   `json:"iconOwn,omitempty"`
}

type backendInfo struct {
	State string `json:"state"`
}

// backendOf is tile's backend row field (D196): only the states a window
// shows something for.
func (s *Server) backendOf(tile string) *backendInfo {
	if s.BackendState == nil {
		return nil
	}
	switch st := s.BackendState(tile); st {
	case "building", "starting", "failed":
		return &backendInfo{State: st}
	}
	return nil
}

func (s *Server) apiComponents(w http.ResponseWriter, r *http.Request) {
	p := auth.PrincipalOf(r)
	out := []componentInfo{}
	for _, c := range s.Reg.Components() {
		// A user sees only the tiles they may read (plus chrome); admins, all.
		// An element additionally lists what its code[:<comp>] grant covers —
		// the discovery half of source reading (a bare `code` grant is "all
		// components": tooling like linters and stats must be able to
		// enumerate what it may read, not just fetch known paths). A
		// person's agent: not the tiles whose org keeps it out (listable,
		// tileicon.go: the icon route's rule too).
		if !s.listable(p, c) {
			continue
		}
		if c.Sealed && !WantsSealed(r) {
			// A shell, console or app that predates sealed components would
			// offer a terminal, the source and deployments on the row
			// (docs/compat.md): it is listed only for a caller that asks.
			continue
		}
		ci := componentInfo{
			Path: c.Path, Scope: c.Scope, Runtime: c.Manifest.Runtime,
			Title: c.Manifest.DisplayTitle(), Icon: c.Manifest.DisplayIcon(),
			HasIndex: c.HasIndex, Template: c.IsTemplate(), Sealed: c.Sealed,
			Deps: c.Manifest.Deps, ManifestErr: c.ManifestErr,
			Chrome: s.trustedChrome(c.Path, c), ChromeRequested: s.chromeRequested(c),
			Native: s.nativeOf(c), Mobile: c.Mobile,
		}
		if ci.Native != nil {
			ci.Native.Pack = s.peekPack(r, c) // only when computed already: listing never builds a pack (D349)
		}
		ci.Owner = s.policy().OwnerOf(c.Path)
		if a, asked := s.agentLevelOf(c); a != registry.AgentFull || asked != "" {
			ci.Agent, ci.AgentRequested = a, asked
		}
		if !ci.Chrome {
			ci.Sandbox = s.sandboxExtras(c.Path)
			ci.Origin = s.tileOriginURL(c.Path)
		}
		if st := s.Reg.LifecycleState(c.Path); st != registry.StateEnabled {
			ci.State = st
		}
		if roles, declared := c.OfferedRoles(); declared { // the roles its authors are writing (an imported tile's: its repository's)
			ci.Roles = roles
		}
		if len(c.Manifest.Uses) > 0 {
			ci.Uses = c.Manifest.Uses
		}
		ci.Deployments, ci.Import = s.primarySummary(c.Path), s.importSummary(p, c.Path)
		ci.Backend = s.backendOf(c.Path)
		ci.IconImage, ci.IconOwn = s.iconImage(c)
		partitionOf(&ci, c)
		out = append(out, ci)
	}
	WriteJSON(w, http.StatusOK, out)
}

// apiComponent returns one component's metadata plus its API.md if present —
// the machine end of the docs standard (docs/elements.md §API contract).
func (s *Server) apiComponent(w http.ResponseWriter, r *http.Request) {
	p := r.PathValue("path")
	c, ok := s.Reg.Component(p)
	if !ok {
		// a directory not registered for its storage name says why, to whoever may read it (registry tilenames.go)
		who := auth.PrincipalOf(r)
		reads := func(o string) bool {
			t := s.Reg.EnclosingTile(o)
			return who.CanReadTile(o) || t != "" && who.CanReadTile(t)
		}
		if nr, refused := s.Reg.NameRefusalOf(p); refused && reads(p) {
			apiErr(w, http.StatusNotFound, "no such component: "+nr.Message(reads))
			return
		}
		apiErr(w, http.StatusNotFound, "no such component")
		return
	}
	ci := componentInfo{
		Path: c.Path, Scope: c.Scope, Runtime: c.Manifest.Runtime,
		Title: c.Manifest.DisplayTitle(), Icon: c.Manifest.DisplayIcon(),
		HasIndex: c.HasIndex, Deps: c.Manifest.Deps, ManifestErr: c.ManifestErr, Sealed: c.Sealed,
		Chrome: s.trustedChrome(c.Path, c), ChromeRequested: s.chromeRequested(c),
		Native: s.nativeOf(c), Mobile: c.Mobile,
	}
	if ci.Native != nil {
		ci.Native.Pack = s.peekPack(r, c)
	}
	if a, asked := s.agentLevelOf(c); a != registry.AgentFull || asked != "" {
		ci.Agent, ci.AgentRequested = a, asked
	}
	if !ci.Chrome {
		ci.Sandbox = s.sandboxExtras(c.Path)
		ci.Origin = s.tileOriginURL(c.Path)
	}
	if roles, declared := c.OfferedRoles(); declared {
		ci.Roles = roles
	}
	if len(c.Manifest.Uses) > 0 {
		ci.Uses = c.Manifest.Uses
	}
	ci.Deployments, ci.Import = s.primarySummary(c.Path), s.importSummary(auth.PrincipalOf(r), c.Path)
	if s.listable(auth.PrincipalOf(r), c) { // this route answers anyone; the icon, only whom the listing shows it
		ci.IconImage, ci.IconOwn = s.iconImage(c)
	}
	partitionOf(&ci, c)
	WriteJSON(w, http.StatusOK, map[string]any{"component": ci, "apiDoc": s.apiDocOf(c.Path)})
}

// apiDocOf is a tile's API.md, read beneath the tile's own directory
// (fsutil.OpenIn, as the /c/ plane opens a tile's files): the tile's writers
// choose what that name is, and every signed-in caller is handed its
// content, so a link that leaves the tile (API.md -> ../../.xbin/token) reads
// as no API.md, as a FIFO does. "" when there is none.
//
// A sealed component's is the release's own bytes, from memory, as every
// other file of it is served (sealedfile.go): its tree isn't under the
// workspace's tile directories, and nothing vouches for the copy on disk.
func (s *Server) apiDocOf(tile string) string {
	if s.sealedOwned(tile) {
		if b, dir, ok := s.Reg.SealedFile(tile, "API.md"); ok && !dir {
			return string(b)
		}
		return ""
	}
	f, err := fsutil.OpenIn(s.Reg.Root, tile, "API.md")
	if err != nil {
		return ""
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return ""
	}
	b, err := io.ReadAll(io.LimitReader(f, apiDocMax+1)) // the tile's writer decides its size
	if err != nil {
		return ""
	}
	if len(b) > apiDocMax {
		return string(b[:apiDocMax]) + "\n\n… (API.md is larger than 1 MiB: the rest is not shown)\n"
	}
	return string(b)
}

// apiDocMax caps the API.md /api/xbin/components/<tile> answers with.
const apiDocMax = 1 << 20

// apiFrameToken refreshes a frame token. Allowed for a principal that may use
// the tile (admin/owner any; a user only tiles on their allow-list; a tile
// frontend only its own component — including a COOKIE-LESS one, since a
// sandboxed frame holds nothing but its token; never a backend, whose
// user-less token would read as the owner's frame: backendPrincipal). The
// token is re-bound to the caller's user and to the caller's credential
// generation: a human's login session, or — a tile renewing — the
// generation its own token carries, so logout / revocation /
// sign-out-everywhere end the renewals too. Which deployment's document it
// is for is frameTokenOf's; ?deployment= is echoed (11-contract §7.2, §8).
func (s *Server) apiFrameToken(w http.ResponseWriter, r *http.Request) {
	comp := r.URL.Query().Get("component")
	if util.QueryTileQualified(comp, func(c string) bool { _, ok := s.Reg.Component(c); return ok }) {
		WriteError(w, http.StatusBadRequest, util.QueryRefMsg, "/docs/protocol.md") // the deployment rides deployment= (D127j)
		return
	}
	p := auth.PrincipalOf(r)
	if comp != util.CanonPath(comp) {
		// one spelling per component: a token for "/xbin/x" would be read as
		// nobody's by the exact tests and as the sealed component's by the
		// forgiving ones (auth.canonicalComponent)
		apiErr(w, http.StatusBadRequest, "write the component's path without a leading, trailing or doubled slash: "+util.CanonPath(comp))
		return
	}
	if _, registered := s.Reg.Component(comp); !registered && comp != "" && !util.ComponentPathOK(comp) {
		// A frame token is a component's. An admin's level reaches every
		// path, so without this any string was minted into a principal:
		// one in xbind's own namespace (xbin/…, .xbin, data) must be a
		// registered component. A path with the shape of a tile's is
		// minted as before — a tile just written is not registered until
		// the next scan, and its frame asks at once.
		apiErr(w, http.StatusNotFound, "no such component: "+comp)
		return
	} else if _, inert := s.Reg.InertAt(comp); !registered && inert {
		// nothing at or beneath a directory not registered for its storage
		// name is a frame's (registry tilenames.go)
		apiErr(w, http.StatusNotFound, "no such component: "+comp)
		return
	}
	ok := comp != "" && !backendPrincipal(p) && (p.Component == comp || (p.Component == "" && p.CanReadTile(s.levelPath(comp))))
	if !ok {
		apiErr(w, http.StatusForbidden, "cannot mint frame token for this tile")
		return
	}
	dep := r.URL.Query().Get("deployment")
	tok, code, msg := s.frameTokenOf(p, comp, dep)
	if code == 0 && tok == "" {
		code, msg = http.StatusForbidden, "cannot mint frame token for this tile"
	}
	if code != 0 {
		WriteError(w, code, msg, map[bool]string{true: "/docs/auth.md", false: "/docs/protocol.md"}[code == http.StatusForbidden])
		return
	}
	out := map[string]string{"token": tok}
	if dep != "" {
		out["deployment"] = dep
	}
	WriteJSON(w, http.StatusOK, out)
}

// badDeploymentName is 11-contract §1.14's text for a malformed name.
const badDeploymentName = `deployment names are lowercase letters, digits and "-", start with a letter, at most 24 characters`

// frameTokenOf mints comp's frame token for p, whom apiFrameToken admitted
// (11-contract §7.2), or answers the refusal's status and text.
//   - The tile's own credential renews its bound deployment's token (D127g),
//     while its person may still open the tile: a frame keeps its claim, as it
//     keeps its generation; a terminal or agent session that follows the
//     primary gets the current primary's. It may name only that deployment,
//     and one bound beyond the primary renews only while its user writes the
//     tile.
//   - A person gets the primary's token, or the named deployment's: read for
//     the primary, write at their current level for any other, checked at
//     every renewal (D127d, D127l).
//
// A tile without a deployment record has main alone, the primary, whose
// token is today's: no claim, minted exactly as before tile deployments (D119c).
func (s *Server) frameTokenOf(p auth.Principal, comp, dep string) (tok string, code int, msg string) {
	if dep != "" && !util.DeploymentNameOK(dep) {
		return "", http.StatusBadRequest, badDeploymentName
	}
	tile := s.owningComponent(comp) // an xbin.window sub-path is its tile's
	primary := s.primaryOf(tile)
	if p.Component != "" {
		bound, err := s.boundDeployment(p, tile)
		switch {
		case !s.stillOpens(p, comp):
			return "", http.StatusForbidden, "your access to " + s.levelPath(comp) + " ended"
		case strings.HasPrefix(p.Gen, "u."): // bound to an account alone: a session's, from before they were bound to it (D440); that one is over
			return "", http.StatusUnauthorized, "the session this page was opened in is over"
		case errors.Is(err, util.ErrNoDeployment):
			return "", http.StatusNotFound, err.Error()
		case err != nil:
			return "", http.StatusForbidden, err.Error()
		case dep != "" && dep != bound:
			return "", http.StatusForbidden, "a tile's own credentials act only on their own deployment (" + bound + ")"
		case bound != primary && !writesTile(p, tile):
			return "", http.StatusForbidden, "deployment URLs need write access on " + tile
		case p.Via == "terminal" && p.Deployment == "" && bound != util.MainDeployment:
			return s.Auth.MintFrameTokenForDeployment(p, comp, bound, frameTokenTTL), 0, ""
		}
		return s.Auth.MintFrameTokenFor(p, comp, frameTokenTTL), 0, ""
	}
	target := cmp.Or(dep, primary)
	switch {
	case target != primary && !p.CanWriteTile(tile):
		return "", http.StatusForbidden, "deployment URLs need write access on " + tile
	case !s.policy().HasDeployment(tile, target):
		return "", http.StatusNotFound, util.NoDeployment(tile, target).Error()
	case target == util.MainDeployment:
		return s.Auth.MintFrameTokenFor(p, comp, frameTokenTTL), 0, ""
	}
	return s.Auth.MintFrameTokenForDeployment(p, comp, target, frameTokenTTL), 0, ""
}

// agentLevelOf is the level of c's API a person's workspace agent may use
// as it is in force, and the raise its manifest asks for ("" none).
func (s *Server) agentLevelOf(c *registry.Component) (inForce, requested string) {
	if s.AgentLevel != nil {
		return s.AgentLevel(c)
	}
	return c.Manifest.AgentAccess(), ""
}
