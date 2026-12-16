package obs

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/users"
	"github.com/xbin-dev/xbin/internal/util"
)

func postChanged(o *Plane, p auth.Principal, body string) (int, string) {
	r := httptest.NewRequest("POST", "/tile-changed", strings.NewReader(body))
	r = r.WithContext(auth.WithPrincipal(r.Context(), p))
	w := httptest.NewRecorder()
	o.apiTileChanged(w, r)
	return w.Code, w.Body.String()
}

// nextEvent waits for the next tile-changed event on ch.
func nextEvent(t *testing.T, ch <-chan events.Event, within time.Duration) (events.Event, bool) {
	t.Helper()
	deadline := time.After(within)
	for {
		select {
		case e := <-ch:
			if e.Type == "tile-changed" {
				return e, true
			}
		case <-deadline:
			return events.Event{}, false
		}
	}
}

// covers D349 — who may say a tile's data changed: the tile's own
// principals only (a sealed component's backend alone); keys are checked;
// the event names the tile and the keys.
func TestTileChangedCallers(t *testing.T) {
	o := testPlane(t)
	ch, cancel := o.Hub.Subscribe(nil)
	defer cancel()
	for _, tc := range []struct {
		who  string
		p    auth.Principal
		body string
		want int
	}{
		{"a person", auth.Principal{UserID: "ana", User: &users.User{ID: "ana", Role: users.RoleUser}}, `{}`, 403},
		{"the owner token", auth.Principal{Owner: true}, `{}`, 403},
		{"a sealed component's page", auth.Principal{Component: "xbin/wsagent", Via: "frame"}, `{}`, 403},
		{"33 keys", auth.Principal{Component: "apps/calendar"}, `{"keys":[` + strings.Repeat(`"k",`, 32) + `"k"]}`, 400},
		{"a long key", auth.Principal{Component: "apps/calendar"}, `{"keys":["` + strings.Repeat("x", 129) + `"]}`, 400},
		{"a control character", auth.Principal{Component: "apps/calendar"}, `{"keys":["a\nb"]}`, 400},
		{"an empty key", auth.Principal{Component: "apps/calendar"}, `{"keys":[""]}`, 400},
		{"not JSON", auth.Principal{Component: "apps/calendar"}, `nope`, 400},
	} {
		if code, body := postChanged(o, tc.p, tc.body); code != tc.want {
			t.Errorf("%s: %d %s, want %d", tc.who, code, body, tc.want)
		}
	}
	if _, got := nextEvent(t, ch, 50*time.Millisecond); got {
		t.Fatal("a refused call published an event")
	}
	if code, body := postChanged(o, auth.Principal{Component: "apps/calendar", Via: "instance"}, `{"keys":["events","events"]}`); code != 200 || !strings.Contains(body, `"queued":false`) {
		t.Fatalf("the tile's backend: %d %s", code, body)
	}
	e, ok := nextEvent(t, ch, time.Second)
	if !ok || e.Component != "apps/calendar" || e.Partition != "" {
		t.Fatalf("event: %+v", e)
	}
	if j, _ := json.Marshal(e); string(j) != `{"type":"tile-changed","component":"apps/calendar","data":{"keys":["events"]}}` {
		t.Errorf("wire: %s", j)
	}
	if code, _ := postChanged(o, auth.Principal{Component: "xbin/wsagent", Via: "instance"}, `{}`); code != 200 {
		t.Errorf("a sealed component's backend: %d", code)
	}
}

// covers D349 — the event's audience is explicit: people who can read the
// tile and the tile's own principals of the same deployment; never another
// tile's; a non-primary deployment's for who may open it (write).
func TestTileChangedAudience(t *testing.T) {
	reader := auth.Principal{UserID: "ana", User: &users.User{ID: "ana", Role: users.RoleUser, Tiles: map[string]string{"apps/calendar": users.LevelRead}}}
	writer := auth.Principal{UserID: "wes", User: &users.User{ID: "wes", Role: users.RoleUser, Tiles: map[string]string{"apps/calendar": users.LevelWrite}}}
	stranger := auth.Principal{UserID: "eve", User: &users.User{ID: "eve", Role: users.RoleUser, Tiles: map[string]string{"apps/email": users.LevelRead}}}
	admin := auth.Principal{UserID: "ada", User: &users.User{ID: "ada", Role: users.RoleAdmin}}
	ownFrame := auth.Principal{Component: "apps/calendar", UserID: "ana", Via: "frame"}
	ownDevFrame := auth.Principal{Component: "apps/calendar", UserID: "wes", Via: "frame", Deployment: "dev"}
	otherFrame := auth.Principal{Component: "apps/email", UserID: "ana", Via: "frame"}
	primary := tileChanged{tile: "apps/calendar", dep: util.MainDeployment, primary: true}
	dev := tileChanged{tile: "apps/calendar", dep: "dev", Deployment: "dev"}
	for _, tc := range []struct {
		who  string
		p    auth.Principal
		c    tileChanged
		want bool
	}{
		{"a reader", reader, primary, true},
		{"a writer", writer, primary, true},
		{"an admin", admin, primary, true},
		{"someone who can't read it", stranger, primary, false},
		{"the tile's own frame", ownFrame, primary, true},
		{"the tile's dev frame, of main's change", ownDevFrame, primary, false},
		{"another tile's frame", otherFrame, primary, false},
		{"a reader, of dev's change", reader, dev, false},
		{"a writer, of dev's change", writer, dev, true},
		{"the tile's dev frame, of dev's change", ownDevFrame, dev, true},
		{"the tile's main frame, of dev's change", ownFrame, dev, false},
	} {
		if got := tc.c.VisibleTo(tc.p); got != tc.want {
			t.Errorf("%s: VisibleTo = %v, want %v", tc.who, got, tc.want)
		}
	}
}

// covers D349 — a person's partition's change carries the partition (the
// server's filter holds it to that person); a non-primary deployment's
// names the deployment.
func TestTileChangedRouting(t *testing.T) {
	o := testPlane(t)
	o.Primary = func(string) string { return util.MainDeployment }
	o.Addressed = func(p auth.Principal, tile string) (string, error) {
		if p.Deployment != "" {
			return p.Deployment, nil
		}
		return util.MainDeployment, nil
	}
	ch, cancel := o.Hub.Subscribe(nil)
	defer cancel()
	part := util.UserPartition("ana")
	if code, _ := postChanged(o, auth.Principal{Component: "apps/calendar", Via: "instance", Partition: part}, `{}`); code != 200 {
		t.Fatal(code)
	}
	if e, ok := nextEvent(t, ch, time.Second); !ok || e.Partition != string(part) {
		t.Errorf("a partition's change: %+v", e)
	}
	if code, _ := postChanged(o, auth.Principal{Component: "apps/email", Via: "instance", Deployment: "dev"}, `{"keys":["x"]}`); code != 200 {
		t.Fatal(code)
	}
	e, ok := nextEvent(t, ch, time.Second)
	if !ok {
		t.Fatal("no event")
	}
	if j, _ := json.Marshal(e); string(j) != `{"type":"tile-changed","component":"apps/email","data":{"keys":["x"],"deployment":"dev"}}` {
		t.Errorf("a deployment's change: %s", j)
	}
}

// covers D349 — one event a second per (tile, deployment, partition):
// calls inside the window are merged (keys united; no keys, or more than
// 32, is "anything") and published once when it ends — the last change is
// never dropped; another tile has its own window.
func TestTileChangedRate(t *testing.T) {
	o := testPlane(t)
	o.changed.window = 80 * time.Millisecond
	ch, cancel := o.Hub.Subscribe(nil)
	defer cancel()
	cal := auth.Principal{Component: "apps/calendar", Via: "instance"}
	post := func(p auth.Principal, body string) string {
		code, b := postChanged(o, p, body)
		if code != 200 {
			t.Fatalf("%d %s", code, b)
		}
		return b
	}
	if b := post(cal, `{"keys":["a"]}`); !strings.Contains(b, `"queued":false`) {
		t.Errorf("first call: %s", b)
	}
	if b := post(cal, `{"keys":["b"]}`); !strings.Contains(b, `"queued":true`) {
		t.Errorf("second call: %s", b)
	}
	post(cal, `{"keys":["c","b"]}`)
	if b := post(auth.Principal{Component: "apps/email", Via: "instance"}, `{"keys":["z"]}`); !strings.Contains(b, `"queued":false`) {
		t.Errorf("another tile's window: %s", b)
	}
	got := map[string][]string{}
	for i := 0; i < 3; i++ {
		e, ok := nextEvent(t, ch, time.Second)
		if !ok {
			t.Fatalf("only %d events: %v", i, got)
		}
		k := e.Data.(tileChanged).Keys
		got[e.Component] = append(got[e.Component], fmt.Sprint(k))
	}
	if strings.Join(got["apps/calendar"], " ") != "[a] [b c]" || strings.Join(got["apps/email"], " ") != "[z]" {
		t.Errorf("events: %v", got)
	}
	if _, more := nextEvent(t, ch, 200*time.Millisecond); more {
		t.Error("an extra event after the merged one")
	}
	// a call with no keys inside a window makes the merged event "anything"
	post(cal, `{"keys":["x"]}`)
	post(cal, `{"keys":["y"]}`)
	post(cal, `{}`)
	nextEvent(t, ch, time.Second)
	if e, ok := nextEvent(t, ch, time.Second); !ok || e.Data.(tileChanged).Keys != nil {
		t.Errorf("merged with an all-call: %+v", e)
	}
	// more than 32 distinct keys merged: anything
	keys := func(from int) string {
		var ks []string
		for i := from; i < from+20; i++ {
			ks = append(ks, fmt.Sprintf("%q", fmt.Sprint("k", i)))
		}
		return `{"keys":[` + strings.Join(ks, ",") + `]}`
	}
	post(cal, keys(0))
	post(cal, keys(20))
	if e, ok := nextEvent(t, ch, time.Second); ok && e.Data.(tileChanged).Keys != nil && len(e.Data.(tileChanged).Keys) > changedKeysMax {
		t.Errorf("more than %d keys in one event: %d", changedKeysMax, len(e.Data.(tileChanged).Keys))
	}
}
