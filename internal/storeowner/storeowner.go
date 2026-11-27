// Package storeowner keeps, beside a store xbind names after a path that
// is no tile — a session's terminal layer (.xbin/term/<key>/owner), a
// frame's prefs bucket (data/prefs/<user>/<key>.owner) — which path the
// store is for. The name (util.CompKey) is not one-to-one, and the
// tile-names table records only tiles and scopes (internal/registry
// tilenames.go), so it is the store that says whose it is: a second path
// with the same name finds another owner there and is refused. The record
// lives only in xbind's own state (.xbin/, data/), never in anything a
// sandbox writes, and holds the path's bytes as they are.
package storeowner

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
)

// maxRecord bounds what is read of a record (a path is at most 1 KiB where
// a store is made: internal/registry maxPathName).
const maxRecord = 4096

// ErrOther is a store that is another path's.
var ErrOther = errors.New("the store is another path's")

// Read is the owner rec names; present false when there is no record.
func Read(rec string) (owner string, present bool, err error) {
	f, err := os.Open(rec) // xbind-owned state: no sandbox sees .xbin/ or data/
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return "", false, fmt.Errorf("%s is not a regular file", rec)
	}
	b, err := io.ReadAll(io.LimitReader(f, maxRecord+1))
	if err != nil {
		return "", false, err
	}
	if len(b) > maxRecord {
		return "", false, fmt.Errorf("%s is larger than %d bytes", rec, maxRecord)
	}
	return string(b), true, nil
}

// Record makes rec name owner, unless it names another path already
// (ErrOther); nil when it names owner. The write is one exclusive create:
// of two callers racing, one records and the other then reads its record.
func Record(rec, owner string) error {
	if err := os.MkdirAll(filepath.Dir(rec), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(rec, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		got, _, rerr := Read(rec)
		switch {
		case rerr != nil:
			return rerr
		case got != owner:
			return ErrOther
		}
		return nil
	}
	if err != nil {
		return err
	}
	_, err = f.WriteString(owner)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(rec)
	}
	return err
}

// Use is the check of a store's owner before owner uses it, store being
// whether the store itself is there: a record must name owner; a store
// with none (made before records were kept) is adopted by this first user,
// with a warning — the caller has checked that no tile, scope or contest
// holds the name; with neither, nothing to check, and record says whether
// to write one now (a store about to be made).
func Use(rec, owner string, store, record bool) error {
	got, present, err := Read(rec)
	switch {
	case err != nil:
		return err
	case present && got != owner:
		return ErrOther
	case present:
		return nil
	case store:
		slog.Warn("a store from before owner records is adopted by its first user", "store", filepath.Dir(rec), "record", filepath.Base(rec), "owner", owner)
		return Record(rec, owner)
	case record:
		return Record(rec, owner)
	}
	return nil
}
