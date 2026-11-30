//go:build linux

package sandbox

import (
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// covers D274 — startStopProof: what start starts has SIGTERM ignored
// (so fuse-overlayfs keeps it ignored), and what is started after it — the
// entry the init execs — has it at its default again, as SIGINT and SIGHUP
// stay. Children that are shells: a Go child installs its own handler
// whatever it inherits.
func TestStartStopProof(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	ignored := func() uint64 {
		t.Helper()
		out, err := exec.Command(sh, "-c", `sed -n 's/^SigIgn:[[:space:]]*//p' /proc/self/status`).Output()
		if err != nil {
			t.Fatal(err)
		}
		mask, err := strconv.ParseUint(strings.TrimSpace(string(out)), 16, 64)
		if err != nil {
			t.Fatal(err)
		}
		return mask
	}
	bit := func(sig syscall.Signal) uint64 { return 1 << (uint(sig) - 1) }
	before := ignored()
	var during uint64
	if err := startStopProof(func() error { during = ignored(); return nil }); err != nil {
		t.Fatal(err)
	}
	after := ignored()
	if during&bit(syscall.SIGTERM) == 0 {
		t.Errorf("started inside: SigIgn %x has no SIGTERM", during)
	}
	if during&^bit(syscall.SIGTERM) != before&^bit(syscall.SIGTERM) {
		t.Errorf("started inside: SigIgn %x, want %x and SIGTERM (nothing else changed)", during, before)
	}
	if after != before {
		t.Errorf("started after: SigIgn %x, want %x as before (SIGTERM at its default)", after, before)
	}
}
