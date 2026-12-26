// files_trash.go — a session file's history for a person, and a delete they
// can take back.
//
//   - GET /runs/{id}/file/versions?path= lists the versions kept
//     (repl_file_versions, files_meta.go), and GET /runs/{id}/file?…&v= answers
//     one with its content: what the agent has with file_diff, for people.
//   - DELETE /runs/{id}/file?path=&undo=1 puts the file aside instead of
//     dropping it — its row, its earlier versions, the messages that carried
//     it — and answers {ok, undo: "<id>"}; POST /runs/{id}/file/restore
//     {undo} puts it back as it was. What isn't taken back within trashKeep
//     goes at the next such delete, or when the backend starts. Nothing the
//     agent reads (its tools, the list, a copy of the conversation) sees it
//     meanwhile: to them the file is gone.
//
// Additive: one new table, empty until somebody deletes this way; an older
// backend beside this one deletes as it always did.
package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// trashKeep is how long a deleted file can be taken back: well past the
// words that offer it, and short enough that a delete is one.
const trashKeep = 15 * time.Minute

func (d *DB) addFileTrashSchema() error {
	_, err := d.q.Exec(`CREATE TABLE IF NOT EXISTS repl_file_trash (
  id TEXT NOT NULL,
  run_id INTEGER NOT NULL,
  path TEXT NOT NULL,
  version INTEGER NOT NULL,
  cur INTEGER NOT NULL DEFAULT 0,
  content TEXT NOT NULL DEFAULT '',
  bytes INTEGER NOT NULL DEFAULT 0,
  mime TEXT NOT NULL DEFAULT '',
  blob TEXT NOT NULL DEFAULT '',
  sha256 TEXT NOT NULL DEFAULT '',
  source TEXT NOT NULL DEFAULT '',
  parent INTEGER NOT NULL DEFAULT 0,
  meta_ver INTEGER NOT NULL DEFAULT 0,
  created INTEGER NOT NULL DEFAULT 0,
  updated INTEGER NOT NULL DEFAULT 0,
  msgs TEXT NOT NULL DEFAULT '',
  deleted INTEGER NOT NULL,
  PRIMARY KEY (id, cur, version)
)`)
	return err
}

// errPathTaken: a file can't come back to a path that has another by now.
var errPathTaken = errors.New("path taken")

// errTrashGone: nothing to take back under that id (any more).
var errTrashGone = errors.New("it can't be brought back any more")

// trashFile puts a file aside: gone for everything but restoreFile(undo).
func (d *DB) trashFile(runID int64, path string) (undo string, err error) {
	owner, err := d.writeHome(runID, path)
	if err != nil {
		return "", err
	}
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	undo = hex.EncodeToString(b)
	err = d.Tx(func(t *DB) error {
		var msgs []int64
		rows, err := t.q.Query(`SELECT msg_id FROM message_files WHERE run_id=? AND path=? ORDER BY msg_id`, owner, path)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id int64
			if rows.Scan(&id) == nil {
				msgs = append(msgs, id)
			}
		}
		rows.Close()
		carried, _ := json.Marshal(msgs)
		at := time.Now().UnixMilli()
		if _, err := t.q.Exec(`INSERT INTO repl_file_trash
			(id, run_id, path, version, cur, content, bytes, mime, blob, sha256, source, parent, meta_ver, created, updated, msgs, deleted)
			SELECT ?, run_id, path, version, 1, content, bytes, mime, blob, sha256, source, parent, meta_ver, created, updated, ?, ?
			FROM repl_files WHERE run_id=? AND path=?`, undo, string(carried), at, owner, path); err != nil {
			return err
		}
		if _, err := t.q.Exec(`INSERT INTO repl_file_trash
			(id, run_id, path, version, cur, content, bytes, mime, blob, sha256, source, parent, updated, deleted)
			SELECT ?, run_id, path, version, 0, content, bytes, mime, blob, sha256, source, parent, updated, ?
			FROM repl_file_versions WHERE run_id=? AND path=?`, undo, at, owner, path); err != nil {
			return err
		}
		_, err = t.replDeleteAt(owner, path) // (its objects stay: the trash holds them now)
		return err
	})
	if err != nil {
		return "", err
	}
	return undo, nil
}

// restoreFile puts back what trashFile(undo) took, for a run that may write
// there. errPathTaken when another file is at its path now.
func (d *DB) restoreFile(runID int64, undo string) (*ReplFile, error) {
	var owner int64
	var path, carried string
	var at int64
	if err := d.q.QueryRow(`SELECT run_id, path, msgs, deleted FROM repl_file_trash WHERE id=? AND cur=1`, undo).Scan(&owner, &path, &carried, &at); err != nil {
		return nil, errTrashGone
	}
	home, err := d.writeHome(runID, path)
	if err != nil {
		return nil, err
	}
	if home != owner || at < time.Now().Add(-trashKeep).UnixMilli() {
		return nil, errTrashGone // another conversation's, or too late
	}
	err = d.Tx(func(t *DB) error {
		if _, err := t.replFileAt(owner, path); err == nil {
			return errPathTaken
		}
		var n int
		_ = t.q.QueryRow(`SELECT count(*) FROM repl_files WHERE run_id=?`, owner).Scan(&n)
		if n >= maxReplFiles {
			return fmt.Errorf("too many files: %d (max %d) — delete some first", n, maxReplFiles)
		}
		t.dropVersions(owner, path) // (none are left of a deleted file, but by an older backend)
		for _, q := range []string{
			`INSERT INTO repl_files (run_id, path, content, bytes, version, created, updated, mime, blob, sha256, source, parent, meta_ver)
			 SELECT run_id, path, content, bytes, version, created, updated, mime, blob, sha256, source, parent, meta_ver
			 FROM repl_file_trash WHERE id=? AND cur=1`,
			`INSERT INTO repl_file_versions (run_id, path, version, content, bytes, mime, blob, sha256, source, parent, updated)
			 SELECT run_id, path, version, content, bytes, mime, blob, sha256, source, parent, updated
			 FROM repl_file_trash WHERE id=? AND cur=0`,
			`DELETE FROM repl_file_trash WHERE id=?`,
		} {
			if _, err := t.q.Exec(q, undo); err != nil {
				return err
			}
		}
		var msgs []int64
		_ = json.Unmarshal([]byte(carried), &msgs)
		for _, id := range msgs {
			if _, err := t.q.Exec(`INSERT OR IGNORE INTO message_files (msg_id, run_id, path)
				SELECT id, run_id, ? FROM messages WHERE id=? AND run_id=?`, path, id, owner); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return d.replFileAt(owner, path)
}

// sweepTrash forgets what was deleted before a moment and returns the
// objects it held.
func (d *DB) sweepTrash(before time.Time) []string {
	ms := before.UnixMilli()
	var blobs []string
	if rows, err := d.q.Query(`SELECT blob FROM repl_file_trash WHERE deleted<? AND blob<>''`, ms); err == nil {
		for rows.Next() {
			var b string
			if rows.Scan(&b) == nil {
				blobs = append(blobs, b)
			}
		}
		rows.Close()
	}
	if _, err := d.q.Exec(`DELETE FROM repl_file_trash WHERE deleted<?`, ms); err != nil {
		return nil
	}
	return blobs
}

// sweepFileTrash drops what nobody took back in time, objects and all.
func (ag *Agent) sweepFileTrash() {
	if blobs := ag.db.sweepTrash(time.Now().Add(-trashKeep)); len(blobs) > 0 {
		ag.dropBlobs(blobs)
	}
}

// --- routes -----------------------------------------------------------------------

// fileVersionRow is one version as GET …/file/versions lists it.
type fileVersionRow struct {
	Version int         `json:"version"`
	Bytes   int         `json:"bytes"`
	Mime    string      `json:"mime,omitempty"`
	Binary  bool        `json:"binary,omitempty"`
	W       int         `json:"w,omitempty"`
	H       int         `json:"h,omitempty"`
	SHA256  string      `json:"sha256,omitempty"`
	Updated int64       `json:"updated"`
	Source  *fileSource `json:"source,omitempty"`
}

func versionRow(f *ReplFile) fileVersionRow {
	return fileVersionRow{Version: f.Version, Bytes: f.Bytes, Mime: f.Mime, Binary: f.Binary, W: f.W, H: f.H, SHA256: f.SHA256, Updated: f.Updated, Source: f.Source}
}

// handleFileVersions: GET /runs/{id}/file/versions?path= — the versions kept
// of one file, the current one first.
func handleFileVersions(w http.ResponseWriter, r *http.Request) {
	path, err := normReplPath(r.URL.Query().Get("path"))
	if err != nil {
		xbin.WriteError(w, 400, err.Error())
		return
	}
	f, err := agent.db.replFile(pathID(r), path)
	if err != nil {
		xbin.WriteError(w, 404, err.Error())
		return
	}
	out := []fileVersionRow{versionRow(f)}
	for _, v := range agent.db.fileVersions(pathID(r), path) {
		if v.Version != f.Version { // (an older backend's write may have left the current one's number in the history)
			out = append(out, versionRow(v))
		}
	}
	xbin.WriteJSON(w, 200, map[string]any{"path": path, "version": f.Version, "versions": out})
}

// fileAsked is the file GET /runs/{id}/file names: with ?v= that version of
// it — 410 once it isn't kept. nil: it was answered.
func fileAsked(w http.ResponseWriter, r *http.Request, path string) *ReplFile {
	f, err := agent.db.replFile(pathID(r), path)
	if err != nil {
		xbin.WriteError(w, 404, err.Error())
		return nil
	}
	s := r.URL.Query().Get("v")
	if s == "" {
		return f
	}
	v, err := strconv.Atoi(s)
	if err != nil || v <= 0 {
		xbin.WriteError(w, 400, "v must be a version, 1 or more")
		return nil
	}
	old, err := agent.db.fileVersion(pathID(r), path, v)
	if err != nil {
		xbin.WriteError(w, http.StatusGone, fmt.Sprintf("%s v%d is not kept (it is at v%d)", path, v, f.Version))
		return nil
	}
	return old
}

// handleFileRestore: POST /runs/{id}/file/restore {undo} — a file deleted
// with ?undo=1, back where it was.
func handleFileRestore(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Undo string `json:"undo"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body)
	if body.Undo == "" {
		xbin.WriteError(w, 400, "need {undo}: what the delete answered")
		return
	}
	f, err := agent.db.restoreFile(pathID(r), body.Undo)
	switch {
	case errors.Is(err, errPathTaken):
		xbin.WriteError(w, 409, "there is another file at its path now")
	case errors.Is(err, errTrashGone):
		xbin.WriteError(w, http.StatusGone, err.Error())
	case err != nil:
		xbin.WriteError(w, 409, err.Error())
	default:
		xbin.WriteJSON(w, 200, map[string]any{"path": f.Path, "version": f.Version, "bytes": f.Bytes})
	}
}
