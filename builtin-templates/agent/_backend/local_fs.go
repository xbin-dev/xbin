// local_fs.go — files on this machine, for the tools (tile mode, D342): what
// a sandbox manager's file routes give them (docs/sandbox-manager.md §Files),
// by direct I/O. stat describes a link itself; a read and a listing follow
// one; a write replaces the path atomically, keeping the mode of the file it
// replaces; an etag guards the edit's read-modify-write, up to the moment the
// new file takes the old one's place (sdk/savefile): people, other agents and
// programs save the same files. Paths arrive resolved (sbxUse.path): absolute,
// with no jail but the sandbox the process is in.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/xbin-dev/xbin/sdk/savefile"
)

// localFileErr is a file operation's error in the manager's terms, in words
// a model can act on.
func localFileErr(path string, err error) error {
	var se *sbxError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &se):
		return err
	case errors.Is(err, fs.ErrNotExist):
		return &sbxError{Refusal: "not-found", Msg: path + ": no such file or directory"}
	case errors.Is(err, fs.ErrPermission):
		return &sbxError{Refusal: "not-allowed", Msg: path + ": permission denied"}
	}
	var pe *fs.PathError
	var le *os.LinkError
	switch { // (not the temporary file's name)
	case errors.As(err, &pe):
		err = pe.Err
	case errors.As(err, &le):
		err = le.Err
	}
	return &sbxError{Refusal: "invalid", Msg: path + ": " + err.Error()}
}

func localType(fi fs.FileInfo) string {
	switch {
	case fi.Mode()&fs.ModeSymlink != 0:
		return "symlink"
	case fi.IsDir():
		return "dir"
	case fi.Mode().IsRegular():
		return "file"
	}
	return "other"
}

// localMetaTag is an etag from what stat says: modification time with
// nanoseconds, size and inode (the contract allows it). Cheap, so stat
// gives it; a whole read gives the content's hash (localContentTag).
func localMetaTag(fi fs.FileInfo) string {
	ino := uint64(0)
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		ino = st.Ino
	}
	return fmt.Sprintf("m%x-%x-%x", fi.ModTime().UnixNano(), fi.Size(), ino)
}

// localContentTag is the etag of content: its sha256, as the reference
// manager's.
func localContentTag(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])[:32]
}

func localStatOf(path string, fi fs.FileInfo) *sbxStat {
	st := &sbxStat{Path: path, Type: localType(fi), Size: fi.Size(), Mode: sbxMode(fmt.Sprintf("%04o", fi.Mode().Perm())),
		MtimeMs: fi.ModTime().UnixMilli(), ETag: localMetaTag(fi)}
	if st.Type == "symlink" {
		st.Target, _ = os.Readlink(path)
	}
	return st
}

func (e *localEnv) Stat(_ context.Context, _, path string) (*sbxStat, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, localFileErr(path, err)
	}
	return localStatOf(path, fi), nil
}

func (e *localEnv) ReadFile(_ context.Context, _, path string, offset, length, maxBytes int64) ([]byte, string, error) {
	// a fifo or a device would hold the call (an open that waits for a
	// writer, a read that never ends): files only
	if fi, err := os.Stat(path); err != nil {
		return nil, "", localFileErr(path, err)
	} else if !fi.Mode().IsRegular() && !fi.IsDir() {
		return nil, "", &sbxError{Refusal: "invalid", Msg: path + " isn't a regular file (" + fi.Mode().Type().String() + ")"}
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, "", localFileErr(path, err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, "", localFileErr(path, err)
	}
	if fi.IsDir() {
		return nil, "", &sbxError{Refusal: "invalid", Msg: path + " is a directory"}
	}
	offset = max(offset, 0)
	n := max(fi.Size()-offset, 0) // what the read returns
	if length > 0 {
		n = min(n, length)
	}
	if n > maxBytes {
		return nil, "", &sbxError{Refusal: "too-large", Msg: fmt.Sprintf("%s is over %d bytes", path, maxBytes)}
	}
	if offset > 0 {
		if _, err := f.Seek(offset, io.SeekStart); err != nil {
			return nil, "", localFileErr(path, err)
		}
	}
	lim := n
	if length <= 0 {
		lim = maxBytes + 1 // to its end, as it is now: a file growing meanwhile can't go past the cap
	}
	b, err := io.ReadAll(io.LimitReader(f, lim))
	if err != nil {
		return nil, "", localFileErr(path, err)
	}
	if int64(len(b)) > maxBytes {
		return nil, "", &sbxError{Refusal: "too-large", Msg: fmt.Sprintf("%s is over %d bytes", path, maxBytes)}
	}
	if offset == 0 && length <= 0 {
		return b, localContentTag(b), nil // the whole content: its hash
	}
	return b, localMetaTag(fi), nil
}

// localWriteStep, when set (tests), is called at each step of a write of path
// (savefile's Step…): a change made there is one made by somebody else between
// the edit's read and its write.
var localWriteStep func(path, step string)

// localWrote, when set, is told what a write replaced and with what, in the
// order the file's writes were made in (tile mode: a card's diff is its own
// call's, whoever else writes: tile_kids_files.go).
var localWrote func(ctx context.Context, path string, c tileChange)

func (e *localEnv) WriteFile(ctx context.Context, _, path string, body io.Reader, w sbxWrite) (*sbxStat, error) {
	var o savefile.Options
	if w.Mode != "" {
		v, err := strconv.ParseUint(w.Mode, 8, 32)
		if err != nil || v > 0o777 {
			return nil, &sbxError{Refusal: "invalid", Msg: "mode is octal permission bits"}
		}
		o.Dress = func(f *os.File, _ os.FileInfo) error { return f.Chmod(fs.FileMode(v)) }
	}
	if w.Mkdirs {
		dir := filepath.Dir(path)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, localFileErr(dir, err)
		}
	}
	text, err := io.ReadAll(body)
	if err != nil {
		return nil, localFileErr(path, err)
	}
	unlock, err := e.writes.lock(ctx, path) // until localWrote has been told
	if err != nil {
		return nil, err
	}
	defer unlock()
	var c tileChange
	if localWrote != nil || w.IfMatch != "" || w.IfNoneMatch {
		o.Check = func(dir savefile.Dir, name string, cur os.FileInfo) error {
			at := filepath.Join(dir.Name(), name)
			if err := localPrecondition(path, at, cur, w); err != nil {
				return err
			}
			if localWrote != nil { // the last one asked about is the one that goes
				c.old, c.had = textOf(at, cur)
				if c.was = ""; cur != nil {
					c.was = localMetaTag(cur)
				}
				c.text = c.had || cur == nil
			}
			return nil
		}
	}
	if localWriteStep != nil {
		o.At = func(step string) { localWriteStep(path, step) }
	}
	fi, err := savefile.Write(path, bytes.NewReader(text), o)
	if errors.Is(err, syscall.EISDIR) {
		return nil, &sbxError{Refusal: "invalid", Msg: path + " is a directory"}
	}
	if err != nil {
		return nil, localFileErr(path, err)
	}
	if localWrote != nil {
		c.now, c.tag = string(text), localMetaTag(fi)
		c.text = c.text && len(text) <= tileDiffMax && isTextBytes(text)
		localWrote(ctx, path, c)
	}
	return localStatOf(path, fi), nil
}

// localPrecondition refuses a write of path that w allows only over another
// file than cur (nil: none), which is at the path at by now.
func localPrecondition(path, at string, cur fs.FileInfo, w sbxWrite) error {
	if w.IfNoneMatch && cur != nil {
		return &sbxError{Refusal: "precondition", Msg: path + " exists already", ETag: localMetaTag(cur)}
	}
	if w.IfMatch == "" {
		return nil
	}
	now := ""
	if cur != nil {
		now = localTagLike(at, cur, w.IfMatch)
	}
	if now != w.IfMatch {
		return &sbxError{Refusal: "precondition", Msg: path + " changed since it was read — read it again, then edit", ETag: now}
	}
	return nil
}

// localTagLike is the current etag of path in the form want has: a
// metadata one ("m…", from a stat), or the content's hash (from a whole
// read).
func localTagLike(path string, fi fs.FileInfo, want string) string {
	if strings.HasPrefix(want, "m") || !fi.Mode().IsRegular() {
		return localMetaTag(fi)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return localContentTag(b)
}

func (e *localEnv) ListDir(_ context.Context, _, path string, limit int) (*sbxListing, error) {
	if limit <= 0 {
		limit = 1000
	}
	ents, err := os.ReadDir(path) // follows a link to a directory, as the manager's
	if err != nil {
		return nil, localFileErr(path, err)
	}
	out := &sbxListing{Path: path, Entries: []sbxDirEntry{}, Truncated: len(ents) > limit}
	for _, d := range ents {
		if len(out.Entries) >= limit {
			break
		}
		fi, err := d.Info()
		if err != nil {
			continue // gone meanwhile
		}
		ent := sbxDirEntry{Name: d.Name(), Type: localType(fi), Size: fi.Size(), MtimeMs: fi.ModTime().UnixMilli(),
			Mode: sbxMode(fmt.Sprintf("%04o", fi.Mode().Perm()))}
		if ent.Type == "symlink" {
			ent.Target, _ = os.Readlink(filepath.Join(path, d.Name()))
		}
		out.Entries = append(out.Entries, ent)
	}
	return out, nil
}
