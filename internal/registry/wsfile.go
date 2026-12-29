package registry

// wsfile.go — the workspace manifest on disk, <root>/xbin.json (D308).
//
// It is rewritten in place, never replaced: an open terminal's read guard
// grants reading a workspace-root file by its inode at session start
// (docs/isolation.md), so a manifest renamed over the old one read as
// EACCES in every session already open, after any grant, binding or
// lifecycle change. An in-place write isn't atomic, and this file is the
// workspace's durable state (a torn one fails the next boot's scan), so
// every write goes through a journal:
//
//  1. the complete new content is written to .xbin/xbin.json.journal
//     (fsutil.WriteFileAtomic: temporary file, fsync, rename, fsync of
//     .xbin) — the journal's name exists only with a whole manifest in it;
//  2. xbin.json is rewritten in place and synced (fsutil.RewriteFileInPlace:
//     never truncated first, so it is never empty);
//  3. the journal is removed (and .xbin synced).
//
// A journal that is there was left by a write a stop interrupted, at step 2
// or 3: it is the manifest, and finishing the copy from it repairs any
// state step 2 left. Every read and every write here finishes one first,
// and boot does before the registry is opened (RecoverWorkspaceManifest).
// A crash at any point leaves the old manifest or the new one, never a torn
// one. .xbin is masked from every terminal and bound into no sandbox, and
// every step is a write or a rename inside one directory: .xbin may be on
// another filesystem than the root.
//
// People edit the file too (a library in its importMap, a shared resource),
// and git replaces it. So a change starts from the file as it is (manifestNow),
// not from what the last scan read of it, and is written only while the file
// is still that one: looked at before the journal is written, in the file that
// is then rewritten (fsutil.RewriteFileInPlace), and once more after it. What
// was saved in between is the manifest, and the change is made to that
// (errManifestSaved).
//
// xbind's own reads and writes of the file go through wsFileMu, so none of
// them sees another's half-done write; everything else in xbind reads the
// registry's copy (Workspace, ImportMapFor). A reader outside xbind (a
// terminal's cat, bx) takes no lock: it finds the old content or the new,
// perhaps followed by blank lines, except inside the one write call.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/fsutil"
	"github.com/xbin-dev/xbin/internal/jsonc"
)

// wsFileMu orders every read and write of a workspace's xbin.json in this
// process (all workspaces: one lock, held only for the file's I/O, never
// while another lock is taken).
var wsFileMu sync.Mutex

func manifestPath(root string) string { return filepath.Join(root, "xbin.json") }

// ManifestJournal is the journal of root's xbin.json (wsfile.go).
func ManifestJournal(root string) string {
	return filepath.Join(root, ".xbin", "xbin.json.journal")
}

// RecoverWorkspaceManifest finishes a write of root's xbin.json that a stop
// interrupted, from its journal; nothing when there is none. Boot runs it
// before the registry is opened; every read and write here runs it too.
func RecoverWorkspaceManifest(root string) error {
	wsFileMu.Lock()
	defer wsFileMu.Unlock()
	_, err := recoverManifest(root)
	return err
}

// recoverManifest is RecoverWorkspaceManifest under wsFileMu. journal is
// the journal's content when there is one that holds a manifest — whether
// or not the copy could be finished (err then says why).
func recoverManifest(root string) (journal []byte, err error) {
	jp := ManifestJournal(root)
	j, err := os.ReadFile(jp)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf("workspace xbin.json: its journal %s can't be read: %w", jp, err)
	case !json.Valid(j):
		// written whole or not at all (step 1): only a disk that lost it
		// gets here; the file is left as it is and read as it is
		return nil, fmt.Errorf("workspace xbin.json: its journal %s holds no manifest; left in place, not applied", jp)
	}
	if err := fsutil.WriteFileInPlace(manifestPath(root), j, 0o644); err != nil {
		return j, fmt.Errorf("workspace xbin.json: finishing the interrupted write from %s: %w", jp, err)
	}
	if err := os.Remove(jp); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return j, fmt.Errorf("workspace xbin.json: finished from %s, which can't be removed: %w", jp, err)
	}
	syncDir(filepath.Dir(jp))
	slog.Warn("workspace xbin.json: finished a write a stop interrupted, from its journal", "journal", jp)
	return j, nil
}

// readWorkspaceManifest reads root's xbin.json as the registry loads it:
// after finishing an interrupted write, and never during one of xbind's.
// When the journal can't be copied to the file (a read-only workspace),
// the journal — a whole manifest, the newest — is what is read.
func readWorkspaceManifest(root string) ([]byte, error) {
	wsFileMu.Lock()
	defer wsFileMu.Unlock()
	j, err := recoverManifest(root)
	if err != nil {
		slog.Warn("workspace xbin.json", "err", err)
		if j != nil {
			return j, nil
		}
	}
	return os.ReadFile(manifestPath(root)) // a link at the name is read through, as always
}

const (
	// manifestTries bounds how often one change is made: once more for each
	// save of somebody else's that lands in the middle of its write.
	manifestTries = 20
	// manifestWaits is how many times a file that isn't there, or doesn't
	// parse, is looked at again, after 1 ms and then twice as long each time
	// (63 ms in all): an editor or git is in the middle of saving it.
	manifestWaits = 6
)

// errManifestSaved: somebody else saved the file while it was being written.
var errManifestSaved = errors.New("workspace xbin.json: somebody saved it meanwhile")

// manifestNow is the manifest a change starts from: root's file as it is, and
// text, its bytes. Where there is no file, or none that can be read, it is a
// copy of the one in effect, and text is nil. A file that doesn't parse is an
// error: written over, it would be gone, and what is wrong with it is said.
func manifestNow(root string, inEffect WorkspaceManifest) (ws WorkspaceManifest, text []byte, err error) {
	for wait := range manifestWaits + 1 {
		if wait > 0 {
			if manifestWait != nil {
				manifestWait()
			}
			time.Sleep(time.Millisecond << (wait - 1))
		}
		if text, err = readWorkspaceManifest(root); err != nil {
			text = nil
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			break
		}
		ws = WorkspaceManifest{Schema: 1}
		if err = jsonc.Unmarshal(text, &ws); err == nil {
			return ws, text, nil
		}
	}
	if text != nil {
		return ws, nil, fmt.Errorf("the workspace's xbin.json doesn't parse, so nothing was changed in it: %w", err)
	}
	b, err := json.Marshal(inEffect)
	if err == nil {
		ws = WorkspaceManifest{}
		err = json.Unmarshal(b, &ws)
	}
	return ws, nil, err
}

// manifestWait (tests) runs before each moment manifestNow lets pass.
var manifestWait func()

// manifestIs reports whether root's file still holds text (nil: there is none
// to be read).
func manifestIs(root string, text []byte) bool {
	b, err := os.ReadFile(manifestPath(root))
	if err != nil {
		return text == nil
	}
	return text != nil && bytes.Equal(b, text)
}

// writeWorkspaceManifest makes data root's xbin.json through the journal, when
// the file still holds was (nil: when there is none to be read) —
// errManifestSaved otherwise, also when somebody saved over data before this
// returned: what they saved is the file then, and no journal is left.
// committed reports whether data is the manifest now: the journal held it
// (any later failure is finished at the next read, write or boot), or the
// file already did. Not committed, nothing of data is left on disk. A journal left
// by an interrupted write is finished first; one that can't be (unreadable,
// holding no manifest, a file that can't be written) is superseded by this
// write's own, which holds a whole manifest — data came from what
// manifestNow read, the journal's content when that was the newest.
func writeWorkspaceManifest(root string, data, was []byte) (committed bool, err error) {
	wsFileMu.Lock()
	defer wsFileMu.Unlock()
	p := manifestPath(root)
	_, unfinished := recoverManifest(root) // then was is the journal's, and not what the file holds
	if unfinished != nil {
		slog.Warn("workspace xbin.json: written over an unfinished journal", "err", unfinished)
	} else if cur, err := readRegular(p); err == nil && string(cur) == string(data) {
		return true, nil // unchanged (and no journal left): not written, nor its watchers woken
	} else if !manifestIs(root, was) {
		return false, errManifestSaved
	}
	jp := ManifestJournal(root)
	if err := os.MkdirAll(filepath.Dir(jp), 0o755); err != nil {
		return false, err
	}
	if err := fsutil.WriteFileAtomic(jp, data, 0o600); err != nil {
		return false, err
	}
	if afterManifestJournal != nil {
		afterManifestJournal()
	}
	changed := false
	if unfinished == nil && was != nil {
		changed, err = fsutil.RewriteFileInPlace(p, was, data, 0o644)
	} else {
		err = fsutil.WriteFileInPlace(p, data, 0o644)
	}
	if err != nil {
		return true, err
	}
	if afterManifestWrite != nil {
		afterManifestWrite()
	}
	changed = changed || was != nil && !manifestIs(root, data)
	if err := os.Remove(jp); err != nil {
		return true, err
	}
	syncDir(filepath.Dir(jp))
	if changed {
		return false, errManifestSaved
	}
	return true, nil
}

// afterManifestJournal (tests) runs once a write's journal holds the new
// manifest and before the file is rewritten.
var afterManifestJournal func()

// SetManifestHookForTests runs journaled at that moment of every change of a
// workspace's manifest, until restore: what a person who saves the file in the
// middle of one does.
func SetManifestHookForTests(journaled func()) (restore func()) {
	was := afterManifestJournal
	afterManifestJournal = journaled
	return func() { afterManifestJournal = was }
}

// afterManifestWrite (tests) runs once the file is rewritten and before it is
// looked at again.
var afterManifestWrite func()

// readRegular reads path if it is a regular file reached without following
// a link at its name (what WriteFileInPlace rewrites in place).
func readRegular(path string) ([]byte, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fs.ErrInvalid
	}
	return os.ReadFile(path)
}

// syncDir makes a directory's entries durable (a removal), best effort.
func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}
