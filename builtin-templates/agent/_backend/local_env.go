// local_env.go — this machine as a tool environment (D342, toolenv.go): the
// tile-mode side of the seam. The process is a tile's coding agent, inside
// the tile's sandbox, as the session's person: its file tools read and write
// directly (local_fs.go) and its commands are local processes (local_exec.go).
//
// One per process, made on first use in tile mode only — outside tile mode
// localEnvNow refuses, so nothing in AgTT, Projects or the workspace agent
// can reach it. tileMain sets the session's directories (localToolsSetup)
// and stops what is left running when the session ends
// (localToolsShutdown).
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// localEnv is this machine, for the tools.
type localEnv struct {
	mu       sync.Mutex
	wd       string // the working directory: relative paths resolve here, commands start here
	home     string // ~
	state    string // the session's state directory: job output, cut tool results
	nonce    string // this process's: exec ids of an earlier one never match
	seq      int
	execs    map[string]*localExec
	byClient map[string]*localExec
	closed   bool
	wg       sync.WaitGroup // every exec's goroutines (its copier and its waiter)
	wmu      sync.Mutex     // a write's precondition check and its rename are one step
}

var localTools struct {
	mu  sync.Mutex
	env *localEnv
}

// errNotTileMode: the local tools exist only in tile mode.
var errNotTileMode = errors.New("the local tool environment exists only in tile mode (XBIN_AGENT_MODE=tile)")

// localToolsSetup points the local tools at the session's directories: wd is
// where relative paths resolve and commands start ("": this process's
// working directory, which xbind makes the tile's), stateDir where job output
// and cut tool results are kept — the session's
// ~/.local/state/xbin-agent/<session>/ ("": a new folder under os.TempDir()).
// tileMain calls it once, before the first turn; a later call applies to
// what starts after it. Tile mode only.
func localToolsSetup(wd, stateDir string) error {
	if !tileMode() {
		return errNotTileMode
	}
	localTools.mu.Lock()
	defer localTools.mu.Unlock()
	if localTools.env == nil {
		e, err := newLocalEnv(wd, stateDir)
		if err != nil {
			return err
		}
		localTools.env = e
		return nil
	}
	return localTools.env.setDirs(wd, stateDir)
}

// localSessionDirs, when set (tile mode's session code), names the working
// directory and the state directory of the session a tool call belongs to —
// ctx is the call's (runTool's) — so that one process can serve more than
// one ACP session; "" for either keeps what localToolsSetup set.
var localSessionDirs func(ctx context.Context) (wd, stateDir string)

// dirsFor is the working directory, ~ and the state directory for a call.
func (e *localEnv) dirsFor(ctx context.Context) (wd, home, state string) {
	e.mu.Lock()
	wd, home, state = e.wd, e.home, e.state
	e.mu.Unlock()
	if localSessionDirs != nil && ctx != nil {
		w, st := localSessionDirs(ctx)
		wd, state = orStr(w, wd), orStr(st, state)
	}
	return wd, home, state
}

// localEnvNow is the process's local environment, made with the defaults
// when tileMain set none. Outside tile mode it refuses (errNotTileMode).
func localEnvNow() (*localEnv, error) {
	if !tileMode() {
		return nil, errNotTileMode
	}
	localTools.mu.Lock()
	defer localTools.mu.Unlock()
	if localTools.env == nil {
		e, err := newLocalEnv("", "")
		if err != nil {
			return nil, err
		}
		localTools.env = e
	}
	return localTools.env, nil
}

// localToolsShutdown ends the commands the session left running: TERM to
// each one's process group, KILL to what is left after grace, and their
// output closed — a job never outlives its agent as an orphan holding the
// session open. tileMain calls it on the way out (end of input, SIGTERM).
// New commands are refused from then on. Returns how many it stopped.
func localToolsShutdown(grace time.Duration) int {
	localTools.mu.Lock()
	e := localTools.env
	localTools.mu.Unlock()
	if e == nil {
		return 0
	}
	return e.shutdown(grace)
}

func newLocalEnv(wd, stateDir string) (*localEnv, error) {
	nonce := strconv.FormatInt(int64(os.Getpid()), 36) + "_" + strconv.FormatInt(time.Now().UnixNano()%(1<<40), 36)
	e := &localEnv{nonce: nonce, execs: map[string]*localExec{}, byClient: map[string]*localExec{}}
	if err := e.setDirs(wd, stateDir); err != nil {
		return nil, err
	}
	return e, nil
}

func (e *localEnv) setDirs(wd, stateDir string) error {
	var err error
	if wd == "" {
		if wd, err = os.Getwd(); err != nil {
			return fmt.Errorf("the working directory: %w", err)
		}
	}
	if wd, err = filepath.Abs(wd); err != nil {
		return err
	}
	if fi, err := os.Stat(wd); err != nil || !fi.IsDir() {
		return fmt.Errorf("the working directory %s isn't a directory", wd)
	}
	if stateDir == "" {
		if stateDir, err = os.MkdirTemp("", "xbin-agent-"); err != nil {
			return fmt.Errorf("a state directory: %w", err)
		}
	} else if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return fmt.Errorf("the state directory: %w", err)
	}
	home, _ := os.UserHomeDir()
	e.mu.Lock()
	e.wd, e.home, e.state = filepath.Clean(wd), home, stateDir
	e.mu.Unlock()
	return nil
}

// dirs is the working directory and ~.
func (e *localEnv) dirs() (wd, home string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.wd, e.home
}

// stateDir is the state directory of the session ctx belongs to (sub: a
// folder in it, made).
func (e *localEnv) stateDir(ctx context.Context, sub string) (string, error) {
	_, _, d := e.dirsFor(ctx)
	if sub != "" {
		d = filepath.Join(d, sub)
	}
	return d, os.MkdirAll(d, 0o700)
}

// shutdown stops every running exec (localToolsShutdown).
func (e *localEnv) shutdown(grace time.Duration) int {
	e.mu.Lock()
	e.closed = true
	var running []*localExec
	for _, x := range e.execs {
		if x.running() {
			running = append(running, x)
		}
	}
	e.mu.Unlock()
	for _, x := range running {
		x.signal("TERM", true)
	}
	deadline := time.Now().Add(grace)
	for _, x := range running {
		x.awaitGroup(deadline)
	}
	for _, x := range running {
		x.signal("KILL", true)
	}
	drain := time.Now().Add(300 * time.Millisecond) // the output still in the pipe reaches the spool
	for _, x := range running {
		x.awaitGroup(drain)
		x.cutOutput() // what escaped the group can't hold the copier
	}
	// a leader stuck in the kernel (a hung network filesystem) takes KILL
	// only when it comes back: the agent's exit doesn't wait for that
	waited := make(chan struct{})
	go func() {
		e.wg.Wait()
		close(waited)
	}()
	t := time.NewTimer(grace + 2*time.Second)
	defer t.Stop()
	select {
	case <-waited:
	case <-t.C:
		logf("local tools: %d command(s) not reaped at shutdown", len(running))
	}
	return len(running)
}

// --- the environment commands get --------------------------------------------------

// localDropEnv are the agent's own variables, which its commands don't
// inherit (a command that starts this binary must not be a tile's agent).
var localDropEnv = map[string]bool{wsModeEnv: true}

// localCommandEnv is a command's environment: the session's (what every
// process in its sandbox has, as a person's terminal there does), without
// the agent's own variables, with extra over it (sorted out by key).
func localCommandEnv(extra map[string]string) []string {
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if localDropEnv[k] {
			continue
		}
		if _, over := extra[k]; over {
			continue
		}
		env = append(env, kv)
	}
	for k, v := range extra {
		env = append(env, k+"="+v)
	}
	return env
}

var passwdShellOnce struct {
	sync.Once
	path string
}

// loginShell is the session person's login shell: $SHELL, else theirs in
// /etc/passwd, else /bin/sh (the contract's "$SHELL -lc, else sh -c").
func loginShell() string {
	if s := os.Getenv("SHELL"); filepath.IsAbs(s) && executable(s) {
		return s
	}
	passwdShellOnce.Do(func() {
		passwdShellOnce.path = "/bin/sh"
		f, err := os.Open("/etc/passwd")
		if err != nil {
			return
		}
		defer f.Close()
		uid := strconv.Itoa(os.Getuid())
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			fields := strings.Split(sc.Text(), ":")
			if len(fields) >= 7 && fields[2] == uid && filepath.IsAbs(fields[6]) && executable(fields[6]) {
				passwdShellOnce.path = fields[6]
				return
			}
		}
	})
	return passwdShellOnce.path
}

// posixShells are login shells that run a POSIX command line (bash's tool
// sends one); for any other (fish, nushell, csh …) jobs run under bash, else
// sh.
var posixShells = map[string]bool{"sh": true, "bash": true, "dash": true, "zsh": true, "ksh": true, "mksh": true, "ash": true, "busybox": true, "yash": true}

// jobShell is the shell a command line runs in: the login shell when it is
// a POSIX one.
func jobShell() string {
	s := loginShell()
	if posixShells[filepath.Base(s)] {
		return s
	}
	for _, b := range []string{"/bin/bash", "/usr/bin/bash"} {
		if executable(b) {
			return b
		}
	}
	return "/bin/sh"
}

func executable(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0o111 != 0
}
