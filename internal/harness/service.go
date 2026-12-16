package harness

// service.go — the whole (D339): the store's state, what the routes call
// (check, update, use, the alert's dismissal), the daily check while the
// workspace's auto-update is on, one install at a time, and the launchers'
// Mount (gc.go). Without isolation it is unavailable, with the reason, and
// changes nothing anywhere.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/layers"
)

// The service's rhythm.
const (
	dailyCheck = 24 * time.Hour // while auto-update is on
	staleCheck = 6 * time.Hour  // an admin opening the section checks again past this
)

// Errors the routes map to statuses.
var (
	ErrUnknown     = errors.New("no such coding agent")
	ErrNoRelease   = errors.New("no such release")
	ErrBusy        = errors.New("an install is running")
	ErrUnavailable = errors.New("managed coding-agent versions are unavailable here")
)

// Config is what boot gives the service.
type Config struct {
	Dir      string // the harness directory: XBIN_HARNESS_DIR, else <workspace>/.xbin/harness
	Rootfs   string // the current base image
	Bx       string // the daemon's own bx: the release check's probe
	Isolated bool   // xbind --isolate
	Index    Index
	IndexErr error // why the environment's index can't be used
	// AutoUpdate is the workspace setting harnessAutoUpdate (nil: off).
	AutoUpdate func() bool
	// Shown is the workspace's bound on harnesses (GET /agents/policy's
	// harnesses; nil: every harness is shown).
	Shown func(id string) bool
	// Changed is told whenever what GET /agent/harnesses answers changed
	// (the `harnesses` event); nil: nobody.
	Changed func()
	// Provider finds a coding agent by id (nil: agent.Lookup): its name,
	// and the adapter a release's check starts.
	Provider func(id string) (agent.Provider, bool)
	Now      func() time.Time
	// Cgroup is xbind's delegated cgroup (nil: none): each install runs in
	// a leaf of its own, capped (install.go).
	Cgroup Cgroup
	// Xbind is the running xbind's version: what a coding agent that is
	// part of xbin runs (xbin Agent, D342; xbind.go).
	Xbind string

	// cat replaces the catalog: this package's tests only (never a setting).
	cat []Harness
}

// Service is the store.
type Service struct {
	dir, bx, rootfs string
	cat             []Harness
	index           Index
	now             func() time.Time
	provider        func(id string) (agent.Provider, bool)
	autoUpdate      func() bool
	shown           func(id string) bool
	cg              Cgroup
	changedHook     func()
	unavailable     string // "" available
	xbind           string // the running xbind's version (xbind.go)

	mmu       sync.Mutex
	manifests map[string]map[string]string // each base's own versions, by its path (bases.go)
	// kept is layers.Kept: the kept older images (a test stands in).
	kept func(rootfs string) []layers.KeptBase

	// runner is confine.Run (a test stands in for the sandbox).
	runner func(context.Context, confine.Cmd) (confine.Result, error)
	// timer is time.NewTimer's channel and stop (a test's clock stands in).
	timer func(time.Duration) (<-chan time.Time, func() bool)

	holds holds

	mu        sync.Mutex
	idle      *sync.Cond // broadcast when busy clears
	st        *stateFile // nil: state.json can't be read (stErr)
	stErr     error
	busy      string // the harness being installed ("" none)
	phase     string // installing | verifying
	checking  bool
	checkDone chan struct{} // closed when the running check ends

	ctx     context.Context
	cancel  context.CancelFunc
	kick    chan struct{}
	booted  chan struct{} // closed once Start's cleaning and retiring are done
	wg      sync.WaitGroup
	started bool
}

// New is the service cfg describes; Start begins its work.
func New(cfg Config) *Service {
	s := &Service{dir: filepath.Clean(cfg.Dir), bx: cfg.Bx, rootfs: cfg.Rootfs, cat: Catalog(), index: cfg.Index,
		now: cfg.Now, provider: cfg.Provider, autoUpdate: cfg.AutoUpdate, shown: cfg.Shown, changedHook: cfg.Changed, cg: cfg.Cgroup, xbind: cfg.Xbind,
		runner: confine.Run, kick: make(chan struct{}, 1), booted: make(chan struct{}), kept: layers.Kept}
	if cfg.cat != nil {
		s.cat = cfg.cat
	}
	s.idle = sync.NewCond(&s.mu)
	if s.now == nil {
		s.now = time.Now
	}
	if s.provider == nil {
		s.provider = agent.Lookup
	}
	s.timer = func(d time.Duration) (<-chan time.Time, func() bool) {
		t := time.NewTimer(d)
		return t.C, t.Stop
	}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	switch {
	case !cfg.Isolated || cfg.Rootfs == "":
		s.unavailable = "Managed coding-agent versions need isolation (xbind --isolate): without it terminals and coding agents run on the host, with the host's own programs."
	case cfg.Bx == "":
		s.unavailable = "xbind could not find its bx program at startup, which checks a release before anything uses it (build it: CGO_ENABLED=0 go build -o bin/bx ./cmd/bx, or set XBIN_BIN)."
	case cfg.IndexErr != nil:
		s.unavailable = cfg.IndexErr.Error()
	case cfg.Dir == "" || !filepath.IsAbs(cfg.Dir):
		s.unavailable = fmt.Sprintf("The harness directory %q is not an absolute path (XBIN_HARNESS_DIR).", cfg.Dir)
	}
	if s.unavailable == "" {
		if err := os.MkdirAll(s.storeDir(), 0o755); err != nil {
			s.unavailable = fmt.Sprintf("The harness directory can't be made: %v.", err)
		}
	}
	if s.unavailable != "" {
		return s
	}
	s.st, s.stErr = loadState(s.statePath(), s.cat)
	if s.stErr != nil {
		s.unavailable = fmt.Sprintf("%v — fix or remove it (%s); until then every coding agent runs its built-in version.", s.stErr, s.statePath())
		slog.Warn("harness store: unavailable", "why", s.unavailable)
	}
	return s
}

func (s *Service) statePath() string { return filepath.Join(s.dir, "state.json") }

// Available reports a store that works here.
func (s *Service) Available() bool { return s != nil && s.unavailable == "" }

// Start cleans what a stop left, retires releases an upgraded base caught
// up with, and starts the daily check. Close stops it.
func (s *Service) Start() {
	if !s.Available() {
		return
	}
	s.mu.Lock()
	s.started = true
	s.mu.Unlock()
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.bootClean(s.ctx)
		s.retire()
		s.collect(s.ctx)
		close(s.booted)
		s.loop()
	}()
}

// Close stops the loop and every install, and waits for them.
func (s *Service) Close() {
	if s == nil {
		return
	}
	s.cancel()
	s.mu.Lock()
	s.idle.Broadcast()
	s.mu.Unlock()
	s.wg.Wait()
}

// Kick has the loop look again (the workspace's auto-update changed).
func (s *Service) Kick() {
	if s == nil {
		return
	}
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

func (s *Service) changed() {
	s.mu.Lock()
	f := s.changedHook
	s.mu.Unlock()
	if f != nil {
		f()
	}
}

func (s *Service) autoOn() bool { return s.autoUpdate != nil && s.autoUpdate() }

// change applies fn to a copy of the state and, when fn says it changed
// something, writes it and keeps it. An unreadable state is never written.
func (s *Service) change(fn func(*stateFile) bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.changeLocked(fn)
}

func (s *Service) changeLocked(fn func(*stateFile) bool) error {
	if s.st == nil {
		if s.stErr != nil {
			return s.stErr
		}
		return ErrUnavailable
	}
	next := s.st.clone()
	if !fn(next) {
		return nil
	}
	if err := next.save(s.statePath()); err != nil {
		return err
	}
	s.st = next
	return nil
}

// retire puts back to built in each harness whose active release no
// image in use needs any more — the current base and every kept older one
// carry it at least as new (bases.go) — so an instance never stays on an
// older harness than its images have. The release is kept as the previous
// one. At start (after the boot's base GC released the images nothing
// pins) and with each GC pass. The base version is recorded too.
func (s *Service) retire() {
	base := layers.BaseVersion(s.rootfs)
	older := s.olderBases()
	now := s.now().Unix()
	var retired []string
	err := s.change(func(st *stateFile) bool {
		changed := st.Base != base
		st.Base = base
		for _, h := range s.cat {
			hs := st.Harnesses[h.ID]
			if hs == nil || hs.Active == "" {
				continue
			}
			if s.retirable(activeRelease(hs), older) {
				retired = append(retired, h.ID+" "+hs.Active)
				hs.activate("", now)
				changed = true
			}
		}
		return changed
	})
	if err != nil {
		slog.Warn("harness store: can't record what the images carry", "err", err)
		return
	}
	if len(retired) > 0 {
		slog.Info("harness store: every image in use carries these coding agents at least as new: back to built in", "retired", retired, "base", base, "older images", len(older))
		s.changed()
	}
}

// loop checks daily while auto-update is on, and installs what it found;
// with auto-update off it sends nothing on its own schedule.
func (s *Service) loop() {
	for {
		var wake <-chan time.Time
		stop := func() bool { return false }
		if s.autoOn() {
			wake, stop = s.timer(max(s.nextCheck().Sub(s.now()), 0))
		}
		select {
		case <-s.ctx.Done():
			stop()
			return
		case <-s.kick:
			stop()
		case <-wake:
		}
		if s.autoOn() && !s.now().Before(s.nextCheck()) {
			if err := s.check(s.ctx); err == nil {
				s.autoInstall(s.ctx)
			}
		}
		s.collect(s.ctx)
	}
}

// nextCheck is when the daily check is due.
func (s *Service) nextCheck() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st == nil || s.st.CheckedAt == 0 {
		return time.Time{}
	}
	return time.Unix(s.st.CheckedAt, 0).Add(dailyCheck)
}

// Opened is an admin opening the section: a check when the last one is
// over 6 hours old (in the background).
func (s *Service) Opened() {
	if !s.Available() {
		return
	}
	s.mu.Lock()
	stale := !s.checking && s.st != nil && (s.st.CheckedAt == 0 || s.now().Sub(time.Unix(s.st.CheckedAt, 0)) > staleCheck)
	s.mu.Unlock()
	if stale {
		s.goJob(func() { _ = s.check(s.ctx) })
	}
}

// goJob runs f in the background, waited for by Close.
func (s *Service) goJob(f func()) {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		f()
	}()
}

// Check checks every harness now, and with auto-update on installs what it
// found (in the background).
func (s *Service) Check(ctx context.Context) error {
	if !s.Available() {
		return ErrUnavailable
	}
	if err := s.check(ctx); err != nil {
		return err
	}
	if s.autoOn() {
		s.goJob(func() { s.autoInstall(s.ctx) })
	}
	return nil
}

// check asks the index for every harness's latest, all at once, and
// records the answers.
func (s *Service) check(ctx context.Context) error {
	s.mu.Lock()
	if s.checking { // the one running answers for this one too: once it has
		done := s.checkDone
		s.mu.Unlock()
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		}
		return nil
	}
	s.checking, s.checkDone = true, make(chan struct{})
	s.mu.Unlock()
	s.changed()
	defer func() {
		s.mu.Lock()
		s.checking = false
		close(s.checkDone)
		s.mu.Unlock()
		s.changed()
	}()
	type answer struct {
		found []Found
		err   error
	}
	answers := make([]answer, len(s.cat))
	var wg sync.WaitGroup
	for i, h := range s.cat {
		wg.Add(1)
		go func() {
			defer wg.Done()
			f, err := s.index.latest(ctx, h)
			answers[i] = answer{f, err}
		}()
	}
	wg.Wait()
	now := s.now().Unix()
	return s.change(func(st *stateFile) bool {
		for i, h := range s.cat {
			l := &Latest{CheckedAt: now}
			if a := answers[i]; a.err != nil {
				l.Error = a.err.Error()
				if prev := st.of(h.ID).Latest; prev != nil {
					l.Packages = prev.Packages // what was last known stays, with why it isn't fresh
				}
			} else {
				l.Packages = job{found: a.found}.packages()
			}
			st.of(h.ID).Latest = l
		}
		st.CheckedAt = now
		return true
	})
}

// autoInstall installs, one at a time, every harness with an update whose
// versions haven't failed before.
func (s *Service) autoInstall(ctx context.Context) {
	for _, h := range s.cat {
		if ctx.Err() != nil || !s.autoOn() {
			return
		}
		if !s.claimWait(ctx, h.ID) {
			return
		}
		j, ok := s.autoJob(h)
		if !ok {
			s.release()
			continue
		}
		s.runJob(ctx, j)
	}
}

// autoJob is h's install when auto-update should make one: a harness the
// workspace shows, with an update (for the current image or kept older
// ones) that hasn't failed before.
func (s *Service) autoJob(h Harness) (job, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st == nil {
		return job{}, false
	}
	if s.shown != nil && !s.shown(h.ID) {
		return job{}, false // switched off workspace-wide: checked, never installed by itself (an admin's Update still is)
	}
	hs := s.st.get(h.ID)
	l := hs.Latest
	if l == nil || l.Error != "" || s.updateScope(h, hs, l.Packages, s.olderBases()) == ScopeNone {
		return job{}, false
	}
	if hs.Failed != nil && samePackages(hs.Failed.Packages, l.Packages) {
		return job{}, false // remembered as failed: an admin's Update tries again
	}
	return s.newJob(h, foundOf(l.Packages), true), true
}

// foundOf is a recorded latest as found versions. (A GitHub asset's digest
// isn't recorded: an auto-update looks it up again — runJob.)
func foundOf(pkgs []PkgVer) []Found {
	out := make([]Found, len(pkgs))
	for i, p := range pkgs {
		out[i] = Found{PkgVer: p}
	}
	return out
}

// claimWait waits until no install runs, then claims the installer for id.
func (s *Service) claimWait(ctx context.Context, id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for s.busy != "" {
		if ctx.Err() != nil {
			return false
		}
		s.idle.Wait()
	}
	if ctx.Err() != nil {
		return false
	}
	s.busy, s.phase = id, "installing"
	return true
}

// claim claims the installer for id, or false while an install runs.
func (s *Service) claim(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy != "" {
		return false
	}
	s.busy, s.phase = id, "installing"
	return true
}

func (s *Service) release() {
	s.mu.Lock()
	s.busy, s.phase = "", ""
	s.idle.Broadcast()
	s.mu.Unlock()
	s.changed()
}

func (s *Service) setPhase(p string) {
	s.mu.Lock()
	s.phase = p
	s.mu.Unlock()
	s.changed()
}

// Update installs id's latest and activates it, in the background: the
// harness's packages are looked up again first, and an install runs even
// for versions that failed before (the admin's "Try again").
func (s *Service) Update(id string) error {
	if s != nil && isOwn(id) {
		return ErrPartOfXbin
	}
	if !s.Available() {
		return ErrUnavailable
	}
	h, ok := lookup(s.cat, id)
	if !ok {
		return ErrUnknown
	}
	if !s.claim(id) {
		return ErrBusy
	}
	s.changed()
	s.goJob(func() {
		found, err := s.index.latest(s.ctx, h)
		now := s.now().Unix()
		if err != nil {
			_ = s.change(func(st *stateFile) bool {
				hs := st.of(id)
				l := &Latest{CheckedAt: now, Error: err.Error()}
				if hs.Latest != nil {
					l.Packages = hs.Latest.Packages
				}
				hs.Latest = l
				return true
			})
			s.release()
			return
		}
		_ = s.change(func(st *stateFile) bool {
			st.of(id).Latest = &Latest{CheckedAt: now, Packages: job{found: found}.packages()}
			return true
		})
		older := s.olderBases()
		s.mu.Lock()
		scope := s.updateScope(h, s.st.get(id), job{found: found}.packages(), older)
		s.mu.Unlock()
		if scope == ScopeNone {
			s.release() // every image in use already runs it
			return
		}
		s.mu.Lock()
		j := s.newJob(h, found, false)
		s.mu.Unlock()
		s.runJob(s.ctx, j)
	})
	return nil
}

// newJob is an install of h at found as a fresh release id (s.mu held).
func (s *Service) newJob(h Harness, found []Found, auto bool) job {
	sec := s.now().Unix()
	for {
		rel := releaseID(sec)
		_, kept := s.st.get(h.ID).Releases[rel]
		if _, err := os.Lstat(s.releaseDir(h.ID, rel)); !kept && errors.Is(err, os.ErrNotExist) {
			return job{h: h, found: found, rel: rel, auto: auto}
		}
		sec++
	}
}

// runJob makes j's release, checks it, renames it into the store and
// activates it — or removes it and records why not. The installer is
// claimed for j's harness; runJob gives it back.
func (s *Service) runJob(ctx context.Context, j job) {
	defer s.release()
	s.mu.Lock()
	started := s.started
	s.mu.Unlock()
	if started { // the boot's clean of staging/ ends first: it never takes this job's directory
		select {
		case <-s.booted:
		case <-ctx.Done():
			return
		}
	}
	if j.auto && j.h.hasGitHub() { // the recorded latest carries no GitHub digest: look the harness up again
		found, err := s.index.latest(ctx, j.h)
		if err != nil { // (not a failure of these versions: the next check tries again)
			slog.Warn("harness store: auto-update couldn't look the harness up again", "harness", j.h.ID, "err", err)
			return
		}
		if !samePackages(job{found: found}.packages(), j.packages()) {
			return // a newer one appeared meanwhile: the next check installs that
		}
		j.found = found
	}
	start := s.now()
	slog.Info("harness store: installing", "harness", j.h.ID, "release", j.rel, "packages", j.words(), "auto", j.auto)
	staging := s.stagingDir(j.h.ID, j.rel)
	if err := os.MkdirAll(s.stagingRoot(), 0o755); err != nil {
		s.failed(ctx, j, err.Error(), false)
		return
	}
	if err := os.Mkdir(staging, 0o755); err != nil {
		s.failed(ctx, j, err.Error(), false)
		return
	}
	if err := s.installInto(ctx, j); err != nil {
		s.failed(ctx, j, err.Error(), true)
		return
	}
	// the staging directory's own entry is xbind's: its mode back to what
	// xbind made (an installer may have changed it), never anything in it
	if err := os.Chmod(staging, 0o755); err != nil {
		s.failed(ctx, j, err.Error(), true)
		return
	}
	size, err := confine.DiskUsage(ctx, s.stagingDir(j.h.ID, j.rel)) // bind-ok: the staging directory, xbind's own entry under the operator's harness directory
	switch {
	case err != nil:
		s.failed(ctx, j, "measuring it: "+err.Error(), true)
		return
	case size > maxRelease:
		s.failed(ctx, j, fmt.Sprintf("it takes %s, over the %s a release may take", sizeWords(size), sizeWords(maxRelease)), true)
		return
	}
	s.setPhase("verifying")
	if err := s.checkRelease(ctx, j); err != nil {
		s.failed(ctx, j, err.Error(), true)
		return
	}
	if err := os.MkdirAll(s.harnessDir(j.h.ID), 0o755); err != nil {
		s.failed(ctx, j, err.Error(), true)
		return
	}
	if err := os.Rename(staging, s.releaseDir(j.h.ID, j.rel)); err != nil {
		s.failed(ctx, j, "moving it into the store: "+err.Error(), true)
		return
	}
	syncDir(s.harnessDir(j.h.ID))
	now := s.now().Unix()
	err = s.change(func(st *stateFile) bool {
		hs := st.of(j.h.ID)
		hs.Releases[j.rel] = &Release{Packages: j.packages(), InstalledAt: now}
		hs.activate(j.rel, now)
		hs.Failed = nil
		st.dropAlert(j.h.ID)
		return true
	})
	if err != nil { // not recorded: the release goes, the old state stands
		s.remove(ctx, s.releaseDir(j.h.ID, j.rel), "its record couldn't be written") // bind-ok: a release directory, renamed in by xbind just now
		s.failed(ctx, j, "recording it: "+err.Error(), false)
		return
	}
	slog.Info("harness store: activated", "harness", j.h.ID, "release", j.rel, "packages", j.words(), "took", roundDur(s.now().Sub(start)))
	s.collect(ctx)
}

// failed records j's failure (and, for auto-update's, raises the admins'
// alert), removing its staging directory when one was made.
func (s *Service) failed(ctx context.Context, j job, reason string, made bool) {
	if made { // (at a stop too, for at most 30 s: what is left goes at the next start)
		rmCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		s.remove(rmCtx, s.stagingDir(j.h.ID, j.rel), "an install that failed") // bind-ok: the staging directory, xbind's own entry
		cancel()
	}
	if ctx.Err() != nil { // a stop, not these versions' fault: nothing is remembered as failed
		slog.Info("harness store: install stopped with xbind", "harness", j.h.ID, "release", j.rel)
		return
	}
	reason = fmt.Sprintf("%s: %s", j.words(), reason)
	slog.Warn("harness store: install failed", "harness", j.h.ID, "release", j.rel, "why", reason, "auto", j.auto)
	now := s.now().Unix()
	_ = s.change(func(st *stateFile) bool {
		st.of(j.h.ID).Failed = &Failure{Packages: j.packages(), Reason: reason, At: now, Auto: j.auto}
		if j.auto {
			if st.Alert == nil {
				st.Alert = &alertState{}
			}
			if !contains(st.Alert.Harnesses, j.h.ID) {
				st.Alert.Harnesses = append(st.Alert.Harnesses, j.h.ID)
			}
			st.Alert.At = now
		}
		return true
	})
}

// Use makes rel ("builtin" or a kept release's id) id's active release.
func (s *Service) Use(id, rel string) error {
	if s != nil && isOwn(id) {
		return ErrPartOfXbin
	}
	if !s.Available() {
		return ErrUnavailable
	}
	if _, ok := lookup(s.cat, id); !ok {
		return ErrUnknown
	}
	target := rel
	if rel == "builtin" {
		target = ""
	}
	s.mu.Lock()
	switch {
	case s.busy == id:
		s.mu.Unlock()
		return ErrBusy
	case s.st == nil:
		s.mu.Unlock()
		return ErrUnavailable
	case target != "" && s.st.get(id).Releases[target] == nil:
		s.mu.Unlock()
		return ErrNoRelease
	}
	now := s.now().Unix()
	err := s.changeLocked(func(st *stateFile) bool {
		hs := st.of(id)
		if hs.Active == target {
			return false
		}
		hs.activate(target, now)
		return true
	})
	s.mu.Unlock()
	if err != nil {
		return err
	}
	slog.Info("harness store: switched", "harness", id, "release", firstOf(target, "builtin"))
	s.changed()
	s.goJob(func() { s.collect(s.ctx) })
	return nil
}

// DismissAlert ends the admins' alert; false when there was none.
func (s *Service) DismissAlert() bool {
	if !s.Available() {
		return false
	}
	had := false
	_ = s.change(func(st *stateFile) bool {
		had = st.Alert != nil
		st.Alert = nil
		return had
	})
	if had {
		s.changed()
	}
	return had
}

// Version is what a new session of id on the current image runs, as people
// read it — its CLI's version: the active release's unless the image
// carries it, else the image's; "" when unknown or unavailable.
func (s *Service) Version(id string) string {
	if s != nil && isOwn(id) {
		return s.xbind // part of xbin: xbind's own, store or no store (xbind.go)
	}
	if !s.Available() {
		return ""
	}
	h, ok := lookup(s.cat, id)
	if !ok {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st == nil {
		return ""
	}
	cli := h.cli().Name
	for _, p := range s.runOn(h, s.st.get(id), s.rootfs) {
		if p.Name == cli {
			return p.Version
		}
	}
	return ""
}

// syncDir makes a rename in dir durable.
func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}

// names is the harnesses' names for a message: A, B and C.
func (s *Service) names(ids []string) string {
	var out []string
	for _, id := range ids {
		n := id
		if p, ok := s.provider(id); ok && p.Name != "" {
			n = p.Name
		}
		out = append(out, n)
	}
	switch len(out) {
	case 0:
		return ""
	case 1:
		return out[0]
	}
	return strings.Join(out[:len(out)-1], ", ") + " and " + out[len(out)-1]
}

// SetChanged sets the hook told whenever what GET /agent/harnesses answers
// changed (boot: the server's `harnesses` event, once the server exists).
func (s *Service) SetChanged(f func()) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.changedHook = f
	s.mu.Unlock()
}

// SetCgroup gives the installs their memory cap (boot: xbind's delegated
// cgroup, when it is enabled). Before Start.
func (s *Service) SetCgroup(cg Cgroup) {
	if s != nil {
		s.cg = cg
	}
}
