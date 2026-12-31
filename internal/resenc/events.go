package resenc

// events.go: what a volume's gocryptfs says of its files (-xbin-event-fd,
// hack/gocryptfs-patches/0008): a block that can't be read, one that reads as
// empty because SQLite mends it, a folder's names that were lost and are back;
// and what a mount put right after a power cut or a kill (0010).

import (
	"bufio"
	"encoding/json"
	"os"
)

// Event is one thing a volume's gocryptfs says.
type Event struct {
	ScopeKey string `json:"-"` // the volume it is about, as Ensure was given it
	Name     string `json:"-"`

	// Kind is "up" (the first of each mount: Pid serves the volume),
	// "unreadable" (a program got an I/O error), "empty" (a block of a
	// database's journal, or of the database, reads as empty and SQLite puts
	// it right), "mended" (a block or a name that was lost is back), "cut" (the
	// end of a database's log that was just being written is gone), "left" (such
	// a file couldn't be put right; without a path: none could be, there was no
	// way to use the undo log that is there), "unprotected" (there is no undo
	// log for databases now; without a path: in this mount) or "full" (the disk
	// is, and what a write left half done is kept in gocryptfs's memory until
	// there is room). Another gocryptfs may know more.
	Kind string `json:"kind"`
	Pid  int    `json:"pid"`
	// Path is the file, relative to the volume; a folder's ends with a slash.
	// It is what the tile's programs called it: not for whoever may not see
	// into the volume, and any text at all.
	Path  string `json:"path"`
	Block int64  `json:"block"` // of 4,096 bytes; -1: the 18 bytes gocryptfs has in front
}

// Unreadable is the kind of event somebody may have to do something about.
const Unreadable = "unreadable"

// maxEvent is more than a line can have: gocryptfs writes 4,096 bytes at most.
const maxEvent = 8 << 10

// hear passes on what the gocryptfs of v says, until it ends. It waits in
// Go's poller and keeps no thread.
func (m *Manager) hear(v served, r *os.File) {
	defer r.Close()
	lines := bufio.NewScanner(r)
	lines.Buffer(make([]byte, 0, 512), maxEvent)
	for lines.Scan() {
		var e Event
		if json.Unmarshal(lines.Bytes(), &e) != nil || e.Kind == "" || m.OnEvent == nil {
			continue
		}
		e.ScopeKey, e.Name = v.scopeKey, v.name
		m.OnEvent(e)
	}
}
