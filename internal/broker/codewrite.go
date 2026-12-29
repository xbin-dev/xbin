package broker

// codewrite.go — a tile's files written from the tile window's editor
// (PUT /code/file, D285), and what the code view reads beside a file to
// edit it: its revision and ETag, whether the reader may write it, and the
// file as committed at HEAD (GET /code/file's rev, writable and at=head).
//
// Who edits: a person — their own session, app or device, or the owner
// token — with terminal level on the tile the file lies in, the level a
// shell in that directory needs: whoever can change a tile's code through
// its terminal can change it here, and nobody else gains that power (a
// noTerminal account is capped at write and edits nothing). Never a tile's
// credential (its frame, backend, terminal or agent session), a view-as or
// preview session, a person's workspace agent acting for them, or an LLM
// key.
//
// How: xbind writes a tree its sandboxes write, so every step of the path
// is the tile writers' to replace while the call runs. The file is written
// as fsutil.WriteIn writes (the builtin update's write, shared): its
// directory reached with no link on the way and held open, the bytes into
// a temporary file beside it that takes its place; nothing at the target but
// a regular file is ever replaced (a link, a FIFO, a socket, a device or a
// directory there is refused), and the file read to check the write's
// precondition is the one the held directory names — and, once more, the
// one that came out: a save by an agent or a shell in that very moment goes
// back to its place, and the editor is told as of any other. The bytes are
// written as sent: the editor keeps a file's line endings.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/util"
)

// codeWriteDocs is the page a write's refusal points at.
const codeWriteDocs = "/docs/protocol/code.md"

// codeWriteBody bounds a PUT /code/file body: the content's 512 KiB as
// JSON escapes it (a control character is six bytes there), with room for
// the rest.
const codeWriteBody = 4 << 20

// codeHashMax bounds what is read of a file only to say its rev: a file
// past it (no editor holds one — the view reads 512 KiB) has none to name.
const codeHashMax = 32 << 20

// codeRevRE is a rev as GET /code/file answers it.
var codeRevRE = regexp.MustCompile(`^[0-9a-f]{64}$`)

// beforeCodeWrite, when set (tests only), runs inside a write each time the
// target was looked at and is about to be read: what a tile's writer may do
// meanwhile (between that and the write itself: fsutil.SetSwapHookForTests).
var beforeCodeWrite func(full string)

// codeRev is a file's rev: the lowercase hex SHA-256 of its bytes.
func codeRev(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// codeEditor reports whether p is someone who edits code at all: a person
// acting as themselves (a session, the app, a device, the owner token).
func codeEditor(p auth.Principal) bool {
	return p.Component == "" && !p.ReadOnly() && p.Agent == "" && p.Via != "delegate" && p.Via != "llm" &&
		(p.UserID != "" || p.Owner)
}

// codeNoEdit names the directories nothing is edited in, at any depth: a
// repository's own, xbind's, installed packages, and a tile's data — what
// the tree leaves out (apiCodeTree), and xbind's.
var codeNoEdit = map[string]bool{".git": true, ".xbin": true, "node_modules": true, "data": true}

// codeRefusal is a write's refusal: status, the refusal's word for the
// editor, the words for the person, and — for "changed" and "exists" —
// the file's rev now ("" when it is gone).
type codeRefusal struct {
	status  int
	refusal string
	msg     string
	rev     *string
}

func (e *codeRefusal) Error() string { return e.msg }

func (e *codeRefusal) write(w http.ResponseWriter) {
	out := map[string]any{"error": e.msg, "refusal": e.refusal, "docs": codeWriteDocs}
	if e.rev != nil {
		out["rev"] = *e.rev
	}
	server.WriteJSON(w, e.status, out)
}

func refuseCode(status int, refusal, msg string) *codeRefusal {
	return &codeRefusal{status: status, refusal: refusal, msg: msg}
}

// codeFileRel is a write's or a HEAD read's file= as a clean path in the
// component ("" with a 400 when it is no file's path).
func codeFileRel(rel string) (string, *codeRefusal) {
	_, clean, err := util.SafeJoin("/", rel)
	if err != nil || clean == "" || strings.ContainsAny(clean, "\x00") {
		return "", refuseCode(http.StatusBadRequest, "path", "bad file path")
	}
	return clean, nil
}

// codeWriteRefusal is why p may not write comp/clean (nil: it may) — the
// rule of the header above, decided on the registered tile the file lies
// in (a nested tile's own, when it lies in one: registry TreeOf), and the
// directories nothing is edited in.
func (b *Broker) codeWriteRefusal(p auth.Principal, comp, clean string) *codeRefusal {
	if !codeEditor(p) {
		why := "editing a tile's files is a person's own act, with terminal level on the tile: a tile's credentials, a terminal's or agent session's token, a person's workspace agent and an LLM key can't"
		if p.ReadOnly() {
			why = "read-only: you are viewing the workspace as another user — exit the view to edit"
		}
		return refuseCode(http.StatusForbidden, "access", why)
	}
	full := path.Join(comp, clean)
	t := b.Reg.TreeOf(full)
	switch {
	case t.Inert != nil:
		return refuseCode(http.StatusNotFound, "access", "no such component: "+comp)
	case t.Tile == "":
		return refuseCode(http.StatusNotFound, "access", full+" lies in no tile: only a tile's files are edited here")
	}
	if err := sealedNone(t.Tile, sealedNoEdit); err != nil {
		return refuseCode(http.StatusBadRequest, "sealed", err.Error())
	}
	if spec, unfilled := b.unfilledTile(t.Tile); unfilled {
		// whoever asks: the tile has no files of its own, its code is its
		// repository's (D288)
		return refuseCode(http.StatusConflict, deployments.RefusalImported, importedNoEdit(t.Tile, spec))
	}
	if !p.CanTerminalTile(t.Tile) {
		return refuseCode(http.StatusForbidden, "access", "editing "+t.Tile+"'s files needs terminal level on it (the level a shell there needs): ask its owner or an admin")
	}
	// the file's path in its tile, whichever directory of it comp names
	// (component=apps/x/data&file=db.json is apps/x's data/db.json); a
	// tile's own path may hold such a name (apps/data), and the tile itself
	// (clean "": codeTreeReadonly) is no path in it
	rel := ""
	if full != t.Tile {
		rel = strings.TrimPrefix(full, t.Tile+"/")
	}
	for _, part := range strings.Split(rel, "/") {
		if codeNoEdit[part] {
			return refuseCode(http.StatusForbidden, "path", full+" is under "+part+"/: files there are not edited here (a repository's own, xbind's, installed packages or the tile's data)")
		}
	}
	return nil
}

// codeTreeReadonly is GET /code/tree's writable, as the word for why not:
// "" when its caller could write files in comp now — make a new one, change
// one there (the rule of codeWriteRefusal, for the directory itself: a
// person with terminal level on its tile, comp not in a directory nothing
// is edited in) — else that refusal's word (access, path, sealed,
// imported). What the tree's New file and the assistant's edits are offered
// by (D287); each file still answers its own (codeFileReadonly).
func (b *Broker) codeTreeReadonly(p auth.Principal, comp string) string {
	if ref := b.codeWriteRefusal(p, comp, ""); ref != nil {
		return ref.refusal
	}
	return ""
}

// codeFileReadonly is GET /code/file's writable, as the word for why not:
// "" when its caller could PUT the file it just read (fi, data) now — a
// writer (codeWriteRefusal: else its word), a file the editor can hold (its
// bytes are text the answer's content carries as they are, valid UTF-8:
// else "binary"), and one the write takes as it is: a regular file at its
// own path with no link on the way (the read follows a link that stays in
// the tile; the write never does: else "notfile").
func (b *Broker) codeFileReadonly(p auth.Principal, comp, clean string, fi os.FileInfo, data []byte) string {
	if ref := b.codeWriteRefusal(p, comp, clean); ref != nil {
		return ref.refusal
	}
	if !utf8.Valid(data) {
		return "binary"
	}
	f, err := fsutil.OpenNoSymlinks(b.Reg.Root, path.Join(comp, clean))
	if err != nil {
		return "notfile"
	}
	defer f.Close()
	if nfi, err := f.Stat(); err != nil || !nfi.Mode().IsRegular() || !os.SameFile(fi, nfi) {
		return "notfile"
	}
	return ""
}

// etagMatches reports whether an If-None-Match header names the strong
// ETag of rev (or is "*"): a weak validator compares by its opaque part,
// as If-None-Match does.
func etagMatches(header, rev string) bool {
	for _, v := range strings.Split(header, ",") {
		v = strings.TrimPrefix(strings.TrimSpace(v), "W/")
		if v == "*" || v == `"`+rev+`"` {
			return true
		}
	}
	return false
}

// PUT /code/file?component=<path>&file=<rel> {content, base} — write one
// file of a tile (D285; docs/protocol/code.md). base is the rev the editor
// read: the write is made only while the file is still that (409
// "changed" with the file's rev now, "" when it is gone); base "" creates
// a file that must not exist (409 "exists"), with its directories. A
// write of what the file already holds writes nothing.
func (b *Broker) apiCodeFileWrite(w http.ResponseWriter, r *http.Request) {
	comp := strings.Trim(r.URL.Query().Get("component"), "/")
	if sealedRefused(w, sealedNone(comp, sealedNoEdit)) {
		return
	}
	if util.QueryTileQualified(comp, func(c string) bool { _, ok := b.Reg.Component(c); return ok }) {
		refuseCode(http.StatusBadRequest, "checkpoint", "a tile deployment's code is a checkpoint, never edited: edit the tile's own files (component=<tile>) and deploy them — "+util.QueryRefMsg).write(w)
		return
	}
	comp, _, ok := b.component(w, r)
	if !ok {
		return
	}
	clean, ref := codeFileRel(r.URL.Query().Get("file"))
	if ref == nil {
		ref = b.codeWriteRefusal(auth.PrincipalOf(r), comp, clean)
	}
	if ref != nil {
		ref.write(w)
		return
	}
	var body struct {
		Content *string `json:"content"`
		Base    *string `json:"base"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, codeWriteBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			refuseCode(http.StatusRequestEntityTooLarge, "size", fmt.Sprintf("a file written here is at most %d KiB", maxFileBytes>>10)).write(w)
			return
		}
		refuseCode(http.StatusBadRequest, "body", "need {content, base}: base is the rev you read (\"\" to create the file)").write(w)
		return
	}
	switch {
	case body.Content == nil || body.Base == nil:
		refuseCode(http.StatusBadRequest, "body", "need {content, base}: base is the rev you read (\"\" to create the file)").write(w)
		return
	case *body.Base != "" && !codeRevRE.MatchString(*body.Base):
		refuseCode(http.StatusBadRequest, "body", "base is a rev as GET /code/file answers it (64 lowercase hex digits), or \"\" to create the file").write(w)
		return
	case len(*body.Content) > maxFileBytes:
		refuseCode(http.StatusRequestEntityTooLarge, "size", fmt.Sprintf("a file written here is at most %d KiB", maxFileBytes>>10)).write(w)
		return
	case strings.IndexByte(*body.Content, 0) >= 0:
		refuseCode(http.StatusBadRequest, "binary", "the content holds a NUL byte: a binary file isn't written here").write(w)
		return
	}
	data, base := []byte(*body.Content), *body.Base
	rev := codeRev(data)
	full := path.Join(comp, clean)
	errUnchanged := errors.New("unchanged")
	err := fsutil.WriteIn(b.Reg.Root, full, data, fsutil.WriteInOpts{
		Perm:  0o644,
		Mkdir: base == "", // only a creation makes directories: a write over a file that is gone makes nothing
		Check: func(dir *os.Root, name string, fi os.FileInfo) error {
			if beforeCodeWrite != nil {
				beforeCodeWrite(full)
			}
			if fi != nil && !fi.Mode().IsRegular() {
				return refuseCode(http.StatusConflict, "notfile", full+" "+notFileWords(fi)+": not written")
			}
			now := ""
			if fi != nil {
				now = codeRevIn(dir, name, fi)
			}
			switch {
			case base == "" && fi != nil:
				ref := refuseCode(http.StatusConflict, "exists", full+" exists: read it, and write it with its rev as base")
				ref.rev = &now
				return ref
			case base != "" && (fi == nil || now != base):
				ref := refuseCode(http.StatusConflict, "changed", full+" changed since you read it: read it again")
				ref.rev = &now
				return ref
			case base != "" && rev == base:
				return errUnchanged
			}
			return nil
		},
	})
	var cr *codeRefusal
	switch {
	case err == nil, errors.Is(err, errUnchanged):
		server.WriteJSON(w, http.StatusOK, map[string]any{"path": clean, "rev": rev, "size": len(data)})
	case errors.As(err, &cr):
		cr.write(w)
	case base != "" && errors.Is(err, os.ErrNotExist): // its directory is gone: so is the file
		gone := ""
		ref := refuseCode(http.StatusConflict, "changed", full+" changed since you read it: read it again")
		ref.rev = &gone
		ref.write(w)
	case errors.Is(err, fsutil.ErrEscapes), errors.Is(err, syscall.ELOOP):
		refuseCode(http.StatusConflict, "notfile", full+" is beneath a symbolic link: not written").write(w)
	case errors.Is(err, syscall.ENOTDIR):
		refuseCode(http.StatusConflict, "notfile", full+" is beneath a file where a directory belongs: not written").write(w)
	case errors.Is(err, syscall.EISDIR):
		refuseCode(http.StatusConflict, "notfile", full+" is a directory: not written").write(w)
	default:
		server.WriteError(w, http.StatusInternalServerError, "writing "+full+": "+err.Error(), codeWriteDocs)
	}
}

// notFileWords says what is at a target that isn't a regular file.
func notFileWords(fi os.FileInfo) string {
	switch m := fi.Mode(); {
	case m&os.ModeSymlink != 0:
		return "is a symbolic link"
	case m.IsDir():
		return "is a directory"
	}
	return "is not a regular file (a FIFO, a socket or a device)"
}

// codeRevIn is the rev of the regular file name in dir that fi describes,
// read through dir (the directory the write holds) — "" when what opens
// there now is another file (it was swapped meanwhile) or it is past
// codeHashMax. The open never blocks (a FIFO swapped in), and a link
// swapped in is never what is hashed: it is another file.
func codeRevIn(dir *os.Root, name string, fi os.FileInfo) string {
	f, err := dir.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return ""
	}
	defer f.Close()
	if nfi, err := f.Stat(); err != nil || !nfi.Mode().IsRegular() || !os.SameFile(fi, nfi) {
		return ""
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, codeHashMax+1))
	if err != nil || n > codeHashMax {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

// codeFileAtHead answers GET /code/file?…&at=head: the file as committed
// at the component's repository's HEAD, read by git confined (D78) — `git
// cat-file blob HEAD:./<path>`, the path relative to the component's
// directory and a path to git, never an option or a revision expression
// (everything after "HEAD:" is the path, and the argument starts with
// "HEAD"). {path, at, content, rev} | {…, absent} (not in HEAD, or no
// commit yet) | {…, norepo} (the component is no repository) | {…,
// binary|truncated, size}.
func (b *Broker) codeFileAtHead(w http.ResponseWriter, r *http.Request, rel, dir string) {
	clean, bad := codeFileRel(rel)
	if bad != nil {
		server.WriteError(w, http.StatusBadRequest, "bad file path")
		return
	}
	out := map[string]any{"path": rel, "at": "head"}
	if !isRepo(dir) {
		out["norepo"] = true
		server.WriteJSON(w, http.StatusOK, out)
		return
	}
	spec := "HEAD:./" + clean
	blob, err := confine.GitBytes(r.Context(), confine.Cmd{Root: b.Reg.Root, Dir: dir, ReadOnlyDir: true, MaxOutput: maxFileBytes + 1, Truncate: true},
		"cat-file", "blob", spec)
	if _, isExit := confine.ExitCode(err); isExit {
		out["absent"] = true // not in HEAD, not a file there, or no commit yet: git's "no"
		server.WriteJSON(w, http.StatusOK, out)
		return
	}
	if err != nil {
		server.WriteError(w, http.StatusServiceUnavailable, "reading the file at HEAD: "+err.Error())
		return
	}
	switch {
	case len(blob) > maxFileBytes:
		out["truncated"] = true
		if s, err := confine.GitCmd(r.Context(), confine.Cmd{Root: b.Reg.Root, Dir: dir, ReadOnlyDir: true, MaxOutput: 64}, "cat-file", "-s", spec); err == nil {
			if n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil {
				out["size"] = n
			}
		}
	case bytes.IndexByte(firstN(blob, 8<<10), 0) >= 0:
		out["binary"], out["size"] = true, len(blob)
	default:
		out["content"], out["rev"] = string(blob), codeRev(blob)
	}
	server.WriteJSON(w, http.StatusOK, out)
}
