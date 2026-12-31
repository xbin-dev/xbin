package runner

// buildnow.go — a build on demand with an answer (D344). A save's rebuild
// runs in the background and says how it went only as events (build-error,
// build-ok), a status row's error and the frame's overlay; BuildNow builds
// and starts deployment dep of a tile now, waits for it, and answers a
// BuildResult: ok or not, the phase that failed, the compiler's or the
// start's words, the new generation's first log lines, its number, how
// long it took. It moves the state exactly as a save does (dirty, crash
// history and retries cleared, people's partitions following), so the
// events and the status rows say what they say after a save: nothing that
// reads them today sees a difference. RecentLog is a deployment's log's
// last lines, for a caller that is not an HTTP client (the tile agents'
// tools).

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/util"
)

// A build fails in one of a deploy's phases (BuildResult.Phase,
// deployworker.go's words): PhaseBuild — the code didn't build (the
// compiler's output) or its environment couldn't be set up; PhaseStart — it
// built, and the backend didn't start or never answered.

// The bounds of a result's log lines.
const (
	buildLogLines = 30
	buildLogBytes = 8 << 10
)

// BuildResult is one build and reload's answer (BuildNow, D344).
type BuildResult struct {
	Tile       string `json:"tile"`
	Deployment string `json:"deployment,omitempty"` // the deployment built, when it isn't main
	OK         bool   `json:"ok"`
	// Backend is false for a tile without one: nothing was built, and its
	// frames reloading was the whole of it (OK).
	Backend bool   `json:"backend"`
	Phase   string `json:"phase,omitempty"` // the phase that failed: PhaseBuild or PhaseStart
	Error   string `json:"error,omitempty"` // the compiler's output, or why the backend didn't start
	// Gen is the generation serving now: the new one, or after a failure
	// the one that keeps serving (0: none does).
	Gen int `json:"gen,omitempty"`
	// Log is the first lines the new generation printed (on a failed start:
	// the failed generation's), at most 30 lines and 8 KiB.
	Log        []string `json:"log,omitempty"`
	DurationMs int64    `json:"durationMs"`
	// Stopped: it isn't OK because the backend was stopped or can't run now
	// (its tile was disabled or deleted, or its volumes can't be mounted), and
	// nothing serves, whatever its code is like.
	Stopped bool `json:"-"`
	// Held: nothing was built. Its tile is being changed again, and the change
	// goes live with that (Change.Back).
	Held bool `json:"-"`
}

// BuildNow builds and starts deployment dep of c now, whether or not a
// backend ran, and waits for it (ctx bounds the wait, not the build: a
// build another caller waits on too goes on). A build already under way is
// followed by another, which reads every save made before this call. One that
// waits for other tiles' (together.go) waits no more: c takes over by itself.
// A tile without a backend has nothing to build: OK at once.
func (r *Runner) BuildNow(ctx context.Context, c *registry.Component, dep string) BuildResult {
	began := time.Now()
	if !c.HasBackend() {
		return r.buildAnswer(ctx, c, dep, nil, func() {}, began)
	}
	// what a save does to the state (changedAt, changedState): dirty, its
	// crash history and retries cleared, the people's partitions following
	// onto the same build — and then the build, waited for
	done := func() {}
	s := r.existingStateOf(c.Path, dep)
	if dep == r.primary(c.Path) {
		r.nextBuild(c.Path)
		s = r.stateOf(c.Path, dep)
		done = r.changedPartitions(c, true)
	}
	if s != nil {
		s.mu.Lock()
		r.markLocked(s) // together.go
		r.tog.leave(s)  // it is that tile's alone: it waits for no other
		s.tog.with = nil
		s.mu.Unlock()
	}
	return r.buildAnswer(ctx, c, dep, nil, done, began)
}

// buildAnswer waits for the build a change marked deployment dep of c for
// and answers how it went; done: once it ended. taken: the state whose build
// the caller has taken itself (nil: it is taken here when nobody has).
func (r *Runner) buildAnswer(ctx context.Context, c *registry.Component, dep string, taken *state, done func(), began time.Time) (res BuildResult) {
	res = BuildResult{Tile: c.Path, Backend: c.HasBackend()}
	if dep != util.MainDeployment {
		res.Deployment = dep
	}
	defer func() { res.DurationMs = time.Since(began).Milliseconds() }()
	if !res.Backend {
		res.OK = true
		return res
	}
	if r.noGlobal(c.Path, dep) {
		// only people's partitions run: each follows onto its own next
		// build (restartParts marked them), and there is no instance here
		done()
		res.OK = true
		return res
	}
	inst, s, err := r.buildOutcome(ctx, c, dep, taken)
	done()
	if err == nil {
		res.OK, res.Gen = true, inst.gen
		res.Log = logLines(inst.out.path, inst.out.at)
		return res
	}
	res.Error = err.Error()
	res.Stopped = errors.Is(err, errStoppedWait) || errors.Is(err, errStopping) || !r.shouldRun(c.Path, dep)
	var be *BuildError
	if errors.As(err, &be) {
		res.Error = be.Output
	}
	res.Phase = PhaseStart
	failed := 0
	if s != nil {
		s.mu.Lock()
		if errors.As(err, &be) || s.failedIn == "compile" {
			res.Phase = PhaseBuild
		}
		if s.cur != nil {
			res.Gen = s.cur.gen
		}
		res.Stopped = res.Stopped || s.waitsLocked(err) // volumes.go
		failed = s.gen
		s.mu.Unlock()
	} else if errors.As(err, &be) {
		res.Phase = PhaseBuild
	}
	if res.Phase == PhaseStart && failed > 0 && !errors.Is(err, errStoppedWait) && !isNotHad(err) { // (none of those printed anything)
		res.Log = genLogLines(filepath.Join(r.Root, filepath.FromSlash(deploymentLog(c.Path, dep))), failed)
	}
	return res
}

// buildOutcome waits until the build c's deployment dep was marked for has
// ended, whoever took it, and answers its generation or its error. One the
// caller took (taken) is only waited for: where it was stopped, another would
// start what whoever stopped it wants down.
func (r *Runner) buildOutcome(ctx context.Context, c *registry.Component, dep string, taken *state) (inst *instance, s *state, err error) {
	if s = taken; s == nil {
		if s, err = r.runnable(c, dep); err != nil {
			return nil, r.existingStateOf(c.Path, dep), err
		}
		inst, err = r.ensureState(ctx, c, s)
	}
	// While another caller's build runs, that is the generation that serves
	// meanwhile, or the error of the build before it. A build taken after
	// this one was asked for reads its saves: its end is the answer. And a
	// failed rebuild leaves the generation before it serving; the state's
	// sticky error says it failed.
	if werr := waitBuilt(ctx, s); werr != nil {
		return nil, s, werr
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.lastErr != nil:
		return nil, s, s.lastErr
	case s.notHad != nil: // what serves is the version before it, if anything
		return nil, s, s.notHad
	case s.cur != nil:
		return s.cur, s, nil
	case inst == nil && err == nil:
		return nil, s, errStoppedWait // it was up, and is stopped again
	}
	return inst, s, err
}

// waitBuilt waits until no build of s runs (ctx bounds the wait).
func waitBuilt(ctx context.Context, s *state) error {
	for {
		s.mu.Lock()
		if !s.building {
			s.mu.Unlock()
			return nil
		}
		done := s.buildDone
		s.mu.Unlock()
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// RecentLog is the last n lines (at most 500, from its last 256 KiB) of
// deployment dep of tile's backend log, oldest first: the generation
// markers ("--- gen 4 start …") included. No log yet: none, and no error.
func (r *Runner) RecentLog(tile, dep string, n int) ([]string, error) {
	n = min(max(n, 1), 500)
	b, err := readTail(filepath.Join(r.Root, filepath.FromSlash(deploymentLog(tile, dep))), 256<<10)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	lines := splitLines(b)
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines, nil
}

// logLines is what a log printed from offset at on: its first lines, within
// the result's bounds.
func logLines(path string, at int64) []string {
	if path == "" || at < 0 {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(io.NewSectionReader(f, at, buildLogBytes), buildLogBytes))
	if err != nil {
		return nil
	}
	return capLines(b)
}

// genLogLines is what generation gen printed, from the log at path: the
// lines after its start marker up to the next marker (its stop, or the next
// generation's), within the result's bounds.
func genLogLines(path string, gen int) []string {
	b, err := readTail(path, 64<<10)
	if err != nil {
		return nil
	}
	mark := []byte("--- gen " + strconv.Itoa(gen) + " start ")
	i := bytes.LastIndex(b, mark)
	if i < 0 {
		return nil
	}
	b = b[i:]
	if nl := bytes.IndexByte(b, '\n'); nl >= 0 {
		b = b[nl+1:]
	} else {
		return nil
	}
	if j := bytes.Index(b, []byte("--- gen ")); j >= 0 {
		b = b[:j]
	}
	if len(b) > buildLogBytes {
		b = b[:buildLogBytes]
	}
	return capLines(b)
}

// capLines is b as lines, at most buildLogLines of them.
func capLines(b []byte) []string {
	lines := splitLines(b)
	if len(lines) > buildLogLines {
		lines = lines[:buildLogLines]
	}
	return lines
}

// splitLines is b's lines without their ends; a trailing empty one dropped.
func splitLines(b []byte) []string {
	s := strings.TrimRight(string(b), "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// readTail is the last limit bytes of the file at path, from a line's start
// when it had to cut.
func readTail(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	off := max(fi.Size()-limit, 0)
	b, err := io.ReadAll(io.NewSectionReader(f, off, fi.Size()-off))
	if err != nil {
		return nil, err
	}
	if off > 0 {
		if nl := bytes.IndexByte(b, '\n'); nl >= 0 {
			b = b[nl+1:]
		}
	}
	return b, nil
}
