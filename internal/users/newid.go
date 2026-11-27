package users

import (
	"fmt"

	"github.com/xbin-dev/xbin/internal/util"
)

// reservedNewUserIDs may not name a NEW account, though one that already
// exists keeps working: "root" is the owner token's (and --no-auth's) user
// in the prefs store (internal/prefsfile Root), so a person "root" would
// read and rewrite the owner token's prefs and appearance. SSO's root@…
// becomes root-2. (Not in validID: sets and orgs named root are fine.)
var reservedNewUserIDs = map[string]bool{"root": true}

// NewIDRefusal says why id may not name a new account ("" it may): a
// reserved name, or one whose storage name (util.CompKey — the first 24
// bytes and a 32-bit hash: data/prefs/<key>/, data/agent-prefs/<key>.json)
// is an existing account's, which a grinding admin or user manager could
// otherwise pick to read that person's preferences.
func (s *Store) NewIDRefusal(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.newIDRefusalLocked(normalizeID(id))
}

func (s *Store) newIDRefusalLocked(id string) string {
	if reservedNewUserIDs[id] {
		return fmt.Sprintf("id %q is reserved for new accounts (it names the owner token's preferences)", id)
	}
	key := util.CompKey(id)
	for other := range s.byID {
		if other != id && util.CompKey(other) == key {
			return fmt.Sprintf("id %q would share its storage name %s with an existing account — pick another id", id, key)
		}
	}
	return ""
}
