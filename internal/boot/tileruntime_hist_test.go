package boot

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/registry"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/tilehist"
	"github.com/xbin-dev/xbin/internal/users"
)

// histReads is the two reads over a workspace of three tiles, apps/x
// called by apps/secret, apps/seen and people.
func histReads(t *testing.T) (tileRuntimeReads, *tilehist.Store) {
	t.Helper()
	root := t.TempDir()
	for _, p := range []string{"apps/x", "apps/secret", "apps/seen"} {
		dir := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "xbin.json"), []byte(`{"runtime":"go","title":"T `+p+`"}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	reg, err := registry.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	h := tilehist.New("", nil)
	h.Request("apps/x", "apps/secret", 200, time.Millisecond, 0)
	h.Request("apps/x", "apps/seen", 503, time.Millisecond, 0)
	h.Request("apps/x", tilehist.PeerPeople, 200, time.Millisecond, 0)
	h.Mark("apps/x", tilehist.KindWake, tilehist.CauseRequest, "apps/seen")
	return tileRuntimeReads{hist: h, reg: reg, running: func(string) bool { return true },
		limits: func(string) (int64, float64, int64) { return 512 << 20, 0, 64 }}, h
}

func person(id, role string, tiles map[string]string) auth.Principal {
	return auth.Principal{UserID: id, User: &users.User{ID: id, Role: role, Tiles: tiles}, Via: "session"}
}

func ask(rd tileRuntimeReads, p auth.Principal, path string) (int, string) {
	req := httptest.NewRequest("GET", "/api/xbin"+path, nil)
	req = req.WithContext(auth.WithPrincipal(req.Context(), p))
	rec := httptest.NewRecorder()
	if strings.HasPrefix(path, "/tiles/runtime/peers") {
		rd.peers(rec, req)
	} else {
		rd.history(rec, req)
	}
	return rec.Code, rec.Body.String()
}

// covers D384, D385 — who may read a tile's runtime: a workspace admin or a
// person with terminal level on the tile; never a reader, a tile's
// credential (backend, page, terminal), a delegate; an unknown tile is 404,
// a bad range 400.
func TestTileRuntimeWhoMayRead(t *testing.T) {
	rd, _ := histReads(t)
	admin := person("ada", users.RoleAdmin, nil)
	term := person("tom", users.RoleUser, map[string]string{"apps/x": users.LevelTerminal, "apps/seen": users.LevelRead})
	reader := person("rea", users.RoleUser, map[string]string{"apps/x": users.LevelRead})
	for _, c := range []struct {
		name string
		p    auth.Principal
		path string
		code int
	}{
		{"admin", admin, "/tiles/runtime?tile=apps/x&range=24h", 200},
		{"the root token", auth.Principal{Owner: true, Via: "bearer"}, "/tiles/runtime?tile=apps/x", 200},
		{"terminal level", term, "/tiles/runtime?tile=apps/x&range=30d", 200},
		{"terminal level, peers", term, "/tiles/runtime/peers?tile=apps/x&range=1h", 200},
		{"read level", reader, "/tiles/runtime?tile=apps/x", 403},
		{"read level, peers", reader, "/tiles/runtime/peers?tile=apps/x", 403},
		{"no level", person("nob", users.RoleUser, nil), "/tiles/runtime?tile=apps/x", 403},
		{"the tile's backend", auth.Principal{Component: "apps/x", Via: "instance"}, "/tiles/runtime?tile=apps/x", 403},
		{"an admin's page of the tile", auth.Principal{Component: "apps/x", UserID: "ada", User: admin.User, Via: "frame"}, "/tiles/runtime?tile=apps/x", 403},
		{"a terminal token", auth.Principal{Component: "apps/x", UserID: "tom", User: term.User, Via: "terminal"}, "/tiles/runtime/peers?tile=apps/x", 403},
		{"a delegate", auth.Principal{UserID: "ada", User: admin.User, Via: "delegate", Agent: "xbin/agent"}, "/tiles/runtime?tile=apps/x", 403},
		{"unknown tile", admin, "/tiles/runtime?tile=apps/nope", 404},
		{"unknown tile, peers", admin, "/tiles/runtime/peers?tile=apps/nope", 404},
		{"no tile", admin, "/tiles/runtime", 400},
		{"bad range", admin, "/tiles/runtime?tile=apps/x&range=7d", 400},
		{"bad range, peers", term, "/tiles/runtime/peers?tile=apps/x&range=1d", 400},
	} {
		if code, body := ask(rd, c.p, c.path); code != c.code {
			t.Errorf("%s: %s → %d %s, want %d", c.name, c.path, code, body, c.code)
		}
	}
	// a delegate never reaches the handler: the delegation cap refuses it
	for _, pat := range []string{"GET /tiles/runtime", "GET /tiles/runtime/peers"} {
		if got := server.DelegateClassOf(pat); got != server.DelegateRefused {
			t.Errorf("%s: delegate class %v, want refused", pat, got)
		}
	}
}

// covers D385 — a peer the caller can't read is named "" and hidden, with
// its numbers; one they can read keeps its path and title; people, agents
// and the rest are always named.
func TestTileRuntimePeersHideWhatTheCallerCantRead(t *testing.T) {
	rd, _ := histReads(t)
	term := person("tom", users.RoleUser, map[string]string{"apps/x": users.LevelTerminal, "apps/seen": users.LevelRead})
	code, body := ask(rd, term, "/tiles/runtime/peers?tile=apps/x")
	if code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	var got struct {
		Tile, Range string
		In, Out     []tilehist.PeerRow
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	rows := map[string]tilehist.PeerRow{}
	for _, r := range got.In {
		rows[r.Peer] = r
	}
	if h := rows[""]; !h.Hidden || h.Req != 1 || h.Name != "" {
		t.Fatalf("the hidden peer: %+v (%s)", h, body)
	}
	if s := rows["apps/seen"]; s.Hidden || s.Name != "T apps/seen" || s.Req != 1 || s.Err != 1 {
		t.Fatalf("a readable peer: %+v", s)
	}
	if p := rows[tilehist.PeerPeople]; p.Req != 1 || p.Hidden {
		t.Fatalf("people: %+v", p)
	}
	if len(got.In) != 3 || strings.Contains(body, "apps/secret") || got.Tile != "apps/x" || got.Range != "1h" || got.Out == nil {
		t.Fatalf("answer: %s", body)
	}
	// an admin reads every name
	if _, body := ask(rd, person("ada", users.RoleAdmin, nil), "/tiles/runtime/peers?tile=apps/x"); !strings.Contains(body, `"peer":"apps/secret","name":"T apps/secret"`) {
		t.Fatalf("admin: %s", body)
	}
}

// The history's answer carries the contract's fields.
func TestTileRuntimeHistoryShape(t *testing.T) {
	rd, _ := histReads(t)
	code, body := ask(rd, person("ada", users.RoleAdmin, nil), "/tiles/runtime?tile=apps/x&range=1h")
	if code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	var got map[string]json.RawMessage
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"tile", "range", "step", "t0", "n", "now", "since", "series", "marks", "limits", "state"} {
		if _, ok := got[k]; !ok {
			t.Fatalf("no %q in %s", k, body)
		}
	}
	var series map[string][]*float64
	if err := json.Unmarshal(got["series"], &series); err != nil || len(series) != 14 {
		t.Fatalf("series: %v %d", err, len(series))
	}
	for k, v := range series {
		if len(v) != 360 {
			t.Fatalf("%s: %d numbers", k, len(v))
		}
	}
	if string(got["limits"]) != `{"memBytes":536870912,"pids":64}` || !strings.Contains(string(got["state"]), `"running":true`) ||
		!strings.Contains(string(got["marks"]), `"kind":"wake","cause":"request","by":"apps/seen"`) {
		t.Fatalf("limits %s, state %s, marks %s", got["limits"], got["state"], got["marks"])
	}
}
