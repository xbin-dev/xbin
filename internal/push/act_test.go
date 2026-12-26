package push

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/inbox"
)

// actCall is a call a press made, as xbind would make it.
type actCall struct {
	who  string
	tile string
	c    inbox.ActionCall
}

// actRig is a push rig with an inbox whose presses reach a fake tile.
type actRig struct {
	*inboxRig
	mu     sync.Mutex
	calls  []actCall
	answer func(ctx context.Context, c inbox.ActionCall) ActAnswer
	known  []string
	is     map[string]string // tile → its identity
	off    map[string]string
	gone   map[string]bool // "user tile" that lost access
}

func newActRig(t *testing.T) *actRig {
	t.Helper()
	a := &actRig{known: []string{"apps/cal", "apps/other"}, is: map[string]string{"apps/cal": "i1", "apps/other": "i2"}, off: map[string]string{}, gone: map[string]bool{},
		answer: func(context.Context, inbox.ActionCall) ActAnswer { return ActAnswer{Status: 200, Tile: true} }}
	a.inboxRig = newInboxRig(t, func(o *Options) {
		o.Limits = DefaultLimits
		o.Limits.Tile, o.Limits.User = Rate{PerHour: 1e6, Burst: 1000}, Rate{PerHour: 1e6, Burst: 1000}
		read := o.CanRead
		o.CanRead = func(user, tile string) bool { return !a.gone[user+" "+tile] && read(user, tile) }
		o.Acts = Acts{Known: func() []string { return a.known }, TileIs: func(tile string) string { return a.is[tile] }, Off: func(tile string) string { return a.off[tile] },
			Call: func(ctx context.Context, p auth.Principal, tile string, c inbox.ActionCall) ActAnswer {
				a.mu.Lock()
				a.calls = append(a.calls, actCall{p.UserID, tile, c})
				f := a.answer
				a.mu.Unlock()
				return f(ctx, c)
			}}
	})
	a.mux.HandleFunc("POST /notifications/{id}/act", a.s.APIAct)
	return a
}

// send notifies alice from cal with actions, and answers the row.
func (a *actRig) send(actions ...any) inbox.Row {
	a.t.Helper()
	code, out, _ := a.call(cal, "POST", "/notify", map[string]any{"user": "alice", "title": "Mail from Bo", "collapseId": "m-1", "actions": actions})
	if code != 202 {
		a.t.Fatalf("notify: %d %v", code, out)
	}
	row, ok := a.ib.Get("alice", out["id"].(string))
	if !ok {
		a.t.Fatal("no row")
	}
	return row
}

func (a *actRig) act(p auth.Principal, id string, body map[string]any) (int, map[string]any) {
	a.t.Helper()
	code, out, _ := a.call(p, "POST", "/notifications/"+id+"/act", body)
	return code, out
}

func (a *actRig) made() []actCall { a.mu.Lock(); defer a.mu.Unlock(); return slices.Clone(a.calls) }

func archive() map[string]any {
	return map[string]any{"id": "archive", "label": "Archive", "icon": "archive", "call": map[string]any{"path": "archive?id=m-1", "body": map[string]any{"id": "m-1"}}}
}

func reply() map[string]any {
	return map[string]any{"id": "reply", "label": "Reply…", "input": map[string]any{"placeholder": "Your words", "button": "Send"},
		"call": map[string]any{"path": "/reply", "body": map[string]any{"id": "m-1", "text": "never this"}}}
}

// covers D423 — a tile's notification with buttons, pressed: the call stays
// in xbind (never in the row, its listing, the answers or the push), it is
// made once to the sending tile, as the person who pressed, with their words
// as the body's text, and the row is resolved by who pressed it.
func TestActPressed(t *testing.T) {
	a := newActRig(t)
	a.register(alice, "phone", "handle-alice-1")
	row := a.send(archive(), reply(), map[string]any{"id": "see", "label": "See it", "unlock": true, "open": "#m-1"},
		map[string]any{"id": "del", "label": "Delete", "destructive": true, "call": map[string]any{"method": "delete", "path": "mail/m-1"}})
	if len(row.Actions) != 4 || row.Actions[2].Open != "c/apps/cal/#m-1" || !row.Actions[2].Unlock || row.Actions[3].Unlock || !row.Actions[3].Destructive || *row.Actions[1].Input != (inbox.ActionInput{Placeholder: "Your words", Button: "Send"}) {
		t.Fatalf("row %+v", row)
	}
	plain := a.plain(a.relay.waitPushes(1)[0])
	var p Payload
	if err := json.Unmarshal(plain, &p); err != nil {
		t.Fatal(err)
	}
	listed, _ := json.Marshal(row)
	if faces, _ := json.Marshal(row.Actions); p.Count != 1 || p.ID != row.ID || !sameJSON(string(p.Actions), string(faces)) {
		t.Fatalf("payload %s", plain)
	}
	for _, private := range []string{"/api/", "mail/m-1", "never this", "archive?id", "DELETE", "path"} {
		if strings.Contains(string(plain), private) || strings.Contains(string(listed), private) {
			t.Fatalf("%q left xbind:\n%s\n%s", private, plain, listed)
		}
	}

	phone := auth.Principal{UserID: "alice", Via: "device", Gen: "s.phone", DeviceID: "phone"}
	code, out := a.act(phone, row.ID, map[string]any{"action": "reply", "count": 1, "text": "  On my way\r\n\x07– Al  "})
	if code != 200 {
		t.Fatalf("act: %d %v", code, out)
	}
	got := out["row"].(map[string]any)
	if did := got["acted"].(map[string]any); got["state"] != "resolved" || got["via"] != "device:phone" || did["state"] != "done" || did["action"] != "reply" || did["via"] != "device:phone" {
		t.Fatalf("answer: %v", out)
	}
	calls := a.made()
	if len(calls) != 1 || calls[0].who != "alice" || calls[0].tile != "apps/cal" || calls[0].c.Method != "POST" || calls[0].c.Path != "/api/apps/cal/reply" ||
		!sameJSON(string(calls[0].c.Body), `{"id":"m-1","text":"On my way\n– Al"}`) {
		t.Fatalf("calls: %+v (%s)", calls, calls[0].c.Body)
	}
	// replayed, from the phone and the web: refused with what it did
	for _, who := range []auth.Principal{phone, alice} {
		for _, action := range []string{"reply", "archive"} {
			code, out := a.act(who, row.ID, map[string]any{"action": action, "count": 1, "text": map[string]string{"reply": "again"}[action]})
			if code != 409 || out["code"] != "acted" || out["row"].(map[string]any)["acted"].(map[string]any)["action"] != "reply" {
				t.Fatalf("a second press: %d %v", code, out)
			}
		}
	}
	if n := len(a.made()); n != 1 {
		t.Fatalf("%d calls", n)
	}
}

func sameJSON(a, b string) bool {
	var x, y any
	if json.Unmarshal([]byte(a), &x) != nil || json.Unmarshal([]byte(b), &y) != nil {
		return false
	}
	p, _ := json.Marshal(x)
	q, _ := json.Marshal(y)
	return string(p) == string(q)
}

// What a tile may not put on its notification: refused as it is sent, with
// nothing stored.
func TestActionsRefused(t *testing.T) {
	a := newActRig(t)
	a.known = append(a.known, "apps/cal/admin")
	call := func(path string) map[string]any { return map[string]any{"path": path} }
	with := func(m map[string]any, kv ...any) map[string]any {
		out := map[string]any{}
		for k, v := range m {
			out[k] = v
		}
		for i := 0; i < len(kv); i += 2 {
			out[kv[i].(string)] = kv[i+1]
		}
		return out
	}
	ok := archive()
	big := strings.Repeat("x", maxActionBody)
	bad := map[string][]any{
		"another tile's API":              {with(ok, "call", call("/api/apps/other/x"))},
		"xbind's own API":                 {with(ok, "call", call("/api/xbin/delegate/requests/r1/approve"))},
		"xbind's own API, encoded":        {with(ok, "call", call("/%61pi/xbin/notify"))},
		"a dot segment":                   {with(ok, "call", call("../other/x"))},
		"an encoded dot segment":          {with(ok, "call", call("%2e%2e/%2e%2e/xbin/whoami"))},
		"an encoded separator":            {with(ok, "call", call("a%2f..%2f..%2fxbin"))},
		"a backslash":                     {with(ok, "call", call(`..\xbin`))},
		"a nested tile's API":             {with(ok, "call", call("admin/users"))},
		"a nested tile's API, encoded":    {with(ok, "call", call("/api/apps/cal/%61dmin/users"))},
		"a deployment of the tile":        {with(ok, "call", call("/api/apps/cal+dev/x"))},
		"another site":                    {with(ok, "call", call("https://evil.example/x"))},
		"a site without a scheme":         {with(ok, "call", call("//evil.example/x"))},
		"a line break in the path":        {with(ok, "call", call("x\r\nHost: y"))},
		"an endless path":                 {with(ok, "call", call(strings.Repeat("a", 2000)))},
		"no path":                         {with(ok, "call", map[string]any{})},
		"GET":                             {with(ok, "call", map[string]any{"method": "GET", "path": "x"})},
		"a method that isn't one":         {with(ok, "call", map[string]any{"method": "POST /x HTTP/1.1", "path": "x"})},
		"a confirmation":                  {with(ok, "call", map[string]any{"path": "x", "confirm": map[string]any{"title": "Sure?"}})},
		"a body over the limit":           {with(ok, "call", map[string]any{"path": "x", "body": big})},
		"bodies over the limit together":  {with(ok, "id", "a", "call", map[string]any{"path": "x", "body": big[:4000]}), with(ok, "id", "b", "call", map[string]any{"path": "x", "body": big[:4000]}), with(ok, "id", "c", "call", map[string]any{"path": "x", "body": big[:4000]})},
		"words into a body that has none": {with(reply(), "call", map[string]any{"path": "x", "body": []int{1}})},
		"two that take words":             {reply(), with(reply(), "id", "reply2")},
		"no call and no open":             {map[string]any{"id": "a", "label": "A"}},
		"a call and an open":              {with(ok, "open", "#x")},
		"an open out of the tile":         {map[string]any{"id": "a", "label": "A", "open": "../other/"}},
		"an open, encoded":                {map[string]any{"id": "a", "label": "A", "open": "%2e%2e/%2e%2e/login"}},
		"an open of another site":         {map[string]any{"id": "a", "label": "A", "open": "https://evil.example"}},
		"an open with words":              {map[string]any{"id": "a", "label": "A", "open": "#x", "input": map[string]any{}}},
		"five":                            {with(ok, "id", "1"), with(ok, "id", "2"), with(ok, "id", "3"), with(ok, "id", "4"), with(ok, "id", "5")},
		"an id twice":                     {ok, ok},
		"no id":                           {with(ok, "id", "")},
		"an id that isn't one":            {with(ok, "id", "a b")},
		"no label":                        {with(ok, "label", " ")},
		"a label of nothing seen":         {with(ok, "label", "\u200d")},
		"a huge label":                    {with(ok, "label", strings.Repeat("A", 41))},
		"a control character":             {with(ok, "label", "Arch\x07ive")},
		"a line break in a label":         {with(ok, "label", "Archive\nnow")},
		"a line separator in a label":     {with(ok, "label", "Archive\u2028now")},
		"a right-to-left override":        {with(ok, "label", "\u202eeteleD")},
		"an isolate":                      {with(ok, "label", "Keep\u2067")},
		"a zero-width space":              {with(ok, "label", "Dele\u200bte")},
		"an override in the placeholder":  {with(reply(), "input", map[string]any{"placeholder": "\u202ex"})},
		"a huge send button":              {with(reply(), "input", map[string]any{"button": strings.Repeat("S", 41)})},
		"an icon that is a path":          {with(ok, "icon", "../x.svg")},
	}
	for name, actions := range bad {
		code, out, _ := a.call(cal, "POST", "/notify", map[string]any{"user": "alice", "title": "x", "actions": actions})
		if msg, _ := out["error"].(string); code != 400 || !strings.HasPrefix(msg, "actions") || strings.Contains(msg, "\u202e") {
			t.Errorf("%s: %d %v", name, code, out)
		}
	}
	if rows := a.rows("alice", inbox.ViewAll); len(rows) != 0 {
		t.Fatalf("%d refused notifications stored", len(rows))
	}
	// words an emoji and Persian need pass; a notification whose whole body
	// is over what the route reads is refused whole
	if row := a.send(with(ok, "label", "👩‍💻 می‌خواهم ✔️")); row.Actions[0].Label != "👩‍💻 می‌خواهم ✔️" {
		t.Fatalf("label %q", row.Actions[0].Label)
	}
	if code, _, _ := a.call(cal, "POST", "/notify", map[string]any{"user": "alice", "title": "x", "actions": []any{with(ok, "label", strings.Repeat("A", 100<<10))}}); code != 400 {
		t.Fatalf("a huge body: %d", code)
	}
}

// Who may press, and what: only the person, in their own session, on their
// own row, as it is now, of a tile that is still the one that sent it.
func TestActRefused(t *testing.T) {
	a := newActRig(t)
	row := a.send(archive(), reply())
	press := map[string]any{"action": "archive", "count": 1}
	for name, p := range map[string]auth.Principal{
		"the tile's backend":        cal,
		"the tile's frame, her own": {Component: "apps/cal", UserID: "alice", Via: "frame", Gen: "s.alice"},
		"a terminal of the tile":    {Component: "apps/cal", UserID: "alice", Via: "terminal"},
		"another tile":              other,
		"an admin viewing as her":   {UserID: "alice", Via: "session", Gen: "s.x", Impersonator: "root"},
		"a preview of hers":         {UserID: "alice", Via: "session", Gen: "s.x", Impersonator: auth.PreviewViewer},
		"her workspace agent":       {UserID: "alice", Via: "delegate", Agent: "xbin/wsagent"},
		"nobody":                    {},
	} {
		if code, out := a.act(p, row.ID, press); code != 403 {
			t.Errorf("%s: %d %v", name, code, out)
		}
	}
	for name, c := range map[string]struct {
		p    auth.Principal
		id   string
		body map[string]any
		code int
		why  string
	}{
		"someone else's row":     {bob, row.ID, press, 404, "gone"},
		"the owner token's":      {owner, row.ID, press, 404, "gone"},
		"no such row":            {alice, "n_00000000000000000000", press, 404, "gone"},
		"no count":               {alice, row.ID, map[string]any{"action": "archive"}, 400, "bad"},
		"a stale count":          {alice, row.ID, map[string]any{"action": "archive", "count": 2}, 409, "stale"},
		"no such button":         {alice, row.ID, map[string]any{"action": "wipe", "count": 1}, 400, "action"},
		"words it doesn't take":  {alice, row.ID, map[string]any{"action": "archive", "count": 1, "text": "x"}, 400, "bad"},
		"no words where it does": {alice, row.ID, map[string]any{"action": "reply", "count": 1, "text": " \n\x00 "}, 400, "bad"},
		"too many words":         {alice, row.ID, map[string]any{"action": "reply", "count": 1, "text": strings.Repeat("é", maxActText+1)}, 400, "bad"},
	} {
		if code, out := a.act(c.p, c.id, c.body); code != c.code || out["code"] != c.why || out["error"] == "" {
			t.Errorf("%s: %d %v, want %d %s", name, code, out, c.code, c.why)
		}
	}
	// the tile: she lost access since; it is switched off; deleted, or made
	// again at its path; a tile nested in it took over the call's path
	tile := func(name string, code int, change, back func()) {
		t.Helper()
		change()
		if got, out := a.act(alice, row.ID, press); got != code || out["code"] != "tile" || out["row"] == nil {
			t.Errorf("%s: %d %v", name, got, out)
		}
		back()
	}
	tile("no access", 403, func() { a.gone["alice apps/cal"] = true }, func() { delete(a.gone, "alice apps/cal") })
	tile("off", 409, func() { a.off["apps/cal"] = "cal is switched off" }, func() { delete(a.off, "apps/cal") })
	tile("deleted", 409, func() { a.is["apps/cal"] = "" }, func() { a.is["apps/cal"] = "i1" })
	tile("another at its path", 409, func() { a.is["apps/cal"] = "i9" }, func() { a.is["apps/cal"] = "i1" })
	known := a.known
	tile("nested since", 409, func() { a.known = append(slices.Clone(known), "apps/cal/archive") }, func() { a.known = known })
	if calls := a.made(); len(calls) != 0 {
		t.Fatalf("refused presses made calls: %+v", calls)
	}
	if now, _ := a.ib.Get("alice", row.ID); now.Acted != nil || now.State != inbox.Unread {
		t.Fatalf("refused presses changed the row: %+v", now)
	}
	// a send taken over: what the phone still shows is stale
	a.send(archive())
	if code, out := a.act(alice, row.ID, press); code != 409 || out["code"] != "stale" || out["row"].(map[string]any)["count"] != 2.0 {
		t.Fatalf("taken over: %d %v", code, out)
	}
	if code, out := a.act(alice, row.ID, map[string]any{"action": "archive", "count": 2}); code != 200 {
		t.Fatalf("as it is now: %d %v", code, out)
	}
}

// A failure: xbind's words and the tile's status, the row as it was; a
// press after it runs again.
func TestActFails(t *testing.T) {
	a := newActRig(t)
	row := a.send(archive())
	for _, c := range []struct {
		a   ActAnswer
		why string
	}{
		{ActAnswer{500, true}, "cal answered 500."}, {ActAnswer{302, true}, "cal answered 302."}, {ActAnswer{404, true}, "cal answered 404."},
		// what a status means for a press: decided meanwhile, not theirs to do
		{ActAnswer{409, true}, "cal says it was already decided, or has changed since (409)."},
		{ActAnswer{410, true}, "cal says it was already decided, or has changed since (410)."},
		{ActAnswer{403, true}, "cal says you may not do this (403)."},
		{ActAnswer{502, false}, "cal couldn't be reached (502)."}, {ActAnswer{403, false}, "You may not do this in cal (403)."},
		{ActAnswer{200, false}, "cal couldn't be reached (200)."}, // whoever answered, it wasn't the tile
		{ActAnswer{}, "cal didn't answer within 2 minutes: it may have been done all the same."},
	} {
		a.answer = func(context.Context, inbox.ActionCall) ActAnswer { return c.a }
		code, out := a.act(alice, row.ID, map[string]any{"action": "archive", "count": 1})
		got, _ := out["row"].(map[string]any)
		if code != 200 || got["state"] != "unread" || got["acted"].(map[string]any)["state"] != "failed" || got["acted"].(map[string]any)["why"] != c.why {
			t.Fatalf("%+v: %d %v", c.a, code, out)
		}
	}
	if len(a.made()) != 10 {
		t.Fatal("each press after a failure runs")
	}
}

// A backend that takes longer than a press waits: 202, the row running, the
// end on the row and in the event; a press meanwhile is refused; and an
// xbind that stops meanwhile writes that it doesn't know.
func TestActGoesOn(t *testing.T) {
	a := newActRig(t)
	now := make(chan time.Time)
	close(now)
	a.s.actWait = func() <-chan time.Time { return now }
	release, began := make(chan struct{}), make(chan struct{}, 2)
	a.answer = func(ctx context.Context, _ inbox.ActionCall) ActAnswer {
		began <- struct{}{}
		select {
		case <-release:
			return ActAnswer{204, true}
		case <-ctx.Done():
			return ActAnswer{}
		}
	}
	row := a.send(archive())
	press := map[string]any{"action": "archive", "count": 1}
	code, out := a.act(alice, row.ID, press)
	if code != 202 || out["row"].(map[string]any)["acted"].(map[string]any)["state"] != "running" {
		t.Fatalf("%d %v", code, out)
	}
	<-began
	if code, out := a.act(alice, row.ID, press); code != 409 || out["code"] != "acted" {
		t.Fatalf("while it runs: %d %v", code, out)
	}
	seen, stop := a.hub.Subscribe(nil)
	defer stop()
	close(release)
	select {
	case <-seen:
	case <-time.After(5 * time.Second):
		t.Fatal("no event when it ended")
	}
	if now, _ := a.ib.Get("alice", row.ID); now.State != inbox.Resolved || now.Acted.State != inbox.ActDone {
		t.Fatalf("ended: %+v", now)
	}
	// xbind stops
	release = make(chan struct{})
	row = a.send(archive())
	if code, out := a.act(alice, row.ID, map[string]any{"action": "archive", "count": row.Count}); code != 202 {
		t.Fatalf("%d %v", code, out)
	}
	<-began
	a.s.Close()
	if now, _ := a.ib.Get("alice", row.ID); now.State != inbox.Unread || now.Acted.State != inbox.ActFailed || !strings.Contains(now.Acted.Why, "xbin stopped") {
		t.Fatalf("stopped: %+v", now.Acted)
	}
}

// The buttons go in the room the envelope leaves: a long text keeps every
// byte it had, and the buttons go whole, before the place the notification
// belongs to.
func TestActionsFit(t *testing.T) {
	a := newActRig(t)
	a.register(alice, "phone", "handle-alice-1")
	pay := func(body string, actions ...any) (p Payload, raw []byte) {
		n := len(a.relay.pushes())
		code, out, _ := a.call(cal, "POST", "/notify", map[string]any{"user": "alice", "title": "Mail", "body": body, "group": map[string]any{"key": "c=1", "title": "Inbox"}, "actions": actions})
		if code != 202 {
			t.Fatalf("%d %v", code, out)
		}
		raw = a.plain(a.relay.waitPushes(n + 1)[n])
		if len(raw) > maxSealed {
			t.Fatalf("%d bytes", len(raw))
		}
		_ = json.Unmarshal(raw, &p)
		return p, raw
	}
	four := []any{reply()}
	for i := range 3 {
		four = append(four, map[string]any{"id": fmt.Sprintf("do-something-%d", i), "label": strings.Repeat("Etikett", 5), "icon": "archive", "destructive": true, "call": map[string]any{"path": "x"}})
	}
	if p, _ := pay(strings.Repeat("a", 1000), four...); p.Actions == "" || p.Count != 1 || p.Group == nil || p.ID == "" {
		t.Fatalf("a full ASCII body leaves room for four: %+v", p)
	}
	for n := 1500; n <= 2400; n += 60 { // characters of three bytes: up to the limit and past it
		body := strings.Repeat("次", n/3)
		p, _ := pay(body, four...)
		q, _ := pay(body)
		if p.Body != q.Body || p.Title != q.Title || p.ID == "" || p.Group == nil {
			t.Fatalf("n=%d: the buttons changed what is said: %q… / %q…", n, p.Body[:20], q.Body[:20])
		}
		var acts []inbox.Action
		if p.Actions != "" && (json.Unmarshal([]byte(p.Actions), &acts) != nil || len(acts) != 4 || p.Count == 0) {
			t.Fatalf("n=%d: some of the buttons: %s", n, p.Actions)
		}
		if p.Actions == "" && p.Count != 0 {
			t.Fatalf("n=%d: a count without buttons", n)
		}
	}
}

// A held notification — a deployment that isn't the tile's primary — keeps
// its actions out, checked all the same; so does one the workspace agent's
// holder sends.
func TestActionsHeld(t *testing.T) {
	r, h, _ := heldRig(t, nil)
	dev := auth.Principal{Component: "apps/cal", Via: "instance", Deployment: "dev"}
	code, out := notifyHeld(r, dev, map[string]any{"user": "alice", "title": "x", "actions": []any{archive()}})
	if code != 202 || !strings.Contains(out, "suppressed") {
		t.Fatalf("%d %s", code, out)
	}
	if raw, _ := json.Marshal(h.WouldNotify("apps/cal", "dev")); strings.Contains(string(raw), "archive") {
		t.Fatalf("held: %s", raw)
	}
	bad := archive()
	bad["call"] = map[string]any{"path": "/api/apps/other/x"}
	if code, _ := notifyHeld(r, dev, map[string]any{"user": "alice", "title": "x", "actions": []any{bad}}); code != 400 {
		t.Fatalf("unchecked: %d", code)
	}
	if _, msg := parseActions([]notifyAction{{ID: "a", Label: "A"}}, "xbin/wsagent", nil); msg == "" {
		t.Fatal("a sealed component's")
	}
}
