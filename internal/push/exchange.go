package push

import (
	"crypto/hpke"
	"slices"

	"github.com/xbin-dev/xbin/internal/auth"
)

// The secret a registration's pushes are sealed with beside the device's
// X25519 key (native/spec/push.md §1.1): the relay and Apple see every
// envelope and could keep them until X25519 is broken. It comes of one
// hybrid exchange, ML-KEM-768 and X25519, that the phone asks for with its
// registration and again about once a week.

// Secret is one: ID names it between phone and workspace and tells nothing
// of Key.
type Secret struct {
	ID  string `json:"id"`  // 12 bytes, base64url
	Key string `json:"key"` // 32 bytes, base64url
}

// secretInfo is the exchange's HPKE info.
const secretInfo = "xbin-push-v2"

// exchange is the workspace's half: HPKE (RFC 9180) in base mode to a key
// the phone made for this alone, with X-Wing as the KEM (MLKEM768-X25519 of
// draft-ietf-hpke-pq), which is what combines ML-KEM-768 and X25519. The
// secret and its id are the context's exports (§5.3); nothing is encrypted
// with it. enc is for the phone.
func exchange(phonePublic string) (enc string, s *Secret, err error) {
	raw, err := auth.DecodeB64URL(phonePublic)
	if err != nil {
		return "", nil, err
	}
	pub, err := hpke.MLKEM768X25519().NewPublicKey(raw)
	if err != nil {
		return "", nil, err
	}
	e, ctx, err := hpke.NewSender(pub, hpke.HKDFSHA256(), hpke.AES256GCM(), []byte(secretInfo))
	if err != nil {
		return "", nil, err
	}
	key, err := ctx.Export("secret", 32)
	if err != nil {
		return "", nil, err
	}
	id, err := ctx.Export("id", 12)
	if err != nil {
		return "", nil, err
	}
	return b64.EncodeToString(e), &Secret{ID: b64.EncodeToString(id), Key: b64.EncodeToString(key)}, nil
}

// secret is what d's pushes are sealed with beside its X25519 key (nil: none).
func (d *Device) secret() []byte {
	if d.Secret == nil {
		return nil
	}
	b, err := b64.DecodeString(d.Secret.Key)
	if err != nil || len(b) != 32 {
		return nil // (every app opens one sealed without)
	}
	return b
}

// holds takes the phone's word for which secrets it has, by id: the one made
// last is used from when the phone has it, and the one in use stays while the
// phone has it. A phone that names the one before it and not the one in use
// gets the one before it again: it came back from a backup, or this look was
// sent before it had the new one and came late (the app looks from several
// places at once), and it must be none the worse for that. Else there is
// none — the phone was restored from further back, or runs an app from
// before secrets, which names none. Reports whether that changed anything.
func (d *Device) holds(ids []string) bool {
	has := func(s *Secret) bool { return s != nil && slices.Contains(ids, s.ID) }
	switch {
	case has(d.NextSecret):
		d.PrevSecret, d.Secret, d.NextSecret = d.Secret, d.NextSecret, nil
	case d.Secret == nil || has(d.Secret):
		return false
	case has(d.PrevSecret):
		d.Secret, d.PrevSecret = d.PrevSecret, d.Secret
	default:
		d.Secret, d.PrevSecret = nil, nil
	}
	return true
}

// of reports whether p's login is the one d's registration hangs on: the
// enrolled device's own session, or the login that registered it.
func (d *Device) of(p auth.Principal) bool {
	if p.Via == "device" {
		return d.Session == "" && d.DeviceID == p.DeviceID
	}
	return d.Session != "" && d.Session == p.Gen
}

// phoneHolds applies holds to what p's login registered for user, and
// returns the registrations it changed.
func (s *store) phoneHolds(user string, p auth.Principal, ids []string) (changed []Device) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.st.Devices {
		if d.User == user && d.of(p) && d.holds(ids) {
			changed = append(changed, d.clone())
		}
	}
	if len(changed) > 0 {
		_ = s.saveLocked()
	}
	return changed
}
