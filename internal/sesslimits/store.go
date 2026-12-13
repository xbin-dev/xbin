package sesslimits

// store.go — the file on disk (D320): read once, again on every read while
// it can't be read (a hand fix takes effect), held as an immutable *File
// replaced whole on each change. A file that can't be read — unreadable,
// not JSON, another schema — leaves the built-in defaults in force (never
// "no limit"), is logged loudly, is never overwritten (writes are refused
// with the reason) and is said in the admin UI (Unreadable). No file is
// written until a governor sets something. Plain JSON under data/, the
// vault's barrier not in its way: a sealed workspace still enforces it.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"github.com/xbin-dev/xbin/internal/fsutil"
)

// FileRel is where the file lives, under the workspace root.
const FileRel = "data/session-limits.json"

// Store is the file's keeper. The zero value is not usable: Open.
type Store struct {
	path string

	mu   sync.Mutex
	cur  *File // nil until read
	read bool  // cur is the file as read (or found absent)
	bad  error // why it can't be read: the defaults apply, nothing is written
}

// Open is the store of the workspace at root (nothing is read yet).
func Open(root string) *Store {
	return &Store{path: filepath.Join(root, filepath.FromSlash(FileRel))}
}

// Doc is the settings now (never nil: an empty file while there is none,
// or while it can't be read — the defaults).
func (s *Store) Doc() *File {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.docLocked()
}

// Unreadable is why the file can't be read (nil: it can), after a retry.
func (s *Store) Unreadable() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.docLocked()
	return s.bad
}

func (s *Store) docLocked() *File {
	if s.read {
		return s.cur
	}
	doc := &File{Schema: Schema}
	bs, err := os.ReadFile(s.path)
	var bad error
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		bad = hostless(err)
	case json.Unmarshal(bs, doc) != nil:
		bad = errors.New("it doesn't parse")
	case doc.Schema != Schema:
		bad = fmt.Errorf("schema %d, this xbind reads %d", doc.Schema, Schema)
	}
	if bad != nil {
		if s.bad == nil || s.bad.Error() != bad.Error() {
			slog.Error("session limits: the file can't be read; xbin's default limits apply (32 sessions per person, 64 together) until it is fixed or removed by hand",
				"path", FileRel, "err", bad)
		}
		s.bad = bad
		return &File{Schema: Schema}
	}
	s.read, s.bad, s.cur = true, nil, doc
	return doc
}

// Update changes the settings: fn gets a copy to change, and its change is
// written (atomically, 0600) and made current unless fn fails. Refused
// while the file can't be read. → the settings now.
func (s *Store) Update(fn func(*File) error) (*File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.docLocked()
	if !s.read {
		return cur, fmt.Errorf("%s can't be read (%v): xbin's default limits apply, and nothing is saved until it is fixed or removed by hand", FileRel, s.bad)
	}
	next := cur.Clone()
	if err := fn(next); err != nil {
		return cur, err
	}
	next.Schema = Schema
	next.Prune()
	bs, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return cur, err
	}
	if err := fsutil.WriteFileAtomicIn(s.path, append(bs, '\n'), 0o600); err != nil {
		slog.Warn("session limits: can't save", "path", FileRel, "err", err)
		return cur, fmt.Errorf("can't save %s: %w", FileRel, hostless(err))
	}
	s.cur = next
	return next, nil
}

// Forget drops what fn removes (a deleted account's or org's rules), when
// it removes anything; a file that can't be read is left alone (the rules
// hold only for the account or org they were set for, so a later one of
// the same id inherits nothing either way).
func (s *Store) Forget(fn func(*File) bool) {
	s.mu.Lock()
	cur := s.docLocked()
	read := s.read
	s.mu.Unlock()
	if !read || !fn(cur.Clone()) {
		return
	}
	if _, err := s.Update(func(f *File) error { fn(f); return nil }); err != nil {
		slog.Warn("session limits: a deleted account's or org's rules stay in the file (they hold for no one)", "err", err)
	}
}

// hostless drops the host path from a file error: what a person is shown.
func hostless(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return fmt.Errorf("%s: %w", pe.Op, pe.Err)
	}
	return err
}
