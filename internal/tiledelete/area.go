package tiledelete

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/xbin-dev/xbin/internal/fsutil"
)

// maxRecord bounds what is read of one record (the journal of a tile with
// many people's partitions stays well under it).
const maxRecord = 8 << 20

// ErrState is a transition refused because the record is not in a state it
// starts from (another act won the race): the answer names the state.
type ErrState struct {
	ID    string
	State State
}

func (e *ErrState) Error() string {
	return fmt.Sprintf("the deleted tile %s is %s now", e.ID, e.State)
}

// ErrNotFound is a record that isn't there.
var ErrNotFound = errors.New("no such deleted tile")

// Area is one workspace's holding area. Every act on a record holds the
// record's lock (Lock), so two acts on one record never interleave; a state
// change is compare-and-set under it (Transition).
type Area struct {
	Root string // the workspace root

	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

// Path is the record id's directory (absolute); the id is checked.
func (a *Area) Path(id string) (string, error) {
	if !ValidID(id) {
		return "", fmt.Errorf("%q is no deleted tile's id", id)
	}
	return filepath.Join(a.Root, filepath.FromSlash(Dir), id), nil
}

// HoldRel is the record id's holding root under base (Dir or XbinDir),
// workspace-relative.
func HoldRel(base, id string) string { return base + "/" + id }

// TreeRel is where a store at the workspace-relative path rel goes in the
// holding root hold: hold/tree/rel.
func TreeRel(hold, rel string) string { return hold + "/" + TreeDir + "/" + rel }

// Lock takes id's lock; the returned func releases it.
func (a *Area) Lock(id string) func() {
	a.mu.Lock()
	if a.locks == nil {
		a.locks = map[string]*sync.Mutex{}
	}
	m := a.locks[id]
	if m == nil {
		m = &sync.Mutex{}
		a.locks[id] = m
	}
	a.mu.Unlock()
	m.Lock()
	return m.Unlock
}

// Create makes the record's directory (it must not exist: ids are fresh)
// and writes its first record, synced. The caller holds its lock.
func (a *Area) Create(r *Record) error {
	if err := r.Check(); err != nil {
		return err
	}
	dir, _ := a.Path(r.ID)
	if err := mkdirsIn(a.Root, Dir); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		return fmt.Errorf("making the record of %s: %w", r.Tile, err)
	}
	return a.Save(r)
}

// Save writes r whole (atomic, synced, its directory synced). The caller
// holds its lock.
func (a *Area) Save(r *Record) error {
	if err := r.Check(); err != nil {
		return err
	}
	dir, _ := a.Path(r.ID)
	b, err := json.MarshalIndent(r, "", " ")
	if err != nil {
		return err
	}
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() {
		return fmt.Errorf("the record directory of %s is gone or isn't one", r.ID)
	}
	return fsutil.WriteFileAtomic(filepath.Join(dir, RecordFile), append(b, '\n'), 0o600)
}

// Load reads id's record.
func (a *Area) Load(id string) (*Record, error) {
	dir, err := a.Path(id)
	if err != nil {
		return nil, ErrNotFound
	}
	f, err := openNoFollow(filepath.Join(dir, RecordFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	defer f.Close()
	var r Record
	dec := json.NewDecoder(&limitReader{f, maxRecord})
	if err := dec.Decode(&r); err != nil {
		return nil, fmt.Errorf("record %s: %w", id, err)
	}
	if r.ID != id {
		return nil, fmt.Errorf("record %s names itself %q", id, r.ID)
	}
	return &r, nil
}

// List reads every record: one listing of data/deleted, never a walk. A
// record that can't be read is answered with its error (listed, never
// acted on); entries that aren't record directories are left alone.
func (a *Area) List() ([]*Record, map[string]error) {
	ents, err := os.ReadDir(filepath.Join(a.Root, filepath.FromSlash(Dir))) // walk-ok: data/deleted is xbind's own
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, map[string]error{"": err}
	}
	var out []*Record
	bad := map[string]error{}
	for _, e := range ents {
		if !e.IsDir() || !ValidID(e.Name()) {
			continue
		}
		r, err := a.Load(e.Name())
		if err != nil {
			bad[e.Name()] = err
			continue
		}
		out = append(out, r)
	}
	slices.SortFunc(out, func(x, y *Record) int { return strings.Compare(y.ID, x.ID) }) // newest first
	return out, bad
}

// Transition loads id under its lock, checks its state is one of from,
// lets fn change it (an error leaves the record as it was), and saves it.
func (a *Area) Transition(id string, from []State, fn func(r *Record) error) (*Record, error) {
	unlock := a.Lock(id)
	defer unlock()
	r, err := a.Load(id)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(from, r.State) {
		return r, &ErrState{ID: id, State: r.State}
	}
	if err := r.Check(); err != nil {
		return r, err
	}
	if err := fn(r); err != nil {
		return r, err
	}
	return r, a.Save(r)
}

// RemoveRolledBack removes a record whose every move was undone: the
// rolled-back delete, or the committed restore. It removes the record's
// directories (data/deleted/<id>, and its .xbin twin) only when they hold
// nothing but directories, the record file and the copies named in keep
// (workspace-relative paths inside them, e.g. the kv copy whose buckets are
// back): anything else there is refused, and the record stays. A bounded
// look: what a rolled-back record holds is its empty directory skeleton.
func (a *Area) RemoveRolledBack(r *Record, keep []string) error {
	if err := r.Check(); err != nil {
		return err
	}
	for _, h := range r.Holds {
		if h != HoldRel(Dir, r.ID) && h != HoldRel(XbinDir, r.ID) {
			return fmt.Errorf("record %s names a holding root %q that isn't its own", r.ID, h)
		}
	}
	var dirs, files []string
	for _, h := range r.Holds {
		abs := filepath.Join(a.Root, filepath.FromSlash(h))
		if err := checkInside(a.Root, h); err != nil {
			return err
		}
		n := 0
		err := filepath.WalkDir(abs, func(p string, d fs.DirEntry, err error) error { // walk-ok: one record's skeleton, bounded
			if err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					return nil
				}
				return err
			}
			if n++; n > 10_000 {
				return fmt.Errorf("record %s still holds more than its skeleton", r.ID)
			}
			rel, _ := filepath.Rel(a.Root, p)
			rel = filepath.ToSlash(rel)
			switch {
			case d.IsDir():
				dirs = append(dirs, p)
			case rel == HoldRel(Dir, r.ID)+"/"+RecordFile || slices.Contains(keep, rel):
				files = append(files, p)
			default:
				return fmt.Errorf("record %s still holds %s: it stays for an admin", r.ID, rel)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	for _, f := range files {
		if err := os.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		if err := os.Remove(dirs[i]); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err // rmdir: only an empty directory goes
		}
	}
	return nil
}

// LogFile is the area's append-only log: one line per delete, rollback and
// restore (who, when, which record) — what stays of a record once it goes.
const LogFile = "log.jsonl"

// LogLine is one line of the area's log.
type LogLine struct {
	Op   string    `json:"op"` // deleted | rolled-back | restored | restore-rolled-back | wiped
	ID   string    `json:"id"`
	Tile string    `json:"tile"`
	By   Who       `json:"by"` // a wipe's: who asked it at once, or {via: "schedule"}
	At   time.Time `json:"at"`
	Note string    `json:"note,omitempty"`
	// A wipe's line (D352): who deleted the tile and when, when the wipe
	// began, what each step destroyed and how, and what overwriting meant
	// on each holding root.
	Deleted   *Who      `json:"deleted,omitempty"`
	Began     time.Time `json:"began,omitzero"`
	Destroyed []string  `json:"destroyed,omitempty"`
	Shred     []Shred   `json:"shred,omitempty"`
}

// logTail bounds what Logged reads of the log: its end, where a line a run
// cut short just wrote is.
const logTail = 256 << 10

// Logged reports whether the log's end holds a line of op for record id
// (a wipe's line is written once, even when a crash came between writing
// it and noting it written).
func (a *Area) Logged(op, id string) bool {
	f, err := openNoFollow(filepath.Join(a.Root, filepath.FromSlash(Dir), LogFile))
	if err != nil {
		return false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	off := max(fi.Size()-logTail, 0)
	buf := make([]byte, fi.Size()-off)
	if _, err := f.ReadAt(buf, off); err != nil && !errors.Is(err, io.EOF) {
		return false
	}
	for _, line := range strings.Split(string(buf), "\n") {
		var l LogLine
		if json.Unmarshal([]byte(line), &l) == nil && l.Op == op && l.ID == id {
			return true
		}
	}
	return false
}

// Log appends l to the area's log (synced).
func (a *Area) Log(l LogLine) error {
	if err := mkdirsIn(a.Root, Dir); err != nil {
		return err
	}
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	p := filepath.Join(a.Root, filepath.FromSlash(Dir), LogFile)
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(append(b, '\n')); err != nil {
		return err
	}
	return f.Sync()
}
