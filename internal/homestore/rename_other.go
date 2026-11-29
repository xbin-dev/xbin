//go:build !linux

package homestore

import "errors"

// renameNoReplace is Linux's (encrypted homes are: sandbox.StartHoldWith).
func renameNoReplace(from, to string) error {
	return errors.New("encrypted homes need Linux")
}
