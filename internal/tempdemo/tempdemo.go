// Package tempdemo is what xbind keeps for a temporary demo workspace
// (XBIN_TEMP_DEMO, D304; docs/auth.md §Temporary demo workspaces): the
// vault passphrase it made so that nobody is asked for one, and the id of
// the account its sign-in link signs in as.
//
// Both live in one file, <workspace>/.xbin/demo.json (0600), beside the
// owner token: the host's, masked out of every sandbox with the rest of
// .xbin/. A passphrase kept beside the data it wraps protects nothing at
// rest — that is what the knob trades for a first visit with nothing to
// fill in, and why it is for workspaces that hold nothing worth keeping.
package tempdemo

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/xbin-dev/xbin/internal/fsutil"
)

// File is the state file's name under <workspace>/.xbin/.
const File = "demo.json"

// State is one workspace's demo state. The zero value is not usable: Open.
type State struct {
	path string
	mu   sync.Mutex
	doc  doc
}

type doc struct {
	// VaultPassphrase: the passphrase xbind made for this workspace's vault
	// ("" — it made none: the host gave one, or the vault was set up before).
	VaultPassphrase string `json:"vaultPassphrase,omitempty"`
	// Account: the id of the account the first run made, which the sign-in
	// link signs in as ("" — none yet).
	Account string `json:"account,omitempty"`
	// AccountUID: that account's uid (users/uid.go) — which of the accounts
	// that ever had this id is the demo's: an id can be given out again,
	// and a re-made account has a uid of its own. "" while the account is
	// being made (the id is recorded before, the uid once it exists).
	AccountUID string `json:"accountUid,omitempty"`
}

// Open reads the state under dir (<workspace>/.xbin), or starts empty.
func Open(dir string) (*State, error) {
	s := &State{path: filepath.Join(dir, File)}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &s.doc); err != nil {
		return nil, fmt.Errorf("%s: %w", s.path, err)
	}
	return s, nil
}

func (s *State) saveLocked() error {
	b, err := json.MarshalIndent(s.doc, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomicIn(s.path, append(b, '\n'), 0o600)
}

// VaultPassphrase is the passphrase xbind made for the vault, "" for none.
func (s *State) VaultPassphrase() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.doc.VaultPassphrase
}

// NewVaultPassphrase makes the vault's passphrase and keeps it: on disk
// before it is answered, so a vault is never created under a passphrase
// that was not kept. One that exists already is answered as it is.
func (s *State) NewVaultPassphrase() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.doc.VaultPassphrase != "" {
		return s.doc.VaultPassphrase, nil
	}
	pass, err := Random()
	if err != nil {
		return "", err
	}
	s.doc.VaultPassphrase = pass
	if err := s.saveLocked(); err != nil {
		s.doc.VaultPassphrase = ""
		return "", err
	}
	return pass, nil
}

// Account is the demo's account: its id ("" before the first run) and its
// uid ("" while it is being made).
func (s *State) Account() (id, uid string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.doc.Account, s.doc.AccountUID
}

// SetAccount records the demo's account: ("admin", "") before it is made,
// its uid once it is, ("", "") for none.
func (s *State) SetAccount(id, uid string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	was := s.doc
	s.doc.Account, s.doc.AccountUID = id, uid
	if err := s.saveLocked(); err != nil {
		s.doc = was
		return err
	}
	return nil
}

// Random is a secret nobody types: 32 random bytes, base64url (43
// characters) — the vault's passphrase, and the password of an account
// that is signed in to by the demo's link.
func Random() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
