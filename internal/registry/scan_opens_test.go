package registry

import (
	"os"
	"path/filepath"
	"testing"
)

// covers the confirm review's C2 — a rescan costs what the walk costs: it
// opens a directory only when its listing shows a name a tile is known by
// (scope.json, xbin.json, index.html), not every directory it walks. (The
// scan opened each walked directory three times and looked a fourth time
// for every manifest that was not there: four times v0.3.79's rescan on a
// workspace with source trees in it — BenchmarkRescan.) A directory that
// cannot be listed is the exception: it is asked by name.
func TestRescanOpensOnlyWhatMayBeATile(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root lists every directory")
	}
	root, dirs := benchTree(t, 6, 5, 9)
	if err := os.MkdirAll(filepath.Join(root, "apps/t00/src/g00/scoped"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "apps/t00/src/g00/scoped/scope.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	dirs++
	reg, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if walked, opened := reg.scanned[0], reg.scanned[1]; walked != dirs || opened != 6+1 {
		t.Errorf("the scan walked %d directories and opened %d, want %d walked and 7 opened (six tiles and one scope)", walked, opened, dirs)
	}
	if len(reg.Components()) != 6 || reg.Scopes()["apps/t00/src/g00/scoped"] == nil {
		t.Errorf("%d tiles, scopes %v", len(reg.Components()), reg.Scopes())
	}
	// one directory that can be entered and not listed: asked by name
	locked := filepath.Join(root, "apps/t01/src/g01")
	if err := os.Chmod(locked, 0o311); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	if err := reg.Rescan(); err != nil {
		t.Fatal(err)
	}
	if walked, opened := reg.scanned[0], reg.scanned[1]; walked != dirs-9 || opened != 6+1+1 {
		t.Errorf("with an unlistable directory the scan walked %d and opened %d, want %d and 8", walked, opened, dirs-9)
	}
}
