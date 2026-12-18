package obs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/events"
	"github.com/xbin-dev/xbin/internal/prefsfile"
	"github.com/xbin-dev/xbin/internal/screenlayout"
	"github.com/xbin-dev/xbin/internal/server"
	"github.com/xbin-dev/xbin/internal/users"
)

var alice = auth.Principal{UserID: "alice", Via: "session"}

const (
	scrBefore = `{"id":"s","name":"Home","mode":"tiled","tiles":[{"path":"a","x":0,"y":0,"w":576,"h":384}],"arrange":{"tiling":{"leaf":"a"}}}`
	scrAfter  = `{"id":"s","name":"Home","mode":"tiled","tiles":[{"path":"a","x":0,"y":0,"w":576,"h":384},{"path":"b","x":576,"y":0,"w":576,"h":384}],"arrange":{"tiling":{"split":"row","ratio":0.5,"a":{"leaf":"a"},"b":{"leaf":"b"}}}}`
	scrOther  = `{"id":"o","name":"Other","tiles":[]}`
	scrOpened = `{"id":"s","name":"Home","mode":"tiled","tiles":[{"path":"a","x":0,"y":0,"w":576,"h":384},{"path":"c","x":0,"y":384,"w":576,"h":384}],"arrange":{"tiling":{"split":"col","ratio":0.5,"a":{"leaf":"a"},"b":{"leaf":"c"}}}}`
	scrNew    = `{"id":"n","name":"Sales","mode":"tiled","tiles":[{"path":"x","x":0,"y":0,"w":576,"h":384}],"arrange":{"tiling":{"leaf":"x"}}}`
)

func layoutOf(screens ...string) string {
	return `{"screens":[` + strings.Join(screens, ",") + `],"active":"s","tabOrder":[],"recent":[]}`
}

func compact(s string) string {
	var b bytes.Buffer
	_ = json.Compact(&b, []byte(s))
	return b.String()
}

// stored is the person's layout as the bucket holds it.
func stored(t *testing.T, o *Plane, user string) string {
	t.Helper()
	m, err := prefsfile.Read(prefsfile.Path(o.Root, user, prefsfile.Root))
	if err != nil {
		t.Fatal(err)
	}
	return string(m[LayoutPref])
}

func screenIn(t *testing.T, layout, id string) string {
	t.Helper()
	l, err := screenlayout.ParseLayout(json.RawMessage(layout))
	if err != nil {
		t.Fatal(err)
	}
	s, ok := l.Screen(id)
	if !ok {
		return ""
	}
	return string(mustJSON(s))
}

// applyLine is what the broker's ApplyOwnScreen does: one screen changed
// (before "" : made) under the lock.
func applyLine(t *testing.T, o *Plane, user, before, after string) {
	t.Helper()
	err := o.UpdateOwnLayout(user, func(cur json.RawMessage) (json.RawMessage, LayoutChange, error) {
		l, err := screenlayout.ParseLayout(cur)
		if err != nil {
			return nil, LayoutChange{}, err
		}
		s, _ := screenlayout.ParseScreen(json.RawMessage(after))
		ch := LayoutChange{Screen: s.ID(), After: json.RawMessage(after)}
		if before != "" {
			ch.Before = json.RawMessage(before)
		}
		return mustJSON(l.Put(s)), ch, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func mendPlane(t *testing.T) (*Plane, *clock) {
	o := testPlane(t)
	c := &clock{time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)}
	o.mends().now = c.now
	return o, c
}

// alice's own clients: two browser logins (every tab of one shares it) and
// the app on her enrolled phone.
var (
	login1 = auth.Principal{UserID: "alice", Via: "session", Gen: "s.login1"}
	login2 = auth.Principal{UserID: "alice", Via: "session", Gen: "s.login2"}
	phone  = auth.Principal{UserID: "alice", Via: "device", DeviceID: "phone", Gen: "s.app1"}
	// the app on that phone, signed in afresh: another session, the same device
	phoneAgain = auth.Principal{UserID: "alice", Via: "device", DeviceID: "phone", Gen: "s.app2"}
	// a tool of hers (a script with a token of her own): no session of a person's
	tool = auth.Principal{UserID: "alice", Via: "bearer"}
)

// The lines of the rule's cases: one adds tile b to Home (s), one makes the
// screen Sales (n).
var (
	addsB  = [2]string{scrBefore, scrAfter}
	makesN = [2]string{"", scrNew}
)

// what the cases' tabs save: Home as before the line, and as before with a
// tile c opened on it (the older shell's D281 save of a plan's new tile)
var (
	homeBefore = layoutOf(scrBefore, scrOther)
	homeOpened = layoutOf(scrOpened, scrOther)
)

// withOpened: the line's result with the tile the save opened (KeepOpened).
const withOpened = "the result and c"

// a step of a case, at a time since the lines were applied
type step struct {
	at     time.Duration
	act    string // "end" the plan's apply ends; "read" GET /prefs/layout; "save" PUT /prefs/layout
	who    auth.Principal
	writer string // X-Prefs-Writer
	body   string // a save's
	mended bool   // a save xbind changed
}

func ended(at time.Duration) step { return step{at: at, act: "end"} }
func reads(at time.Duration, who auth.Principal, writer string) step {
	return step{at: at, act: "read", who: who, writer: writer}
}
func stands(at time.Duration, who auth.Principal, writer, body string) step {
	return step{at: at, act: "save", who: who, writer: writer, body: body}
}
func mended(at time.Duration, who auth.Principal, writer, body string) step {
	return step{at: at, act: "save", who: who, writer: writer, body: body, mended: true}
}

// The stale-save rule (D363), a row for what a person did: the lines, then
// what the clients did when, then Home (s) and Sales (n) as stored.
func TestLayoutStaleSaveRules(t *testing.T) {
	const s = time.Second
	for _, c := range []struct {
		name        string
		lines       [][2]string
		steps       []step
		home, sales string // the stored s and n ("" absent; withOpened)
		forgotten   bool   // alice has no line left
	}{
		{name: "the tab reloads with its id, the person removes the tile the line added: it stays removed",
			lines: [][2]string{addsB},
			steps: []step{ended(0), reads(1*s, login1, "A"), stands(2*s, login1, "A", homeBefore)},
			home:  scrBefore},
		{name: "an older shell reloads, the person removes the added tile 6 s after the apply ended: it stays removed",
			lines: [][2]string{addsB},
			steps: []step{ended(0), reads(1*s, login1, ""), stands(6*s, login1, "", homeBefore)},
			home:  scrBefore},
		{name: "an older shell reloads, the person removes the added tile 4 s after the apply ended: put back, the price of the grace",
			lines: [][2]string{addsB},
			steps: []step{ended(0), reads(1*s, login1, ""), mended(4*s, login1, "", homeBefore)},
			home:  scrAfter},
		{name: "the person closes the screen the line just made, from a tab that reloaded: it stays closed, the line forgotten",
			lines: [][2]string{makesN},
			steps: []step{ended(0), reads(1*s, login1, "A"), stands(2*s, login1, "A", homeBefore), stands(3*s, login1, "B", homeBefore)},
			home:  scrBefore, forgotten: true},
		{name: "the person closes the screen the line just made, from a tab that never read: it comes back",
			lines: [][2]string{makesN},
			steps: []step{ended(0), mended(2*s, login1, "B", homeBefore)},
			home:  scrBefore, sales: scrNew},
		{name: "an older shell, no read, saves Home with the tile it opened and without the new screen 1 s after the apply ended: both mended, the tile kept",
			lines: [][2]string{addsB, makesN},
			steps: []step{ended(0), mended(1*s, login1, "", homeOpened)},
			home:  withOpened, sales: scrNew},
		{name: "the same while another tab of that login reads at once: still mended (the 5 s grace)",
			lines: [][2]string{addsB, makesN},
			steps: []step{ended(0), reads(0, login1, ""), mended(1*s, login1, "", homeOpened)},
			home:  withOpened, sales: scrNew},
		{name: "the grace's price: another tab of that login read, a stale tab of it saves 6 s after the apply ended: it stands",
			lines: [][2]string{addsB},
			steps: []step{ended(0), reads(0, login1, ""), stands(6*s, login1, "", homeBefore)},
			home:  scrBefore},
		{name: "a new shell's tab A reads with its id, tab B never read and saves stale an hour later: mended",
			lines: [][2]string{addsB},
			steps: []step{ended(0), reads(1*s, login1, "A"), mended(time.Hour, login1, "B", homeBefore)},
			home:  scrAfter},
		{name: "a new shell's tab A reads with its id: its own edits always stand",
			lines: [][2]string{addsB},
			steps: []step{ended(0), reads(1*s, login1, "A"), stands(2*s, login1, "A", homeBefore), stands(time.Hour, login1, "A", homeOpened)},
			home:  scrOpened},
		{name: "a slow plan: a tab of that login reads at the screen line, the apply ends 40 s later, the older shell saves 1 s after: mended (the end moved the line's time)",
			lines: [][2]string{addsB},
			steps: []step{reads(0, login1, ""), ended(40 * s), mended(41*s, login1, "", homeBefore)},
			home:  scrAfter},
		{name: "a tab that never read saves Home changed 60 s after the apply ended: still on its way, the result and its tile",
			lines: [][2]string{addsB},
			steps: []step{ended(0), mended(60*s, login1, "B", homeOpened)},
			home:  withOpened},
		{name: "a tab that never read saves Home changed 61 s after the apply ended: it stands, and so does its next save",
			lines: [][2]string{addsB},
			steps: []step{ended(0), stands(61*s, login1, "B", homeOpened), stands(62*s, login1, "B", homeBefore)},
			home:  scrBefore},
		{name: "an older shell that never read saves Home changed 61 s after: it stands, its login's next save too, another login's not",
			lines: [][2]string{addsB},
			steps: []step{ended(0), stands(61*s, login1, "", homeOpened), stands(62*s, login1, "", homeBefore), mended(63*s, login2, "", homeBefore)},
			home:  scrAfter},
		{name: "the app reads, signs in afresh on that phone, and the person removes the added tile in it: it stays removed",
			lines: [][2]string{addsB},
			steps: []step{ended(0), reads(10*s, phone, ""), stands(12*s, phoneAgain, "", homeBefore)},
			home:  scrBefore},
		{name: "a script writes the layout as it was before the line, with no writer id and no session: a deliberate write, it stands",
			lines: [][2]string{addsB},
			steps: []step{ended(0), stands(2*s, tool, "", homeBefore)},
			home:  scrBefore},
		{name: "a script writes the layout without the screen the line made: it stays closed, the line forgotten",
			lines: [][2]string{makesN},
			steps: []step{ended(0), stands(2*s, tool, "", homeBefore), stands(3*s, login1, "B", homeBefore)},
			home:  scrBefore, forgotten: true},
		{name: "a tab left open a day saves stale: it stands, the line forgotten",
			lines: [][2]string{addsB},
			steps: []step{ended(0), stands(mendTTL+s, login1, "B", homeBefore)},
			home:  scrBefore, forgotten: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			o, clk := mendPlane(t)
			if code := prefsReq(t, o, login1, "PUT", LayoutPref, homeBefore, ""); code != 200 {
				t.Fatal(code)
			}
			t0 := clk.t
			for _, l := range c.lines {
				applyLine(t, o, "alice", l[0], l[1])
			}
			ch, cancel := o.Hub.Subscribe(func(e events.Event) bool { return e.Type == "prefs" })
			defer cancel()
			for i, st := range c.steps {
				clk.t = t0.Add(st.at)
				switch st.act {
				case "end":
					o.layoutApplyEnded(login1, t0)
				case "read":
					if code := prefsReq(t, o, st.who, "GET", LayoutPref, "", st.writer); code != 200 {
						t.Fatalf("step %d: read %d", i, code)
					}
				case "save":
					if code := prefsReq(t, o, st.who, "PUT", LayoutPref, st.body, st.writer); code != 200 {
						t.Fatalf("step %d: save %d", i, code)
					}
					if w := (<-ch).Data.(prefsChange).Writer; st.mended != (w == "") && st.writer != "" {
						t.Errorf("step %d: event writer %q, want mended %v", i, w, st.mended)
					}
					// (the bucket file is written indented, the value as it was: compacted, the same bytes)
					switch got := compact(stored(t, o, "alice")); {
					case !st.mended && got != compact(st.body):
						t.Errorf("step %d: a body xbind did not change is stored as sent:\n%s\n%s", i, got, compact(st.body))
					case st.mended && got == compact(st.body):
						t.Errorf("step %d: stood, want mended", i)
					}
				}
			}
			for id, want := range map[string]string{"s": c.home, "n": c.sales} {
				got := screenIn(t, stored(t, o, "alice"), id)
				switch {
				case want == withOpened:
					if !strings.Contains(got, `"path":"b"`) || !strings.Contains(got, `"path":"c"`) || !strings.Contains(got, `"leaf":"c"`) {
						t.Errorf("the result with the opened tile: %s", got)
					}
				case !screenlayout.Equal(json.RawMessage(got), json.RawMessage(want)):
					t.Errorf("screen %s:\n got %s\nwant %s", id, got, want)
				}
			}
			if screenIn(t, stored(t, o, "alice"), "o") == "" {
				t.Error("another screen of the body was lost")
			}
			o.mend.mu.Lock()
			left := len(o.mend.live("alice"))
			o.mend.mu.Unlock()
			if c.forgotten != (left == 0) {
				t.Errorf("%d lines left, want forgotten %v", left, c.forgotten)
			}
		})
	}
}

// A change set's apply, at its end, moves the time of the lines written
// since it began — not one of an earlier apply that never told its end —
// for the approver alone ("root": the owner under --no-auth).
func TestLayoutApplyEndMovesItsOwnLines(t *testing.T) {
	o, clk := mendPlane(t)
	t0 := clk.t
	applyLine(t, o, "alice", "", `{"id":"early","name":"E","tiles":[]}`) // its apply never tells its end
	applyLine(t, o, "root", "", `{"id":"owners","name":"O","tiles":[]}`)
	clk.t = t0.Add(10 * time.Second)
	began := clk.t
	applyLine(t, o, "alice", "", scrNew)
	clk.t = t0.Add(50 * time.Second)
	o.layoutApplyEnded(login1, began)
	o.layoutApplyEnded(auth.Principal{Owner: true, Via: "dev"}, t0)
	o.mend.mu.Lock()
	defer o.mend.mu.Unlock()
	at := map[string]time.Duration{}
	for _, u := range []string{"alice", "root"} {
		for _, e := range o.mend.by[u] {
			at[u+"/"+e.Screen] = e.at.Sub(t0)
		}
	}
	if fmt.Sprint(at) != "map[alice/early:0s alice/n:50s root/owners:50s]" {
		t.Errorf("%v", at)
	}
}

// Only the person's own human session's read of their layout is noted:
// not an admin viewing as them, a preview, a tile, their agent, a
// terminal, another person, nor a read of another key. Their own is, by
// writer id or by session.
func TestLayoutReadsNotedOnlyFromThePersonsOwnSession(t *testing.T) {
	o, _ := mendPlane(t)
	prefsReq(t, o, login1, "PUT", LayoutPref, layoutOf(scrBefore), "")
	prefsReq(t, o, login1, "PUT", "theme", `"dark"`, "")
	applyLine(t, o, "alice", scrBefore, scrAfter)
	readers := func() []string {
		o.mend.mu.Lock()
		defer o.mend.mu.Unlock()
		return slices.Clone(o.mend.by["alice"][0].readers)
	}
	for _, c := range []struct {
		name string
		p    auth.Principal
		key  string // "": GET /prefs
	}{
		{"an admin viewing as her", auth.Principal{UserID: "alice", Via: "session", Gen: "s.adm", Impersonator: "adm"}, LayoutPref},
		{"a preview of her screen", auth.Principal{UserID: "alice", Via: "session", Gen: "s.pv", Impersonator: auth.PreviewViewer}, ""},
		{"a tile reading its own bucket", auth.Principal{UserID: "alice", Component: "apps/calendar", Via: "frame", Gen: "s.login1"}, LayoutPref},
		{"a shell frame minted for a terminal", auth.Principal{UserID: "alice", Component: "root", Via: "frame", Gen: "u.1"}, LayoutPref},
		{"a shell frame of an admin viewing as her", auth.Principal{UserID: "alice", Component: "root", Via: "frame", Gen: "s.adm", Impersonator: "adm"}, LayoutPref},
		{"her workspace agent", auth.Principal{UserID: "alice", Via: "delegate", Agent: "apps/q"}, LayoutPref},
		{"a terminal of hers", auth.Principal{UserID: "alice", Via: "terminal"}, ""},
		{"bob", auth.Principal{UserID: "bob", Via: "session", Gen: "s.bob"}, LayoutPref},
		{"another key of hers", login1, "theme"},
	} {
		prefsReq(t, o, c.p, "GET", c.key, "", "tab-"+c.name)
		if got := readers(); len(got) != 0 {
			t.Errorf("%s: noted %v", c.name, got)
		}
	}
	prefsReq(t, o, login1, "GET", "", "", "A")
	prefsReq(t, o, login1, "GET", LayoutPref, "", "")
	prefsReq(t, o, phone, "GET", LayoutPref, "", "")
	prefsReq(t, o, auth.Principal{UserID: "alice", Component: "root", Via: "frame", Gen: "s.login2"}, "GET", LayoutPref, "", "") // the shell's page by its frame token
	prefsReq(t, o, auth.Principal{Owner: true, Via: "cookie", Gen: "o.token"}, "GET", LayoutPref, "", "")                        // the owner's bucket: not alice's
	if got := fmt.Sprint(readers()); got != "[tab A login s.login1 device phone login s.login2]" {
		t.Errorf("her own reads: %s", got)
	}
}

// A line remembers its newest mendReaders readers, a reader that reads
// again becoming the newest; one dropped counts as not having seen it.
func TestLayoutReadersBound(t *testing.T) {
	o, _ := mendPlane(t)
	prefsReq(t, o, login1, "PUT", LayoutPref, homeBefore, "")
	applyLine(t, o, "alice", scrBefore, scrAfter)
	for i := 0; i < mendReaders; i++ {
		prefsReq(t, o, login1, "GET", LayoutPref, "", fmt.Sprintf("t%d", i))
	}
	prefsReq(t, o, login1, "GET", LayoutPref, "", "t0")                         // t0 again: the newest
	prefsReq(t, o, login1, "GET", LayoutPref, "", fmt.Sprint("t", mendReaders)) // one past the bound: t1, the oldest, goes
	prefsReq(t, o, login1, "PUT", LayoutPref, homeBefore, "t1")
	if got := screenIn(t, stored(t, o, "alice"), "s"); !screenlayout.Equal(json.RawMessage(got), json.RawMessage(scrAfter)) {
		t.Errorf("the dropped reader's stale save stood: %s", got)
	}
	prefsReq(t, o, login1, "PUT", LayoutPref, homeBefore, "t0")
	if got := screenIn(t, stored(t, o, "alice"), "s"); !screenlayout.Equal(json.RawMessage(got), json.RawMessage(scrBefore)) {
		t.Errorf("a kept reader's edit was mended: %s", got)
	}
	o.mend.mu.Lock()
	n := len(o.mend.by["alice"][0].readers)
	o.mend.mu.Unlock()
	if n != mendReaders {
		t.Errorf("%d readers", n)
	}
}

// Through the routes, as a browser tab sends them: a line adds a tile, the
// tab reads the layout with its writer id and saves it with the tile
// removed — the tile stays removed. A tab of another login that never read
// saving the same is mended.
func TestLayoutRemovedTileStaysRemovedThroughTheRoutes(t *testing.T) {
	o, clk := mendPlane(t)
	people, err := users.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := people.Upsert(users.User{ID: "alice", Role: users.RoleUser}, "correct horse battery"); err != nil {
		t.Fatal(err)
	}
	a, err := auth.Load(t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	a.SetUsers(people)
	srv := &server.Server{Hub: o.Hub, Auth: a}
	o.registerPrefs(srv)
	h := srv.Handler()
	do := func(sid, method, body, writer string) (int, string) {
		r := httptest.NewRequest(method, "/api/xbin/prefs/layout", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: sid})
		if writer != "" {
			r.Header.Set("X-Prefs-Writer", writer)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	tab, other := a.NewSession("alice", ""), a.NewSession("alice", "")
	if code, body := do(tab, "PUT", homeBefore, "tab-1"); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	began := clk.t
	applyLine(t, o, "alice", scrBefore, scrAfter)
	clk.t = clk.t.Add(2 * time.Second)
	srv.LayoutApplyEnded(auth.Principal{UserID: "alice", Via: "session"}, began) // as the change set's apply does at its end
	if code, body := do(tab, "GET", "", "tab-1"); code != 200 || !strings.Contains(compact(body), `"path":"b"`) {
		t.Fatalf("read: %d %s", code, body)
	}
	if code, body := do(tab, "PUT", homeBefore, "tab-1"); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	if got := screenIn(t, stored(t, o, "alice"), "s"); !screenlayout.Equal(json.RawMessage(got), json.RawMessage(scrBefore)) {
		t.Fatalf("the removed tile came back: %s", got)
	}
	// the same save from a tab that never read: the line is put back
	if code, body := do(other, "PUT", homeBefore, "tab-2"); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	if got := screenIn(t, stored(t, o, "alice"), "s"); !screenlayout.Equal(json.RawMessage(got), json.RawMessage(scrAfter)) {
		t.Errorf("a stale save of a tab that never read stood: %s", got)
	}
}

// Only the key layout of the person's own bucket is ever looked at — not
// another key, not a tile's bucket, not another person's — and nothing is
// looked at once they have no entries.
func TestLayoutMendTouchesNothingElse(t *testing.T) {
	o, _ := mendPlane(t)
	prefsReq(t, o, alice, "PUT", LayoutPref, layoutOf(scrBefore), "")
	applyLine(t, o, "alice", scrBefore, scrAfter)
	stale := layoutOf(scrBefore, scrOther)
	bob := auth.Principal{UserID: "bob", Via: "session"}
	inTile := auth.Principal{UserID: "alice", Component: "apps/calendar", Via: "frame"}
	for _, c := range []struct {
		name string
		p    auth.Principal
		key  string
		file string
	}{
		{"another key", alice, "notLayout", prefsfile.Path(o.Root, "alice", prefsfile.Root)},
		{"another person", bob, LayoutPref, prefsfile.Path(o.Root, "bob", prefsfile.Root)},
		{"a tile's bucket", inTile, LayoutPref, prefsfile.Path(o.Root, "alice", "apps/calendar")},
	} {
		if code := prefsReq(t, o, c.p, "PUT", c.key, stale, "tab1"); code != 200 {
			t.Fatalf("%s: %d", c.name, code)
		}
		m, err := prefsfile.Read(c.file)
		if err != nil {
			t.Fatal(err)
		}
		if compact(string(m[c.key])) != compact(stale) {
			t.Errorf("%s: changed: %s", c.name, m[c.key])
		}
	}
	// alice's entry is still there: her own stale save is mended
	prefsReq(t, o, alice, "PUT", LayoutPref, stale, "tab1")
	if !screenlayout.Equal(json.RawMessage(screenIn(t, stored(t, o, "alice"), "s")), json.RawMessage(scrAfter)) {
		t.Error("alice's own stale save")
	}
	// bob has no entries: none is made by his writes
	o.mend.mu.Lock()
	_, has := o.mend.by["bob"]
	o.mend.mu.Unlock()
	if has {
		t.Error("bob has entries")
	}
}

// The entries are bounded: at most mendPerPerson a person, the oldest
// going first, and a day each, whoever's.
func TestLayoutMendBound(t *testing.T) {
	o, clk := mendPlane(t)
	prefsReq(t, o, auth.Principal{UserID: "carol", Via: "session"}, "PUT", LayoutPref, layoutOf(scrBefore), "")
	applyLine(t, o, "carol", scrBefore, scrAfter)
	for i := 0; i < 40; i++ {
		s := fmt.Sprintf(`{"id":"n%d","name":"N","tiles":[]}`, i)
		applyLine(t, o, "alice", "", s)
	}
	o.mend.mu.Lock()
	n, first := len(o.mend.by["alice"]), o.mend.by["alice"][0].Screen
	o.mend.mu.Unlock()
	if n != mendPerPerson || first != "n8" {
		t.Fatalf("%d entries, first %s", n, first)
	}
	clk.t = clk.t.Add(mendTTL + time.Minute)
	applyLine(t, o, "alice", "", `{"id":"late","name":"L","tiles":[]}`)
	o.mend.mu.Lock()
	n, _, carol := len(o.mend.by["alice"]), 0, len(o.mend.by["carol"])
	o.mend.mu.Unlock()
	if n != 1 || carol != 0 {
		t.Fatalf("after a day: alice %d, carol %d", n, carol)
	}
}

// UpdateOwnLayout writes the person's own bucket, publishes the event with
// no writer id to them alone, and writes nothing when fn refuses.
func TestUpdateOwnLayout(t *testing.T) {
	o, _ := mendPlane(t)
	prefsReq(t, o, alice, "PUT", LayoutPref, layoutOf(scrBefore), "")
	ch, cancel := o.Hub.Subscribe(func(e events.Event) bool {
		v, ok := e.Data.(interface{ VisibleTo(auth.Principal) bool })
		return e.Type == "prefs" && ok && v.VisibleTo(alice)
	})
	defer cancel()
	bobCh, cancelBob := o.Hub.Subscribe(func(e events.Event) bool {
		v, ok := e.Data.(interface{ VisibleTo(auth.Principal) bool })
		return e.Type == "prefs" && ok && v.VisibleTo(auth.Principal{UserID: "bob", Via: "session"})
	})
	defer cancelBob()
	applyLine(t, o, "alice", scrBefore, scrAfter)
	if bts, _ := json.Marshal(<-ch); string(bts) != `{"type":"prefs","component":"root","data":{"key":"layout"}}` {
		t.Errorf("event %s", bts)
	}
	select {
	case e := <-bobCh:
		t.Errorf("bob saw %v", e)
	case <-time.After(30 * time.Millisecond):
	}
	before := stored(t, o, "alice")
	err := o.UpdateOwnLayout("alice", func(json.RawMessage) (json.RawMessage, LayoutChange, error) {
		return json.RawMessage(`{"screens":[]}`), LayoutChange{}, fmt.Errorf("stale")
	})
	if err == nil || stored(t, o, "alice") != before {
		t.Errorf("a refusal wrote: %v", err)
	}
	if o.UpdateOwnLayout("", nil) == nil {
		t.Error("a layout with no person")
	}
}

// A line applied while a stale tab saves, in either order: the line's
// result is what stays (the entry is remembered under the bucket's lock,
// with the write).
func TestLayoutLineRacesStaleSave(t *testing.T) {
	for i := 0; i < 50; i++ {
		o, _ := mendPlane(t)
		prefsReq(t, o, alice, "PUT", LayoutPref, layoutOf(scrBefore), "")
		done := make(chan struct{})
		go func() {
			defer close(done)
			for k := 0; k < 5; k++ {
				prefsReq(t, o, alice, "PUT", LayoutPref, layoutOf(scrBefore), "tab1")
			}
		}()
		applyLine(t, o, "alice", scrBefore, scrAfter)
		<-done
		if got := screenIn(t, stored(t, o, "alice"), "s"); !screenlayout.Equal(json.RawMessage(got), json.RawMessage(scrAfter)) {
			t.Fatalf("round %d: a stale save undid the line: %s", i, got)
		}
	}
}
