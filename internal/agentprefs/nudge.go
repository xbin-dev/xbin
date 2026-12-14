package agentprefs

// nudge.go — whether a person's workspace agent may send a tile agent it
// started on after a failure with xbind's own preset words, without asking
// them (D334): Prefs.Nudge. The preset is xbind's (server/delegatenudge.go:
// "resume", "report" — nothing of the agent's goes with it), so the
// approval a message to such a tile agent needs has nothing to guard; the
// person may still say no, here, and xbind then refuses every preset.

// NudgeAllowed reports whether userID's agent may send its tile agents
// xbind's presets: yes unless they turned it off (a nil store, an unknown
// person and a file that can't be read are yes — the default).
func (s *Store) NudgeAllowed(userID string) bool {
	if s == nil || userID == "" {
		return true
	}
	n := s.Get(userID).Nudge
	return n == nil || *n
}
