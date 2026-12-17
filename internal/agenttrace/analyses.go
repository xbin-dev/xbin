package agenttrace

// analyses.go — the analyses of a captured session (D356, stage B;
// docs/protocol/trace.md §analyses): what xbind's analyst wrote about a
// coding agent's session whose model requests the connector kept. An
// analysis quotes those requests, so it is kept as they are: sealed under
// the same person's key (seal.go: the account's label, the session's
// binding), beside the capture, read by whoever the capture's own gate
// admits (term's ConnectorTraceAdmit, then Admit), and deleted on every
// path the capture is deleted on.
//
//   - Where: a directory beside the capture file, <id>.analyses/, one file
//     per analysis, "<created ms, 13 digits>-<analysis id>.an": a frame
//     type byte 'A', then nonce || AES-256-GCM(the Analysis as JSON), bound
//     to the session and to the analysis's id — a file renamed to another
//     id, or moved under another session, opens to nothing. The name holds
//     a time and an id, never content.
//   - Bounded: AnalysesKept per session (the oldest goes past it), one at
//     most MaxAnalysis bytes.
//   - Deleted with the capture: Drop and Close (a session whose history was
//     not saved) remove the directory with the file; Forget's caller
//     removes a whole tree, the directory inside it.
//   - The vault sealed: nothing is written or read (errSealed: the caller
//     answers unavailable); no vault: nothing is kept (there is no capture).

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// The bounds of a session's analyses.
const (
	AnalysesKept = 20
	MaxAnalysis  = 4 << 20
)

const (
	frAnalysis  = 'A'
	analysesDir = ".analyses"
	analysisExt = ".an"
)

// ErrSealed: the workspace's vault is sealed now (nothing is written or read).
var ErrSealed = errSealed

// analysesOf is the directory of the analyses of the capture at path.
func analysesOf(path string) string { return strings.TrimSuffix(path, Ext) + analysesDir }

// validAID reports an analysis id as xbind makes them: [a-z0-9], 1 to 40.
func validAID(aid string) bool {
	if aid == "" || len(aid) > 40 {
		return false
	}
	for _, r := range aid {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z') {
			return false
		}
	}
	return true
}

// captureOf is session id's capture — a running one's, a just-ended one's,
// or the ended one at path (whose header must name id) — its header and
// its file. ErrNotKept when there is none.
func (s *Store) captureOf(id, path string) (header, string, error) {
	if s == nil || !validID(id) {
		return header{}, "", ErrNotKept
	}
	s.mu.Lock()
	c := s.live[id]
	if c == nil {
		c = s.ended[id]
	}
	if path == "" {
		path = s.known[id]
	}
	s.mu.Unlock()
	if c != nil {
		if c.dropped.Load() {
			return header{}, "", ErrNotKept
		}
		if _, err := os.Stat(c.path); err != nil {
			return header{}, "", ErrNotKept
		}
		return c.hdr, c.path, nil
	}
	if path == "" || !s.under(path) || filepath.Base(path) != id+Ext {
		return header{}, "", ErrNotKept
	}
	h, err := readHeader(path)
	if err != nil || h.ID != id {
		return header{}, "", ErrNotKept
	}
	return h, path, nil
}

// PutAnalysis keeps an analysis of session id (its capture at path when it
// has ended; "" for a running one): plain is the Analysis as JSON, sealed
// before it reaches the disk; created orders it among the others. Past
// AnalysesKept the oldest go. ErrNotKept when the session has no capture
// (or it was deleted meanwhile: nothing stays), ErrSealed while the vault
// is.
func (s *Store) PutAnalysis(id, path, aid string, created int64, plain []byte) error {
	if !validAID(aid) || created < 0 || created > 9999999999999 {
		return errors.New("agenttrace: an analysis is named by its id and its start")
	}
	if len(plain) > MaxAnalysis {
		return fmt.Errorf("agenttrace: an analysis of %d bytes is past the %d kept", len(plain), MaxAnalysis)
	}
	s.amu.Lock()
	defer s.amu.Unlock()
	h, cpath, err := s.captureOf(id, path)
	if err != nil {
		return err
	}
	sl, err := newSealer(s.o.Vault, h.User, h.Stamp, id)
	if err != nil {
		return err
	}
	defer sl.close()
	blob, err := sl.seal(frAnalysis, aid, plain)
	if err != nil {
		return err
	}
	dir := analysesOf(cpath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	for _, e := range analysisFiles(dir) { // the same analysis kept again: its one file
		if e.aid == aid {
			_ = os.Remove(filepath.Join(dir, e.name))
		}
	}
	name := fmt.Sprintf("%013d-%s%s", created, aid, analysisExt)
	tmp := filepath.Join(dir, ".tmp-"+aid)
	if err := os.WriteFile(tmp, append([]byte{frAnalysis}, blob...), 0o600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, filepath.Join(dir, name)); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	files := analysisFiles(dir)
	for i := AnalysesKept; i < len(files); i++ { // newest first: the oldest go
		_ = os.Remove(filepath.Join(dir, files[i].name))
	}
	if _, _, err := s.captureOf(id, cpath); err != nil { // the capture went while this was written: so does this
		_ = os.RemoveAll(dir)
		return ErrNotKept
	}
	return nil
}

// Analyses are session id's kept analyses, newest first, opened (the
// Analysis of each as JSON). A file that does not open — torn, or not this
// session's — is left out.
func (s *Store) Analyses(id, path string) ([][]byte, error) {
	s.amu.Lock()
	defer s.amu.Unlock()
	h, cpath, err := s.captureOf(id, path)
	if err != nil {
		return nil, err
	}
	files := analysisFiles(analysesOf(cpath))
	if len(files) == 0 {
		return nil, nil
	}
	sl, err := newSealer(s.o.Vault, h.User, h.Stamp, id)
	if err != nil {
		return nil, err
	}
	defer sl.close()
	var out [][]byte
	for _, f := range files {
		if plain, err := openAnalysis(sl, filepath.Join(analysesOf(cpath), f.name), f.aid); err == nil {
			out = append(out, plain)
		} else {
			s.o.Log.Debug("agenttrace: an analysis not read", "session", id, "analysis", f.aid, "err", err)
		}
	}
	return out, nil
}

// Analysis is one kept analysis of session id, opened; ErrNotKept when
// there is no such analysis.
func (s *Store) Analysis(id, path, aid string) ([]byte, error) {
	if !validAID(aid) {
		return nil, ErrNotKept
	}
	s.amu.Lock()
	defer s.amu.Unlock()
	h, cpath, err := s.captureOf(id, path)
	if err != nil {
		return nil, err
	}
	for _, f := range analysisFiles(analysesOf(cpath)) {
		if f.aid != aid {
			continue
		}
		sl, err := newSealer(s.o.Vault, h.User, h.Stamp, id)
		if err != nil {
			return nil, err
		}
		defer sl.close()
		return openAnalysis(sl, filepath.Join(analysesOf(cpath), f.name), aid)
	}
	return nil, ErrNotKept
}

func openAnalysis(sl *sealer, file, aid string) ([]byte, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	if len(b) < 1 || b[0] != frAnalysis {
		return nil, errors.New("not an analysis file")
	}
	return sl.open(frAnalysis, aid, b[1:])
}

// analysisFile is one file of an analyses directory.
type analysisFile struct {
	name, aid string
	created   int64
}

// analysisFiles are dir's analyses, newest first (one directory of at most
// AnalysesKept files and a temporary one: never more is listed).
func analysisFiles(dir string) []analysisFile {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []analysisFile
	for _, e := range ents {
		n := e.Name()
		base, ok := strings.CutSuffix(n, analysisExt)
		if !ok || !e.Type().IsRegular() {
			continue
		}
		at, aid, ok := strings.Cut(base, "-")
		ms, err := strconv.ParseInt(at, 10, 64)
		if !ok || err != nil || len(at) != 13 || !validAID(aid) {
			continue
		}
		out = append(out, analysisFile{name: n, aid: aid, created: ms})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].created != out[j].created {
			return out[i].created > out[j].created
		}
		return out[i].aid > out[j].aid
	})
	return out
}

// dropAnalyses removes the analyses beside the capture at path (it is
// being deleted).
func (s *Store) dropAnalyses(path string) {
	if path == "" || !s.under(path) {
		return
	}
	s.amu.Lock()
	defer s.amu.Unlock()
	if err := os.RemoveAll(analysesOf(path)); err != nil {
		s.o.Log.Warn("agenttrace: a session's analyses not deleted", "path", path, "err", err)
	}
}
