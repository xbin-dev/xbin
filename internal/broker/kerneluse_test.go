package broker

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/kerneluse"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// Who is told which tiles use what the next release refuses, and who ends
// that: the workspace's admins and the tile's managers, in their own session
// or the shell and console they drive. A reader, a tile's code and somebody
// viewing as a manager end nothing.
func TestKernelUse(t *testing.T) {
	fx := limitsFixture(t)
	ps := fx.principals()
	store := kerneluse.Open(filepath.Join(fx.b.Reg.Root, "data", "kernel-use.json"))
	fx.b.SetKernelUse(store, nil)
	store.Used("apps/email", sandbox.SurfaceIOURing, "fio")
	store.Used("apps/notes", sandbox.SurfaceUserNS, "firefox")
	store.Used("apps/gone", sandbox.SurfaceIOURing, "fio") // no such tile any more

	alerts := func(p auth.Principal) (got []string, dismiss string) {
		t.Helper()
		w := call(t, fx.b.apiAlerts, p, "GET", "/alerts", "", nil)
		var out struct{ Alerts []Alert }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("alerts: %d %s", w.Code, w.Body)
		}
		for _, a := range out.Alerts {
			if a.Kind != kerneluse.AlertKind {
				continue
			}
			got = append(got, a.Tile)
			dismiss = a.Dismiss
			if a.Level != "warn" || !strings.Contains(a.Message, a.Tile+" uses ") || !strings.Contains(a.Message, kerneluse.Docs) {
				t.Errorf("the alert: %+v", a)
			}
		}
		slices.Sort(got)
		return got, dismiss
	}
	listed := func(p auth.Principal) (got []string) {
		t.Helper()
		w := call(t, fx.b.apiKernelUse, p, "GET", "/kernel-use", "", nil)
		var out struct {
			Watched bool
			Uses    []struct{ Tile, Kind, Message string }
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || !out.Watched {
			t.Fatalf("the list: %d %s", w.Code, w.Body)
		}
		for _, u := range out.Uses {
			got = append(got, u.Tile)
			if u.Message == "" {
				t.Errorf("no words: %+v", u)
			}
		}
		slices.Sort(got)
		return got
	}
	both, email, notes := []string{"apps/email", "apps/notes"}, []string{"apps/email"}, []string{"apps/notes"}
	for who, c := range map[string]struct {
		told, list []string
		ends       bool // the alert says how it is dismissed
	}{
		"root":     {both, both, true},
		"root2":    {both, both, true},
		"consoleA": {both, both, true}, // the admin console, driven by an admin
		"shellA":   {both, both, true},
		"carol":    {email, email, true}, // the owning org's admin
		"shellC":   {email, email, true}, // … in the shell she drives
		"dave":     {notes, notes, true}, // the tile's owner
		"viewAs":   {email, email, false},
		"bob":      {nil, nil, false},   // a member of the org
		"alice":    {nil, nil, false},   // reads the tile
		"terminal": {nil, email, false}, // the tile's own: `bx doctor` in it
		"instance": {nil, email, false},
		"frame":    {nil, email, false},
		"agent":    {nil, notes, false},
	} {
		told, dismiss := alerts(ps[who])
		if !slices.Equal(told, c.told) || (dismiss != "") != c.ends {
			t.Errorf("%s is told of %v (dismiss %q), want %v (%v)", who, told, dismiss, c.told, c.ends)
		}
		if got := listed(ps[who]); !slices.Equal(got, c.list) {
			t.Errorf("%s: the list names %v, want %v", who, got, c.list)
		}
	}

	dismiss := func(p auth.Principal, q string) int {
		t.Helper()
		return call(t, fx.b.apiKernelUseDismiss, p, "POST", "/kernel-use/dismiss?"+q, "", nil).Code
	}
	const q = "tile=apps%2Femail&kind=io_uring"
	for _, who := range []string{"bob", "alice", "dave", "terminal", "instance", "frame", "agent", "viewAs", "consoleB", "wsTerm"} {
		if code := dismiss(ps[who], q); code != 403 {
			t.Errorf("%s ends the alert: %d", who, code)
		}
	}
	for bad, want := range map[string]int{"": 400, "tile=apps/email": 400, "tile=apps/email&kind=listener": 400, "tile=apps/email&kind=af_alg": 400, "tile=apps/email&kind=userns": 404, "tile=xbin/agent&kind=io_uring": 400} {
		if code := dismiss(ps["root"], bad); code != want {
			t.Errorf("dismiss?%s: %d, want %d", bad, code, want)
		}
	}
	_, route := alerts(ps["shellC"])
	if route != "/kernel-use/dismiss?tile=apps%2Femail&kind=io_uring" {
		t.Errorf("the alert is dismissed by %q", route)
	}
	if code := dismiss(ps["shellC"], q); code != 204 {
		t.Fatalf("the org's admin, in her shell: %d", code)
	}
	if told, _ := alerts(ps["root"]); !slices.Equal(told, notes) {
		t.Errorf("after it was dismissed an admin is told of %v", told)
	}
	if got := listed(ps["root"]); !slices.Equal(got, both) {
		t.Errorf("after it was dismissed the list names %v", got)
	}

	// where nobody is watched, an empty list doesn't say "nobody"
	fx.b.SetKernelUse(store, func() error { return errors.New("no sandboxes here") })
	if w := call(t, fx.b.apiKernelUse, ps["bob"], "GET", "/kernel-use", "", nil); !strings.Contains(w.Body.String(), `"watched":false`) || !strings.Contains(w.Body.String(), "no sandboxes here") {
		t.Errorf("unwatched: %s", w.Body)
	}
}

// A workspace without a store (a broker of the tests) answers, and has no
// alert.
func TestKernelUseWithoutAStore(t *testing.T) {
	fx := limitsFixture(t)
	if w := call(t, fx.b.apiKernelUse, fx.principals()["root"], "GET", "/kernel-use", "", nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"uses":[]`) {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	if a := fx.b.kernelUseAlerts(fx.principals()["root"]); len(a) != 0 {
		t.Errorf("alerts: %+v", a)
	}
}
