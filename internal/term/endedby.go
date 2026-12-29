package term

// endedby.go — a session that somebody else than its person ends: an
// admin's Stop in the console or in a tile's Runtime. Its last words say who
// did that, where they would say that the agent's process ended, as after a
// crash; and its person hears of it where they aren't looking (OnEndedBy:
// their inbox, push.SessionEnded).

import (
	"cmp"
	"encoding/json"
	"log/slog"
	"sync/atomic"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
)

// EndedBy is such an end.
type EndedBy struct {
	User    string // the session's person (their home key)
	ID      string
	Kind    string   // KindAgent, or a terminal's
	Tile    string   // its first
	Others  []string // …and the ones beside it
	Name    string   // the session's own, "" none
	Why     string   // who ended it, in a sentence
	Watched bool     // a terminal with a client on it (whether an agent session is watched the server knows)
}

// KillBy is Kill for p, who may end the session (MayKill, or an admin's
// rights): it says so in it where it is somebody else's, which only an admin
// ends.
func (m *Manager) KillBy(id string, p auth.Principal) bool {
	m.mu.Lock()
	s := m.sessions[id]
	m.mu.Unlock()
	if s == nil {
		return false
	}
	if s.homeKey != HomeKey(p) && (s.agent == nil || s.agent.ends.said.CompareAndSwap(false, true)) {
		why := enderName(p) + " ended this session."
		set := m.setOf(s)
		s.mu.Lock()
		name := s.name
		s.mu.Unlock()
		e := EndedBy{User: s.homeKey, ID: s.ID, Kind: s.kind, Tile: set.first, Others: set.others, Name: name, Why: why, Watched: s.agent == nil && s.hub.Clients() > 0}
		if s.agent != nil {
			s.agent.endsWith(why)
		} else {
			s.hub.Output([]byte("\r\n" + greyLine("[xbin] "+why)))
		}
		slog.Info("session ended by somebody else than its person", "id", s.ID, "tile", e.Tile, "kind", s.kind, "by", cmp.Or(p.UserID, p.Component, "the root token"))
		if m.OnEndedBy != nil {
			m.OnEndedBy(e)
		}
	}
	s.endedByHand() // nothing takes its place, also where it is being opened again (restartmove.go)
	s.kill()
	return true
}

// enderName is who p is, as somebody else's session says it.
func enderName(p auth.Principal) string {
	switch {
	case p.UserID == "" && p.Component != "": // a tile that holds an admin's rights
		return p.Component
	case p.UserID == "":
		return "An admin"
	case p.User != nil && p.User.Name != "":
		return p.User.Name + ", an admin,"
	}
	return p.UserID + ", an admin," // (the console's own page is her, behind its frame's credential)
}

// endWords is what an agent session's last status says of its end.
type endWords struct {
	said  atomic.Bool // that somebody else ended it: once
	why   string      // under the agentState's mu
	meant bool        // it was ended, it didn't end by itself (endedByHand); under it, too
}

// endsWith has the session's last status say why instead of what the driver
// says of any end.
func (st *agentState) endsWith(why string) {
	st.mu.Lock()
	st.ends.why = why
	st.mu.Unlock()
}

// lastWords is e, or, for the status that says that the session is over, the
// one that says why where endsWith was told it, and that it is over alone
// where somebody ended it: "the agent process ended" is what a crash says.
func (st *agentState) lastWords(e agent.Event) agent.Event {
	if e.Type != agent.EvStatus {
		return e
	}
	st.mu.Lock()
	why, meant := st.ends.why, st.ends.meant
	st.mu.Unlock()
	var d struct{ Status string }
	if why == "" && !meant || json.Unmarshal(e.Data, &d) != nil || d.Status != agent.StatusExited {
		return e
	}
	last := map[string]any{"status": agent.StatusExited}
	if why != "" {
		last["why"] = why
	}
	return agent.New(agent.EvStatus, last)
}
