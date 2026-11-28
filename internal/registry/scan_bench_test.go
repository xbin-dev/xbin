package registry

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// benchTree makes a workspace of tiles tiles, each a manifest over a tree of
// plain directories (groups × leaves of them, a file in each leaf): what a
// rescan walks in a workspace with real source trees in it. It answers the
// root and how many directories a scan walks there.
func benchTree(tb testing.TB, tiles, groups, leaves int) (root string, dirs int) {
	tb.Helper()
	root = tb.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			tb.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			tb.Fatal(err)
		}
	}
	write("xbin.json", "{}")
	dirs = 1 // apps
	for i := 0; i < tiles; i++ {
		tile := fmt.Sprintf("apps/t%02d", i)
		write(tile+"/xbin.json", `{"runtime":"node"}`)
		write(tile+"/index.html", "<p>")
		dirs += 2 // the tile, src
		for g := 0; g < groups; g++ {
			dirs++
			for l := 0; l < leaves; l++ {
				write(fmt.Sprintf("%s/src/g%02d/l%02d/file.txt", tile, g, l), "x")
				dirs++
			}
		}
	}
	return root, dirs
}

// BenchmarkRescan is the confirm review's measurement (2026-11-28), kept: a
// rescan of 40 tiles in about 20 000 directories. On the machine it was
// taken on, per rescan: v0.3.79 0.30 s; manifests opened by path from the
// root 0.49 s; every walked directory opened three times 1.25 s; the scan
// as it is (only directories whose listing shows a tile's name are opened)
// 0.14 s. Run it when the scan changes:
//
//	go test -run '^$' -bench Rescan -benchtime 5x ./internal/registry/
//
// What keeps it from creeping without anybody running this is
// TestRescanOpensOnlyWhatMayBeATile.
func BenchmarkRescan(b *testing.B) {
	root, dirs := benchTree(b, 40, 25, 19)
	reg, err := Open(root)
	if err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := reg.Rescan(); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(dirs), "dirs")
}
