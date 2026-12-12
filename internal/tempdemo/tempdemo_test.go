package tempdemo

import (
	"os"
	"path/filepath"
	"testing"
)

// The state is one 0600 file that keeps what it is given, and a passphrase
// is made once.
func TestState(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".xbin")
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if id, uid := s.Account(); s.VaultPassphrase() != "" || id != "" || uid != "" {
		t.Fatal("a new state holds nothing")
	}
	if _, err := os.Stat(filepath.Join(dir, File)); err == nil {
		t.Fatal("opening wrote a file")
	}
	pass, err := s.NewVaultPassphrase()
	if err != nil || len(pass) != 43 {
		t.Fatalf("a passphrase of 32 random bytes: %q, %v", pass, err)
	}
	if again, _ := s.NewVaultPassphrase(); again != pass {
		t.Fatal("a second passphrase was made")
	}
	if err := s.SetAccount("admin", "0123456789abcdef0123456789abcdef"); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(dir, File))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("the file is the host's alone: %v, %v", fi, err)
	}
	re, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if id, uid := re.Account(); re.VaultPassphrase() != pass || id != "admin" || uid != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("read again: %q %q", id, uid)
	}
	other, _ := Random()
	if other == pass || len(other) != 43 {
		t.Fatal("Random repeats")
	}
}

// A file that can't be read as the state stops the boot rather than being
// written over: it may hold the only copy of a vault's passphrase.
func TestOpenRefusesWhatItCannotRead(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, File), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); err == nil {
		t.Fatal("a broken state file was read as empty")
	}
}

// A passphrase that could not be kept is not answered: no vault is made
// under one that is nowhere.
func TestPassphraseKeptBeforeItIsUsed(t *testing.T) {
	sub := filepath.Join(t.TempDir(), ".xbin")
	s, err := Open(sub)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sub, nil, 0o600); err != nil { // a file where the directory would be: nothing can be written under it
		t.Fatal(err)
	}
	if pass, err := s.NewVaultPassphrase(); err == nil || pass != "" || s.VaultPassphrase() != "" {
		t.Fatalf("a passphrase that was not kept was answered: %q, %v", pass, err)
	}
	err = s.SetAccount("admin", "0123456789abcdef0123456789abcdef")
	if id, uid := s.Account(); err == nil || id != "" || uid != "" {
		t.Fatalf("an account that was not recorded reads as recorded: %q %q, %v", id, uid, err)
	}
}
