package server

// signinshome.go — which home a person's sessions mount on a tile, and the
// fresh homes kept for them (D245, D255; internal/term/home.go,
// homefresh.go). On a tile whose source isn't only theirs and that they
// have not trusted, a person's sessions have a FRESH home: one of its own
// for that tile, nothing of the real one. Trusting the tile (the trust's
// own answer, signinstrust.go) gives them the real home.
//
//	GET    /agent/signins/home?tile=   the home a session there would get now, and the question
//	PUT    /agent/signins/home         the answer: {choice: fresh} or {choice: trust, basis, shown}
//	DELETE /agent/signins/homes/{id}   "forget this tile's home"
//
// GET /agent/signins lists them (homes) and says the home on ?tile=. A
// person's own, like every /agent/signins route (or the root token itself:
// signinsroot.go).

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/signins"
	"github.com/xbin-dev/xbin/internal/term"
)

// homeCopyRow is one of the caller's fresh homes, as their list shows it.
type homeCopyRow struct {
	term.HomeCopyInfo
	// Unused: the caller trusts the tile's source now (or it became theirs
	// alone), so their new sessions there use their real home — the fresh
	// home is kept as it is until they forget it, and is used again if the
	// trust stops holding. Nothing of it is ever merged into the real home.
	Unused bool `json:"unused"`
}

// homeHere is which home a session of the caller's on a tile would mount
// now, and the fresh home kept for that tile when there is one (copy: the
// name D245 gave it, kept).
type homeHere struct {
	*term.SessionHome
	Copy *homeCopyRow `json:"copy,omitempty"`
}

// homeCopyRows lists p's copies.
func (s *Server) homeCopyRows(p auth.Principal) []homeCopyRow {
	out := []homeCopyRow{}
	if s.Term == nil {
		return out
	}
	for _, hc := range s.Term.HomeCopies(term.HomeKey(p)) {
		row := homeCopyRow{HomeCopyInfo: hc}
		if h := s.Term.HomeRule(p, hc.Tile); !hc.Gone && !hc.Before && !hc.Kept && h != nil && h.Mode == term.HomeOwn {
			row.Unused = true
		}
		out = append(out, row)
	}
	return out
}

// homeHereFor answers the home of a session p would open on tile (the
// registered tile; the caller checked p's terminal level on it).
func (s *Server) homeHereFor(p auth.Principal, tile string, copies []homeCopyRow) *homeHere {
	h := s.Term.HomeRule(p, tile)
	if h == nil {
		return nil
	}
	out := &homeHere{SessionHome: h}
	for i := range copies {
		if copies[i].Tile == tile && !copies[i].Gone && !copies[i].Before && !copies[i].Kept { // (a copy kept from before, or a plaintext one kept once the home is encrypted, is never a session's)
			out.Copy = &copies[i]
			break
		}
	}
	return out
}

// apiSigninsHomeForget — DELETE /agent/signins/homes/{id}: "forget this
// tile's home". The caller's sessions on that fresh home are ended, and it
// is removed → {ok, tile, ended}. Their real home is not touched. 404 not
// theirs.
func (s *Server) apiSigninsHomeForget(w http.ResponseWriter, r *http.Request) {
	user := s.signinsTruster(w, r, false) // a person, or the root token for its own (signinsroot.go)
	if user == "" {
		return
	}
	if s.Term == nil {
		WriteError(w, http.StatusNotFound, term.ErrNoHomeCopy.Error(), agentSigninsDocs)
		return
	}
	p := auth.PrincipalOf(r)
	key, why := term.HomeKey(p), "You had xbin forget this tile's home, so this session — which was on it — was ended. Start it again: it gets a new fresh home."
	if of := r.URL.Query().Get("of"); of != "" {
		// an admin forgets a copy kept from an account that no longer
		// exists — never a living account's, never the root token's
		if !s.settingsAdmin(r) || p.ReadOnly() || p.Agent != "" || !s.keptHomeKey(of) {
			WriteError(w, http.StatusNotFound, term.ErrNoHomeCopy.Error(), agentSigninsDocs)
			return
		}
		key, why = of, "The home this session was on was removed by a workspace admin."
		slog.Info("audit", "event", "home.copy.forget-kept", "of", of, "copy", r.PathValue("id"), "by", p.From())
	}
	tile, ended, err := s.Term.ForgetHomeCopy(key, r.PathValue("id"), why)
	switch {
	case errors.Is(err, term.ErrNoHomeCopy):
		WriteError(w, http.StatusNotFound, err.Error(), agentSigninsDocs)
	case err != nil:
		WriteError(w, http.StatusConflict, err.Error(), agentSigninsDocs)
	default:
		WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "tile": tile, "ended": ended})
	}
}

// keptHomeRow is a copy of a home kept from an account that no longer
// exists, as the workspace's admins see it.
type keptHomeRow struct {
	User string `json:"user"` // the deleted account's id (its home's key)
	term.HomeCopyInfo
}

// keptHomeKey reports a home key that has copies and is no account's now
// (nor the root token's).
func (s *Server) keptHomeKey(key string) bool {
	if s.Term == nil || key == "" || key == signins.RootTokenUser || s.Auth == nil || s.Auth.Users == nil {
		return false
	}
	if _, ok := s.Auth.Users.Get(key); ok {
		return false
	}
	for _, k := range s.Term.HomeCopyKeys() {
		if k == key {
			return true
		}
	}
	return false
}

// keptHomeRows lists the copies kept from deleted accounts.
func (s *Server) keptHomeRows() []keptHomeRow {
	out := []keptHomeRow{}
	if s.Term == nil {
		return out
	}
	for _, key := range s.Term.HomeCopyKeys() {
		if !s.keptHomeKey(key) {
			continue
		}
		for _, hc := range s.Term.HomeCopies(key) {
			out = append(out, keptHomeRow{User: key, HomeCopyInfo: hc})
		}
	}
	return out
}

// homeAnswer is GET and PUT /agent/signins/home's answer: the home a
// session of the caller's on the tile would get now (term.SessionHome:
// mode, ask, choice, trusted, trust — the question's facts), and the
// tile's fresh home when there is one (unmeasured).
type homeAnswer struct {
	*term.SessionHome
	Fresh *term.HomeCopyInfo `json:"fresh,omitempty"`
}

// homeOn answers homeAnswer for p on the registered tile.
func (s *Server) homeOn(p auth.Principal, user, tile string) homeAnswer {
	out := homeAnswer{SessionHome: s.Term.HomeRule(p, tile)}
	if src, err := s.tileSource(user, tile); err == nil && src.NeedsTrust() {
		out.Fresh = s.Term.HomeCopyOn(term.HomeKey(p), src)
	}
	return out
}

// homeTile reads ?tile= (GET) or {tile} (PUT): the registered tile the
// path lies in, which the caller may open a terminal on — 404 otherwise.
func (s *Server) homeTile(w http.ResponseWriter, p auth.Principal, path string) (string, bool) {
	path = strings.Trim(path, "/")
	if s.Term == nil || path == "" {
		WriteError(w, http.StatusBadRequest, "need the tile: ?tile=<path> (GET), {tile} (PUT)", agentSigninsDocs)
		return "", false
	}
	tile := s.sessionTile(path)
	if _, ok := s.Term.TileOf(tile); !ok || !p.CanTerminalTile(tile) {
		WriteError(w, http.StatusNotFound, "no such tile", agentSigninsDocs)
		return "", false
	}
	return tile, true
}

// apiSigninsHomeGet — GET /agent/signins/home?tile=<p>: {home} — the home
// a session of the caller's there would get now, and the question (D255):
// ask true means there is no answer yet, and a client that can ask asks
// before it starts a session (and sends home: "ask" with the start). Light:
// nothing is measured.
func (s *Server) apiSigninsHomeGet(w http.ResponseWriter, r *http.Request) {
	user := s.signinsTruster(w, r, false)
	if user == "" {
		return
	}
	p := auth.PrincipalOf(r)
	tile, ok := s.homeTile(w, p, r.URL.Query().Get("tile"))
	if !ok {
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"home": s.homeOn(p, user, tile)})
}

// apiSigninsHomePut — PUT /agent/signins/home {tile, choice: "fresh" |
// "trust", basis?, shown?}: the caller's answer to "which home on this
// tile?" (D255). trust is POST /agent/signins/trust's answer, with its
// rules and refusals (the basis shown, what trusting means, the switch).
// fresh is "use a fresh home here": a trust in that tile is withdrawn —
// the caller's sessions there with the real home (or a saved sign-in) are
// ended — and the answer remembered. → {home, ended?, trust?}. Only the
// person's own session, app or device, or the root token itself: never an
// agent, a tile's credentials, a session's token or view-as.
func (s *Server) apiSigninsHomePut(w http.ResponseWriter, r *http.Request) {
	user := s.signinsTruster(w, r, false)
	if user == "" {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	var body struct {
		Tile   string `json:"tile"`
		Choice string `json:"choice"`
		Basis  string `json:"basis"`
		Shown  string `json:"shown"`
	}
	if err := DecodeJSON(r, &body); err != nil || (body.Choice != term.HomeChoseFresh && body.Choice != term.HomeChoseTrust) {
		WriteError(w, http.StatusBadRequest, `need {tile, choice: "fresh" | "trust", basis?, shown?}: trust takes the question's basis and what it said trusting means`, agentSigninsDocs)
		return
	}
	p := auth.PrincipalOf(r)
	tile, ok := s.homeTile(w, p, body.Tile)
	if !ok {
		return
	}
	if body.Choice == term.HomeChoseTrust {
		if av := s.signinsAvail(); !av.OK { // (as POST /agent/signins/trust: where no sign-ins are kept, no trust either)
			WriteError(w, http.StatusConflict, av.Why, agentSigninsDocs)
			return
		}
		t, ok := s.trustAnswer(w, user, tile, body.Basis, body.Shown, "sheet")
		if !ok {
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"home": s.homeOn(p, user, tile), "trust": t})
		return
	}
	src, err := s.tileSource(user, tile)
	if err != nil {
		writeSigninsErr(w, err)
		return
	}
	if !src.NeedsTrust() {
		WriteError(w, http.StatusConflict, src.Tile+" is yours alone: your sessions there have your real home, and there is nothing to choose", agentSigninsDocs)
		return
	}
	ended := s.withdrawTrust(user, src, "You chose a fresh home on "+src.Tile+", so this session — which had your real home there — was ended. A new one has the fresh home.")
	if err := s.Term.ChooseFreshHome(term.HomeKey(p), src, "sheet"); err != nil {
		WriteError(w, http.StatusConflict, "your answer could not be kept: "+err.Error(), agentSigninsDocs)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"home": s.homeOn(p, user, tile), "ended": ended})
}

// withdrawTrust takes back user's trust in the tile src names, if they
// have one, and ends their sessions there that ran on it (a saved
// sign-in, the real home). → how many it ended.
func (s *Server) withdrawTrust(user string, src signins.Source, why string) int {
	gone := false
	for _, t := range s.Signins.Trusted(user) {
		if t.Ident == src.ID || t.Tile == src.Tile {
			if _, err := s.Signins.Untrust(user, t.ID); err == nil {
				gone = true
				slog.Info("audit", "event", "signin.untrust", "user", user, "tile", t.Tile, "via", "home")
			}
		}
	}
	if !gone {
		return 0
	}
	return s.Term.EndSigninSessionsOn(user, src.Tile, why)
}
