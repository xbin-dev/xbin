// Package push delivers notifications from xbind to the xbin app through
// the push relay (plans/native.md §14): device registrations (a relay
// handle, the device's X25519 public key and the secret made with it, per
// user × device), end-to-end sealing, an asynchronous sender with retries, rate limits, per-user tile
// mutes, and the sources — POST /api/xbin/notify from tile backends and the
// ACP agent session events. Wire formats: native/spec/push.md; the relay:
// relay/README.md.
package push

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
)

// Payload is what a notification says. It is sealed to the device's key;
// only the app's Notification Service Extension reads it.
type Payload struct {
	V          int    `json:"v"`          // 1
	WS         string `json:"ws"`         // this workspace's push id (GET /devices/push → workspace)
	Kind       string `json:"kind"`       // agent.permission | agent.question | agent.turn | tile[.<kind>] | test
	Title      string `json:"title"`      // plain text
	Body       string `json:"body"`       // plain text
	Link       string `json:"link"`       // workspace-relative: c/<tile>/…, agent/<session>, "" = none
	CollapseID string `json:"collapseId"` // notifications sharing one replace each other ("" = none)
	// Agent is a workspace agent notification's own data (agent.* kinds,
	// D241; native/spec/push.md §2): the request or set it is about, the
	// person's count, what to take back. Sealed with the rest.
	Agent RawJSON `json:"agent,omitempty"`
	// The notification's inbox row (D347, docs/protocol/notifications.md),
	// for an app that uses them; absent where xbind keeps no inbox. An
	// older app ignores them: every field above keeps its bytes.
	ID    string        `json:"id,omitempty"`    // the row (POST /notifications/{id}/read)
	Level string        `json:"level,omitempty"` // quiet | normal | important
	Group *PayloadGroup `json:"group,omitempty"` // the place inside the source: the phone's thread
	Badge *int          `json:"badge,omitempty"` // the person's inbox count in this workspace (counts.badge)
	// Count is the send it is (Row.Count): what a press of a button and a
	// dismissal told late name. With ID.
	Count int `json:"count,omitempty"`
	// Actions are the row's buttons (D423: Row.Actions, without what they do).
	Actions RawJSON `json:"actions,omitempty"`
	// Whose picture it is, the link the extension fetches it by (a token:
	// GET /push/picture/{token}) and the tile's icon, a small PNG in base64
	// (D438; native/spec/push.md §2.4).
	Person  *PayloadPerson `json:"person,omitempty"`
	Picture string         `json:"picture,omitempty"`
	Icon    string         `json:"icon,omitempty"`
	// Inbox is an inbox.clear's own data (inboxclear.go): the rows handled
	// elsewhere.
	Inbox *PayloadInbox `json:"inbox,omitempty"`
}

// PayloadGroup is a row's group as the payload carries it.
type PayloadGroup struct {
	Key   string `json:"key"`
	Title string `json:"title,omitempty"`
}

// PayloadPerson is who a notification's picture shows.
type PayloadPerson struct {
	Name string `json:"name"`
}

// RawJSON is a JSON value kept as its text (comparable, unlike
// json.RawMessage).
type RawJSON string

func (r RawJSON) MarshalJSON() ([]byte, error) {
	if r == "" {
		return []byte("null"), nil
	}
	return []byte(r), nil
}

func (r *RawJSON) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		*r = ""
		return nil
	}
	if !json.Valid(b) {
		return errors.New("not JSON")
	}
	*r = RawJSON(b)
	return nil
}

// Envelope is a sealed Payload: base64url (no padding) of the ephemeral
// public key, the nonce and ciphertext||tag.
type Envelope struct {
	V   int    `json:"v"`
	EPK string `json:"epk"`
	N   string `json:"n"`
	CT  string `json:"ct"`
}

// The two ways an envelope's key is made (kdf); the info binds it to its
// way. The envelope's v is 1 for both: the relay takes no other, and which
// it is shows in what opens it.
const (
	hkdfInfo       = "xbin-push-v1" // the X25519 agreement alone: apps from before the secret
	hkdfInfoSecret = "xbin-push-v2" // the registration's secret (exchange.go) before it
)

var b64 = base64.RawURLEncoding

// Seal encrypts plaintext (the payload's UTF-8 JSON) to a device: an
// ephemeral X25519 key pair, shared = X25519(ephemeral, recipient), the key
// by kdf from it and the registration's secret (nil: it has none),
// AES-256-GCM with a random 12-byte nonce and no associated data.
func Seal(recipientPublic, secret, plaintext []byte) (Envelope, error) {
	eph, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return Envelope{}, err
	}
	nonce := make([]byte, 12)
	if _, err := rand.Read(nonce); err != nil {
		return Envelope{}, err
	}
	return seal(eph, nonce, recipientPublic, secret, plaintext)
}

// seal is Seal with the randomness supplied (the test vectors).
func seal(eph *ecdh.PrivateKey, nonce, recipientPublic, secret, plaintext []byte) (Envelope, error) {
	key, err := deriveKey(eph, recipientPublic, secret)
	if err != nil {
		return Envelope{}, err
	}
	aead, err := newAEAD(key)
	if err != nil {
		return Envelope{}, err
	}
	ct := aead.Seal(nil, nonce, plaintext, nil)
	return Envelope{V: 1, EPK: b64.EncodeToString(eph.PublicKey().Bytes()), N: b64.EncodeToString(nonce), CT: b64.EncodeToString(ct)}, nil
}

// deriveKey is the sender side of the key agreement.
func deriveKey(eph *ecdh.PrivateKey, recipientPublic, secret []byte) ([]byte, error) {
	rp, err := ecdh.X25519().NewPublicKey(recipientPublic)
	if err != nil {
		return nil, err
	}
	shared, err := eph.ECDH(rp) // refuses low-order points (an all-zero secret)
	if err != nil {
		return nil, err
	}
	return kdf(secret, shared, eph.PublicKey().Bytes(), recipientPublic)
}

// kdf is HKDF-SHA256 over the X25519 agreement, with ephemeralPublic ||
// recipientPublic as the salt. With a secret the input is secret || shared,
// a hybrid shared secret as NIST SP 800-56C Rev. 2 §2 has it (Z || T): who
// records an envelope needs the secret, which came of ML-KEM-768, and who
// later gets the secret (it lies on the server) still needs the agreement,
// whose ephemeral key is gone.
func kdf(secret, shared, ephemeralPublic, recipientPublic []byte) ([]byte, error) {
	salt := slices.Concat(ephemeralPublic, recipientPublic)
	if len(secret) == 0 {
		return hkdf.Key(sha256.New, shared, salt, hkdfInfo, 32)
	}
	return hkdf.Key(sha256.New, slices.Concat(secret, shared), salt, hkdfInfoSecret, 32)
}

func newAEAD(key []byte) (cipher.AEAD, error) {
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(blk)
}

// Open is the device side of Seal (the app implements the same; Go has it
// for tests and tooling): with each of the secrets the device holds, then
// with none. The tag tells the right one.
func Open(recipient *ecdh.PrivateKey, env Envelope, secrets ...[]byte) ([]byte, error) {
	if env.V != 1 {
		return nil, errors.New("push: unknown envelope version")
	}
	epk, err1 := b64.DecodeString(env.EPK)
	nonce, err2 := b64.DecodeString(env.N)
	ct, err3 := b64.DecodeString(env.CT)
	if err := errors.Join(err1, err2, err3); err != nil {
		return nil, err
	}
	if len(nonce) != 12 {
		return nil, errors.New("push: bad nonce")
	}
	ep, err := ecdh.X25519().NewPublicKey(epk)
	if err != nil {
		return nil, err
	}
	shared, err := recipient.ECDH(ep)
	if err != nil {
		return nil, err
	}
	for _, secret := range append(slices.Clone(secrets), nil) {
		key, err := kdf(secret, shared, epk, recipient.PublicKey().Bytes())
		if err != nil {
			return nil, err
		}
		aead, err := newAEAD(key)
		if err != nil {
			return nil, err
		}
		if pt, err := aead.Open(nil, nonce, ct, nil); err == nil {
			return pt, nil
		}
	}
	return nil, errors.New("push: not sealed to this device, or not whole")
}

// ParsePublicKey decodes a device's X25519 public key (base64url; padding
// and the standard alphabet are tolerated) and refuses keys no sealing
// could use.
func ParsePublicKey(s string) ([]byte, error) {
	var raw []byte
	var err error
	for _, enc := range []*base64.Encoding{base64.RawURLEncoding, base64.URLEncoding, base64.RawStdEncoding, base64.StdEncoding} {
		if raw, err = enc.DecodeString(s); err == nil {
			break
		}
	}
	if err != nil || len(raw) != 32 {
		return nil, errors.New("publicKey: 32 bytes of X25519, base64url")
	}
	if _, err := deriveKey(mustEphemeral(), raw, nil); err != nil {
		return nil, errors.New("publicKey: not a usable X25519 key")
	}
	return raw, nil
}

func mustEphemeral() *ecdh.PrivateKey {
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	return k
}
