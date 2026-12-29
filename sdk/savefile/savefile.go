// Package savefile saves a file that others save too: a person in the tile
// window's editor, a coding agent, a shell, another process of the tile.
//
// To compare a file with what was read and then rename a new one over it
// loses what somebody saved between the two, without a word. Write puts the
// new file in the old one's place in one step, looks at what came out from
// under it, and puts that back when it isn't what Options.Check accepted:
//
//	was, err := os.ReadFile(p)
//	…
//	_, err = savefile.Write(p, bytes.NewReader(change(was)), savefile.Options{Check: savefile.Still(was)})
//	if errors.Is(err, savefile.ErrChanged) {
//		// somebody saved it meanwhile, and theirs is there: read it again
//	}
//
// Whoever reads the file finds the old one or the new one, never a part, and
// the new one is on the disk before the old one goes away. Standard library
// only, like the rest of the SDK.
package savefile

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// ErrChanged is Still's refusal: the file is not what it was.
var ErrChanged = errors.New("somebody else changed the file")

// Options says how Write and WriteIn write.
type Options struct {
	// Mode is a new file's permission bits (0: 0644). A file that is replaced
	// hands on its own.
	Mode os.FileMode
	// Check is asked whether what is there may be replaced: before anything
	// is written, again just before the new file takes the name, and a last
	// time of the file that then came out from under it. Only what it
	// accepted is ever thrown away. Its error stops the write, leaves what was
	// there where it was, and is returned as it is. Without a Check whatever
	// is there is replaced.
	Check Check
	// Dress, when set, gives the new file its mode and its owner in place of
	// Mode: f is the new file, open, and was what it replaces (nil: nothing).
	// It is asked again when that one's change before the new one is there.
	Dress func(f *os.File, was os.FileInfo) error
	// At, for a test, is called at each step of the write (Step…): what it
	// does then is what another program does at that moment.
	At func(step string)
}

// Check is the question Options.Check asks: may the file name in dir be
// replaced? now is its Lstat, a link's own and never that of what it names,
// or nil while nothing is there. The file is read through dir by name, which
// is not always the name that was given: it may have come out already.
type Check func(dir Dir, name string, now os.FileInfo) error

// Dir is the directory a file is saved in. An *os.Root is one (since Go
// 1.25), and keeps to its directory whatever is renamed or linked onto its
// path meanwhile.
type Dir interface {
	Name() string // its path, for errors
	OpenFile(name string, flag int, perm os.FileMode) (*os.File, error)
	Lstat(name string) (os.FileInfo, error)
	Rename(from, to string) error
	Remove(name string) error
}

// Write puts what body holds at path and answers what it wrote: its size, its
// time and which file it is (its Name is the one it was written under). A link
// at path is replaced, never followed; a directory there is refused (EISDIR);
// one on the way to it is not made. When body ends in an error nothing has
// changed, and that error is returned as it is.
func Write(path string, body io.Reader, o Options) (os.FileInfo, error) {
	dir, name := filepath.Split(path)
	if dir == "" {
		dir = "."
	}
	return WriteIn(byPath(filepath.Clean(dir)), name, body, o)
}

// WriteIn is Write of the file name in a directory that is held open.
func WriteIn(dir Dir, name string, body io.Reader, o Options) (os.FileInfo, error) {
	p, err := newPlacing(dir, name, o)
	if err != nil {
		return nil, err
	}
	defer p.close()
	return p.write(body)
}

// RemoveIn removes the file name in dir (a link itself, never what it names)
// when o.Check accepts it: it is taken away under another name first, looked
// at again, and put back when it is no longer what Check accepted. A file that
// isn't there is no error; a directory is refused (EISDIR).
func RemoveIn(dir Dir, name string, o Options) error {
	p, err := newPlacing(dir, name, o)
	if err != nil {
		return err
	}
	defer p.close()
	return p.remove()
}

// Still accepts the file while it holds exactly was, or, when was is nil,
// while there is none; ErrChanged otherwise.
func Still(was []byte) Check {
	return func(dir Dir, name string, now os.FileInfo) error {
		if now == nil && was == nil {
			return nil
		}
		if now == nil || was == nil || !now.Mode().IsRegular() || now.Size() != int64(len(was)) {
			return ErrChanged
		}
		f, err := dir.OpenFile(name, openStill, 0)
		if err != nil {
			return err
		}
		defer f.Close()
		b, err := io.ReadAll(io.LimitReader(f, int64(len(was))+1))
		if err == nil && !bytes.Equal(b, was) {
			err = ErrChanged
		}
		return err
	}
}

// tempName is a new name for a file beside name: what no one can guess
// beforehand.
func tempName(name string) string {
	var rnd [8]byte
	_, _ = rand.Read(rnd[:])
	return "." + tempStem(name) + "." + hex.EncodeToString(rnd[:]) + ".tmp"
}

// tempStem is what a temporary name holds of name: all of it, unless the
// longest name a file system takes (255 bytes) would then not do.
func tempStem(name string) string {
	if len(name) > 200 {
		return strings.ToValidUTF8(name[:200], "")
	}
	return name
}

// tempOf is the stem of the name a temporary file was made beside, or "" for
// any other file: ".<stem>.<16 hex digits>.tmp".
func tempOf(base string) string {
	s, ok := strings.CutPrefix(base, ".")
	if ok {
		s, ok = strings.CutSuffix(s, ".tmp")
	}
	i := strings.LastIndexByte(s, '.')
	if !ok || i < 1 || len(s)-i-1 != 16 {
		return ""
	}
	if _, err := hex.DecodeString(s[i+1:]); err != nil {
		return ""
	}
	return s[:i]
}

// IsTemp reports whether base is the name of a temporary file of this
// package's: a write under way, or what one that was killed left (the next
// write of the same file removes it once it is an hour old). Whoever lists or
// watches the directory passes it over.
func IsTemp(base string) bool { return tempOf(base) != "" }

// byPath is a directory by its path.
type byPath string

func (d byPath) Name() string             { return string(d) }
func (d byPath) at(name string) string    { return filepath.Join(string(d), name) }
func (d byPath) Remove(name string) error { return os.Remove(d.at(name)) }

func (d byPath) OpenFile(name string, flag int, perm os.FileMode) (*os.File, error) {
	return os.OpenFile(d.at(name), flag, perm)
}
func (d byPath) Lstat(name string) (os.FileInfo, error) { return os.Lstat(d.at(name)) }
func (d byPath) Rename(from, to string) error           { return os.Rename(d.at(from), d.at(to)) }

// isDir is the refusal of a directory where a file is to be written.
func isDir(op string, dir Dir, name string) error {
	return &os.PathError{Op: op, Path: filepath.Join(dir.Name(), name), Err: syscall.EISDIR}
}
