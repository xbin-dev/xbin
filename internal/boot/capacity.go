package boot

// capacity.go: how near this server is to its ends (GET /capacity,
// docs/protocol/runtime.md §The server's figures): people's instances and
// how often their starts met the limit, backends, encrypted volumes and FUSE
// mounts, requests a minute, the backends' memory. Each as it is now, the
// highest of today and of thirty days with its time, and the limit where
// there is one.
//
// Nothing is walked for it. The tile history's slow tick (every 10 s while
// anything runs, none while nothing does) has counted what runs from its own
// look at it and tells it here; what would be missed between two ticks, the
// most volumes at once and the busiest minute, is kept where it happens
// until it is asked for. Two things cost a look and are looked at once a
// minute, or every ten seconds while somebody has the page open: the
// system's table of mounts, for the other programs' FUSE mounts, and the
// memory, two files for each tile that runs. The highs are kept in tilehist
// (highs.go).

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
	figBackends   = "backends"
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
	// nearPercent of its limit is near it.
	nearPercent = 80
)

// capacitySources are where the numbers come from (tests stand their own in).
type capacitySources struct {
	isAdmin   func(auth.Principal) bool
	running   func() (backends, people int)      // the runner's, now
	held      func() int64                       // the memory the backends hold: read slowly
	capHits   func() (n int64, last time.Time)   // how often starts met the caps since xbind started
	volumes   func() (now int, most resenc.Most) // the encrypted volumes, and the most since the last call
	others    func() int                         // FUSE mounts that aren't those: read slowly
	mountMax  func() int                         // the server's limit of FUSE mounts, 0: none
	peopleMax func() int                         // the number of people's instances an admin set for the workspace, 0: none
	memory    func() (total, free int64)         // the server's, bytes: read slowly
}

type capacity struct {
	hist *tilehist.Store
	src  capacitySources

	mu     sync.Mutex
	hits   int64     // of capHits, those already in the store
	slowAt time.Time // when what follows was read
	slow   slowLook
}

// slowLook is what costs a look (readSlow).
type slowLook struct {
	held        int64 // the memory the backends hold
	total, free int64 // the server's
	others      int   // FUSE mounts of other programs
}

func newCapacity(hist *tilehist.Store, src capacitySources) *capacity {
	c := &capacity{hist: hist, src: src}
	hist.SetOnTick(c.tick)
	return c
}

// registerCapacity mounts GET /capacity over h, st's tile history.
func (st *State) registerCapacity(srv *server.Server, h *tilehist.Store) {
	c := newCapacity(h, capacitySources{
		isAdmin: st.Broker.IsAdmin,
		running: st.Run.Running,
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

// tick notes what the slow tick has seen (tilehist.SetOnTick), once more as
// xbind stops.
func (c *capacity) tick(now time.Time, snap tilehist.Snapshot) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.readSlow(now, slowEvery)
	c.note(now, snap.Backends, snap.People)
}

// readSlow reads what costs a read again when it is older than age (c.mu
// held).
func (c *capacity) readSlow(now time.Time, age time.Duration) {
	if d := now.Sub(c.slowAt); !c.slowAt.IsZero() && d >= 0 && d < age {
		return
	}
	c.slowAt = now
	c.slow = slowLook{held: c.src.held(), others: c.src.others()}
	c.slow.total, c.slow.free = c.src.memory()
}

// note puts the values of now, and what happened since the last note, into
// the store of highs (c.mu held). It answers the volumes mounted now and the
// last whole minute's requests.
func (c *capacity) note(now time.Time, backends, people int) (volumes int, requests int64) {
	c.hist.NoteHigh(figBackends, int64(backends), now)
	c.hist.NoteHigh(figPeople, int64(people), now)
	c.hist.NoteHigh(figMemory, c.slow.held, c.slowAt)
	volumes, most := c.src.volumes()
	c.hist.NoteHigh(figVolumes, int64(most.N), most.At)
	c.hist.NoteHigh(figVolumes, int64(volumes), now)
	if most.N > 0 {
		c.hist.NoteHigh(figFuseMounts, int64(most.N+c.slow.others), most.At)
	}
	c.hist.NoteHigh(figFuseMounts, int64(volumes+c.slow.others), now)
	requests, busiest := c.hist.Minutes()
	c.hist.NoteHigh(figRequests, busiest.V, time.Unix(busiest.At, 0))
	if n, at := c.src.capHits(); n > c.hits {
		c.hist.AddCount(countCapsHit, n-c.hits, at)
		c.hits = n
	}
	return volumes, requests
}

// high is a highest value and when it was (unix seconds).
type high struct {
	High int64 `json:"high"`
	At   int64 `json:"at,omitempty"`
}

// figure is one of the server's figures.
type figure struct {
	Now    int64 `json:"now"`
	Today  high  `json:"today"`
	Days30 high  `json:"days30"`
	Limit  int64 `json:"limit,omitempty"`
	Near   bool  `json:"near,omitempty"` // now, or the highest of the thirty days, is at nearPercent of the limit or past it
}

// capsHit counts how often there was no room for people's instances, in the
// workspace or in one tile: a start was refused, put off or given the place of
// somebody's quiet instance, or a quiet one stopped because the server was
// short of memory (runner.PartitionCapHits).
type capsHit struct {
	Today  int64 `json:"today"`
	Days30 int64 `json:"days30"`
	At     int64 `json:"at,omitempty"` // the last
}

type peopleFigure struct {
	figure
	CapsHit capsHit `json:"capsHit"`
}

type memoryFigure struct {
	figure
	InUse int64 `json:"inUse"` // what everything on the server takes now, the backends included
}

type capacityAnswer struct {
	At         int64        `json:"at"`
	Since      int64        `json:"since,omitempty"` // since when the highs are kept
	People     peopleFigure `json:"people"`
	Backends   figure       `json:"backends"`
	Volumes    figure       `json:"volumes"`
	FuseMounts figure       `json:"fuseMounts"`
	Requests   figure       `json:"requests"` // a minute
	Memory     memoryFigure `json:"memory"`   // bytes
}

func (c *capacity) read() capacityAnswer {
	now := c.hist.Now()
	backends, people := c.src.running()
	c.mu.Lock()
	c.readSlow(now, lookEvery)
	volumes, requests := c.note(now, backends, people)
	slow := c.slow
	c.mu.Unlock()

	v := c.hist.Highs()
	fig := func(name string, now, limit int64) figure {
		h := v.High[name]
		f := figure{Now: now, Today: high{h.Today.V, h.Today.At}, Days30: high{h.Days30.V, h.Days30.At}, Limit: max(limit, 0)}
		f.Near = f.Limit > 0 && max(f.Now, f.Days30.High)*100 >= nearPercent*f.Limit
		return f
	}
	hits := v.Count[countCapsHit]
	return capacityAnswer{
		At: now.Unix(), Since: v.Since,
		People: peopleFigure{fig(figPeople, int64(people), int64(c.src.peopleMax())),
			capsHit{Today: hits.Today.V, Days30: hits.Days30.V, At: hits.Days30.At}},
		Backends:   fig(figBackends, int64(backends), 0),
		Volumes:    fig(figVolumes, int64(volumes), 0),
		FuseMounts: fig(figFuseMounts, int64(volumes+slow.others), int64(c.src.mountMax())), // (read each time: whoever raised it asks at once)
		Requests:   fig(figRequests, requests, 0),
		Memory:     memoryFigure{fig(figMemory, slow.held, slow.total), max(slow.total-slow.free, 0)},
	}
}

// serve answers GET /capacity to administrators.
func (c *capacity) serve(w http.ResponseWriter, r *http.Request) {
	if !c.src.isAdmin(auth.PrincipalOf(r)) {
		http.Error(w, "admin only", http.StatusForbidden)
		return
	}
	server.WriteJSON(w, http.StatusOK, c.read())
}
