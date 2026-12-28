package gitenv

import (
	"os/exec"
	"strings"
	"testing"
)

// covers a program a test starts that crashes: it ends at once, no core
// handler asked (the shell says "(core dumped)" of one that was).
func TestCrashDumpsNoCore(t *testing.T) {
	out, err := exec.Command("sh", "-c", `grep '^Max core file size' /proc/self/limits; sh -c 'kill -ABRT $$'; echo "ended $?"`).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	l := strings.Fields(string(out))
	if len(l) < 5 || l[4] != "1" && l[4] != "0" || !strings.Contains(string(out), "ended 134") || strings.Contains(string(out), "core dumped") {
		t.Errorf("the soft core limit, then a crash: %s", out)
	}
}
