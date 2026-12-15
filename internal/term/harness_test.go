package term

import (
	"slices"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/sandbox"
)

// covers D339 — a session's environment with the coding agents' store:
// with no active release (hpath "") it is today's, byte for byte; with
// one, only PATH differs — the releases before the rootfs's PATH; and
// without a hook there is no store at all.
func TestHarnessChangesOnlyThePATH(t *testing.T) {
	m := NewManager(t.TempDir(), nil)
	today := m.sessionEnv("apps/x", false, "/w/homes/ana", "T", openOpts{homeKey: "ana"})
	if got := m.sessionEnv("apps/x", false, "/w/homes/ana", "T", openOpts{homeKey: "ana", hpath: ""}); !slices.Equal(got, today) {
		t.Fatalf("an empty store changed the env:\n%v\n%v", got, today)
	}
	path := "/opt/xbin/harness/claude/r1/bin:" + sandbox.RootfsPATH
	got := m.sessionEnv("apps/x", false, "/w/homes/ana", "T", openOpts{homeKey: "ana", hpath: path})
	if len(got) != len(today) {
		t.Fatalf("lengths %d %d", len(got), len(today))
	}
	for i := range got {
		if strings.HasPrefix(today[i], "PATH=") {
			if today[i] != "PATH="+sandbox.RootfsPATH || got[i] != "PATH="+path {
				t.Fatalf("PATH: %q → %q", today[i], got[i])
			}
			continue
		}
		if got[i] != today[i] {
			t.Fatalf("%q became %q", today[i], got[i])
		}
	}
	if hm := m.harnessMount(); hm.Has() || hm.PATH() != sandbox.RootfsPATH || hm.Readable() != nil {
		t.Fatalf("no hook: %+v", hm)
	}
}
