package boot

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/tilehist"
	"github.com/xbin-dev/xbin/internal/users"
)

// capClock is a test's time; its timers never fire by themselves.
type capClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *capClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}
func (c *capClock) AfterFunc(time.Duration, func()) func() bool { return func() bool { return true } }
func (c *capClock) add(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

// capRig is the server's figures over a machine a test sets.
type capRig struct {
	*capacity
	clock                 *capClock
	hist                  *tilehist.Store
	backends, people      int
	volumes, others       int
	most                  resenc.Most
	mountMax, peopleMax   int
	hits                  int64
	hitAt                 time.Time
	held, memTotal, memIn int64
	tables, helds         int // how often the mount table and the memory were read
}

func newCapRig(t *testing.T, root string, at time.Time) *capRig {
	t.Helper()
	r := &capRig{clock: &capClock{now: at}, mountMax: 1000, peopleMax: 128, memTotal: 8 << 30}
	r.hist = tilehist.New(root, r.clock)
	r.capacity = newCapacity(r.hist, capacitySources{
		isAdmin: func(p auth.Principal) bool { return p.IsAdmin() },
		running: func() (int, int) { return r.backends, r.people },
		held:    func() int64 { r.helds++; return r.held },
		capHits: func() (int64, time.Time) { return r.hits, r.hitAt },
		volumes: func() (int, resenc.Most) {
			m := r.most
			r.most = resenc.Most{N: r.volumes, At: r.clock.Now()}
			return r.volumes, m
		},
		others:    func() int { r.tables++; return r.others },
		mountMax:  func() int { return r.mountMax },
		peopleMax: func() int { return r.peopleMax },
		memory:    func() (int64, int64) { return r.memTotal, r.memTotal - r.memIn },
	})
	return r
}

// mount sets how many volumes are mounted, as resenc counts them.
func (r *capRig) mount(n int) {
	if r.volumes = n; n > r.most.N {
		r.most = resenc.Most{N: n, At: r.clock.Now()}
	}
}

// tick is what the slow tick tells while something runs.
func (r *capRig) tick() {
	r.capacity.tick(r.clock.Now(), tilehist.Snapshot{Backends: r.backends, People: r.people, Busy: true})
}

func (r *capRig) get(t *testing.T) (a capacityAnswer) {
	t.Helper()
	code, body := capAsk(r.capacity, auth.Principal{Owner: true})
	if code != http.StatusOK {
		t.Fatalf("GET /capacity: %d %s", code, body)
	}
	if err := json.Unmarshal([]byte(body), &a); err != nil {
		t.Fatal(err)
	}
	return a
}

func capAsk(c *capacity, p auth.Principal) (int, string) {
	req := httptest.NewRequest("GET", "/api/xbin/capacity", nil)
	req = req.WithContext(auth.WithPrincipal(req.Context(), p))
	rec := httptest.NewRecorder()
	c.serve(rec, req)
	return rec.Code, rec.Body.String()
}

func capNoon(day int) time.Time { return time.Date(2026, 12, day, 12, 0, 0, 0, time.Local) }

// Each figure now, its high of today and of thirty days with their times,
// the limit where there is one, and whether it came near it.
func TestCapacityFigures(t *testing.T) {
	root := t.TempDir()
	r := newCapRig(t, root, capNoon(20))
	r.backends, r.people, r.others, r.held, r.memIn = 40, 25, 7, 3<<30, 5<<30
	r.mount(60)
	for range 90 {
		r.hist.Request("apps/x", tilehist.PeerPeople, 200, time.Millisecond, 0)
	}
	r.tick()
	busy := r.clock.Now()
	r.clock.add(6 * 24 * time.Hour) // the 26th
	r.backends, r.people, r.held = 12, 3, 1<<30
	r.mount(20)
	r.clock.add(30 * time.Second) // (on a half minute)
	for range 10 {
		r.hist.Request("apps/x", tilehist.PeerPeople, 200, time.Millisecond, 0)
	}
	r.clock.add(time.Minute)
	r.tick()
	quiet := r.clock.Now()
	r.clock.add(20 * time.Second)
	r.people = 2

	a := r.get(t)
	at := func(t time.Time) int64 { return t.Unix() }
	want := capacityAnswer{
		At: at(r.clock.Now()), Since: at(busy),
		People:     peopleFigure{figure: figure{Now: 2, Today: high{3, at(quiet)}, Days30: high{25, at(busy)}, Limit: 128}},
		Backends:   figure{Now: 12, Today: high{12, at(quiet)}, Days30: high{40, at(busy)}},
		Volumes:    figure{Now: 20, Today: high{20, at(quiet)}, Days30: high{60, at(busy)}},
		FuseMounts: figure{Now: 27, Today: high{27, at(quiet)}, Days30: high{67, at(busy)}, Limit: 1000}, // the other programs' on top
		Requests:   figure{Now: 10, Today: high{10, at(quiet) - 60 - 30}, Days30: high{90, at(busy)}},
		Memory:     memoryFigure{figure: figure{Now: 1 << 30, Today: high{1 << 30, at(quiet)}, Days30: high{3 << 30, at(busy)}, Limit: 8 << 30}, InUse: 5 << 30},
	}
	if a != want {
		t.Errorf("GET /capacity\n got %+v\nwant %+v", a, want)
	}

	// it is there after a restart
	r.hist.Close()
	b := newCapRig(t, root, capNoon(27))
	if a := b.get(t); a.People.Days30 != (high{25, at(busy)}) || a.People.Today.High != 0 || a.People.Now != 0 || a.Since != at(busy) {
		t.Errorf("after a restart the next day: %+v", a.People)
	}
}

// Near its end is four fifths of the limit, now or in the thirty days; what
// has no limit never is.
func TestCapacityNear(t *testing.T) {
	r := newCapRig(t, "", capNoon(1))
	r.others, r.mountMax = 0, 1000
	r.mount(799)
	if a := r.get(t); a.FuseMounts.Near {
		t.Errorf("799 of 1000 is near: %+v", a.FuseMounts)
	}
	r.others = 1
	r.clock.add(time.Minute)
	r.mount(799)
	if a := r.get(t); !a.FuseMounts.Near || a.Volumes.Near {
		t.Errorf("800 of 1000 isn't near: %+v (volumes %+v)", a.FuseMounts, a.Volumes)
	}
	r.mount(3)
	r.clock.add(24 * time.Hour)
	if a := r.get(t); !a.FuseMounts.Near {
		t.Errorf("it came near yesterday: %+v", a.FuseMounts)
	}
	// the limit was raised: it isn't near the new one, from the next question on
	r.mountMax = 20000
	if a := r.get(t); a.FuseMounts.Near || a.FuseMounts.Limit != 20000 {
		t.Errorf("after the limit was raised: %+v", a.FuseMounts)
	}
	// none at all (xbind runs as root)
	r.mountMax = 0
	_, body := capAsk(r.capacity, auth.Principal{Owner: true})
	var raw map[string]map[string]any
	_ = json.Unmarshal([]byte(body), &raw)
	if _, ok := raw["fuseMounts"]["limit"]; ok || raw["fuseMounts"]["near"] != nil {
		t.Errorf("without a limit: %v", raw["fuseMounts"])
	}
}

// The starts that met a cap are counted a day at a time from the runner's
// count since xbind started, each once, and go on after a restart.
func TestCapacityCapsHit(t *testing.T) {
	root := t.TempDir()
	r := newCapRig(t, root, capNoon(1))
	r.hits, r.hitAt = 4, r.clock.Now()
	r.tick()
	r.tick()
	r.clock.add(24 * time.Hour)
	r.hits, r.hitAt = 6, r.clock.Now()
	if a := r.get(t).People.CapsHit; a != (capsHit{Today: 2, Days30: 6, At: r.hitAt.Unix()}) {
		t.Errorf("on the second day: %+v", a)
	}
	r.hits, r.hitAt = 7, r.clock.Now() // after the last tick: the stop still tells it
	r.hist.Close()
	b := newCapRig(t, root, r.clock.Now().Add(time.Hour))
	b.hits, b.hitAt = 1, b.clock.Now() // this xbind's first
	if a := b.get(t).People.CapsHit; a.Today != 4 || a.Days30 != 8 {
		t.Errorf("after a restart: %+v, want 3+1 today, 4+3+1 in all", a)
	}
}

// A page that asks every second doesn't read the server's table of mounts,
// nor every tile's memory, at each question; the slow tick does it once a
// minute.
func TestCapacityReadsTheTableSeldom(t *testing.T) {
	r := newCapRig(t, "", capNoon(1))
	for range 60 {
		r.get(t)
		r.clock.add(time.Second)
	}
	if r.tables > 7 || r.helds != r.tables {
		t.Errorf("60 questions in a minute: %d reads of the mount table, %d of the memory", r.tables, r.helds)
	}
	r.tables = 0
	for range 60 { // ten minutes of ticks
		r.tick()
		r.clock.add(tilehist.Tick)
	}
	if r.tables > 11 {
		t.Errorf("60 ticks in ten minutes: %d reads of the mount table", r.tables)
	}
	// what xbind mounted since the last look counts at once
	r.mount(41)
	if a := r.get(t); a.Volumes.Now != 41 || a.FuseMounts.Now != 41 {
		t.Errorf("right after a mount: %+v", a.FuseMounts)
	}
}

// Ticks, questions, requests and mounts all at once: nothing is lost and
// nothing counted twice (the race detector watches the rest).
func TestCapacityAtOnce(t *testing.T) {
	r := newCapRig(t, t.TempDir(), capNoon(1))
	var mu sync.Mutex // the rig's own fields: the sources are asked one at a time
	r.capacity.src.running = func() (int, int) { return 7, 3 }
	r.capacity.src.capHits = func() (int64, time.Time) {
		mu.Lock()
		defer mu.Unlock()
		if r.hits < 50 {
			r.hits++
		}
		return r.hits, r.clock.Now()
	}
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 200 {
				switch g % 4 {
				case 0:
					r.capacity.tick(r.clock.Now(), tilehist.Snapshot{Backends: 7, People: 3})
				case 1:
					r.get(t)
				default:
					r.hist.Request("apps/x", tilehist.PeerPeople, 200, time.Millisecond, 0)
				}
			}
		}()
	}
	wg.Wait()
	a := r.get(t)
	if a.People.CapsHit.Today != 50 || a.Requests.Today.High != 800 || a.Backends.Today.High != 7 || a.People.Today.High != 3 {
		t.Errorf("caps hit %d (want 50), busiest minute %d (want 800), %d backends, %d people", a.People.CapsHit.Today, a.Requests.Today.High, a.Backends.Today.High, a.People.Today.High)
	}
}

// Administrators only: not a tile's credential, not another person.
func TestCapacityWhoMayRead(t *testing.T) {
	r := newCapRig(t, "", capNoon(1))
	for _, c := range []struct {
		who  string
		p    auth.Principal
		code int
	}{
		{"the owner token", auth.Principal{Owner: true, Via: "bearer"}, 200},
		{"an admin", person("ada", users.RoleAdmin, nil), 200},
		{"a user", person("rea", users.RoleUser, map[string]string{"*": users.LevelTerminal}), 403},
		{"a tile's backend", auth.Principal{Component: "apps/x", Via: "instance"}, 403},
		{"nobody", auth.Principal{}, 403},
	} {
		if code, body := capAsk(r.capacity, c.p); code != c.code {
			t.Errorf("%s: %d %s, want %d", c.who, code, body, c.code)
		}
	}
}

// A booted xbind answers it: the route, the machine's memory and the limit
// of mounts are wired.
func TestCapacityBooted(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a workspace")
	}
	d := zsBoot(t, zsWorkspace(t))
	code, body := d.do(t, "GET", "/api/xbin/capacity", "Bearer "+d.owner)
	if code != http.StatusOK {
		t.Fatalf("GET /capacity: %d %s", code, body)
	}
	var a capacityAnswer
	if err := json.Unmarshal(body, &a); err != nil {
		t.Fatal(err)
	}
	if a.Memory.Limit != testMemTotal || a.Memory.InUse != testMemTotal-testMemFree {
		t.Errorf("memory: %+v, want the machine's %d, %d of it free", a.Memory, int64(testMemTotal), int64(testMemFree))
	}
	if a.FuseMounts.Limit != int64(resenc.MountMax()) || a.At == 0 {
		t.Errorf("the limits: %s", body)
	}
	// how many people's instances the memory has room for moves with every one
	// that starts: only a number that an admin set is a limit to be near of
	if a.People.Limit != 0 {
		t.Errorf("nobody set a number of people's instances: %s", body)
	}
	if code, body := d.post(t, "/api/xbin/partitions/limits", `{"maxRunning":21}`, "Bearer "+d.owner); code != http.StatusOK {
		t.Fatalf("POST /partitions/limits: %d %s", code, body)
	}
	_, body = d.do(t, "GET", "/api/xbin/capacity", "Bearer "+d.owner)
	if a = (capacityAnswer{}); json.Unmarshal(body, &a) != nil || a.People.Limit != 21 {
		t.Errorf("21 set for the workspace: %s", body)
	}
	for _, k := range []string{`"people"`, `"backends"`, `"volumes"`, `"fuseMounts"`, `"requests"`, `"memory"`, `"capsHit"`, `"today"`, `"days30"`} {
		if !strings.Contains(string(body), k) {
			t.Errorf("the answer lacks %s: %s", k, body)
		}
	}
}
