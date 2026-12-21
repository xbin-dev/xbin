// notify.go — notify_user (D347): the agent tells a person something on
// purpose, at a level it chooses — in their notification inbox (which every
// device of theirs shares) and, unless it is quiet, on their phone.
//
// The tool fixes what the model must not choose: the person is the one the
// conversation belongs to (a project task's: the task's person; a
// schedule's or a trigger's run: its owner's), and opening it opens this
// conversation (a project coordinator's: its project). Offered to every
// top-level run (a core tool, as it sends text only to the run's own
// person) — never to a subagent, a channel's run or a trigger that answers
// into a chat (its answer is posted there), a hosted conversation, a tile
// agent session (xbind's door has its own, D343) or the sealed workspace
// agent (its notices are xbind's words, D241).
//
// Budgets, on top of xbind's own per tile and person: notifyBudget. A call
// over one is recorded as quiet — kept in the person's inbox, never pushed —
// or, over the important ones, as normal, and the answer says which budget
// with its numbers. The answer says what xbind made of it too: a person's
// cap for this agent, or xbind's budget, may store it lower — past its flood
// bound xbind keeps it quiet and says why, in its words — and past that
// xbind refuses it: the answer then gives xbind's words and how many of the
// turn's calls it refused (D347).
package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// The arguments' bounds.
const (
	notifyTitleMax = 80  // characters
	notifyBodyMax  = 400 // characters
	notifyKeyMax   = 40
)

// notifyBudgets are the template's budgets on notify_user calls that
// interrupt (normal or important): per turn and per place an hour, where a
// place is the conversation — an automation's runs share their
// automation's — and for important ones per place an hour and per person a
// day across this agent.
var notifyBudgets = struct {
	PerTurn, PerHour, ImportantPerHour, ImportantPerDay int
}{PerTurn: 3, PerHour: 6, ImportantPerHour: 2, ImportantPerDay: 6}

var notifyKeyRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// notifyUserDesc is the tool's description (its first sentence is pinned
// in tooldesc_test.go).
const notifyUserDesc = "Notify the person this conversation belongs to — in their notification inbox and on their phone — of something they need to know while they are not watching: " +
	"a result they asked to be told about, something a scheduled or triggered check found, a deadline. " +
	"Opening it brings them here; you choose neither who gets it nor where it leads. " +
	"Not for progress, not for questions (ask_user asks them), and not at the end of a turn they are watching: they read your reply. " +
	"level: normal (the default); important only when acting late would cost them; quiet for an FYI that must not interrupt. " +
	"In a scheduled or triggered run, call it only when the goal's condition is met; if nothing is worth telling, don't call it. " +
	"The answer says the level it was kept at — their settings and the budgets can lower it."

func notifyUserSpec() toolSpec {
	return toolSpec{Type: "function", Function: funcDef{
		Name: "notify_user", Description: notifyUserDesc,
		Parameters: obj([]string{"title"}, map[string]any{
			"title": strProp("what happened, in plain words (at most 80 characters)"),
			"body":  strProp("the one or two facts they need (plain text, at most 400 characters)"),
			"level": map[string]any{"type": "string", "enum": []string{xbin.NotificationQuiet, xbin.NotificationNormal, xbin.NotificationImportant},
				"description": "how much it asks of them: quiet (in the inbox, never pushed), normal (the default), important (acting late would cost them)"},
			"key": strProp("optional, a–z 0–9 - (at most 40): a later call with the same key replaces this notification instead of adding one, " +
				"e.g. price-below-100; in an automation it holds across its runs"),
		}),
	}}
}

// notifyOffered: a run of cfg at depth is offered notify_user (a hosted
// conversation's runs are dropped apart: hostedToolSpecs).
func notifyOffered(cfg Config, depth int) bool {
	return depth == 0 && !cfg.Channel && !tileMode() && !wsMode()
}

// unwatchedLine is the line the prompt of a run nobody watches carries — a
// schedule's, a watcher's or a trigger's — saying how to tell the person.
func unwatchedLine(run *Run, cfg Config) string {
	if run == nil || run.ParentID != 0 || !notifyOffered(cfg, run.Depth) || cfg.denied("notify_user") || hostedID(run.ID) {
		return ""
	}
	switch run.Origin {
	case "schedule", "trigger":
		return "\n\nNobody watches this run: notify_user is how you tell the person something; your answer is kept under Automations either way."
	case "watcher":
		return "\n\nNobody watches this run: notify_user is how you tell the person something. A round where you call it (or state_changed) is kept under Automations; the others are discarded."
	}
	return ""
}

// notifyTarget is who a run's notify_user reaches and where it leads.
type notifyTarget struct {
	user        string // "" nobody: why says why
	why         string
	root        int64
	link        string // #c=<root>, a coordinator's #proj=<id>
	group       string // c=<root>, proj=<id>
	groupTitle  string
	place       string // the budgets' and the keys' scope: c<root>, or <origin>:<id> for an automation's runs
	placeIsAuto bool
}

// notifyTargetOf is root's notification target.
func (ag *Agent) notifyTargetOf(root *Run) notifyTarget {
	t := notifyTarget{root: root.ID, link: fmt.Sprintf("#c=%d", root.ID), group: fmt.Sprintf("c=%d", root.ID),
		place: fmt.Sprintf("c%d", root.ID), groupTitle: groupTitleOf(ag.db, root)}
	user := root.Owner
	switch ref := ag.db.projectRefOf(root); {
	case ref.isTask():
		if k := ag.db.taskByRun(root.ID); k != nil && person(k.CreatedBy) {
			user = k.CreatedBy // the task's person
		}
	case ref.isCoordinator():
		t.link, t.group = fmt.Sprintf("#proj=%d", ref.ID), fmt.Sprintf("proj=%d", ref.ID)
		if p, err := ag.db.getProject(ref.ID); err == nil {
			t.groupTitle = p.Name
		}
	}
	switch root.Origin {
	case "schedule", "watcher", "trigger":
		if root.OriginID != 0 {
			t.place, t.placeIsAuto = fmt.Sprintf("%s:%d", root.Origin, root.OriginID), true
		}
	}
	switch {
	case user == "":
		t.why = "this conversation belongs to no one in particular (it is the team's), so there is no person to tell"
		return t
	case !person(user):
		t.why = "this conversation belongs to " + strings.TrimPrefix(user, "el:") + ", a tile, not a person"
		return t
	}
	acl, err := ag.db.loadACL(root.ID)
	if err != nil || acl.level(who{kind: whoUser, user: user}) < lvViewer {
		t.why = user + " can no longer see this conversation"
		return t
	}
	t.user = user
	return t
}

// notifyRef is the collapse id of a notify_user call: its key's (scoped to
// its place) or, without one, the call's own — "_<row>", in xbind's
// collapse alphabet (A–Z a–z 0–9 . _ : -, which refused the "#" this once
// used: every call without a key was "Not sent") and never a key's (a key
// is a–z 0–9 -).
func notifyCallRef(t notifyTarget, key string, id int64) string {
	if key != "" {
		return "notify:" + t.place + ":" + key
	}
	return fmt.Sprintf("notify:%s:_%d", t.place, id)
}

// toolNotify runs notify_user for run.
func (ag *Agent) toolNotify(ctx context.Context, run *Run, cfg Config, args map[string]any) (string, error) {
	if !notifyOffered(cfg, run.Depth) || hostedID(run.ID) {
		return "", fmt.Errorf("notify_user is not available in this conversation")
	}
	title, cutT := cutChars(plainText(argStr(args, "title")), notifyTitleMax)
	body, cutB := cutChars(strings.TrimSpace(argStr(args, "body")), notifyBodyMax)
	asked := strings.ToLower(strings.TrimSpace(argStr(args, "level")))
	key := strings.TrimSpace(argStr(args, "key"))
	switch {
	case title == "":
		return "", fmt.Errorf("notify_user needs a title: what happened, in plain words")
	case asked == "":
		asked = xbin.NotificationNormal
	case asked != xbin.NotificationQuiet && asked != xbin.NotificationNormal && asked != xbin.NotificationImportant:
		return "", fmt.Errorf("level is quiet, normal or important (not %q)", clip(asked, 20))
	}
	if key != "" && !notifyKeyRE.MatchString(key) {
		return "", fmt.Errorf("key is 1–%d of a–z 0–9 - (e.g. price-below-100), not %q", notifyKeyMax, clip(key, 50))
	}
	p := ag.needs
	if p == nil {
		return "Not sent: this agent sends no notifications (its instance turned them off).", nil
	}
	root, err := ag.db.getRun(rootOf(run))
	if err != nil {
		return "", err
	}
	if run.Origin == "watcher" {
		ag.db.markWatchChanged(run.ID) // worth telling is worth keeping: the round stays (as with state_changed)
	}
	tgt := ag.notifyTargetOf(root)
	if tgt.user == "" {
		return "Not sent: " + tgt.why + ". Your answer stays in this conversation.", nil
	}
	if !p.hasInbox(ctx) && asked == xbin.NotificationQuiet {
		return "Not sent: this xbind keeps no notification inbox, so a quiet notification has nowhere to go. Your answer stays in this conversation.", nil
	}
	// the budgets and the row, in one transaction: two calls at once see each other
	var level, why string
	var id int64
	var replaced bool
	if err := ag.db.Tx(func(t *DB) error {
		level, why = t.notifyBudget(root, tgt, asked, nowMs())
		var e error
		id, replaced, e = t.reserveNotify(tgt, key, asked, level)
		return e
	}); err != nil {
		return "", err
	}
	ref := notifyCallRef(tgt, key, id)
	un := xbin.UserNotification{User: tgt.user, Title: title, Body: body, Link: tgt.link, Kind: "notify", CollapseID: ref,
		Level: level, Group: tgt.group, GroupTitle: clip(tgt.groupTitle, 100)}
	sctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	res, err := p.sendWithResult(sctx, un)
	cancel()
	ag.db.settleNotify(id, ref, tgt.user, err == nil && !res.Suppressed)
	refused := 0
	if errors.Is(err, xbin.ErrNotifyRateLimited) {
		refused = ag.db.refuseNotify(id, root.ID)
	}
	inbox := p.hasInbox(ctx)
	return notifyAnswer(notifyOutcome{target: tgt, asked: asked, sent: level, budgetWhy: why, res: res, err: err,
		inbox: inbox, key: key, replaced: replaced, cut: cutT || cutB, refused: refused}), nil
}

// refuseNotify marks a call xbind refused past its flood bound (an unsent
// row of its own kind: no budget spent) and answers how many of root's
// calls this turn xbind refused, this one included.
func (d *DB) refuseNotify(id, root int64) int {
	_, _ = d.q.Exec(`UPDATE notify_log SET state='refused' WHERE id=?`, id)
	var started int64
	_ = d.q.QueryRow(`SELECT turn_started FROM runs WHERE id=?`, root).Scan(&started)
	n := 0
	_ = d.q.QueryRow(`SELECT count(*) FROM notify_log WHERE root=? AND kind='notify' AND state='refused' AND at_ms>=?`, root, started*1000).Scan(&n)
	return max(n, 1)
}

// sendWithResult sends n and answers what xbind made of it (sendResult),
// or send's error with an empty result.
func (p *needsPusher) sendWithResult(ctx context.Context, n xbin.UserNotification) (xbin.NotifyResult, error) {
	if p.sendResult != nil {
		return p.sendResult(ctx, n)
	}
	return xbin.NotifyResult{}, p.send(ctx, n)
}

// notifyBudget is the level a notify_user call asking asked is sent at,
// and why it is lower (with the numbers; "" as asked). Over an important
// budget it steps down to normal; over the budgets of everything that
// interrupts, to quiet.
func (d *DB) notifyBudget(root *Run, tgt notifyTarget, asked string, nowMs int64) (level, why string) {
	level = asked
	if asked == xbin.NotificationQuiet {
		return level, ""
	}
	count := func(where string, args ...any) int {
		var n int
		_ = d.q.QueryRow(`SELECT count(*) FROM notify_log WHERE kind='notify' AND state NOT IN ('unsent','refused') AND `+where, args...).Scan(&n)
		return n
	}
	hour, day := nowMs-time.Hour.Milliseconds(), nowMs-24*time.Hour.Milliseconds()
	where := "this conversation"
	if tgt.placeIsAuto {
		where = "this automation"
	}
	b := notifyBudgets
	if level == xbin.NotificationImportant {
		if n := count(`place=? AND level='important' AND at_ms>?`, tgt.place, hour); n >= b.ImportantPerHour {
			level, why = xbin.NotificationNormal, fmt.Sprintf("%s already sent %d important notifications in the last hour (at most %d an hour)", where, n, b.ImportantPerHour)
		} else if n := count(`user=? AND level='important' AND at_ms>?`, tgt.user, day); n >= b.ImportantPerDay {
			level, why = xbin.NotificationNormal, fmt.Sprintf("%s already got %d important notifications from this agent in the last 24 hours (at most %d a day)", tgt.user, n, b.ImportantPerDay)
		}
	}
	var started int64
	_ = d.q.QueryRow(`SELECT turn_started FROM runs WHERE id=?`, root.ID).Scan(&started)
	if n := count(`root=? AND level IN ('normal','important') AND at_ms>=?`, root.ID, started*1000); n >= b.PerTurn {
		return xbin.NotificationQuiet, fmt.Sprintf("you already sent %d notifications this turn (at most %d a turn)", n, b.PerTurn)
	}
	if n := count(`place=? AND level IN ('normal','important') AND at_ms>?`, tgt.place, hour); n >= b.PerHour {
		return xbin.NotificationQuiet, fmt.Sprintf("%s already sent %d notifications in the last hour (at most %d an hour)", where, n, b.PerHour)
	}
	return level, why
}

// reserveNotify writes a notify_user call's row before it is sent (state
// pending: counted by the budgets of the calls after it) — its ref is the
// key's, else the row's own. replaced: a notification with that key is
// live for the person.
func (d *DB) reserveNotify(tgt notifyTarget, key, asked, level string) (id int64, replaced bool, err error) {
	if key != "" {
		var n int
		_ = d.q.QueryRow(`SELECT count(*) FROM notify_log WHERE ref=? AND user=? AND state IN ('', 'read')`,
			notifyCallRef(tgt, key, 0), tgt.user).Scan(&n)
		replaced = n > 0
	}
	err = d.q.QueryRow(`INSERT INTO notify_log (ref, user, root, run, place, kind, asked, level, needs, state, at_ms)
		VALUES ('', ?, ?, 0, ?, 'notify', ?, ?, 0, 'pending', ?) RETURNING id`,
		tgt.user, tgt.root, tgt.place, asked, level, nowMs()).Scan(&id)
	if err != nil {
		return 0, false, err
	}
	_, err = d.q.Exec(`UPDATE notify_log SET ref=? WHERE id=?`, notifyCallRef(tgt, key, id), id)
	return id, replaced, err
}

// settleNotify settles a reserved row: sent (live; an earlier live one of
// its ref and person is taken over), or not (unsent: no budget spent).
func (d *DB) settleNotify(id int64, ref, user string, sent bool) {
	_ = d.Tx(func(t *DB) error {
		if !sent {
			_, err := t.q.Exec(`UPDATE notify_log SET state='unsent' WHERE id=?`, id)
			return err
		}
		if _, err := t.q.Exec(`UPDATE notify_log SET state='over' WHERE ref=? AND user=? AND id<>? AND state IN ('', 'read')`, ref, user, id); err != nil {
			return err
		}
		_, err := t.q.Exec(`UPDATE notify_log SET state='' WHERE id=?`, id)
		return err
	})
}

// notifyOutcome is what notifyAnswer says.
type notifyOutcome struct {
	target          notifyTarget
	asked, sent     string // the level asked; the level sent (after this agent's budgets)
	budgetWhy       string
	res             xbin.NotifyResult
	err             error
	inbox, replaced bool
	key             string
	cut             bool
	refused         int // xbind refused it past its flood bound: how many of this turn's it refused
}

// notifyAnswer is the tool's answer: its first line says what was kept, for
// whom, at what level ("Listed in <user>'s notifications as <level>…",
// "Kept in <user>'s inbox as quiet…", "Not sent: …" — model/tool-heads.js
// reads it), then why the level is lower than asked, with the numbers.
// Never whether a phone got it: that is the person's to read (D391), and
// an agent is told nothing of their devices.
func notifyAnswer(o notifyOutcome) string {
	u := o.target.user
	switch {
	case errors.Is(o.err, xbin.ErrNotifyRateLimited): // past xbind's flood bound and its quiet room: its words, and the count
		words := strings.TrimPrefix(strings.TrimPrefix(o.err.Error(), xbin.ErrNotifyRateLimited.Error()), ": ")
		if words == "" {
			words = "xbin is holding this agent's notifications back for now"
		}
		calls := "1 notify_user call"
		if o.refused > 1 {
			calls = fmt.Sprintf("%d notify_user calls", o.refused)
		}
		return fmt.Sprintf("Not sent: %s. xbin has refused %s of yours this turn: say what they held in your answer instead; it stays in this conversation.", words, calls)
	case o.err != nil:
		return "Not sent: " + o.err.Error()
	case o.res.Suppressed:
		return "Not sent: this agent runs as a deployment that is not its tile's primary, which never notifies anyone (xbin lists it as would-notify)."
	case o.inbox && o.res.ID == "":
		return "Not sent: " + u + " has turned this agent's notifications off. Your answer stays in this conversation."
	}
	level := o.sent
	if o.inbox && o.res.Level != "" {
		level = o.res.Level
	}
	var b strings.Builder
	switch {
	case !o.inbox:
		fmt.Fprintf(&b, "Handed to xbin for %s: this xbind keeps no notification inbox and no levels.", u)
	case level == xbin.NotificationQuiet:
		fmt.Fprintf(&b, "Kept in %s's inbox as quiet: not pushed, not counted.", u)
	default:
		fmt.Fprintf(&b, "Listed in %s's notifications as %s.", u, level)
	}
	if o.inbox && level != o.asked {
		b.WriteString(" You asked " + o.asked + ": ")
		switch {
		case o.budgetWhy != "":
			b.WriteString(o.budgetWhy + ".")
		case o.res.Limited && o.res.Why != "":
			b.WriteString(o.res.Why + ".") // xbind's flood bound, in its words with its numbers
		case o.res.Limited:
			b.WriteString("xbin's budget for this agent's notifications to them is spent for now, so it was stored lower.")
		default:
			b.WriteString("their settings hold this agent's notifications to " + level + ".")
		}
	}
	if o.target.link != "" {
		where := "this conversation"
		if strings.HasPrefix(o.target.link, "#proj=") {
			where = "this project"
		}
		b.WriteString(" Opening it opens " + where + ".")
	}
	if o.replaced {
		b.WriteString(" It replaced your earlier notification with the key " + o.key + ".")
	}
	if o.cut {
		fmt.Fprintf(&b, " (Cut to %d characters of title and %d of body.)", notifyTitleMax, notifyBodyMax)
	}
	return b.String()
}

// xbinCallRefused is why xbin_call may not make this call ("" it may):
// xbind's routes that tell people something in this tile's name — POST
// /notify (with /notify/resolve: a person's inbox and phone) and POST
// /tile-report (a toast in every signed-in person's shell, the tile's
// status line) — are the backend's own. With them a model would choose
// whom to tell and what the notification opens, past notify_user's
// budgets. Reading the tiles' reports (GET /tile-report) tells nobody
// anything and stays. Read as xbind reads the path: percent-decoded, its
// dot segments and doubled slashes resolved.
func xbinCallRefused(method, p string) string {
	u, err := url.Parse("http://xbin" + p)
	if err != nil {
		return "path: " + err.Error()
	}
	clean := path.Clean("/" + u.Path)
	reads := method == http.MethodGet || method == http.MethodHead
	switch {
	case clean == "/api/xbin/notify" || strings.HasPrefix(clean, "/api/xbin/notify/"):
		return "xbin_call does not reach " + clean + ": notify the person with notify_user — it reaches the one this conversation belongs to and opens it"
	case !reads && (clean == "/api/xbin/tile-report" || strings.HasPrefix(clean, "/api/xbin/tile-report/")):
		return "xbin_call does not write " + clean + " (it would show your words to everyone signed in): notify the person with notify_user"
	}
	return ""
}

// cutChars is s cut to n characters (runes); cut says it was.
func cutChars(s string, n int) (string, bool) {
	if utf8.RuneCountInString(s) <= n {
		return s, false
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:n-1])) + "…", true
}
