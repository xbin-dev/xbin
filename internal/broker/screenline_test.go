package broker

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agentprefs"
	"github.com/xbin-dev/xbin/internal/delegation"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/prefsfile"
	sl "github.com/xbin-dev/xbin/internal/screenlayout"
	"github.com/xbin-dev/xbin/internal/users"
)

// knowsScreens is an approve's knows from a client that draws screen lines.
const knowsScreens = `"knows":["screen.new","screen.layout","screen.set","notes"]`

// homeLayout is alice's layout: a Tiled Home of three tiles, a phone screen.
const homeLayout = `{"screens":[
	{"id":"home","name":"Home","mode":"tiled","tiles":[{"path":"apps/x","x":0,"y":0,"w":576,"h":384},{"path":"apps/pg","x":576,"y":0,"w":576,"h":384},{"path":"users/alice/mcp","x":0,"y":384,"w":576,"h":384}],
	 "arrange":{"tiling":{"split":"row","ratio":0.5,"a":{"leaf":"apps/x"},"b":{"split":"col","ratio":0.5,"a":{"leaf":"apps/pg"},"b":{"leaf":"users/alice/mcp"}}}}},
	{"id":"m1","name":"On call","mode":"mobile","parked":true,"tiles":[{"path":"apps/x","x":0,"y":0,"w":576,"h":384,"mobile":{"i":0,"span":2,"rows":2}}],"arrange":{"mobile":{"v":1}}}],
	"active":"home","tabOrder":["home"],"recent":[]}`

func (w *csWorld) putLayout(t *testing.T, user, layout string) {
	t.Helper()
	_, cred := w.session(user)
	if code, body := w.do("PUT", "/prefs/layout", layout, cred); code != 200 {
		t.Fatalf("layout: %d %s", code, body)
	}
}

func (w *csWorld) layoutOf(t *testing.T, user string) sl.Layout {
	t.Helper()
	m, err := prefsfile.Read(prefsfile.Path(w.root, user, prefsfile.Root))
	if err != nil {
		t.Fatal(err)
	}
	l, err := sl.ParseLayout(m["layout"])
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func screenPlan(t *testing.T, w *csWorld, user string, cred func(*http.Request), items string) (int, string) {
	t.Helper()
	return w.do("POST", "/delegate/plans", `{"title":"screens","items":`+items+`}`, cred)
}

// A line on the person's own screens: personal, unwarned, applied by xbind
// into their own layout — filed where the shell files a new screen, active
// untouched, every client told with no writer id.
func TestScreenOwnLinesAppliedByXbind(t *testing.T) {
	w := changeSetWorld(t)
	w.putLayout(t, "alice", homeLayout)
	_, alice := w.session("alice")
	cs := w.planAs(t, "alice", agentOf("alice"), `[
		{"kind":"screen.new","args":{"name":"Sales","layout":{"row":[{"tile":"apps/x","size":2},"apps/pu"]}}},
		{"kind":"screen.new","args":{"name":"Pager","phone":true,"layout":["apps/pg",{"tile":"apps/x","span":4,"rows":"auto"}]}},
		{"kind":"screen.set","args":{"screen":"me/home","name":"Start","icon":"🚦"}}]`)
	if got := flags(cs); got != "[] [] []" {
		t.Fatalf("flags %s: %+v", got, cs.Items)
	}
	for i, want := range []string{"Add the screen “Sales” to your screens: Tiled, 2 tiles", "Add the phone screen “Pager” to your screens: 2 cards",
		"Rename your screen “Home” to “Start”; give it the emoji 🚦"} {
		if cs.Items[i].Line != want {
			t.Errorf("line %d: %q", i+1, cs.Items[i].Line)
		}
	}
	if cs.Items[0].AfterText != "Side by side:\n  apps/x (size 2)\n  apps/pu" || cs.Items[0].UndoByHand == "" || cs.Items[2].Inverse == nil {
		t.Errorf("%+v", cs.Items[0])
	}
	ch, cancel := w.b.Hub.Subscribe(func(e events.Event) bool { return e.Type == "prefs" })
	defer cancel()
	done := w.approve(t, cs.ID, `{"items":[1,2,3],`+knowsScreens+`}`, alice)
	if results(done) != "applied,applied,applied" {
		t.Fatalf("%s %+v", results(done), done.Items)
	}
	select {
	case e := <-ch:
		if bts, _ := json.Marshal(e); !strings.Contains(string(bts), `"data":{"key":"layout"}`) {
			t.Errorf("event %s", bts)
		}
	case <-time.After(time.Second):
		t.Error("no prefs event")
	}
	l := w.layoutOf(t, "alice")
	var ids, names []string
	for _, s := range l.Screens() {
		ids, names = append(ids, s.ID()), append(names, s.Name())
	}
	if fmt.Sprint(names) != "[Start Sales On call Pager]" || l.Active() != "home" {
		t.Fatalf("screens %v active %s", names, l.Active())
	}
	var out struct{ Screen string }
	_ = json.Unmarshal(done.Items[0].Out, &out)
	if out.Screen != "me/"+ids[1] {
		t.Errorf("out %s, ids %v", done.Items[0].Out, ids)
	}
	sales, _ := l.Screen(ids[1])
	if sales.Mode() != "tiled" || fmt.Sprint(sales.Paths()) != "[apps/x apps/pu]" {
		t.Errorf("sales %s", mustJSON(sales))
	}
	// bob's layout is never touched by alice's lines
	if m, _ := prefsfile.Read(prefsfile.Path(w.root, "bob", prefsfile.Root)); len(m["layout"]) != 0 {
		t.Errorf("bob's bucket: %s", m["layout"])
	}
	// the undo: screen.set back; the new screens by hand
	code, body := w.do("POST", "/delegate/changesets/"+cs.ID+"/undo", "", alice)
	if code != 200 || !strings.Contains(body, `"kind":"screen.set"`) || !strings.Contains(body, "close the screen “Sales”") {
		t.Fatalf("undo: %d %s", code, body)
	}
}

// Tiles the conversation may not see stay where they are and are never
// named to it: not in the line, the before and after, the outline, a dry
// run, a refusal or an inverse; naming one is refused in the scope's words.
func TestScreenLinesKeepWhatTheConversationMayNotSee(t *testing.T) {
	w := changeSetWorld(t)
	w.putLayout(t, "alice", homeLayout)
	_, alice := w.session("alice")
	narrow := w.scoped(t, "alice", "apps/x", "apps/pg", "apps/pu")
	items := `[{"kind":"screen.layout","args":{"screen":"me/home","layout":{"col":["apps/pg","apps/pu","apps/x"]}}}]`
	code, dry := w.do("POST", "/delegate/plans", `{"title":"t","dryRun":true,"items":`+items+`}`, narrow)
	if code != 200 || strings.Contains(dry, "users/alice/mcp") || !strings.Contains(dry, "1 more tile your agent can't see") {
		t.Fatalf("dry run: %d %s", code, dry)
	}
	code, body := screenPlan(t, w, "alice", narrow, items)
	if code != 200 || strings.Contains(body, "users/alice/mcp") {
		t.Fatalf("proposal: %d %s", code, body)
	}
	var cs delegation.ChangeSet
	_ = json.Unmarshal([]byte(body), &cs)
	stored := w.set(t, "alice", cs.ID)
	if bts, _ := json.Marshal(stored); strings.Contains(string(bts), "users/alice/mcp") || stored.Items[0].Inverse != nil || stored.Items[0].UndoByHand == "" {
		t.Fatalf("the person's own copy names it, or it has an inverse: %s", bts)
	}
	if stored.Items[0].Line != "Arrange your screen “Home”: adds apps/pu" {
		t.Errorf("line %q", stored.Items[0].Line)
	}
	done := w.approve(t, cs.ID, `{"items":[1],`+knowsScreens+`}`, alice)
	if results(done) != "applied" {
		t.Fatalf("%s %+v", results(done), done.Items)
	}
	home, _ := w.layoutOf(t, "alice").Screen("home")
	if fmt.Sprint(sl.Leaves(home.Tiling())) != "[apps/pg apps/pu apps/x users/alice/mcp]" {
		t.Errorf("the hidden tile kept beside: %s", mustJSON(home.Tiling()))
	}
	// naming it: refused with the scope's words, and nothing of it said
	named := w.planAs(t, "alice", narrow, `[{"kind":"screen.layout","args":{"screen":"me/home","layout":["users/alice/mcp","apps/x"]}}]`)
	if !strings.Contains(named.Items[0].Blocked, "hidden by you") || named.Items[0].Line != "Arrange the screen me/home" {
		t.Errorf("%+v", named.Items[0])
	}
	// an unknown tile and one named twice: no plan
	for _, bad := range []string{`["apps/none"]`, `["apps/x","apps/x"]`, `{"row":[]}`} {
		if code, body := screenPlan(t, w, "alice", narrow, `[{"kind":"screen.layout","args":{"screen":"me/home","layout":`+bad+`}}]`); code != 400 {
			t.Errorf("%s: %d %s", bad, code, body)
		}
	}
}

// "Let my agent see and arrange my screens" off: a line on the person's
// own screens is refused at proposal in words the agent passes on; a
// shared screen is not theirs to hide.
func TestScreenLinesFollowThePersonsSwitch(t *testing.T) {
	w := changeSetWorld(t)
	w.srv.AgentPrefs = agentprefs.New(w.root)
	w.putLayout(t, "alice", homeLayout)
	if _, err := w.srv.AgentPrefs.Update("alice", []byte(`{"screens":false}`)); err != nil {
		t.Fatal(err)
	}
	code, body := screenPlan(t, w, "alice", agentOf("alice"), `[{"kind":"screen.new","args":{"name":"S","layout":["apps/x"]}}]`)
	if code != 400 || !strings.Contains(body, "Let my agent see and arrange my screens") {
		t.Fatalf("%d %s", code, body)
	}
	if code, body := screenPlan(t, w, "alice", agentOf("alice"), `[{"kind":"screen.new","args":{"name":"S","for":"everyone","layout":["apps/x"]}}]`); code != 200 {
		t.Fatalf("the default: %d %s", code, body)
	}
}

// An org's screen follows PUT /screens/org's own rights, line by line, for
// a member, an editor, an org admin, a workspace admin and an outsider.
func TestScreenOrgLinesFollowTheRoute(t *testing.T) {
	w := changeSetWorld(t)
	_, bob := w.session("bob")
	code, out := w.do("PUT", "/screens/org", `{"org":"fin","name":"Support","edit":"write","mode":"tiled","tiles":[{"path":"apps/x","x":0,"y":0,"w":576,"h":384}]}`, bob)
	if code != 200 {
		t.Fatal(code, out)
	}
	var made struct{ ID string }
	_ = json.Unmarshal([]byte(out), &made)
	ref := "org/fin/" + made.ID
	layout := `{"kind":"screen.layout","args":{"screen":"` + ref + `","layout":{"row":["apps/x","apps/pg"]}}}`
	rename := `{"kind":"screen.set","args":{"screen":"` + ref + `","name":"Help"}}`
	create := `{"kind":"screen.new","args":{"name":"New","for":"org:fin","layout":["apps/x"]}}`
	member := func(level string, admin bool) {
		o, _ := w.b.Users.Org("fin")
		o.Members = []users.Member{{ID: "carol", Level: users.LevelRead}}
		if level != "" {
			o.Members = append(o.Members, users.Member{ID: "alice", Level: level, Admin: admin})
		}
		if _, err := w.b.Users.UpsertOrg(*o); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		who, level string
		admin      bool
		want       string // flags of layout, rename, create
	}{
		{"alice", users.LevelRead, false, "AN[] AN[] AN[]"}, // (needsAdmin: xbind's line only)
		{"alice", users.LevelWrite, false, "W[] AN[] AN[]"},
		{"alice", users.LevelRead, true, "W[] W[] W[]"},
		{"bob", "", false, "AW[] AW[] AW[]"},
	} {
		member(c.level, c.admin)
		cs := w.planAs(t, c.who, agentOf(c.who), "["+layout+","+rename+","+create+"]")
		if got := flags(cs); got != c.want {
			t.Errorf("%s %s admin %v: %s, want %s", c.who, c.level, c.admin, got, c.want)
		}
		if !cs.Items[0].NeedsAdmin && !strings.HasPrefix(cs.Items[0].Warnings[0], "SHARED: everyone in Finance") {
			t.Errorf("%v", cs.Items[0].Warnings)
		}
	}
	// an outsider sees no such screen: no plan
	member("", false)
	if code, body := screenPlan(t, w, "alice", agentOf("alice"), "["+layout+"]"); code != 400 || !strings.Contains(body, "no screen "+ref+" that you can see") {
		t.Errorf("an outsider: %d %s", code, body)
	}
	// an editor's line is applied through the route; one the screen moved under is stale
	member(users.LevelWrite, false)
	_, alice := w.session("alice")
	cs := w.planAs(t, "alice", agentOf("alice"), "["+layout+"]")
	stale := w.planAs(t, "alice", agentOf("alice"), `[{"kind":"screen.layout","args":{"screen":"`+ref+`","layout":{"col":["apps/pg","apps/x"]}}}]`)
	done := w.approve(t, cs.ID, `{"items":[1],`+knowsScreens+`}`, alice)
	if results(done) != "applied" || string(done.Items[0].Out) != `{"screen":"`+ref+`"}` {
		t.Fatalf("%s %+v", results(done), done.Items)
	}
	doc, _ := w.b.screensRead()
	if doc.Org[0].Rev != 2 || !strings.Contains(string(mustJSON(doc.Org[0].Arrange)), `"leaf":"apps/pg"`) {
		t.Errorf("the route wrote %+v", doc.Org[0])
	}
	again := w.approve(t, stale.ID, `{"items":[1],`+knowsScreens+`}`, alice)
	if results(again) != "stale" || !strings.Contains(again.Items[0].Error, "propose it again") {
		t.Errorf("stale: %s %q", results(again), again.Items[0].Error)
	}
}

// A later line may name a tile an earlier tile.create line makes: described
// as made, applied once it is.
func TestScreenLinesNamePlannedTiles(t *testing.T) {
	w := changeSetWorld(t)
	planTemplates(t, w)
	w.putLayout(t, "alice", homeLayout)
	_, alice := w.session("alice")
	cs := w.planAs(t, "alice", agentOf("alice"), `[
		{"kind":"tile.create","args":{"template":"tool","path":"apps/alice-tool"}},
		{"kind":"screen.layout","args":{"screen":"me/home","layout":{"row":["apps/x","apps/alice-tool","apps/pg","users/alice/mcp"]}}}]`)
	if got := flags(cs); got != "[] D[1]" {
		t.Fatalf("flags %s: %+v", got, cs.Items)
	}
	done := w.approve(t, cs.ID, `{"items":[1,2],`+knowsScreens+`}`, alice)
	if results(done)[:15] != "applied,applied" {
		t.Fatalf("%s %+v", results(done), done.Items)
	}
	home, _ := w.layoutOf(t, "alice").Screen("home")
	if fmt.Sprint(home.Paths()) != "[apps/x apps/pg users/alice/mcp apps/alice-tool]" {
		t.Errorf("home %v", home.Paths())
	}
}

// The workspace default is a workspace admin's line, warned.
func TestScreenDefaultIsAnAdminsLine(t *testing.T) {
	w := changeSetWorld(t)
	_, bob := w.session("bob")
	if code, _ := w.do("PUT", "/delegate/state", `{"adminChanges":true}`, bob); code != 200 {
		t.Fatal("opt in")
	}
	cs := w.planAs(t, "bob", agentOf("bob"), `[{"kind":"screen.new","args":{"name":"x","for":"everyone","mode":"doc","layout":["apps/x","apps/pg"]}}]`)
	if flags(cs) != "AWn[]" || cs.Items[0].Line != "Set up the workspace default screen: Document, 2 tiles" {
		t.Fatalf("%s %+v", flags(cs), cs.Items[0])
	}
	done := w.approve(t, cs.ID, `{"items":[1],"password":"password1",`+knowsScreens+`}`, bob)
	if results(done) != "applied" {
		t.Fatalf("%s %+v", results(done), done.Items)
	}
	doc, _ := w.b.screensRead()
	if def := string(mustJSON(doc.Default)); !strings.Contains(def, `"mode":"doc"`) || !strings.Contains(def, `"apps/pg"`) {
		t.Errorf("default %s", doc.Default)
	}
	if code, body := screenPlan(t, w, "bob", agentOf("bob"), `[{"kind":"screen.new","args":{"name":"x","for":"everyone","layout":[]}}]`); code != 400 || !strings.Contains(body, "exists") {
		t.Errorf("a second default: %d %s", code, body)
	}
}

// Looking at a screen is no change of it: whether it is among the tabs
// (parked; the shell writes it, false, on a screen opened from the sidebar
// or shown after an Apply) and which of its windows is in front (z; a click
// in one) leave a line on that screen as it was proposed, and the line
// leaves them as the person has them. A tile moved is a change.
func TestScreenLineOutlivesTheScreenBeingLookedAt(t *testing.T) {
	parked := func(v string) string {
		return strings.Replace(homeLayout, `"name":"Home",`, `"name":"Home","parked":`+v+`,`, 1)
	}
	window := func(x, z int) string {
		return strings.Replace(homeLayout, `"path":"users/alice/mcp",`, fmt.Sprintf(`"path":"users/alice/mcp","float":{"x":%d,"y":40,"w":480,"h":320,"z":%d},`, x, z), 1)
	}
	for _, c := range []struct {
		name, before, now, want string
		parked                  bool
	}{
		{"opened for the first time", homeLayout, parked("false"), "applied", false}, // it had no such field until then
		{"opened again", parked("true"), parked("false"), "applied", false},
		{"closed", parked("false"), parked("true"), "applied", true},
		{"a window brought to the front", window(40, 101), window(40, 103), "applied", false},
		{"a window moved", window(40, 101), window(90, 101), "stale", false},
		{"its tiles moved", homeLayout, strings.Replace(homeLayout, `"ratio":0.5,"a":{"leaf":"apps/x"}`, `"ratio":0.7,"a":{"leaf":"apps/x"}`, 1), "stale", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := changeSetWorld(t)
			_, alice := w.session("alice")
			w.putLayout(t, "alice", c.before)
			cs := w.planAs(t, "alice", agentOf("alice"), `[{"kind":"screen.layout","args":{"screen":"me/home","layout":{"col":["apps/pg","apps/x"]}}}]`)
			w.putLayout(t, "alice", c.now)
			was, _ := w.layoutOf(t, "alice").Screen("home")
			done := w.approve(t, cs.ID, `{"items":[1],`+knowsScreens+`}`, alice)
			home, _ := w.layoutOf(t, "alice").Screen("home")
			if arranged := !sl.Equal(was.Get("arrange"), home.Get("arrange")); results(done) != c.want || home.Parked() != c.parked || arranged != (c.want == "applied") {
				t.Errorf("%s %q, want %s; parked %v, arranged %v: %s", results(done), done.Items[0].Error, c.want, home.Parked(), arranged, mustJSON(home))
			}
		})
	}
}
