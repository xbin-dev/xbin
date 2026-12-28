package term

// signinbind.go — a sign-in for ONE session, by its person's act on that
// session's own sign-in card (D267, amending D230; docs/agent-signins.md).
//
// A session the person's workspace agent started has a saved sign-in only
// where they ticked it on the start's approval: the agent steers it and
// reads what it prints. So a sign-in the person saved on that session's own
// card was never used there: the card restarted it "to use your saved
// sign-in", signinRestart gave it exactly what it carried — none — and the
// CLI came back signed out, the card again: a loop. The person's own act on
// that card, in xbin's chrome, is the tick for that session: the restart
// names the sign-in (POST /term/sessions/{id}/restart {signin}), and only
// the person themselves can — never their workspace agent, a session's or
// a tile's token, view-as, the root token (signinPerson). It is judged by
// the rule every session is (signinJudge: the switch, sandboxes, the
// connector, a tile that needs their trust — the card asks that first), is
// refused before the session ends when it can't go in, and a later restart
// keeps it (the session carried it). The session's row, which the agent
// reads, names it no more than a ticked start's (signinPlanFor).
//
// And the CLI's own sign-in ("Sign in on this tile only") runs in a shell
// of its own (purpose.go) — or, "Use a terminal instead", in an ordinary
// shell tab — whose login lands in $HOME. It must be the home the agent
// session it is for mounts — which a restart keeps (home.go) — not one
// judged anew for the shell (signinShellFor).

import (
	"errors"
	"fmt"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
)

// signinChoice answers whether p may name saved sign-in use for a restart
// of their session of prov on tile — refused before the session ends (the
// int is the HTTP status).
func (m *Manager) signinChoice(p auth.Principal, tile string, prov agent.Provider, use string, others ...string) (int, error) {
	if m.Signins == nil {
		return 501, errors.New("this xbind keeps no saved sign-ins")
	}
	if !SigninOwnAct(p) {
		return 403, errSwitchWho
	}
	sg, err := m.Signins.Peek(p.UserID, prov.ID, use)
	switch {
	case err != nil:
		return 409, err
	case sg == nil:
		return 404, errors.New("signin: you have no such saved sign-in for " + prov.Name + " (GET /api/xbin/agent/signins lists them)")
	case sg.Expired(time.Now()):
		return 409, fmt.Errorf("your saved sign-in %s expired on %s — sign in again", sg.Name, time.UnixMilli(sg.ExpiresAt).UTC().Format("2006-01-02"))
	case sg.RefusedAt != 0: // (D361: what the switch's menu shows as refused, not to be chosen)
		return 409, fmt.Errorf("%s refused your saved sign-in %s when a session last used it — sign in again", prov.Name, sg.Name)
	}
	if why, _ := m.SigninRule(p, tile, prov, others...); why != "" {
		return 409, errors.New("your saved sign-in " + sg.Name + " can't go into this session: " + why)
	}
	return 0, nil
}

// signinShellFor gives a shell that runs a coding agent's own sign-in for
// an agent session — the guided sign-in's (purpose signin), or the
// ordinary one the card's "Use a terminal instead" opens to run the CLI's
// login — the home that session mounts (forID: /ws/term?for=). The
// session is read here — the caller's own agent session on the same tile
// — and the home is never one a client names; only ever the narrower: a
// session that stays on the tile's fresh home (keep) gives the shell that
// home, while one on the person's real home leaves the shell to the rule,
// which may give it the fresh home (that session is ended by the sweep
// then).
func (m *Manager) signinShellFor(p auth.Principal, o *openOpts, tile, forID string) (int, error) {
	m.mu.Lock()
	s := m.sessions[forID]
	m.mu.Unlock()
	if s == nil || s.kind != KindAgent || s.homeKey != HomeKey(p) || s.several() && m.severalBar(s, p) != "" {
		return 404, errors.New("for: no agent session of yours with that id")
	}
	if m.tileOf(s) != tile {
		return 400, errors.New("for: that agent session is on another tile")
	}
	if s.home.plan.guarded && keepsHome(s.home.plan.mode) && !keepsHome(o.home.mode) {
		m.setHome(p, o, m.homePlanFor(p, tile, true)) // its fresh home, as its restart keeps it
	}
	return 0, nil
}
