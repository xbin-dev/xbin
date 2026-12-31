package boot

// capacity.go: how near this server is to its ends (GET /capacity,
// docs/protocol/runtime.md §The server's figures): people's instances and
// how often there was no room for one, encrypted volumes and FUSE mounts,
// requests a minute, the backends' memory. Each as it is now, the highest of
// thirty days with its time, and the limit where there is one.
//
// Nothing is walked for it. The tile history's slow tick (every 10 s while
// anything runs, none while nothing does) is its clock, xbind knows what runs
// and which volumes it mounted, and the busiest minute is in the tiles' own
// histories. Two things cost a look and are looked at once a minute, or every
// ten seconds while somebody has the page open: the system's table of mounts,
// for the other programs' FUSE mounts, and the memory, two files for each tile
// that runs. The highs are kept in tilehist (highs.go).

import (
	"net/http"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/tilehist"
)

// The figures' names in the store of highs.
const (
	figPeople     = "people"
	figVolumes    = "volumes"
	figFuseMounts = "fuseMounts"
	figRequests   = "requests"
	figMemory     = "memory"
	countCapsHit  = "capsHit"
)

const (
	// slowEvery is how old a slow reading may get between two ticks, and
	// lookEvery how old for somebody who asks.
	slowEvery = time.Minute
	lookEvery = 10 * time.Second
)

// capacitySources are where the numbers come from (tests stand their own in).
type capacitySources struct {
	isAdmin   func(auth.Principal) bool
	people    func() int                       // people's instances that run
	held      func() int64                     // the memory the backends hold: read slowly
	capHits   func() (n int64, last time.Time) // how often there was no room since xbind started
	volumes   func() int                       // the encrypted volumes that are mounted
	others    func() int                       // FUSE mounts that aren't those: read slowly
	mountMax  func() int                       // the server's limit of FUSE mounts, 0: none
	peopleMax func() int                       // the number of people's instances an admin set for the workspace, 0: none
	memory    func() (total, free int64)       // the server's, bytes: read slowly
}

type capacity struct {
	hist *tilehist.Store
	src  capacitySources

	mu     sync.Mutex
	hits   int64     // of capHits, those already in the store
	slowAt time.Time // when what follows was read
	slow   slowLook
}

// slowLook is what costs a look.
type slowLook struct {
	held        int64 // the memory the backends hold
	total, free int64 // the server's
	others      int   // FUSE mounts of other programs
}

func newCapacity(hist *tilehist.Store, src capacitySources) *capacity {
	c := &capacity{hist: hist, src: src}
	hist.SetOnTick(func(now time.Time) { c.look(now, slowEvery) })
	return c
}

// registerCapacity mounts GET /capacity over h, st's tile history.
func (st *State) registerCapacity(srv *server.Server, h *tilehist.Store) {
	c := newCapacity(h, capacitySources{
		isAdmin: st.Broker.IsAdmin,
		people:  st.Run.PeopleRunning,
		held:    st.Run.BackendsHeld,
		capHits: func() (n int64, last time.Time) {
			for _, hit := range st.Run.PartitionCapHits() {
				n += int64(hit.Count)
				if hit.At.After(last) {
					last = hit.At
				}
			}
			return n, last
		},
		volumes:  st.Broker.OpenVolumes,
		others:   st.Broker.OtherFuseMounts,
		mountMax: resenc.MountMax,
		// Without a number the memory they take limits people's instances: how
		// many more fit moves with each that starts and isn't an end to be near
		// of. That it was reached is what capHits counts.
		peopleMax: func() int { _, set := st.Broker.PartitionCaps(""); return set },
		memory:    func() (total, free int64) { return hostMachine.memory(), hostMachine.available() },
	})
	srv.RegisterAPI("GET /capacity", c.serve)
}

// figure is one of the server's figures.
type figure struct {
	Now    int64 `json:"now"`
	Days30 high  `json:"days30"`
	Limit  int64 `json:"limit,omitempty"`
}

// high is a highest value and when it was (unix seconds).
type high struct {
	High int64 `json:"high"`
	At   int64 `json:"at,omitempty"`
}

// capsHit counts how often there was no room for people's instances, in the
// workspace or in one tile: each start that was refused or put off, and each
// quiet instance that was stopped for somebody's start or because the server
// was short of memory (runner.PartitionCapHits).
type capsHit struct {
	Days30 int64 `json:"days30"`
	At     int64 `json:"at,omitempty"` // the last
}

type capacityAnswer struct {
	At     int64 `json:"at"`
	People struct {
		figure
		CapsHit capsHit `json:"capsHit"`
	} `json:"people"`
	Volumes    figure `json:"volumes"`
	FuseMounts figure `json:"fuseMounts"`
	Requests   figure `json:"requests"` // a minute
	Memory     struct {
		figure
		InUse int64 `json:"inUse"` // what everything on the server takes now, the backends included
	} `json:"memory"` // bytes
}

// look answers the figures at now, and notes them in the store of highs. What
// costs a look is read again when it is older than age.
func (c *capacity) look(now time.Time, age time.Duration) (a capacityAnswer) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if d := now.Sub(c.slowAt); c.slowAt.IsZero() || d < 0 || d >= age {
		c.slowAt = now
		c.slow = slowLook{held: c.src.held(), others: c.src.others()}
		c.slow.total, c.slow.free = c.src.memory()
	}
	if n, at := c.src.capHits(); n > c.hits {
		c.hist.AddCount(countCapsHit, n-c.hits, at)
		c.hits = n
	}
	fig := func(name string, v int64, at time.Time, limit int64) figure {
		c.hist.NoteHigh(name, v, at)
		return figure{Now: v, Limit: max(limit, 0)}
	}
	volumes := int64(c.src.volumes())
	requests, minute := c.hist.Minute()
	a.At = now.Unix()
	a.People.figure = fig(figPeople, int64(c.src.people()), now, int64(c.src.peopleMax()))
	a.Volumes = fig(figVolumes, volumes, now, 0)
	a.FuseMounts = fig(figFuseMounts, volumes+int64(c.slow.others), now, int64(c.src.mountMax())) // (read each time: whoever raised it asks at once)
	a.Requests = fig(figRequests, requests, minute, 0)
	a.Memory.figure = fig(figMemory, c.slow.held, c.slowAt, c.slow.total)
	a.Memory.InUse = max(c.slow.total-c.slow.free, 0)
	return a
}

// read is look with the highs of thirty days.
func (c *capacity) read() capacityAnswer {
	a := c.look(c.hist.Now(), lookEvery)
	highs, counts := c.hist.Highs()
	for name, f := range map[string]*figure{figPeople: &a.People.figure, figVolumes: &a.Volumes, figFuseMounts: &a.FuseMounts, figRequests: &a.Requests, figMemory: &a.Memory.figure} {
		f.Days30 = high{highs[name].V, highs[name].At}
	}
	a.People.CapsHit = capsHit{counts[countCapsHit].V, counts[countCapsHit].At}
	return a
}

// serve answers GET /capacity to administrators.
func (c *capacity) serve(w http.ResponseWriter, r *http.Request) {
	if !c.src.isAdmin(auth.PrincipalOf(r)) {
		http.Error(w, "admin only", http.StatusForbidden)
		return
	}
	server.WriteJSON(w, http.StatusOK, c.read())
}
