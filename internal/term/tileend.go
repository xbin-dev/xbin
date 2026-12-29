package term

// tileend.go — what a session on several tiles says when it is ended for
// the sake of one of them. A session on one tile says nothing: its window
// goes, or changes, with its tile, in front of whoever sits at it. One on
// several has its window at its first tile, where nothing happened.

import (
	"log/slog"

	"github.com/xbin-dev/xbin/internal/agent"
)

// TileEnd is why the sessions on a tile are ended.
type TileEnd string

const (
	TileDeleted  TileEnd = "was deleted"
	TileSwitched TileEnd = "changed how it keeps people's data"
	TileDataGone TileEnd = "had your data in it deleted"
	TileReplaced TileEnd = "is being restored from its backup, or put away in one"
)

// tellEnd says in s, a session on several tiles that is about to be ended,
// that it is for tile's sake, and whether its conversation goes on without
// it.
func (m *Manager) tellEnd(s *Session, tile string, end TileEnd) {
	if !s.several() || end == "" {
		return
	}
	why := tile + " " + string(end) + ", so this session was ended."
	if more := s.afterEnd(tile, end); more != "" {
		why += " " + more
	}
	m.sayEnd(s, why)
	slog.Info("session ended: one of its tiles", "id", s.ID, "tile", tile, "kind", s.kind, "why", string(end))
}

// sayEnd logs why s, a session on several tiles, is ended, before it is.
func (m *Manager) sayEnd(s *Session, why string) {
	switch {
	case !s.several():
	case s.agent != nil:
		s.logEvent(m, agent.New(EvNotice, noticeData{Text: why}))
		s.agent.note(why)
	default:
		s.hub.Output([]byte("\r\n" + greyLine("[xbin] "+why)))
	}
}

// afterEnd is what its person can do now that s was ended for tile's sake:
// "" where nothing is certain.
func (s *Session) afterEnd(tile string, end TileEnd) string {
	first := s.onTileOrCwd() == tile
	if s.agent == nil {
		switch {
		case end == TileDeleted && first:
			return ""
		case end == TileDeleted:
			return "Start it again without that tile."
		}
		return "Start it again."
	}
	s.agent.mu.Lock()
	kept := s.agent.turn > 0 && s.agent.loadable && s.agent.acpID != ""
	s.agent.mu.Unlock()
	if !kept || s.parentID() != "" { // no past session to resume; a sub-agent's is its parent's to start again
		return ""
	}
	switch end {
	case TileDeleted:
		switch {
		case first:
			return "It started in that tile, so it can't be resumed."
		case s.partKey() != "" && !s.partKeyWithout(tile): // its conversation is that partition's (resumeHere)
			return ""
		}
		return "Resume goes on without it."
	case TileReplaced:
		return "Resume it when that is done."
	}
	if s.partKey() != "" { // (wipeSeveral)
		return "Its conversation was deleted with that data."
	}
	return "Resume opens it again."
}

// partKeyWithout reports whether s's transcript is kept with a partition of
// a tile of its other than tile.
func (s *Session) partKeyWithout(tile string) bool {
	for _, t := range s.set().all() {
		if t != tile && s.partOn(t).key != "" {
			return true
		}
	}
	return false
}
