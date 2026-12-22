package registry

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A scan that read the workspace's xbin.json before xbind wrote it does not
// put the older manifest back in effect: the write after it would then put
// it back in the file, and the change would be gone.
func TestRescanKeepsAnEditMadeWhileItRan(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "xbin.json"), []byte(`{"schema":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	bind := func(tile string) {
		t.Helper()
		if err := r.MutateWorkspace(func(ws *WorkspaceManifest) {
			if ws.Bindings == nil {
				ws.Bindings = map[string]map[string]Binding{}
			}
			ws.Bindings[tile] = map[string]Binding{"ssh": BindTo("runtime")}
		}); err != nil {
			t.Fatal(err)
		}
	}
	manifestRead = func() { manifestRead = nil; bind("apps/one") }
	t.Cleanup(func() { manifestRead = nil })
	if err := r.Rescan(); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.Workspace().Bindings["apps/one"]; !ok {
		t.Error("the scan put the manifest from before the edit in effect")
	}
	bind("apps/two")
	b, _ := os.ReadFile(filepath.Join(root, "xbin.json"))
	if !strings.Contains(string(b), "apps/one") {
		t.Errorf("the next write lost the edit: %s", b)
	}
	if err := r.Rescan(); err != nil { // and a scan after them reads the file as ever
		t.Fatal(err)
	}
	if n := len(r.Workspace().Bindings); n != 2 {
		t.Errorf("%d bindings after a quiet scan, want 2", n)
	}
}
