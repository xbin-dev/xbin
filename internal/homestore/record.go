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
// An entry is written when a home becomes encrypted (born so, or — release
// B — migrated), after the volume has its name; StateOf writes one that is
// missing when it finds the volume (a data/ restored from an older copy).
// Nothing here removes an entry: a home that an admin removes for good is
// release B's explicit act, and takes its entry with it there.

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
	s.recMu.Lock()
	defer s.recMu.Unlock()
	err := func() error {
		rec, err := s.readRecord()
		if err != nil {
			return err // (never rewritten from nothing: an unreadable record is an operator's to look at)
		}
		if _, ok := rec.Homes[a.volume()]; ok {
			return nil
		}
		rec.Homes[a.volume()] = recordEntry{Account: a.ID, Instance: a.Instance, Since: st.Since, Born: st.Born}
		b, err := json.MarshalIndent(rec, "", "  ")
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(s.recordPath()), 0o700); err != nil {
			return err
		}
		return fsutil.WriteFileAtomic(s.recordPath(), append(b, '\n'), 0o600)
	}()
	if err != nil {
		slog.Error("homestore: an encrypted home could not be written into xbind's record", "account", a.ID, "path", s.recordPath(), "err", err)
	}
	return err
}
