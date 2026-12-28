package boot

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/watch"
)

// GET /term/sessions/tiles on a daemon wired as xbind wires itself, over 300
// tiles: what a person may know of, whether they may have it, who calls whom
// by the grants, who else can change it — and nothing for a tile's
// credential or a tile they have no terminal on.
func TestTilesASessionMayHave(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a workspace")
	}
	quiet(t)
	ws := testWS(t)
	if err := InitWorkspace(ws); err != nil {
		t.Fatal(err)
	}
	tile := func(dir, title string) {
		t.Helper()
		for rel, body := range map[string]string{"index.html": "<html></html>", "xbin.json": fmt.Sprintf(`{"title":%q}`, title)} {
			p := filepath.Join(ws, dir, rel)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	for d, title := range map[string]string{"shop/orders": "Orders", "shop/stock": "Stock", "shop/look": "Look", "crm/leads": "Leads", "crm/mail": "Mail", "crm/secret": "Secret"} {
		tile(d, title)
	}
	for i := range 300 {
		tile(fmt.Sprintf("many/t%03d", i), fmt.Sprintf("Tile %03d", i))
	}
	d := startSealed(t, ws, nil, func(c *Config) { c.NoAuth, c.Dev = false, true })
	api := func(want int, method, path string, body any, as ...string) string {
		t.Helper()
		code, out := d.do(method, "/api/xbin"+path, body, as...)
		if code != want {
			t.Fatalf("%s %s = %d, want %d: %s", method, path, code, want, out)
		}
		return out
	}
	ana := d.addUser("ana", map[string]string{"shop/orders": "terminal", "shop/stock": "terminal", "shop/look": "read", "crm/leads": "terminal", "crm/mail": "terminal", "many/*": "terminal"})
	d.addUser("bob", map[string]string{"crm/leads": "write"})
	for _, to := range []string{"shop/orders", "shop/stock", "crm/mail", "crm/leads"} {
		api(200, "POST", "/owner", map[string]any{"tile": to, "to": "user:ana"})
	}
	api(200, "POST", "/grants", map[string]any{"from": "shop/orders", "target": "crm/mail", "role": "reader"})
	api(200, "POST", "/grants", map[string]any{"from": "crm/leads", "target": "shop/orders", "role": "reader"})

	type row struct {
		Tile, Name, Why            string
		Can, Calls, CalledBy, Near bool
		Others                     []string
		Trusted                    bool
	}
	var got struct {
		Tiles []row
		Last  []string
	}
	ask := func() time.Duration {
		at := time.Now()
		out := api(200, "GET", "/term/sessions/tiles?cwd=shop/orders", nil, ana)
		took := time.Since(at)
		got.Tiles, got.Last = nil, nil
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatal(err)
		}
		return took
	}
	ask()
	by := map[string]row{}
	for _, r := range got.Tiles {
		by[r.Tile] = r
	}
	if _, knows := by["crm/secret"]; knows {
		t.Error("it names a tile she may not know of")
	}
	if _, self := by["shop/orders"]; self {
		t.Error("it names the tile the session starts from")
	}
	want := map[string]row{
		"crm/leads":  {Tile: "crm/leads", Name: "Leads", Can: true, Calls: true, Others: []string{"bob"}},
		"crm/mail":   {Tile: "crm/mail", Name: "Mail", Can: true, CalledBy: true},
		"shop/stock": {Tile: "shop/stock", Name: "Stock", Can: true, Near: true},
		"shop/look":  {Tile: "shop/look", Name: "Look", Near: true, Why: "your account doesn't have terminal access to this tile"},
	}
	for path, w := range want {
		if !reflect.DeepEqual(by[path], w) {
			t.Errorf("%s: %+v\nwant %+v", path, by[path], w)
		}
	}
	var first []string
	for _, r := range got.Tiles[:4] {
		first = append(first, r.Tile)
	}
	if !reflect.DeepEqual(first, []string{"crm/leads", "crm/mail", "shop/look", "shop/stock"}) || len(got.Tiles) < 304 || len(got.Last) != 0 {
		t.Errorf("the order: %v… of %d, last %v", first, len(got.Tiles), got.Last)
	}
	var took []time.Duration
	for range 9 {
		took = append(took, ask())
	}
	slices.Sort(took)
	t.Logf("300 tiles: %v at the median, %v at most", took[4], took[8])

	tok := d.st.Auth.MintTerminal("shop/orders", "ana")
	defer d.st.Auth.RevokeTerminal(tok)
	api(403, "GET", "/term/sessions/tiles?cwd=shop/orders", nil, tok)
	api(403, "GET", "/term/sessions/tiles?cwd=shop/look", nil, ana)
	api(403, "GET", "/term/sessions/tiles?cwd=crm/secret", nil, ana)
}

// The watcher tells a session's tiles apart, up to the moment it is asked.
func TestWrittenTiles(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"apps/a", "apps/ab", "apps/c"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	w, err := watch.New(root, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	ask, stop := writtenTiles(w)([]string{"apps/a", "apps/ab"})
	defer stop()
	for _, c := range []struct {
		write string
		want  []string
	}{{"apps/ab/x", []string{"apps/ab"}}, {"apps/c/x", nil}, {"apps/a/x", []string{"apps/a"}}, {"", nil}} {
		if c.write != "" {
			if err := os.WriteFile(filepath.Join(root, c.write), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if got := ask(t.Context()); !reflect.DeepEqual(got, c.want) {
			t.Errorf("after %q: %v, want %v", c.write, got, c.want)
		}
	}
}
