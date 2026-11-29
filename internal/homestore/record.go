package homestore

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/xbin-dev/xbin/internal/fsutil"
)

// record.go — xbind's own record of the homes it keeps encrypted:
//
//	data/homestore/homes.json
//
// A volume says what it is (state.json, beside it). But "there is no
// volume" cannot be read off homes/ alone: an operator may have put
// homes/ on another disk (docs/isolation.md), and when that disk is not
// mounted — or the link dangles — every volume is simply not there, and a
// person whose home is encrypted would look like one who has no home yet,
// and be given an empty plaintext one on the root disk. So the fact "this
// account's home is encrypted" is also written where homes/ is not: in
// data/, which is xbind's and travels with the vault. StateOf answers
// "plain" only when neither the volume nor the record exists; a record
// without its volume is refused with the reason.
//
// An entry is written when a home becomes encrypted (born so, or in place
// of a plaintext one), after the volume has its name; StateOf writes one
// that is missing when it finds the volume (a data/ restored from an older
// copy). Nothing here removes an entry.

// recordVersion is the format of homes.json.
const recordVersion = 1

// recordFile is data/homestore/homes.json.
type recordFile struct {
	V int `json:"v"`
	// Homes: volume name ("<id>.<instance>") → what was recorded of it.
	Homes map[string]recordEntry `json:"homes"`
}

// recordEntry is one encrypted home, as recorded.
type recordEntry struct {
	Account  string `json:"account"`
	Instance string `json:"instance"`
	Since    int64  `json:"since"`
	Born     bool   `json:"born,omitempty"`
	// Seeded: its skeleton dotfiles were written into it (MarkSeeded) — a
	// home without the mark is seeded at its next open
	Seeded bool `json:"seeded,omitempty"`
	// Tiles: its homes on tiles the person has not trusted, by D255's id
	// (tiles.go): when each was made, seeded, its size as last measured.
	// (Added within format 1: an xbind that does not know it drops it the
	// next time it rewrites the record — the volume keeps the homes.)
	Tiles map[string]tileEntry `json:"tiles,omitempty"`
	// Told: its person was told, in a session's first lines, that this
	// home is new and their previous one was not carried over (D262)
	Told bool `json:"told,omitempty"`
}

// plainFile is data/homestore/plain.json: the plaintext homes born here
// (BirthPlain), by account id — why each was not born encrypted, so that
// what it says stays true after the reason went (the review's note (b): a
// home born plaintext in a moment the probe failed was later called "made
// before"). A file of its own: the encrypted homes' record existing at
// all says "this workspace keeps encrypted homes" (checkWorld), which a
// workspace without a vault, whose every home is born plaintext, does not.
type plainFile struct {
	V     int                   `json:"v"`
	Plain map[string]plainEntry `json:"plain"`
}

// plainEntry is a plaintext home born here, and why it was not encrypted.
type plainEntry struct {
	Why   string `json:"why"`
	Says  string `json:"says,omitempty"`
	Since int64  `json:"since"`
}

// recordPath is data/homestore/homes.json.
func (s *Store) recordPath() string {
	return filepath.Join(s.o.Root, "data", "homestore", "homes.json")
}

// readRecord reads the record (no file: an empty one).
func (s *Store) readRecord() (recordFile, error) {
	rec := recordFile{V: recordVersion, Homes: map[string]recordEntry{}}
	b, err := os.ReadFile(s.recordPath())
	if errors.Is(err, fs.ErrNotExist) {
		return rec, nil
	}
	if err != nil {
		return rec, err
	}
	var got recordFile
	if err := json.Unmarshal(b, &got); err != nil {
		return rec, err
	}
	if got.V < 1 || got.V > recordVersion {
		return rec, errors.New("it is of a format this xbind does not know")
	}
	if got.Homes == nil {
		got.Homes = map[string]recordEntry{}
	}
	return got, nil
}

// recorded reports whether the record lists a's home, and what it says.
// An error: the record cannot be read, and nothing can be concluded from
// it — least of all that the home is not encrypted.
func (s *Store) recorded(a Account) (recordEntry, bool, error) {
	s.recMu.Lock()
	defer s.recMu.Unlock()
	rec, err := s.readRecord()
	if err != nil {
		return recordEntry{}, false, err
	}
	e, ok := rec.Homes[a.volume()]
	return e, ok, nil
}

// record writes a's home into the record — the whole new file or the old
// one, on disk before it has its name. A failure is logged and returned:
// the home works without its entry, and StateOf writes it at the next
// look; what is lost meanwhile is the answer "refused" for a homes/ that
// is not mounted.
func (s *Store) record(a Account, st stateFile) error {
	err := s.updateRecord(func(rec *recordFile) bool {
		if _, ok := rec.Homes[a.volume()]; ok {
			return false
		}
		rec.Homes[a.volume()] = recordEntry{Account: a.ID, Instance: a.Instance, Since: st.Since, Born: st.Born}
		return true
	})
	if err != nil {
		slog.Error("homestore: an encrypted home could not be written into xbind's record", "account", a.ID, "path", s.recordPath(), "err", err)
	}
	return err
}

// updateRecord changes the record by fn (true: write it) — the whole new
// file or the old one. An unreadable record is never rewritten from
// nothing: it is an operator's to look at (Problems).
func (s *Store) updateRecord(fn func(rec *recordFile) bool) error {
	s.recMu.Lock()
	defer s.recMu.Unlock()
	rec, err := s.readRecord()
	if err != nil {
		return err
	}
	if !fn(&rec) {
		return nil
	}
	b, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.recordPath()), 0o700); err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(s.recordPath(), append(b, '\n'), 0o600)
}

// Seeded reports whether xbind's record says a's home has its skeleton
// dotfiles (MarkSeeded) — the one way xbind knows it without reading the
// home. A home the record does not mark is seeded at its next open.
func (s *Store) Seeded(a Account) bool {
	s.recMu.Lock()
	defer s.recMu.Unlock()
	rec, err := s.readRecord()
	return err == nil && rec.Homes[a.volume()].Seeded
}

// MarkSeeded records that a's home has its skeleton dotfiles.
func (s *Store) MarkSeeded(a Account) error {
	return s.updateRecord(func(rec *recordFile) bool {
		e, ok := rec.Homes[a.volume()]
		if !ok || e.Seeded {
			return false
		}
		e.Seeded = true
		rec.Homes[a.volume()] = e
		return true
	})
}

// TellReplaced reports whether a's person is still to be told that their
// home is new and replaced a plaintext one, and records that they are
// told now: true once per home. A record that cannot be written tells
// them again next time.
func (s *Store) TellReplaced(a Account) bool {
	st, err := readState(s.dir(a), a)
	if err != nil || st.State != StateEncrypted || st.Previous == nil {
		return false
	}
	tell := false
	err = s.updateRecord(func(rec *recordFile) bool {
		e, ok := rec.Homes[a.volume()]
		if !ok || e.Told {
			return false
		}
		e.Told, tell = true, true
		rec.Homes[a.volume()] = e
		return true
	})
	if err != nil {
		slog.Warn("homestore: that a person was told of their new home could not be recorded", "account", a.ID, "err", err)
	}
	return tell
}

// plainPath is data/homestore/plain.json.
func (s *Store) plainPath() string {
	return filepath.Join(s.o.Root, "data", "homestore", "plain.json")
}

func (s *Store) readPlain() (plainFile, error) {
	pf := plainFile{V: 1, Plain: map[string]plainEntry{}}
	b, err := os.ReadFile(s.plainPath())
	if errors.Is(err, fs.ErrNotExist) {
		return pf, nil
	}
	if err != nil {
		return pf, err
	}
	if err := json.Unmarshal(b, &pf); err != nil {
		return pf, err
	}
	if pf.Plain == nil {
		pf.Plain = map[string]plainEntry{}
	}
	return pf, nil
}

// bornPlain is what xbind wrote of id's plaintext home born here
// (BirthPlain), if anything.
func (s *Store) bornPlain(id string) (plainEntry, bool) {
	s.recMu.Lock()
	defer s.recMu.Unlock()
	pf, err := s.readPlain()
	if err != nil {
		return plainEntry{}, false
	}
	e, ok := pf.Plain[id]
	return e, ok
}

// notePlain writes why id's plaintext home was born so.
func (s *Store) notePlain(id string, e plainEntry) error {
	s.recMu.Lock()
	defer s.recMu.Unlock()
	pf, err := s.readPlain()
	if err != nil {
		return err // (never rewritten from nothing)
	}
	pf.Plain[id] = e
	b, err := json.MarshalIndent(pf, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.plainPath()), 0o700); err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(s.plainPath(), append(b, '\n'), 0o600)
}
