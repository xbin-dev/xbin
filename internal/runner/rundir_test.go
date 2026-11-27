package runner

import (
	"path/filepath"
	"strings"
	"testing"
)

// Where the sandbox package keeps what a launch makes on the host: beside
// this workspace's run directory in each runtime location, most private
// first — never inside the run directory (every component sandbox mounts
// it) and never under the workspace (a terminal binds it recursively).
func TestLaunchDirs(t *testing.T) {
	ws := filepath.Join(t.TempDir(), "ws")
	tmp := t.TempDir()
	t.Setenv("RUNTIME_DIRECTORY", "/run/xbin:/run/other")
	t.Setenv("XDG_RUNTIME_DIR", "/run/user/1000")
	t.Setenv("TMPDIR", tmp)
	got := LaunchDirs(ws)
	if len(got) != 3 {
		t.Fatalf("LaunchDirs: %v", got)
	}
	for i, base := range []string{"/run/xbin", "/run/user/1000", tmp} {
		rel, err := filepath.Rel(base, got[i])
		if err != nil || strings.HasPrefix(rel, "..") {
			t.Fatalf("candidate %d is %s, not under %s", i, got[i], base)
		}
		parts := strings.Split(rel, string(filepath.Separator))
		if len(parts) != 2 || !strings.HasPrefix(parts[0], "xbin-") || parts[1] != "sbx" {
			t.Fatalf("candidate %d is %s: want <base>/xbin-<hash>/sbx", i, got[i])
		}
		if strings.HasPrefix(got[i], ws+string(filepath.Separator)) {
			t.Fatalf("candidate %d is under the workspace: %s", i, got[i])
		}
	}
	// the sibling of the run directory this workspace gets in that location
	t.Setenv("RUNTIME_DIRECTORY", "")
	t.Setenv("XDG_RUNTIME_DIR", "")
	run := runDirFor(ws)
	if run == filepath.Join(ws, ".xbin", "run") {
		t.Skip("the temp directory is no tmpfs here: the run directory is in the workspace")
	}
	only := LaunchDirs(ws)
	if len(only) != 1 || filepath.Dir(only[0]) != filepath.Dir(run) || filepath.Base(only[0]) == filepath.Base(run) {
		t.Fatalf("launch directory %v, run directory %s: want siblings", only, run)
	}
	// another workspace, another directory
	if other := LaunchDirs(ws + "2"); other[0] == only[0] {
		t.Fatalf("two workspaces share %s", other[0])
	}
}
