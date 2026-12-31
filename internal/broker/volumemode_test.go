package broker

// volumemode_test.go: whoever has a volume in a mode that it wouldn't be
// mounted in now is stopped, and the backends start again.

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/resenc"
	"github.com/xbin-dev/xbin/internal/resenc/resenctest"
	"github.com/xbin-dev/xbin/internal/runner"
	"github.com/xbin-dev/xbin/internal/users"
	"github.com/xbin-dev/xbin/internal/util"
)

// modeFx is apps/calendar and a tile nested in its scope, both with its files,
// and a runner and a sandbox runtime that note what they are asked. A backend
// that is started has its volumes until it is stopped.
type modeFx struct {
	t   *testing.T
	b   *Broker
	k   *resenctest.Kernel
	sbx *fakeTileSbx

	mu   sync.Mutex
	log  []string
	runs map[string]*runner.VolumeHold // tile → what its backend has
	idle chan struct{}                 // a change of mode is over
}

const fxSide = "apps/calendar/side"

func newModeFx(t *testing.T) *modeFx {
	t.Helper()
	b, _, k := volumeFx(t)
	nsWrite(t, b.Reg.Root, map[string]string{fxSide + "/xbin.json": `{"runtime":"go"}`})
	if err := b.Reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	mayUse(t, b, fxSide, "res:apps/calendar/files", "res:apps/calendar/db")
	f := &modeFx{t: t, b: b, k: k, runs: map[string]*runner.VolumeHold{}, idle: make(chan struct{}, 16)}
	f.sbx = &fakeTileSbx{running: []TileSandbox{{Tile: fxCalendar, Name: "box", Res: []string{"res:apps/calendar/files"}}, {Tile: fxChat, Name: "other", Res: []string{"res:workspace/wsfiles"}}}}
	b.SetTileSandboxes(f.sbx)
	b.OnGrantChange = func(tile string) { f.note("changed " + tile) }
	b.PauseBackends = func(tiles []string) (resume func()) {
		f.note("stop " + strings.Join(tiles, " "))
		var ran []string
		for _, tile := range tiles {
			if f.stop(tile) {
				ran = append(ran, tile)
			}
		}
		return func() {
			for _, tile := range ran {
				f.start(tile, 0)
			}
			f.note("start " + strings.Join(ran, " "))
			f.idle <- struct{}{}
		}
	}
	t.Cleanup(func() {
		for tile := range f.runs {
			f.stop(tile)
		}
	})
	return f
}

func (f *modeFx) note(s string) { f.mu.Lock(); f.log = append(f.log, s); f.mu.Unlock() }

func (f *modeFx) took() (log []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	log, f.log = f.log, nil
	return log
}

// changed waits until a change of mode is over: who had to stop has, and what
// ran runs again.
func (f *modeFx) changed() {
	f.t.Helper()
	select {
	case <-f.idle:
	case <-time.After(20 * time.Second):
		f.t.Fatalf("no change of mode came to its end; so far: %q", f.took())
	}
}

func (f *modeFx) start(tile string, wait time.Duration) {
	f.t.Helper()
	c, _ := f.b.Reg.Component(tile)
	h, err := f.b.HoldVolumes(c, "", "", tile, wait)
	if err != nil {
		f.t.Errorf("%s doesn't start: %v", tile, err)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runs[tile] = h
}

func (f *modeFx) stop(tile string) (ran bool) {
	f.mu.Lock()
	h := f.runs[tile]
	delete(f.runs, tile)
	f.mu.Unlock()
	h.Release()
	return h != nil
}

// containers grants cap:containers to apps/calendar, or takes it.
func (f *modeFx) containers(on bool) {
	f.t.Helper()
	method, h, grant := "POST", f.b.apiGrantsAdd, `{"from":"apps/calendar","target":"cap:containers","role":"writer"}`
	if !on {
		method, h = "DELETE", f.b.apiGrantsRevoke
	}
	if w := call(f.t, h, wsOwner, method, "/grants", grant, nil); w.Code != 200 {
		f.t.Fatalf("%s: %d %s", method, w.Code, w.Body)
	}
}

// mode is how main's files are mounted.
func (f *modeFx) mode() string {
	for _, m := range f.b.resenc.Mounts() {
		if m.ScopeKey == "apps~calendar" && m.Name == "files" {
			return map[bool]string{true: "single-tenant", false: "plain"}[m.SingleTenant]
		}
	}
	return "not mounted"
}

// cap:containers comes and goes: every backend that has the scope's files as
// they were mounted before is stopped, all of them before one starts again,
// and has them in the new way then. The tile that got the grant isn't changed
// on top of that.
func TestContainersChangeHands(t *testing.T) {
	f := newModeFx(t)
	f.start(fxCalendar, 0)
	f.start(fxSide, 0)
	f.start(fxChat, 0) // the workspace's files: another scope
	for _, on := range []bool{true, false} {
		f.containers(on)
		f.changed()
		if got, want := f.took(), []string{"stop apps/calendar apps/calendar/side", "start apps/calendar apps/calendar/side"}; !slices.Equal(got, want) {
			t.Errorf("cap:containers %v: %q, want %q", on, got, want)
		}
		if got := f.mode(); got != map[bool]string{true: "single-tenant", false: "plain"}[on] {
			t.Errorf("cap:containers %v: the files are mounted %s", on, got)
		}
	}
	// nobody has them the old way: the tile alone starts anew, for what it may do
	f.stop(fxCalendar)
	f.stop(fxSide)
	f.containers(true)
	if got := f.took(); !slices.Equal(got, []string{"changed apps/calendar"}) {
		t.Errorf("a grant while nothing of the scope runs: %q", got)
	}
}

// An org's ceiling takes cap:containers without any grant being touched.
func TestACeilingTakesContainers(t *testing.T) {
	f := newModeFx(t)
	f.containers(true)
	f.took()
	f.start(fxCalendar, 0)
	f.start(fxSide, 0)
	f.b.usersEvent()
	if got := f.took(); len(got) != 0 {
		t.Errorf("a change of people that concerns nobody: %q", got)
	}
	if err := f.b.Users.SetPolicy([]users.PolicyRow{{Tiles: "apps/*", Deny: []string{"xbin-caps"}}}); err != nil {
		t.Fatal(err)
	}
	f.b.usersEvent()
	f.changed()
	if got := f.took(); !slices.Equal(got, []string{"stop apps/calendar apps/calendar/side", "start apps/calendar apps/calendar/side"}) || f.mode() != "plain" {
		t.Errorf("a ceiling: %q, and the files are mounted %s", got, f.mode())
	}
}

// A tile sandbox that has the files the old way stops with the backends, and
// only then do those start again: it would keep the volume from them.
func TestASandboxHasTheFilesTheOldWay(t *testing.T) {
	f := newModeFx(t)
	box, err := f.b.HoldResourceMount(fxCalendar, "res:apps/calendar/files", "sandbox box", 0)
	if err != nil {
		t.Fatal(err)
	}
	f.sbx.onStop = box.Release
	f.start(fxSide, 0)
	f.containers(true)
	f.changed()
	ev := f.sbx.events()
	if len(ev) != 1 || ev[0] != "stopWhere [box]: its tile's scope changed how its resources are mounted (cap:containers): stopped, state kept — start it again" {
		t.Errorf("the sandbox runtime was asked %q", ev)
	}
	if f.mode() != "single-tenant" {
		t.Errorf("the backend has the files mounted %s", f.mode())
	}
	if box, err := f.b.HoldResourceMount(fxCalendar, "res:apps/calendar/files", "sandbox box", 0); err != nil {
		t.Errorf("the sandbox starts again: %v", err)
	} else {
		box.Release()
	}
}

// A resource gets another type, in a scope that hosts containers: nobody is
// stopped for it, until somebody starts who needs the volume in the other mode
// and finds others that have it. He waits for them, and has it.
func TestAStartFindsTheOldMode(t *testing.T) {
	f := newModeFx(t)
	f.containers(true)
	f.took()
	f.start(fxSide, 0)
	redeclare(t, f.b, f.b.Reg.Root+"/apps/calendar/scope.json", "files", "sqlite")
	f.b.Provision()
	if got := f.took(); len(got) != 0 {
		t.Errorf("a save stopped somebody: %q", got)
	}
	if f.mode() != "single-tenant" {
		t.Fatalf("fixture: the files are mounted %s", f.mode())
	}
	c, _ := f.b.Reg.Component(fxCalendar)
	h, err := f.b.HoldVolumes(c, "", "", fxCalendar, 20*time.Second)
	if err != nil {
		t.Fatalf("a start that needs the other mode: %v", err)
	}
	defer h.Release()
	f.changed()
	if got := f.took(); !slices.Equal(got, []string{"stop apps/calendar/side", "start apps/calendar/side"}) || f.mode() != "plain" {
		t.Errorf("asked: %q, and the volume is mounted %s", got, f.mode())
	}
}

// Who only finds an earlier version of his own in the old mode tells nobody to
// go, and doesn't wait: that one is his runner's to stop, and the error names
// it alone. Whoever can't be stopped is named.
func TestTheOldModeIsHisOwn(t *testing.T) {
	f := newModeFx(t)
	f.start(fxCalendar, 0)
	if err := f.b.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) {
		ws.Grants = append(ws.Grants, registry.Grant{From: fxCalendar, Target: ContainersCap, Role: "writer"})
	}); err != nil {
		t.Fatal(err)
	}
	c, _ := f.b.Reg.Component(fxCalendar)
	asked := atomic.Int32{}
	f.b.resenc.OnStep(func(at string) {
		if at == "use: counted" {
			asked.Add(1)
		}
	})
	_, err := f.b.HoldVolumes(c, "", "", fxCalendar, 0)
	in := (*resenc.InUseError)(nil)
	if !errors.As(err, &in) || !errors.Is(err, resenc.ErrOtherMode) || !slices.Equal(in.By, []string{fxCalendar}) {
		t.Fatalf("its next version: %v, want it refused for its earlier one alone", err)
	}
	if n := asked.Load(); n != 2 {
		t.Errorf("its two volumes were asked for %d times: it waited", n)
	}
	if got := f.took(); len(got) != 0 {
		t.Errorf("somebody was told to go: %q", got)
	}
	// a backup has it as it is: nobody stops that
	k, _ := f.b.resKeys(resTarget{Scope: fxCalendar, Name: "files"}, util.MainDeployment)
	backup, err := f.b.resenc.Use(resenc.Volume{Label: k.FSLabel, ScopeKey: k.DirKey, Name: k.Name, AsMounted: true}, "a backup", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	f.stop(fxCalendar)
	for range 2 {
		if _, err := f.b.HoldVolumes(c, "", "", fxCalendar, time.Millisecond); !errors.As(err, &in) || !slices.Equal(in.By, []string{"a backup"}) || !strings.HasSuffix(err.Error(), "for a backup") {
			t.Errorf("while a backup has the volume: %v", err)
		}
	}
	if got := f.took(); len(got) != 0 {
		t.Errorf("somebody was told to go: %q", got)
	}
	backup.Release()
	f.start(fxCalendar, 0)
}

// A request that comes while those who have the files the old way are on their
// way out starts its tile once they are gone. It isn't refused for them, also
// where its runner doesn't wait: they were told to go.
func TestAStartWaitsForThoseWhoGo(t *testing.T) {
	f := newModeFx(t)
	f.start(fxSide, 0)
	pause, goOn := f.b.PauseBackends, make(chan struct{})
	f.b.PauseBackends = func(tiles []string) func() { <-goOn; return pause(tiles) }
	f.containers(true)
	var mu sync.Mutex
	asked, waits := 0, make(chan struct{})
	f.b.resenc.OnStep(func(at string) {
		mu.Lock()
		defer mu.Unlock()
		if at == "use: counted" {
			if asked++; asked == 3 { // both volumes, and the files once more: now it waits
				close(waits)
			}
		}
	})
	started := make(chan error, 1)
	go func() {
		c, _ := f.b.Reg.Component(fxCalendar)
		h, err := f.b.HoldVolumes(c, "", "", fxCalendar, 0)
		h.Release()
		started <- err
	}()
	select {
	case err := <-started:
		t.Errorf("it doesn't wait: %v", err)
	case <-waits:
	}
	close(goOn)
	f.changed()
	if t.Failed() {
		return
	}
	if err := <-started; err != nil || f.mode() != "single-tenant" {
		t.Errorf("once they are gone: %v, and the files are mounted %s", err, f.mode())
	}
}

// Whoever was told to go isn't told again while he does: a second change, or a
// second start that finds him, would stop what has just started again.
func TestNobodyIsToldTwice(t *testing.T) {
	f := newModeFx(t)
	f.start(fxCalendar, 0)
	pause, goOn := f.b.PauseBackends, make(chan struct{})
	f.b.PauseBackends = func(tiles []string) func() { <-goOn; return pause(tiles) }
	f.containers(true)
	for range 3 {
		if got := f.b.modesChanged(); len(got) != 0 {
			t.Errorf("told again: %v", got)
		}
	}
	close(goOn)
	f.changed()
	if got := f.b.modesChanged(); len(got) != 0 {
		t.Errorf("told to go once it has the volume as it is to be mounted: %v", got)
	}
}

// A save gives a resource of a scope that hosts containers another type, and
// what was saved with it may not even compile: the version that runs goes on,
// and nothing that has to do with neither stops it, a sign-in somewhere, a
// grant to another tile.
func TestASaveStopsNobodyLater(t *testing.T) {
	f := newModeFx(t)
	f.containers(true)
	f.took()
	f.start(fxCalendar, 0)
	f.start(fxSide, 0)
	redeclare(t, f.b, f.b.Reg.Root+"/apps/calendar/scope.json", "files", "sqlite")
	f.b.usersEvent()
	if w := call(t, f.b.apiGrantsAdd, wsOwner, "POST", "/grants", `{"from":"`+fxEmail+`","target":"cap:containers","role":"writer"}`, nil); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if got := f.took(); !slices.Equal(got, []string{"changed " + fxEmail}) || f.mode() != "single-tenant" {
		t.Errorf("a change of people, and a grant elsewhere, after such a save: %q, and the files are mounted %s", got, f.mode())
	}
}

// A ceiling concerns several scopes at once, and in one of them a backend
// doesn't end: it is stuck in the kernel. The others' start again without it.
func TestABackendThatDoesntEndKeepsItsOwnScopeAlone(t *testing.T) {
	f := newModeFx(t)
	const other = "apps/other"
	nsWrite(t, f.b.Reg.Root, map[string]string{other + "/scope.json": `{"resources":{"files":{"type":"filesystem"}}}`,
		other + "/xbin.json": `{"runtime":"go","uses":[{"target":"res:` + other + `/files","role":"writer"}]}`})
	if err := f.b.Reg.MutateWorkspace(func(ws *registry.WorkspaceManifest) {
		for _, tile := range []string{fxCalendar, other} {
			ws.Grants = append(ws.Grants, registry.Grant{From: tile, Target: ContainersCap, Role: "writer"})
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.b.Reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	f.start(fxCalendar, 0)
	f.start(other, 0)
	pause, stuck := f.b.PauseBackends, make(chan struct{})
	f.b.PauseBackends = func(tiles []string) func() {
		if slices.Contains(tiles, fxCalendar) {
			<-stuck
		}
		return pause(tiles)
	}
	if err := f.b.Users.SetPolicy([]users.PolicyRow{{Tiles: "apps/*", Deny: []string{"xbin-caps"}}}); err != nil {
		t.Fatal(err)
	}
	f.b.usersEvent()
	f.changed()
	if got, want := f.took(), []string{"stop " + other, "start " + other}; !slices.Equal(got, want) {
		t.Errorf("while a backend of another scope doesn't end: %q, want %q", got, want)
	}
	close(stuck)
	f.changed()
}
