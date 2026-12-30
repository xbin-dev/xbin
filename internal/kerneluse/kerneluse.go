// Package kerneluse remembers which tiles' backends use one of the three
// kernel interfaces the next release refuses them (io_uring, AF_ALG sockets,
// new user namespaces: sandbox.Surface), so that whoever can do something
// about it is told once, while it still works, and not again after every
// restart. xbind sees a use in the moment of the call; without this file it
// would know nothing about a tile that isn't running.
//
// Who is told is the broker's (its kerneluse.go): an alert for admins and the
// tile's managers, GET /kernel-use, `bx doctor`.
//
// The next release refuses. What is in the file then says which tiles have
// lost something.
package kerneluse

import (
	"cmp"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// Docs is where people read what is going to be refused, why, and what to do.
const Docs = "/docs/changes/2026-12-30-kernel-interfaces.md"

// AlertKind is the alerts' kind in GET /alerts.
const AlertKind = "kernel-use"

// Use is one tile's use of one interface.
type Use struct {
	Tile    string              `json:"tile"`
	Kind    sandbox.SurfaceKind `json:"kind"`
	Program string              `json:"program,omitempty"` // who made the call the first time; "" when it had ended before xbind could look
	First   time.Time           `json:"first"`
	Last    time.Time           `json:"last"` // to the hour: the latest start of the tile that used it
	// Dismissed: somebody who may has said they know. It isn't told again.
	Dismissed bool `json:"dismissed,omitempty"`
}

// words name an interface to a person.
var words = map[sandbox.SurfaceKind]string{
	sandbox.SurfaceIOURing: "io_uring",
	sandbox.SurfaceAFALG:   "AF_ALG sockets",
	sandbox.SurfaceUserNS:  "user namespaces",
}

// Known reports whether kind is one people are told of.
func Known(kind sandbox.SurfaceKind) bool { return words[kind] != "" }

// OwnProgram is the name a Go tile's backend runs under (/run/backend in its
// sandbox): the tile itself, no program of somebody else's.
const OwnProgram = "backend"

// Message is u in one sentence, and where to read on.
func (u Use) Message() string {
	who := ""
	if u.Program != "" && u.Program != OwnProgram {
		who = " (the program " + u.Program + ")"
	}
	return u.Tile + " uses " + words[u.Kind] + who + ". From the next release on a backend may not. Why, and what to do: " + Docs
}

// file is data/kernel-use.json.
type file struct {
	Schema int   `json:"schema"`
	Uses   []Use `json:"uses,omitempty"`
	// OwnListener are the tiles with a program that brings a seccomp listener
	// of its own: xbind's would be in its way, so their backends aren't asked
	// about from the next start on (sandbox.SurfaceListener).
	OwnListener map[string]time.Time `json:"ownListener,omitempty"`
}

// Store is the file and what of it is in memory. A nil Store knows nothing
// and watches nothing.
type Store struct {
	path string
	now  func() time.Time

	mu     sync.Mutex
	st     file
	closed bool

	writing sync.Mutex // one writer of the file at a time (save)
}

// Open reads the file at path; there may be none. One that can't be read is
// said and begun again: what it held is seen again as the tiles run.
func Open(path string) *Store {
	s := &Store{path: path, now: time.Now}
	b, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(b, &s.st)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		slog.Warn("which tiles use what the next release refuses: begun again", "file", path, "err", err)
		s.st = file{}
	}
	return s
}

// Close ends the store's writes and waits for the one under way.
func (s *Store) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.writing.Lock()
	defer s.writing.Unlock()
}

// Watches reports whether tile's next backend is to be asked about.
func (s *Store) Watches(tile string) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, own := s.st.OwnListener[tile]
	return !own && !s.closed
}

// Used notes that a backend of tile uses kind, called by program ("" not
// known), and says it in the log the first time.
func (s *Store) Used(tile string, kind sandbox.SurfaceKind, program string) {
	if !Known(kind) {
		return
	}
	now := s.now().UTC()
	s.mu.Lock()
	i := s.find(tile, kind)
	switch {
	case i < 0:
		s.st.Uses = append(s.st.Uses, Use{Tile: tile, Kind: kind, Program: program, First: now, Last: now})
	case now.Sub(s.st.Uses[i].Last) < time.Hour && (s.st.Uses[i].Program != "" || program == ""):
		s.mu.Unlock()
		return // a tile with many people starts often: the file isn't written each time
	default:
		s.st.Uses[i].Last = now
		s.st.Uses[i].Program = cmp.Or(s.st.Uses[i].Program, program)
	}
	s.mu.Unlock()
	if i < 0 {
		slog.Warn("a tile's backend uses a kernel interface that the next release refuses", "component", tile, "interface", words[kind], "program", program, "see", Docs)
	}
	s.save()
}

// OwnListener notes that a program of tile's has a seccomp listener of its
// own: no backend of it is asked about any more.
func (s *Store) OwnListener(tile string) {
	s.mu.Lock()
	if s.st.OwnListener == nil {
		s.st.OwnListener = map[string]time.Time{}
	}
	_, known := s.st.OwnListener[tile]
	s.st.OwnListener[tile] = s.now().UTC()
	s.mu.Unlock()
	if !known {
		slog.Info("a tile's backend has a seccomp listener of its own: from its next start on xbind doesn't look whether it uses what the next release refuses", "component", tile)
		s.save()
	}
}

// Dismiss notes that somebody knows of tile's use of kind; false when there
// is none.
func (s *Store) Dismiss(tile string, kind sandbox.SurfaceKind) (bool, error) {
	if s == nil {
		return false, nil
	}
	s.mu.Lock()
	i := s.find(tile, kind)
	if i >= 0 {
		s.st.Uses[i].Dismissed = true
	}
	s.mu.Unlock()
	if i < 0 {
		return false, nil
	}
	return true, s.save()
}

// Forget drops what is known of tile, which was deleted: another one may be
// made at its path.
func (s *Store) Forget(tile string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	had := len(s.st.Uses)
	s.st.Uses = slices.DeleteFunc(s.st.Uses, func(u Use) bool { return u.Tile == tile })
	_, own := s.st.OwnListener[tile]
	delete(s.st.OwnListener, tile)
	changed := own || len(s.st.Uses) != had
	s.mu.Unlock()
	if changed {
		_ = s.save()
	}
}

// List is every use of the tiles may says yes to, by tile.
func (s *Store) List(may func(tile string) bool) []Use {
	out := []Use{}
	if s == nil {
		return out
	}
	s.mu.Lock()
	uses := slices.Clone(s.st.Uses)
	s.mu.Unlock()
	for _, u := range uses { // (may asks others: not under the lock)
		if Known(u.Kind) && may(u.Tile) {
			out = append(out, u)
		}
	}
	slices.SortFunc(out, func(a, b Use) int { return cmp.Or(cmp.Compare(a.Tile, b.Tile), cmp.Compare(a.Kind, b.Kind)) })
	return out
}

func (s *Store) find(tile string, kind sandbox.SurfaceKind) int {
	return slices.IndexFunc(s.st.Uses, func(u Use) bool { return u.Tile == tile && u.Kind == kind })
}

// save writes what is known now. The disk may be slow (a network file
// system): nobody who only reads waits for it.
func (s *Store) save() error {
	s.writing.Lock()
	defer s.writing.Unlock()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.st.Schema = 1
	b, err := json.MarshalIndent(s.st, "", "  ")
	s.mu.Unlock()
	if err == nil {
		err = fsutil.WriteFileAtomicIn(s.path, append(b, '\n'), 0o600)
	}
	if err != nil {
		slog.Warn("which tiles use what the next release refuses: not written", "file", s.path, "err", err)
	}
	return err
}
