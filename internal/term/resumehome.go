package term

// resumehome.go — whether a resume can find what it reopens (D271). A
// coding agent keeps its own copy of a conversation in its home — Claude
// Code under ~/.claude/projects, Codex under ~/.codex/sessions — and its
// session/load reads it there. xbind's history (history.go) is xbind's own
// record of the conversation, which the CLI never reads. So a resume works
// only on the home the session ran on: each history entry records where
// that home was kept (HistoryMeta.HomeKept — the plaintext home, or which
// encrypted volume; with Home, the person's own or the tile's fresh one),
// and a resume is judged against the home a session would get now. Where
// they differ the resume is refused with why, before anything starts —
// the person's plaintext home replaced by a new, encrypted one (D262:
// nothing of it is carried over), the encrypted one not in use while the
// operator's switch is off, a tile the person no longer trusts (a session
// there gets the tile's fresh home). An entry saved before the record (an
// xbind before D271) is judged by when its session began against when the
// person's home was replaced; what can't be told is not refused — the
// coding agent then says what it finds.

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
)

// The ways a history entry records the home it ran on (HomeKept).
const (
	homeKeptPlain = "plain"      // the person's plaintext home (homes/<user>, or its tile homes under data/home-copies)
	homeKeptEnc   = "encrypted:" // + the account instance its volume is keyed by
	homeKeptNew   = "new"        // (now only) a session opened now makes a new, empty encrypted home
)

// ErrResumeGone: a resume that would not find the coding agent's own copy
// of the conversation (ResumeGone says why) — refused before anything
// starts (409).
var ErrResumeGone = errors.New("this session can't be resumed")

// resumeGoneErr is the refusal, with why.
func resumeGoneErr(why string) error { return fmt.Errorf("%w: %s", ErrResumeGone, why) }

// homeKept is where s's home was kept, for its history entry: "plain",
// "encrypted:<instance>", or "" when no store decided it (no store wired).
func (s *Session) homeKept() string {
	switch {
	case !s.home.plan.enc.decided:
		return ""
	case s.home.enc != nil:
		return homeKeptEnc + s.home.enc.account.Instance
	case s.home.plan.enc.encrypted:
		return "" // (judged encrypted, and no lease to say which volume)
	}
	return homeKeptPlain
}

// homeNow is where p's home is kept for a session opened now.
type homeNow struct {
	kept     string // homeKeptPlain, homeKeptEnc+instance, homeKeptNew, or "" (can't tell)
	replaces bool   // (new) it takes the place of the plaintext home
	since    int64  // when the encrypted volume replaced the plaintext home (Unix ms; 0: it didn't, or unknown)
	reverted bool   // the plaintext previous home, in use again while the switch is off
}

func (m *Manager) homeNowOf(p auth.Principal) homeNow {
	if m.Homes == nil {
		return homeNow{}
	}
	if p.UserID == "" { // the root token's homes/owner: never encrypted
		return homeNow{kept: homeKeptPlain}
	}
	h, err := m.Homes.LookAs(p.UserID, pinOf(p))
	switch {
	case err != nil: // (a refusal: the open says it itself)
		return homeNow{}
	case h.Encrypted && h.New:
		return homeNow{kept: homeKeptNew, replaces: h.Replaces}
	case h.Encrypted:
		return homeNow{kept: homeKeptEnc + h.Account.Instance, since: h.PreviousSince}
	}
	return homeNow{kept: homeKeptPlain, reverted: h.Reverted, since: h.PreviousSince}
}

// ResumeGone says why resuming past session meta for p now would not find
// its coding agent's own copy of the conversation — "" when it would, when
// the entry can't be reopened at all (loadable false says that), or when
// xbind can't tell. In the person's words, and their workspace agent's:
// what happened to the home, what is kept, what to do instead.
func (m *Manager) ResumeGone(p auth.Principal, meta HistoryMeta) string {
	return m.ResumeJudge(p)(meta)
}

// ResumeJudge is ResumeGone for several of p's entries (a listing): where
// the home is kept is looked up once, the home rule once per tile.
func (m *Manager) ResumeJudge(p auth.Principal) func(HistoryMeta) string {
	held := m.homeHeldJudge(p)
	return func(meta HistoryMeta) string {
		h, ok := held(meta)
		if !ok {
			return ""
		}
		lost := h.name + " keeps its own copy of the conversation in the home the session ran on, and only resumes from it there: "
		kept := ". xbin's own record of the conversation is kept (its transcript, in Recent sessions): start a new session, with a brief that carries what matters from it."
		if h.moved != "" {
			return lost + h.moved + kept
		}
		return lost + "it ran on your own home, and a session on " + h.tile + " gets the tile's own fresh home now (" + h.fresh + ")" + kept
	}
}

// homeHeld is why the home a past session ran on can't be had now: moved
// (the person's home is another one now: why, and whether it is their
// encrypted one kept while encrypting homes is switched off), or fresh (a
// session on tile gets the tile's fresh home: why), with its coding
// agent's name. A resume and a read of what the session kept there (its
// trace and the analyses kept of it) are refused alike; each says it in
// its own words (ResumeJudge, TraceHeld).
type homeHeld struct {
	name, moved, tile, fresh string
	reverted                 bool
}

// homeHeldJudge judges several of p's entries: where the home is kept is
// looked up once, the home rule once per tile. ok false: nothing is held.
func (m *Manager) homeHeldJudge(p auth.Principal) func(HistoryMeta) (homeHeld, bool) {
	var now *homeNow
	fresh := map[string]string{} // tile → why a new session there gets the tile's fresh home ("": it doesn't)
	return func(meta HistoryMeta) (homeHeld, bool) {
		if !meta.Loadable || meta.ACPSessionID == "" {
			return homeHeld{}, false
		}
		if now == nil {
			n := m.homeNowOf(p)
			now = &n
		}
		h := homeHeld{name: "Its coding agent"}
		if prov, ok := agent.Lookup(meta.Provider); ok {
			h.name = prov.Name
		}
		if why := resumeHomeMoved(meta, *now); why != "" {
			h.moved, h.reverted = why, now.reverted
			return h, true
		}
		if keepsHome(meta.Home) {
			return homeHeld{}, false // a resume stays on the tile's fresh home it ran on (OpenAgentWith)
		}
		tile, bad := m.sessionTile(meta.Cwd)
		if bad != "" || tile == "" {
			return homeHeld{}, false
		}
		there, _ := m.tilesThere(meta.Tiles) // of a session on several: each has to let the home in
		others := slices.DeleteFunc(there, func(t string) bool { return t == tile })
		key := strings.Join(append([]string{tile}, others...), "\x00")
		why, seen := fresh[key]
		if !seen {
			if pl := m.homePlanOn(p, tile, others, false); pl.guarded && pl.mode == HomeFresh {
				why = pl.why
			}
			fresh[key] = why
		}
		if why == "" {
			return homeHeld{}, false
		}
		h.tile, h.fresh = tile, why
		return h, true
	}
}

func resumeHomeMoved(meta HistoryMeta, now homeNow) string {
	const replaced = "it ran on your unencrypted home, which "
	day := func(ms int64) string { return time.UnixMilli(ms).UTC().Format("2006-01-02") }
	switch ran := meta.HomeKept; {
	case now.kept == "":
		return ""
	case now.kept == homeKeptNew && now.replaces:
		return replaced + "your next session replaces with a new, empty, encrypted home — nothing of it is carried over (the old one is kept on the host, where no session opens it)"
	case now.kept == homeKeptNew:
		return "your home here is still to be made, so it isn't the one the session ran on"
	case ran == now.kept:
		return ""
	case ran == homeKeptPlain && now.since > 0:
		return replaced + "a new, encrypted home replaced on " + day(now.since) + " — nothing of it was carried over (the old one is kept on the host, where no session opens it)"
	case ran == homeKeptPlain:
		return replaced + "a new, encrypted home replaced — nothing of it was carried over"
	case ran != "" && now.reverted:
		return "it ran on your encrypted home, which no session opens while encrypting homes is switched off on this host (it is kept, untouched, until it is switched on again)"
	case ran != "":
		return "it ran on an earlier home of yours, not the one a session gets now"
	}
	// an entry from before the record: by when its session began
	created, err := time.Parse(time.RFC3339, meta.Created)
	if err == nil && now.since > 0 && !now.reverted && created.UnixMilli() < now.since {
		return replaced + "a new, encrypted home replaced on " + day(now.since) + " — nothing of it was carried over (the old one is kept on the host, where no session opens it)"
	}
	return ""
}
