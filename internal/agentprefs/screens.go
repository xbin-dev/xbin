package agentprefs

// screens.go — "Let my agent see and arrange my screens" (D362):
// Prefs.Screens. On (the default), a person's workspace agent reads their
// own screens in /delegate/map and may propose lines that make and arrange
// them; off, their own screens are left out of the map (which says so) and
// such a line is refused when it is proposed. The workspace's shared
// screens — an org's, the default — are not the person's to hide.

// ScreensAllowed reports whether userID's agent may see and arrange their
// own screens: yes unless they turned it off (a nil store, an unknown
// person and a file that can't be read are yes — the default).
func (s *Store) ScreensAllowed(userID string) bool {
	if s == nil || userID == "" {
		return true
	}
	n := s.Get(userID).Screens
	return n == nil || *n
}
