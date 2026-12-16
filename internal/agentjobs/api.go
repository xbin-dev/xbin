package agentjobs

// api.go — the routes (docs/protocol/agent-jobs.md), mounted by boot under
// /api/xbin. Who may do what:
//
//   - a person's own signed-in session (personOwn: a browser, the app, a
//     device — never the root token, a tile's credential, a terminal's or
//     an agent session's token, view-as, or their workspace agent) reads,
//     creates (on or off), edits, switches on and off, runs now and
//     removes their own jobs. Enabling, editing and running now are such a
//     person's alone: checked here (personOwn) and, before the handler
//     runs, by the server's PersonOnly class for those routes
//     (internal/server partitionclass.go);
//   - a terminal's token — a shell's or an agent session's, bound to its
//     tile and its person — reads its person's jobs on its tile, proposes
//     one there (state proposed: it runs nothing) and removes one there,
//     exactly as the door's tools do (tools.go). Never more;
//   - view-as reads (every write of a view-as session is refused by the
//     server before it gets here).
//
// Everyone sees only their own jobs: another person's are "no such job".

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/util"
)

// maxBody bounds a request body (a prompt is at most MaxPrompt).
const maxBody = 64 << 10

// personOwn reports a person acting in their own signed-in session: a
// browser login, the app's, an enrolled device. The one kind of caller
// that enables, edits or runs a job now.
func personOwn(p auth.Principal) bool {
	if p.UserID == "" || p.Owner || p.Component != "" || p.Agent != "" || p.ReadOnly() {
		return false
	}
	switch p.Via {
	case "session", "device", "app":
		return true
	}
	return false
}

// caller is who calls, as the routes judge them.
type caller struct {
	user   string // whose jobs these are
	person bool   // personOwn
	tile   string // a terminal's token: its tile (only its jobs there)
}

const notPerson = "this is a person's own act: sign in and do it yourself — a tile's credentials, a terminal's or an agent session's token, a workspace agent, view-as and the root token can't"

// callerOf is p as a caller of the job routes: ok false refuses it.
func callerOf(p auth.Principal) (caller, bool) {
	switch {
	case personOwn(p):
		return caller{user: p.UserID, person: true}, true
	case p.Via == "terminal" && p.Component != "" && p.UserID != "" && !p.ReadOnly():
		return caller{user: p.UserID, tile: p.Component}, true
	case p.ReadOnly() && p.UserID != "" && p.Component == "" && p.Agent == "":
		return caller{user: p.UserID}, true // view-as: its reads (the server refuses its writes)
	}
	return caller{}, false
}

// listView is GET /agent/jobs' answer.
type listView struct {
	Jobs []View `json:"jobs"`
	// On is the workspace's switch (agentJobs); the limits a job is held to.
	On           bool   `json:"on"`
	MinEvery     string `json:"minEvery"`
	MaxPerTile   int    `json:"maxPerTile"`
	DefaultLimit int    `json:"defaultLimitMinutes"`
	MaxLimit     int    `json:"maxLimitMinutes"`
	Timezone     string `json:"timezone"` // the zone a job without one is read in
}

// APIList serves GET /agent/jobs.
func (s *Service) APIList(w http.ResponseWriter, r *http.Request) {
	c, ok := s.who(w, r)
	if !ok {
		return
	}
	tile := strings.Trim(r.URL.Query().Get("tile"), "/")
	if sealedTile(w, tile) {
		return
	}
	if c.tile != "" {
		if tile != "" && tile != c.tile {
			server.WriteError(w, http.StatusForbidden, "a terminal's token reads its own tile's jobs only", docs)
			return
		}
		tile = c.tile
	}
	server.WriteJSON(w, http.StatusOK, listView{Jobs: s.List(c.user, tile), On: s.switchOn(), MinEvery: durWords(s.min),
		MaxPerTile: MaxPerTile, DefaultLimit: DefaultLimit, MaxLimit: MaxLimit, Timezone: s.zoneName()})
}

// APIGet serves GET /agent/jobs/{id}.
func (s *Service) APIGet(w http.ResponseWriter, r *http.Request) {
	c, ok := s.who(w, r)
	if !ok {
		return
	}
	v, err := s.Get(c.user, r.PathValue("id"))
	if err == nil && c.tile != "" && v.Tile != c.tile {
		err = ErrNotFound
	}
	s.answer(w, v, err)
}

// createBody is POST /agent/jobs' body: the spec, the tile, the state.
type createBody struct {
	Spec
	Tile  string `json:"tile"`
	State string `json:"state"`
}

// APICreate serves POST /agent/jobs.
func (s *Service) APICreate(w http.ResponseWriter, r *http.Request) {
	c, ok := s.who(w, r)
	if !ok {
		return
	}
	var b createBody
	if err := decode(r, &b); err != nil {
		server.WriteError(w, http.StatusBadRequest, "need {tile, name, cadence, prompt, timezone?, model?, deployment?, limitMinutes?, notify?: always|failures, state?: on|off}: "+err.Error(), docs)
		return
	}
	b.Tile = strings.Trim(b.Tile, "/")
	if sealedTile(w, b.Tile) {
		return
	}
	by, in := ByPerson, ""
	switch {
	case c.tile != "": // a terminal's token: a proposal on its own tile, as the door's tool makes one
		if b.Tile == "" {
			b.Tile = c.tile
		}
		if b.Tile != c.tile {
			server.WriteError(w, http.StatusForbidden, "a terminal's token proposes jobs on its own tile only", docs)
			return
		}
		if b.State != "" && b.State != StateProposed {
			server.WriteError(w, http.StatusForbidden, "a terminal's token only proposes a job (state proposed): its person enables it, in their own session", docs)
			return
		}
		b.State, by = StateProposed, ByTerminal
		if in = doorSession(r); in != "" {
			by = ByAgent // the door's schedule_propose (tools.go): its session's own token, through ServeAPIAs
		}
	case !c.person:
		server.WriteError(w, http.StatusForbidden, notPerson, docs)
		return
	default:
		if b.State == "" {
			b.State = StateOn
		}
		if b.State != StateOn && b.State != StateOff {
			server.WriteError(w, http.StatusBadRequest, "state is on or off (a proposal is an agent's)", docs)
			return
		}
		if !auth.PrincipalOf(r).CanTerminalTileVia(b.Tile) {
			server.WriteError(w, http.StatusForbidden, "you may not open a terminal on "+b.Tile+", which a job's runs need", docs)
			return
		}
	}
	if why := s.env.Tile(b.Tile); why != "" {
		server.WriteError(w, http.StatusNotFound, why, docs)
		return
	}
	v, err := s.Create(c.user, b.Tile, b.Spec, b.State, by, in)
	s.answer(w, v, err)
}

// APIUpdate serves PATCH /agent/jobs/{id}.
func (s *Service) APIUpdate(w http.ResponseWriter, r *http.Request) {
	c, ok := s.personOnly(w, r)
	if !ok {
		return
	}
	var e Edit
	if err := decode(r, &e); err != nil {
		server.WriteError(w, http.StatusBadRequest, "need {name?, cadence?, timezone?, prompt?, model?, deployment?, limitMinutes?, notify?: always|failures}: "+err.Error(), docs)
		return
	}
	v, err := s.Update(c.user, r.PathValue("id"), e)
	s.answer(w, v, err)
}

// APIOn serves POST /agent/jobs/{id}/on.
func (s *Service) APIOn(w http.ResponseWriter, r *http.Request) {
	c, ok := s.personOnly(w, r)
	if !ok {
		return
	}
	var b struct {
		Timezone string `json:"timezone"` // the person's zone, taken for a job that names none
	}
	if r.ContentLength != 0 {
		if err := decode(r, &b); err != nil {
			server.WriteError(w, http.StatusBadRequest, "need {timezone?}: "+err.Error(), docs)
			return
		}
	}
	id := r.PathValue("id")
	v, err := s.Get(c.user, id)
	if err == nil && !auth.PrincipalOf(r).CanTerminalTileVia(v.Tile) {
		server.WriteError(w, http.StatusForbidden, "you may no longer open a terminal on "+v.Tile+", which its runs need", docs)
		return
	}
	if err == nil && v.Timezone == "" && strings.TrimSpace(b.Timezone) != "" {
		tz := strings.TrimSpace(b.Timezone)
		if _, err = s.Update(c.user, id, Edit{Timezone: &tz}); err != nil {
			s.answer(w, View{}, err)
			return
		}
	}
	if err == nil {
		v, err = s.SetState(c.user, id, StateOn)
	}
	s.answer(w, v, err)
}

// APIOff serves POST /agent/jobs/{id}/off.
func (s *Service) APIOff(w http.ResponseWriter, r *http.Request) {
	c, ok := s.personOnly(w, r)
	if !ok {
		return
	}
	v, err := s.SetState(c.user, r.PathValue("id"), StateOff)
	s.answer(w, v, err)
}

// APIRun serves POST /agent/jobs/{id}/run.
func (s *Service) APIRun(w http.ResponseWriter, r *http.Request) {
	c, ok := s.personOnly(w, r)
	if !ok {
		return
	}
	v, err := s.RunNow(c.user, r.PathValue("id"))
	if err == nil {
		v, err = s.Get(c.user, v.ID)
	}
	s.answer(w, v, err)
}

// APIRemove serves DELETE /agent/jobs/{id}.
func (s *Service) APIRemove(w http.ResponseWriter, r *http.Request) {
	c, ok := s.who(w, r)
	if !ok {
		return
	}
	if !c.person && c.tile == "" {
		server.WriteError(w, http.StatusForbidden, notPerson, docs)
		return
	}
	id := r.PathValue("id")
	v, err := s.Get(c.user, id)
	if err == nil && c.tile != "" && v.Tile != c.tile {
		err = ErrNotFound
	}
	if err == nil {
		err = s.Remove(c.user, id)
	}
	if err != nil {
		s.answer(w, View{}, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, map[string]any{"removed": id})
}

// sealedTile refuses a sealed component named as a job's tile (it runs no
// tile agent) — here, where the work is done, whatever the route gate said
// first (server/sealedclass.go). true: answered.
func sealedTile(w http.ResponseWriter, tile string) bool {
	if tile == "" || !util.SealedPath(tile) {
		return false
	}
	server.WriteError(w, http.StatusBadRequest, util.SealedRefusal(tile, "it runs no tile agent, so no scheduled job"), server.SealedDocs)
	return true
}

// docs is where a refusal points.
const docs = "/docs/agent-jobs.md"

func (s *Service) who(w http.ResponseWriter, r *http.Request) (caller, bool) {
	c, ok := callerOf(auth.PrincipalOf(r))
	if !ok {
		server.WriteError(w, http.StatusForbidden, "scheduled jobs are a person's: their own session, or a terminal's token for its own tile", docs)
	}
	return c, ok
}

// personOnly admits a person's own signed-in session alone (enable, edit,
// run now, off).
func (s *Service) personOnly(w http.ResponseWriter, r *http.Request) (caller, bool) {
	p := auth.PrincipalOf(r)
	if !personOwn(p) {
		server.WriteError(w, http.StatusForbidden, notPerson, docs)
		return caller{}, false
	}
	return caller{user: p.UserID, person: true}, true
}

func (s *Service) answer(w http.ResponseWriter, v View, err error) {
	switch {
	case err == nil:
		server.WriteJSON(w, http.StatusOK, v)
	case errors.Is(err, ErrNotFound):
		server.WriteError(w, http.StatusNotFound, err.Error(), docs)
	case IsBad(err):
		server.WriteError(w, http.StatusBadRequest, err.Error(), docs)
	case IsConflict(err):
		server.WriteError(w, http.StatusConflict, err.Error(), docs)
	default:
		server.WriteError(w, http.StatusInternalServerError, err.Error(), docs)
	}
}

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, maxBody))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

// zoneName names the zone a job without one is read in: its IANA name, or
// — for the host's own zone, which Go knows only as "Local" — its
// abbreviation now (CET, UTC).
func (s *Service) zoneName() string {
	if n := s.loc.String(); n != "Local" {
		return n
	}
	n, _ := s.clock.Now().In(s.loc).Zone()
	return n
}

// switchOn is the workspace's switch.
func (s *Service) switchOn() bool { return s.env.On == nil || s.env.On() }
