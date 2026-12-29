package builtins

// tilefs.go — an installed unit's files, read and written as the files at
// their paths and nothing else. The tile's writers (its sandboxes, its
// terminal) control what is there: a symbolic link (to a home's
// credentials, to another tile's backend), a FIFO (which blocks a reader,
// and tells the writer when xbind reads), a directory where a file was.
// xbind reads to compare, to merge and to put in a proposal's series that
// the tile's readers can fetch — so it never follows a link, never opens a
// FIFO, never reads more than maxTileFile; such a file is a conflict, said
// by path ("apps/chat/index.html is a symbolic link: not read"), and no
// update writes it. It writes beneath the tile without following a link on
// the way (fsutil.WriteIn, fsutil.RemoveIn), one file at a time through a
// temporary file that takes its place, and — where it read the file to
// decide — only while the file is still what it read: what somebody saved
// up to the very moment it takes the place stays.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/xbin-dev/xbin/internal/fsutil"
)

// maxTileFile bounds a file an update reads from a tile.
const maxTileFile = 32 << 20

// tileFile is one installed file as an update reads it: its bytes, absent,
// or refused (a link, not a regular file, too large) with why.
type tileFile struct {
	data    []byte
	hash    string // sha of data (hashTile: of the file, streamed, data nil)
	present bool
	refused string // "is a symbolic link" … ("" when read or absent)
}

// stamp is what a write checks the file is still: its hash, "-" when
// absent, or the refusal.
func (f tileFile) stamp() string {
	switch {
	case f.refused != "":
		return "!" + f.refused
	case !f.present:
		return "-"
	}
	return f.hash
}

// openTile opens installPath/rel beneath root (the workspace) with no
// link on the way (none at all: an in-tree one is refused too), a regular
// file of at most maxTileFile; or says it is absent, or why not.
func openTile(root, installPath, rel string) (*os.File, os.FileInfo, tileFile) {
	full := path.Join(installPath, rel)
	f, err := fsutil.OpenNoSymlinks(root, full)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, tileFile{}
		}
		return nil, nil, tileFile{refused: whyNot(root, full, err)}
	}
	fi, err := f.Stat()
	var why string
	switch {
	case err != nil:
		why = "can't be read (" + err.Error() + ")"
	case fi.IsDir():
		why = whyDir
	case fi.Size() > maxTileFile:
		why = whyLarge()
	}
	if why != "" {
		f.Close()
		return nil, nil, tileFile{refused: why}
	}
	return f, fi, tileFile{present: true}
}

// readTile reads installPath/rel (openTile).
func readTile(root, installPath, rel string) tileFile {
	f, _, tf := openTile(root, installPath, rel)
	if f == nil {
		return tf
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxTileFile+1))
	switch {
	case err != nil:
		return tileFile{refused: "can't be read (" + err.Error() + ")"}
	case len(data) > maxTileFile:
		return tileFile{refused: whyLarge()}
	}
	return tileFile{data: data, hash: sha(data), present: true}
}

// Why a file is refused, as openTile and stampIn say it alike.
const (
	whyDir        = "is a directory"
	whyLink       = "is a symbolic link"
	whyNotRegular = "is not a regular file (a FIFO, a socket or a device)"
)

func whyLarge() string { return fmt.Sprintf("is larger than %d MiB", maxTileFile>>20) }

// stampIn is the stamp of the file name in dir, which fi describes (nil:
// there is none), as readTile stamps the same file by its path: what a
// write asks as the new file takes its place (stillIs).
func stampIn(dir *os.Root, name string, fi os.FileInfo) string {
	switch {
	case fi == nil:
		return tileFile{}.stamp()
	case fi.Mode()&os.ModeSymlink != 0:
		return tileFile{refused: whyLink}.stamp()
	case fi.IsDir():
		return tileFile{refused: whyDir}.stamp()
	case !fi.Mode().IsRegular():
		return tileFile{refused: whyNotRegular}.stamp()
	}
	f, err := dir.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return tileFile{refused: "can't be read (" + err.Error() + ")"}.stamp()
	}
	defer f.Close()
	if nfi, err := f.Stat(); err != nil || !os.SameFile(fi, nfi) {
		return tileFile{refused: "was replaced"}.stamp()
	}
	return hashOf(f).stamp()
}

// stillIs accepts full while it is what want stamps (nil for "": whatever
// it is), else says it changed.
func stillIs(full, want string) fsutil.Check {
	if want == "" {
		return nil
	}
	return func(dir *os.Root, name string, fi os.FileInfo) error {
		if stampIn(dir, name, fi) != want {
			return &ChangedError{Path: full}
		}
		return nil
	}
}

// hashTile is readTile's stamp without holding the file: its hash,
// streamed (a listing reads every managed file; re-review, L6).
func hashTile(root, installPath, rel string) tileFile {
	f, _, tf := openTile(root, installPath, rel)
	if f == nil {
		return tf
	}
	defer f.Close()
	return hashOf(f)
}

// hashOf is the regular file f as hashTile says it.
func hashOf(f *os.File) tileFile {
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, maxTileFile+1))
	switch {
	case err != nil:
		return tileFile{refused: "can't be read (" + err.Error() + ")"}
	case n > maxTileFile:
		return tileFile{refused: whyLarge()}
	}
	return tileFile{hash: "sha256:" + hex.EncodeToString(h.Sum(nil)), present: true}
}

// whyNot words an open's refusal of full (workspace-relative).
func whyNot(root, full string, err error) string {
	switch {
	case errors.Is(err, fsutil.ErrEscapes), errors.Is(err, syscall.ELOOP):
		if fi, lerr := os.Lstat(filepath.Join(root, filepath.FromSlash(full))); lerr == nil && fi.Mode()&os.ModeSymlink != 0 {
			return whyLink
		}
		return "is beneath a symbolic link"
	case errors.Is(err, fsutil.ErrNotRegular):
		return whyNotRegular
	case errors.Is(err, syscall.ENOTDIR):
		return "is beneath a file where a directory belongs"
	}
	return "can't be read (" + err.Error() + ")"
}

// refusedNote is how a refused file is said.
func refusedNote(installPath, rel, why string) string {
	return installPath + "/" + rel + " " + why + ": not read, and no update writes it"
}

// hasTile reports whether anything at all is at installPath/rel (a link
// too), without following one on the way.
func hasTile(root, installPath, rel string) bool {
	f, err := fsutil.OpenNoSymlinks(root, path.Join(installPath, rel))
	if err == nil {
		f.Close()
		return true
	}
	return !errors.Is(err, os.ErrNotExist)
}

// beforeWrite, when set (tests only), runs as a write or a removal of a
// file begins: what a tile's writer may do while an update is between
// reading a file and writing it.
var beforeWrite func(full string)

// ChangedError says a file changed between the update reading it and
// writing it: the update stopped there, writing nothing more.
type ChangedError struct{ Path string }

func (e *ChangedError) Error() string {
	return e.Path + " changed while the update was being written: it stopped there and wrote nothing more — look again and update again"
}

// writeTile writes data as installPath/rel: parents made beneath the
// workspace with no link on the way, a temporary file beside it that takes
// its place (a link there is replaced, never followed). want, when not "",
// is the stamp the decision read: a file that is no longer that — now, or
// when the new file takes its place — is left as it is (*ChangedError). A
// file already holding data is not written.
func writeTile(root, installPath, rel string, data []byte, want string, exec bool) (bool, error) {
	full := path.Join(installPath, rel)
	if beforeWrite != nil {
		beforeWrite(full)
	}
	if want != "" {
		now := readTile(root, installPath, rel)
		if now.stamp() != want {
			return false, &ChangedError{Path: full}
		}
		if now.present && string(now.data) == string(data) {
			return false, nil
		}
	}
	// the file's mode: an existing regular file keeps its permission bits
	// (never setuid, setgid or sticky — Perm has none of them); a new one is
	// 0644, or 0755 where its source is executable (re-review, L4). The
	// write itself is fsutil.WriteIn's, which the tile window's editor
	// shares (PUT /code/file, D285).
	perm := os.FileMode(0o644)
	if exec {
		perm = 0o755
	}
	err := fsutil.WriteIn(root, full, data, fsutil.WriteInOpts{Perm: perm, Mkdir: true, Check: stillIs(full, want)})
	var ce *ChangedError
	switch {
	case err == nil:
		return true, nil
	case errors.As(err, &ce):
		return false, ce
	case errors.Is(err, syscall.EISDIR):
		return false, fmt.Errorf("%s is a directory: not written", full)
	}
	return false, writeErr(full, err)
}

// removeTile removes installPath/rel (a link itself, never what it names),
// when it is still what the decision read (want, when not "").
func removeTile(root, installPath, rel, want string) error {
	full := path.Join(installPath, rel)
	if beforeWrite != nil {
		beforeWrite(full)
	}
	if want != "" && readTile(root, installPath, rel).stamp() != want {
		return &ChangedError{Path: full}
	}
	err := fsutil.RemoveIn(root, full, stillIs(full, want))
	var ce *ChangedError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &ce):
		return ce
	case errors.Is(err, syscall.EISDIR):
		return fmt.Errorf("%s is a directory: not removed", full)
	}
	return writeErr(full, err)
}

// writeErr words a write's refusal of full.
func writeErr(full string, err error) error {
	switch {
	case errors.Is(err, fsutil.ErrEscapes), errors.Is(err, syscall.ELOOP):
		return fmt.Errorf("%s is beneath a symbolic link: not written", full)
	case errors.Is(err, syscall.ENOTDIR):
		return fmt.Errorf("%s is beneath a file where a directory belongs: not written", full)
	}
	return fmt.Errorf("%s: %w", full, err)
}

// nestedIn is the directory of a component of its own (a manifest or a
// page of its own, which the unit doesn't ship) that rel lies in beneath
// installPath, or "": an update writes in the unit's own files only, never
// in a tile nested in it, which may be someone else's.
func nestedIn(root, installPath, rel string, ships func(rel string) bool) string {
	dir := path.Dir(rel)
	var dirs []string
	for dir != "." && dir != "/" && dir != "" {
		dirs = append([]string{dir}, dirs...)
		dir = path.Dir(dir)
	}
	for _, d := range dirs {
		for _, f := range []string{"xbin.json", "index.html"} {
			if ships(d + "/" + f) {
				continue
			}
			f, _, tf := openTile(root, installPath, d+"/"+f) // presence only: a nested tile's files are never read
			if f != nil {
				f.Close()
			}
			if tf.present || tf.refused != "" && !strings.HasPrefix(tf.refused, "is beneath") {
				return installPath + "/" + d
			}
		}
	}
	return ""
}

// leftAlone is why an update leaves installPath/rel as it is ("" when it
// may write it), and the file as read: a file in a nested component (never
// read: its tile may be someone else's, re-review L2) or beneath a link —
// or, but for a replace (which puts a regular file in place of a link, a
// FIFO or the like, never following it, and says so), one that isn't a
// regular file it could read. hashOnly: the file's hash, streamed, not its
// bytes.
func leftAlone(root, installPath, rel string, ships func(string) bool, replace, hashOnly bool) (string, tileFile) {
	if n := nestedIn(root, installPath, rel, ships); n != "" {
		return nestedNote(installPath, rel, n), tileFile{}
	}
	read := readTile
	if hashOnly {
		read = hashTile
	}
	tf := read(root, installPath, rel)
	switch {
	case tf.refused == "":
	case !replace, strings.HasPrefix(tf.refused, "is beneath"), tf.refused == "is a directory":
		return refusedNote(installPath, rel, tf.refused), tf
	}
	return "", tf
}

// shipsOf is "the unit ships rel": a file of upstream's (theirs) or of the
// recorded base.
func shipsOf(theirs map[string][]byte, base map[string]string) func(string) bool {
	return func(rel string) bool {
		_, a := theirs[rel]
		_, b := base[rel]
		return a || b
	}
}

// nestedNote is how a file in a nested component is said.
func nestedNote(installPath, rel, nested string) string {
	return installPath + "/" + rel + " is inside " + nested + ", a component of its own: no update of " + installPath + " writes in it"
}

// writtenSoFar adds to err the files written before it.
func writtenSoFar(err error, written []string) error {
	if err == nil || len(written) == 0 {
		return err
	}
	return fmt.Errorf("%w (written before it stopped: %s)", err, strings.Join(written, ", "))
}
