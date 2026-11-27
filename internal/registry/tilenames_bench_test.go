package registry

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/xbin-dev/xbin/internal/storeowner"
	"github.com/xbin-dev/xbin/internal/util"
)

// benchRoot is where the latency benchmarks keep their workspace:
// XBIN_BENCH_DIR (a disk-backed directory, so a sync costs what it costs),
// else a test temp dir.
func benchRoot(b *testing.B) string {
	if d := os.Getenv("XBIN_BENCH_DIR"); d != "" {
		root, err := os.MkdirTemp(d, "tilenames-")
		if err != nil {
			b.Fatal(err)
		}
		b.Cleanup(func() { os.RemoveAll(root) })
		return root
	}
	return b.TempDir()
}

// tiles10k is a workspace whose table names 10^4 tiles (removed ones: only
// apps/big is on disk), with dirs directories in apps/big for the uses.
func tiles10k(b *testing.B, dirs int) (*Registry, string) {
	root := benchRoot(b)
	_ = os.MkdirAll(filepath.Join(root, "apps", "big"), 0o755)
	if err := os.WriteFile(filepath.Join(root, "apps", "big", "xbin.json"), []byte(`{}`), 0o644); err != nil {
		b.Fatal(err)
	}
	f := namesFile{V: tileNamesVersion}
	for i := range 10_000 {
		f.Tiles = append(f.Tiles, fmt.Sprintf("apps/t%05d/some/nested/tile", i))
	}
	data, _ := json.Marshal(f)
	_ = os.MkdirAll(filepath.Join(root, "data"), 0o755)
	if err := os.WriteFile(filepath.Join(root, "data", tileNamesFile), data, 0o600); err != nil {
		b.Fatal(err)
	}
	for i := range dirs {
		_ = os.Mkdir(filepath.Join(root, "apps", "big", fmt.Sprintf("d%05d", i)), 0o755)
	}
	r, err := Open(root)
	if err != nil {
		b.Fatal(err)
	}
	return r, root
}

// What a session's start in a directory not seen before does about its
// layer's name now (review F3): the table read, the directory's own owner
// record written beside its layer. With 10^4 tiles in the table.
func BenchmarkSessionLayerName10k(b *testing.B) {
	const pool = 5000
	r, root := tiles10k(b, pool)
	b.ResetTimer()
	for i := range b.N {
		rel := fmt.Sprintf("apps/big/d%05d", i%pool)
		if err := r.UsePathName(rel); err != nil {
			b.Fatal(err)
		}
		rec := filepath.Join(root, ".xbin", "term", util.CompKey(rel)+fmt.Sprintf(".%d", i/pool), "owner")
		if err := storeowner.Record(rec, rel); err != nil {
			b.Fatal(err)
		}
	}
}
