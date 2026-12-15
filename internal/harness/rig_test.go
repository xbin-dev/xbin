package harness

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/harness/probe"
)

// rig is a Service over a temp store with the fixture harness, a fake
// sandbox (runner) and a fake clock. confine itself runs direct here (no
// isolation in the package's tests): its du and find -delete on the
// store's directories are real.
type rig struct {
	t                     *testing.T
	s                     *Service
	dir, rootfs, fixture  string
	mu                    sync.Mutex
	now                   time.Time
	auto                  bool
	runs                  []confine.Cmd
	installErr            error                   // what the next installs answer
	says                  func(bin string) string // what a program's --version says (default: the fixture's version)
	protocol              int                     // initialize's answer (default 1)
	onCheck               func()                  // runs inside a check (crash points)
	timers                chan time.Duration      // the loop's timer requests
	fire                  chan time.Time          // fires the loop's timer
	extraCat              []Harness               // more harnesses (index tests)
	index                 Index
	providerArgv          []string
	changes               int
	lastCheckEnv, lastEnv []string
}

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{t: t, dir: filepath.Join(t.TempDir(), "harness"), rootfs: t.TempDir(), fixture: t.TempDir(),
		now: time.Unix(1_800_000_000, 0), protocol: 1, timers: make(chan time.Duration, 16), fire: make(chan time.Time),
		providerArgv: []string{"fakeacp", "--steer"}}
	r.setVersion("1.2.3")
	r.setBase("b1", "")
	r.open()
	t.Cleanup(func() { r.s.Close() })
	return r
}

func (r *rig) clock() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.now
}

func (r *rig) advance(d time.Duration) {
	r.mu.Lock()
	r.now = r.now.Add(d)
	r.mu.Unlock()
}

func (r *rig) setVersion(v string) {
	if err := os.WriteFile(filepath.Join(r.fixture, "version"), []byte(v+"\n"), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// setBase writes the base's version and, when manifest isn't "", its
// harness manifest.
func (r *rig) setBase(version, manifest string) {
	if err := os.MkdirAll(filepath.Join(r.rootfs, "etc"), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.rootfs, "etc", "xbin-base-version"), []byte(version+"\n"), 0o644); err != nil {
		r.t.Fatal(err)
	}
	m := filepath.Join(r.rootfs, ManifestPath)
	if manifest == "" {
		_ = os.Remove(m)
		return
	}
	if err := os.WriteFile(m, []byte(manifest), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) cat() []Harness { return append([]Harness{fixtureAt(r.fixture)}, r.extraCat...) }

// open makes the Service (again: a restart), not started.
func (r *rig) open() {
	r.s = New(Config{Dir: r.dir, Rootfs: r.rootfs, Bx: "/opt/test/bx", Isolated: true, Index: r.index,
		AutoUpdate: func() bool { r.mu.Lock(); defer r.mu.Unlock(); return r.auto },
		Changed:    func() { r.mu.Lock(); r.changes++; r.mu.Unlock() },
		Provider: func(id string) (agent.Provider, bool) {
			switch id {
			case "fake":
				return agent.Provider{ID: "fake", Name: "Fake agent", Argv: r.providerArgv, Env: map[string]string{"FAKE_KNOB": "1"}}, true
			}
			return agent.Lookup(id)
		},
		Now: r.clock, cat: r.cat()})
	r.s.runner = r.run
	r.s.timer = func(d time.Duration) (<-chan time.Time, func() bool) {
		r.timers <- d
		return r.fire, func() bool { return true }
	}
}

// restart closes the service and opens it again, started, and waits for
// its boot work.
func (r *rig) restart() {
	r.t.Helper()
	r.s.Close()
	r.open()
	r.start()
}

// start starts the service and waits until its loop parks (its first
// timer request when auto-update is on, else its boot work done).
func (r *rig) start() {
	r.t.Helper()
	r.s.Start()
	if r.autoOn() {
		<-r.s.booted
		select {
		case <-r.timers:
		case <-time.After(10 * time.Second):
			r.t.Fatal("the loop never parked")
		}
		return
	}
	select {
	case <-r.s.booted:
	case <-time.After(15 * time.Second):
		r.t.Fatal("the boot work never ended")
	}
}

func (r *rig) autoOn() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.auto
}

func (r *rig) setAuto(on bool) {
	r.mu.Lock()
	r.auto = on
	r.mu.Unlock()
}

// run is the fake sandbox: an install writes the fixture's program into
// the staging directory; a check answers as says/protocol tell it.
func (r *rig) run(ctx context.Context, c confine.Cmd) (confine.Result, error) {
	r.mu.Lock()
	r.runs = append(r.runs, c)
	instErr, says, proto, onCheck := r.installErr, r.says, r.protocol, r.onCheck
	r.mu.Unlock()
	switch {
	case len(c.Argv) > 1 && c.Argv[1] == "__harness-probe":
		r.mu.Lock()
		r.lastCheckEnv = c.Env
		r.mu.Unlock()
		if onCheck != nil {
			onCheck()
		}
		spec, err := probe.ParseArgs(c.Argv[2:])
		if err != nil {
			return confine.Result{}, err
		}
		res := probe.Result{Protocol: proto, Agent: &probe.Agent{Name: "fakeacp", Version: "1"}}
		v, _ := os.ReadFile(filepath.Join(c.DirFrom, "VERSION")) // what this release was made at
		for _, b := range spec.Bins {
			said := "fakeacp " + strings.TrimSpace(string(v))
			if says != nil {
				said = says(b)
			}
			res.Bins = append(res.Bins, probe.Bin{Name: b, Said: said})
		}
		out, _ := json.Marshal(res)
		return confine.Result{Stdout: append([]byte("noise before\n"), append(out, '\n')...)}, nil
	case len(c.Argv) > 0 && c.Argv[0] == "sh":
		r.mu.Lock()
		r.lastEnv = c.Env
		r.mu.Unlock()
		if instErr != nil {
			_ = os.WriteFile(filepath.Join(c.DirFrom, "partial"), []byte("x"), 0o644)
			return confine.Result{}, instErr
		}
		if err := os.MkdirAll(filepath.Join(c.DirFrom, "bin"), 0o755); err != nil {
			return confine.Result{}, err
		}
		v, _ := os.ReadFile(filepath.Join(r.fixture, "version"))
		_ = os.WriteFile(filepath.Join(c.DirFrom, "VERSION"), v, 0o644)
		return confine.Result{}, os.WriteFile(filepath.Join(c.DirFrom, "bin", "fakeacp"), []byte("#!/bin/sh\n"), 0o755)
	}
	return confine.Result{}, errors.New("rig: unexpected run " + strings.Join(c.Argv, " "))
}

func (r *rig) runsWith(arg string) []confine.Cmd {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []confine.Cmd
	for _, c := range r.runs {
		if slices.Contains(c.Argv, arg) {
			out = append(out, c)
		}
	}
	return out
}

func (r *rig) waitFor(what string, cond func() bool) {
	r.t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			r.t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// idle waits until no install runs.
func (r *rig) idle() {
	r.t.Helper()
	r.waitFor("the install to end", func() bool {
		r.s.mu.Lock()
		defer r.s.mu.Unlock()
		return r.s.busy == ""
	})
}

// update runs an admin's Update to its end.
func (r *rig) update(id string) {
	r.t.Helper()
	if err := r.s.Update(id); err != nil {
		r.t.Fatalf("update %s: %v", id, err)
	}
	r.idle()
}

func (r *rig) harness(id string) HarnessView {
	r.t.Helper()
	for _, h := range r.s.View().Harnesses {
		if h.ID == id {
			return h
		}
	}
	r.t.Fatalf("no harness %s in the view", id)
	return HarnessView{}
}

// releases is the release directories in the store for id.
func (r *rig) releases(id string) []string {
	ents, _ := os.ReadDir(r.s.harnessDir(id))
	var out []string
	for _, e := range ents {
		out = append(out, e.Name())
	}
	return out
}

func (r *rig) staging() []string {
	ents, _ := os.ReadDir(r.s.stagingRoot())
	var out []string
	for _, e := range ents {
		out = append(out, e.Name())
	}
	return out
}
