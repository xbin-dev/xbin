//go:build !linux

package fsutil

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// Dir off Linux names a directory by its path: nothing there holds one open
// for search alone (a development build; xbind's daemon is Linux's). The
// openers still refuse a link the way OpenIn and OpenBeneath do.
type Dir struct{ path string }

// OpenDir is root, when it is a directory.
func OpenDir(root string) (*Dir, error) {
	if fi, err := os.Stat(root); err != nil {
		return nil, err
	} else if !fi.IsDir() {
		return nil, &os.PathError{Op: "open", Path: root, Err: fs.ErrInvalid}
	}
	return &Dir{path: root}, nil
}

// Dir is the directory rel beneath d, reached without a symbolic link.
func (d *Dir) Dir(rel string) (*Dir, error) {
	f, err := OpenIn(d.path, rel, "")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.IsDir() {
		return nil, &os.PathError{Op: "open", Path: filepath.Join(d.path, rel), Err: fs.ErrNotExist}
	}
	return &Dir{path: filepath.Join(d.path, filepath.FromSlash(rel))}, nil
}

// Open is OpenBeneath(d, rel).
func (d *Dir) Open(rel string) (*os.File, error) { return OpenBeneath(d.path, rel) }

// Exists reports whether name is there beneath d, as os.Stat would say.
func (d *Dir) Exists(name string) (bool, error) {
	ok, _, err := d.ExistsMod(name)
	return ok, err
}

// ExistsMod is Exists with the modification time of what is there.
func (d *Dir) ExistsMod(name string) (bool, time.Time, error) {
	fi, err := os.Stat(filepath.Join(d.path, name))
	switch {
	case err == nil:
		return true, fi.ModTime(), nil
	case errors.Is(err, fs.ErrNotExist):
		return false, time.Time{}, nil
	}
	return false, time.Time{}, err
}

// Searchable reports whether names can be looked up in d.
func (d *Dir) Searchable() bool {
	ok, _ := d.SearchableBorn()
	return ok
}

// SearchableBorn is Searchable; no birth time is known here.
func (d *Dir) SearchableBorn() (bool, time.Time) {
	_, err := os.Stat(filepath.Join(d.path, "."))
	return !Denied(err), time.Time{}
}

// Listable is nil when d's entries can be read, or why not.
func (d *Dir) Listable() error {
	f, err := os.Open(d.path)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Readdirnames(1); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

// Close does nothing.
func (d *Dir) Close() error { return nil }
