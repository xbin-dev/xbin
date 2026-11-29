package homestore

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"runtime"

	"github.com/xbin-dev/xbin/internal/vault"
)

// keyLabel is the label a home's key is derived under: of its own, not
// tile data's "fs:<scope>/<name>" — a tile scope named "home" with a
// resource named after a user would otherwise derive the same key — and
// of this ACCOUNT, id and instance: another account made later under the
// same id derives another key. (No id holds a ":".)
func keyLabel(a Account) string { return "home:" + a.ID + ":" + a.Instance }

// sealedError is what an open says when the vault is sealed, or is being
// sealed. It wraps the vault's own error (errors.Is(err, vault.ErrSealed)
// holds).
type sealedError struct {
	err error
	// meanwhile: the seal came while this open was under way
	meanwhile bool
	// unborn: the account has no home yet, and it would be born encrypted
	unborn bool
	// replacing: the account's plaintext home is to be replaced by a new,
	// encrypted one (Replace)
	replacing bool
}

func (e sealedError) Error() string {
	switch {
	case e.replacing:
		return "the vault is sealed — ask an admin to unseal it: your next session starts your new, encrypted home, which is made with the vault, and terminals and agent sessions start once it is unsealed"
	case e.unborn:
		return "the vault is sealed — an admin has to unseal it before terminals and agent sessions can start (your home is to be created encrypted with it)"
	case e.meanwhile:
		return "the vault was sealed while this home was being opened — it was closed again. An admin has to unseal the vault before terminals and agent sessions can start (your home is encrypted with it)"
	}
	return "the vault is sealed — an admin has to unseal it before terminals and agent sessions can start (your home is encrypted with it)"
}
func (e sealedError) Unwrap() error { return e.err }

// IsSealed reports an open that was refused because the vault is sealed,
// or was sealed while the open was under way.
func IsSealed(err error) bool {
	var se sealedError
	return errors.As(err, &se)
}

// errSealedMeanwhile: the vault was sealed (or xbind is stopping) while an
// open was under way; whatever it had started was ended again.
var errSealedMeanwhile = sealedError{err: vault.ErrSealed, meanwhile: true}

// password derives a's gocryptfs password: the base64 text of the 32-byte
// subkey the vault derives for its label, as tile data's is
// (resenc.Manager.password).
//
// What "zeroed" means here, and does not. The two slices this function
// and its caller own — the subkey the vault hands back, and the text made
// of it — are overwritten with zeros as soon as the text is in the hold's
// pipe (wipe, keyPipe). That is all xbind can reach. Copies it cannot
// reach stay in its memory until the collector reuses the space: the HKDF
// reader that derived the subkey keeps its last block, which IS the
// subkey (golang.org/x/crypto/hkdf, in vault.Barrier.DeriveKey); the
// base64 encoder and the pipe write work on the slices in place, but Go
// promises nothing about copies of its own. And none of it is the
// boundary: the vault's data key is in xbind's memory for as long as the
// vault is unsealed, and every home's key can be derived from it. Wiping
// keeps a home's own key from lying about for longer than it has to; it
// does not keep a reader of xbind's memory from any home.
func (s *Store) password(a Account) ([]byte, error) {
	if s.o.Derive == nil {
		return nil, errors.New("this workspace has no vault to key a home from")
	}
	k, err := s.o.Derive(keyLabel(a))
	if err != nil {
		wipe(k)
		if errors.Is(err, vault.ErrSealed) {
			return nil, sealedError{err: err}
		}
		return nil, fmt.Errorf("the home's key could not be derived: %w", err)
	}
	if len(k) < 16 {
		wipe(k)
		return nil, errors.New("the vault derived no key for the home")
	}
	pw := make([]byte, base64.RawStdEncoding.EncodedLen(len(k)))
	base64.RawStdEncoding.Encode(pw, k)
	wipe(k)
	return pw, nil
}

// wipe overwrites b with zeros.
func wipe(b []byte) {
	for i := range b {
		b[i] = 0
	}
	runtime.KeepAlive(b)
}

// keyPipe puts pw and a newline into a pipe and returns its read end: the
// volume's key as a hold takes it (sandbox.HoldVolume.Key). pw is wiped.
// The pipe is the only place the password is meant to be from here on;
// its write end is closed, so the one reader — gocryptfs — reads the line
// and then the end.
func keyPipe(pw []byte) (*os.File, error) {
	defer wipe(pw)
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	line := make([]byte, 0, len(pw)+1)
	line = append(append(line, pw...), '\n')
	_, err = w.Write(line) // (far below a pipe's capacity: never blocks)
	wipe(line)
	if cerr := w.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		r.Close()
		return nil, err
	}
	return r, nil
}
