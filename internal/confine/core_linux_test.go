//go:build linux && integration

package confine

import (
	"context"
	"strings"
	"testing"
)

// A tool that crashes in a confined run dumps no core: the kernel would hold
// the crashed process — and the run, waiting for it — until the host's core
// handler has done with it, however long that takes, and what the tool had
// in memory would be a file of the host's. The limit is exactly 1: at 0 the
// kernel runs a handler all the same.
func TestCrashDumpsNoCore(t *testing.T) {
	Configure(testRootfs(t))
	defer Configure("")
	// (a child crashes: the tool itself is PID 1 of its namespace, which its
	// own signals don't end. The shell says "(core dumped)" when it was.)
	res, err := Run(context.Background(), Cmd{Argv: []string{"sh", "-c",
		`grep '^Max core file size' /proc/self/limits; sh -c 'kill -ABRT $$'; echo "ended $?"; ulimit -c unlimited 2>/dev/null && echo raised; exit 0`}})
	if err != nil {
		t.Fatal(err)
	}
	said := strings.Join(strings.Fields(string(res.Stdout)), " ")
	if !strings.HasPrefix(said, "Max core file size 1 1 bytes ended 134") || strings.Contains(said, "raised") {
		t.Errorf("a confined run's core limit, a crash in it, the limit raised: %q", said)
	}
	if strings.Contains(string(res.Stderr), "core dumped") {
		t.Errorf("the crash dumped core: %s", res.Stderr)
	}
}
