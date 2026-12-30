//go:build linux && integration

package sandbox

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// What runs in a sandbox is ended before xbind when memory runs out: its
// score is above that of who started it, also in a user namespace and after
// the exec of its entry, and it can't make it lower than that one's. A
// person's instance of a tile is ended before the other sandboxes.
func TestSandboxOOMScore(t *testing.T) {
	if !Available() {
		t.Skip("unprivileged user namespaces unavailable")
	}
	const p = "/proc/self/oom_score_adj"
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	own, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	lower := filepath.Join(t.TempDir(), "lower")
	mkdir(t, lower)
	buildBin(t, filepath.Join(lower, "probe"), bindProbeSrc)
	for first, more := range map[bool]int{false: 250, true: 500} {
		out, err := runBindProbeSpec(t, &Spec{Lower: []string{lower}, FirstToGo: first}, "read:"+p, "read:/proc/1/oom_score_adj")
		if err != nil {
			t.Fatalf("%v\n%s", err, out["_output"])
		}
		want := strconv.Itoa(min(own+more, 1000)) + "\n"
		for _, op := range []string{"read:" + p, "read:/proc/1/oom_score_adj"} {
			if out[op] != want {
				t.Errorf("%s, FirstToGo %v: %q, want %q (this process has %d)", op, first, out[op], want, own)
			}
		}
	}
	if b, _ := os.ReadFile(p); strings.TrimSpace(string(b)) != strconv.Itoa(own) {
		t.Errorf("its starter's own score is %s now, it was %d", b, own)
	}
}
