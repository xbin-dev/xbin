package broker

// importacts.go — what people do to an imported tile (D289): ask its
// repository what it publishes now, install a version now or roll back to
// one it ran, fetch a version for the diff of what it changes, its update
// settings (mode, wait, what it follows, a hold), and stop following it.
//
//	POST /imports/check    {tile, install?}                 write access on the tile
//	POST /imports/update   {tile, to?, expect?}             a tile manager, in their own session
//	POST /imports/fetch    {tile, commit}                   a tile manager, in their own session
//	POST /imports/settings {tile, policy?, follow?, hold?}  a tile manager, in their own session
//	POST /imports/detach   {tile}                           a tile manager, in their own session
//
// Who may is the plane's to judge (MayCheckImport, MayManageImport: the
// same authority table every deployment act is judged by); what happens is
// the update service's (internal/imports), behind ImportActs. A person's
// workspace agent reaches only check (delegateclass.go), and only as a look:
// xbind makes its install false, so an agent's question never installs
// anything. Every refusal is a sentence a person reads, with a word a
// client acts on (docs/protocol/imports.md).

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/imports"
	"github.com/xbin-dev/xbin/internal/server"
)

// ImportActs is the update service's side of the acts (*imports.Service).
type ImportActs interface {
	Check(ctx context.Context, tile string, install bool) (imports.Item, int64, error)
	Update(ctx context.Context, tile string, r imports.UpdateRequest) (int64, imports.Item, error)
	Hold(ctx context.Context, tile, by, why string) (imports.Item, error)
	Resume(ctx context.Context, tile, by string) (imports.Item, error)
	SettingsAs(ctx context.Context, tile, by string, who *auth.Principal, policy *deployments.ImportPolicy, follow *gitsrc.Follow) (imports.Item, int64, error)
	Fetch(ctx context.Context, tile, version string) (string, error)
	Detach(ctx context.Context, tile, by string) error
	Item(tile string) (imports.Item, bool)
	Defaults() imports.PolicyWire
	Kick()
}

// SetImportService installs the update service: the acts' routes, and the
// listing's and /components' word on what it last saw.
func (b *Broker) SetImportService(s ImportActs) {
	b.ImportActs = s
	b.ImportChecker = importChecker{s}
}

// importChecker is ImportChecker over the update service.
type importChecker struct{ s ImportActs }

func (c importChecker) Defaults() any { return c.s.Defaults() }
func (c importChecker) Kick()         { c.s.Kick() }
func (c importChecker) Item(tile string) (any, bool, bool) {
	it, ok := c.s.Item(tile)
	return it, ok && it.Next != nil, ok
}

func (b *Broker) registerImportActs(srv *server.Server) {
	srv.RegisterAPI("POST /imports/check", b.apiImportsCheck)
	srv.RegisterAPI("POST /imports/update", b.apiImportsUpdate)
	srv.RegisterAPI("POST /imports/fetch", b.apiImportsFetch)
	srv.RegisterAPI("POST /imports/settings", b.apiImportsSettings)
	srv.RegisterAPI("POST /imports/detach", b.apiImportsDetach)
}

// importActStatus is the status of an act's refusal word (imports.ActError).
var importActStatus = map[string]int{
	"not-imported":    http.StatusNotFound,
	"invalid":         http.StatusBadRequest,
	"unknown-version": http.StatusBadRequest,
	"unreachable":     http.StatusBadGateway,
}

// importActErr answers an act's error: the service's sentence and word, the
// plane's refusal as the plane words it, or what stopped it.
func importActErr(w http.ResponseWriter, err error) {
	var ae *imports.ActError
	var rv *deployments.ImportReview
	var de *deployments.Error
	switch {
	case errors.As(err, &ae):
		status, ok := importActStatus[ae.Refusal]
		if !ok {
			status = http.StatusConflict // pinned, busy, moved, up-to-date, failed, held
		}
		importRefusal(w, status, ae.Refusal, ae.Text, importActMore(ae))
	case errors.As(err, &rv):
		importRefusal(w, http.StatusConflict, "review", "This version needs a tile manager's review before it is installed: it "+strings.TrimSuffix(rv.Why, ".")+".")
	case errors.As(err, &de):
		out := map[string]any{"error": de.Msg, "docs": de.Docs()}
		switch {
		case de.Refusal != "":
			out["refusal"] = de.Refusal
		case de.Status == http.StatusNotFound: // the plane's word for a tile that has no import
			out["refusal"] = "not-imported"
		}
		server.WriteJSON(w, de.Status, out)
	case errors.Is(err, context.Canceled):
		importRefusal(w, http.StatusServiceUnavailable, "", "xbind is stopping, or the request was cancelled: nothing more was done. Try again in a moment.")
	case errors.Is(err, context.DeadlineExceeded):
		importRefusal(w, http.StatusGatewayTimeout, "unreachable", "the repository didn't answer in time. Try again later.")
	default:
		importRefusal(w, http.StatusInternalServerError, "", "the import couldn't be changed: "+firstLine(err.Error()))
	}
}

// importGate answers a refusal of the plane's judgement of p on tile.
func importGate(w http.ResponseWriter, err error) bool {
	if err == nil {
		return true
	}
	importActErr(w, err)
	return false
}

// importActor is who an act is by, as the record and the deploy log name
// them: the person ("user:ana"), the root token's "owner" — and for the
// admin tile's frame, the person it stands in for.
func (b *Broker) importActor(p auth.Principal) string {
	if p.Component != "" {
		if d, ok := b.AdminFrameDriver(p); ok {
			p = d
		}
	}
	if p.UserID != "" {
		return "user:" + p.UserID
	}
	return "owner"
}

// importItem is one GET /imports item as the acts answer it: the service's
// item and what p may do with it.
func (b *Broker) importItem(p auth.Principal, it imports.Item) map[string]any {
	out := map[string]any{}
	if raw, err := json.Marshal(it); err == nil {
		_ = json.Unmarshal(raw, &out)
	}
	withNewerTags(out)
	check, manage := b.ImportPlane.ImportCans(p, it.Tile)
	out["can"] = map[string]bool{"check": check, "update": manage, "settings": manage}
	return out
}

// withNewerTags lifts a pinned import's newer version tags (state.check.
// newerTags, a person's check's) to the item's top, where the Source
// section reads them.
func withNewerTags(item map[string]any) {
	st, _ := item["state"].(map[string]any)
	ck, _ := st["check"].(map[string]any)
	if tags, ok := ck["newerTags"].([]any); ok && len(tags) > 0 {
		item["newerTags"] = tags
	}
}

// decodeImportAct reads an act's body and its tile: the tile's path made
// plain, a sealed path refused, the halves wired.
func (b *Broker) decodeImportAct(w http.ResponseWriter, r *http.Request, body any, tile *string, need string) bool {
	if err := server.DecodeJSON(r, body); err != nil {
		server.WriteError(w, http.StatusBadRequest, "need "+need, importsDocs)
		return false
	}
	*tile = strings.Trim(strings.TrimSpace(*tile), "/")
	switch {
	case *tile == "":
		server.WriteError(w, http.StatusBadRequest, "need "+need+": tile is the imported tile's path", importsDocs)
		return false
	case sealedRefused(w, sealedNone(*tile, sealedNoImport)):
		return false
	}
	if b.ImportPlane == nil || b.ImportActs == nil {
		importRefusal(w, http.StatusNotImplemented, "", "imported tiles aren't available on this xbind")
		return false
	}
	return true
}

// isDelegate: p is a person's workspace agent.
func isDelegate(p auth.Principal) bool { return p.Agent != "" || p.Via == "delegate" }

// POST /imports/check {tile, install?} — ask the repository what it
// publishes now (one ls-remote), then, unless install is false, apply the
// policy: a version whose wait is over installs (mode auto), managers are
// told (notify). → the item after it, and deploy when an update started.
// Write access on the tile. Only a person's own session's check applies the
// policy (checkInstalls): a person's workspace agent and a tile's own
// sessions only look — their install is false whatever they send, and a
// look changes nothing at all.
func (b *Broker) apiImportsCheck(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Tile    string `json:"tile"`
		Install *bool  `json:"install"`
	}
	if !b.decodeImportAct(w, r, &body, &body.Tile, "{tile, install?}") {
		return
	}
	p := auth.PrincipalOf(r)
	if isDelegate(p) && (!p.CanReadTile(body.Tile) || b.agentHides(p, body.Tile)) {
		// the agent learns nothing of a tile it may not name (server.noTileFor's words)
		server.WriteJSON(w, http.StatusNotFound, map[string]any{"error": "nothing here for " + p.UserID + "'s agent: it reaches only tiles " + p.UserID + " can read", "refusal": "hidden"})
		return
	}
	if !importGate(w, b.ImportPlane.MayCheckImport(p, body.Tile)) {
		return
	}
	asked := body.Install == nil || *body.Install
	install := asked && b.checkInstalls(p)
	item, deploy, err := b.ImportActs.Check(r.Context(), body.Tile, install)
	if err != nil {
		importActErr(w, err)
		return
	}
	out := b.importItem(p, item)
	if deploy != 0 {
		out["deploy"] = deploy
	}
	if asked && !install && !isDelegate(p) {
		out["note"] = checkLooksNote // a tile's own session asked for more than a look
	}
	server.WriteJSON(w, http.StatusOK, out)
}

// checkLooksNote is said to a tile's own session whose check asked to apply
// the policy: it looked, and why that is all.
const checkLooksNote = "This check only looked: a check from a tile's own session (its terminal, a coding agent) records nothing and installs nothing. An update that is due installs at xbind's next check, or when a person checks for updates in their own session."

// checkInstalls reports whether p's check may apply the policy — record what
// it saw and install what is due — or only looks. A person's own session
// does, and the admin tile's frame standing in for its person
// (AdminFrameDriver), as for the acts it may do there. Nothing else: not a
// person's workspace agent, and not a tile's own credential — a terminal's
// or a coding agent's session token lives in the tile's sandbox, where the
// tile's own code and an agent run, and on an imported tile nothing in that
// sandbox makes main change. A check there would not choose the version, but
// it would choose the moment: the wait counts from the first sight of a
// version, and with no wait the sight is the install. The daily check, and a
// person's own, apply the policy.
func (b *Broker) checkInstalls(p auth.Principal) bool {
	if isDelegate(p) {
		return false
	}
	if p.Component == "" {
		return true
	}
	_, ok := b.AdminFrameDriver(p)
	return ok
}

// POST /imports/update {tile, to?, expect?} — install a version now,
// whatever the wait, the mode, a failure or a review: the newest version
// seen, or to — a version seen, or one the tile ran before (a roll back,
// which holds updates there). expect is the commit the person saw main
// run: 409 moved when it runs another now. → {deploy, item}; the build goes
// on after the answer, and the item's state and the imports event say how
// it ended. A tile manager, in their own session; judged again where the
// swap commits.
func (b *Broker) apiImportsUpdate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Tile   string `json:"tile"`
		To     string `json:"to"`
		Expect string `json:"expect"`
	}
	if !b.decodeImportAct(w, r, &body, &body.Tile, "{tile, to?, expect?}") {
		return
	}
	p := auth.PrincipalOf(r)
	if !importGate(w, b.ImportPlane.MayManageImport(p, body.Tile)) {
		return
	}
	deploy, item, err := b.ImportActs.Update(r.Context(), body.Tile, imports.UpdateRequest{To: strings.TrimSpace(body.To),
		Expect: strings.TrimSpace(body.Expect), By: b.importActor(p), Reviewed: true, Principal: &p})
	if err != nil {
		importActErr(w, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, map[string]any{"deploy": deploy, "item": b.importItem(p, item)})
}

// POST /imports/fetch {tile, commit} — bring a version seen into the
// tile's stage and record its checkpoint, deploying nothing: what the diff
// of an update compares (GET /deployments/diff?to=<checkpoint>). → {checkpoint}.
// A tile manager, in their own session.
func (b *Broker) apiImportsFetch(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Tile   string `json:"tile"`
		Commit string `json:"commit"`
	}
	if !b.decodeImportAct(w, r, &body, &body.Tile, "{tile, commit}") {
		return
	}
	p := auth.PrincipalOf(r)
	if !importGate(w, b.ImportPlane.MayManageImport(p, body.Tile)) {
		return
	}
	cp, err := b.ImportActs.Fetch(r.Context(), body.Tile, strings.TrimSpace(body.Commit))
	if err != nil {
		importActErr(w, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, map[string]any{"checkpoint": cp})
}

// POST /imports/settings {tile, policy?, follow?, hold?} — the tile's own
// update policy ({mode, wait}; an empty field takes the workspace's), what
// it follows (checked at once: a name the repository doesn't publish
// changes nothing; the new head installs unless updates are held), and a
// hold (true) or its end (false). → the item, and deploy when a changed
// follow started an install. A tile manager, in their own session.
func (b *Broker) apiImportsSettings(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Tile   string                    `json:"tile"`
		Policy *deployments.ImportPolicy `json:"policy"`
		Follow *gitsrc.Follow            `json:"follow"`
		Hold   *bool                     `json:"hold"`
		SignIn string                    `json:"signin"` // a draft sign-in of the caller's, which becomes the tile's (D296)
	}
	if !b.decodeImportAct(w, r, &body, &body.Tile, "{tile, policy?, follow?, hold?, signin?}") {
		return
	}
	body.SignIn = strings.TrimSpace(body.SignIn)
	if body.Policy == nil && body.Follow == nil && body.Hold == nil && body.SignIn == "" {
		server.WriteError(w, http.StatusBadRequest, "need {tile, policy?, follow?, hold?, signin?}: name at least one setting to change", importsDocs)
		return
	}
	p := auth.PrincipalOf(r)
	if !importGate(w, b.ImportPlane.MayManageImport(p, body.Tile)) {
		return
	}
	if body.SignIn != "" { // a draft named: the tile's from now, before the act's runs (D296)
		if _, ok := b.namedSignIn(w, r, body.SignIn, body.Tile); !ok {
			return
		}
		if it, ok := b.ImportPlane.ImportOf(body.Tile); !ok || !b.signInFits(w, body.SignIn, it.Import.URL) {
			if !ok {
				importRefusal(w, http.StatusNotFound, "not-imported", body.Tile+" isn't an imported tile.")
			}
			return
		}
		release, ok := b.claimSignIn(w, r, body.SignIn)
		if !ok {
			return
		}
		b.keepSignIn(r, body.SignIn, body.Tile)
		release()
	}
	by, ctx := b.importActor(p), r.Context()
	var item imports.Item
	var deploy int64
	var err error
	if body.Policy == nil && body.Follow == nil && body.Hold == nil { // the sign-in alone
		item, _ = b.ImportActs.Item(body.Tile)
	}
	if body.Policy != nil || body.Follow != nil {
		if item, deploy, err = b.ImportActs.SettingsAs(ctx, body.Tile, by, &p, body.Policy, body.Follow); err != nil {
			importActErr(w, err)
			return
		}
	}
	switch {
	case body.Hold == nil:
	case *body.Hold:
		item, err = b.ImportActs.Hold(ctx, body.Tile, by, "")
	default:
		item, err = b.ImportActs.Resume(ctx, body.Tile, by)
	}
	if err != nil {
		importActErr(w, err)
		return
	}
	out := b.importItem(p, item)
	if deploy != 0 {
		out["deploy"] = deploy
	}
	server.WriteJSON(w, http.StatusOK, out)
}

// POST /imports/detach {tile} — stop following the repository: the tile
// keeps running the version it runs, as an ordinary tile whose main is
// pinned, and the usual rules apply from then. → {tile}. A tile manager,
// in their own session.
func (b *Broker) apiImportsDetach(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Tile string `json:"tile"`
	}
	if !b.decodeImportAct(w, r, &body, &body.Tile, "{tile}") {
		return
	}
	p := auth.PrincipalOf(r)
	if !importGate(w, b.ImportPlane.MayManageImport(p, body.Tile)) {
		return
	}
	if err := b.ImportActs.Detach(r.Context(), body.Tile, b.importActor(p)); err != nil {
		importActErr(w, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, map[string]any{"tile": body.Tile})
}

// JudgeImportCheck is a delegate's dry run of POST /imports/check
// (server.ImportCheckJudge): what the handler would refuse, without asking
// the repository anything.
func (b *Broker) JudgeImportCheck(p auth.Principal, tile string) error {
	tile = strings.Trim(tile, "/")
	switch {
	case b.ImportPlane == nil || b.ImportActs == nil:
		return errors.New("imported tiles aren't available on this xbind")
	case tile == "":
		return errors.New("need {tile}: tile is the imported tile's path")
	}
	return b.ImportPlane.MayCheckImport(p, tile)
}
