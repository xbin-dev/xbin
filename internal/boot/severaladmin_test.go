package boot

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/sbx"
	"github.com/xbin-dev/xbin/internal/users"
	"github.com/xbin-dev/xbin/internal/vm"
)

// A session on several tiles where the workspace lists what runs (D441): GET
// /sandboxes has it once, with the owners of all its tiles, and by each of
// them; it is counted once; GET /runtime has its use beside the tiles', never
// among them; a tile's Runtime names it to its person and to an admin and
// counts it for anyone else; its VM is booked to no tile.
func TestSeveralTilesInTheAdminsLists(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a workspace")
	}
	d := zsBoot(t, zsWorkspace(t))
	owner := "Bearer " + d.owner
	tiles := []string{"apps/zs", "apps/zsnode"}
	level := map[string]string{"apps/zs": users.LevelTerminal, "apps/zsnode": users.LevelTerminal}
	for _, u := range []users.User{{ID: "bob", Role: users.RoleUser, Tiles: level}, {ID: "carol", Role: users.RoleUser, Tiles: level}} {
		if _, err := d.st.Users.Upsert(u, "password1"); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.st.Users.SetOwner("apps/zsnode", "user:carol"); err != nil {
		t.Fatal(err)
	}
	cookie := func(id string) string {
		return "Cookie: " + auth.CookieName + "=" + d.st.Auth.NewSession(id, "127.0.0.1")
	}
	pid := startSleeper(t)
	t.Cleanup(d.st.Sbx.Add(sbx.Entry{ID: "one", Kind: sbx.Terminal, Tile: "apps/zs", User: "bob", Mode: sbx.Host, PID: startSleeper(t)}))
	t.Cleanup(d.st.Sbx.Add(sbx.Entry{ID: "m", Kind: sbx.Agent, Tile: "apps/zs", Tiles: tiles, User: "bob", Label: "claude", Mode: sbx.Host, PID: pid}))
	get := func(path, cred string, into any) string {
		t.Helper()
		code, body := d.do(t, "GET", "/api/xbin"+path, cred)
		if code != http.StatusOK || json.Unmarshal(body, into) != nil {
			t.Fatalf("GET %s: %d %s", path, code, body)
		}
		return string(body)
	}

	type list struct {
		Sandboxes []struct {
			ID     string   `json:"id"`
			Tiles  []string `json:"tiles"`
			Owners []string `json:"owners"`
		} `json:"sandboxes"`
		Active struct {
			Cur struct{ Apps, Terminals, Sub int }
		} `json:"active"`
	}
	var all list
	get("/sandboxes", owner, &all)
	if len(all.Sandboxes) != 2 || all.Active.Cur.Terminals != 2 {
		t.Errorf("%d sandboxes, %d counted, want each once", len(all.Sandboxes), all.Active.Cur.Terminals)
	}
	for _, q := range tiles {
		var one list
		body := get("/sandboxes?tile="+q, owner, &one)
		i := slices.IndexFunc(one.Sandboxes, func(r struct {
			ID     string   `json:"id"`
			Tiles  []string `json:"tiles"`
			Owners []string `json:"owners"`
		}) bool {
			return r.ID == "m"
		})
		if i < 0 {
			t.Fatalf("?tile=%s: %s", q, body)
		}
		if r := one.Sandboxes[i]; !slices.Equal(r.Tiles, tiles) || !slices.Equal(r.Owners, []string{"workspace", "user:carol"}) {
			t.Errorf("?tile=%s: %+v", q, r)
		}
	}

	var rt struct {
		Stats struct {
			Tiles   []struct{ Path string } `json:"tiles"`
			Several []struct {
				ID     string            `json:"id"`
				User   string            `json:"user"`
				Label  string            `json:"label"`
				Tiles  []string          `json:"tiles"`
				Series []json.RawMessage `json:"series"`
			} `json:"several"`
		} `json:"stats"`
	}
	body := get("/runtime", owner, &rt)
	if s := rt.Stats.Several; len(s) != 1 || s[0].ID != "m" || s[0].User != "bob" || s[0].Label != "claude" || !slices.Equal(s[0].Tiles, tiles) || len(s[0].Series) == 0 {
		t.Errorf("/runtime's stats.several: %+v of %s", s, body)
	}
	if len(rt.Stats.Tiles) != 0 {
		t.Errorf("/runtime's stats.tiles has %+v, and no backend runs", rt.Stats.Tiles)
	}

	type procs struct {
		Sandboxes []struct {
			ID    string            `json:"id"`
			Tiles []string          `json:"tiles"`
			Procs []json.RawMessage `json:"procs"`
		} `json:"sandboxes"`
		Others struct{ Sandboxes int } `json:"others"`
	}
	for who, cred := range map[string]string{"its person": cookie("bob"), "an admin": owner, "another person": cookie("carol")} {
		var a procs
		body := get("/tiles/runtime/procs?tile=apps/zsnode", cred, &a) // (one of its others)
		if who == "another person" {
			if len(a.Sandboxes) != 0 || a.Others.Sandboxes != 1 || strings.Contains(body, "apps/zs\"") {
				t.Errorf("%s: %s", who, body)
			}
			continue
		}
		if len(a.Sandboxes) != 1 || a.Sandboxes[0].ID != "m" || !slices.Equal(a.Sandboxes[0].Tiles, tiles) || len(a.Sandboxes[0].Procs) != 0 {
			t.Errorf("%s: %s", who, body)
		}
	}

	d.st.VM = &vm.Manager{Root: d.ws}
	if u := d.st.sandboxesView(sandboxScope{all: true})["health"].(map[string]any)["vm"].(vmView); u.Several != nil {
		t.Errorf("no VM on several tiles, and it says %+v", u.Several)
	}
	release, err := d.st.VM.Reserve(vm.Several, 512)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if u := d.st.sandboxesView(sandboxScope{all: true})["health"].(map[string]any)["vm"].(vmView); u.Several == nil || *u.Several != (vm.Usage{VMs: 1, MemMiB: 512}) || len(u.UsedBy) != 0 {
		t.Errorf("a VM on several tiles: %+v, by tile %+v", u.Several, u.UsedBy)
	}
}

// The alert of a session on several tiles at its memory limit: one, whichever
// of its tiles is asked about, with the tiles named for whoever may know them.
func TestSeveralTilesLimitAlert(t *testing.T) {
	reg := sbx.New()
	reg.Add(sbx.Entry{ID: "m", Kind: sbx.Agent, Tile: "apps/a", Tiles: []string{"apps/a", "apps/b", "apps/c"}, User: "bob", Leaf: "term-m"})
	reg.Add(sbx.Entry{ID: "one", Kind: sbx.Agent, Tile: "apps/b", User: "bob", Leaf: "term-one"})
	mem := int64(1)
	at := func(e sbx.Entry) (int64, int64, bool) { return mem, 0, true }
	lastMem, lastPids := map[string]int64{}, map[string]int64{}
	as := sessionLimitAlerts(at, reg, lastMem, lastPids)
	if len(as) != 2 {
		t.Fatalf("%d alerts, want one a session: %+v", len(as), as)
	}
	m, one := as[0], as[1]
	if m.Tile != "apps/a" || m.Message != "an agent session of bob on apps/a and 2 more tiles hit its memory limit (was OOM-killed)" ||
		m.Several == nil || m.Several.Message != "an agent session of bob on apps/a, apps/b and apps/c hit its memory limit (was OOM-killed)" || len(m.Several.Tiles) != 3 {
		t.Errorf("on several: %+v %+v", m, m.Several)
	}
	if one.Several != nil || one.Message != "an agent session of bob on apps/b hit its memory limit (was OOM-killed)" {
		t.Errorf("on one tile: %+v", one)
	}
	if again := sessionLimitAlerts(at, reg, lastMem, lastPids); len(again) != 0 {
		t.Errorf("told again without another kill: %+v", again)
	}
	many := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"}
	if got := tilesNamed(many); got != "a, b, c, d, e, f, g, h and 2 more" {
		t.Errorf("ten tiles: %q", got)
	}
}
