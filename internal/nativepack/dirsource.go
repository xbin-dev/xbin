package nativepack

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"strings"
	"sync/atomic"

	"github.com/xbin-dev/xbin/internal/fsutil"
)

// DirSource is a Source over a tile directory on disk (opened beneath it,
// no link followed out) and a /vendor/ tree: what tests and tools build a
// pack from. Opens counts the files opened, so a test can prove what a
// build read.
type DirSource struct {
	Dir   string
	Web   fs.FS // /vendor/<name> is Web's <name>, else vendor/<name> (as xbind serves it)
	Opens atomic.Int64
}

func (d *DirSource) Open(rel string) (io.ReadCloser, int64, error) {
	d.Opens.Add(1)
	f, err := fsutil.OpenBeneath(d.Dir, rel)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, 0, fs.ErrNotExist
		}
		return nil, 0, err
	}
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		f.Close()
		return nil, 0, ErrNotTile
	}
	return f, fi.Size(), nil
}

func (d *DirSource) List(rel string) ([]Entry, error) {
	f, err := fsutil.OpenBeneath(d.Dir, rel)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	ents, err := f.ReadDir(MaxDirEntries + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	out := make([]Entry, 0, len(ents))
	for _, e := range ents {
		out = append(out, Entry{Name: e.Name(), Dir: e.IsDir()})
	}
	return out, nil
}

func (d *DirSource) Vendor(name string) ([]byte, string, bool) {
	return VendorFile(d.Web, name)
}

// Foreign: hidden segments (.git, .xbin) are never a tile's servable code.
func (d *DirSource) Foreign(rel string) bool {
	for _, seg := range strings.Split(rel, "/") {
		if seg == ".git" || seg == ".xbin" {
			return true
		}
	}
	return false
}

// VendorFile reads /vendor/<name> from web as xbind's /vendor/ route does
// (name, then vendor/name) and hashes it.
func VendorFile(web fs.FS, name string) ([]byte, string, bool) {
	if web == nil || strings.Contains(name, "..") {
		return nil, "", false
	}
	for _, p := range []string{name, "vendor/" + name} {
		if b, err := fs.ReadFile(web, p); err == nil {
			sum := sha256.Sum256(b)
			return b, hex.EncodeToString(sum[:]), true
		}
	}
	return nil, "", false
}
