//go:build linux && integration

package checkpoint

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// covers D288 D78 — an import recorded under real confinement: the stage is
// bound read-only beside the tile's store, the two runs see nothing else of
// the host, and what a stage's own configuration names — a fsmonitor, a
// hooks directory, an alternate, a pack hook — runs nothing and reaches
// nothing. The checkpoint is the stage commit's tree, byte for byte, and
// materializes.
func TestRecordImportConfined(t *testing.T) {
	needGitBinary(t)
	confined(t)
	s, rec := testStore(t)
	const tilePath = "apps/cal"
	st := stage(t, s, "cal", map[string]string{"xbin.json": `{"runtime":"static"}`, "index.html": "<h1>v1</h1>\n", "bin/run.sh": "#!/bin/sh\n"}, "")
	marker := filepath.Join(t.TempDir(), "ran")
	evil := filepath.Join(st.dir, "evil.sh")
	if err := os.WriteFile(evil, []byte("#!/bin/sh\ntouch "+shellQuote(marker)+"\ncat >/dev/null\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, kv := range [][2]string{{"core.fsmonitor", evil}, {"core.hooksPath", st.dir}, {"uploadpack.packObjectsHook", evil},
		{"core.sshCommand", evil}, {"core.alternateRefsCommand", evil}, {"gc.auto", "1"}} {
		hostGit(t, st.dir, "config", kv[0], kv[1])
	}
	for _, hook := range []string{"post-checkout", "reference-transaction", "pre-auto-gc"} {
		if err := os.WriteFile(filepath.Join(st.dir, hook), []byte("#!/bin/sh\ntouch "+shellQuote(marker)+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	res, err := s.RecordImport(context.Background(), st.request(tilePath))
	if err != nil {
		t.Fatal(err)
	}
	if !res.New || res.Hash != st.tree || res.Feed != FeedImport {
		t.Fatalf("result: %+v", res.Checkpoint)
	}
	if _, err := os.Lstat(marker); err == nil {
		t.Error("the stage's configuration ran a command")
	}
	want := map[string]entry{"xbin.json": {"100644", `{"runtime":"static"}`}, "index.html": {"100644", "<h1>v1</h1>\n"}, "bin/run.sh": {"100644", "#!/bin/sh\n"}}
	if got := treeOf(t, s, tilePath, res.Hash); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("the checkpoint holds %v, want %v", got, want)
	}
	if got := strings.TrimSpace(storeGit(t, s, tilePath, "rev-parse", ImportVersionRef(st.commit))); got != st.carrier {
		t.Errorf("the version's ref names %s, want the stage's commit %s", got, st.carrier)
	}
	root, err := s.Materialize(tilePath, st.tree)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(root, "index.html")); err != nil || string(b) != "<h1>v1</h1>\n" {
		t.Errorf("materialized index.html: %q, %v", b, err)
	}
	// every run was a sandbox's: the stage read-only, nothing of the host beside the store
	for _, c := range rec.cmds {
		for _, b := range c.Binds {
			if strings.HasPrefix(b.Dst, st.dir) && !b.RO {
				t.Errorf("a run bound the stage read-write: %+v", b)
			}
		}
	}
	// the next version: only what the store lacks is brought, and it is admitted again
	v2 := stage(t, s, "cal", map[string]string{"index.html": "<h1>v2</h1>\n"}, "")
	_ = os.Remove(marker) // the test's own git, building the stage on the host, obeys that configuration
	res2, err := s.RecordImport(context.Background(), v2.request(tilePath))
	if err != nil || !res2.New || res2.Hash != v2.tree {
		t.Fatalf("the next version: %+v, %v", res2, err)
	}
	if _, err := os.Lstat(marker); err == nil {
		t.Error("the stage's configuration ran a command on the second record")
	}
}

func needGitBinary(t *testing.T) {
	t.Helper()
	if _, err := os.Stat("/usr/bin/git"); err != nil {
		if _, err := os.Stat("/bin/git"); err != nil {
			t.Skip("no git on this host to build the stage with")
		}
	}
}
