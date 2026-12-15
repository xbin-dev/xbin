package harness

// check.go — a release checked before anything uses it (D339 step 3): in
// a confined run with NO network, the staging directory read-only where
// the release will be, its bin/ first on PATH and the daemon's own bx bound
// read-only at its own path (as the agent host is bound): `bx
// __harness-probe` asks every program the release holds for its --version
// and the harness's adapter for ACP initialize (internal/harness/probe).
// Its one line of output is bounded (64 KiB) and is all xbind reads of the
// release: a program passes when a line of what it said (its first eight:
// codex warns before its version) holds the version xbind asked for as a
// word, the adapter when it answered protocol version 1.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/harness/probe"
	"github.com/xbin-dev/xbin/internal/sandbox"
	"github.com/xbin-dev/xbin/sdk/acp"
)

const (
	checkTimeout = 3 * time.Minute
	checkOutput  = 64 << 10
)

// checkRelease runs j's staging directory's check: nil when it passed,
// else why not, in words.
func (s *Service) checkRelease(ctx context.Context, j job) error {
	prov, ok := s.provider(j.h.ID)
	if !ok || len(prov.Argv) == 0 {
		return fmt.Errorf("xbind has no coding agent %q to check the release with", j.h.ID)
	}
	if adapter := prov.Argv[0]; !slices.Contains(j.h.bins(), adapter) {
		return fmt.Errorf("%s runs %s, which this release doesn't hold", prov.Name, adapter)
	}
	bin := inSandbox(j.h.ID, j.rel) + "/bin"
	// the probe gives its programs this PATH itself (a confined run's own
	// comes first in its environment, and has no node: a JS program's
	// `#!/usr/bin/env node` would find none)
	argv := []string{s.bx, "__harness-probe", "--bin-dir", bin, "--path", bin + ":" + sandbox.RootfsPATH}
	for _, b := range j.h.bins() {
		argv = append(argv, "--bin", b)
	}
	argv = append(append(argv, "--"), prov.Argv...)
	env := []string{"HOME=/tmp"}
	for _, k := range sortedKeys(prov.Env) { // the provider's own non-secret knobs, as a session starts it
		env = append(env, k+"="+prov.Env[k])
	}
	c := confine.Cmd{Argv: argv,
		// bind-ok: the staging directory is xbind's own entry under the operator's harness directory, shown read-only
		Dir: inSandbox(j.h.ID, j.rel), DirFrom: s.stagingDir(j.h.ID, j.rel), ReadOnlyDir: true,
		Binds:     []sandbox.Bind{confine.RO(s.bx)}, // bind-ok: the daemon's own bx, located at boot beside xbind
		Env:       env,
		Net:       confine.NetNone,
		Timeout:   checkTimeout,
		MaxOutput: checkOutput,
	}
	start := time.Now()
	res, err := s.runner(ctx, c)
	if err != nil {
		if errors.Is(err, confine.ErrOutputCap) {
			return fmt.Errorf("its check said more than %d KiB: refused", checkOutput>>10)
		}
		return fmt.Errorf("its check failed: %w", stepError(err, time.Since(start)))
	}
	return judge(j, prov.Name, prov.Argv[0], res.Stdout)
}

// judge reads the probe's line: every program said its version, the
// adapter answered protocol version 1.
func judge(j job, name, adapter string, out []byte) error {
	var r probe.Result
	line := bytes.TrimSpace(out)
	if i := bytes.LastIndexByte(line, '\n'); i >= 0 {
		line = line[i+1:]
	}
	if err := json.Unmarshal(line, &r); err != nil {
		return errors.New("its check printed no result")
	}
	want := map[string]string{} // program → the version of the package that holds it
	for i, p := range j.h.Packages {
		for _, b := range p.Bins {
			want[b] = j.found[i].Version
		}
	}
	saw := map[string]probe.Bin{}
	for _, b := range r.Bins {
		saw[b.Name] = b
	}
	for _, b := range j.h.bins() {
		got, ok := saw[b]
		switch {
		case !ok:
			return fmt.Errorf("%s was not checked", b)
		case got.Said == "" && got.Error != "":
			return fmt.Errorf("%s --version failed: %s", b, printable(got.Error))
		case !anySaysVersion(got, want[b]):
			return fmt.Errorf("%s --version said %s, not %s", b, quoteN(strings.Join(linesOf(got), " / "), 240), want[b])
		}
	}
	switch {
	case r.Error != "":
		return fmt.Errorf("%s didn't start: %s", name, printable(r.Error))
	case r.Protocol != acp.ProtocolVersion:
		return fmt.Errorf("%s answered ACP protocol version %d, not %d", adapter, r.Protocol, acp.ProtocolVersion)
	}
	return nil
}

// linesOf is what a program said: its lines (a probe before them: its first).
func linesOf(b probe.Bin) []string {
	if len(b.Lines) > 0 {
		return b.Lines
	}
	return []string{b.Said}
}

// anySaysVersion reports a line of b's answer holding v as a word.
func anySaysVersion(b probe.Bin, v string) bool {
	for _, l := range linesOf(b) {
		if saysVersion(l, v) {
			return true
		}
	}
	return false
}

// saysVersion reports said holding v as a word (or v with a leading v).
func saysVersion(said, v string) bool {
	for _, w := range strings.FieldsFunc(said, func(r rune) bool { return r == ' ' || r == '\t' || r == '(' || r == ')' || r == ',' }) {
		if w == v || w == "v"+v {
			return true
		}
	}
	return false
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
