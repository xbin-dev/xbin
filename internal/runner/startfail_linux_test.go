package runner

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/xbin-dev/xbin/internal/util"
)

// A start whose log can't be opened (a full disk, no room for another open
// file) leaves nothing of the launch behind, and gives a VM's memory back.
func TestStartWithoutALogLeavesNothing(t *testing.T) {
	f := newLaunchFixture(t) // (it has no directory for logs)
	r, tmp, back := f.runner(), t.TempDir(), 0
	r.RunDir = t.TempDir()
	t.Setenv("TMPDIR", tmp) // where the launch writes the sandbox's spec
	c := f.comp(t, `{"runtime":"go"}`)
	sock := filepath.Join(r.RunDir, sockDir(c.Path, util.MainDeployment), "g1.sock")
	r.vms.res = map[string]vmRes{sock: {release: func() { back++ }}}
	if _, err := r.startDeployment(c, util.MainDeployment, f.bin(c), 1, nil); !os.IsNotExist(err) {
		t.Fatalf("a start without a log: %v", err)
	}
	if left, err := os.ReadDir(tmp); err != nil || len(left) != 0 {
		t.Errorf("the launch left %v behind (%v)", left, err)
	}
	if back != 1 {
		t.Errorf("a VM's memory was given back %d times, want once", back)
	}
}
