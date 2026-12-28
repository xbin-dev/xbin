package push

// door.go — notify_user, the door's tool (D343, D347): a tile agent session
// tells its own person something on purpose — in their inbox and, unless
// quiet, on their phone — at a level it picks. Offered to every agent
// session that holds the tile API (every provider; sub-agents and
// scheduled runs included). It is the session's `POST /notify` — the same
// route its terminal's token reaches, served in-process as that token's
// principal (server.ServeAPIAs) — so who it may reach, the tile's limits,
// a non-primary deployment and the person's caps are judged there, once.
// What the door adds: the person is the session's own (a terminal token
// may notify no one else), the link and the group are the session
// (agent/<session>), and its own budgets per session and person (doorBudget).

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/xbin-dev/xbin/internal/agenttools"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/inbox"
	"github.com/xbin-dev/xbin/internal/util"
)

// DoorToolName is the door's notification tool.
const DoorToolName = "notify_user"

// NotifyRule is when to notify and how, in the words every place that
// teaches it uses (TestNotifyRuleEverywhere): the door's tool, the
// workspace's AGENTS.md, the docs.
const NotifyRule = "Notify only when the person can do something about it, say in the title what; quiet for what finished; " +
	"otherwise it stays in front of them until it is done, so say when it is."

// doorDesc is the tool's description; doorRules its paragraph of the
// server's instructions (short: the instructions are near their size
// budget).
const (
	doorDesc = "Notify this session's person — in their notification inbox and on their phone — while they are not watching. " + NotifyRule + " " +
		"level: quiet when something they asked for has finished (a result to pick up when they like); normal (the default) when they must act on it or must know it; " +
		"important when acting late would cost them. A normal or important one stays on their screens until they put it away or you say it is done: " +
		"give it a key, and once it is done call this again with the key and done: true. " +
		"Opening it opens this session; you choose neither who gets it nor where it leads. " +
		"Not for progress, not for questions, and not at the end of a turn they are watching: they read your reply. " +
		"In a scheduled run, call it only when its prompt's condition is met: a check that finds nothing sends nothing, not even a quiet one. " +
		"The answer says the level it was kept at — their settings and the budgets can lower it."
	doorRules = "notify_user tells this session's person something while they are not watching, and opens this session. " + NotifyRule +
		" (Its key, with done: true.) A few an hour, never for progress, questions or the end of a turn they watch."
)

// DoorBudgets are the door's own budgets on notify_user calls that
// interrupt (normal or important), on top of xbind's per tile and person:
// per session in any ten minutes (a turn's worth) and an hour, and for
// important ones per session an hour and per person a day.
var DoorBudgets = struct {
	PerTenMinutes, PerHour, ImportantPerHour, ImportantPerDay int
}{PerTenMinutes: 3, PerHour: 6, ImportantPerHour: 2, ImportantPerDay: 6}

var doorKeyRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// doorNow is the door budgets' clock (tests move it).
var doorNow = time.Now

// doorKey marks a request the door's tool makes: the session it comes from
// and its tile (a context value, which no HTTP client can set). POST
// /notify takes the session's link and group from it.
type doorKey struct{}

// held: the door's own budget made the call quiet (its row's trail says
// budget, not quiet: trail.go).
type doorCall struct {
	session, tile string
	held          bool
}

// doorOf is the door call r is, if the principal is that session's own
// (its terminal token's, on its tile).
func doorOf(r *http.Request, p auth.Principal, tile string) (doorCall, bool) {
	d, ok := r.Context().Value(doorKey{}).(doorCall)
	if !ok || d.session == "" || p.Via != "terminal" || p.Component != tile || d.tile != tile {
		return doorCall{}, false
	}
	return d, true
}

// Serve serves one request of xbind's own API as p (server.ServeAPIAs).
type Serve func(w http.ResponseWriter, r *http.Request, p auth.Principal)

// DoorTool is the door's notify_user: get is the push plane once it
// exists, serve the server's ServeAPIAs (boot registers the door's tools
// before either is made; nil: not offered, or "still starting").
func DoorTool(get func() *Service, serve func() Serve) agenttools.Tool {
	b := &doorBudget{now: func() time.Time { return doorNow() }}
	return agenttools.Tool{
		Name: DoorToolName, Title: "Notify your person", Description: doorDesc, Rules: doorRules,
		Schema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{` +
			`"title":{"type":"string","maxLength":80,"description":"what to do, its verb first (Renew the key by Friday), or what is ready or happened (at most 80 characters; required unless done)"},` +
			`"body":{"type":"string","maxLength":400,"description":"the one or two facts they need (plain text, at most 400 characters)"},` +
			`"level":{"type":"string","enum":["quiet","normal","important"],"description":"what it asks of them: quiet (something finished; no sound, ends when they open it), normal (the default: act on it or know it; stays until done or put away), important (the same, and acting late would cost them)"},` +
			`"key":{"type":"string","description":"optional, a–z 0–9 - (at most 40), e.g. price-below-100: what done names, and a later call with the same key replaces this notification instead of adding one; in a scheduled job it holds across its runs"},` +
			`"done":{"type":"boolean","description":"true only to end an earlier one, with its key and nothing else: what you told them under it is done; it goes from their screens and nothing is sent"}}}`),
		Offered: func(ses agenttools.Session) bool {
			if get == nil || get() == nil || ses.Tile == "" || !ses.API {
				return false
			}
			_, ok := ses.Who()
			return ok
		},
		Handle: func(ctx context.Context, ses agenttools.Session, args json.RawMessage) (agenttools.Result, error) {
			var a struct {
				Title, Body, Level, Key string
				Done                    bool
			}
			if err := agenttools.DecodeArgs(args, &a); err != nil {
				return agenttools.Result{}, err
			}
			var sv Serve
			if serve != nil {
				sv = serve()
			}
			s := get()
			if s == nil {
				return agenttools.Errorf("xbind keeps no notifications here: nothing was sent"), nil
			}
			if a.Done {
				res := s.doorDone(ctx, ses, strings.TrimSpace(a.Key), sv)
				if !res.IsError && strings.TrimSpace(a.Title+a.Body) != "" {
					res.Text += " Its title and body were not sent: done only ends what you told them before."
				}
				return res, nil
			}
			return s.doorNotify(ctx, ses, a.Title, a.Body, a.Level, a.Key, b, sv), nil
		},
	}
}

// doorNotify is one notify_user call of ses.
func (s *Service) doorNotify(ctx context.Context, ses agenttools.Session, title, body, asked, key string, b *doorBudget, serve Serve) agenttools.Result {
	title, cutT := cutChars(plainLine(title), 80)
	body, cutB := cutChars(strings.TrimSpace(body), 400)
	asked = strings.ToLower(strings.TrimSpace(asked))
	key = strings.TrimSpace(key)
	switch {
	case title == "":
		return agenttools.Errorf("notify_user needs a title: what happened, in plain words")
	case asked == "":
		asked = string(inbox.Normal)
	case asked != string(inbox.Quiet) && asked != string(inbox.Normal) && asked != string(inbox.Important):
		return agenttools.Errorf("level is quiet, normal or important (not %q)", clipText(asked, 20))
	}
	if key != "" && !doorKeyRE.MatchString(key) {
		return agenttools.Errorf("key is 1–40 of a–z 0–9 - (e.g. price-below-100), not %q", clipText(key, 50))
	}
	if serve == nil {
		return agenttools.Errorf("xbind is still starting: nothing was sent")
	}
	p, ok := ses.Who()
	if !ok {
		return agenttools.Errorf("this session's token no longer authenticates: nothing was sent")
	}
	person := p.UserID
	if person == "" {
		person = OwnerUser // the owner token's session (notifier: its terminal notifies the owner)
	}
	level, why, undo := b.take(ses.ID, person, asked)
	ref := doorRef(ses, key)
	req := map[string]any{"user": person, "title": title, "body": body, "kind": "notify", "collapseId": ref, "level": level}
	raw, _ := json.Marshal(req)
	held := level == string(inbox.Quiet) && asked != string(inbox.Quiet)
	w, err := doorPost(context.WithValue(ctx, doorKey{}, doorCall{session: ses.ID, tile: ses.Tile, held: held}), "/api/xbin/notify", raw, p, serve)
	if err != nil {
		undo()
		return agenttools.Errorf("%s", err.Error())
	}
	var out struct {
		Error      string `json:"error"`
		ID         string `json:"id"`
		Level      string `json:"level"`
		Limited    bool   `json:"limited"`
		Why        string `json:"why"`
		Suppressed bool   `json:"suppressed"`
	}
	_ = json.Unmarshal(w.buf.Bytes(), &out)
	cut := ""
	if cutT || cutB {
		cut = " (Cut to 80 characters of title and 400 of body.)"
	}
	switch {
	case w.status == http.StatusTooManyRequests: // past the flood bound and its quiet room (flood.go): xbind's words, with the numbers
		undo()
		return agenttools.Result{Text: "Not sent: " + orText(out.Error, "xbin is holding this tile's notifications back for now") +
			". xbin takes more in " + orText(w.header.Get("Retry-After"), "a few") + " s; say it in your reply instead."}
	case w.status >= 300:
		undo()
		return agenttools.Result{Text: "Not sent: " + orText(out.Error, http.StatusText(w.status)) + "."}
	case out.Suppressed:
		undo()
		return agenttools.Result{Text: "Not sent: this session works on a deployment that is not its tile's primary, which never notifies anyone (xbin lists it as would-notify)."}
	case s.o.Inbox != nil && out.ID == "":
		undo()
		return agenttools.Result{Text: "Not sent: " + person + " has turned this tile's notifications off."}
	}
	got := orText(out.Level, level)
	var t strings.Builder
	if got == string(inbox.Quiet) {
		fmt.Fprintf(&t, "Kept in %s's inbox as quiet: no sound, not counted.", person)
	} else {
		// listed, not "sent": whether a phone got it is the person's to read
		// (D391), never the sender's
		fmt.Fprintf(&t, "Listed in %s's notifications as %s.", person, got)
	}
	if got != asked {
		t.WriteString(" You asked " + asked + ": ")
		switch {
		case why != "":
			t.WriteString(why + ".")
		case out.Limited && out.Why != "":
			t.WriteString(out.Why + ".") // the flood bound (flood.go)
		case out.Limited:
			t.WriteString("xbin's budget for this tile's notifications to them is spent for now, so it was stored lower.")
		default:
			t.WriteString("their settings hold this tile's notifications to " + got + ".")
		}
	}
	t.WriteString(" Opening it opens this session.")
	if key != "" {
		t.WriteString(" A later call with the key " + key + " replaces it; with done: true it says it is done.")
	} else if got != string(inbox.Quiet) {
		t.WriteString(" It stays in front of them until they put it away: without a key you can't say it is done.")
	}
	t.WriteString(cut)
	return agenttools.Result{Text: t.String(), Structured: map[string]any{"sentTo": person, "level": got, "asked": asked, "ref": ref}}
}

// doorDone is a notify_user call of ses that says key's thing is done: the
// session's own POST /notify/resolve.
func (s *Service) doorDone(ctx context.Context, ses agenttools.Session, key string, serve Serve) agenttools.Result {
	switch {
	case !doorKeyRE.MatchString(key):
		return agenttools.Errorf("done needs the key you notified with (1–40 of a–z 0–9 -), not %q", clipText(key, 50))
	case serve == nil:
		return agenttools.Errorf("xbind is still starting: nothing was changed")
	}
	p, ok := ses.Who()
	if !ok {
		return agenttools.Errorf("this session's token no longer authenticates: nothing was changed")
	}
	ref := doorRef(ses, key)
	raw, _ := json.Marshal(map[string]any{"ref": ref})
	w, err := doorPost(ctx, "/api/xbin/notify/resolve", raw, p, serve)
	if err != nil {
		return agenttools.Errorf("%s", err.Error())
	}
	if w.status >= 300 {
		var out struct{ Error string }
		_ = json.Unmarshal(w.buf.Bytes(), &out)
		return agenttools.Result{Text: "Not changed: " + orText(out.Error, http.StatusText(w.status)) + "."}
	}
	return agenttools.Result{Text: "Done: nothing under the key " + key + " stands in front of them any more.", Structured: map[string]any{"done": true, "ref": ref}}
}

// doorPost is one of the door's own requests to xbind's API, as p.
func doorPost(ctx context.Context, path string, body []byte, p auth.Principal, serve Serve) (*doorAnswer, error) {
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://xbin"+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	hr.Header.Set("Content-Type", "application/json")
	hr.RemoteAddr = "192.0.2.0:0" // nobody's address: nothing keyed on a client's applies
	w := &doorAnswer{header: http.Header{}}
	serve(w, hr, p)
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w, nil
}

// doorRef is a call's collapse id: its key's — the session's
// (agent:<session>:<key>), or a scheduled job's across its runs
// (job:<job>:<key>) — or the call's own. xbind's ids are 16 hex digits, so
// a 40-character key fits the 64 a ref may have; a longer id cuts the key.
func doorRef(ses agenttools.Session, key string) string {
	scope := doorScope(ses.ID, ses.Job)
	if key == "" {
		key = "n-" + util.RandomToken(4)
	}
	if room := 64 - len(scope) - 1; len(key) > room && room > 0 {
		key = key[:room]
	}
	return scope + ":" + key
}

// doorScope is where a key holds: a scheduled job's runs, or one session.
func doorScope(session, job string) string {
	if job != "" {
		return "job:" + job
	}
	return "agent:" + session
}

// doorBudget is the door's budgets, in memory: a session's calls, and a
// person's important ones.
type doorBudget struct {
	now func() time.Time

	mu      sync.Mutex
	session map[string][]doorSpent // a session's calls that interrupt, newest last
	person  map[string][]time.Time // a person's important calls
}

type doorSpent struct {
	at        time.Time
	important bool
}

// take is the level a call asking asked goes at, and why it is lower (with
// the numbers); it is counted at once (two calls at once see each other) —
// undo takes it back when nothing was sent.
func (b *doorBudget) take(session, person, asked string) (level, why string, undo func()) {
	undo = func() {}
	if asked == string(inbox.Quiet) {
		return asked, "", undo
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()
	if b.session == nil {
		b.session, b.person = map[string][]doorSpent{}, map[string][]time.Time{}
	}
	b.prune(now)
	spent := b.session[session]
	count := func(within time.Duration, important bool) int {
		n := 0
		for _, x := range spent {
			if now.Sub(x.at) < within && (!important || x.important) {
				n++
			}
		}
		return n
	}
	bb, level := DoorBudgets, asked
	if level == string(inbox.Important) {
		if n := count(time.Hour, true); n >= bb.ImportantPerHour {
			level, why = string(inbox.Normal), fmt.Sprintf("this session already sent %d important notifications in the last hour (at most %d an hour)", n, bb.ImportantPerHour)
		} else if n := len(b.person[person]); n >= bb.ImportantPerDay {
			level, why = string(inbox.Normal), fmt.Sprintf("%s already got %d important notifications from agent sessions in the last 24 hours (at most %d a day)", person, n, bb.ImportantPerDay)
		}
	}
	if n := count(10*time.Minute, false); n >= bb.PerTenMinutes {
		return string(inbox.Quiet), fmt.Sprintf("this session already sent %d notifications in the last ten minutes (at most %d)", n, bb.PerTenMinutes), undo
	}
	if n := count(time.Hour, false); n >= bb.PerHour {
		return string(inbox.Quiet), fmt.Sprintf("this session already sent %d notifications in the last hour (at most %d an hour)", n, bb.PerHour), undo
	}
	x := doorSpent{at: now, important: level == string(inbox.Important)}
	b.session[session] = append(spent, x)
	if x.important {
		b.person[person] = append(b.person[person], now)
	}
	undo = func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if l := b.session[session]; len(l) > 0 {
			for i := len(l) - 1; i >= 0; i-- {
				if l[i] == x {
					b.session[session] = append(l[:i:i], l[i+1:]...)
					break
				}
			}
		}
		if x.important {
			if l := b.person[person]; len(l) > 0 {
				for i := len(l) - 1; i >= 0; i-- {
					if l[i].Equal(now) {
						b.person[person] = append(l[:i:i], l[i+1:]...)
						break
					}
				}
			}
		}
	}
	return level, why, undo
}

// prune drops what no budget counts any more (under b.mu).
func (b *doorBudget) prune(now time.Time) {
	for k, l := range b.session {
		i := 0
		for i < len(l) && now.Sub(l[i].at) >= time.Hour {
			i++
		}
		if i == len(l) {
			delete(b.session, k)
		} else if i > 0 {
			b.session[k] = append([]doorSpent(nil), l[i:]...)
		}
	}
	for k, l := range b.person {
		i := 0
		for i < len(l) && now.Sub(l[i]) >= 24*time.Hour {
			i++
		}
		if i == len(l) {
			delete(b.person, k)
		} else if i > 0 {
			b.person[k] = append([]time.Time(nil), l[i:]...)
		}
	}
}

// doorAnswer keeps POST /notify's answer (small).
type doorAnswer struct {
	header http.Header
	status int
	buf    bytes.Buffer
}

func (w *doorAnswer) Header() http.Header { return w.header }
func (w *doorAnswer) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
}
func (w *doorAnswer) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if w.buf.Len()+len(p) > 64<<10 {
		return 0, fmt.Errorf("the answer is too large")
	}
	return w.buf.Write(p)
}

// plainLine is s on one line, without markdown's emphasis marks.
func plainLine(s string) string {
	s = strings.NewReplacer("**", "", "__", "", "`", "").Replace(s)
	return strings.TrimLeft(strings.Join(strings.Fields(s), " "), "# ")
}

// cutChars is s cut to n characters; cut says it was.
func cutChars(s string, n int) (string, bool) {
	if utf8.RuneCountInString(s) <= n {
		return s, false
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:n-1])) + "…", true
}

func clipText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func orText(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
