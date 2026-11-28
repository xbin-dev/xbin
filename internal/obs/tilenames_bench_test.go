package obs

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/registry"
)

// A prefs write from a frame of a sub-path not seen before, with 10^4
// tiles in the table (removed ones, kept by their owner entries): the
// bucket named (PrefsKey, a lookup) and written. XBIN_BENCH_DIR: a
// disk-backed directory.
func BenchmarkPrefsWriteNewSubPath10k(b *testing.B) {
	root := b.TempDir()
	if d := os.Getenv("XBIN_BENCH_DIR"); d != "" {
		var err error
		if root, err = os.MkdirTemp(d, "prefs-"); err != nil {
			b.Fatal(err)
		}
		b.Cleanup(func() { os.RemoveAll(root) })
	}
	_ = os.MkdirAll(filepath.Join(root, "apps", "big"), 0o755)
	_ = os.WriteFile(filepath.Join(root, "apps", "big", "xbin.json"), []byte(`{}`), 0o644)
	var tiles []string
	owners := map[string]string{}
	for i := range 10_000 {
		p := fmt.Sprintf("apps/t%05d/some/nested/tile", i)
		tiles, owners[p] = append(tiles, p), "user:u"
	}
	data, _ := json.Marshal(map[string]any{"v": 2, "tiles": tiles, "scopes": []string{}})
	_ = os.MkdirAll(filepath.Join(root, "data"), 0o755)
	if err := os.WriteFile(filepath.Join(root, "data", "tile-names.json"), data, 0o600); err != nil {
		b.Fatal(err)
	}
	data, _ = json.Marshal(map[string]any{"owners": owners})
	if err := os.WriteFile(filepath.Join(root, "data", "users.json"), data, 0o600); err != nil {
		b.Fatal(err)
	}
	const pool = 5000
	for i := range pool {
		_ = os.Mkdir(filepath.Join(root, "apps", "big", fmt.Sprintf("w%05d", i)), 0o755)
	}
	reg, err := registry.Open(root)
	if err != nil {
		b.Fatal(err)
	}
	if c, _, _ := reg.NameClaimCount(); c != 10_001 {
		b.Fatalf("%d claims", c)
	}
	o := &Plane{Root: root, Hub: events.NewHub(), IsAdmin: func(p auth.Principal) bool { return p.Owner }, PrefsKey: reg.PrefsKey}
	o.statuses = map[string]statusRec{}
	b.ResetTimer()
	for i := range b.N {
		p := auth.Principal{UserID: fmt.Sprintf("u%d", i/pool), Component: fmt.Sprintf("apps/big/w%05d", i%pool), Via: "frame"}
		if _, err := o.prefsUpdate(p, func(m map[string]json.RawMessage) { m["k"] = json.RawMessage(`1`) }); err != nil {
			b.Fatal(err)
		}
	}
}
