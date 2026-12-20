package tileprocs

// kill.go — POST /tiles/runtime/kill (D387): a workspace admin ends one
// process of one of a tile's sandboxes. Kill checks, top to bottom
// (plans/tile-runtime.md §Processes, "Ending a process"):
//
//	who    a workspace admin, a person in their own session — never a tile
//	       (one holding xbin:admin included), a terminal, a delegate, view-as
//	rule 1 pid and start as the listing gave them: the host's pid, its
//	       /proc/<pid>/stat start time; TERM or KILL, nothing else; never
//	       a system component's (it has no Runtime view)
//	rule 4 the sandbox's first process is never signalled here: naming it
//	       is asking for the sandbox's own stop (its session's end, its tile
//	       sandbox's stop, the runner's), so nothing counts a crash; nor is
//	       another sandbox's first process (generations share a leaf)
//	rule 2 a sandbox without a cgroup leaf takes no kill, and neither does a
//	       VM (its host processes are the VM itself): the stop is offered;
//	       the pid must be in that sandbox's leaf now, with that start time
//	rule 3 a pidfd is opened, the leaf and the start time are checked again,
//	       the pidfd must still name that pid (its process not reaped, so
//	       the pid named it all along), and the signal goes through it
//	rule 5 every kill and stop is recorded: xbind's log and the tile's
//	       backend log (Record)
//
// xbind itself and init are refused before any of it, whatever a leaf
// lists; anything outside the sandbox's leaf fails rule 2.

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"syscall"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/sbx"
	"github.com/xbin-dev/xbin/internal/util"
)

// KillRequest is the route's body.
type KillRequest struct {
	Tile    string `json:"tile"`
	Sandbox string `json:"sandbox"`
	PID     int    `json:"pid"`    // the listing's hostPid, its pid where it gave none
	Start   int64  `json:"start"`  // the listing's start
	Signal  string `json:"signal"` // "TERM" | "KILL"
}

// Done is what a kill did: "signal" (sent) or "stop" (the sandbox's own).
type Done struct {
	Action  string `json:"action"`
	Tile    string `json:"tile"`
	Sandbox string `json:"sandbox"`
	PID     int    `json:"pid"`
	Name    string `json:"name"`
	Signal  string `json:"signal,omitempty"`
}

// Refusal is a kill not done: the status, a code, the words, and the stop
// offered in its place.
type Refusal struct {
	Status  int        `json:"-"`
	Code    string     `json:"refusal"`
	Message string     `json:"error"`
	Stop    *StopOffer `json:"stop,omitempty"`
}

// StopOffer is the request that stops the sandbox: its first process.
type StopOffer struct {
	Sandbox string `json:"sandbox"`
	PID     int    `json:"pid"`
	Start   int64  `json:"start"`
}

// Event is one kill or stop, for Record.
type Event struct {
	Who    string // the admin's user id, "owner" for the root token
	Action string // "signal" | "stop"
	PID    int
	Name   string
	Signal string
}

// Pidfds is the kernel's half (pidfd_linux.go).
type Pidfds interface {
	Open(pid int) (fd int, err error)
	Names(fd int) (pid int, ok bool) // false once the pidfd's process was reaped
	Send(fd int, sig syscall.Signal) error
	Close(fd int)
}

// KillDeps are the answers a kill needs.
type KillDeps struct {
	Entry    func(id string) (sbx.Entry, bool)
	Entries  func(tile string) []sbx.Entry
	LeafPids func(e sbx.Entry) ([]int, bool)
	Proc     *Proc
	Pidfds   Pidfds
	Stop     func(e sbx.Entry) error // the sandbox's own stop
	Record   func(e sbx.Entry, ev Event)
	// Opened (tests) runs between the pidfd's open and the checks through it.
	Opened func()
}

var signals = map[string]syscall.Signal{"TERM": syscall.SIGTERM, "KILL": syscall.SIGKILL}

// AdminPerson is a workspace admin in their own session: the root token or
// an admin's login (Principal.IsAdmin), never a component's credential, a
// delegate or a view-as session — and never a terminal's token, whatever
// tile it is of or none (today such a principal carries no User and so is
// no admin; the test here doesn't lean on that).
func AdminPerson(p auth.Principal) bool {
	return p.IsAdmin() && p.Component == "" && p.Agent == "" && !p.ReadOnly() && p.Via != "terminal" && p.TermRef == ""
}

func refuse(status int, code, format string, a ...any) *Refusal {
	return &Refusal{Status: status, Code: code, Message: fmt.Sprintf(format, a...)}
}

// Kill ends req's process as p asked, or says why not.
func Kill(p auth.Principal, req KillRequest, d KillDeps) (Done, *Refusal) {
	// who
	if !AdminPerson(p) {
		return Done{}, refuse(http.StatusForbidden, "admin", "ending a process is a workspace admin's, in their own session")
	}
	who := p.UserID
	if who == "" {
		who = "owner"
	}
	// rule 1
	sig, ok := signals[req.Signal]
	if !ok {
		return Done{}, refuse(http.StatusBadRequest, "signal", `signal is "TERM" or "KILL"`)
	}
	if req.Tile == "" || req.Sandbox == "" || req.PID <= 0 || req.Start <= 0 {
		return Done{}, refuse(http.StatusBadRequest, "request", "tile, sandbox, pid and start are needed, as the listing gave them")
	}
	if util.SealedPath(req.Tile) {
		return Done{}, refuse(http.StatusBadRequest, "sealed", "%s", util.SealedRefusal(req.Tile, "it has no Runtime view"))
	}
	if req.PID == 1 || req.PID == os.Getpid() {
		return Done{}, refuse(http.StatusConflict, "moved", "that process is not in this sandbox")
	}
	e, ok := d.Entry(req.Sandbox)
	if !ok || e.Tile != req.Tile {
		return Done{}, refuse(http.StatusNotFound, "sandbox", "that sandbox is not running on %s any more", req.Tile)
	}
	// rule 4: the first process is the sandbox's stop
	if req.PID == e.PID {
		st, err := d.Proc.ReadStat(e.PID)
		if err != nil || st.Start != req.Start {
			return Done{}, refuse(http.StatusConflict, "ended", "that process ended already")
		}
		if err := d.Stop(e); err != nil {
			return Done{}, refuse(http.StatusInternalServerError, "failed", "the sandbox's stop failed: %v", err)
		}
		d.Record(e, Event{Who: who, Action: "stop", PID: e.PID, Name: st.Name})
		return Done{Action: "stop", Tile: e.Tile, Sandbox: e.ID, PID: e.PID, Name: st.Name}, nil
	}
	offer := func(r *Refusal) *Refusal {
		if st, err := d.Proc.ReadStat(e.PID); err == nil && e.PID > 0 {
			r.Stop = &StopOffer{Sandbox: e.ID, PID: e.PID, Start: st.Start}
		}
		return r
	}
	for _, o := range d.Entries(e.Tile) {
		if o.PID == req.PID {
			return Done{}, refuse(http.StatusConflict, "first", "that process is the first process of another sandbox of this tile (%s): end that sandbox instead", o.ID)
		}
	}
	// rule 2: a leaf, not a VM, and in the leaf now as the listing gave it
	if e.Leaf == "" {
		return Done{}, offer(refuse(http.StatusConflict, "no-leaf",
			"this sandbox has no cgroup of its own, so xbind can't be sure a process is its: end the sandbox instead (its first process)"))
	}
	if e.Mode == sbx.VM {
		return Done{}, offer(refuse(http.StatusConflict, "vm",
			"this sandbox is a VM: what the host sees of it is the VM itself, and its own processes run inside it: end the sandbox instead (its first process)"))
	}
	if _, r := d.check(e, req); r != nil {
		return Done{}, r
	}
	// rule 3: the pidfd, the checks again, the signal through it
	fd, err := d.Pidfds.Open(req.PID)
	if err != nil {
		if errors.Is(err, syscall.ESRCH) {
			return Done{}, refuse(http.StatusConflict, "ended", "that process ended already")
		}
		return Done{}, refuse(http.StatusInternalServerError, "failed", "can't hold that process: %v", err)
	}
	defer d.Pidfds.Close(fd)
	if d.Opened != nil {
		d.Opened()
	}
	name, r := d.check(e, req)
	if r != nil {
		return Done{}, r
	}
	if pid, ok := d.Pidfds.Names(fd); !ok || pid != req.PID {
		return Done{}, refuse(http.StatusConflict, "ended", "that process ended already")
	}
	if err := d.Pidfds.Send(fd, sig); err != nil {
		if errors.Is(err, syscall.ESRCH) {
			return Done{}, refuse(http.StatusConflict, "ended", "that process ended already")
		}
		return Done{}, refuse(http.StatusInternalServerError, "failed", "the signal wasn't sent: %v", err)
	}
	// rule 5
	d.Record(e, Event{Who: who, Action: "signal", PID: req.PID, Name: name, Signal: req.Signal})
	return Done{Action: "signal", Tile: e.Tile, Sandbox: e.ID, PID: req.PID, Name: name, Signal: req.Signal}, nil
}

// check is rule 2's test: req's pid is in e's leaf now and is the process
// the listing gave (its start time). It answers the process's name.
func (d KillDeps) check(e sbx.Entry, req KillRequest) (string, *Refusal) {
	pids, ok := d.LeafPids(e)
	if !ok {
		return "", refuse(http.StatusConflict, "moved", "this sandbox's cgroup can't be read now: it is ending")
	}
	if !slices.Contains(pids, req.PID) {
		return "", refuse(http.StatusConflict, "moved", "that process is not in this sandbox any more")
	}
	st, err := d.Proc.ReadStat(req.PID)
	if err != nil {
		return "", refuse(http.StatusConflict, "ended", "that process ended already")
	}
	if st.Start != req.Start {
		return "", refuse(http.StatusConflict, "ended", "that process ended already: another process has its number now")
	}
	return st.Name, nil
}
