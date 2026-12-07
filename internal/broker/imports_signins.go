package broker

// imports_signins.go — sign-ins for private repositories (D296;
// docs/protocol/imports.md "Sign-ins", docs/imported-tiles.md "Private
// repositories"): a user name and a token sent over https, or an ssh key
// xbind makes, which imports use to fetch from a repository that isn't
// public.
//
//	GET    /imports/signins[?tile=]           {vault, signins}: the workspace's (admins), a tile's (who may change its import settings), one's own drafts
//	POST   /imports/signins                   {kind, scope, tile?, source | host+prefix, username?, secret?, type?} → {signin}
//	DELETE /imports/signins/{id}              → {signin}
//	POST   /imports/signins/{id}/hostkey      {fingerprints?} → the host's keys now; with fingerprints, trusts them
//
// Who may is judged by scope with the rules that exist: a workspace
// sign-in is an admin's; a tile's whoever may change that tile's import
// settings (the plane's MayManageImport); a draft whoever may import a
// tile (mayImport), and it is its maker's alone. Only a person's own
// session makes, reads or removes one (or the admin tile's frame standing
// in for its person): never a tile's own credential, a coding agent's or a
// person's workspace agent. A secret travels only in a JSON body, is never
// answered, and lives in internal/gitauth's sealed map from then on.

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/gitauth"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/server"
)

// ImportKeys makes ssh keys and reads a host's keys (*gitsrc.Remote).
type ImportKeys interface {
	NewKey(ctx context.Context, sshURL, typ string) (*gitsrc.MadeKey, error)
	ScanHostKeys(ctx context.Context, sshURL string) (gitsrc.HostKeys, error)
}

// signInBodyMax bounds a sign-in request's body: a token is at most 4 KiB.
const signInBodyMax = 16 << 10

func (b *Broker) registerImportSignIns(srv *server.Server) {
	srv.RegisterAPI("GET /imports/signins", b.apiSignInsList)
	srv.RegisterAPI("POST /imports/signins", b.apiSignInsMake)
	srv.RegisterAPI("DELETE /imports/signins/{id}", b.apiSignInsRemove)
	srv.RegisterAPI("POST /imports/signins/{id}/hostkey", b.apiSignInsHostKey)
}

// signInRefusal answers a refusal of the sign-in routes.
func signInRefusal(w http.ResponseWriter, err error) {
	var ge *gitauth.Error
	if errors.As(err, &ge) {
		importRefusal(w, ge.Status, ge.Refusal, ge.Msg)
		return
	}
	var se *gitsrc.Error
	if errors.As(err, &se) {
		sourceErr(w, err)
		return
	}
	importRefusal(w, http.StatusInternalServerError, "", "the sign-in couldn't be kept: "+firstLine(err.Error()))
}

// signInCaller is who asks, as the sign-in routes judge them: a person's
// own session (a cookie, a bearer, the root token), or the admin tile's
// frame standing in for its person. A person's workspace agent, a tile's
// own credential (its terminal, a coding agent in it, its frame) and a
// read-only session asking to change something are refused. → the
// principal to judge, and the maker's name ("user:ana", "owner").
func (b *Broker) signInCaller(w http.ResponseWriter, r *http.Request, write bool) (auth.Principal, string, bool) {
	p := auth.PrincipalOf(r)
	if b.ImportSignIns == nil || b.ImportPlane == nil {
		importRefusal(w, http.StatusNotImplemented, "", "sign-ins for imports aren't available on this xbind")
		return p, "", false
	}
	p, ok := b.signInPerson(w, p)
	if !ok {
		return p, "", false
	}
	if write && p.ReadOnly() {
		server.WriteError(w, http.StatusForbidden, "read-only: a sign-in isn't made or removed in a read-only session", "/docs/auth.md")
		return p, "", false
	}
	return p, dialer(p), true
}

// signInPerson is the person p is to the sign-ins — p itself in their
// own session, or the person the admin tile's frame stands in for — or
// the refusal (403) of anyone else: a person's workspace agent, or a
// tile's own credential (its terminal, a coding agent in it, its frame,
// its backend). The sign-in routes and signin= on the routes that dial
// (namedSignIn) judge by it alike.
func (b *Broker) signInPerson(w http.ResponseWriter, p auth.Principal) (auth.Principal, bool) {
	if isDelegate(p) {
		server.WriteError(w, http.StatusForbidden, "sign-ins for imports hold secrets xbind sends to git hosts: a person makes, reads and removes them in their own session, never their workspace agent", importsDocs)
		return p, false
	}
	if p.Component != "" {
		d, ok := b.AdminFrameDriver(p)
		if !ok {
			server.WriteError(w, http.StatusForbidden, "sign-ins for imports are a person's to make, read and remove, in their own session: not a tile's credential (its terminal, a coding agent, its frame)", importsDocs)
			return p, false
		}
		p = d
	}
	return p, true
}

// mayChangeImport judges p (the principal r carries) on tile's import
// settings: the plane's rule, the one POST /imports/settings is judged by.
func (b *Broker) mayChangeImport(r *http.Request, tile string) error {
	return b.ImportPlane.MayManageImport(auth.PrincipalOf(r), tile)
}

// signInVisible reports whether the caller may see and act on sg: a
// workspace sign-in an admin, a tile's whoever may change the tile's import
// settings, a draft its maker (and an admin, to remove one).
func (b *Broker) signInVisible(r *http.Request, p auth.Principal, maker string, sg gitauth.SignIn) bool {
	switch sg.Scope {
	case gitauth.ScopeWorkspace:
		return b.IsAdmin(p)
	case gitauth.ScopeTile:
		return b.IsAdmin(p) || b.mayChangeImport(r, sg.Tile) == nil // an admin removes any, a deleted tile's too
	case gitauth.ScopeDraft:
		return sg.Maker == maker || b.IsAdmin(p)
	}
	return false
}

// GET /imports/signins[?tile=] — {vault, signins: [...]}: with tile, that
// tile's (who may change its import settings); without, the workspace's
// for an admin and the caller's own drafts. Metadata only; it works while
// the vault is sealed.
func (b *Broker) apiSignInsList(w http.ResponseWriter, r *http.Request) {
	tile := strings.Trim(strings.TrimSpace(r.URL.Query().Get("tile")), "/")
	if sealedRefused(w, sealedNone(tile, sealedNoImport)) {
		return
	}
	p, maker, ok := b.signInCaller(w, r, false)
	if !ok {
		return
	}
	var all []gitauth.SignIn
	if every := r.URL.Query().Get("all"); every == "1" || every == "true" {
		// every sign-in of every scope — a deleted tile's that lingers among
		// them — for an admin to see and remove (the review of 2026-12-07)
		if !b.IsAdmin(p) {
			server.WriteError(w, http.StatusForbidden, "every tile's sign-ins are a workspace admin's to list: list yours, or a tile's whose import settings you may change (?tile=)", importsDocs)
			return
		}
		got, err := b.ImportSignIns.List(gitauth.Filter{})
		if err != nil {
			signInRefusal(w, err)
			return
		}
		server.WriteJSON(w, http.StatusOK, map[string]any{"vault": b.ImportSignIns.VaultState(), "signins": got})
		return
	}
	if tile != "" {
		if err := b.mayChangeImport(r, tile); err != nil {
			importActErr(w, err)
			return
		}
		got, err := b.ImportSignIns.List(gitauth.Filter{Scope: gitauth.ScopeTile, Tile: tile})
		if err != nil {
			signInRefusal(w, err)
			return
		}
		all = got
	} else {
		if b.IsAdmin(p) {
			got, err := b.ImportSignIns.List(gitauth.Filter{Scope: gitauth.ScopeWorkspace})
			if err != nil {
				signInRefusal(w, err)
				return
			}
			all = got
		}
		mine, err := b.ImportSignIns.List(gitauth.Filter{Scope: gitauth.ScopeDraft, Maker: maker})
		if err != nil {
			signInRefusal(w, err)
			return
		}
		all = append(all, mine...)
	}
	if all == nil {
		all = []gitauth.SignIn{}
	}
	server.WriteJSON(w, http.StatusOK, map[string]any{"vault": b.ImportSignIns.VaultState(), "signins": all})
}

// signInBody is POST /imports/signins' body.
type signInBody struct {
	Kind     string  `json:"kind"`  // token | ssh
	Scope    string  `json:"scope"` // workspace | tile | draft
	Tile     string  `json:"tile"`
	Source   string  `json:"source"` // the repository it is for (a tile's: its own source)
	Host     string  `json:"host"`   // or, for a workspace sign-in, a host and a path prefix
	Prefix   string  `json:"prefix"`
	Username string  `json:"username"`
	Secret   *string `json:"secret"` // a token's, in this body alone
	Type     string  `json:"type"`   // an ssh key's: auto | mldsa44-ed25519 | rsa4096
}

// secretInAddress refuses a request whose address carries what belongs in
// the body: an address is logged, kept in histories, sent as a Referer.
func secretInAddress(w http.ResponseWriter, r *http.Request) bool {
	q := r.URL.Query()
	for _, k := range []string{"secret", "token", "password"} {
		if q.Has(k) {
			importRefusal(w, http.StatusBadRequest, "secret-in-address", "A secret goes in the request's JSON body, never in its address: an address is written to logs and histories. Nothing was kept; make the sign-in again, and replace that token at its host if the address was sent anywhere.")
			return true
		}
	}
	return false
}

// decodeSignIn reads a sign-in request's JSON body, at most signInBodyMax
// bytes. Its error never quotes the body.
func decodeSignIn(w http.ResponseWriter, r *http.Request, v any, need string) bool {
	r.Body = http.MaxBytesReader(w, r.Body, signInBodyMax)
	if err := server.DecodeJSON(r, v); err != nil {
		var mb *http.MaxBytesError
		if errors.As(err, &mb) {
			importRefusal(w, http.StatusRequestEntityTooLarge, "too-large", "the request is larger than 16 KiB: no sign-in's is")
			return false
		}
		importRefusal(w, http.StatusBadRequest, "invalid", "need "+need)
		return false
	}
	return true
}

// POST /imports/signins {kind, scope, tile?, source | host+prefix,
// username?, secret?, type?} — make a sign-in. A token: the secret in this
// body, kept sealed, never answered. An ssh key: xbind makes it (dialing
// the host for its keys and which key types it takes) and answers its
// public half, to add at the host. → 201 {signin}.
func (b *Broker) apiSignInsMake(w http.ResponseWriter, r *http.Request) {
	if secretInAddress(w, r) {
		return
	}
	var body signInBody
	if !decodeSignIn(w, r, &body, "{kind, scope, tile?, source | host+prefix, username?, secret?, type?}") {
		return
	}
	var secret []byte
	sentSecret := body.Secret != nil
	if sentSecret {
		secret = []byte(*body.Secret)
		body.Secret = nil
	}
	defer clear(secret)
	tile := strings.Trim(strings.TrimSpace(body.Tile), "/")
	if sealedRefused(w, sealedNone(tile, sealedNoImport)) {
		return
	}
	p, maker, ok := b.signInCaller(w, r, true)
	if !ok || !ownRequest(w, r) {
		return
	}
	switch {
	case body.Kind != gitsrc.KindToken && body.Kind != gitsrc.KindSSH:
		importRefusal(w, http.StatusBadRequest, "invalid", `kind is "token" (a user name and a token or password, over https) or "ssh" (a key xbind makes)`)
		return
	case body.Kind == gitsrc.KindToken && len(secret) == 0:
		importRefusal(w, http.StatusBadRequest, "invalid", "a token sign-in needs its secret: the token or password, in the body's secret")
		return
	case body.Kind == gitsrc.KindSSH && sentSecret:
		importRefusal(w, http.StatusBadRequest, "invalid", "an ssh sign-in's key is made by xbind: send no secret")
		return
	case body.Kind == gitsrc.KindToken && body.Type != "":
		importRefusal(w, http.StatusBadRequest, "invalid", "type is an ssh key's")
		return
	}
	n := gitauth.NewSignIn{Scope: body.Scope, Maker: maker, Username: body.Username}
	var dialURL string // where an ssh key's host is dialed
	switch body.Scope {
	case gitauth.ScopeWorkspace:
		if !b.IsAdmin(p) {
			server.WriteError(w, http.StatusForbidden, "a workspace sign-in serves every import from what it reaches, so a workspace admin makes it: make one for your import instead (scope draft, or tile)", importsDocs)
			return
		}
		if tile != "" {
			importRefusal(w, http.StatusBadRequest, "invalid", "a workspace sign-in names no tile")
			return
		}
		switch {
		case body.Source != "" && body.Host == "":
			h, pre, err := gitauth.Place(body.Kind, body.Source)
			if err != nil {
				signInRefusal(w, err)
				return
			}
			n.Host, n.Prefix = h, pre
		case body.Host != "" && body.Source == "":
			n.Host, n.Prefix = body.Host, body.Prefix
		default:
			importRefusal(w, http.StatusBadRequest, "invalid", "a workspace sign-in names a source, or a host and an optional path prefix: one of them")
			return
		}
	case gitauth.ScopeTile:
		if tile == "" {
			importRefusal(w, http.StatusBadRequest, "invalid", "a tile's sign-in names its tile")
			return
		}
		if err := b.mayChangeImport(r, tile); err != nil {
			importActErr(w, err)
			return
		}
		it, imported := b.ImportPlane.ImportOf(tile)
		if !imported {
			importRefusal(w, http.StatusConflict, "not-imported", tile+" doesn't follow a repository: a sign-in for it is made with the import (scope draft), or for the workspace")
			return
		}
		h, pre, err := gitauth.Place(body.Kind, it.Import.URL)
		if err != nil {
			signInRefusal(w, err)
			return
		}
		n.Tile, n.Host, n.Prefix, dialURL = tile, h, pre, it.Import.URL
	case gitauth.ScopeDraft:
		if !b.mayImport(w, r, "") {
			return
		}
		if body.Source == "" || tile != "" {
			importRefusal(w, http.StatusBadRequest, "invalid", "a draft sign-in names the source it is for, and no tile")
			return
		}
		h, pre, err := gitauth.Place(body.Kind, body.Source)
		if err != nil {
			signInRefusal(w, err)
			return
		}
		n.Host, n.Prefix = h, pre
	default:
		importRefusal(w, http.StatusBadRequest, "invalid", `scope is "workspace" (an admin's, for a host and path prefix), "tile" (an imported tile's own) or "draft" (yours, for an import you are about to make)`)
		return
	}
	var sg gitauth.SignIn
	var err error
	if body.Kind == gitsrc.KindToken {
		sg, err = b.ImportSignIns.MakeToken(n, secret)
	} else {
		if dialURL == "" {
			dialURL = sshAddress(body.Source, n.Host, n.Prefix)
		}
		sg, err = b.makeKey(w, r, n, dialURL, body.Type)
		if err == nil && sg.ID == "" {
			return // answered (the dial gate)
		}
	}
	if err != nil {
		signInRefusal(w, err)
		return
	}
	if sg.Scope == gitauth.ScopeTile {
		b.publishSignIn(sg.Tile, &sg, maker)
	} else if sg.Scope == gitauth.ScopeWorkspace {
		b.signInChanged("")
	}
	server.WriteJSON(w, http.StatusCreated, map[string]any{"signin": sg})
}

// sshAddress is the ssh address a key is made at: the source's, or the host
// and prefix's (the user git, the path the prefix).
func sshAddress(source, host, prefix string) string {
	if source != "" {
		if c, err := gitsrc.Parse(source); err == nil {
			return c.Splits[0].URL
		}
	}
	if prefix == "" {
		prefix = "x"
	}
	return "ssh://git@" + host + "/" + prefix + ".git"
}

// makeKey makes an ssh key for n at dialURL, under the dial gate (counted,
// bounded, one of xbind's git slots): a zero SignIn with no error is an
// answer already given.
func (b *Broker) makeKey(w http.ResponseWriter, r *http.Request, n gitauth.NewSignIn, dialURL, typ string) (gitauth.SignIn, error) {
	if b.ImportKeys == nil {
		return gitauth.SignIn{}, &gitauth.Error{Status: http.StatusNotImplemented, Msg: "this xbind can't make ssh keys"}
	}
	switch b.ImportSignIns.VaultState() { // nothing is dialed for a key that can't be kept
	case "sealed":
		return gitauth.SignIn{}, gitauth.ErrSealed
	case "locked":
		return gitauth.SignIn{}, gitauth.ErrLocked
	}
	done, ok := b.dialFor(w, r)
	if !ok {
		return gitauth.SignIn{}, nil
	}
	defer done()
	k, err := b.ImportKeys.NewKey(r.Context(), dialURL, typ)
	if err != nil {
		return gitauth.SignIn{}, err
	}
	defer clear(k.Private)
	return b.ImportSignIns.MakeKey(n, k)
}

// DELETE /imports/signins/{id} — remove a sign-in. It works whatever the
// vault's state. → {signin}.
func (b *Broker) apiSignInsRemove(w http.ResponseWriter, r *http.Request) {
	p, maker, ok := b.signInCaller(w, r, true)
	if !ok || !ownRequest(w, r) {
		return
	}
	id := r.PathValue("id")
	sg, found := b.ImportSignIns.Get(id)
	if !found || !b.signInVisible(r, p, maker, sg) { // one the caller may not act on is no sign-in of theirs: 404 alike
		signInRefusal(w, gitauth.ErrNotFound)
		return
	}
	gone, err := b.ImportSignIns.Remove(id, maker)
	if err != nil {
		signInRefusal(w, err)
		return
	}
	if gone.Scope == gitauth.ScopeTile {
		b.publishSignIn(gone.Tile, nil, maker)
	} else if gone.Scope == gitauth.ScopeWorkspace {
		b.signInChanged("")
	}
	server.WriteJSON(w, http.StatusOK, map[string]any{"signin": gone})
}

// POST /imports/signins/{id}/hostkey {fingerprints?} — the keys an ssh
// sign-in's host presents now, beside those the sign-in trusts:
// {signin, trusted, now, same}. With fingerprints — exactly those of now, as
// the person compared them with what the host publishes — the sign-in
// trusts them from then on: {signin}.
func (b *Broker) apiSignInsHostKey(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Fingerprints []string `json:"fingerprints"`
	}
	if !decodeSignIn(w, r, &body, "{fingerprints?}") {
		return
	}
	p, maker, ok := b.signInCaller(w, r, true)
	if !ok || !ownRequest(w, r) {
		return
	}
	id := r.PathValue("id")
	sg, found := b.ImportSignIns.Get(id)
	if !found || !b.signInVisible(r, p, maker, sg) {
		signInRefusal(w, gitauth.ErrNotFound)
		return
	}
	if sg.Kind != gitsrc.KindSSH {
		importRefusal(w, http.StatusBadRequest, "invalid", "only an ssh sign-in trusts host keys")
		return
	}
	if b.ImportKeys == nil {
		importRefusal(w, http.StatusNotImplemented, "", "this xbind can't read a host's keys")
		return
	}
	dialURL := sshAddress("", sg.Host, sg.Prefix)
	if it, imported := b.ImportPlane.ImportOf(sg.Tile); sg.Scope == gitauth.ScopeTile && imported {
		dialURL = it.Import.URL
	}
	done, ok := b.dialFor(w, r)
	if !ok {
		return
	}
	defer done()
	now, err := b.ImportKeys.ScanHostKeys(r.Context(), dialURL)
	if err != nil {
		sourceErr(w, err)
		return
	}
	fps := func(keys []gitsrc.HostKey) []string {
		out := make([]string, len(keys))
		for i, k := range keys {
			out[i] = k.Fingerprint
		}
		slices.Sort(out)
		return out
	}
	if body.Fingerprints == nil {
		server.WriteJSON(w, http.StatusOK, map[string]any{"signin": sg, "trusted": sg.HostKeys, "now": now.Keys,
			"same": slices.Equal(fps(sg.HostKeys), fps(now.Keys))})
		return
	}
	asked := slices.Clone(body.Fingerprints)
	slices.Sort(asked)
	if !slices.Equal(asked, fps(now.Keys)) {
		importRefusal(w, http.StatusConflict, "moved", sg.Host+" presents other keys than the ones you named: look at its keys again, compare them with what "+sg.Host+" publishes, and name exactly those.")
		return
	}
	got, err := b.ImportSignIns.SetHostKeys(id, now, maker)
	if err != nil {
		signInRefusal(w, err)
		return
	}
	if got.Scope == gitauth.ScopeTile {
		b.publishSignIn(got.Tile, &got, maker)
	} else if got.Scope == gitauth.ScopeWorkspace {
		b.signInChanged("")
	}
	server.WriteJSON(w, http.StatusOK, map[string]any{"signin": got})
}

// publishSignIn is the imports event of a tile whose sign-in changed: op
// "signin", the sign-in's kind and scope (nil: it has none now) and who.
// The event reaches the tile's writers, not only who may change its
// import settings: its names (an id, a user name, a fingerprint) are read
// again with GET /imports, by those who may.
func (b *Broker) publishSignIn(tile string, sg *gitauth.SignIn, by string) {
	b.signInChanged(tile)
	pub, ok := b.ImportPlane.(interface {
		PublishImport(tile, op string, data map[string]any)
	})
	if !ok || tile == "" {
		return
	}
	data := map[string]any{"by": by, "signin": nil}
	if sg != nil {
		data["signin"] = signInKind(*sg)
	}
	pub.PublishImport(tile, "signin", data)
}

// signInChanged ends the sharing of tile's last check (every tile's for
// ""): the next check signs in with what there is now (imports.Service
// SignInChanged).
func (b *Broker) signInChanged(tile string) {
	if s, ok := b.ImportActs.(interface{ SignInChanged(string) }); ok {
		s.SignInChanged(tile)
	}
}

// signInBrief is a sign-in as an import's item and its event name it.
func signInBrief(sg gitauth.SignIn) map[string]any {
	out := map[string]any{"id": sg.ID, "kind": sg.Kind, "scope": sg.Scope, "host": sg.Host}
	if sg.Username != "" {
		out["username"] = sg.Username
	}
	if sg.KeyType != "" {
		out["keyType"], out["fingerprint"] = sg.KeyType, sg.Fingerprint
	}
	if sg.CanBePostQuantum {
		out["canBePostQuantum"] = true
	}
	return out
}

// signInKind is a sign-in as anyone who reads a tile may see it: its kind
// and scope, nothing that names a person, a key or the sign-in itself.
func signInKind(sg gitauth.SignIn) map[string]any {
	return map[string]any{"kind": sg.Kind, "scope": sg.Scope}
}

// importSignInOf is GET /imports' item's signin: the sign-in tile's runs use
// for its source (its own, else the workspace's), metadata only — in full
// (signInBrief) to someone who may change the tile's import settings
// (manage), its kind and scope alone to every other reader: a token's user
// name is often a person's login, an admin's bot's for a workspace
// sign-in (the review of 2026-12-07).
func (b *Broker) importSignInOf(tile, url string, manage bool) any {
	if b.ImportSignIns == nil {
		return nil
	}
	if sg, ok := b.ImportSignIns.For(gitsrc.Scope{Tile: tile}, url); ok {
		if !manage {
			return signInKind(sg)
		}
		return signInBrief(sg)
	}
	return nil
}

// ImportAttaching reports whether POST /imports/attach gave tile a sign-in
// whose deploy hasn't committed the import yet: the store keeps a tile's
// sign-in while this or the plane's record says it is imported (boot's
// gitauth.Options.Imported).
func (b *Broker) ImportAttaching(tile string) bool {
	_, ok := b.importAttaching.Load(tile)
	return ok
}

// claimSignIn claims the draft id names for this request, which makes a
// tile with it (create, attach, settings), at its start: a second request
// naming the draft while this one runs is refused (409, refusal "signin")
// before it makes anything. A tile's own sign-in, or none, needs no claim.
// → release, for when the request ends (a no-op once the draft is the
// tile's); false: answered.
func (b *Broker) claimSignIn(w http.ResponseWriter, r *http.Request, id string) (func(), bool) {
	if id == "" || b.ImportSignIns == nil {
		return func() {}, true
	}
	if sg, ok := b.ImportSignIns.Get(id); !ok || sg.Scope != gitauth.ScopeDraft {
		return func() {}, true // (namedSignIn judged it: the tile's own)
	}
	p, ok := b.signInPerson(w, auth.PrincipalOf(r))
	if !ok {
		return nil, false
	}
	release, err := b.ImportSignIns.Claim(id, dialer(p))
	if err != nil {
		var ge *gitauth.Error
		if errors.As(err, &ge) && ge.Refusal == "not-found" {
			importRefusal(w, http.StatusNotFound, "signin", "no such sign-in of yours: "+clipText(id, 40)+" (a draft you made in the last hour, or the tile's own)")
			return nil, false
		}
		signInRefusal(w, err)
		return nil, false
	}
	return release, true
}

// namedSignIn reads the sign-in a request named for its runs (resolve,
// create, attach: a draft of the caller's; settings: also the tile's own)
// and answers ctx for those runs. "" names none: ctx with tile alone. A
// sign-in is named only by the callers the sign-in routes take
// (signInPerson): never a tile's credential or a workspace agent, whatever
// grant its tile holds. false: answered (403 for such a caller, 404 for a
// sign-in that isn't the caller's to name).
func (b *Broker) namedSignIn(w http.ResponseWriter, r *http.Request, id, tile string) (context.Context, bool) {
	ctx := gitsrc.WithScope(r.Context(), gitsrc.Scope{Tile: tile})
	if id == "" {
		return ctx, true
	}
	if b.ImportSignIns == nil {
		importRefusal(w, http.StatusNotImplemented, "", "sign-ins for imports aren't available on this xbind")
		return ctx, false
	}
	p, ok := b.signInPerson(w, auth.PrincipalOf(r)) // only the callers the sign-in routes take (the review of 2026-12-07)
	if !ok {
		return ctx, false
	}
	sg, found := b.ImportSignIns.Get(id)
	switch {
	case !found:
	case sg.Scope == gitauth.ScopeDraft && sg.Maker == dialer(p):
		return gitsrc.WithScope(r.Context(), gitsrc.Scope{Tile: tile, SignIn: id}), true
	case sg.Scope == gitauth.ScopeTile && tile != "" && sg.Tile == tile:
		return gitsrc.WithScope(r.Context(), gitsrc.Scope{Tile: tile, SignIn: id}), true
	}
	importRefusal(w, http.StatusNotFound, "signin", "no such sign-in of yours: "+clipText(id, 40)+" (a draft you made in the last hour, or the tile's own)")
	return ctx, false
}

// keepSignIn makes the draft a request named the sign-in of tile, which
// follows its repository now; the tile's own needs nothing.
func (b *Broker) keepSignIn(r *http.Request, id, tile string) {
	if id == "" || b.ImportSignIns == nil {
		return
	}
	p := auth.PrincipalOf(r)
	if d, ok := b.AdminFrameDriver(p); ok {
		p = d
	}
	maker := dialer(p)
	if sg, ok := b.ImportSignIns.Get(id); !ok || sg.Scope != gitauth.ScopeDraft {
		return
	}
	sg, err := b.ImportSignIns.Attach(id, tile, maker)
	if err != nil {
		slog.Warn("imports: a draft sign-in couldn't become its tile's", "signin", id, "tile", tile, "err", err)
		return
	}
	b.publishSignIn(tile, &sg, maker)
}

// signInFits refuses a named sign-in that isn't for the address the
// request's runs dial: another host, or a kind its scheme doesn't take (a
// sign-in is only ever sent to the host it was made for). true: it fits, or
// none was named.
func (b *Broker) signInFits(w http.ResponseWriter, id, url string) bool {
	if id == "" || b.ImportSignIns == nil {
		return true
	}
	sg, ok := b.ImportSignIns.Get(id)
	d, dok := gitsrc.Dialed(url)
	if ok && dok && sg.Host == d.Host && sg.Kind == gitsrc.KindFor(d.Scheme) {
		return true
	}
	what := "a " + sg.Kind + " sign-in for " + sg.Host
	switch {
	case !dok:
		what = "a sign-in"
	case gitsrc.KindFor(d.Scheme) == "":
		importRefusal(w, http.StatusBadRequest, "insecure", url+" is a "+d.Scheme+":// address: a sign-in is sent over https or ssh only, never where anyone on the path could read it.")
		return false
	}
	importRefusal(w, http.StatusBadRequest, "signin", "The sign-in "+id+" is "+what+": the repository is at "+url+", so xbind won't send it there. Make one for that address.")
	return false
}

func clipText(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

// signInFields adds what a failed look-up says of sign-ins to an error's
// answer: needsSignIn when one could open the repository, signin when one
// was sent and refused.
func signInFields(out map[string]any, err error) {
	var se *gitsrc.Error
	if !errors.As(err, &se) {
		return
	}
	if se.NeedsSignIn != nil {
		out["needsSignIn"] = se.NeedsSignIn
	}
	if se.SignIn != nil {
		out["signin"] = se.SignIn
	}
}
