// Package probe is a release's own check (D339), as `bx __harness-probe`
// runs it inside a sandbox with no network, the release read-only on its
// PATH: every program the release holds is asked its --version, and the
// harness's ACP adapter is asked initialize. It reports what each said —
// bounded — and judges nothing: xbind compares what it reads with what it
// asked for (internal/harness check.go). Its own dependencies are the
// standard library and sdk/acp, so bx stays small.
package probe

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// The probe's bounds (vars: the tests shorten the waits).
var (
	VersionWait = 30 * time.Second // one program's --version
	InitWait    = 60 * time.Second // the adapter's initialize
)

const (
	maxSaid  = 200      // what is reported of a line
	maxLines = 8        // …of how many lines
	maxRead  = 16 << 10 // what is read of a --version's output
)

// Spec is what to probe.
type Spec struct {
	BinDir  string   // the release's bin/ (absolute, as the sandbox sees it)
	Path    string   // the PATH the programs run with ("" the probe's own)
	Bins    []string // the programs to ask --version, by name in BinDir
	Adapter []string // the ACP adapter's argv; argv[0] a name in BinDir ("" none)
}

// Bin is one program's answer.
type Bin struct {
	Name string `json:"name"`
	Said string `json:"said"` // its output's first line (at most 200 bytes)
	// Lines is its output's first non-empty lines (at most 8, each at most
	// 200 bytes): a program may warn before it says its version (codex
	// 0.177 does).
	Lines []string `json:"lines,omitempty"`
	Error string   `json:"error,omitempty"` // why it said nothing usable
}

// Agent is what the adapter's initialize said it is.
type Agent struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// Result is the probe's one line of output.
type Result struct {
	Bins     []Bin  `json:"bins"`
	Protocol int    `json:"protocol"`        // initialize's protocolVersion (0: none)
	Agent    *Agent `json:"agent,omitempty"` // initialize's agentInfo
	Error    string `json:"error,omitempty"` // why the adapter wasn't asked, or didn't answer
}

// Run probes spec.
func Run(ctx context.Context, spec Spec) Result {
	var r Result
	for _, name := range spec.Bins {
		r.Bins = append(r.Bins, version(ctx, spec, name))
	}
	if len(spec.Adapter) > 0 {
		r.Protocol, r.Agent, r.Error = initialize(ctx, spec, spec.Adapter)
	}
	return r
}

// env is the probe's environment with Path as its one PATH (every PATH
// entry it had replaced); the probe's own when Path is "".
func (s Spec) env() []string {
	env := os.Environ()
	if s.Path == "" {
		return env
	}
	out := []string{"PATH=" + s.Path}
	for _, e := range env {
		if !strings.HasPrefix(e, "PATH=") {
			out = append(out, e)
		}
	}
	return out
}

// inDir is name as a program of dir, refusing anything but a plain name.
func inDir(dir, name string) (string, error) {
	if name == "" || name != filepath.Base(name) || name == "." || name == ".." {
		return "", fmt.Errorf("%q is not a program name", name)
	}
	return filepath.Join(dir, name), nil
}

// version runs <dir>/<name> --version.
func version(ctx context.Context, spec Spec, name string) Bin {
	b := Bin{Name: name}
	path, err := inDir(spec.BinDir, name)
	if err != nil {
		b.Error = err.Error()
		return b
	}
	ctx, cancel := context.WithTimeout(ctx, VersionWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--version") // exec-ok: the probe runs inside the check's sandbox (bx __harness-probe), never in xbind
	cmd.Env = spec.env()
	cmd.Stdin = nil
	out := &capped{max: maxRead}
	cmd.Stdout, cmd.Stderr = out, out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
	err = cmd.Run()
	b.Lines = firstLines(out.b.Bytes(), maxLines)
	if len(b.Lines) > 0 {
		b.Said = b.Lines[0]
	}
	switch {
	case ctx.Err() != nil:
		b.Error = fmt.Sprintf("no answer within %s", VersionWait)
	case err != nil:
		b.Error = err.Error()
	}
	return b
}

// initialize starts the adapter and asks it initialize.
func initialize(ctx context.Context, spec Spec, argv []string) (int, *Agent, string) {
	path, err := inDir(spec.BinDir, argv[0])
	if err != nil {
		return 0, nil, err.Error()
	}
	ctx, cancel := context.WithTimeout(ctx, InitWait)
	defer cancel()
	cmd := exec.Command(path, argv[1:]...) // exec-ok: inside the check's sandbox, as above
	cmd.Env = spec.env()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Stderr = io.Discard
	in, err := cmd.StdinPipe()
	if err != nil {
		return 0, nil, err.Error()
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return 0, nil, err.Error()
	}
	if err := cmd.Start(); err != nil {
		return 0, nil, err.Error()
	}
	defer func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = in.Close()
		_ = cmd.Wait()
	}()
	conn := acp.NewConn(out, in)
	go func() { _ = conn.Serve() }()
	caps := acp.DefaultCaps()
	var res acp.InitializeResult
	err = conn.CallCtx(ctx, acp.MInitialize, acp.InitializeParams{
		ProtocolVersion:    acp.ProtocolVersion,
		ClientCapabilities: caps,
		ClientInfo:         &acp.Info{Name: "xbin", Version: "harness-probe"},
	}, &res)
	switch {
	case ctx.Err() != nil:
		return 0, nil, fmt.Sprintf("%s did not answer initialize within %s", argv[0], InitWait)
	case err != nil:
		return 0, nil, fmt.Sprintf("%s: initialize: %s", argv[0], clean(err.Error()))
	}
	var a *Agent
	if res.AgentInfo != nil {
		a = &Agent{Name: clean(res.AgentInfo.Name), Version: clean(res.AgentInfo.Version)}
	}
	return res.ProtocolVersion, a, ""
}

// firstLines is b's first n non-empty lines, printable, each at most
// maxSaid bytes.
func firstLines(b []byte, n int) []string {
	var out []string
	for _, l := range bytes.Split(b, []byte("\n")) {
		if s := clean(string(l)); s != "" {
			out = append(out, s)
			if len(out) == n {
				break
			}
		}
	}
	return out
}

// csi is a terminal's control sequence (colours): a program may print its
// version in colour (opencode does, on a terminal).
var csi = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

// clean keeps the printable runes of s, colours dropped, trimmed, at most
// maxSaid bytes.
func clean(s string) string {
	s = csi.ReplaceAllString(s, "")
	s = strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return -1
	}, s)
	s = strings.TrimSpace(s)
	if len(s) > maxSaid {
		s = s[:maxSaid]
	}
	return s
}

// capped keeps the first max bytes written and drops the rest.
type capped struct {
	b   bytes.Buffer
	max int
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - c.b.Len(); room > 0 {
		c.b.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

// Main is `bx __harness-probe --bin-dir <dir> [--path <PATH>] [--bin <name>]… [-- <adapter argv>]`:
// the probe's result on stdout as one JSON line. Exit 0 whatever it found;
// 2 on bad arguments.
func Main(args []string) int {
	spec, err := ParseArgs(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "harness-probe:", err)
		return 2
	}
	r := Run(context.Background(), spec)
	b, _ := json.Marshal(r)
	fmt.Println(string(b))
	return 0
}

// ParseArgs reads Main's arguments.
func ParseArgs(args []string) (Spec, error) {
	var s Spec
	for i := 0; i < len(args); i++ {
		switch a := args[i]; a {
		case "--bin-dir", "--bin", "--path":
			if i+1 >= len(args) {
				return Spec{}, fmt.Errorf("%s needs a value", a)
			}
			i++
			switch a {
			case "--bin-dir":
				s.BinDir = args[i]
			case "--path":
				s.Path = args[i]
			default:
				s.Bins = append(s.Bins, args[i])
			}
		case "--":
			s.Adapter = append([]string(nil), args[i+1:]...)
			i = len(args)
		default:
			return Spec{}, fmt.Errorf("unknown argument %q", a)
		}
	}
	if !filepath.IsAbs(s.BinDir) {
		return Spec{}, errors.New("--bin-dir must be an absolute directory")
	}
	return s, nil
}
