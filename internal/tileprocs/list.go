package tileprocs

// list.go — GET /tiles/runtime/procs' answer (D387, plans/tile-runtime.md
// §Processes): one tile's sandboxes as the caller may see them, each with
// its usage, its limits and its processes.
//
// Who sees what (the contract's "Who may see and do what"): a workspace
// admin every sandbox, a person with terminal level the tile's shared
// backends and the sandboxes they drive themselves — every other sandbox is
// only counted (Others). Another person's personal session keeps its owner
// and loses its name (PD-09, as GET /sandboxes has it). A command line can
// hold secrets: cmd is given for the shared backends and the sandboxes the
// caller drives, for admins too; elsewhere a process has its name alone.

import (
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/cgroup"
	"github.com/xbin-dev/xbin/internal/sbx"
)

// MaxProcs bounds the processes listed per sandbox; a sandbox cut there
// says so in its ProcsNote.
const MaxProcs = 500

// cpuKeep is how long a reader's previous reading of a tile is kept: a
// listing within it gives each process its CPU since then.
const cpuKeep = 30 * time.Second

// The notes a sandbox's process list may carry.
const (
	NoteVM  = "its processes run inside a VM and are not listed"
	NoteCut = "the first 500 of its processes are listed"
)

// Answer is GET /tiles/runtime/procs.
type Answer struct {
	Tile      string    `json:"tile"`
	At        int64     `json:"at"` // unix seconds
	CanKill   bool      `json:"canKill"`
	Sandboxes []Sandbox `json:"sandboxes"`
	Others    Others    `json:"others"`
}

// Others counts what the caller may not see described.
type Others struct {
	Sandboxes int `json:"sandboxes"`
}

// Sandbox is one registry entry as the caller sees it.
type Sandbox struct {
	ID         string   `json:"id"`
	Kind       sbx.Kind `json:"kind"`
	Name       string   `json:"name,omitempty"`
	Deployment string   `json:"deployment,omitempty"` // absent for main
	Partition  string   `json:"partition,omitempty"`  // "user:<id>": a person's partition's backend
	Owner      string   `json:"owner,omitempty"`      // the person a session or a partition is for
	Mine       bool     `json:"mine"`                 // the caller drives it
	Mode       sbx.Mode `json:"mode"`
	// Tiles is every tile of a session on several (D441), its first first.
	// What it uses and its processes are on none of them alone: Usage's
	// values are null, Limit and Procs empty (GET /sandboxes has its use).
	Tiles     []string  `json:"tiles,omitempty"`
	Parent    string    `json:"parent,omitempty"`
	Started   int64     `json:"started"` // unix seconds
	Status    string    `json:"status"`
	Usage     Usage     `json:"usage"`
	Limit     Limit     `json:"limit"`
	Procs     []Process `json:"procs"`
	ProcsNote string    `json:"procsNote,omitempty"`
}

// Usage is a sandbox's latest sample (the 2 s sampler's, as GET /sandboxes
// reads it): CPU in cores (1.0 = one core, as the tile's history has it),
// memory in bytes, processes; null before the first sample. I/O in bytes a second, only where xbind can read
// every process's counters (a sandbox without isolation).
type Usage struct {
	CPU     *float64 `json:"cpu"`
	Mem     *int64   `json:"mem"`
	Pids    *int64   `json:"pids"`
	IORead  *float64 `json:"ioRead,omitempty"`
	IOWrite *float64 `json:"ioWrite,omitempty"`
}

// Limit is a sandbox's cgroup caps: memory in bytes, CPU in cores,
// processes; a field is absent where nothing caps it.
type Limit struct {
	Mem  *int64   `json:"mem,omitempty"`
	CPU  *float64 `json:"cpu,omitempty"`
	Pids *int64   `json:"pids,omitempty"`
}

// Process is one process of a sandbox. Pid is as the sandbox sees it,
// HostPID the host's when that differs (what a kill names); PPid is the
// parent's in the same numbering, 0 for a parent outside the sandbox. Start
// is /proc/<pid>/stat's field 22 (clock ticks after boot), the kill's guard.
// CPU is in cores (1.0 = one core) since the caller's previous listing of
// the tile (null on a first), FDs null where xbind can't count them. First
// marks the sandbox's first process: ending it is the sandbox's stop.
type Process struct {
	PID     int      `json:"pid"`
	HostPID int      `json:"hostPid,omitempty"`
	PPid    int      `json:"ppid"`
	Start   int64    `json:"start"`
	First   bool     `json:"first,omitempty"`
	Name    string   `json:"name"`
	Cmd     *string  `json:"cmd,omitempty"`
	State   string   `json:"state"`
	CPU     *float64 `json:"cpu"`
	RSS     int64    `json:"rss"`
	Threads int      `json:"threads"`
	FDs     *int     `json:"fds"`
	Uptime  int64    `json:"uptime"` // seconds
}

// Caller is who asks.
type Caller struct {
	Reader    string // whose CPU readings: the person's id, "owner" for the root token
	Admin     bool   // a workspace admin, in their own session (canKill)
	Home      string // term.HomeKey of the caller: the sessions that are theirs
	Partition string // "user:<id>": the caller's own partition of a partitioned tile
	// Barred (nil: none) reports a session of Home's that the caller may not
	// open — an admin viewing as its person, say: it is anybody else's here.
	Barred func(id string) bool
}

// Mine reports whether c drives e: their own terminal or agent session,
// their own partition's backend. A tile sandbox is its manager tile's.
func (c Caller) Mine(e sbx.Entry) bool {
	switch e.Kind {
	case sbx.Terminal, sbx.Agent:
		return e.User != "" && e.User == c.Home && (c.Barred == nil || !c.Barred(e.ID))
	case sbx.Backend:
		return e.Partition != "" && e.Partition == c.Partition
	}
	return false
}

// Shared is a tile's shared backend: any deployment's, never a person's
// partition's.
func Shared(e sbx.Entry) bool { return e.Kind == sbx.Backend && e.Partition == "" }

// Session is what the terminal manager says of a session.
type Session struct {
	Name, Status string
	Personal     bool // a person's session on a partitioned tile (PD-09)
}

// Sources are the answers a listing needs from the rest of xbind.
type Sources struct {
	Entries  []sbx.Entry                     // the tile's registry entries
	LeafPids func(e sbx.Entry) ([]int, bool) // cgroup ProcsTree of e's leaf
	Usage    func(e sbx.Entry) Usage
	Limit    func(e sbx.Entry) Limit
	Session  func(id string) (Session, bool) // nil: no terminals
	Status   func(e sbx.Entry) string        // nil: "running"
}

// Lister lists; it keeps each reader's previous CPU reading of each tile.
type Lister struct {
	Proc *Proc
	Now  func() time.Time

	mu   sync.Mutex
	prev map[string]reading // reader \x00 tile
}

type procKey struct {
	pid   int
	start int64
}

type reading struct {
	at  time.Time
	cpu map[procKey]int64
}

func (l *Lister) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Now()
}

// List is tile's answer for c.
func (l *Lister) List(tile string, c Caller, src Sources) Answer {
	now := l.now()
	out := Answer{Tile: tile, At: now.Unix(), CanKill: c.Admin, Sandboxes: []Sandbox{}}
	var shown []sbx.Entry
	for _, e := range src.Entries {
		if c.Admin || Shared(e) || c.Mine(e) {
			shown = append(shown, e)
		} else {
			out.Others.Sandboxes++
		}
	}
	pids := l.assign(shown, src)
	prev, cur := l.readings(c.Reader, tile, now)
	uptime := l.Proc.Uptime()
	for _, e := range shown {
		s := describe(e, c, src)
		if len(e.Tiles) > 0 { // (its processes are none of this tile's alone)
			out.Sandboxes = append(out.Sandboxes, s)
			continue
		}
		s.Procs, s.ProcsNote = l.procs(e, pids[e.ID], Shared(e) || c.Mine(e), uptime, prev, cur)
		out.Sandboxes = append(out.Sandboxes, s)
	}
	l.keep(c.Reader, tile, now, prev, cur)
	return out
}

// describe is e's row without its processes.
func describe(e sbx.Entry, c Caller, src Sources) Sandbox {
	s := Sandbox{ID: e.ID, Kind: e.Kind, Deployment: e.Deployment, Partition: e.Partition, Mine: c.Mine(e),
		Mode: e.Mode, Parent: e.Parent, Started: e.Started.Unix(), Status: "running"}
	if src.Status != nil {
		if st := src.Status(e); st != "" {
			s.Status = st
		}
	}
	switch e.Kind {
	case sbx.Terminal, sbx.Agent:
		s.Owner = e.User
		if src.Session != nil {
			if info, ok := src.Session(e.ID); ok {
				s.Name = info.Name
				if info.Personal && !s.Mine {
					s.Name = "" // another person's session on a partitioned tile keeps its owner, not its name (PD-09)
				}
				if e.Kind == sbx.Agent && info.Status != "" {
					s.Status = info.Status
				}
			}
		}
	case sbx.Tile:
		s.Name = e.Name
	case sbx.Backend:
		s.Owner = strings.TrimPrefix(e.Partition, "user:")
	}
	if s.Tiles = e.Tiles; len(e.Tiles) > 0 {
		s.Procs = []Process{}
		return s
	}
	if src.Usage != nil {
		s.Usage = src.Usage(e)
	}
	if src.Limit != nil {
		s.Limit = src.Limit(e)
	}
	return s
}

// assign is each shown sandbox's host pids: its cgroup leaf's members, or,
// without a leaf (or one cgroups can't read), its first process and that
// process's descendants. Generations of one deployment share their leaf
// (blue/green): a member goes to the generation whose first process it
// descends from, else to the newest.
func (l *Lister) assign(es []sbx.Entry, src Sources) map[string][]int {
	out := map[string][]int{}
	leafPids := map[string][]int{} // a leaf's members, read once
	byLeaf := map[string][]sbx.Entry{}
	var children map[int][]int
	for _, e := range es {
		if e.Leaf != "" && src.LeafPids != nil {
			k := string(e.Kind) + "\x00" + e.Leaf // a tile sandbox's leaf lives in a parent of its own
			pids, ok := leafPids[k]
			if !ok {
				if pids, ok = src.LeafPids(e); ok {
					leafPids[k] = pids
				}
			}
			if ok {
				byLeaf[k] = append(byLeaf[k], e)
				continue
			}
		}
		if e.PID > 0 {
			if children == nil {
				children = l.Proc.Children()
			}
			out[e.ID] = Descendants(children, e.PID)
		}
	}
	for k, group := range byLeaf {
		members := leafPids[k]
		if len(group) == 1 {
			out[group[0].ID] = members
			continue
		}
		first := map[int]string{} // a generation's first process → its id
		newest := group[0]
		for _, e := range group {
			first[e.PID] = e.ID
			if e.Started.After(newest.Started) {
				newest = e
			}
		}
		parent := map[int]int{}
		for _, pid := range members {
			if st, err := l.Proc.ReadStat(pid); err == nil {
				parent[pid] = st.PPid
			}
		}
		for _, pid := range members {
			owner := newest.ID
			for p, hops := pid, 0; p > 0 && hops < 64; p, hops = parent[p], hops+1 {
				if id, ok := first[p]; ok {
					owner = id
					break
				}
			}
			out[owner] = append(out[owner], pid)
		}
	}
	return out
}

// procs reads e's processes, in tree order (each parent before its
// children, siblings by start), at most MaxProcs of them.
func (l *Lister) procs(e sbx.Entry, pids []int, withCmd bool, uptime float64, prev, cur *reading) ([]Process, string) {
	type rec struct {
		host  int
		st    Stat
		nspid []int
		rss   int64
	}
	recs := map[int]*rec{}
	for _, pid := range pids {
		st, err := l.Proc.ReadStat(pid)
		if err != nil {
			continue // it ended while listed
		}
		status, ok := l.Proc.ReadStatus(pid)
		if !ok {
			continue
		}
		recs[pid] = &rec{host: pid, st: st, nspid: status.NSpid, rss: status.RSS}
	}
	// the sandbox's own pid namespace is its first process's innermost
	level := -1
	if r := recs[e.PID]; r != nil {
		level = len(r.nspid) - 1
	}
	pidOf := func(r *rec) int {
		if level >= 0 && level < len(r.nspid) {
			return r.nspid[level]
		}
		return r.nspid[len(r.nspid)-1]
	}
	kids := map[int][]*rec{}
	var roots []*rec
	for _, r := range recs {
		if _, in := recs[r.st.PPid]; in && r.st.PPid != r.host {
			kids[r.st.PPid] = append(kids[r.st.PPid], r)
		} else {
			roots = append(roots, r)
		}
	}
	byStart := func(rs []*rec) {
		sort.Slice(rs, func(i, j int) bool {
			if rs[i].st.Start != rs[j].st.Start {
				return rs[i].st.Start < rs[j].st.Start
			}
			return rs[i].host < rs[j].host
		})
	}
	byStart(roots)
	var order []*rec
	var walk func(r *rec)
	walk = func(r *rec) {
		order = append(order, r)
		byStart(kids[r.host])
		for _, k := range kids[r.host] {
			walk(k)
		}
	}
	for _, r := range roots {
		walk(r)
	}
	note := ""
	if e.Mode == sbx.VM {
		note = NoteVM
	}
	if len(order) > MaxProcs {
		order, note = order[:MaxProcs], joinNote(note, NoteCut)
	}
	out := make([]Process, 0, len(order))
	for _, r := range order {
		p := Process{PID: pidOf(r), Start: r.st.Start, Name: r.st.Name, State: r.st.State,
			RSS: r.rss, Threads: r.st.Threads, First: e.PID > 0 && r.host == e.PID}
		if p.PID != r.host {
			p.HostPID = r.host
		}
		if par, in := recs[r.st.PPid]; in && par != r {
			p.PPid = pidOf(par)
		}
		if up := uptime - float64(r.st.Start)/ClockTicks; uptime > 0 && up >= 0 {
			p.Uptime = int64(up)
		}
		if withCmd {
			if cmd, ok := l.Proc.Cmdline(r.host); ok {
				p.Cmd = &cmd
			}
		}
		if n, ok := l.Proc.FDs(r.host); ok {
			p.FDs = &n
		}
		k := procKey{r.host, r.st.Start}
		cur.cpu[k] = r.st.CPU
		if prev != nil {
			if was, ok := prev.cpu[k]; ok && r.st.CPU >= was {
				if dt := cur.at.Sub(prev.at).Seconds(); dt > 0 {
					cores := math.Round(float64(r.st.CPU-was)/ClockTicks/dt*1000) / 1000 // ticks → cores
					p.CPU = &cores
				}
			}
		}
		out = append(out, p)
	}
	return out, note
}

func joinNote(a, b string) string {
	if a == "" {
		return b
	}
	return a + "; " + b
}

// readings is the reader's previous reading of tile (nil: none within
// cpuKeep) and the one this listing fills.
func (l *Lister) readings(reader, tile string, now time.Time) (prev, cur *reading) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for k, r := range l.prev {
		if now.Sub(r.at) > cpuKeep {
			delete(l.prev, k)
		}
	}
	if r, ok := l.prev[reader+"\x00"+tile]; ok {
		prev = &r
	}
	return prev, &reading{at: now, cpu: map[procKey]int64{}}
}

// keep stores cur as the reader's reading of tile — unless the previous
// one is less than a second old: a second tab polling between keeps the
// rates over the longer span.
func (l *Lister) keep(reader, tile string, now time.Time, prev, cur *reading) {
	if prev != nil && now.Sub(prev.at) < time.Second {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.prev == nil {
		l.prev = map[string]reading{}
	}
	l.prev[reader+"\x00"+tile] = *cur
}

// LimitOf is a leaf's caps on the wire: memory.max, pids.max, and cpu.max
// in cores.
func LimitOf(c cgroup.Caps) Limit {
	var l Limit
	if c.MemMax > 0 {
		v := c.MemMax
		l.Mem = &v
	}
	if c.PidsMax > 0 {
		v := c.PidsMax
		l.Pids = &v
	}
	if c.CPUQuota > 0 && c.CPUPeriod > 0 {
		v := math.Round(float64(c.CPUQuota)/float64(c.CPUPeriod)*1000) / 1000
		l.CPU = &v
	}
	return l
}
