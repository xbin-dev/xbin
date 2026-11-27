package broker

// blobfs.go — the blob plane's file operations inside a volume (the sweep of
// 2026-11-27, C2). A blob volume is the (scope key, name) volume whatever
// the resource is declared as: a backend that had it bound as a filesystem
// or sqlite resource wrote it directly, and could leave a link to the
// owner token, a FIFO, a directory link out of the volume. xbind serves
// the blob API on the host with its own rights, so nothing here opens a
// path: a read opens the blob beneath the volume with no link anywhere on
// the way and only a regular file or a directory (a FIFO never blocks the
// request), and serves that open file; a write makes its directories
// beneath the volume without following a link, writes a temporary file
// in the blob's directory, opened there, and renames it over the name — a
// link at the name is replaced, never written through; a delete unlinks
// the name in its directory, opened the same way.

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/xbin-dev/xbin/internal/fsutil"
)

// openBlob opens vol/rel for reading: no link anywhere on rel (an in-volume
// one neither), a regular file or a directory, opened without blocking
// (fsutil.OpenNoSymlinks). rel is clean and slash-separated; "" is the
// volume itself.
func openBlob(vol, rel string) (*os.File, error) {
	return fsutil.OpenNoSymlinks(vol, rel)
}

// blobNames lists the directory d as the blob API answers: every name,
// sorted, a directory's with a trailing "/". The type is the entry's own
// (a link to a directory is not one), so a listing never invites a descent
// through a link; it is read by fstatat on d's descriptor (listDir), never
// by a path — os.File.ReadDir looks an entry the filesystem gives no type
// for (DT_UNKNOWN) up by its path.
func blobNames(d *os.File) ([]string, error) {
	ents, err := listDir(d)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(ents))
	for _, e := range ents {
		n := e.name
		if e.st.Mode&unix.S_IFMT == unix.S_IFDIR {
			n += "/"
		}
		names = append(names, n)
	}
	sort.Strings(names)
	if len(names) == 0 {
		return nil, nil // as os.ReadDir's empty listing answered: null
	}
	return names, nil
}

// errBlobLink: a link, or something that is not a directory, is on the way
// to a blob: it is not written through.
var errBlobLink = errors.New("a symbolic link or a file is on the way to it: not written")

// putBlob writes body as vol/rel, replacing what is at rel: the directories
// made beneath vol without following a link (fsutil.MkdirAllIn), a
// temporary file created in rel's directory, opened beneath vol the same way
// (fsutil.OpenRootIn), and renamed over the name. A link, a FIFO or a file at
// the name is replaced; a directory there is not (the rename fails). A
// failed write leaves what was there as it was.
func putBlob(vol, rel string, body io.Reader) error {
	dir, name := path.Split(rel)
	dir = strings.TrimSuffix(dir, "/")
	if name == "" || name == "." || name == ".." {
		return fmt.Errorf("%s: not a blob name", rel)
	}
	if err := fsutil.MkdirAllIn(vol, filepath.FromSlash(dir), 0o755); err != nil {
		return blobPathErr(rel, err)
	}
	root, err := fsutil.OpenRootIn(vol, dir)
	if err != nil {
		return blobPathErr(rel, err)
	}
	defer root.Close()
	var rnd [8]byte
	_, _ = rand.Read(rnd[:])
	tmp := ".xbin-blob-" + hex.EncodeToString(rnd[:]) + ".tmp" // fixed length: any name that fits fits beside it
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o644)
	if err != nil {
		return err
	}
	_, werr := io.Copy(f, body)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = root.Rename(tmp, name)
	}
	if werr != nil {
		_ = root.Remove(tmp)
		return werr
	}
	return nil
}

// removeBlob removes vol/rel — a file, an empty directory, or a link itself,
// never what it names — in rel's directory, opened beneath vol with no link
// on the way.
func removeBlob(vol, rel string) error {
	dir, name := path.Split(rel)
	root, err := fsutil.OpenRootIn(vol, strings.TrimSuffix(dir, "/"))
	if err != nil {
		return blobPathErr(rel, err)
	}
	defer root.Close()
	return root.Remove(name)
}

// blobPathErr words a refusal on the way to rel: a link or a file where a
// directory belongs is errBlobLink.
func blobPathErr(rel string, err error) error {
	if errors.Is(err, fsutil.ErrEscapes) || errors.Is(err, syscall.ELOOP) || errors.Is(err, syscall.ENOTDIR) {
		return fmt.Errorf("%s: %w", rel, errBlobLink)
	}
	return err
}

// blobErrStatus is a failed write's status: 409 for a link on the way (the
// volume holds something the API didn't make there), 404 for a missing
// directory, 500 for the rest, as before.
func blobErrStatus(err error) int {
	switch {
	case errors.Is(err, errBlobLink):
		return http.StatusConflict
	case errors.Is(err, fs.ErrNotExist):
		return http.StatusNotFound
	}
	return http.StatusInternalServerError
}
