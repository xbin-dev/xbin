package term

import (
	"github.com/xbin-dev/xbin/internal/auth"
)

// laterHooks are Manager's hooks beside the ones it lists itself. Each is
// set before the manager is used; nil: as its comment says.
type laterHooks struct {
	// TermNetOwned is TermNet for a tile that owner has or will have, one a
	// plan is to make (startnet.go); nil: nothing is known of those.
	TermNetOwned func(p auth.Principal, component, owner string) TermNet
	// OnEndedBy: somebody else than its person ended a session (endedby.go);
	// nil: only the session says it.
	OnEndedBy func(EndedBy)
}
