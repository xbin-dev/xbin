package broker

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/agentprefs"
	"github.com/xbin-dev/xbin/internal/users"
)

// What the agent sees of screens (D362): its person's own screens beside
// the shared ones, as a layout needs them — and a tile its conversation may
// not see appears nowhere in the answer, a count aside.
func TestAgentMapScreens(t *testing.T) {
	w := changeSetWorld(t)
	w.srv.AgentPrefs = agentprefs.New(w.root)
	w.putLayout(t, "alice", homeLayout)
	_, bob := w.session("bob")
	if code, out := w.do("PUT", "/screens/org", `{"org":"fin","name":"Support","mode":"tiled","tiles":[{"path":"apps/x","x":0,"y":0,"w":576,"h":384},{"path":"users/alice/mcp","x":576,"y":0,"w":576,"h":384}],
		"arrange":{"tiling":{"split":"row","ratio":0.5,"a":{"leaf":"apps/x"},"b":{"leaf":"users/alice/mcp"}}},"blocks":[{"id":"b","kind":"text","text":"users/alice/mcp is the secret one"}]}`, bob); code != 200 {
		t.Fatal(code, out)
	}
	if code, out := w.do("PUT", "/screens/default", `{"tiles":[{"path":"apps/pg","x":0,"y":0,"w":576,"h":384},{"path":"users/alice/mcp","x":576,"y":0,"w":576,"h":384}],"blocks":[{"id":"b","text":"users/alice/mcp"}],"mode":"tiled","arrange":{"tiling":{"split":"col","ratio":0.5,"a":{"leaf":"apps/pg"},"b":{"leaf":"users/alice/mcp"}}}}`, bob); code != 200 {
		t.Fatal(code, out)
	}
	o, _ := w.b.Users.Org("fin")
	o.Members = append(o.Members, struct2member("alice"))
	if _, err := w.b.Users.UpsertOrg(*o); err != nil {
		t.Fatal(err)
	}
	narrow := w.scoped(t, "alice", "apps/x", "apps/pg", "apps/pu")
	type row struct {
		Ref, For, Mode, Name string
		Tiles                []string
		Others               int
		Phone, CanEdit       bool
		Layout               json.RawMessage
	}
	read := func(cred string) ([]row, string) {
		c := narrow
		if cred == "all" {
			c = agentOf("alice")
		}
		code, body := w.do("GET", "/delegate/map", "", c)
		if code != 200 {
			t.Fatal(code, body)
		}
		var m struct {
			Screens []row `json:"screens"`
		}
		_ = json.Unmarshal([]byte(body), &m)
		return m.Screens, body
	}
	rows, body := read("narrow")
	if strings.Contains(body, "users/alice/mcp") {
		t.Fatalf("the map names a tile the conversation may not see: %s", body)
	}
	byRef := map[string]row{}
	for _, r := range rows {
		byRef[r.Ref] = r
	}
	home, phone, def := byRef["me/home"], byRef["me/m1"], byRef["default"]
	if home.For != "me" || home.Mode != "tiled" || home.Others != 1 || string(home.Layout) != `{"row":["apps/x","apps/pg"]}` || !home.CanEdit {
		t.Errorf("home %+v %s", home, home.Layout)
	}
	if !phone.Phone || phone.Mode != "mobile" || string(phone.Layout) != `[{"rows":2,"span":2,"tile":"apps/x"}]` {
		t.Errorf("phone %+v %s", phone, phone.Layout)
	}
	if def.For != "everyone" || def.Others != 1 || def.CanEdit || string(def.Layout) != `"apps/pg"` {
		t.Errorf("default %+v %s", def, def.Layout)
	}
	var org row
	for _, r := range rows {
		if r.For == "org:fin" {
			org = r
		}
	}
	if org.Name != "Support" || org.Others != 1 || string(org.Layout) != `"apps/x"` {
		t.Errorf("org %+v", org)
	}
	// its person switched it off: their own screens are left out, and the map says so
	_, alice := w.session("alice")
	if code, out := w.do("PUT", "/agent/prefs", `{"screens":false}`, alice); code != 200 || !strings.Contains(out, `"screens":false`) {
		t.Fatalf("switch off: %d %s", code, out)
	}
	if code, out := w.do("PUT", "/agent/prefs", `{"screens":true}`, agentOf("alice")); code < 400 {
		t.Errorf("the agent set its person's switch: %d %s", code, out)
	}
	if _, st := w.do("GET", "/delegate/state", "", agentOf("alice")); !strings.Contains(st, `"screens":false`) {
		t.Errorf("the agent's state while off: %s", st)
	}
	rows, body = read("all")
	for _, r := range rows {
		if r.For == "me" {
			t.Errorf("an own screen while off: %+v", r)
		}
	}
	if !strings.Contains(body, `"ownScreensOff":true`) || !strings.Contains(body, `"ref":"default"`) {
		t.Errorf("off: %s", body)
	}
	// GET /screens as the delegate reads it: the tree pruned, no text
	code, scr := w.do("GET", "/screens", "", narrow)
	if code != 200 || strings.Contains(scr, "users/alice/mcp") || strings.Contains(scr, "secret") || !strings.Contains(scr, `"leaf":"apps/x"`) {
		t.Errorf("GET /screens for the agent: %d %s", code, scr)
	}
	// …and the person's own read is as stored
	if _, own := w.do("GET", "/screens", "", alice); !strings.Contains(own, "users/alice/mcp is the secret one") {
		t.Errorf("the person's own GET /screens: %s", own)
	}
}

func struct2member(id string) users.Member { return users.Member{ID: id, Level: users.LevelRead} }
