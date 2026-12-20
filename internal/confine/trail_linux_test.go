//go:build linux && integration

package confine

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/sandbox"
)

// A sandboxed run that runs out of time says how far it got: its sandbox
// up — the init exec'd the tool (sandbox.Spec.WatchEntry) — after its
// namespaces were set up, and the tool running when it was stopped.
func TestTimeoutSaysItsTrailSandboxed(t *testing.T) {
	fs := testRootfs(t)
	Configure(fs)
	defer Configure("")
	dir := t.TempDir()
	marker := filepath.Join(dir, "started")
	c := Cmd{Argv: []string{"sh", "-c", "touch " + marker + "; exec sleep 60"}, Timeout: time.Hour,
		Binds: []sandbox.Bind{{Src: dir, Dst: dir}}} // bind-ok: the test's own temp directory
	err := stopOnceStarted(t, c, marker)
	if err == nil {
		t.Fatal("a stopped run answered")
	}
	w := err.Error()
	t.Log(w)
	order := []string{"timed out after", "(the sandbox launched ", "its init started ", "its namespaces set up ", "the tool started in it ", "the tool ended ", "; nothing more in "}
	at := 0
	for _, s := range order {
		i := strings.Index(w[at:], s)
		if i < 0 {
			t.Fatalf("no %q (in its place) in %q", s, w)
		}
		at += i + len(s)
	}
}
