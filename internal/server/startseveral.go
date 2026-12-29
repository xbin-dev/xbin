package server

// startseveral.go — a workspace agent's start on several tiles (D441,
// internal/term/severaldelegate.go; docs/protocol/delegation.md §A start on
// several tiles). Its body names all of them (`tiles`) and why each is
// needed (`reasons`); one approval shows a row for each, which its person
// may untick; what opens is a session on the ones left ticked, told in one
// line of xbind's which were left out. The first — `cwd`, where it starts —
// can't be: without it this is another start.
//
// Everything a start on one tile is held to is asked of each (askTiles, and
// the `others` of every function that resolves a start), when it is filed,
// when its person allows it, and when it opens. It is never started on the
// person's preference, and never allowed by a client that doesn't say it
// can show several tiles (knowsTiles).

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"path"
	"slices"
	"strings"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/signins"
	"github.com/xbin-dev/xbin/internal/term"
)

const (
	// knowsTiles is the word of a client that shows every tile of a start
	// on several, each with its tick: without it an approve, a Try again and
	// a plan's apply of such a start are refused (409, review).
	knowsTiles = "tiles"
	// maxReason bounds why a start needs a tile, in characters: a line.
	maxReason = 300
)

// noTilesHere is the refusal of an approval from a client without the word.
const noTilesHere = "this start is on several tiles, which this app or page can't show one by one: decide it on the web, or update the app — nothing was decided"

// checkReasons is why a start's reasons aren't ones (nil: they are): each
// for a tile it names, a line of text that shows all it holds — it stands
// beside xbind's own words of the tile.
func checkReasons(sb delegatedStart) error {
	for t, why := range sb.Reasons {
		switch {
		case strings.Trim(t, "/") != strings.Trim(sb.Cwd, "/") && !slices.ContainsFunc(sb.Tiles, func(n string) bool { return strings.Trim(n, "/") == strings.Trim(t, "/") }):
			return fmt.Errorf("reasons: %q isn't one of the start's tiles", t)
		case len([]rune(why)) > maxReason || strings.ContainsAny(why, "\n\r"):
			return fmt.Errorf("reasons: why %s is needed is one line of at most %d characters", t, maxReason)
		case strings.Contains(why, "\t") || delegation.HidesText(why):
			return fmt.Errorf("reasons: why %s is needed holds a character that isn't shown (a control or format character): plain text", t)
		}
	}
	return nil
}

// askTiles is every tile of the session ask would open, the one it starts
// in first, the others sorted: the ones it names, else — a resume — the ones
// that session had which are still there.
func (s *Server) askTiles(p auth.Principal, ask sessionAsk) []string {
	named := ask.Tiles
	if named == nil && ask.Resume != "" && s.Term != nil {
		if meta, err := s.Term.HistoryMeta(term.HistoryOf(p), ask.Resume); err == nil {
			named = slices.DeleteFunc(slices.Clone(meta.Tiles), func(t string) bool { return !s.tileExists(t) })
		}
	}
	var others []string
	for _, t := range named {
		if t = strings.Trim(t, "/"); t == "" || t == ask.Cwd {
			continue
		}
		if t = s.sessionTile(t); t != ask.Cwd {
			others = append(others, t)
		}
	}
	slices.Sort(others)
	return append([]string{ask.Cwd}, slices.Compact(others)...)
}

// startTile is one tile of a start as its approval shows it.
type startTile struct {
	Tile string `json:"tile"`
	Name string `json:"name"`
	// Reason: why the agent says it is needed, in its words.
	Reason string `json:"reason,omitempty"`
	Level  string `json:"level,omitempty"` // the person's
	Owner  string `json:"owner,omitempty"`
	// Others: who else can change its code (account ids, its owner first);
	// Trusted: the person trusts it all the same.
	Others  []string `json:"others,omitempty"`
	Trusted bool     `json:"trusted,omitempty"`
	// Working: how many agent sessions work there now, anybody's.
	Working int `json:"working,omitempty"`
	// First: the session starts there. Has: the session this one continues
	// has it already. New: an earlier line of the plan makes it.
	First bool `json:"first,omitempty"`
	Has   bool `json:"has,omitempty"`
	New   bool `json:"new,omitempty"`
}

// startTiles is tiles as rows; has are the ones a session it continues has.
func (s *Server) startTiles(p auth.Principal, tiles []string, reasons map[string]string, has []string) []startTile {
	out := make([]startTile, 0, len(tiles))
	for i, t := range tiles {
		row := startTile{Tile: t, Name: cmp.Or(s.tileDisplay(t), path.Base(t)), Reason: reasonOf(reasons, t), Level: levelOf(personOf(p), t),
			Owner: s.policy().OwnerOf(t), First: i == 0, Has: slices.Contains(has, t)}
		if s.Term != nil {
			if src, trusted, ok := s.Term.TileSource(personOf(p), t); ok {
				row.Others, row.Trusted = SourceOthers(src), trusted
			}
		}
		if s.TileWorking != nil {
			row.Working = s.TileWorking(t)
		}
		out = append(out, row)
	}
	return out
}

func reasonOf(reasons map[string]string, tile string) string {
	for t, why := range reasons {
		if strings.Trim(t, "/") == tile {
			return strings.TrimSpace(why)
		}
	}
	return ""
}

// SourceOthers is who else can change a tile's code: its owner first, where
// that is another person, then the others with access to it.
func SourceOthers(src signins.Source) []string {
	var out []string
	if src.OwnerKind == "person" {
		out = append(out, src.OwnerID)
	}
	for _, id := range src.Editors {
		if id != src.OwnerID || src.OwnerKind != "person" {
			out = append(out, id)
		}
	}
	return out
}

// rowsOf is a start's tiles as its preview (preview.session, a plan line's
// start) has them, whether xbind made it just now or read it back; nil for a
// start on one tile.
func rowsOf(shown map[string]any) []startTile {
	if rows, ok := shown["tiles"].([]startTile); ok {
		return rows
	}
	if shown["tiles"] == nil {
		return nil
	}
	var rows []startTile
	raw, _ := json.Marshal(shown["tiles"])
	_ = json.Unmarshal(raw, &rows)
	return rows
}

// markRows marks p's conversation with the orgs of every tile of a start on
// several that it is told of: a row says a tile's title, whose it is, who
// else can change it and how many agents work there, which marks it where
// it is read of the tile alone (GET /delegate/tile). A tile the plan makes
// is nobody's data yet.
func (s *Server) markRows(p auth.Principal, rows []startTile) {
	for _, r := range rows {
		if !r.New {
			s.taint(p, r.Tile)
		}
	}
}

// markRequest is markRows of request req, told to its person's agent.
func (s *Server) markRequest(a delegateActor, req delegation.Request) {
	if a.agent {
		sess, _ := req.Preview["session"].(map[string]any)
		s.markRows(a.p, rowsOf(sess))
	}
}

// markSet is markRows of every start line of cs.
func (s *Server) markSet(p auth.Principal, cs delegation.ChangeSet) {
	for _, it := range cs.Items {
		var start struct{ Tiles []startTile }
		if len(it.Start) > 0 && json.Unmarshal(it.Start, &start) == nil {
			s.markRows(p, start.Tiles)
		}
	}
}

func namesOf(rows []startTile) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r.Tile)
	}
	return out
}

// ---- the ticks ----

// leftOut is the tiles a person took out of a start, and what the session
// is told of it after its brief.
type leftOut struct {
	Tiles []string `json:"tiles"`
	Line  string   `json:"line"`
}

func leftOutOf(shown map[string]any) *leftOut {
	if shown["leftOut"] == nil {
		return nil
	}
	var l leftOut
	raw, _ := json.Marshal(shown["leftOut"])
	if json.Unmarshal(raw, &l) != nil || len(l.Tiles) == 0 {
		return nil
	}
	return &l
}

// leftOutLine is xbind's one line of the tiles a person left out.
func leftOutLine(user string, tiles []string) string {
	them := "them"
	if len(tiles) == 1 {
		them = "it"
	}
	return user + " left " + strings.Join(tiles, ", ") + " out of this session: you can't change " + them + ". Where the work needed " + them + ", say so in your report."
}

// startTicks is the tiles of request cur its person left ticked (nil: all of
// them, or not a start on several): ok false when the refusal was written —
// a client that can't show them, or ticks that aren't this start's.
func startTicks(w http.ResponseWriter, cur delegation.Request, found bool, ticked *[]string, knows []string) (keep []string, ok bool) {
	shown, _ := cur.Preview["session"].(map[string]any)
	rows := rowsOf(shown)
	if !found || cur.State != delegation.Pending && cur.State != delegation.Failed || len(rows) < 2 && ticked == nil {
		return nil, true
	}
	if len(rows) >= 2 && !slices.Contains(knows, knowsTiles) {
		WriteJSON(w, http.StatusConflict, map[string]any{"error": noTilesHere, "review": true, "docs": delegationDocs})
		return nil, false
	}
	if ticked == nil {
		return nil, true
	}
	keep, why := keptOf(rows, *ticked)
	if why != "" {
		WriteError(w, http.StatusBadRequest, "tiles: "+why, delegationDocs)
		return nil, false
	}
	return keep, true
}

// keptOf is the rows' tiles that ticked names, in their order (nil: all of
// them), or why it can't be: one this start hasn't, or not the first.
func keptOf(rows []startTile, ticked []string) (keep []string, why string) {
	if len(rows) == 0 {
		return nil, "this start is on one tile"
	}
	names := namesOf(rows)
	for _, t := range ticked {
		if !slices.Contains(names, t) {
			return nil, t + " is not a tile of this start"
		}
	}
	if !slices.Contains(ticked, names[0]) {
		return nil, "the session starts in " + names[0] + ": without it, deny the request"
	}
	keep = slices.DeleteFunc(slices.Clone(names), func(t string) bool { return !slices.Contains(ticked, t) })
	if len(keep) == len(names) {
		return nil, ""
	}
	return keep, ""
}

// withTiles is a start's body with tiles as all it names (one: an ordinary
// start).
func withTiles(body []byte, tiles []string) []byte {
	var m map[string]json.RawMessage
	if json.Unmarshal(body, &m) != nil {
		return body
	}
	if delete(m, "tiles"); len(tiles) > 1 {
		m["tiles"], _ = json.Marshal(tiles)
	}
	out, err := json.Marshal(m)
	if err != nil {
		return body
	}
	return out
}

// noteLeftOut says on to, a start drawn again for fewer tiles, which its
// person took out of shown — with the ones taken out of it before.
func noteLeftOut(to, shown map[string]any, user string) {
	var gone []string
	if l := leftOutOf(shown); l != nil {
		gone = l.Tiles
	}
	now, _ := to["tile"].(string)
	kept := append(namesOf(rowsOf(to)), now)
	for _, r := range rowsOf(shown) {
		if !slices.Contains(kept, r.Tile) && !slices.Contains(gone, r.Tile) {
			gone = append(gone, r.Tile)
		}
	}
	if delete(to, "leftOut"); len(gone) > 0 {
		to["leftOut"] = leftOut{Tiles: gone, Line: leftOutLine(user, gone)}
	}
}

// conversationOf is the principal request req is judged as again: the
// person's agent, under the conversation that filed it — its scope, taint
// and model — never the person's own, which no org rule for agents holds.
func (s *Server) conversationOf(a delegateActor, req delegation.Request) auth.Principal {
	pp := a.p
	pp.Agent, pp.AgentSession = req.Agent, req.Session
	if h, ok := s.Delegation.AgentSession(a.user, req.Agent, req.Session); ok {
		pp.AgentModel = h.Model
	}
	return pp
}

// startBodyOf is the body of start req as its card shows it (a used request
// keeps its hash only: bodyOfPreview).
func startBodyOf(req delegation.Request, shown map[string]any) []byte {
	if req.Body == "" {
		return bodyOfPreview(shown)
	}
	return []byte(req.Body)
}

// bodyOfPreview is a start's body as its card shows it — for a request
// whose body xbind no longer keeps (used: its hash is what the ticket binds)
// — with the agent's suggestion where the card says what it was.
func bodyOfPreview(shown map[string]any) []byte {
	m := map[string]any{"cwd": shown["tile"], "kind": term.KindAgent, "prompt": shown["prompt"]}
	if rows := rowsOf(shown); len(rows) > 1 {
		reasons := map[string]string{}
		for _, r := range rows {
			reasons[r.Tile] = r.Reason
		}
		m["tiles"], m["reasons"] = namesOf(rows), reasons
	}
	for _, k := range []string{"net", "api", "vm", "gpu", "name"} {
		if v, ok := shown[k]; ok && v != "" && v != nil {
			m[k] = v
		}
	}
	if sg, _ := shown["suggested"].(map[string]any); sg != nil {
		m["provider"], m["model"], m["mode"] = sg["harness"], sg["model"], sg["mode"]
	}
	b, _ := json.Marshal(m)
	return b
}

// redrawTiles is preview.session of start req for the tiles named (nil: all
// of them), as things are now — what GET /delegate/requests/{id}?tiles=
// answers its person's sheet when a tick changes.
func (s *Server) redrawTiles(a delegateActor, req delegation.Request, ticked []string) (map[string]any, int, string) {
	shown, _ := req.Preview["session"].(map[string]any)
	if req.Kind != delegation.KindSession || req.State != delegation.Pending && req.State != delegation.Failed {
		return nil, http.StatusBadRequest, "tiles are a waiting start's"
	}
	keep, why := keptOf(rowsOf(shown), ticked)
	if why != "" {
		return nil, http.StatusBadRequest, "tiles: " + why
	}
	if keep == nil {
		return shown, 0, ""
	}
	out, why := s.sessionPreviewFor(s.conversationOf(a, req), withTiles(startBodyOf(req, shown), keep), nil)
	if why != "" {
		return nil, http.StatusConflict, "this start can't open on these tiles: " + why
	}
	keepBriefLabel(out, shown)
	noteLeftOut(out, shown, a.user)
	return out, 0, ""
}

// apiDelegateRequestOn answers GET /delegate/requests/{id}?tiles=: the
// request with its start drawn for these tiles, for the person's own sheet.
// false: no tiles are named.
func (s *Server) apiDelegateRequestOn(w http.ResponseWriter, r *http.Request, a delegateActor, req delegation.Request) bool {
	ticked := r.URL.Query()["tiles"]
	if len(ticked) == 0 {
		return false
	}
	if !a.own {
		WriteError(w, http.StatusForbidden, "what a start would be on fewer tiles is asked by its person's own sheet", delegationDocs)
		return true
	}
	sess, status, why := s.redrawTiles(a, req, ticked)
	if why != "" {
		WriteError(w, status, why, delegationDocs)
		return true
	}
	req.Preview = maps.Clone(req.Preview)
	req.Preview["session"] = sess
	WriteJSON(w, http.StatusOK, a.shown(req))
	return true
}

// ---- what is trusted with it ----

// trustAsks is every tile q asks trust for, q's own first (term.SigninTrust,
// as xbind made it or read back); nil for none.
func trustAsks(q any) []trustAsk {
	if q == nil {
		return nil
	}
	var v struct {
		trustAsk
		Tiles []trustAsk `json:"tiles"`
	}
	raw, err := json.Marshal(q)
	if err != nil || json.Unmarshal(raw, &v) != nil || v.Basis == "" {
		return nil
	}
	if len(v.Tiles) > 0 {
		return v.Tiles
	}
	return []trustAsk{v.trustAsk}
}

type trustAsk struct {
	Tile  string `json:"tile"`
	Basis string `json:"basis"`
}

// trustOf is what a start's sheet asked its person to trust: the sign-in's
// line, else the Home line's question.
func trustOf(sess map[string]any) []trustAsk {
	if asks := trustAsks(sess["signInTrust"]); len(asks) > 0 {
		return asks
	}
	return homeAsks(sess)
}

// homeAsks is every tile a start's Home line asks trust for.
func homeAsks(sess map[string]any) []trustAsk {
	var h struct {
		Trust json.RawMessage `json:"trust"`
	}
	raw, err := json.Marshal(sess["home"])
	if err != nil || json.Unmarshal(raw, &h) != nil || len(h.Trust) == 0 {
		return nil
	}
	return trustAsks(h.Trust)
}

// trustStill is why the tiles in asks aren't as they were shown any more
// (nil: they are): nothing is trusted then.
func (s *Server) trustStill(user string, asks []trustAsk) error {
	for _, q := range asks {
		if src, err := s.tileSource(user, q.Tile); err != nil || src.Basis() != q.Basis {
			return signins.ErrTrustChanged
		}
	}
	return nil
}

// trustEach records that user trusts each tile in asks, as each was shown
// (trustTile): one press of theirs, kept a tile at a time.
func (s *Server) trustEach(user, via string, asks []trustAsk) (ids []string, err error) {
	for _, q := range asks {
		src, serr := s.tileSource(user, q.Tile)
		if serr == nil && (!src.NeedsTrust() || s.Signins.Trusts(user, src)) {
			continue // theirs alone, or trusted, since
		}
		t, _, terr := s.trustTile(user, q.Tile, via, q.Basis)
		if terr != nil {
			err = errors.Join(err, terr)
			continue
		}
		ids = append(ids, t.ID)
	}
	return ids, err
}

// ---- in words ----

// maxNamed is how many tiles a sentence names before it counts the rest.
const maxNamed = 8

// onTiles is where a start is, in a sentence: "in apps/x", or "on 3 tiles:
// apps/x, apps/y, apps/z".
func onTiles(tiles []string) string {
	if len(tiles) == 1 {
		return "in " + tiles[0]
	}
	named, more := tiles, ""
	if len(tiles) > maxNamed {
		named, more = tiles[:maxNamed-1], fmt.Sprintf(" and %d more", len(tiles)-maxNamed+1)
	}
	return fmt.Sprintf("on %d tiles: %s%s", len(tiles), strings.Join(named, ", "), more)
}

// harnessWhyNot is why the first of tiles that doesn't let p's agent run
// prov there doesn't, by name; "" where each does.
func (s *Server) harnessWhyNot(p auth.Principal, tiles []string, prov agent.Provider) string {
	for _, t := range tiles {
		err := s.agentPolicy().SessionAllows(delegation.Subject{Holder: p.Agent, User: p.UserID, Tile: t, Model: p.AgentModel}, prov.ID)
		if err == nil {
			if why := s.connectorOnlyWhyNot(p, t, prov); why != "" {
				err = errors.New(why)
			}
		}
		if err != nil {
			return t + ": " + err.Error()
		}
	}
	return ""
}

// sessionAllows is why p's agent may not run harness on one of tiles (nil:
// it may on each), naming the tile where they are several.
func (s *Server) sessionAllows(p auth.Principal, tiles []string, harness string) error {
	for _, t := range tiles {
		if err := s.agentPolicy().SessionAllows(delegation.Subject{Holder: p.Agent, User: p.UserID, Tile: t, Model: p.AgentModel}, harness); err != nil {
			if len(tiles) > 1 {
				return fmt.Errorf("%s: %w", t, err)
			}
			return err
		}
	}
	return nil
}

// plannedRows is rows with those an earlier line of the plan makes said so.
func plannedRows(rows []startTile, made []delegation.PlannedTile) []startTile {
	for i := range rows {
		for _, t := range made {
			if t.Path == rows[i].Tile {
				rows[i].New, rows[i].Owner, rows[i].Name = true, t.Owner, path.Base(t.Path)
			}
		}
	}
	return rows
}

// redrawnTiles is every tile of a start on several as preview, a request's
// drawn again, has it (delegation.Decision.Tiles).
func redrawnTiles(preview map[string]any) []string {
	sess, _ := preview["session"].(map[string]any)
	return severalOnly(namesOf(rowsOf(sess)))
}

// continueStart hands an approved start's brief to the live session its
// person chose to continue instead of opening one (D250) — restarted with
// more tiles first where the start names more than it has (D441): its id is
// another then, `was` says which it replaces, and `resumed` whether it kept
// its conversation.
func (s *Server) continueStart(w http.ResponseWriter, r *http.Request, start *term.DelegateStart, prompt string) {
	info, live := s.Term.Info(start.Continue)
	if !live || len(start.Tiles) == 0 || !slices.ContainsFunc(start.Tiles, func(t string) bool { return !slices.Contains(info.Tiles, t) }) {
		s.continueSession(w, r, start.Continue, prompt)
		return
	}
	start.Signin = s.Term.SigninIDOf(start.Continue) // the one it carries: what the approval showed (startStill)
	p := auth.PrincipalOf(r)
	next, resumed, res, code, err := s.Term.ContinueAgent(r.Context(), p, start.Continue, prompt, start)
	if err != nil {
		agentOpenErr(w, code, err)
		return
	}
	raw, _ := json.Marshal(next)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	out["continued"], out["was"], out["resumed"], out["outcome"] = true, start.Continue, resumed, res.Outcome
	WriteJSON(w, http.StatusOK, out)
}

// setRefusal is why the start of body, on several tiles, can't be allowed as
// things stand ("" it can): one of them hidden or out of the conversation's
// scope, no longer its person's to open on, or kept from the agent.
func (s *Server) setRefusal(p auth.Principal, body []byte) string {
	ask := sessionAskOf(body)
	if _, why := s.startScopeRefusal(p, ask); why != "" {
		return why
	}
	for _, t := range s.askTiles(p, ask) {
		if !p.CanTerminalTileVia(t) {
			return p.UserID + " doesn't have terminal access to " + t + " any more"
		}
		if err := s.agentPolicy().TileAllows(delegation.Subject{Holder: p.Agent, User: p.UserID, Tile: t, Model: p.AgentModel}); err != nil {
			return t + ": " + err.Error()
		}
	}
	return ""
}

// trustSeen holds an approval that trusts to the questions its sheet showed
// (seen.trust: their bases), which the start's preview, drawn again as it is
// decided, may no longer be about: a tile that changed hands, or its editors,
// since. A client from before says none, on one tile. It writes the refusal.
func trustSeen(w http.ResponseWriter, preview map[string]any, seen *seenBasis) bool {
	sess, _ := preview["session"].(map[string]any)
	asks := trustOf(sess)
	if seen == nil || seen.Trust == nil {
		if len(rowsOf(sess)) > 1 && len(asks) > 0 {
			WriteError(w, http.StatusBadRequest, "an approval that trusts the tiles of a start says which questions its sheet showed: seen {trust: [basis, …]}", delegationDocs)
			return false
		}
		return true
	}
	now := []string{}
	for _, q := range asks {
		now = append(now, q.Basis)
	}
	shown := slices.Clone(*seen.Trust)
	slices.Sort(now)
	slices.Sort(shown)
	if !slices.Equal(now, shown) {
		WriteJSON(w, http.StatusConflict, map[string]any{"error": signins.ErrTrustChanged.Msg, "changed": "trust", "reload": true, "docs": delegationDocs})
		return false
	}
	return true
}
