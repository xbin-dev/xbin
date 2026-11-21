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
// resource named after a user would otherwise derive the same key.
func keyLabel(account string) string { return "home:" + account }

// sealedError is what an open says when the vault is sealed. It wraps the
// vault's own error (errors.Is(err, vault.ErrSealed) holds).
type sealedError struct{ err error }

func (e sealedError) Error() string {
	return "the vault is sealed — an admin has to unseal it before terminals and agent sessions can start (your home is encrypted with it)"
}
func (e sealedError) Unwrap() error { return e.err }

// IsSealed reports an open that was refused because the vault is sealed.
func IsSealed(err error) bool {
	var se sealedError
	return errors.As(err, &se)
}

// password derives account's gocryptfs password: the base64 text of the
// 32-byte subkey the vault derives for its label, as tile data's is
// (resenc.Manager.password). The subkey is zeroed here; the text is the
// caller's to zero (wipe) once it is written to the hold's pipe.
func (s *Store) password(account string) ([]byte, error) {
	if s.o.Derive == nil {
		return nil, errors.New("this workspace has no vault to key a home from")
	}
	k, err := s.o.Derive(keyLabel(account))
	if err != nil {
		wipe(k)
		if errors.Is(err, vault.ErrSealed) {
			return nil, sealedError{err}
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

// wipe zeroes b.
func wipe(b []byte) {
	for i := range b {
		b[i] = 0
	}
	runtime.KeepAlive(b)
}

// keyPipe puts pw and a newline into a pipe and returns its read end: the
// volume's key as a hold takes it (sandbox.HoldVolume.Key). pw is zeroed.
// The pipe is the only place the password is from here on; its write end
// is closed, so the one reader — gocryptfs — reads the line and then the
// end.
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
