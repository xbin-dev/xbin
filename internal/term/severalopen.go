package term

// severalopen.go — what a session on several tiles opens with, where each
// of its tiles has a say (several.go): its network, its home, its targets
// and partitions, who serves its model calls. For a session on one tile
// every function here answers what the one-tile rule does.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/signins"
)

// ---- the tiles ----

// recorded makes a resume that names no tiles one on the tiles the past
// session had: those still there, the others said once it is up (sayGone).
func (a *AgentOpen) recorded(m *Manager, meta HistoryMeta) {
	if a.Tiles != nil || len(meta.Tiles) < 2 {
		return
	}
	a.Tiles, a.gone = m.tilesThere(meta.Tiles)
}

// history is whose past sessions a may resume: p's — and of the session it
// restarts also where that one is on several tiles and p is the terminal
// that opened it, whose token reads no past one of those.
func (a AgentOpen) history(p auth.Principal) HistoryScope {
	h := HistoryOf(p)
	if a.replaces != nil && !h.ViewAs {
		h.notSeveral = false
	}
	return h
}

// on is meta as a session on set would resume it: its tiles are the ones
// whose homes and trust decide.
func (meta HistoryMeta) on(set tileSet) HistoryMeta {
	meta.Tiles = set.named()
	return meta
}

// refused is err about tile, where the start is one on several tiles.
func (a AgentOpen) refused(tile string, err error) error {
	if len(a.Tiles) < 2 || tile == "" {
		return err
	}
	return &TileRefusal{Tile: tile, Err: err}
}

// openSet is the tiles of a session p opens on tile that names tiles
// (gateTiles).
func (m *Manager) openSet(p auth.Principal, tile string, named []string, ceil *Session) (tileSet, error) {
	others, err := m.gateTiles(p, tile, named, ceil)
	return tileSet{first: tile, others: others}, err
}

// fresh is the set's other tiles as an open starts with them.
func (t tileSet) fresh() []otherTile {
	var out []otherTile
	for _, tile := range t.others {
		out = append(out, otherTile{tile: tile})
	}
	return out
}

// restartSet is the tiles s has once it is restarted with r — asked for, or
// the ones it has that are still there (gone: the others) — or why it can't
// have them. All of it is asked before the session ends: a refusal leaves
// it running.
func (m *Manager) restartSet(p auth.Principal, s *Session, r AgentRestart) (set tileSet, gone []string, code int, err error) {
	set = m.setOf(s)
	if p.Agent != "" && (r.Delegate == nil || !r.Delegate.Approved) {
		return set, nil, 403, errors.New(delegateRestarts)
	}
	if r.Tiles == nil && !s.several() {
		return set, nil, 0, nil // as ever
	}
	names := r.Tiles
	if names == nil {
		names, gone = m.tilesThere(set.others)
	}
	ceil, err := m.tokenCeiling(p, s)
	if err != nil {
		return set, nil, 403, err
	}
	next, err := m.openSet(p, set.first, names, ceil)
	if err == nil && r.Delegate != nil {
		err = m.delegateSet(p, r.Delegate, next, s.agent.provider.ID)
	}
	if err != nil {
		return set, nil, 403, err
	}
	if s.parentID() != "" && !slices.Equal(next.others, set.others) {
		return set, nil, 409, errors.New("a sub-agent has the tiles of the session that started it")
	}
	if r.HomeAsk && !keepsHome(s.home.plan.mode) {
		if pl := m.homePlanOn(p, next.first, next.others, false); pl.ask {
			return set, nil, 409, &NeedsHomeError{Question: pl.trust}
		}
	}
	if ref := m.limitRefusal(p.UserID, HomeKey(p), next, nil, s); ref != nil {
		return set, nil, 409, fmt.Errorf("this session keeps running, but can't restart: %w%w", ref, errLimit)
	}
	return next, gone, 0, nil
}

// goneTiles is the notice of a session that had more tiles when it last ran.
type goneTiles struct {
	Text  string   `json:"text"`
	Tiles []string `json:"tiles"`
}

// sayGone says which of the tiles it had a resumed session goes on without.
func (m *Manager) sayGone(s *Session, gone []string) {
	if len(gone) == 0 {
		return
	}
	is := "is"
	if len(gone) > 1 {
		is = "are"
	}
	s.logEvent(m, agent.New(EvNotice, goneTiles{Tiles: gone,
		Text: strings.Join(gone, ", ") + " " + is + " no longer there: this session goes on without."}))
}

// openCode is the HTTP status of a start that createAgent refused.
func openCode(err error) int {
	switch {
	case errors.Is(err, errLimit):
		return 409
	case errors.Is(err, ErrForbidden): // only the connector may serve it, and it can't (llmhook.go)
		return 403
	}
	return 400
}

// ---- the network ----

// netGrantOn is the network a session of p's on tile and others may have:
// each scope only where every one of its tiles' owners allows it, which is
// that none of them forbids what the scope reaches. The first tile's owner
// scope is the session's; where that one isn't allowed on every tile, nor
// plain internet, the first of the others' that is stands in.
func (m *Manager) netGrantOn(p auth.Principal, tile string, others []string) TermNet {
	return joinNets(p, tile, others, func(t string) TermNet { return m.termNetFor(p, t) })
}

// joinNets is netGrantOn over what each tile's owner grants (of).
func joinNets(p auth.Principal, tile string, others []string, of func(tile string) TermNet) TermNet {
	first := of(tile)
	if len(others) == 0 {
		return first
	}
	tiles := append([]string{tile}, others...)
	grants := []TermNet{first}
	for _, t := range others {
		grants = append(grants, of(t))
	}
	admin := p.IsAdmin()
	out := TermNet{forbids: map[string]string{}}
	// forbidden is the first tile that doesn't allow what a scope reaches
	forbidden := func(rules []string, host bool) string {
		for i, g := range grants {
			if !g.allows(rules, host, admin) {
				return tiles[i]
			}
		}
		return ""
	}
	offer := func(id string, rules []string, host bool) bool {
		by := forbidden(rules, host)
		if by != "" {
			out.forbids[id] = by
		}
		return by == ""
	}
	any := func(has func(TermNet) bool) bool { return slices.ContainsFunc(grants, has) }
	out.InternetOK = offer(NetInternet, []string{"net:internet"}, false) && (admin || any(func(g TermNet) bool { return g.InternetOK }))
	out.HostOK = offer(NetHost, nil, true)
	for i, g := range grants {
		if g.OrgOK && !out.OrgOK && (i == 0 || !out.InternetOK) && offer(g.ownerScope(), g.Rules, g.OrgHost) {
			out.OrgOK, out.OwnerScope, out.Rules, out.OrgHost, out.OrgLabel, out.OrgDesc = true, g.ownerScope(), g.Rules, g.OrgHost, g.OrgLabel, g.OrgDesc
			delete(out.forbids, g.ownerScope())
		}
		for _, s := range g.Sets {
			if out.findSet(s.Name) == nil && offer(ScopeSetPrefix+s.Name, s.Rules, s.Host) {
				out.Sets = append(out.Sets, s)
			}
		}
	}
	return out
}

// allows reports whether a tile's owner lets a session there reach rules
// (host: the host's own network): by its internet, its owner's network, or
// — for whoever may have it — the host's, which reaches everything.
func (g TermNet) allows(rules []string, host, admin bool) bool {
	switch {
	case g.HostOK || admin:
		return true
	case host:
		return false
	}
	var may []string
	if g.InternetOK {
		may = append(may, "net:internet")
	}
	if g.OrgOK {
		may = append(may, g.Rules...)
	}
	return rulesCover(may, rules)
}

// rulesCover reports whether a session under rules reaches nothing that one
// under may doesn't (sandbox.EgressPolicy.Covers). Rules that can't be read
// are not covered.
func rulesCover(may, rules []string) bool {
	have, err := sandbox.Parse(may)
	want, werr := sandbox.Parse(rules)
	return err == nil && werr == nil && have.Covers(want)
}

// severalNet is what the network of a session on several tiles reaches,
// kept beside its scope's id, which other tiles may read as another network.
type severalNet struct {
	netHost  bool
	netRules []string
}

func (o openOpts) severalNet() severalNet {
	if len(o.others) == 0 {
		return severalNet{}
	}
	return severalNet{o.netHost, o.netRules}
}

// minterNetSeveral is minterNet where the opener or the session it opens is
// on several tiles: a scope's id may stand for one network there and
// another here (each org's own is "org"), so what is compared is what it
// reaches. The scope asked for, the opener's own, the default here, else
// offline: the first that reaches nothing the opener doesn't.
func (m *Manager) minterNetSeveral(p auth.Principal, o *openOpts, asked string, ceil *Session) string {
	for i, scope := range []string{asked, ceil.Net, ""} {
		if i == 0 && asked == "" {
			continue
		}
		_, got := clampTermScopes(p, o.api, scope, o.netGrant)
		if host, rules, _ := resolveNet(got, o.netGrant); (scope == "" || got == scope) && (got == NetNone || ceil.reaches(host, rules)) {
			return got
		}
	}
	return NetNone
}

// reaches reports whether s, a session on several tiles, reaches rules
// (host: the host's own network) on its own network.
func (s *Session) reaches(host bool, rules []string) bool {
	switch {
	case s.netHost:
		return true
	case host || s.Net == NetNone:
		return false
	}
	return rulesCover(s.netRules, rules)
}

// ---- the home ----

// homePlanOn is homePlanFor for a session on tile and others: the person's
// own home where the rule gives it on each of them, since each tile's code
// may run in it; else the first tile's fresh home. keep: it restarts or
// resumes one that ran on that home.
func (m *Manager) homePlanOn(p auth.Principal, tile string, others []string, keep bool) homePlan {
	pl := m.homePlanFor(p, tile, keep)
	if len(others) == 0 {
		return pl
	}
	pl.others = others
	if !pl.guarded || pl.refuse != "" || pl.kept {
		return pl
	}
	plans := []homePlan{pl}
	for _, t := range others {
		op := m.homePlanFor(p, t, false)
		if op.src.Tile == "" { // it is in no registered tile any more
			pl.mode, pl.refuse = HomeFresh, op.refuse
			return pl
		}
		plans = append(plans, op)
	}
	// what each tile that keeps the person's own home out would ask, and
	// what they answered: one "a fresh home here" is the session's, since its
	// tile is in it; only then is there nothing left to ask
	var asks []*SigninTrust
	ask, chosen, trusted, why := false, "", false, ""
	for _, op := range plans {
		if op.trusted {
			trusted = true
		}
		if op.mode != HomeFresh {
			continue
		}
		if why == "" {
			why = op.why
		}
		if op.trust != nil {
			asks = append(asks, op.trust)
		}
		ask = ask || op.ask
		if op.choice == HomeChoseFresh {
			chosen = HomeChoseFresh
		}
	}
	if why == "" { // each tile is theirs alone, or trusted
		if pl.trusted = trusted; trusted {
			pl.choice = HomeChoseTrust
		}
		return pl
	}
	pl.trusted, pl.choice, pl.ask = false, chosen, ask && chosen == ""
	pl.trust = nil
	if len(asks) > 0 {
		q := *asks[0]
		q.Tiles = asks
		pl.trust = &q
	}
	if pl.mode != HomeFresh {
		pl.mode, pl.why = HomeFresh, why
		if pl.src.ID == "" {
			pl.refuse = "xbind can't tell " + pl.src.Tile + " from another tile made at its path, so it can't keep a home of its own for you there — and your real home is not opened there: " + why
		}
	}
	return pl
}

// ---- the targets and the partitions ----

// pickOtherTargets chooses the target of each of o's tiles beside its
// first, as a session on that tile that names none gets one (ChooseTarget),
// and says in the session's note where one has no tile API. api: the
// session asked for the tile API and may have it.
func (m *Manager) pickOtherTargets(p auth.Principal, o *openOpts, api bool) {
	for i := range o.others {
		t := &o.others[i]
		d := m.TileDeployments.deploymentsOf(t.tile)
		tg, _ := ChooseTarget(t.tile, d, api, "") // (only a named target is ever refused)
		t.target = sessionTarget{Target: tg, env: tg.DeploymentEnv(d), opener: p}
		note := ""
		switch {
		case tg.NoAPI && api:
			t.target.apiOff = true
			note = t.tile + ": tile API off, " + d.Primary + " is protected and live reload is paused"
		case t.target.env != "":
			note = "this terminal calls " + t.tile + "+" + tg.Deployment
		}
		if note != "" {
			o.target.note = strings.TrimPrefix(o.target.note+"; "+note, "; ")
		}
	}
}

// targetOn is s's target deployment on tile and whether it has its tile API
// there; nil when s isn't on tile.
func (s *Session) targetOn(tile string) (t *Target, api bool) {
	if o := s.other(tile); o != nil {
		return &o.target.Target, o.token != ""
	}
	if s.onTileOrCwd() != tile {
		return nil, false
	}
	return &s.target.Target, s.api
}

// parts is o's partition on each of its tiles, the first's first.
func (o *openOpts) parts() []sessionPart {
	out := []sessionPart{o.part}
	for _, t := range o.others {
		out = append(out, t.part)
	}
	return out
}

// openingTiles counts o's open as in flight on each of its tiles before
// their partitions are known.
func (m *Manager) openingTiles(o *openOpts, rel string) {
	var parts []sessionPart
	for i, t := range o.set(rel).all() {
		parts = append(parts, sessionPart{tile: t, beside: i > 0})
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.parts.inflight == nil {
		m.parts.inflight = map[*openOpts][]sessionPart{}
	}
	m.parts.inflight[o] = parts
}

// keptInPart reports whether o's session keeps its transcript with its
// person's partition: one of its tiles is partitioned, so what it says may
// hold that partition's data and goes with it.
func (o *openOpts) keptInPart() bool { return slices.ContainsFunc(o.parts(), sessionPart.personal) }

// continues reports whether a past session's conversation may go on in o's
// session (resumeHere): it stays where it is kept — or goes from the
// person's own history to their partition's, when the session was given a
// partitioned tile beside its first. Never the other way.
func (o *openOpts) continues(fromPart bool) bool {
	return fromPart == o.keptInPart() || !fromPart && len(o.others) > 0
}

// parts is s's partition on each of its tiles, the first's first.
func (s *Session) parts() []sessionPart {
	if !s.several() {
		return []sessionPart{s.part}
	}
	out := []sessionPart{s.part}
	for i := range s.others {
		out = append(out, s.others[i].part)
	}
	return out
}

// partOn is s's partition on tile, one of its own.
func (s *Session) partOn(tile string) sessionPart {
	if o := s.other(tile); o != nil {
		return o.part
	}
	return s.part
}

// partKey is the partition id s's transcript is kept under ("" none): the
// person's, where one of its tiles is partitioned.
func (s *Session) partKey() string {
	for _, sp := range s.parts() {
		if sp.key != "" {
			return sp.key
		}
	}
	return ""
}

// ---- the tokens ----

// mintAll mints the terminal token of each of o's tiles that has the tile
// API, the first's as the answer and the others' into o: all of them, or an
// error and none. api: the first tile's session has it.
func (m *Manager) mintAll(o *openOpts, rel string) (first string, revoke func(), err error) {
	if m.Tokens == nil {
		return "", func() {}, nil
	}
	var minted []string
	revoke = func() {
		for _, t := range minted {
			m.Tokens.RevokeTerminal(t)
		}
	}
	if o.api {
		if first = m.mintTerminal(o.onTile(rel), *o); first != "" {
			minted = append(minted, first)
		}
	}
	for i := range o.others {
		t := &o.others[i]
		if t.token = ""; !o.tileAPI || t.target.NoAPI {
			continue
		}
		if t.token = m.mintTerminal(t.tile, openOpts{userID: o.userID, target: t.target}); t.token == "" {
			revoke()
			return "", nil, &TileRefusal{Tile: t.tile, Err: errors.New("no token could be made for it")}
		}
		minted = append(minted, t.token)
	}
	if len(o.others) > 0 && o.api && first == "" {
		revoke()
		return "", nil, &TileRefusal{Tile: o.onTile(rel), Err: errors.New("no token could be made for it")}
	}
	return first, revoke, nil
}

// ---- who serves its model calls ----

// LLMSetConnector is an LLMConnector that serves a session on several tiles
// (tiles, the first first): a model it offers is one every tile's orgs
// allow, and a call with the key it mints is refused where one of them
// doesn't. It is metered on the first. A connector that is none serves no
// such session.
type LLMSetConnector interface {
	OfferOn(ctx context.Context, user string, tiles []string, kind string) (LLMOffer, bool)
	MintOn(session, user string, tiles []string, deployment, label string, refused func(status int, code, message string)) (token string, revoke func(), err error)
}

// llmOffer is what the connector offers o's session on rel.
func (m *Manager) llmOffer(ctx context.Context, o openOpts, rel, kind string) (LLMOffer, bool) {
	if len(o.others) == 0 {
		return m.LLM.Offer(ctx, llmUser(o), rel, kind)
	}
	set, ok := m.LLM.(LLMSetConnector)
	if !ok {
		return LLMOffer{}, false
	}
	return set.OfferOn(ctx, llmUser(o), o.set(rel).all(), kind)
}

// severalRule is credentialRule's answer for the tiles beside rel: the
// first of them that holds its sessions to the connector does so here.
func (m *Manager) severalRule(o openOpts, first CredentialRule, harness, choice string) CredentialRule {
	for _, t := range o.others {
		if first.Forced || m.Credentials == nil {
			break
		}
		if cr := m.Credentials(o.userID, t.tile, harness, choice); cr.Forced {
			cr.Reason = strings.TrimPrefix(cr.Reason+" ("+t.tile+")", " ")
			first = cr
		}
	}
	return first
}

// harnessesAllowed is HarnessAllowed on each tile of set.
func (m *Manager) harnessesAllowed(p auth.Principal, set tileSet, harness string) error {
	for _, t := range set.all() {
		if err := m.HarnessAllowed(p, t, harness); err != nil {
			return set.about(t, err)
		}
	}
	return nil
}

// TileSource is where tile's code comes from for p, and whether p trusts it
// though it isn't only theirs; ok false where nothing is known of it.
func (m *Manager) TileSource(p auth.Principal, tile string) (src signins.Source, trusted, ok bool) {
	if m.SigninSource == nil {
		return src, false, false
	}
	user := homeUser(p)
	if src, ok = m.SigninSource(user, tile); !ok {
		return src, false, false
	}
	return src, src.NeedsTrust() && m.Signins != nil && m.Signins.Trusts(user, src), true
}

// ---- judged again while it runs ----

// sourcesNow is where the code of each of s's tiles comes from for user, as
// the registry has them now; gone names the first that is no registered
// tile any more.
func (m *Manager) sourcesNow(s *Session, user string) (srcs []signins.Source, gone string) {
	for i, t := range s.set().all() {
		at := t
		if i == 0 {
			at = s.Cwd // its directory: the first tile's, or one inside it
		}
		tile, ok := m.TileOf(at)
		if !ok || i > 0 && tile != t {
			return nil, at
		}
		src, ok := m.SigninSource(user, tile)
		if !ok {
			return nil, at
		}
		srcs = append(srcs, src)
	}
	return srcs, ""
}
