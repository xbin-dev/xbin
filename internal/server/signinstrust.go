package server

// signinstrust.go — "I trust this tile's source" (D230, the owner's rule of
// 2026-11-17; internal/signins/trust.go, internal/term/signin.go). A
// person's saved sign-in waits, on a tile whose source isn't only their
// own, for their own answer — given here, in their own session, app or
// device: on the tile's sign-in card (POST /agent/signins/trust), or by
// ticking the trust line of a start they approve (a request's approval, a
// plan's start line). Nothing else is trust: these routes refuse a tile's
// credentials, a person's agent, view-as and the root token like every
// other /agent/signins route, and the agent's page can open the card, never
// answer it.

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/signins"
	"github.com/xbin-dev/xbin/internal/term"
)

// trustRow is one of the caller's trusted tiles, as their list shows it.
type trustRow struct {
	ID   string `json:"id"`
	Tile string `json:"tile"`
	Name string `json:"name,omitempty"`
	At   int64  `json:"at"`
	Via  string `json:"via,omitempty"`
	// Holds: the answer covers the tile as it stands now. false: xbin asks
	// again before it uses a sign-in there — Why says what changed.
	Holds bool   `json:"holds"`
	Why   string `json:"why,omitempty"`
}

func (s *Server) trustedRows(user string) []trustRow {
	out := []trustRow{}
	if s.Term != nil && s.Term.SigninSource != nil {
		s.Signins.Recheck(user, s.Term.SigninSource) // an answer whose tile is no longer what it was given for is void from here on
	}
	allowed := s.Signins.Policy().Trust.Allowed
	for _, t := range s.Signins.Trusted(user) {
		row := trustRow{ID: t.ID, Tile: t.Tile, Name: t.Name, At: t.At, Via: t.Via}
		switch {
		case t.Void():
			row.Why = t.VoidWhy
		case !allowed:
			row.Why = "trusting a tile's source is switched off for this workspace"
		default:
			row.Holds = true
		}
		out = append(out, row)
	}
	return out
}

// withoutSignin is what a session of prov that p opens on tile runs on
// without a saved sign-in: the tile's own login where a session saw one,
// the workspace's model where the connector serves, else nothing.
func (s *Server) withoutSignin(p auth.Principal, tile string, prov agent.Provider) string {
	key := s.Term.LoginKey(p, tile) // the home a session of theirs there mounts (term/signinhome.go)
	row := s.Term.AgentLLM(p.UserID, key, tile, []agent.Provider{prov})[prov.ID]
	signedIn, known := s.Term.HomeLogin(key, prov.ID)
	switch {
	case known && signedIn && (row == nil || row.Use != "connector"):
		return "own"
	case noSignIn(row):
		return "connector"
	case known && signedIn:
		return "own"
	}
	return "none"
}

// approveTicksOn is signinTicks for a request's approval, held to preview —
// the request's (nil), or the one redrawn for the person's pick of coding
// agent (D250: the sign-in offered is that coding agent's). use: the start
// carries the saved sign-in the sheet named — an approval that knows
// "signin-with-start" (D268) unless it says signin: false, an older
// client's only where it says signin: true (signinUse). It answers the
// refusal itself (ok false).
func (s *Server) approveTicksOn(w http.ResponseWriter, user, id string, preview map[string]any, approve bool, b signinTickBody, knows []string, seen *seenBasis) (basis string, use, ok bool) {
	if preview == nil {
		cur, _ := s.Delegation.Request(user, id)
		if cur.Kind != delegation.KindSession {
			b.Signin = nil // (another kind's approval carries no sign-in, whatever its client knows)
			knows = slices.DeleteFunc(slices.Clone(knows), func(k string) bool { return k == knowsSigninStart })
		}
		preview = cur.Preview
	}
	if slices.Contains(knows, knowsSigninStart) && approve && (seen == nil || seen.SignInID == nil) {
		// the word makes Start the acceptance of the sign-in the sheet named: it says which (signInId "" for none)
		WriteError(w, http.StatusBadRequest, `an approval that knows "signin-with-start" says which saved sign-in its sheet named: seen {signInId, net} — "" for none`, delegationDocs)
		return "", false, false
	}
	use = approve && b.signinUse(knows, preview)
	trust := approve && (b.Trust || b.Home == term.HomeChoseTrust)
	if b.Home != "" && b.Home != term.HomeChoseFresh && b.Home != term.HomeChoseTrust {
		WriteError(w, http.StatusBadRequest, `home: the start's Home line as the person left it — "fresh" or "trust"`, delegationDocs)
		return "", false, false
	}
	if !use && !trust {
		return "", false, true
	}
	if trust && !s.trustShown(w, b.Shown) { // the sheet said what trusting means, or it is an old page's
		return "", false, false
	}
	if trust && !trustSeen(w, preview, seen) { // …and of which tiles, as they are (startseveral.go)
		return "", false, false
	}
	basis, status, why := s.signinTicks(user, preview, use, trust)
	if why != "" {
		WriteJSON(w, status, map[string]any{"error": why, "changed": status == http.StatusConflict, "docs": agentSigninsDocs})
		return "", false, false
	}
	return basis, use, true
}

// planTicks is signinTicks for a plan's apply: signin names the
// agent.start lines whose saved sign-in goes in — each one this version's
// review shows the sign-in's warning on, unless its person started it
// without (one Apply accepts them all, D268); an older review's ticked "Use
// my … sign-in" lines — and trust those whose trust line the person ticked
// with it; only the person's own plan, only lines they chose to apply.
// seen: per line in signin, the sign-in its review showed (optional, as an
// older client sends none): a line that names another, or whose named
// sign-in can no longer go in, refuses the whole apply as changed
// (seenChanged "signin": nothing applied — the open would otherwise refuse
// that line alone, after the lines before it). → per line in signin or
// trust, whether its trust line is ticked too.
func (s *Server) planTicks(user string, cs delegation.ChangeSet, chosen, signin, trust []int, seen map[int]planSeen) (ticks map[int]bool, status int, why string) {
	for n, sn := range seen {
		switch {
		case !slices.Contains(signin, n):
			return nil, http.StatusBadRequest, fmt.Sprintf("seen names line %d, whose saved sign-in this apply doesn't use (signin): say what the review showed only of the lines it names", n)
		case sn.SignInID == nil:
			return nil, http.StatusBadRequest, fmt.Sprintf(`seen: line %d's entry says which saved sign-in its review showed: {"signInId": "…"}`, n)
		}
	}
	ticks = map[int]bool{}
	for _, n := range slices.Concat(signin, trust) {
		if n < 1 || n > len(cs.Items) || !slices.Contains(chosen, n) || cs.From != "" || cs.Items[n-1].Kind != delegation.KindAgentStart {
			return nil, http.StatusBadRequest, fmt.Sprintf("line %d is not a tile agent's start you chose to apply: nothing to tick there", n)
		}
		var start map[string]any
		_ = json.Unmarshal(cs.Items[n-1].Start, &start)
		use := slices.Contains(signin, n)
		if _, status, why := s.signinTicks(user, map[string]any{"session": start}, use, slices.Contains(trust, n)); why != "" {
			return nil, status, fmt.Sprintf("line %d: %s", n, why)
		}
		if use {
			named, _ := start["signInId"].(string)
			if sn, ok := seen[n]; ok && *sn.SignInID != named {
				return nil, http.StatusConflict, seenChanged + "signin\x00" + fmt.Sprintf("line %d names another saved sign-in than your review showed: look again — nothing was applied", n)
			}
			if gone := s.namedSigninGone(user, start, named); gone != "" {
				return nil, http.StatusConflict, seenChanged + "signin\x00" + fmt.Sprintf("line %d: %s — start it without your sign-in, or sign in again and ask your agent to propose it again. Nothing was applied", n, gone)
			}
		}
		ticks[n] = slices.Contains(trust, n)
	}
	return ticks, 0, ""
}

// planSeen is what a plan's review showed of a start line's sign-in: the
// saved sign-in its warning named (start.signInId).
type planSeen struct {
	SignInID *string `json:"signInId"`
}

// namedSigninGone is why the saved sign-in id a plan's start line names
// can't go into its session now ("" it can, as far as the person's list
// says): no longer theirs, expired, or refused by its coding agent since
// the line was proposed — what a single start's sheet would show as a
// changed offer. The open judges the rest (the tile, the rule) itself.
func (s *Server) namedSigninGone(user string, start map[string]any, id string) string {
	if s.Signins == nil || id == "" {
		return ""
	}
	prov, _ := start["provider"].(string)
	sg, err := s.Signins.Peek(user, prov, id)
	switch {
	case err != nil:
		return "" // (none can be had at all now — the vault sealed: the open says so for that line)
	case sg == nil:
		return "the saved sign-in it names is no longer one of yours"
	case sg.Expired(time.Now()):
		return "the saved sign-in it names has expired"
	case sg.RefusedAt > 0:
		return "the saved sign-in it names was refused by its coding agent since"
	}
	return ""
}

// tileSource is where the code of the tile path lies in comes from, for
// user, as it stands now.
func (s *Server) tileSource(user, path string) (signins.Source, error) {
	if s.Term == nil || s.Term.SigninSource == nil || s.Signins == nil {
		return signins.Source{}, &signins.Error{Status: http.StatusNotImplemented, Msg: "this xbind keeps no coding-agent sign-ins"}
	}
	tile, ok := s.Term.TileOf(strings.Trim(path, "/"))
	var src signins.Source
	if ok {
		src, ok = s.Term.SigninSource(user, tile)
	}
	if !ok {
		return src, &signins.Error{Status: http.StatusNotFound, Msg: "no such tile"}
	}
	return src, nil
}

// trustTile records that user trusts the source of the tile path lies in —
// as they were SHOWN it: basis is the token their question carried (a
// card's here.trust.basis, a start's signInTrust.basis), and where the
// tile is no longer that — another owner, someone else able to change it,
// moved, made again — nothing is recorded (409: look again). via: "card" |
// "approval" | "plan".
func (s *Server) trustTile(user, path, via, basis string) (signins.Trust, signins.Source, error) {
	src, err := s.tileSource(user, path)
	if err != nil {
		return signins.Trust{}, src, err
	}
	if !src.NeedsTrust() {
		return signins.Trust{}, src, &signins.Error{Status: http.StatusConflict, Msg: src.Tile + " is yours alone: your saved sign-in is used there without asking"}
	}
	t, err := s.Signins.TrustTile(user, src, via, basis)
	if err != nil {
		return signins.Trust{}, src, err
	}
	// a remembered "use a fresh home here" gives way: should this trust
	// stop holding, the person is asked again, with the tile as it is then
	s.Term.ClearHomeChoice(term.HomeKeyOf(user), src.ID)
	slog.Info("audit", "event", "signin.trust", "user", user, "tile", src.Tile, "owner", src.Owner, "editors", len(src.Editors), "via", via)
	return t, src, nil
}

// signinTicks holds the sign-in lines a person ticked on a start's
// approval to what its sheet showed (preview: a request's, or {session:
// a plan line's start}): the "use my sign-in" line only where the sheet
// offered one (signInId), the trust line only with it and only where the
// sheet carried one — and only while the tile is still as the line showed
// it (409 otherwise: nothing is decided). → the trust line's basis.
func (s *Server) signinTicks(user string, preview map[string]any, use, trust bool) (basis string, status int, why string) {
	sess, _ := preview["session"].(map[string]any)
	offered, _ := sess["signInId"].(string)
	homeQ := homeQuestion(sess) // the Home line's "Trust this tile" (D255): a trust of its own, sign-in or not
	switch {
	case (use || (trust && homeQ == "")) && offered == "":
		return "", http.StatusBadRequest, "this start offered no saved sign-in to tick"
	case trust && !use && homeQ == "":
		return "", http.StatusBadRequest, "the trust line goes with \"use my sign-in\": tick both, or neither"
	case !trust:
		return "", 0, ""
	}
	asks := trustOf(sess) // each tile's question, on several (startseveral.go)
	if len(asks) == 0 {
		return "", http.StatusBadRequest, "this start carried no trust line to tick"
	}
	if s.trustStill(user, asks) != nil {
		return "", http.StatusConflict, signins.ErrTrustChanged.Msg + " (your agent can ask again: the new request shows the tile as it is)"
	}
	return asks[0].Basis, 0, ""
}

// apiSigninsTrust — POST /agent/signins/trust {tile}: "I trust this tile's
// source". The caller's own answer for a tile they may open a terminal on,
// kept for the tile as it stands (its identity, its owner, who can change
// it). → 201 {trust}. 409 when the tile is theirs alone (nothing to
// trust); 403 when the workspace doesn't let people trust.
func (s *Server) apiSigninsTrust(w http.ResponseWriter, r *http.Request) {
	user := s.signinsTruster(w, r, true)
	if user == "" {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	var body struct {
		Tile  string `json:"tile"`
		Basis string `json:"basis"` // the question's token (here.trust.basis): what the card showed
		Shown string `json:"shown"` // what the card said trusting means (signins.TrustShown)
	}
	if err := DecodeJSON(r, &body); err != nil || strings.Trim(body.Tile, "/") == "" || body.Basis == "" {
		WriteError(w, http.StatusBadRequest, "need {tile, basis, shown}: the basis of the question you were shown (GET /agent/signins?tile= → here.trust.basis), and what it said trusting means", agentSigninsDocs)
		return
	}
	if p := auth.PrincipalOf(r); !p.CanTerminalTile(s.sessionTile(body.Tile)) { // the level of the tile the path lies in
		WriteError(w, http.StatusNotFound, "no such tile", agentSigninsDocs)
		return
	}
	if t, ok := s.trustAnswer(w, user, body.Tile, body.Basis, body.Shown, "card"); ok {
		WriteJSON(w, http.StatusCreated, map[string]any{"trust": t})
	}
}

// trustAnswer records user's "I trust this tile's source" for the tile
// path lies in — the card's, or the home question's "Trust this tile"
// (PUT /agent/signins/home) — as they were shown it (basis) and with what
// their page said trusting means (shown). It answers every refusal itself
// (ok false): an old page's (409 {changed, reload, trust}), a tile no
// longer as shown (409 {changed, trust}), and the store's.
func (s *Server) trustAnswer(w http.ResponseWriter, user, path, basis, shown, via string) (trustRow, bool) {
	if basis == "" {
		WriteError(w, http.StatusBadRequest, "need the basis of the question you were shown (here.trust.basis, home.trust.basis)", agentSigninsDocs)
		return trustRow{}, false
	}
	if shown != signins.TrustShown {
		// a page from before trusting meant the home too (or a client that
		// doesn't say what it showed): refused like an answer for a tile
		// that changed, with the question as it stands — and told to reload
		src, err := s.tileSource(user, path)
		if err != nil {
			writeSigninsErr(w, err)
			return trustRow{}, false
		}
		WriteJSON(w, http.StatusConflict, map[string]any{"error": trustNotShown, "changed": true, "reload": true,
			"trust": s.Term.SigninQuestion(src, s.Signins.Policy().Trust), "docs": agentSigninsDocs})
		return trustRow{}, false
	}
	t, src, err := s.trustTile(user, path, via, basis)
	if errors.Is(err, signins.ErrTrustChanged) {
		// the tile is no longer what the card showed: the question as it
		// stands now, for the card to draw again (and arm again)
		WriteJSON(w, http.StatusConflict, map[string]any{"error": signins.ErrTrustChanged.Msg, "changed": true,
			"trust": s.Term.SigninQuestion(src, s.Signins.Policy().Trust), "docs": agentSigninsDocs})
		return trustRow{}, false
	}
	if err != nil {
		writeSigninsErr(w, err)
		return trustRow{}, false
	}
	return trustRow{ID: t.ID, Tile: t.Tile, Name: t.Name, At: t.At, Via: t.Via, Holds: true}, true
}

// apiSigninsUntrust — DELETE /agent/signins/trust/{id}: the caller no
// longer trusts that tile's source. Their sessions running there on a saved
// sign-in, or with their real home, are ended, and a fresh home is their
// answer for it now (D255) → {ok, ended}.
func (s *Server) apiSigninsUntrust(w http.ResponseWriter, r *http.Request) {
	user := s.signinsTruster(w, r, false)
	if user == "" {
		return
	}
	t, err := s.Signins.Untrust(user, r.PathValue("id"))
	if err != nil && !errors.Is(err, signins.ErrNoTrust) {
		writeSigninsErr(w, err)
		return
	}
	if errors.Is(err, signins.ErrNoTrust) {
		writeSigninsErr(w, err)
		return
	}
	ended := 0
	if s.Term != nil {
		// no longer trusted: a fresh home is the answer now (D255) — the next
		// session there has it, without asking again
		if err := s.Term.ChooseFreshHome(term.HomeKeyOf(user), signins.Source{Tile: t.Tile, Name: t.Name, ID: t.Ident}, "untrust"); err != nil {
			slog.Warn("signins: a fresh home could not be remembered for a tile no longer trusted", "user", user, "tile", t.Tile, "err", err)
		}
		ended = s.Term.EndSigninSessionsOn(user, t.Tile, "You no longer trust the source of "+t.Tile+", so this session — which ran on your saved sign-in — was ended.")
	}
	slog.Info("audit", "event", "signin.untrust", "user", user, "tile", t.Tile, "ended", ended)
	WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "ended": ended})
}

// trustLine is need as a preview carries it: nothing — not a typed nil —
// where no trust is asked.
func trustLine(need *term.SigninTrust) any {
	if need == nil {
		return nil
	}
	return need
}

// approvalTrust keeps the trust line of a tile agent's start the person
// just approved with it ticked ({signin: true, trust: true}; the sheet
// carried the line: preview.session.signInTrust, checked against the tile
// as it stands by signinTicks before the decision): their own answer for
// that tile, kept like one given on the tile's card, before the ticket is
// used. Where it can't be kept after all (out says why) the session has
// no sign-in.
func (s *Server) approvalTrust(out map[string]any, user string, req delegation.Request, basis string) {
	sess, _ := req.Preview["session"].(map[string]any)
	if sess["signInTrust"] == nil && homeQuestion(sess) == "" {
		return
	}
	if asks := trustOf(sess); len(rowsOf(sess)) > 1 { // on several tiles: one press, kept for each (startseveral.go)
		ids, err := s.trustEach(user, "approval", asks)
		if err != nil {
			out["trustError"] = err.Error()
		}
		if len(ids) > 0 {
			out["trust"], out["trusts"] = ids[0], ids
		}
		return
	}
	tile, _ := sess["tile"].(string)
	if t, _, err := s.trustTile(user, tile, "approval", basis); err != nil {
		out["trustError"] = err.Error()
	} else {
		out["trust"] = t.ID
	}
}

// trustNotShown is the refusal of a trust answer that doesn't say what its
// page showed (signins.TrustShown): the page is older than what trusting
// means now.
const trustNotShown = "xbin was updated since this page was loaded: trusting a tile's source now means two things — your saved sign-in is used there, and that tile's code can change your home. Reload this page and answer again."

// signinTickBody is the sign-in part of a start's approval: its two lines,
// ticked, and — with the trust line — what the sheet said trusting means;
// and its Home line (D255) as the person left it: "fresh" (preselected) or
// "trust" (their armed pick) — absent from a client that drew none.
// Signin: true the sign-in's line ticked; false "Start without my sign-in"
// (D268); absent — what that means depends on the client (signinUse).
type signinTickBody struct {
	Signin *bool
	Trust  bool
	Shown  string
	Home   string
}

// knowsSigninStart is the approve's word that approving a start is
// accepting the saved sign-in its sheet named (D268): with it, a start's
// approval carries the sign-in xbind offers (preview.session.signInId) —
// held to the one the sheet showed (seen.signInId, required) — unless it
// says signin: false. Without it, as every client up to v0.3.87 sends, only
// signin: true does.
const knowsSigninStart = "signin-with-start"

// signinUse: an approval with b carries the saved sign-in preview's start
// offers — said by signin: true, or by this version's client's silence
// (knows "signin-with-start"), never by an older one's.
func (b signinTickBody) signinUse(knows []string, preview map[string]any) bool {
	switch {
	case b.Signin != nil:
		return *b.Signin
	case !slices.Contains(knows, knowsSigninStart):
		return false // an older client's silence: the line it drew was left unticked
	}
	sess, _ := preview["session"].(map[string]any)
	id, _ := sess["signInId"].(string)
	return id != ""
}

// ticked: the sign-in's line said ticked (a notification's check).
func (b signinTickBody) ticked() bool { return b.Signin != nil && *b.Signin }

// homeQuestion is the basis of a start's Home line's question — the tile
// isn't only the person's and they have not trusted it (preview.session.
// home.trust) — "" where the sheet carried none.
func homeQuestion(sess map[string]any) string {
	if asks := homeAsks(sess); len(asks) > 0 {
		return asks[0].Basis
	}
	return ""
}

// homeLine is a start's Home line for the person's sheet (D255): the home
// its session would get — and, on a tile they have not trusted, the
// question (its facts, basis-bound): "a fresh home here" preselected,
// "Trust this tile" their armed pick. nil where xbind decides no home. On
// several tiles (others) it is one line for all that want trust.
func (s *Server) homeLine(p auth.Principal, tile string, others ...string) any {
	if s.Term == nil {
		return nil
	}
	h := s.Term.HomeRule(personOf(p), tile, others...)
	if h == nil {
		return nil
	}
	out := map[string]any{"mode": h.Mode}
	if h.Mode == term.HomeFresh && h.Trust != nil {
		out["trust"] = h.Trust
	}
	if h.Trusted { // the real home, because the person trusts the tile: the app says so as a fact
		out["trusted"] = true
	}
	return out
}

// approvalHome keeps what the person answered on an approved start's Home
// line (D255): "Trust this tile" — their trust, as a ticked trust line —
// or the preselected fresh home, remembered for the tile (via
// "approval"). A client that drew no Home line answers nothing.
func (s *Server) approvalHome(out map[string]any, user string, req delegation.Request, b signinTickBody, basis string) {
	if b.Trust || b.Home == term.HomeChoseTrust {
		s.approvalTrust(out, user, req, basis)
		return
	}
	sess, _ := req.Preview["session"].(map[string]any)
	if b.Home != term.HomeChoseFresh || homeQuestion(sess) == "" || s.Term == nil {
		return
	}
	tile, _ := sess["tile"].(string)
	asks := []trustAsk{{Tile: tile}}
	if len(rowsOf(sess)) > 1 {
		asks = homeAsks(sess) // on several tiles: the answer is each one's it was asked for
	}
	for _, q := range asks {
		src, err := s.tileSource(user, q.Tile)
		if err != nil || !src.NeedsTrust() || s.Signins.Trusts(user, src) {
			continue // nothing to answer now, or they trust it since (the sheet's fresh was the default, not a withdrawal)
		}
		if err := s.Term.ChooseFreshHome(term.HomeKeyOf(user), src, "approval"); err != nil {
			out["homeError"] = err.Error()
			return
		}
		out["home"] = term.HomeChoseFresh
	}
}

// trustShown holds a ticked trust line (an approval's, a plan's) to what
// its page said trusting means; it answers the refusal itself.
func (s *Server) trustShown(w http.ResponseWriter, shown string) bool {
	if shown == signins.TrustShown {
		return true
	}
	WriteJSON(w, http.StatusConflict, map[string]any{"error": trustNotShown, "changed": true, "reload": true, "docs": agentSigninsDocs})
	return false
}
