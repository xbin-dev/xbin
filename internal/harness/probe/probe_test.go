package probe

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp/acptest"
)

func TestMain(m *testing.M) {
	acptest.MainIfAdapter() // this binary, started as the agent, is the scripted ACP agent
	os.Exit(m.Run())
}

func script(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestProbe(t *testing.T) {
	dir := t.TempDir()
	script(t, dir, "tool", `[ "$1" = --version ] && echo "tool 1.2.3 (Tool)" && exit 0; exit 9`)
	script(t, dir, "chatty", `printf '\n\n\033[1mchatty\033[0m 4.5.6\nmore\n'; head -c 100000 /dev/zero | tr '\0' x`)
	script(t, dir, "broken", `echo "boom" >&2; exit 3`)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	script(t, dir, "agent", `exec "`+exe+`" `+acptest.AdapterArg+` "$@"`)
	r := Run(context.Background(), Spec{BinDir: dir, Bins: []string{"tool", "chatty", "broken", "missing", "../tool"}, Adapter: []string{"agent", "--steer"}})
	want := []Bin{
		{Name: "tool", Said: "tool 1.2.3 (Tool)"},
		{Name: "chatty", Said: "[1mchatty[0m 4.5.6"},
		{Name: "broken", Said: "boom", Error: "exit status 3"},
	}
	for i, w := range want {
		if r.Bins[i] != w {
			t.Errorf("bin %d: %+v, want %+v", i, r.Bins[i], w)
		}
	}
	if r.Bins[3].Error == "" || r.Bins[4].Error == "" || !strings.Contains(r.Bins[4].Error, "not a program name") {
		t.Errorf("missing and ../: %+v %+v", r.Bins[3], r.Bins[4])
	}
	if r.Protocol != 1 || r.Agent == nil || r.Agent.Name != "fakeacp" || r.Error != "" {
		t.Fatalf("initialize: %+v", r)
	}
}

// The programs run with the PATH the probe is given, its own replaced: a
// script's `#!/usr/bin/env <interpreter>` finds the interpreter there.
func TestProbePath(t *testing.T) {
	dir, tools := t.TempDir(), t.TempDir()
	script(t, tools, "interp", `echo "interp ran: $(cat "$1" | tail -n1)"`)
	if err := os.WriteFile(filepath.Join(dir, "js"), []byte("#!/usr/bin/env interp\nversion 7.8.9\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", "/usr/bin:/bin") // the probe's own: no interp
	if r := Run(context.Background(), Spec{BinDir: dir, Bins: []string{"js"}}); r.Bins[0].Error == "" {
		t.Fatalf("without the PATH: %+v", r.Bins[0])
	}
	r := Run(context.Background(), Spec{BinDir: dir, Path: tools + ":/usr/bin:/bin", Bins: []string{"js"}})
	if r.Bins[0].Said != "interp ran: version 7.8.9" || r.Bins[0].Error != "" {
		t.Fatalf("with the PATH: %+v", r.Bins[0])
	}
}

// An adapter that never answers is cut at the wait; one not in the
// directory is refused.
func TestProbeAdapterBounds(t *testing.T) {
	dir := t.TempDir()
	script(t, dir, "mute", `sleep 30`)
	old := InitWait
	InitWait = 300 * time.Millisecond
	t.Cleanup(func() { InitWait = old })
	start := time.Now()
	r := Run(context.Background(), Spec{BinDir: dir, Adapter: []string{"mute"}})
	if r.Protocol != 0 || !strings.Contains(r.Error, "did not answer initialize") || time.Since(start) > 10*time.Second {
		t.Fatalf("%+v after %v", r, time.Since(start))
	}
	if r := Run(context.Background(), Spec{BinDir: dir, Adapter: []string{"/bin/sh"}}); !strings.Contains(r.Error, "not a program name") {
		t.Fatalf("%+v", r)
	}
}

func TestParseArgs(t *testing.T) {
	s, err := ParseArgs([]string{"--bin-dir", "/r/bin", "--path", "/r/bin:/usr/bin", "--bin", "a", "--bin", "b", "--", "a", "--acp"})
	if err != nil || s.BinDir != "/r/bin" || s.Path != "/r/bin:/usr/bin" || strings.Join(s.Bins, ",") != "a,b" || strings.Join(s.Adapter, " ") != "a --acp" {
		t.Fatalf("%+v %v", s, err)
	}
	for _, bad := range [][]string{{"--bin-dir", "rel"}, {"--bin"}, {"--what"}, {}} {
		if _, err := ParseArgs(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
