package term

// severaldelegate.go — a session on several tiles (several.go) that a
// person's workspace agent starts for them (delegate.go): always on their
// approval of exactly these tiles, never on their preference, and every
// rule such a start is held to on one tile is asked of each. What the agent
// may know of such a session, and do with it, is the delegate gate's
// (internal/server/delegateseveral.go).

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/delegation"
)

// delegateRestarts is the refusal of a workspace agent's own restart.
const delegateRestarts = "a workspace agent restarts no session: a session it started goes on with more tiles once its person approved them"

// delegateSet is why delegate p may not have a session of harness on set,
// authorised by d (nil: it may).
func (m *Manager) delegateSet(p auth.Principal, d *DelegateStart, set tileSet, harness string) error {
	switch {
	case set.several() && (d == nil || !d.Approved):
		return errors.New("a session on several tiles needs its person's approval: a workspace agent starts none on their preference")
	case d != nil && d.Approved && !slices.Equal(set.named(), d.Tiles):
		return errors.New("a workspace agent opens exactly the session its person approved, and that one had other tiles — ask again")
	}
	pol := delegation.PolicyOr(m.AgentPolicy)
	for _, t := range set.all() {
		if auth.HoldsDelegation(t) {
			return set.about(t, errors.New("a workspace agent starts no tile agent on a system component"))
		}
		if err := pol.SessionAllows(delegation.Subject{Holder: p.Agent, User: p.UserID, Tile: t, Model: p.AgentModel}, harness); err != nil {
			return set.about(t, err)
		}
	}
	return nil
}

// effectiveSet is the tiles a delegate's start on tile that names tiles
// would have (DelegateEffective), or the refusal of one of them.
func (m *Manager) effectiveSet(p auth.Principal, tile string, named []string) (tileSet, error) {
	set, err := m.openSet(p, tile, named, nil)
	if err != nil {
		return set, err
	}
	for _, t := range set.others {
		if auth.HoldsDelegation(t) {
			return set, set.about(t, errors.New("a workspace agent starts no tile agent on a system component"))
		}
	}
	return set, nil
}

// resumesOn reports whether a past session may be resumed on set by a
// workspace agent: on the tiles it had that are still there, or on more of
// them; one on a single tile on that one alone.
func (m *Manager) resumesOn(meta HistoryMeta, set tileSet) bool {
	if len(meta.Tiles) == 0 {
		return !set.several()
	}
	there, _ := m.tilesThere(meta.Tiles)
	return !slices.ContainsFunc(there, func(t string) bool { return !set.has(t) })
}

// trustOn is the one question a saved sign-in of p's asks before it goes
// into a session on tiles: that they trust each whose source isn't only
// theirs (SigninTrust.Tiles). nil where one of them keeps it out for
// another reason.
func (m *Manager) trustOn(p auth.Principal, tiles []string, forced bool) *SigninTrust {
	var asks []*SigninTrust
	for _, t := range tiles {
		switch why, need := m.signinJudgeOn(p, t, forced, false); {
		case why == "":
		case need == nil || !need.Allowed:
			return nil
		default:
			asks = append(asks, need)
		}
	}
	if len(asks) == 0 {
		return nil
	}
	q := *asks[0]
	q.Tiles = asks
	return &q
}

// ContinueAgent continues live session id, one p's workspace agent started
// on several tiles, on more of them, as p approved it (d): the session is
// restarted with them (RestartAgentWith) and handed prompt. resumed: it has
// its conversation; not, where its home had to change (a tile somebody else
// can change, which p didn't trust): it is told what was said, before prompt
// (restarttalk.go).
func (m *Manager) ContinueAgent(ctx context.Context, p auth.Principal, id, prompt string, d *DelegateStart) (info SessionInfo, resumed bool, res QueueResult, code int, err error) {
	s, _, err := m.agentOf(id)
	if err != nil {
		return SessionInfo{}, false, QueueResult{}, 404, err
	}
	if !s.several() || s.origin != p.Agent {
		return SessionInfo{}, false, QueueResult{}, 403, fmt.Errorf("%w: a workspace agent gives more tiles only to a session it started on several", ErrForbidden)
	}
	s.mu.Lock()
	r := AgentRestart{Net: s.Net, GPU: s.gpu, API: s.api, Tiles: d.Tiles, Delegate: d}
	s.mu.Unlock()
	if info, resumed, code, err = m.restartAgent(p, id, r, true); err != nil {
		return info, false, QueueResult{}, code, err
	}
	info, res, code, err = m.brief(ctx, info, prompt, code)
	return info, resumed, res, code, err
}
