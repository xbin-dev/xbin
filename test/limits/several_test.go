//go:build linux && integration

package limits

// several_test.go — a member's session on several tiles (D441) and its
// memory, on a real sandbox in a delegated cgroup: the lists an admin reads
// say what it uses and of what, which is one tile's cap times its tiles; and
// when the kernel ends a process of it there, one alert names it with all of
// its tiles.

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/test/xbindtest"
)

func TestSeveralTilesMemoryOfWhat(t *testing.T) {
	const one = int64(128 << 20)
	a := xbindtest.Require(t)
	base := xbindCgroup(t)
	d := xbindtest.Start(t, a, xbindtest.Options{Cgroup: base, Auth: true, Env: []string{"XBIN_LIMIT_MEM=128M"}})
	tiles := []string{"apps/a", "apps/b", "apps/c"}
	level := map[string]string{}
	for _, tile := range tiles {
		d.WriteTile(t, tile, map[string]string{"index.html": "<h1>hi</h1>", "xbin.json": `{"runtime":"static"}`})
		level[tile] = "terminal"
	}
	d.AddUser(t, "tess", "pw-tess-6a2f01", "user", level)
	d.AddUser(t, "rob", "pw-rob-6a2f01", "user", map[string]string{"apps/a": "read"})
	person := func(id string) xbindtest.Header {
		return xbindtest.H("Authorization", "Bearer "+d.Login(t, id, "pw-"+id+"-6a2f01"))
	}
	alone, _ := openTerm(t, d, "apps/b", person("tess"))
	id, typed := openTerm(t, d, "apps/a&tiles=apps/b&tiles=apps/c", person("tess"))

	type row struct {
		ID     string   `json:"id"`
		Tiles  []string `json:"tiles"`
		MemMax int64    `json:"memMax"`
		Stats  *struct {
			Mem int64 `json:"mem"`
		} `json:"stats"`
	}
	find := func(rows []row, id string) row {
		for _, r := range rows {
			if r.ID == id {
				return r
			}
		}
		return row{}
	}
	xbindtest.Eventually(t, time.Minute, "its row with its use and its limit", func() (bool, string) {
		var out struct {
			Sandboxes []row `json:"sandboxes"`
		}
		raw := d.Must(t, http.MethodGet, "/api/xbin/sandboxes?tile=apps/b", nil, 200)
		raw.Decode(t, &out)
		r := find(out.Sandboxes, id)
		if r.Stats == nil || r.Stats.Mem == 0 {
			return false, raw.String()
		}
		if r.MemMax != 3*one || len(r.Tiles) != 3 {
			t.Errorf("GET /sandboxes: %+v, want %d of memory for three tiles", r, 3*one)
		}
		if o := find(out.Sandboxes, alone); o.ID == "" || o.MemMax != 0 || o.Tiles != nil { // (a session on one tile is listed as ever)
			t.Errorf("the session on one tile: %+v", o)
		}
		return true, ""
	})
	var rt struct {
		Stats struct {
			Tiles   []struct{ Path string } `json:"tiles"`
			Several []struct {
				ID     string `json:"id"`
				MemMax int64  `json:"memMax"`
				Cur    struct {
					Mem int64 `json:"mem"`
				} `json:"cur"`
			} `json:"several"`
		} `json:"stats"`
	}
	raw := d.Must(t, http.MethodGet, "/api/xbin/runtime", nil, 200)
	raw.Decode(t, &rt)
	if s := rt.Stats.Several; len(s) != 1 || s[0].ID != id || s[0].MemMax != 3*one || s[0].Cur.Mem == 0 || len(rt.Stats.Tiles) != 0 {
		t.Errorf("GET /runtime: %+v", rt.Stats)
	}

	// a process of it past that: the kernel ends it, and one alert says so
	typed("head -c 900M /dev/zero | tail -n 1 | wc -c\n")
	about := func(who ...xbindtest.Header) []string {
		var out struct {
			Alerts []struct{ Kind, Tile, Message string } `json:"alerts"`
		}
		d.Must(t, http.MethodGet, "/api/xbin/alerts", nil, 200, who...).Decode(t, &out)
		var got []string
		for _, al := range out.Alerts {
			if al.Kind == "oom" {
				got = append(got, al.Tile+": "+al.Message)
			}
		}
		return got
	}
	const all = "apps/a: a terminal of tess on apps/a, apps/b and apps/c hit its memory limit (was OOM-killed)"
	xbindtest.Eventually(t, 3*time.Minute, "the alert", func() (bool, string) { // (the monitor looks every 45 s)
		got := about()
		return len(got) > 0, strings.Join(got, "\n")
	})
	for who, c := range map[string]struct {
		as   []xbindtest.Header
		want string
	}{
		"an admin":                  {nil, all},
		"its person":                {[]xbindtest.Header{person("tess")}, all},
		"a reader of the first one": {[]xbindtest.Header{person("rob")}, strings.Replace(all, "apps/a, apps/b and apps/c", "apps/a and 2 more tiles", 1)},
	} {
		if got := about(c.as...); len(got) != 1 || got[0] != c.want {
			t.Errorf("%s reads %q, want one: %q", who, got, c.want)
		}
	}
}
