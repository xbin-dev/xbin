// local_fs.go — files on this machine, for the tools (tile mode, D342): what
// a sandbox manager's file routes give them (docs/sandbox-manager.md §Files),
// by direct I/O. stat describes a link itself; a read and a listing follow
// one; a write replaces the path atomically — a temporary file in the same
// directory, renamed into place — keeping the mode of the file it replaces;
// an etag guards the edit's read-modify-write. Paths arrive resolved
// (sbxUse.path): absolute, with no jail but the sandbox the process is in.
package main

import (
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
	if errors.As(err, &pe) {
		err = pe.Err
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

// localBeforeWrite, when set (tests), runs inside WriteFile before its
// precondition is checked: a change made there is one made by somebody else
// between the edit's read and its write.
var localBeforeWrite func(path string)

// localWrote, when set, is told what a write replaced and with what, each
// text read under the lock the file was replaced under (tile mode: a card's
// diff is its own call's, whoever else writes: tile_kids_files.go). Not for
// a file a diff can't show.
var localWrote func(ctx context.Context, path string, c tileChange)

func (e *localEnv) WriteFile(ctx context.Context, _, path string, body io.Reader, w sbxWrite) (*sbxStat, error) {
	mode := fs.FileMode(0o644)
	if w.Mode != "" {
		v, err := strconv.ParseUint(w.Mode, 8, 32)
		if err != nil || v > 0o777 {
			return nil, &sbxError{Refusal: "invalid", Msg: "mode is octal permission bits"}
		}
		mode = fs.FileMode(v)
	}
	dir := filepath.Dir(path)
	if w.Mkdirs {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, localFileErr(dir, err)
		}
	}
	// the new content first, beside the file (a rename never crosses a
	// filesystem); the check and the rename after it are one step
	base := filepath.Base(path)
	if len(base) > 64 { // a name near the filesystem's 255 bytes must still have a temporary one
		base = strings.ToValidUTF8(base[:64], "")
	}
	tmp, err := os.CreateTemp(dir, "."+base+".tmp-*")
	if err != nil {
		return nil, localFileErr(path, err)
	}
	done := false
	defer func() {
		if !done {
			_ = os.Remove(tmp.Name())
		}
	}()
	_, err = io.Copy(tmp, body)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return nil, localFileErr(path, err)
	}
	e.wmu.Lock()
	defer e.wmu.Unlock()
	if localBeforeWrite != nil {
		localBeforeWrite(path)
	}
	cur, statErr := os.Lstat(path)
	if statErr != nil && !errors.Is(statErr, fs.ErrNotExist) {
		return nil, localFileErr(path, statErr)
	}
	if cur != nil && cur.IsDir() {
		return nil, &sbxError{Refusal: "invalid", Msg: path + " is a directory"}
	}
	if w.IfNoneMatch && cur != nil {
		return nil, &sbxError{Refusal: "precondition", Msg: path + " exists already", ETag: localMetaTag(cur)}
	}
	if w.IfMatch != "" {
		now := ""
		if cur != nil {
			now = localTagLike(path, cur, w.IfMatch)
		}
		if now != w.IfMatch {
			return nil, &sbxError{Refusal: "precondition", Msg: path + " changed since it was read — read it again, then edit", ETag: now}
		}
	}
	if w.Mode == "" && cur != nil && cur.Mode().IsRegular() {
		mode = cur.Mode().Perm() // a replaced file keeps its mode
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		return nil, localFileErr(path, err)
	}
	var was tileChange
	if localWrote != nil {
		was.old, was.had = textOf(path, cur)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return nil, localFileErr(path, err)
	}
	done = true
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, localFileErr(path, err)
	}
	if localWrote != nil {
		was.now, was.text = textOf(path, fi)
		was.text = was.text && (was.had || cur == nil)
		localWrote(ctx, path, was)
	}
	return localStatOf(path, fi), nil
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
