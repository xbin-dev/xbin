package acptest

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// Options are the scripted agent's switches — Main reads them from flags
// (ParseArgs). The zero value is the plain agent.
type Options struct {
	Steer        bool // --steer: serve _session/steering
	AutoMode     bool // --auto-mode: an "auto" mode that skips an edit's permission
	RequireLogin bool // --require-login: signed in only with $HOME/.fakeacp/credentials
	// CodexAuth (--codex-auth, with --require-login) signs in as codex does
	// instead (0.156; 0.177.4 under codex-acp 2.15.0 the same, checked): signed in when ${CODEX_HOME:-$HOME/.codex}/auth.json
	// held a key at start, or once authenticate gave one — written to that
	// file and kept in memory, so deleting the file later doesn't sign the
	// running agent out; no key read from the environment; session/new and
	// session/load refused signed out (-32000).
	CodexAuth bool
	Persist   bool // --persist: sessions in $HOME/.fakeacp/sessions, replayed by session/load
	// Account (--account, --account=codex): it says the account it runs on
	// and its plan usage, as claude-agent-acp or codex-acp do (account.go):
	// "" none, "claude", "codex".
	Account string
	// StepsFile (--steps-file=<path>): a prompt that carries no steps
	// script plays the one this file holds (its first line: <cmd> ||| <cmd>
	// …), read at each prompt; no file, or an empty one, changes nothing.
	// For a prompt the test doesn't write — a brief a real model wrote.
	StepsFile string
	// FailFile (--fail-file=<path>): while this file holds a line, every
	// prompt fails as a provider's refusal fails a real agent's turn —
	// -32603 "Internal error: <that line>" and nothing else, read at each
	// prompt; no file, or an empty one, changes nothing. A cause that holds
	// until someone removes it (a used-up budget raised): for a test of
	// what is sent on after a failure, and whether it then works.
	FailFile string
	// DeviceDelay is how long after the client accepts the device-code URL
	// the sign-in completes (--device-ms): 0 = 1 s, negative = at once.
	DeviceDelay time.Duration
	// DeviceURL (--device-url=<url>) is the page the device code sends the
	// person to ("" https://example.invalid/device); DeviceRefuse
	// (--device-refuse) refuses device codes as a ChatGPT account that has
	// them switched off does (codex-acp 2.15.0's wording).
	DeviceURL    string
	DeviceRefuse bool
	// StartMode (--start-mode=<id>) is the mode a session opens in ("" ask):
	// one other than the one a client asks for makes it set the mode.
	StartMode string
	// RefuseMode (--refuse-mode): session/set_mode is refused — an agent
	// that won't be put in the mode asked for.
	RefuseMode bool
	// Trace (--trace=<path>): the trace extension (trace.go), its answers
	// the engine trajectory of the golden file at path.
	Trace string
	// Getenv is the environment the scripts read: HOME (where .fakeacp/
	// lives, and what env reports) and FAKE_API_KEY. nil = os.Getenv.
	Getenv func(string) string
	// Self is the command that starts this agent (a binary, plus
	// AdapterArg for a test binary): fake-login's terminal-auth _meta runs
	// Self + "login". Main sets it; empty leaves the _meta out.
	Self []string

	wait func(time.Duration) // tests: stands in for the scripts' timers
}

// AdapterArg is os.Args[1] of a test binary started as the agent (Command).
const AdapterArg = "acptest"

// ExitError is a script's exit (crash): Serve returns it, Main exits with Code.
type ExitError struct{ Code int }

func (e *ExitError) Error() string { return "acptest: the agent exited " + strconv.Itoa(e.Code) }

// Serve plays the agent on r (the client's frames) and w (the agent's)
// until r ends, or a script exits (*ExitError). Once it returns nothing
// more is written, to w or under $HOME; after an exit the caller closes r
// to release the reader.
func Serve(r io.Reader, w io.Writer, o Options) error {
	f := newFake(o)
	out := &gate{w: w}
	f.conn = acp.NewConn(r, out)
	f.conn.OnRequest = f.onRequest
	f.conn.OnNotify = f.onNotify
	served := make(chan error, 1)
	go func() { served <- f.conn.Serve() }()
	var err error
	select {
	case err = <-served:
	case code := <-f.crash:
		err = &ExitError{Code: code}
	}
	out.close()
	f.fileMu.Lock()
	f.stopped = true // a turn still winding down leaves $HOME alone too
	f.fileMu.Unlock()
	close(f.done)
	return err
}

// gate is the agent's output, shut when Serve returns.
type gate struct {
	mu     sync.Mutex
	w      io.Writer
	closed bool
}

func (g *gate) Write(p []byte) (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return 0, io.ErrClosedPipe
	}
	return g.w.Write(p)
}

func (g *gate) close() {
	g.mu.Lock()
	g.closed = true
	g.mu.Unlock()
}

// ParseArgs reads the flags (--steer, --auto-mode, --require-login,
// --persist, --device-ms=N; one dash works too); anything else is ignored.
func ParseArgs(args []string) Options {
	var o Options
	for i := 0; i < len(args); i++ {
		if !strings.HasPrefix(args[i], "-") {
			continue
		}
		name, val, hasVal := strings.Cut(strings.TrimLeft(args[i], "-"), "=")
		on := true
		if hasVal {
			if b, err := strconv.ParseBool(val); err == nil {
				on = b
			}
		}
		switch name {
		case "steer":
			o.Steer = on
		case "auto-mode":
			o.AutoMode = on
		case "require-login":
			o.RequireLogin = on
		case "persist":
			o.Persist = on
		case "account": // --account (claude's shapes) | --account=codex (account.go)
			o.Account = ""
			if on {
				o.Account = "claude"
			}
			if hasVal && val == "codex" {
				o.Account = "codex"
			}
		case "steps-file":
			if hasVal {
				o.StepsFile = val
			}
		case "fail-file":
			if hasVal {
				o.FailFile = val
			}
		case "codex-auth":
			o.CodexAuth = on
		case "start-mode":
			if hasVal {
				o.StartMode = val
			}
		case "refuse-mode":
			o.RefuseMode = on
		case "trace":
			if hasVal {
				o.Trace = val
			}
		case "device-url":
			if hasVal {
				o.DeviceURL = val
			}
		case "device-refuse":
			o.DeviceRefuse = on
		case "device-ms":
			if !hasVal && i+1 < len(args) {
				if _, err := strconv.Atoi(args[i+1]); err == nil {
					val = args[i+1]
					i++
				}
			}
			if n, err := strconv.Atoi(val); err == nil && n >= 0 {
				o.DeviceDelay = time.Duration(n) * time.Millisecond
				if n == 0 {
					o.DeviceDelay = -1
				}
			}
		}
	}
	return o
}

// Main is the agent as a program: `[acptest] [flags…]` serves stdio (a
// greeting on stderr), `[acptest] login` is the terminal sign-in. It exits
// the process: 0 when stdin ends, a script's code when it exits.
func Main() {
	args := os.Args[1:]
	self := []string{os.Args[0]}
	if exe, err := os.Executable(); err == nil {
		self[0] = exe
	}
	if len(args) > 0 && args[0] == AdapterArg {
		self = append(self, AdapterArg)
		args = args[1:]
	}
	if len(args) > 0 && args[0] == "logout" {
		os.Exit(Logout(os.Stdout, os.Getenv))
	}
	if len(args) > 1 && args[0] == "login" && args[1] == "--with-access-token" {
		os.Exit(AccessTokenLogin(os.Stdin, os.Stdout, os.Getenv))
	}
	if len(args) > 0 && args[0] == "login" {
		os.Exit(Login(os.Stdin, os.Stdout, os.Getenv("HOME")))
	}
	if line, ok := failStart(os.Getenv("HOME")); ok { // a start that fails, once (the package doc)
		time.Sleep(FailStartAfter)
		fmt.Fprintln(os.Stderr, line)
		os.Exit(1)
	}
	o := ParseArgs(args)
	o.Self = self
	fmt.Fprintln(os.Stderr, "fakeacp: up")
	err := Serve(os.Stdin, os.Stdout, o)
	var exit *ExitError
	if errors.As(err, &exit) {
		os.Exit(exit.Code)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "fakeacp:", err)
		os.Exit(1)
	}
	os.Exit(0)
}

// FailStartAfter is how long a start that fails waits before it exits: a
// prompt sent meanwhile meets the failure (xbind holds it until the start
// is judged).
var FailStartAfter = 10 * time.Second

// failStart reads and removes $HOME/.fakeacp/start-dies: the line a start
// that fails writes (its own words when the file is empty).
func failStart(home string) (string, bool) {
	if home == "" {
		return "", false
	}
	p := home + "/.fakeacp/start-dies"
	b, err := os.ReadFile(p)
	if err != nil {
		return "", false
	}
	_ = os.Remove(p)
	line := strings.TrimSpace(string(b))
	if line == "" {
		line = "fakeacp: a start that fails (" + p + ")"
	}
	return line, true
}

// MainIfAdapter runs Main (which exits) when this test binary was started
// as the agent — os.Args[1] is AdapterArg, as Command starts it — and
// returns otherwise. Call it first in TestMain.
func MainIfAdapter() {
	if len(os.Args) > 1 && os.Args[1] == AdapterArg {
		Main()
	}
}

// Command is the argv that starts this test binary as the agent with flags
// (its TestMain calls MainIfAdapter): for a harness entry, XBIN_AGENT_FAKE
// or a fake sandbox's exec.
func Command(flags ...string) []string {
	exe, err := os.Executable()
	if err != nil {
		exe = os.Args[0]
	}
	return append([]string{exe, AdapterArg}, flags...)
}

// Login is the terminal sign-in (`fakeacp login`): it asks for a code on
// out and reads a line from in; "fake-code" writes <home>/.fakeacp/credentials
// and answers 0, anything else 1.
// AccessTokenLogin is `[acptest] login --with-access-token`, as codex's:
// the token on stdin (an at-… one, else refused), kept in
// ${CODEX_HOME:-$HOME/.codex}/auth.json as a personal access token login,
// which --codex-auth signs in from at its next start. It contacts nothing.
func AccessTokenLogin(in io.Reader, out io.Writer, getenv func(string) string) int {
	fmt.Fprintln(out, "Reading access token from stdin...")
	line, _ := bufio.NewReader(in).ReadString('\n')
	tok := strings.TrimSpace(line)
	if !strings.HasPrefix(tok, "at-") || len(tok) < 12 {
		fmt.Fprintln(out, "Error logging in with access token: that is not an access token")
		return 1
	}
	file := filepath.Join(getenv("HOME"), ".codex", "auth.json") // as the fake's codexFile reads it
	if h := getenv("CODEX_HOME"); h != "" {
		file = filepath.Join(h, "auth.json")
	}
	b, _ := json.MarshalIndent(map[string]any{"auth_mode": "personalAccessToken", "personal_access_token": tok}, "", "  ")
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		fmt.Fprintln(out, "Error logging in with access token:", err)
		return 1
	}
	if err := os.WriteFile(file, append(b, '\n'), 0o600); err != nil {
		fmt.Fprintln(out, "Error logging in with access token:", err)
		return 1
	}
	fmt.Fprintln(out, "Logged in using personal access token")
	return 0
}

// Logout is `[acptest] logout`, as codex's: the CLI's own login in its
// home removed (${CODEX_HOME:-$HOME/.codex}/auth.json, and the fake's
// credentials file).
func Logout(out io.Writer, getenv func(string) string) int {
	file := filepath.Join(getenv("HOME"), ".codex", "auth.json")
	if h := getenv("CODEX_HOME"); h != "" {
		file = filepath.Join(h, "auth.json")
	}
	gone := false
	for _, f := range []string{file, credentialsFile(getenv("HOME"))} {
		if os.Remove(f) == nil {
			gone = true
		}
	}
	if !gone {
		fmt.Fprintln(out, "Not logged in")
		return 0
	}
	fmt.Fprintln(out, "Successfully logged out")
	return 0
}

func Login(in io.Reader, out io.Writer, home string) int {
	fmt.Fprintln(out, "Open https://example.invalid/login and paste the code:")
	line, _ := bufio.NewReader(in).ReadString('\n')
	if strings.TrimSpace(line) != "fake-code" {
		fmt.Fprintln(out, "Wrong code.")
		return 1
	}
	if err := writeCredentials(home, "fake-login"); err != nil {
		fmt.Fprintln(out, "Could not save the sign-in:", err)
		return 1
	}
	fmt.Fprintln(out, "Signed in.")
	return 0
}
