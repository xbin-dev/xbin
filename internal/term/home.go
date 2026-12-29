package term

// home.go — which home a session mounts (D245, D255;
// plans/homes/fresh-home-on-untrusted-tiles.md). A person has ONE home,
// homes/<user>, and every session of theirs used to mount it read-write.
// Code in a tile someone else controls runs in such a session: what it
// wrote there ran later on the person's own tile (D245), and what it READ
// there — the credentials tools leave in a home — went wherever it sent it.
//
// THE RULE (homePlanFor; the one place it is decided, for every session
// that mounts a home, on the registered tile the session is on): on a tile
// whose source needs the person's trust (signins.Source.NeedsTrust — owned
// by someone else, or changeable by someone else who isn't a workspace
// admin, now or before) and has not got it (the store's Trusts: the
// sign-in's own answer, one per person and tile identity), the home is the
// tile's FRESH home: a home that exists only for that person on that tile,
// seeded with the skeleton and nothing of the real home (homefresh.go).
// Everywhere else it is the person's OWN home, read-write, as it always was.
//
// The level is remembered per person and tile: a live trust, or the
// person's "use a fresh home here" (homefresh.go). With neither, a client
// that says it can ask (openOpts.homeAsk) is answered NeedsHomeError and
// nothing starts — it asks the person and starts again; any other client
// gets the fresh home, and the session's first lines say so.
//
// It is fixed when the session starts and shown on its row. A restart, and
// a resume of a past session, never widen: one that ran on a fresh home (or
// on D245's copy) stays on it (keep). A trust that stops holding ends the
// sessions that have the real home on that tile (HomeSweep) — they could
// otherwise keep writing; sessions on a fresh home are never ended by a
// trust change. A session with its person's real home is its person's
// alone: an admin has no pass into it (adminPass, mayReattach), since
// typing there is writing that home.
//
// Without sandboxes there is nothing to mount: a session is a process of
// xbind's own user with the real home, and nothing is protected.

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/internal/signins"
)

// A session's home (SessionHome.Mode).
const (
	HomeOwn   = "own"   // the person's real home, read-write
	HomeFresh = "fresh" // the tile's fresh home: nothing of the real one (homefresh.go, D255)
	// HomeCopy is what a session that ran on D245's copy-on-write view
	// recorded (HistoryMeta.Home, v0.3.82–85): read as HomeFresh — its
	// resume stays on the tile's own home, which that copy's layer became
	HomeCopy = "copy"
)

// The person's remembered answer (SessionHome.Choice).
const (
	HomeChoseFresh = "fresh" // "Use a fresh home here"
	HomeChoseTrust = "trust" // "Trust this tile": a live trust answer
)

// HomeDocs is where the home rule is explained to a person.
const HomeDocs = "/docs/agent-signins.md#your-home-on-a-tile-that-isnt-only-yours"

// SessionHome is a session's home, for its row (SessionInfo.Home) and its
// first notice — and, for GET /agent/signins/home, the home a session would
// get now.
type SessionHome struct {
	// Mode: "own" — home: yours — or "fresh" — home: fresh here, a home
	// only for this person on this tile (D255; "copy" before it).
	Mode string `json:"mode"`
	// Why it is the tile's fresh home; or, for "own", what there is to
	// know (a workspace without sandboxes protects nothing).
	Why string `json:"why,omitempty"`
	// Kept: the session is on the fresh home because it started (or its
	// past session ran) on it — a new session may get the real home.
	Kept bool `json:"kept,omitempty"`
	// Choice: the person's remembered answer for this tile — "fresh" or
	// "trust" — absent where there is none, or nothing to answer.
	Choice string `json:"choice,omitempty"`
	// Ask: there is no answer yet, and the person can give one: a client
	// that can ask asks before it starts a session (D255). (A session's
	// row: it started without an answer — the client didn't ask.)
	Ask bool `json:"ask,omitempty"`
	// Trusted: the real home, because the person trusts the tile's source
	// — a change back to a fresh home ends the sessions that have it.
	Trusted bool `json:"trusted,omitempty"`
	// Unsandboxed: the workspace runs without sandboxes.
	Unsandboxed bool `json:"unsandboxed,omitempty"`
	// Confined: the person is a workspace admin and this session, being on
	// the tile's fresh home, is confined like a member's until they trust
	// the tile (homePlan.confines).
	Confined bool `json:"confined,omitempty"`
	// NetInstead: the session was asked onto the host's network, which a
	// confined session is not given: the scope it runs on instead (its
	// label). Trusting the tile restores it for new sessions.
	NetInstead string `json:"netInstead,omitempty"`
	// Trust: the question whose answer gives new sessions on this tile the
	// real home (the sign-in's own; PUT /agent/signins/home, POST
	// /agent/signins/trust) — the facts the question shows. Absent when
	// nothing the person can answer would change it.
	Trust *SigninTrust `json:"trust,omitempty"`
	Docs  string       `json:"docs"`
	// Encryption is how this home is kept on the host's disk (D254), an
	// element of its own: "encrypted", "not encrypted yet", or — the root
	// token's home, which has no account — "not encrypted". Absent where
	// xbind decides nothing about it (no store wired).
	Encryption string `json:"encryption,omitempty"`
	// EncryptionWhy says why a home is not encrypted: no vault passphrase,
	// made before homes were born encrypted, unavailable on this host,
	// switched off, no sandboxes, the owner key's.
	EncryptionWhy string `json:"encryptionWhy,omitempty"`
}

// homePlan is a new session's home, decided before the session exists
// (openOpts.home).
type homePlan struct {
	mode string // "" = no plan was made: the real home, as before (a manager with no rule wired)
	why  string
	kept bool
	// choice: the person's remembered answer ("fresh", "trust", ""); ask:
	// none yet, and the person could give one (trust != nil); trusted: own
	// because of a live trust
	choice  string
	ask     bool
	trusted bool
	// guarded: sandboxes are on and the rule was asked — the mode is what
	// the session's mounts enforce
	guarded bool
	// refuse: the session can't have the home the rule gives it (a fresh
	// home without a tile identity): the open fails with this, and never
	// falls back to the real home
	refuse string
	user   string // whose trust answers judge it: the account id, or signins.RootTokenUser (homeUser)
	// netInstead: asked onto the host's network, the confined session runs
	// on this scope instead (setHome)
	netInstead string
	src        signins.Source // the tile, as the rule saw it: a fresh home is keyed by its identity
	others     []string       // the session's tiles beside it (homePlanOn): the home is each of theirs to allow
	trust      *SigninTrust
	// admin: the person is a workspace admin (or the root token): on a
	// fresh home their session is confined like a member's all the same
	// (confines). rootToken: opened by the root token itself; rootHome:
	// on the root token's home (the token itself, or its shell's token)
	admin, rootToken, rootHome bool
	// gen is the sweep generation the plan was made under (Manager.judged):
	// a session registered under a later one is judged again
	gen uint64
	// enc is how the home is kept on the host's disk (D254, enchome.go):
	// decided as the session is prepared (decideHomeStore), and for a rule
	// shown before any session, as it would be now (HomeRule)
	enc homeEnc
}

// confines reports a plan whose session runs with a member's confinement
// whoever its person is: its home is the tile's fresh home. An
// unrestricted sandbox keeps CAP_SYS_ADMIN in its user namespace, and with
// it the tile's code could bind the workspace again without its masks,
// remount that read-write and read or write the person's real home — the
// very thing the fresh home keeps from it. So on a tile a person has not
// trusted, an admin's session is a member's: the allow-list view, the
// capability and namespace lockdown, the resource leaf. Trusting the tile
// gives new sessions there the admin's sandbox back.
func (pl homePlan) confines() bool { return pl.guarded && pl.mode == HomeFresh }

// sessionHome is a live session's home, fixed at its start.
type sessionHome struct {
	plan homePlan
	dir  string    // the fresh home's layer directory ("" for the real home)
	told bool      // the session said what its home is (homeNote)
	enc  *encLease // its lease on the person's encrypted home (nil: the home is plaintext; enchome.go)
}

// homeView is a plan as a row shows it.
func (pl homePlan) view(m *Manager, agentRow bool) *SessionHome {
	if pl.mode == "" {
		return nil
	}
	v := &SessionHome{Mode: pl.mode, Why: pl.why, Kept: pl.kept, Choice: pl.choice, Ask: pl.ask, Trusted: pl.trusted,
		Unsandboxed: !m.Isolate, Confined: pl.confines() && pl.admin, NetInstead: pl.netInstead, Docs: HomeDocs}
	v.Encryption, v.EncryptionWhy = pl.enc.words() // its own element (D254, enchome.go)
	if pl.refuse != "" {
		v.Why = pl.refuse // a session would not start: why
	}
	if agentRow {
		// a session the person's workspace agent started is read by it: the
		// mode, and nothing of who owns the tile, who can change it, or what
		// its person answered
		v.Why, v.Trust, v.Choice, v.Ask, v.Trusted = "", nil, "", false, false
		return v
	}
	if pl.mode == HomeFresh {
		v.Trust = pl.trust
	}
	return v
}

// HomeWords is a home mode as every client says it.
func HomeWords(mode string) string {
	if mode == HomeFresh || mode == HomeCopy {
		return "home: fresh here"
	}
	return "home: yours"
}

// NeedsHomeError is a start that said it can ask (home: "ask") on a tile
// where the person has not answered which home they want there: nothing
// was started, and Question is what to ask — the tile's facts (D255).
type NeedsHomeError struct {
	Question *SigninTrust
}

func (e *NeedsHomeError) Error() string {
	return "xbin asks first which home a session of yours on " + e.Question.Tile + " gets — a fresh home here, or your real home if you trust this tile: answer (PUT /api/xbin/agent/signins/home) and start it again"
}

// rootHome reports the root token's own sessions — the token itself, and
// a shell's token minted for it (bx agent in the root token's terminal):
// the workspace's own admin, with no account. Its home is homes/owner.
// homeUser is whose trust answers judge a session's home: the account's,
// or — THE ROOT TOKEN'S SEAM (signins/roottoken.go) — the root token's own,
// kept under signins.RootTokenUser, for the token and for a terminal token
// of one of its shells.
func homeUser(p auth.Principal) string {
	if rootHome(p) {
		return signins.RootTokenUser
	}
	return p.UserID
}

// RootTokenAsks reports the root token itself — a browser or CLI session
// on it, not a tile's credentials, a session's token, view-as or an agent:
// the one caller besides a person whose own click answers "I trust this
// tile's source" (signins/roottoken.go: the seam; the server's routes ask
// this too).
func RootTokenAsks(p auth.Principal) bool {
	return p.Owner && p.UserID == "" && p.Component == "" && p.Agent == "" && !p.ReadOnly() && p.Via != "terminal" && p.Via != "instance" && p.Via != "frame" && p.Via != "cron"
}

func rootHome(p auth.Principal) bool {
	return p.UserID == "" && (p.Owner || (p.Component != "" && p.Via == "terminal"))
}

// sourcePhrase says why src's code isn't only the person's own: "<tile>
// isn't only yours — it belongs to bob", or, where it is theirs alone now
// and was not before, "<tile> wasn't always only yours — bob could change
// it until 2026-11-18".
func sourcePhrase(src signins.Source) string {
	if !src.NotOwn && !(signins.CoEditorsNeedTrust && len(src.Editors) > 0) && (len(src.Past) > 0 || src.PastMore) {
		return src.Tile + " wasn't always only yours — " + sourceWords(src)
	}
	return src.Tile + " isn't only yours — " + sourceWords(src)
}

// homePlanFor decides the home of a session p opens on tile — the
// registered tile the session's directory is or lies in (sessionTile).
// keep: the session restarts or resumes one that ran on the tile's fresh
// home (or D245's copy).
func (m *Manager) homePlanFor(p auth.Principal, tile string, keep bool) homePlan {
	// the generation first: a sweep that starts after this line judges the
	// session again when it registers (registered)
	pl := homePlan{mode: HomeOwn, user: homeUser(p), admin: p.IsAdmin() || rootHome(p), rootToken: RootTokenAsks(p), rootHome: rootHome(p), gen: m.judged.Load()}
	if !m.Isolate {
		pl.why = "this workspace runs without sandboxes: every session is a process of xbind's own user with your real home, and nothing protects it from a tile's code"
		return pl
	}
	if m.SigninSource == nil {
		// no rule is wired (boot wires one whenever sandboxes are on): the
		// home is mounted as it always was, and nothing claims otherwise
		pl.mode = ""
		return pl
	}
	pl.guarded = true
	m.signinTrustOff() // (trusting seen forbidden for the first time: the sessions on a trust end)
	// (for the root token the source is the workspace's own admin's, with
	// no account: signins.RootTokenSource, wired at boot)
	src, ok := m.SigninSource(pl.user, tile)
	if !ok {
		pl.mode, pl.refuse = HomeFresh, tile+" is in no registered tile, so xbind can't tell whose code would run with your home"
		return pl
	}
	pl.src = src
	freshOf := func(why string) homePlan {
		pl.mode, pl.why = HomeFresh, why
		if src.ID == "" {
			pl.refuse = "xbind can't tell " + src.Tile + " from another tile made at its path, so it can't keep a home of its own for you there — and your real home is not opened there: " + why
		}
		return pl
	}
	// whose session it is: only a person's own (theirs, or their workspace
	// agent's for them) can have their real home at all
	switch {
	case p.ReadOnly():
		return freshOf("viewing as someone never opens their real home")
	case p.Component != "" && p.Via == "terminal":
		// a shell's own token (bx agent in a terminal), on its own tile:
		// never more than the session it was minted for. Not "some session
		// of the person's there": a shell kept on the fresh home from before
		// a trust — which an admin may be attached to — would open, and
		// drive, a session with the real home through its own token
		if !m.minterHasRealHome(p, tile) {
			return freshOf("a session opened with a terminal's token gets your real home only when that terminal has it")
		}
	case p.Component != "":
		return freshOf("a tile's credentials never open a person's real home")
	}
	if keep {
		pl.kept = true
		return freshOf("this session started on this tile's own home and stays on it — a new session is judged anew")
	}
	if !src.NeedsTrust() {
		return pl // only theirs, and always was
	}
	if m.Signins != nil && m.Signins.Trusts(pl.user, src) {
		pl.choice, pl.trusted = HomeChoseTrust, true
		return pl // they said they trust its source
	}
	if src.ID != "" && m.homeChoseFresh(HomeKey(p), src) {
		pl.choice = HomeChoseFresh
	}
	why := sourcePhrase(src) + " — and you haven't said you trust its source"
	switch {
	case m.Signins == nil:
	case !(signinPerson(p) || RootTokenAsks(p)) || p.Agent != "":
		// (a session's token, a tile's credentials, a workspace agent: nothing they could answer)
	default:
		pol := m.Signins.Policy().Trust
		pl.trust = trustNeed(src, pol)
		pl.ask = pl.choice == "" && src.ID != "" // no answer yet: a client that can ask asks first
		if !pol.Allowed {
			why = sourcePhrase(src) + " — and trusting a tile's source is switched off for this workspace"
		}
	}
	return freshOf(why)
}

// minterHasRealHome reports whether the session p's terminal token was
// minted for — the shell `bx agent` runs in — is on tile, is that
// person's, and has the real home.
func (m *Manager) minterHasRealHome(p auth.Principal, tile string) bool {
	s := m.minterOf(p) // sessiontoken.go
	return s != nil && s.homeKey == HomeKey(p) && m.setOf(s).has(tile) && s.home.plan.mode == HomeOwn
}

// HistoryHomeFilter answers, for a session's own token (a terminal's or
// an agent session's: bx agent history, a coding agent's tools), which of
// its person's past sessions it may list, read or resume: those that ran
// on the same kind of home as the session the token was minted for. A
// token from a session on a fresh home never reads an entry recorded with
// the real home (or with none recorded: before D245, the real home) — a
// transcript of a session that had the person's real home may hold what
// that home held. nil: anyone else (the person's own credential), no
// filter. A token whose session is gone reads nothing.
func (m *Manager) HistoryHomeFilter(p auth.Principal) func(HistoryMeta) bool {
	if !sessionToken(p) {
		return nil
	}
	s := m.minterOf(p) // sessiontoken.go
	fresh := s != nil && s.home.plan.guarded && s.home.plan.mode == HomeFresh
	return func(h HistoryMeta) bool { return s != nil && keepsHome(h.Home) == fresh }
}

// refuseOpen answers a terminal's dial that is refused with err: in words —
// as JSON, with the tile it is about, where the terminal is on several.
func refuseOpen(w http.ResponseWriter, err error, code int) {
	var about *TileRefusal
	if !errors.As(err, &about) {
		http.Error(w, err.Error(), code)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error(), "tile": about.Tile})
}

// refusedUnasked answers a terminal's dial that says its client asks which
// home first (?home=ask) where there is no answer yet: 409 {needsHome},
// before the upgrade — nothing is started (D255). → true: it answered.
func refusedUnasked(w http.ResponseWriter, r *http.Request, o *openOpts) bool {
	if o.homeAsk = r.URL.Query().Get("home") == "ask"; !o.homeAsk || !o.home.ask {
		return false
	}
	writeNeedsHome(w, &NeedsHomeError{Question: o.home.trust})
	return true
}

// realHome reports a session that has its person's real home under the
// rule (sandboxes on): its person's alone.
func (s *Session) realHome() bool {
	return s.home.plan.guarded && s.home.plan.mode == HomeOwn
}

// HomeRule answers, for a launcher or a status bar, the home a session p
// opens on tile — and on others beside it (several.go) — would get now
// (nil: this manager decides nothing).
func (m *Manager) HomeRule(p auth.Principal, tile string, others ...string) *SessionHome {
	pl := m.homePlanOn(p, tile, others, false)
	if pl.mode != "" && pl.refuse == "" {
		// where the home would be kept (D254): a refusal a session would
		// meet is said before the click — the vault sealed, a copy of an
		// encrypted home (enchome.go)
		o := openOpts{userID: p.UserID, homeKey: HomeKey(p), home: pl, pin: pinOf(p)}
		if err := m.decideHomeStore(&o); err != nil {
			pl.refuse = err.Error()
		}
		pl.enc = o.home.enc
	}
	return pl.view(m, false)
}

// homeBind is the bind of the session's home: the real one, or the tile's
// fresh home (homefresh.go; dir is then its layer) — kept in the person's
// encrypted volume when their home is encrypted (hometile.go). release is called once
// the session's sandbox is gone — or at once when it never starts. A fresh
// home that cannot be had is an error: there is no way from here to a bind
// of the real home for a session the rule gives a fresh one (D78).
func (m *Manager) homeBind(homeDir string, o openOpts) (b *sandbox.Bind, dir string, release func(), err error) {
	none := func() {}
	pl := o.home
	if pl.refuse != "" {
		return nil, "", none, errors.New(pl.refuse)
	}
	switch {
	case pl.mode == HomeFresh:
	case pl.mode == "" && m.SigninSource != nil:
		// a session nobody decided a home for, where the rule is wired: a
		// caller that skipped openOptsFor. Never the real home by default
		return nil, "", none, errors.New("no home was decided for this session (xbind's own fault): it is not started")
	case pl.enc.encrypted:
		// the person's encrypted home: a clone of its volume's overlay, at
		// the same path, through a lease (enchome.go). Never a host path
		b, release, err := m.encHomeBind(homeDir, o)
		if err != nil {
			return nil, "", none, err
		}
		return b, "", release, nil
	case m.Homes != nil && !pl.enc.decided:
		// sessions are judged by the store when one is wired: one that was
		// not (a caller that skipped prepare) never gets a home by default
		return nil, "", none, errors.New("where this session's home is kept was not decided (xbind's own fault): it is not started")
	default:
		return realHomeBind(m.Root, homeDir), "", none, nil // the person's real home: read-write
	}
	// where the tile's home is kept was decided with the session's (prepare:
	// decideHomeStore) — one the store was not asked about gets none
	if m.Homes != nil && !pl.enc.decided {
		return nil, "", none, errors.New("where this session's home is kept was not decided (xbind's own fault): it is not started")
	}
	// the tile as the plan saw it, still: one deleted and made again at its
	// path while this session was being opened is another tile, and never
	// gets the old one's home (nor an identity that can't be read now)
	if m.TileIdentity != nil {
		if now := m.TileIdentity(pl.src.Tile); now != pl.src.ID {
			return nil, "", none, fmt.Errorf("%s changed while this session was being opened (it is not the tile it was a moment ago), and your real home is not opened there: start it again", pl.src.Tile)
		}
	}
	if pl.enc.encrypted {
		// the person's home is encrypted: the tile's home is kept in their
		// volume, mounted through their hold (hometile.go) — never a
		// plaintext directory on the host
		b, dir, rel, err := m.encTileBind(homeDir, o)
		if err != nil {
			return nil, "", none, fmt.Errorf("this tile's own home for you could not be opened, and your real home is not opened on %s: %w", pl.src.Tile, err)
		}
		return b, dir, rel, nil
	}
	dir, home, rel, err := m.copies.acquire(m, o.homeKey, pl.src)
	if err != nil {
		return nil, "", none, fmt.Errorf("this tile's own home for you could not be prepared, and your real home is not opened on %s: %w", pl.src.Tile, err)
	}
	// the tile's fresh home, at the real home's path: nothing of the real
	// one is mounted in this session (the homes/ mask is under it). Named
	// from data/home-copies — xbind's own, masked in every sandbox — and
	// walked from there without following a link (D257): the layer and its
	// home/ are entries xbind made; a session writes inside home/, never
	// its entry
	fresh := sandbox.Beneath(m.freshHomesRoot(), home, homeDir, false)
	return &fresh, dir, rel, nil
}

// homeNote is what a session on the tile's fresh home says first: once per
// fresh home (and that a copy of the home from before is kept beside it,
// unused); every time when nobody asked them — the client couldn't.
func (m *Manager) homeNote(o openOpts) (lines []string, ok bool) {
	replaced := m.replacedNote(o) // a new encrypted home in place of the plaintext one: said once, in any session
	if o.home.mode != HomeFresh || o.launch == nil || o.launch.homeDir == "" {
		return replaced, len(replaced) > 0
	}
	tile := o.home.src.Tile
	before, first := m.copies.tell(o.launch.homeDir)
	left := m.leftNote(o) // the tile's home from before the home was encrypted was left out of its move: said once
	unasked := o.home.ask // no answer, and the client couldn't ask (one that could was refused: NeedsHomeError) — said every time until they answer
	if !first && !unasked && left == "" {
		return replaced, len(replaced) > 0
	}
	lines = append(replaced, "This session has a fresh home for "+tile+": nothing from your home is visible to this tile, and what you set up here stays here.")
	if left != "" {
		lines = append(lines, left)
	}
	if before {
		lines = append(lines, "The copy of your home an earlier xbin kept for "+tile+" is kept as it was and not used: it may hold copies of files of your real home that were changed there (keys, logins, history). Your sign-in settings list it, with Forget.")
	}
	if unasked {
		lines = append(lines, "xbin did not ask you which home to use here: "+o.home.why+". This client can't ask. To choose — a fresh home here, or your real home if you trust this tile — open "+tile+" in xbin on the web: its window asks before your next session there, and the home chip in its status bar changes it.")
	}
	if o.home.admin {
		// what is true for the credential that opened it: an admin's account,
		// the root token itself, or one that can't answer (a shell's token, an agent)
		const confined = "this session is confined like a member's: it sees the workspace read-only through the tiles you may read, cannot mount or open new namespaces, and is not given the host's network (asked for, it runs on the tile owner's network, or offline)."
		switch {
		case o.home.rootToken:
			lines = append(lines, "Until the root token trusts this tile, "+confined+" Its trust — the root token's own answer, in the tile's window — gives new sessions here the root token's real home and an unconfined sandbox.")
		case o.home.trust == nil && o.home.rootHome:
			lines = append(lines, "Until the root token trusts this tile, "+confined+" A session's own token can't trust a tile: the root token can, in the tile's window on the web — new sessions here then get its real home and an unconfined sandbox.")
		case o.home.trust == nil:
			lines = append(lines, "Until you trust this tile, "+confined+" A session's own token can't trust a tile: you can, in the tile's window on the web — new sessions here then get an admin's sandbox.")
		default:
			lines = append(lines, "Until you trust this tile, "+confined+" Trusting the tile gives new sessions here an admin's sandbox again.")
		}
	}
	if !unasked && o.home.trust != nil && o.home.trust.Allowed {
		lines = append(lines, "To use your real home here: trust this tile — the home chip in its window's status bar, on the web. More: "+HomeDocs)
	} else {
		lines = append(lines, "More: "+HomeDocs)
	}
	if len(o.others) > 0 { // each of its tiles keeps the real home out until it is trusted (homePlanOn)
		for i := range lines {
			lines[i] = strings.ReplaceAll(lines[i], "this tile", "its tiles")
		}
	}
	return lines, true
}

// replacedNote is what the first session on a person's new encrypted home
// says — the home that replaced their plaintext one (D262) — once.
func (m *Manager) replacedNote(o openOpts) []string {
	if m.Homes == nil || o.userID == "" || !o.home.enc.encrypted || !m.Homes.TellReplaced(o.userID) {
		return nil
	}
	return []string{
		"Your home is new, and encrypted: xbin keeps it encrypted on this host from now on. Nothing of your earlier home was carried over; it is kept, unencrypted, where it was, until an admin removes it.",
		"Not in this home: coding-agent logins that were kept in your home, SSH keys, git config, shell history. Your saved sign-ins are in the vault and still work. To get a file from your earlier home, ask an admin.",
	}
}

// homeNotice is the notice an agent session logs about its home: a
// notice's text, plus what a client's header shows.
type homeNotice struct {
	Text string       `json:"text"`
	Home *SessionHome `json:"home"`
}

// sayHome says the fresh home's note in a new session: a shell's first
// lines, an agent session's notice.
func (s *Session) sayHome(m *Manager, o openOpts) {
	lines, ok := m.homeNote(o)
	if !ok {
		return
	}
	s.home.told = true
	if s.kind == KindAgent {
		s.logEvent(m, agent.New(EvNotice, homeNotice{Text: strings.Join(lines, " "), Home: o.home.view(m, o.origin != "")}))
		return
	}
	for _, l := range lines {
		s.hub.Output([]byte(greyLine("[xbin] " + l)))
	}
}

// endForHome ends s, saying why in it first.
func (m *Manager) endForHome(s *Session, why string) {
	if s.agent != nil {
		s.logEvent(m, agent.New(EvNotice, noticeData{Text: why}))
		s.agent.note(why)
	} else {
		s.hub.Output([]byte("\r\n" + greyLine("[xbin] "+why)))
	}
	slog.Info("session ended: its home", "id", s.ID, "tile", m.tileOf(s), "kind", s.kind)
	s.kill()
}

// claimEnd claims s for ending for its home: false when a sweep already
// did.
func (s *Session) claimEnd() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.homeEnding {
		return false
	}
	s.homeEnding = true
	return true
}

// HomeSweep judges the running sessions that have their person's real home
// again — after people, their access, a tile's owner or the tiles
// themselves changed, a trust was revoked or went void, or trusting was
// switched off: one whose tile now needs the person's trust and has not
// got it is ended (the next one there starts on the tile's fresh home). It
// answers how many it ended. Sessions on a fresh home are left alone.
func (m *Manager) HomeSweep() int {
	// a session whose plan was made before this line and that registers
	// after the listing below is judged when it registers (registered)
	m.judged.Add(1)
	if !m.Isolate || m.SigninSource == nil {
		return 0
	}
	n := 0
	for _, s := range m.sorted() {
		if m.homeJudge(s) {
			n++
		}
	}
	return n
}

// homeJudge judges one running session that has its person's real home
// again, and ends it when its tile now needs the person's trust and has
// not got it. It reports whether it ended it.
func (m *Manager) homeJudge(s *Session) bool {
	if !s.realHome() {
		return false
	}
	user := s.home.plan.user
	srcs, gone := m.sourcesNow(s, user) // judged afresh, each of its tiles as the registry has it now
	why := ""
	switch i := slices.IndexFunc(srcs, func(src signins.Source) bool {
		return src.NeedsTrust() && !(m.Signins != nil && m.Signins.Trusts(user, src))
	}); {
	case gone != "":
		why = gone + " is no longer a registered tile, so this session — which had your real home — was ended."
	case i < 0:
		return false
	default:
		src := srcs[i]
		why = sourcePhrase(src) + " — and you haven't said you trust its source as it is now, so this session — which had your real home — was ended. A new one there has a fresh home for this tile, nothing of your real one."
	}
	if s.claimEnd() {
		m.endForHome(s, why)
		return true
	}
	return false
}

// registered is told a session is in the manager's list now. A sweep that
// ran while it was being opened — its home was decided, and its saved
// sign-in chosen, before; a VM takes a while to start — never saw it: when
// the generation moved since its plan, it is judged now, as that sweep
// would have judged it, for its home and for the sign-in it carries. And a
// session on a fresh home that is being forgotten (ForgetHomeCopy) ends:
// it goes once its sessions have.
//
// It reports whether the session was ended. An agent session is told
// BEFORE its driver starts (createAgent): the frame that carries a saved
// sign-in into the sandbox is not sent to a session this ends.
func (m *Manager) registered(s *Session) (ended bool) {
	if s.home.dir != "" && m.copies.forgetting(s.home.dir) {
		if s.claimEnd() {
			m.endForHome(s, "This tile's home was being forgotten while this session started, so it was ended. Start it again.")
		}
		return true
	}
	if s.home.plan.gen == m.judged.Load() {
		return false
	}
	return m.homeJudge(s) || m.signinJudgeLive(s) // signin.go: the sign-in it carries, by the rule as it stands
}

// historyHome is what a session's history entry records of its home: the
// tile's fresh home, or nothing.
func (s *Session) historyHome() string {
	if s.home.plan.guarded && s.home.plan.mode == HomeFresh {
		return HomeFresh
	}
	return ""
}

// keepsHome reports a history entry's (or a restarting session's) home
// that a resume or restart stays on: the tile's fresh home — or D245's
// copy, whose layer became it.
func keepsHome(mode string) bool { return mode == HomeFresh || mode == HomeCopy }

// homeRow is s's home for its row.
func (s *Session) homeRow(m *Manager) *SessionHome {
	return s.home.plan.view(m, s.origin != "")
}
