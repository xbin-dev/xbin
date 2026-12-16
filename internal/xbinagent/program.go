// Package xbinagent finds xbin Agent's program for a tile's agent sessions
// (D342): the agent template's backend started in tile mode — the very
// file the workspace agent's partitions run (sealed.WorkspaceAgent), so a
// release ships nothing new for it. Where it comes from, the first that
// applies:
//
//   - a stand-in: the command StandInEnv names (tests and the UI harness:
//     the scripted ACP agent, hack/fakeacp) — never set in a release;
//   - the release's build of the workspace agent, bin/sealed/wsagent-<id>
//     beside xbind (a static binary), checked against the install's
//     manifest before a session first runs it, and again when the file
//     changes;
//   - a development xbind's own build of it (--dev, --no-auth): compiled
//     once from the sealed source the way the sealed backend itself is in
//     development — by the runner, in a throwaway sandbox under isolation
//     (D78), never as xbind on anything a workspace wrote — into
//     .xbin/build/xbin-agent/<id>/xbin-agent, where the next boot of the
//     same source finds it. Sessions that start meanwhile wait for it, and
//     say so;
//   - none: the provider is unavailable, and Where says why.
//
// The program is xbind's own file, whatever base image a tile's sandbox
// is pinned to: a session binds it read-only (internal/term agentprog.go).
package xbinagent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

// StandInEnv names the variable whose value is the command xbin Agent's
// sessions run instead of xbind's own build: the program (an absolute
// path), then its arguments, space-separated. For tests and the UI
// harness; a release never sets it.
const StandInEnv = "XBIN_AGENT_PROGRAM"

// ProgramName is a development build's file name in its directory.
const ProgramName = "xbin-agent"

// DevRoot is where development builds live under a workspace: one
// directory per source digest.
func DevRoot(ws string) string { return filepath.Join(ws, ".xbin", "build", "xbin-agent") }

// retryAfter is how long a failed development build is the answer before
// a session's start tries again.
const retryAfter = time.Minute

// buildTimeout bounds one development build (a cold one compiles the
// template and its sqlite: minutes).
const buildTimeout = 20 * time.Minute

// Options is what boot knows of the program.
type Options struct {
	// StandIn is StandInEnv's fields: a test's command (nil: none).
	StandIn []string
	// Release is the release's build of the workspace agent ("" none), and
	// Verify checks it against the install's manifest (nil: unchecked).
	Release string
	Verify  func() error
	// Dev: this xbind compiles a build the install lacks (Compile into
	// DevDir, the source's own directory under DevRoot).
	Dev     bool
	DevDir  string
	Compile func(ctx context.Context, out string) error
	// Missing is why there is no build when the install ships none and
	// this xbind compiles none ("" — a sentence of the package's own).
	Missing string
}

// Program is xbin Agent's program. Its zero value and nil have none.
type Program struct {
	o   Options
	now func() time.Time

	mu       sync.Mutex
	verified fileState // the release's file as it was when it last passed Verify
	building bool
	done     chan struct{} // closed when the running build ends
	err      error         // the last build's failure (nil: none, or it succeeded)
	errAt    time.Time
}

// New is the program as o says.
func New(o Options) *Program { return &Program{o: o, now: time.Now} }

// Where is the program as a session's start sees it, without waiting.
type Where struct {
	// Path is the program's file on the host — a development build's may
	// not be there yet (Pending).
	Path string
	// Args are a stand-in's arguments.
	Args []string
	// Pending: a development build is still to come, into Path's directory
	// (a session binds the directory, which the build fills; Wait makes it).
	Pending bool
	// Why says why there is no program at all ("" when there is one).
	Why string
}

// Where answers where the program is, or why there is none. It never
// waits and never builds.
func (p *Program) Where() Where {
	if p == nil {
		return Where{Why: "this xbind has no program for xbin Agent"}
	}
	switch o := p.o; {
	case len(o.StandIn) > 0:
		return Where{Path: o.StandIn[0], Args: append([]string(nil), o.StandIn[1:]...)}
	case o.Release != "":
		return Where{Path: o.Release}
	case o.Dev && o.Compile != nil && o.DevDir != "":
		out := filepath.Join(o.DevDir, ProgramName)
		if executable(out) {
			return Where{Path: out}
		}
		p.mu.Lock()
		err, at, building := p.err, p.errAt, p.building
		p.mu.Unlock()
		if err != nil && !building && p.now().Sub(at) < retryAfter {
			return Where{Why: "its development build failed: " + firstLine(err.Error())}
		}
		_ = os.MkdirAll(o.DevDir, 0o755) // the directory a session binds before the build fills it
		return Where{Path: out, Pending: true}
	case o.Missing != "":
		return Where{Why: o.Missing}
	}
	return Where{Why: "this xbin install has no build of it (bin/sealed beside xbind holds none): reinstall the release bundle"}
}

// Wait answers the program's host path once it is there: a stand-in's at
// once, the release's once it passed Verify, a development build's once
// it is built — by this call, or by the one already running (which goes
// on when ctx ends first). An error is a session that can't start.
func (p *Program) Wait(ctx context.Context) (string, error) {
	w := p.Where()
	if p == nil || len(p.o.StandIn) > 0 {
		if w.Why != "" {
			return "", errors.New(w.Why)
		}
		return w.Path, nil
	}
	switch o := p.o; {
	case o.Release != "":
		return o.Release, p.verify()
	case o.Dev && o.Compile != nil && o.DevDir != "":
		out := filepath.Join(o.DevDir, ProgramName)
		return out, p.build(ctx, out)
	}
	return "", errors.New(w.Why)
}

// verify runs Verify on the release's file, once per state of the file.
func (p *Program) verify() error {
	st, err := stateOf(p.o.Release)
	if err != nil {
		return fmt.Errorf("its build %s can't be read: %w", p.o.Release, err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.verified == st || p.o.Verify == nil {
		return nil
	}
	if err := p.o.Verify(); err != nil {
		return err
	}
	p.verified = st
	return nil
}

// build makes the development build at out, or waits for the one running.
func (p *Program) build(ctx context.Context, out string) error {
	p.mu.Lock()
	if executable(out) {
		p.mu.Unlock()
		return nil
	}
	if !p.building {
		if p.err != nil && p.now().Sub(p.errAt) < retryAfter {
			err := p.err
			p.mu.Unlock()
			return fmt.Errorf("its development build failed: %w", err)
		}
		p.building, p.done = true, make(chan struct{})
		go p.run(out)
	}
	done := p.done
	p.mu.Unlock()
	select {
	case <-done:
	case <-ctx.Done():
		return ctx.Err()
	}
	p.mu.Lock()
	err := p.err
	p.mu.Unlock()
	if err != nil {
		return fmt.Errorf("its development build failed: %w", err)
	}
	if !executable(out) {
		return errors.New("its development build left no program at " + out)
	}
	return nil
}

// run is one development build: into a temporary name beside out, renamed
// into place whole (a session never runs half a file), then the builds of
// other sources are removed.
func (p *Program) run(out string) {
	ctx, cancel := context.WithTimeout(context.Background(), buildTimeout)
	defer cancel()
	err := os.MkdirAll(filepath.Dir(out), 0o755)
	tmp := fmt.Sprintf("%s.tmp-%d", out, p.now().UnixNano())
	if err == nil {
		err = p.o.Compile(ctx, tmp)
	}
	if err == nil {
		err = os.Rename(tmp, out)
	}
	if err != nil {
		_ = os.Remove(tmp)
	} else {
		sweep(filepath.Dir(out))
	}
	p.mu.Lock()
	p.building, p.err, p.errAt = false, err, p.now()
	close(p.done)
	p.mu.Unlock()
}

// sweep removes, beside dir, the builds of other sources (an earlier
// release's or an edited tree's): one listing of xbind's own directory.
func sweep(dir string) {
	parent := filepath.Dir(dir)
	ents, err := os.ReadDir(parent)
	if err != nil {
		return
	}
	for _, e := range ents {
		if p := filepath.Join(parent, e.Name()); p != dir {
			_ = os.RemoveAll(p)
		}
	}
}

// fileState is what says a file changed: its identity, size and time.
type fileState struct {
	dev, ino uint64
	size     int64
	mtime    int64
}

func stateOf(p string) (fileState, error) {
	fi, err := os.Stat(p)
	if err != nil {
		return fileState{}, err
	}
	st := fileState{size: fi.Size(), mtime: fi.ModTime().UnixNano()}
	if s, ok := fi.Sys().(*syscall.Stat_t); ok {
		st.dev, st.ino = uint64(s.Dev), s.Ino
	}
	return st, nil
}

func executable(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular() && fi.Mode()&0o111 != 0
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 300 {
		s = s[:300] + "…"
	}
	return s
}
