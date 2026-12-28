package server

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/users"
	"github.com/xbin-dev/xbin/internal/util"
)

const frameTokenTTL = 15 * time.Minute

// sandboxCSP confines a non-chrome tile document to an opaque origin
// (plans/auth.md §6, ND8): scripts run, forms/modals/downloads work, but
// never allow-same-origin — that plus allow-scripts would void the sandbox.
// Downloads are allowed (ND10): they cross no workspace/session/tile
// boundary and the browser's download UI mediates. This is the BASE list;
// a tile's grants may unlock more (ND11: cap:open-links → allow-popups
// allow-popups-to-escape-sandbox) through the SandboxExtras hook. Must
// match bx-frame's iframe sandbox attribute — browsers intersect the two —
// which is why bx-frame appends the extras /components reports rather than
// keeping a list of its own.
const sandboxCSP = "sandbox allow-scripts allow-forms allow-modals allow-downloads"

// sandboxHeader composes the CSP for one document: the base plus whatever
// its grants unlock.
func sandboxHeader(extras []string) string {
	if len(extras) == 0 {
		return sandboxCSP
	}
	return sandboxCSP + " " + strings.Join(extras, " ")
}

// sandboxExtras: the Policy's extra sandbox tokens for a component.
func (s *Server) sandboxExtras(comp string) []string { return s.policy().SandboxExtras(comp) }

// sandboxDocument sets the CSP sandbox header on a non-chrome document (the
// one place both emission sites go through) and reports whether it did.
// Never Cross-Origin-Opener-Policy here: a top-level response with a
// sandboxed origin AND a COOP other than unsafe-none is a network error per
// the HTML spec, which would break every direct-tab open of /c/<tile>/.
// Opener severing lives on the popup targets instead (chrome pages and
// /docs/ send COOP; tile authors use rel="noopener").
func (s *Server) sandboxDocument(w http.ResponseWriter, r *http.Request, compPath string, comp *registry.Component) bool {
	if !s.sandboxedFrame(compPath, comp) {
		return false
	}
	s.setDocCSP(w, r, sandboxHeader(s.docSandboxExtras(r, compPath)))
	return true
}

// handleComponentStatic serves /c/<component-path>/<file> from the workspace.
// HTML responses get the single sanctioned transform (decision D4): the merged
// import map, component identity meta tags, a frame token, and the
// xbin-client module are injected into <head>. Everything else is served
// byte-exact. This is a live system: documents are no-store (each holds a
// frame token minted for its request), every other file revalidates on
// every use under its content's ETag (serveTileFile, D299).
func (s *Server) handleComponentStatic(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(r.URL.Path, "/c/")
	_, cleaned, err := util.SafeJoin(s.Reg.Root, rel)
	if err != nil || !pathAllowed(cleaned) && !s.sealedOwned(cleaned) {
		http.Error(w, "bad path", http.StatusBadRequest)
		return
	}
	// A directory not registered for its storage name is inert: nothing in
	// it is served, never as the tile it sits in's (registry tilenames.go).
	if _, inert := s.Reg.InertAt(cleaned); inert {
		http.NotFound(w, r)
		return
	}

	// Tile-level RBAC: a user may load only tiles they can read (D16 — read is
	// the visibility level). Chrome (root, shell) is always viewable; the shell
	// then shows only the tiles the user may see. A signed-in HUMAN navigating
	// to an unreadable tile gets a request-access page instead of a bare 403
	// (D36) — the tile exists (they have the link), so hiding it buys nothing
	// and "ask an admin out of band" was the review's biggest sharing gap.
	//
	// A sandboxed tile frame's SUBRESOURCE loads (module scripts, CSS, images)
	// arrive with NO credential at all: opaque origins strip cookies (both
	// directions, verified in Chromium) and the Referer downgrades to nothing
	// (strict-origin-when-cross-origin against an unserializable origin), and
	// headers can't be attached to tag loads anyway. So they're authorized by
	// the one signal the browser still produces: the opaque-origin
	// Fetch-Metadata fingerprint (see tileSubresource).
	//
	// An element principal holding a code[:<owner>] grant reads sibling
	// source here too (the grant's whole point — tooling backends fetching
	// files); the 2026-08-02 element read clamp governs everything else.
	// Note the D4 injection mints a frame token only for a human or the tile
	// itself (mayMintFrameToken), so element reads — code grants, a user's
	// RBAC through another tile's frame token — never leak the OTHER tile's
	// credential.
	//
	// Strict asset gating (--tile-assets=tokens|origins, tileassets.go) has
	// no credential-less path at all, re-checks the DRIVING USER's live
	// access for a tile's own frame principal too, and serves through
	// serveStrictStatic (no symlink leaves the tile).
	//
	// A deployment URL, /c/<tile>+<name>/…, has a gate and a tail of its own
	// (serveQualified, deployserve.go); it resolves only for a tile with a
	// deployment record, after today's resolution fails.
	if s.serveQualified(w, r, cleaned) {
		return
	}
	r = withoutServed(r)
	// A deleted tile's path, nothing standing there: its documents are
	// xbind's own page saying it was deleted, and when (deletedpage.go, D352).
	if s.serveDeletedPage(w, r, cleaned) {
		return
	}
	owner := s.owningComponent(cleaned)
	if s.tileReadRefused(w, r, auth.PrincipalOf(r), owner) {
		return
	}
	// A person's agent's page is framed by xbind's own chrome alone, in
	// every asset mode (tilenav.go).
	r, refused := s.holderFrameGate(w, r, owner)
	if refused {
		return
	}
	// A pending partition mode switch: the tile's documents are xbind's own
	// page, no tile HTML touched (partitionpage.go; the D36 precedent).
	if s.servePartitionSwitchPage(w, r, owner, cleaned) {
		return
	}
	// A switched-off tile (disabled, hidden): its documents are xbind's own
	// page saying so, and who switches it on (disabledpage.go, D351).
	if s.serveDisabledPage(w, r, owner, cleaned) {
		return
	}
	// The bare URL serves the owner's primary: its work tree below, as
	// always, or its pinned checkpoint (deployserve.go); nothing when that
	// code can't be served.
	root, pinned, ok := s.primaryRoot(owner)
	if !ok {
		http.NotFound(w, r)
		return
	}
	// A native runtime document (?native=1 on a tile's directory URL) is
	// generated, not a file — authorized above exactly like index.html, in
	// every asset mode, and, as index.html is, run only on the tile's own
	// origin in origins mode: a browser framing it from the workspace (the
	// mobile screen editor's live cards, D348) is sent on there; a client
	// with a header credential (the app, bx) is served here, as ever.
	if nativeRuntimeRequest(r) {
		if comp, _, _ := s.Reg.Resolve(cleaned); comp != nil && s.assetGate(w, r, owner, comp, true) {
			return
		}
	}
	if (nativeRuntimeRequest(r) || nativePackRequest(r)) && s.serveNativeRoute(w, r, cleaned) {
		return
	}
	if pinned {
		s.servePinnedStatic(w, r, cleaned, owner, root)
		return
	}
	if s.strictAssets() {
		s.serveStrictStatic(w, r, cleaned, owner)
		return
	}

	f, fi, at, err := s.openLegacy(cleaned)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if s.linkedTileRefused(w, r, owner, at) {
		f.Close()
		return
	}
	name, dirIndex := cleaned, false
	if fi.IsDir() {
		f.Close()
		if !strings.HasSuffix(r.URL.Path, "/") {
			http.Redirect(w, r, r.URL.Path+"/", http.StatusMovedPermanently)
			return
		}
		dirIndex = true
		// `cleaned` stays the directory: it is the component path the
		// injection attributes a not-yet-scanned component to.
		name = path.Join(cleaned, "index.html")
		if f, fi, at, err = s.openLegacy(name); err != nil || !fi.Mode().IsRegular() {
			if err == nil {
				f.Close()
			}
			http.NotFound(w, r)
			return
		}
		if s.linkedTileRefused(w, r, owner, at) {
			f.Close()
			return
		}
	}
	defer f.Close()

	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")

	comp, _, _ := s.Reg.Resolve(cleaned)
	if isHTMLName(name) {
		if comp == nil || comp.Manifest.Inject == nil || *comp.Manifest.Inject {
			s.injectHTML(w, r, f, comp, cleaned, dirIndex) // a bounded read: what the injection reads, the rest streamed
			return
		}
		// inject:false serves byte-exact, but non-chrome HTML is confined
		// regardless (ND8) — bx-frame sandboxes it when framed; this header
		// covers direct-tab opens. Without injection it holds no frame token
		// either, so its frontend has no identity at all.
		s.sandboxDocument(w, r, s.owningComponent(cleaned), comp)
		if strings.HasSuffix(r.URL.Path, "/index.html") { // as http.ServeFile always did
			localRedirect(w, r, "./")
			return
		}
		http.ServeContent(w, r, path.Base(name), fi.ModTime(), f) // a document: no-store
		return
	}
	s.inertNonDocument(w, r, owner, comp)
	s.serveCodeFile(w, r, owner, name, path.Base(name), fi, f, true) // revalidated (D299); by hash with ?h= (D349)
}

// tileReadRefused is the /c/ plane's read gate for owner's files, which
// answers its refusal: chrome passes; anyone else needs read on the tile, a
// code grant on it, or legacy's credential-less subresource rule, and in the
// strict modes a tile's frame its driving user's live read. A signed-in
// person gets the request-access page instead of a bare 403.
func (s *Server) tileReadRefused(w http.ResponseWriter, r *http.Request, p auth.Principal, owner string) bool {
	if !s.tileReadable(r, p, owner) {
		if p.User != nil && p.Component == "" && strings.Contains(r.Header.Get("Accept"), "text/html") {
			s.serveRequestAccessPage(w, owner)
			return true
		}
		http.Error(w, "not permitted to use this tile", http.StatusForbidden)
		return true
	}
	return false
}

// tileReadable is tileReadRefused's rule, without the answer.
func (s *Server) tileReadable(r *http.Request, p auth.Principal, owner string) bool {
	return isChrome(owner) ||
		(p.CanReadTile(owner) || s.codeGranted(p, owner) || s.tileSubresourceAuthed(r)) && s.strictLiveRead(p, owner)
}

// openLegacy opens a file for the legacy /c/ plane — the dev overlay's copy
// first (a trusted source tree: a scaffold file added there shows up without
// re-initialising the dev workspace; never manifests, the registry reads the
// real tree) — through fsutil.OpenResolved: symlinks between tiles keep
// working, but the resolved target must stay inside the workspace and
// outside its reserved trees (.xbin holds the HMAC secret and owner token;
// data/ and homes/ every tile's state), and what is served is the very file
// that was checked. Tile directories are written by sandboxes: a symlink
// there (../../.xbin/secret), even one swapped in while a request is in
// flight, never points xbind at its own credentials; a FIFO never blocks it.
// The strict modes go further (openStrict: nothing leaves the tile).
//
// It answers where the file served is: its path, resolved, relative to the
// root it was found under — the tile it belongs to is the one a link led to
// (linkedTileRefused).
func (s *Server) openLegacy(cleaned string) (*os.File, os.FileInfo, string, error) {
	open := func(root string, allow func(string) bool) (*os.File, os.FileInfo, string, error) {
		f, at, err := fsutil.OpenResolved(root, cleaned, allow)
		if err != nil {
			return nil, nil, "", err
		}
		fi, err := f.Stat()
		if err != nil {
			f.Close()
			return nil, nil, "", err
		}
		return f, fi, at, nil
	}
	if s.Overlay != "" {
		switch path.Base(cleaned) {
		case "xbin.json", "scope.json":
		default:
			if f, fi, at, err := open(s.Overlay, nil); err == nil {
				if fi.Mode().IsRegular() {
					return f, fi, at, nil
				}
				f.Close()
			}
		}
	}
	return open(s.Reg.Root, pathAllowed)
}

// linkedTileRefused is the legacy plane's gate on a file a link led to,
// at (its resolved path), when that file belongs to another component than
// owner, the one the URL names (whose gate the request already passed): a
// link in one tile may still lead to another's files — legacy's contract —
// but what it reaches is served only to who that file's own tile admits, by
// its gate (tileReadRefused: read on it, a code grant, legacy's
// credential-less subresource rule), the rule a pinned deployment's deps/
// links follow (D119g, redispatchDeps). Before, a link a tile's writer made
// (apps/a/x → ../b/secret) showed tile b's files to anyone who reads tile a
// (sweep 2026-11-27, M2). A deps/ link to a tile the person reads, and a
// link inside the tile, serve as before. Answers the refusal.
func (s *Server) linkedTileRefused(w http.ResponseWriter, r *http.Request, owner, at string) bool {
	if at == "" {
		return false
	}
	if to := s.owningComponent(at); to != owner {
		return s.tileReadRefused(w, r, auth.PrincipalOf(r), to)
	}
	return false
}

// openLegacyAs is openLegacy for a request that passed owner's gate
// elsewhere (a deployment URL's work tree, serveQualified): a file a link
// led into another tile that the gate there refuses is fs.ErrPermission,
// which that plane answers 404.
func (s *Server) openLegacyAs(r *http.Request, owner string) func(string) (*os.File, os.FileInfo, error) {
	return func(name string) (*os.File, os.FileInfo, error) {
		f, fi, at, err := s.openLegacy(name)
		if err != nil {
			return nil, nil, err
		}
		if to := s.owningComponent(at); at != "" && to != owner && !s.tileReadable(r, auth.PrincipalOf(r), to) {
			f.Close()
			return nil, nil, fs.ErrPermission
		}
		return f, fi, nil
	}
}

// localRedirect is net/http's (unexported) relative redirect, which
// http.ServeFile answers …/index.html with.
func localRedirect(w http.ResponseWriter, r *http.Request, newPath string) {
	if q := r.URL.RawQuery; q != "" {
		newPath += "?" + q
	}
	w.Header().Set("Location", newPath)
	w.WriteHeader(http.StatusMovedPermanently)
}

// inertNonDocument: a sandboxed tile's non-document file served on the
// workspace origin carries CSP sandbox, in every mode. As a subresource
// (script, style, image, font, fetch) the header is ignored; navigated to —
// an SVG or XML file, an .xhtml/.shtml page, an extensionless file sniffed
// as HTML — it renders scriptless in an opaque origin instead of running
// tile-written script as the workspace origin, beside the session cookie.
// PDFs are left alone: browsers refuse to render them sandboxed and they
// cannot script. Chrome is trusted and never gated.
func (s *Server) inertNonDocument(w http.ResponseWriter, r *http.Request, owner string, comp *registry.Component) {
	if tileOriginOf(r) != "" || !s.sandboxedFrame(owner, comp) {
		return
	}
	if strings.HasPrefix(mime.TypeByExtension(path.Ext(r.URL.Path)), "application/pdf") {
		return
	}
	w.Header().Set("Content-Security-Policy", "sandbox")
}

// codeGranted reports whether an element principal holds a code[:<target>]
// source-read grant on target (Policy.CodeReadGrant). Element principals
// only — humans use their per-tile RBAC (CanReadTile).
func (s *Server) codeGranted(p auth.Principal, target string) bool {
	return p.Component != "" && s.policy().CodeReadGrant(p.Component, target)
}

// tileSubresource reports whether r is a credential-less subresource load
// from a sandboxed tile frame, authorized by the opaque-origin
// Fetch-Metadata fingerprint instead of credentials: a GET/HEAD for a
// non-HTML file with Sec-Fetch-Site cross-site (same-site accepted for
// engines that compute it differently — neither can be produced by
// unsandboxed same-origin JS, which always yields same-origin) and a
// genuine subresource destination — module scripts, styles, images, fonts,
// media, workers: the loads a tile page performs but cannot attach
// credentials to. Documents, frames, and fetch()/XHR (Dest: empty) are
// excluded: HTML navigates with the cookie or bootstrap token, and
// xbin.fetch carries the frame token.
//
// Honest scope: the URL names the tile, not the requester — any sandboxed
// tile can tag-load (execute/render, not fetch-read) another's assets, and
// headers are client-settable, so the fingerprint alone is spoofable by any
// NON-browser client. That's why serving additionally requires a
// recently-authenticated source IP (tileSubresourceAuthed): drive-by
// scanners with no login get 401, and only a client sharing an egress IP
// with a real signed-in session can read tile source this way. This
// confines tile JS; it is not a substitute for the vault. Never put secrets
// in source (D30).

// tileSubresourceAuthed is the /c/ credential-less exception in full: the
// Fetch-Metadata subresource fingerprint AND a recently-authenticated
// source IP (auth.RecentlyAuthed). Used identically by authedStatic
// (admission) and handleComponentStatic (authorization) so the two never
// disagree.
//
// Strict asset gating (--tile-assets=tokens|origins) has no such
// exception: every /c/ request carries a credential.
func (s *Server) tileSubresourceAuthed(r *http.Request) bool {
	if s.strictAssets() || !tileSubresource(r) {
		return false
	}
	// A preview render's socket (preview.go) has no client address to have
	// signed in from: the socket is the render's person's alone, and its
	// scope gate already held this path to a tile the render shows.
	return previewOf(r) != nil || s.Auth.RecentlyAuthed(s.ClientIP(r))
}

var tileSubresourceDests = map[string]bool{
	"script": true, "style": true, "image": true, "font": true,
	"audio": true, "video": true, "track": true, "worker": true,
	"manifest": true,
}

func tileSubresource(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	// HTML documents are never subresources — they navigate (Dest:
	// document/iframe, excluded below) with the cookie or bootstrap token.
	if isHTMLName(r.URL.Path) {
		return false
	}
	switch r.Header.Get("Sec-Fetch-Site") {
	case "cross-site", "same-site":
	default:
		return false
	}
	return tileSubresourceDests[r.Header.Get("Sec-Fetch-Dest")]
}

// sandboxedFrame reports whether a component's documents run in a sandboxed
// opaque origin (plans/auth.md §6): everything except trusted chrome.
func (s *Server) sandboxedFrame(compPath string, comp *registry.Component) bool {
	return !s.trustedChrome(compPath, comp)
}

// shippedChrome are the built-in tiles whose `chrome: true` is honoured
// without an approval. tiles/ is reserved for built-ins (D82): no non-admin
// creates a tile there.
var shippedChrome = map[string]bool{"tiles/organisations": true}

// trustedChrome reports the components whose documents run unsandboxed,
// with the session cookie, acting as whoever opens them: the implicit
// chrome (root, shell — they ARE the workspace UI), and a component whose
// manifest asks for `chrome: true` when it is shipped chrome or a workspace
// admin approved it (D118). Never the manifest alone: a tile's xbin.json is
// writable from its own terminals and coding agents (D40). Never a
// non-primary deployment's view either: its documents are always sandboxed,
// whatever its code declares (05-model §6).
func (s *Server) trustedChrome(compPath string, comp *registry.Component) bool {
	if comp != nil && comp.Deployment != "" {
		return false
	}
	if auth.HoldsDelegation(compPath) {
		// a component that acts for people is never chrome, whatever is
		// shipped or approved: its page must hold a frame token and no
		// session (DelegationChromeConflict, chrome.go)
		return false
	}
	if isChrome(compPath) {
		return true
	}
	if comp == nil || comp.Path != compPath || !comp.Manifest.Chrome {
		return false
	}
	return shippedChrome[compPath] || s.chromeApproved(compPath)
}

// chromeRequested: the manifest asks for chrome but no admin approved it —
// the tile runs sandboxed (/components chromeRequested, bx doctor).
func (s *Server) chromeRequested(c *registry.Component) bool {
	return c.Manifest.Chrome && !s.trustedChrome(c.Path, c)
}

// chromeApproved: a workspace admin approved path as chrome (users.Store).
func (s *Server) chromeApproved(path string) bool {
	return s.Auth != nil && s.Auth.Users != nil && s.Auth.Users.ChromeApproved(path)
}

// owningComponent returns the registered component that owns a /c/ path (its
// longest registered prefix), falling back to the first path segment when
// nothing is registered yet (a just-created dir before rescan).
func (s *Server) owningComponent(cleaned string) string {
	if c, _, ok := s.Reg.Resolve(cleaned); ok {
		return c.Path
	}
	if s.Reg.TreeOf(cleaned).Inert != nil {
		return "" // at or inside an inert entry: no tile's, never the first segment's (registry TreeOf)
	}
	if i := strings.IndexByte(cleaned, '/'); i >= 0 {
		return cleaned[:i]
	}
	return cleaned
}

// isChrome reports workspace-chrome components that every authenticated user
// may load (the shell frame itself); tile-access RBAC applies to the rest.
func isChrome(path string) bool {
	return path == "root" || path == "shell"
}

// pathAllowed blocks serving reserved trees and internals through /c/.
// The workspace manifest (the root's xbin.json) is no tile's file: it is
// the whole grant and binding topology, which restricted terminals see
// redacted (D40), and the legacy plane served it to a credential-less
// subresource request; nor is it read while xbind rewrites it in place
// (registry wsfile.go, D308). Asked for, or reached through a link, it is
// refused. So is the root's go.work (and its sum): it names every Go tile,
// which a restricted terminal's copy filters to the ones its person may
// read.
func pathAllowed(cleaned string) bool {
	switch cleaned {
	case "", "xbin.json", "go.work", "go.work.sum":
		return false
	}
	first := strings.Split(cleaned, "/")[0]
	if util.ReservedTop[first] {
		return false
	}
	for _, part := range strings.Split(cleaned, "/") {
		if part == ".git" || part == ".xbin" {
			return false
		}
	}
	return true
}

var headRe = regexp.MustCompile(`(?i)<head[^>]*>`)

// doctypeRe is a document's leading doctype (after a BOM or whitespace):
// a page with no <head> gets the injection after it, never before — in
// front of the doctype the browser renders the page in quirks mode (a tile
// then reports its viewport's height, D187's Document mode).
var doctypeRe = regexp.MustCompile(`(?i)^\x{FEFF}?\s*<!doctype[^>]*>`)

// placeInjection puts inject right after body's <head> tag; with no <head>,
// after its leading doctype; with neither, first.
func placeInjection(body []byte, inject string) []byte {
	at := 0
	if loc := headRe.FindIndex(body); loc != nil {
		at = loc[1]
	} else if loc := doctypeRe.FindIndex(body); loc != nil {
		at = loc[1]
	}
	out := make([]byte, 0, len(body)+len(inject))
	out = append(out, body[:at]...)
	out = append(out, inject...)
	return append(out, body[at:]...)
}

// injectScanMax is how much of a document the injection holds in memory:
// where it goes (after <head>, else after the doctype — the top of every
// page) and the document's <base> are found in it; the rest of the file
// is copied as it is. A tile's writer decides how large its pages are, and
// a document read whole for every request made each one a way to exhaust
// xbind's memory (sweep 2026-11-27).
const injectScanMax = 1 << 20

// injectHTML writes the document f — opened through the plane's own opener
// (openLegacy, openStrict, openPinned) — with the D4 injection: its first
// injectScanMax bytes are read and placed around it, the rest streamed. A
// document that can't be read answers 404, as before.
func (s *Server) injectHTML(w http.ResponseWriter, r *http.Request, f io.Reader, comp *registry.Component, cleaned string, dirIndex bool) {
	body, err := io.ReadAll(io.LimitReader(f, injectScanMax))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	compPath := ""
	switch {
	case comp != nil:
		compPath = comp.Path
	case dirIndex:
		// Not (yet) in the registry — a just-created dir before the rescan
		// lands. The directory itself is the component.
		compPath = cleaned
	default:
		// A bare .html file: attribute to its directory.
		compPath = strings.TrimSuffix(cleaned, "/"+filepath.Base(cleaned))
	}

	inject := s.headInjection(r, comp, compPath, body)

	out := placeInjection(body, inject)

	if comp != nil && comp.Sealed && comp.Path == s.agentHolder() { // the agent's page: its first call follows
		s.WarmAgent(auth.PrincipalOf(r).UserID)
	}
	s.documentHeaders(w, r, compPath, comp)
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(out); err == nil && len(body) == injectScanMax {
		_, _ = io.Copy(w, f)
	}
}

// documentHeaders sets the headers of an injected document of compPath (a
// tile page or its native runtime document): the content type, and the
// sandbox — or, for trusted chrome, COOP (and, in origins mode,
// frame-ancestors).
func (s *Server) documentHeaders(w http.ResponseWriter, r *http.Request, compPath string, comp *registry.Component) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// Browser-plane isolation (plans/auth.md §6): a non-chrome document runs
	// in an opaque origin — no parent/sibling DOM access, no storage, no
	// ambient credentials on subresources; its only credential is the injected
	// frame token. Delivered as a header (not just the iframe attribute) so
	// direct-tab opens of /c/<tile>/ are confined identically, with the same
	// grant-unlocked extras (ND11).
	if !s.sandboxDocument(w, r, compPath, comp) {
		// Trusted chrome: keep popups it opens (full-page tile views, docs)
		// in its own browsing-context group.
		w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
		// Origins mode: tile origins are same-site, so their frames of the
		// shell would carry the session cookie in browsers without Fetch
		// Metadata (tilenav.go drops it where they send it) — chrome is
		// framed only by the workspace itself.
		if s.assetMode() == TileAssetsOrigins {
			w.Header().Set("Content-Security-Policy", "frame-ancestors 'self'")
		}
	}
}

// headInjection is the D4 <head> block of one of compPath's documents
// (body: the document it goes into — a tile page, or nil for the generated
// native runtime document): strict asset gating's head (assetHead), the
// merged import map, the component meta, the person's appearance when they
// chose one (appearance.go, D184; the theme a device override names in
// the query wins, D188), the frame-token meta (a token only for
// a human or the tile itself that may read it — mayMintFrameToken — bound
// to the login that opened it), bound interfaces, the sandbox token list,
// the WebSocket origin for app WebViews (appWSOriginMeta), and the
// xbin-client module. A non-primary deployment's document also carries its
// deployment and keeps its self-imports in it (deploymentHead); the token's
// claim names the served deployment (documentToken).
func (s *Server) headInjection(r *http.Request, comp *registry.Component, compPath string, body []byte) string {
	imports := s.Reg.ImportMapFor(comp)
	depMeta := s.deploymentHead(r, compPath, imports)

	partMeta, viewAs := s.partitionHead(r, compPath) // a partitioned tile's viewer (partitionevents.go)
	frameTok, assetHead := "", ""
	if p := auth.PrincipalOf(r); !viewAs && s.mayMintFrameToken(r, p, compPath) {
		frameTok = s.documentToken(r, p, compPath)
		// Strict asset gating: tokens mode's <base> + import-map remap
		// (which rewrites imports in place), origins mode's mode meta;
		// "" in legacy, so the injection below is byte-for-byte unchanged.
		assetHead = s.assetHead(r, body, compPath, comp, p, imports)
	}
	im, _ := json.Marshal(map[string]any{"imports": imports})

	ifaceMeta := ""
	if ifaces := s.docInterfaces(r, compPath); len(ifaces) > 0 { // + the viewer's personal binds (partitionifaces.go)
		j, _ := json.Marshal(ifaces)
		ifaceMeta = fmt.Sprintf("<meta name=\"xbin-interfaces\" content=\"%s\">\n", htmlEscape(string(j)))
	}

	// The sandbox this document runs in (full token list; absent for chrome)
	// — the injected client reads it to tell "unsandboxed" from "sandboxed
	// without popups" and say which grant a blocked target=_blank needs.
	sandboxMeta := ""
	if s.sandboxedFrame(compPath, comp) {
		tokens := strings.TrimPrefix(sandboxHeader(s.docSandboxExtras(r, compPath)), "sandbox ")
		sandboxMeta = fmt.Sprintf("<meta name=\"xbin-sandbox\" content=\"%s\">\n", htmlEscape(tokens))
	}

	return fmt.Sprintf(
		"\n%s<script type=\"importmap\">%s</script>\n"+
			"<meta name=\"xbin-component\" content=\"%s\">\n"+
			"%s%s<meta name=\"xbin-frame-token\" content=\"%s\">\n"+
			"%s%s%s%s%s"+
			"<script type=\"module\" src=\"/vendor/xbin-client.js\"></script>\n",
		assetHead, im, htmlEscape(compPath), s.appearanceMetas(r), depMeta, frameTok, partMeta, ifaceMeta, sandboxMeta, appWSOriginMeta(r), sealedCodeMeta(comp))
}

// mayMintFrameToken: the injection mints compPath's frame token only for a
// principal that may read the tile AND is not another tile — a human
// (cookie, bearer) or the tile itself (its own frame or terminal principal,
// including an xbin.window sub-path token like apps/x/editor, whose owning
// component is apps/x) — and never for a backend (backendPrincipal).
// Without the second half, any tile's
// frontend could xbin.fetch('/c/<other>/') — or '/c/<other>/?native=1', a
// native runtime document, which exists even for inject:false tiles and
// tiles with no index.html — and lift the other tile's token out of the
// HTML whenever its user can read that tile — e.g. the admin tile's
// (xbin:admin grant) from any tile an admin opens. Element
// principals reading other tiles' documents (code grants, the user's RBAC)
// get the HTML without a token, as code-grant reads always did.
//
// One exception: a NAVIGATION within one tile tree (sameTileTree) — a
// multi-page tile moving its frame between its own pages when a sub-page
// directory holding index.html is registered as a nested component of its
// own (settings/ → apps/a/settings). A browser's initiator cannot read a
// document it navigates to (an opaque or foreign origin), but a frame token
// is a bearer credential and "navigation" is only headers: a non-browser
// client holding the page's token can replay the request and read the
// answer. So the exception also needs every person who can change the
// navigating page's code to be able to change the target's (writersCover):
// then the target's token is nothing its writers couldn't take anyway. A
// writer of a nested component only (per-path RBAC) never gets its
// parent's or a sibling's token. Across trees it stays refused.
//
// The token never crosses deployments (11-contract §7.2) (D127g), for every
// document, bare or at a deployment URL: a person mints only for a
// deployment they may open (read for the primary, write for any other), the
// tile's own principal only for the deployment it is bound to
// (mayOpenServed), and the navigation exception holds only for a frame bound
// to its tile's primary, toward another tile's primary document
// (boundToPrimary). A dev frame fetching /c/<tile>/ gets no primary token,
// and a primary frame no dev token.
func (s *Server) mayMintFrameToken(r *http.Request, p auth.Principal, compPath string) bool {
	if backendPrincipal(p) || !p.CanReadTile(compPath) || p.Component != "" && !s.stillOpens(p, compPath) {
		return false // (an element passes CanReadTile on its own tile whoever is behind it)
	}
	if may, decided := s.mayOpenServed(r, p, compPath); decided {
		return may
	}
	own := s.owningComponent(p.Component)
	return isNavigation(r) && s.sameTileTree(own, compPath) && s.writersCover(own, compPath) && s.boundToPrimary(r, p, own, compPath)
}

// writersCover reports whether everyone who can change from's code can
// change to's: for every enabled user, writing from implies writing to. A
// component's code is writable by its own writers and by the writers of
// every registered component above it (their terminals and PRs cover the
// whole directory tree), so a parent's page may always reach a nested
// page's token, and a nested page its parent's only when nobody holds write
// on the nested component alone. Admins and the owner write everything.
func (s *Server) writersCover(from, to string) bool {
	st := s.Auth.Users
	if st == nil {
		return true // no accounts: the owner alone writes
	}
	for _, u := range st.List() {
		if u.Disabled || u.IsAdmin() {
			continue
		}
		acc, ok := st.Access(u.ID)
		if !ok {
			continue
		}
		if s.writesCode(acc, from) && !s.writesCode(acc, to) {
			return false
		}
	}
	return true
}

// writesCode: acc may write comp itself or a registered component above it.
func (s *Server) writesCode(acc *users.Access, comp string) bool {
	segs := strings.Split(strings.Trim(comp, "/"), "/")
	for i := len(segs); i >= 1; i-- {
		c := strings.Join(segs[:i], "/")
		if i < len(segs) {
			if _, ok := s.Reg.Component(c); !ok {
				continue
			}
		}
		if acc.CanWriteTile(c) {
			return true
		}
	}
	return false
}

// backendPrincipal: a tile's backend — its instance token, or a cron or bus
// delivery acting for it: an element principal with no person behind it.
// Its own reach is self-only (tileLevel), but a frame or asset token minted
// for it would name no user and so read as an owner-driven frame — owner
// reach on every tile. A backend has no document to put a token in: it
// never gets one (the <head> injection, /api/xbin/frame-token).
func backendPrincipal(p auth.Principal) bool {
	return p.Component != "" && p.Via != "frame" && p.Via != "terminal"
}

// topTile is the outermost registered component on p's path (p's own first
// segment when none is registered): the root of the directory tree whose
// writers can write everything under it, nested components included.
func (s *Server) topTile(p string) string {
	segs := strings.Split(strings.Trim(p, "/"), "/")
	for i := 1; i <= len(segs); i++ {
		if _, ok := s.Reg.Component(strings.Join(segs[:i], "/")); ok {
			return strings.Join(segs[:i], "/")
		}
	}
	return segs[0]
}

// sameTileTree: a and b are components of one tile tree (never chrome).
func (s *Server) sameTileTree(a, b string) bool {
	return !isChrome(a) && !isChrome(b) && s.topTile(a) == s.topTile(b)
}

func htmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
	return r.Replace(s)
}

// handleDocs serves the embedded builder docs. Markdown files are wrapped in
// a small client-side viewer; ?raw=1 (and non-browser Accept) returns bytes.
// Both revalidate under the ETag of the bytes written (D299): the viewer's
// carry the person's appearance, and a .md URL without ?raw=1 answers by
// Accept (Vary).
func (s *Server) handleDocs(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(r.URL.Path, "/docs/")
	if rel == "" {
		rel = "index.md"
	}
	b, err := fs.ReadFile(s.DocsFS, rel)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Cache-Control", "no-cache")
	if strings.HasSuffix(rel, ".md") && r.URL.Query().Get("raw") == "" {
		varyOn(h, "Accept")
		if strings.Contains(r.Header.Get("Accept"), "text/html") {
			h.Set("Content-Type", "text/html; charset=utf-8")
			// The popup target of every shipped tile's links (ND11): its own
			// browsing-context group, so a tile that opened it keeps no handle.
			h.Set("Cross-Origin-Opener-Policy", "same-origin")
			serveValidated(w, r, fmt.Appendf(nil, docViewerHTML, htmlEscape(rel), s.appearanceMetas(r)))
			return
		}
	}
	if strings.HasSuffix(rel, ".svg") {
		// a page's picture: the viewer shows it as an <img>, where an SVG runs
		// nothing and loads nothing; opened by itself it can't either
		h.Set("Content-Type", "image/svg+xml")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
		serveValidated(w, r, b)
		return
	}
	h.Set("Content-Type", "text/plain; charset=utf-8")
	serveValidated(w, r, b)
}

// docViewerHTML is the docs' reader (%[1]s the doc, %[2]s the person's
// appearance metas, as the injection's): it follows the person (D184), on
// theme.css's tokens only — body type 14/20, code on the code well, links in
// the link colour. Its headings carry their anchors (slugOf's rule, a second
// one of a name -1, -2…), and it goes to the one the address names once the
// page is drawn: a tip's Learn more lands on its section (D414). A picture is
// an SVG file beside the page, an <img> that follows the page's colour scheme,
// at its own size: a narrow page scrolls it, so its words stay legible.
const docViewerHTML = `<!doctype html><html lang="en" data-bx-theme="auto"><head><meta charset="utf-8">
%[2]s<title>xbin docs — %[1]s</title>
<link rel="icon" type="image/svg+xml" href="/vendor/favicon.svg">
<link rel="stylesheet" href="/vendor/theme.css">
<style>body{max-width:52rem;margin:24px auto;padding:0 16px;font:var(--bx-font-body); letter-spacing:var(--bx-tracking-body);color:var(--bx-text);background:var(--bx-panel)}
h1{font:var(--bx-font-heading);letter-spacing:var(--bx-tracking-heading);margin:24px 0 12px}h2{font:var(--bx-font-title); letter-spacing:var(--bx-tracking-ui);margin:32px 0 8px}
h3{font:var(--bx-font-body); letter-spacing:var(--bx-tracking-body);font-weight:600;margin:24px 0 8px}p,ul,ol{margin:0 0 12px}
pre{background:var(--bx-code-bg);border:1px solid var(--bx-border);border-radius:var(--bx-radius);padding:12px 16px;overflow-x:auto;font:var(--bx-font-code); letter-spacing:var(--bx-tracking-code)}
code{font-family:var(--bx-mono); letter-spacing:var(--bx-tracking-code);font-size:.93em;background:var(--bx-panel-2);border:1px solid var(--bx-border);border-radius:var(--bx-radius);padding:0 4px}
pre code{font:inherit; letter-spacing:inherit;padding:0;border:0;background:none}
table{border-collapse:collapse;font:var(--bx-font-ui); letter-spacing:var(--bx-tracking-ui);font-variant-numeric:tabular-nums;margin:0 0 12px}
td,th{border:1px solid var(--bx-border);padding:4px 8px;text-align:left;vertical-align:top}th{background:var(--bx-panel-2);font-weight:600}
a{color:var(--bx-link);text-decoration:none}a:hover{text-decoration:underline}
:focus-visible{outline:var(--bx-focus-outline);outline-offset:var(--bx-focus-offset);box-shadow:var(--bx-focus-halo)}
p:has(>img){overflow-x:auto}img{display:block}h1,h2,h3,h4{scroll-margin-top:12px}
blockquote{margin:0 0 12px;padding:0 12px;border-left:2px solid var(--bx-border-strong);color:var(--bx-muted)}hr{border:0;border-top:1px solid var(--bx-border)}
.crumb{font:var(--bx-font-meta); letter-spacing:var(--bx-tracking-meta);color:var(--bx-muted)}</style></head><body>
<p class="crumb"><a href="/docs/index.md">← docs index</a></p><div id="doc">loading…</div>
<script type="module">
import {marked} from '/vendor/marked.esm.js';
const md = await (await fetch('/docs/%[1]s?raw=1')).text();
const doc = document.getElementById('doc');
doc.innerHTML = marked.parse(md);
const seen = new Map();
for (const h of doc.querySelectorAll('h1,h2,h3,h4,h5,h6')) {
  const s = [...h.textContent.toLowerCase()].map((c) => /[\p{L}\p{Nd}]/u.test(c) ? c : /[ _-]/.test(c) ? '-' : '').join('').replace(/^-+|-+$/g, '');
  const n = seen.get(s) || 0; seen.set(s, n + 1); h.id = n ? s + '-' + n : s;
}
const go = () => { let a = ''; try { a = decodeURIComponent(location.hash.slice(1)); } catch { return; } if (a) document.getElementById(a)?.scrollIntoView(); };
addEventListener('hashchange', go); go();
let moved = false; // (a picture above the section came in: there again, unless its reader has moved on)
for (const e of ['wheel', 'keydown', 'pointerdown', 'touchstart']) addEventListener(e, () => { moved = true; }, { once: true, passive: true });
Promise.all([...doc.querySelectorAll('img')].map((i) => i.decode().catch(() => {}))).then(() => { if (!moved) go(); });
</script></body></html>`
