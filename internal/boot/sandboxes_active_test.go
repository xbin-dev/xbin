package boot

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/xbin-dev/xbin/internal/sbx"
)

// The running sandboxes by class (D323): every row of GET /sandboxes names
// its class, and the counts GET /sandboxes and GET /runtime carry ("active":
// counted now, and the sampler's history) are the listing's, class by class.
func TestSandboxesActiveAndClass(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a workspace")
	}
	d := zsBoot(t, zsWorkspace(t))
	owner := "Bearer " + d.owner
	for _, e := range []sbx.Entry{
		{ID: "backend:apps~zs-0d38f4f5:g1", Kind: sbx.Backend, Tile: "apps/zs", Mode: sbx.Namespace, Gen: 1},
		{ID: "backend+dev:apps~zs-0d38f4f5:g2", Kind: sbx.Backend, Tile: "apps/zs", Deployment: "dev", Mode: sbx.Namespace, Gen: 2},
		{ID: "term-1", Kind: sbx.Terminal, Tile: "apps/zs", User: "alice", Mode: sbx.Namespace},
		{ID: "agent-1", Kind: sbx.Agent, Tile: "apps/zs", User: "alice", Label: "claude", Mode: sbx.Namespace},
		{ID: "tile:apps~zs-0d38f4f5:box", Kind: sbx.Tile, Tile: "apps/zs", Name: "box", Mode: sbx.Namespace},
	} {
		t.Cleanup(d.st.Sbx.Add(e))
	}
	type counts struct{ Apps, Terminals, Sub int }
	type active struct {
		IntervalSec float64 `json:"intervalSec"`
		Cur         counts  `json:"cur"`
		Series      []counts
	}
	code, body := d.do(t, "GET", "/api/xbin/sandboxes", owner)
	if code != http.StatusOK {
		t.Fatalf("GET /sandboxes: %d %s", code, body)
	}
	var a struct {
		Sandboxes []struct {
			ID    string `json:"id"`
			Kind  string `json:"kind"`
			Class string `json:"class"`
		} `json:"sandboxes"`
		Active *active `json:"active"`
	}
	if err := json.Unmarshal(body, &a); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"backend:apps~zs-0d38f4f5:g1": "apps", "backend+dev:apps~zs-0d38f4f5:g2": "apps",
		"term-1": "terminals", "agent-1": "terminals", "tile:apps~zs-0d38f4f5:box": "sub"}
	var listed counts
	for _, r := range a.Sandboxes {
		if w, ok := want[r.ID]; ok && r.Class != w {
			t.Errorf("%s (%s): class %q, want %q", r.ID, r.Kind, r.Class, w)
		}
		switch r.Class {
		case "apps":
			listed.Apps++
		case "terminals":
			listed.Terminals++
		case "sub":
			listed.Sub++
		default:
			t.Errorf("%s: no class (%q)", r.ID, r.Class)
		}
	}
	if a.Active == nil || a.Active.Cur != listed || a.Active.IntervalSec != 2 || len(a.Active.Series) == 0 {
		t.Fatalf("GET /sandboxes active %+v, the listing counts %+v", a.Active, listed)
	}
	code, body = d.do(t, "GET", "/api/xbin/runtime", owner)
	if code != http.StatusOK {
		t.Fatalf("GET /runtime: %d %s", code, body)
	}
	var rt struct {
		Stats struct {
			Active *active `json:"active"`
		} `json:"stats"`
	}
	if err := json.Unmarshal(body, &rt); err != nil {
		t.Fatal(err)
	}
	if rt.Stats.Active == nil || rt.Stats.Active.Cur != listed {
		t.Fatalf("GET /runtime stats.active %+v, the listing counts %+v", rt.Stats.Active, listed)
	}
}

// The day-long series starts as xbind serves, before anyone asks (D323):
// the first answer already carries its summary — a point, since the start —
// and ?long=1 adds the points on GET /runtime and GET /sandboxes alike.
func TestActiveHistoryFromStart(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a workspace")
	}
	d := zsBoot(t, zsWorkspace(t))
	owner := "Bearer " + d.owner
	type long struct {
		IntervalSec float64           `json:"intervalSec"`
		Since       int64             `json:"since"`
		Points      int               `json:"points"`
		Series      []json.RawMessage `json:"series"`
	}
	var rt struct {
		Stats struct {
			Active struct {
				Long *long `json:"long"`
			} `json:"active"`
		} `json:"stats"`
	}
	code, body := d.do(t, "GET", "/api/xbin/runtime", owner)
	if code != http.StatusOK || json.Unmarshal(body, &rt) != nil {
		t.Fatalf("GET /runtime: %d %s", code, body)
	}
	l := rt.Stats.Active.Long
	if l == nil || l.Points < 1 || l.Since == 0 || l.IntervalSec != 60 || l.Series != nil {
		t.Fatalf("the first /runtime answer: long %+v (want a point since the start, no points without long=1)", l)
	}
	code, body = d.do(t, "GET", "/api/xbin/runtime?long=1", owner)
	if code != http.StatusOK || json.Unmarshal(body, &rt) != nil || rt.Stats.Active.Long == nil || len(rt.Stats.Active.Long.Series) != rt.Stats.Active.Long.Points {
		t.Fatalf("GET /runtime?long=1: %d %s", code, body)
	}
	var sb struct {
		Active struct {
			Long *long `json:"long"`
		} `json:"active"`
	}
	code, body = d.do(t, "GET", "/api/xbin/sandboxes?long=1", owner)
	if code != http.StatusOK || json.Unmarshal(body, &sb) != nil || sb.Active.Long == nil || len(sb.Active.Long.Series) < 1 || sb.Active.Long.Since != l.Since {
		t.Fatalf("GET /sandboxes?long=1: %d %s", code, body)
	}
}
