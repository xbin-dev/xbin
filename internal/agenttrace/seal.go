package agenttrace

// seal.go — every byte of a capture's content is sealed before it reaches
// the disk (D354): AES-256-GCM per frame, under a key the workspace's vault
// derives for the capture's PERSON — the account, not only its id
// ("agent-trace/<user>/<account stamp>"), as saved sign-ins and encrypted
// homes are keyed (internal/signins, internal/homestore). The key is asked
// of the vault for each batch and wiped after it, never kept: a vault that
// is sealed stops both capture (nothing is written; the calls are counted
// as not kept) and reading (refused as unavailable) at once.
//
// What this does and does not protect is the vault's own boundary
// (docs/isolation.md "Your home and what the host sees"): a stolen disk, a
// copy of the workspace, a backup without the vault's key file, and xbind
// stopped or its vault sealed give ciphertext only. xbind's own uid while
// the vault is unsealed can derive any person's key, as it can open any
// person's encrypted home: no route of xbind's hands one person's capture
// to anyone else (admit.go).

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"runtime"
	"strconv"
)

// Vault is what capture needs of the workspace's vault barrier
// (*vault.Barrier).
type Vault interface {
	Initialized() bool
	Sealed() bool
	// DeriveKey is a 32-byte subkey for label (HKDF over the barrier's
	// data key); vault.ErrSealed while sealed. The caller wipes it.
	DeriveKey(label string) ([]byte, error)
}

// errNoVault: the workspace has no vault barrier set up (the plaintext
// vault mode, --insecure-vault or --no-auth): there is nothing to seal a
// capture with, so nothing is captured.
var errNoVault = errors.New("this workspace has no vault to seal model requests with")

// errSealed: the vault is sealed now.
var errSealed = errors.New("the workspace's vault is sealed")

// keyLabel is the label a person's captures are sealed under: of their
// account (its creation stamp), so a later account under the same id
// derives another key and reads nothing of the old one's.
func keyLabel(user string, stamp int64) string {
	return "agent-trace/" + user + "/" + strconv.FormatInt(stamp, 10)
}

// sealer is one batch's key: made from the vault, used, wiped.
type sealer struct {
	aead cipher.AEAD
	key  []byte
	aad  []byte // the session's binding: "xbtrace1\x00<session>\x00"
}

func newSealer(v Vault, user string, stamp int64, session string) (*sealer, error) {
	if v == nil || !v.Initialized() {
		return nil, errNoVault
	}
	if v.Sealed() {
		return nil, errSealed
	}
	k, err := v.DeriveKey(keyLabel(user, stamp))
	if err != nil {
		wipe(k)
		if v.Sealed() {
			return nil, errSealed
		}
		return nil, err
	}
	if len(k) != 32 {
		wipe(k)
		return nil, errors.New("the vault derived no key for the capture")
	}
	block, err := aes.NewCipher(k)
	if err != nil {
		wipe(k)
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		wipe(k)
		return nil, err
	}
	return &sealer{aead: aead, key: k, aad: []byte("xbtrace1\x00" + session + "\x00")}, nil
}

// close wipes the key (the cipher's own expanded copy is the runtime's: Go
// gives no way to reach it; it goes with the sealer).
func (s *sealer) close() {
	if s != nil {
		wipe(s.key)
	}
}

// seal is nonce || AES-GCM(plain), bound to the session, the frame's type
// and bind (a chunk's hash: its content can't be swapped for another's).
func (s *sealer) seal(typ byte, bind string, plain []byte) ([]byte, error) {
	nonce := make([]byte, s.aead.NonceSize(), s.aead.NonceSize()+len(plain)+s.aead.Overhead())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return s.aead.Seal(nonce, nonce, plain, s.bind(typ, bind)), nil
}

func (s *sealer) open(typ byte, bind string, blob []byte) ([]byte, error) {
	n := s.aead.NonceSize()
	if len(blob) < n+s.aead.Overhead() {
		return nil, errors.New("a sealed frame is too short")
	}
	return s.aead.Open(nil, blob[:n], blob[n:], s.bind(typ, bind))
}

func (s *sealer) bind(typ byte, bind string) []byte {
	ad := make([]byte, 0, len(s.aad)+2+len(bind))
	return append(append(append(ad, s.aad...), typ, 0), bind...)
}

func wipe(b []byte) {
	for i := range b {
		b[i] = 0
	}
	runtime.KeepAlive(b)
}
