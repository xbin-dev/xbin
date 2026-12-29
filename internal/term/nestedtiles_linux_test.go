//go:build linux && integration

// Run with: make integration ONLY=TestConfinedNestedTile (or go test
// -tags=integration -run '^TestConfinedNestedTile' ./internal/term/). Needs
// user namespaces and a rootfs, its VM half the VM pieces: see
// sessiondir_linux_test.go, whose rig it uses.
package term

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
)

// covers D441 — a member's session on apps/mine, where other tiles lie in
// its directory: one set apart from it is an empty, read-only directory
// there, which tools go past; one that nobody decided anything about (a
// page of the tile's own) is as writable as the tile; one its person may
// read is read-only, and a tile of theirs deeper in the one set apart is
// where it always was. In a namespace sandbox and in a VM.
func TestConfinedNestedTileSetApart(t *testing.T) {
	for _, mode := range []string{"namespace", "vm"} {
		t.Run(mode, func(t *testing.T) {
			r := newSwapRig(t)
			query := ""
			if mode == "vm" {
				r.m.VM, query = swapVM(t, r.root, r.m.Rootfs), "&vm=1"
			}
			r.tiles = append(r.tiles, "apps/mine/page", "apps/mine/apart", "apps/mine/apart/hers")
			for f, body := range map[string]string{"page/index.html": "A-PAGE", "apart/secret.txt": "APART-SECRET", "apart/hers/code.txt": "DEEPER-CODE"} {
				p := r.at("apps/mine/" + f)
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(body+"\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			r.m.TermView = func(auth.Principal) ([]string, map[string][]byte) {
				return []string{"apps/mine", "apps/mine/n", "apps/mine/apart/hers"}, map[string][]byte{"xbin.json": []byte("{}\n")}
			}
			r.m.HiddenTiles = func(auth.Principal) []string {
				return []string{"apps/mine/apart", "apps/mine/page", "apps/private", "apps/shared"}
			}
			r.m.TileApart = func(p auth.Principal, tile string) bool { return tile == "apps/mine/apart" && p.UserID == "alice" }
			r.says = "cd $R/apps/mine\n" +
				"grep -r . . 2>&1 | sort; echo LIST=$(ls -A apart)=\n" +
				"for d in page apart n apart/hers; do (echo w > $d/new) 2>/dev/null && echo W-$d || echo NO-$d; done\n"
			out, ended := r.open(t, "alice", "apps/mine", query)
			waitNoSessions(t, r.m)
			if ended {
				t.Fatalf("the session did not open:\n%s", tail(out))
			}
			for _, want := range []string{"A-PAGE", "INNER-CODE", "DEEPER-CODE", "LIST=hers=", "W-page", "NO-apart", "NO-n", "NO-apart/hers"} {
				if !strings.Contains(out, want) {
					t.Errorf("no %q in what the session said:\n%s", want, tail(out))
				}
			}
			if strings.Contains(out, "APART-SECRET") || strings.Contains(out, "ermission denied") {
				t.Errorf("the tile set apart is read, or stops a search:\n%s", tail(out))
			}
			for f, there := range map[string]bool{"page/new": true, "apart/new": false, "n/new": false} {
				if _, err := os.Lstat(r.at("apps/mine/" + f)); (err == nil) != there {
					t.Errorf("%s on the host: %v, want there: %v", f, err, there)
				}
			}
			// an admin's layout is as it was: whole, their tile alone writable
			out, _ = r.open(t, "admin", "apps/mine", query)
			waitNoSessions(t, r.m)
			if !strings.Contains(out, "APART-SECRET") {
				t.Errorf("an admin's session doesn't show it:\n%s", tail(out))
			}
		})
	}
}
