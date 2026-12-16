package agentprefs

// keep.go — whether a person's agent sessions' model requests through the
// workspace's LLM connector are kept for their Diagnose context (D354):
// Prefs.KeepRequests. On by default (unconfirmed by the owner); the
// workspace's own switch (the connector's sessions.keep) can turn it off
// for everyone, this one only for its person.

// KeepRequests reports whether userID's sessions keep their model
// requests: yes unless they turned it off (a nil store, an unknown person
// and a file that can't be read are yes — the default).
func (s *Store) KeepRequests(userID string) bool {
	if s == nil || userID == "" {
		return true
	}
	k := s.Get(userID).KeepRequests
	return k == nil || *k
}
