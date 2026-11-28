package homestore

// notes.go — what each account's last migration run ended with, for an
// admin to see (GET /homes): data/homestore/migrations.json, xbind's own.
// It is a note, not the state: what a home IS is its volume's state.json
// (state.go). A home that was judged not to be migrated has no volume to
// say why, so the note is the one place that says it.

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/xbin-dev/xbin/internal/fsutil"
)

// MigrationNote is one account's last run.
type MigrationNote struct {
	Instance string `json:"instance"`
	Result   string `json:"result"` // ResultEncrypted | ResultNotMigrated | ResultMigrating
	Why      string `json:"why,omitempty"`
	Path     string `json:"path,omitempty"`
	At       int64  `json:"at"` // Unix milliseconds
	// Tree: the tile home Why and Path are about ("" the home; D255's id)
	Tree string `json:"tree,omitempty"`
}

type notesFile struct {
	V        int                      `json:"v"`
	Accounts map[string]MigrationNote `json:"accounts"`
}

func (s *Store) notesPath() string {
	return filepath.Join(s.o.Root, "data", "homestore", "migrations.json")
}

func (s *Store) readNotes() (notesFile, error) {
	n := notesFile{V: 1, Accounts: map[string]MigrationNote{}}
	b, err := os.ReadFile(s.notesPath())
	if errors.Is(err, fs.ErrNotExist) {
		return n, nil
	}
	if err != nil {
		return n, err
	}
	if err := json.Unmarshal(b, &n); err != nil {
		return notesFile{V: 1, Accounts: map[string]MigrationNote{}}, err
	}
	if n.Accounts == nil {
		n.Accounts = map[string]MigrationNote{}
	}
	return n, nil
}

// noteMigration writes a's last run (a failure to is logged: the note is
// for an admin to read, the state is elsewhere).
func (s *Store) noteMigration(a Account, out Outcome) {
	s.notesMu.Lock()
	defer s.notesMu.Unlock()
	n, err := s.readNotes()
	if err != nil {
		slog.Warn("homestore: the migrations' notes could not be read; written anew", "path", s.notesPath(), "err", err)
	}
	n.Accounts[a.ID] = MigrationNote{Instance: a.Instance, Result: out.Result, Why: out.Why, Path: out.Path, At: s.clock().UnixMilli(), Tree: out.Tree}
	b, err := json.MarshalIndent(n, "", "  ")
	if err == nil {
		if err = os.MkdirAll(filepath.Dir(s.notesPath()), 0o700); err == nil {
			err = fsutil.WriteFileAtomic(s.notesPath(), append(b, '\n'), 0o600)
		}
	}
	if err != nil {
		slog.Warn("homestore: a migration's note could not be written", "account", a.ID, "err", err)
	}
}

// MigrationNoteOf is id's last run, if there was one.
func (s *Store) MigrationNoteOf(id string) (MigrationNote, bool) {
	s.notesMu.Lock()
	defer s.notesMu.Unlock()
	n, err := s.readNotes()
	if err != nil {
		return MigrationNote{}, false
	}
	m, ok := n.Accounts[id]
	return m, ok
}
