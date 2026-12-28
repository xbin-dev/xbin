package boot

import "github.com/xbin-dev/xbin/internal/agentprefs"

// agentPrefs is the people's agent preferences store (D229): a person's
// "my workspace agent may start sessions" is theirs only while the account
// is the one that set it (its creation stamp).
func (st *State) agentPrefs() *agentprefs.Store {
	ap := agentprefs.New(st.WS)
	if us := st.Users; us != nil {
		ap.Person = us.ActiveSince
	}
	return ap
}
