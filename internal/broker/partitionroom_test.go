package broker

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/runner"
)

// covers PD-18 — what GET /partitions and POST /partitions/limits say of how
// many people's instances run at once: the number that was set, or, where
// memory decides, how many could now; a manager's number only while it is the
// lower of the two. The fields that older pages and bx read keep their place
// and stay a number of people; who is there now, and what they take, only
// those see who see the tile's totals.
func TestPartitionLimitsSayWhatThereIsRoomFor(t *testing.T) {
	b, st := orgFixture(t) // apps/email is org sales': carol is its admin, bob writes, alice reads
	room := runner.PartitionRoom{
		Tile: runner.PartitionRoomOf{Running: 3, Fits: 43, Takes: 75 << 20, Budget: 1 << 30},
		All:  runner.PartitionRoomOf{Running: 9, Fits: 70, Takes: 300 << 20, Budget: 2 << 30}, Each: 25 << 20,
	}
	b.SetPartitionRoom(func(string) runner.PartitionRoom { return room })
	get := func(p auth.Principal) map[string]any {
		t.Helper()
		w := call(t, b.apiPartitionsList, p, "GET", "/partitions?tile=apps/email", "", nil)
		var out struct{ Limits map[string]any }
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		return out.Limits
	}
	same := func(what string, got map[string]any, want string) {
		t.Helper()
		if s, _ := json.Marshal(got); string(s) != want {
			t.Errorf("%s:\n %s\nwant\n %s", what, s, want)
		}
	}
	root := auth.Principal{Owner: true, Via: "bearer"}
	carol, alice := principalFor(t, st, "carol"), principalFor(t, st, "alice")
	const open = `{"budgetBytes":1073741824,"byMemory":true,"eachBytes":26214400,"fits":43,"maxRunning":43,"partitionBytes":0,"running":3,"takesBytes":78643200}`
	same("an admin, nothing set", get(root), open)
	same("the tile's manager", get(carol), open)
	same("who only reads it", get(alice), `{"byMemory":true,"maxRunning":43,"partitionBytes":0}`)

	post := func(p auth.Principal, body string) (int, map[string]map[string]any, string) {
		t.Helper()
		w := call(t, b.apiPartitionLimits, p, "POST", "/partitions/limits", body, nil)
		out := map[string]map[string]any{}
		var raw map[string]json.RawMessage
		_ = json.Unmarshal(w.Body.Bytes(), &raw)
		for k, v := range raw {
			var m map[string]any
			if json.Unmarshal(v, &m) == nil {
				out[k] = m
			}
		}
		return w.Code, out, w.Body.String()
	}
	// a manager's number holds beside the memory: it raises nothing
	code, out, _ := post(carol, `{"tile":"apps/email","maxRunning":44}`)
	if code != 200 {
		t.Fatalf("a manager's number that is more than fits now: %d", code)
	}
	same("one that is more than fits now", out["limits"], `{"atMost":44,"budgetBytes":1073741824,"byMemory":true,"eachBytes":26214400,"fits":43,"maxRunning":43,"partitionBytes":0,"running":3,"takesBytes":78643200}`)
	if code, out, _ = post(carol, `{"tile":"apps/email","maxRunning":20}`); code != 200 {
		t.Fatalf("a manager lowers it: %d", code)
	}
	same("the answer to the manager", out["limits"], `{"atMost":20,"budgetBytes":1073741824,"byMemory":false,"eachBytes":26214400,"fits":43,"maxRunning":20,"partitionBytes":0,"running":3,"takesBytes":78643200}`)
	same("… of the workspace, whose people aren't theirs", out["workspace"], `{"byMemory":true,"maxRunning":70}`)
	same("… and what memory would allow", out["defaults"], `{"maxRunning":43,"workspaceMaxRunning":70}`)
	same("who only reads it", get(alice), `{"atMost":20,"byMemory":false,"maxRunning":20,"partitionBytes":0}`)
	// an admin's number may be more than there is memory for: it is theirs to know
	if code, out, _ = post(root, `{"maxRunning":500}`); code != 200 {
		t.Fatalf("the workspace's: %d", code)
	}
	same("the workspace's number", out["workspace"], `{"atMost":500,"budgetBytes":2147483648,"byMemory":false,"fits":70,"maxRunning":500,"running":9,"takesBytes":314572800}`)
	if code, out, _ = post(root, `{"tile":"apps/email","maxRunning":90}`); code != 200 {
		t.Fatalf("an admin's for the tile: %d", code)
	}
	same("an admin's with a manager's below it", out["limits"], `{"atMost":20,"budgetBytes":1073741824,"byMemory":false,"eachBytes":26214400,"fits":43,"maxRunning":20,"partitionBytes":0,"running":3,"takesBytes":78643200}`)
	if code, out, _ = post(carol, `{"tile":"apps/email","maxRunning":0}`); code != 200 {
		t.Fatalf("the manager clears hers: %d", code)
	}
	same("an admin's alone, past the memory", out["limits"], `{"atMost":90,"budgetBytes":1073741824,"byMemory":false,"eachBytes":26214400,"fits":43,"maxRunning":90,"partitionBytes":0,"running":3,"takesBytes":78643200}`)
	post(root, `{"tile":"apps/email","maxRunning":0}`)
	// no room at all: a page or bx of an earlier release reads 0 as "no cap"
	room.Tile.Running, room.Tile.Fits = 0, 0
	same("no room", get(alice), `{"byMemory":true,"maxRunning":1,"partitionBytes":0}`)
	post(carol, `{"tile":"apps/email","maxRunning":20}`)

	// without a runner nothing is known, and nothing is claimed
	b.SetPartitionRoom(nil)
	if _, _, body := post(root, `{"tile":"apps/email","maxRunning":0}`); !strings.Contains(body, `"workspace"`) {
		t.Errorf("%s", body)
	}
	if got := get(carol); got["maxRunning"] != 20.0 {
		t.Errorf("the manager's number: %v", got)
	}
	post(carol, `{"tile":"apps/email","maxRunning":0}`)
	same("no number and no runner", get(alice), `{"byMemory":false,"maxRunning":0,"partitionBytes":0}`)
}

// A person's instance has a volume for each file-backed resource of its scope
// that its tile uses; what everybody shares is the tile's, and a tile without
// such resources has none.
func TestPartitionVolumes(t *testing.T) {
	b := partFx(t).b
	nsFakeVolumes(t, b)
	for tile, want := range map[string]int{"apps/docs": 3} { // files, notes and box; not team, conf or the kv ones
		c, ok := b.Reg.Component(tile)
		if !ok {
			t.Fatalf("no %s", tile)
		}
		if n := b.PartitionVolumes(c, "main"); n != want {
			t.Errorf("%s: %d volumes for each person, want %d", tile, n, want)
		}
		v := *c
		v.Scope = ""
		if n := b.PartitionVolumes(&v, "main"); n != 0 {
			t.Errorf("without a scope: %d", n)
		}
	}
	b = testBroker(t)
	c, _ := b.Reg.Component("apps/calendar")
	if n := b.PartitionVolumes(c, "main"); n != 0 {
		t.Errorf("a tile without file-backed resources: %d volumes", n)
	}
}
