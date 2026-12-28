// needs_push.go — "Needs you" reaching a person's phone.
//
// The moments GET /needs lists — the agent (or a subagent) asks a question
// or wants an approval, a coding agent's or project's turn stopped part-way
// (judge.go, D198), a project's task was handed to its person or blocked on
// them (project_settle_needs.go, D272), an automation's run failed — also go out as a push
// notification to the xbin app of each person who would see them there
// (xbin.NotifyUserWith → POST /api/xbin/notify, which delivers only to people
// who can read this tile, through the workspace's push relay, sealed to the
// device). Tapping one opens the conversation: the link is `#c=<run>`.
//
// Who gets one is what /needs says, from the run's ACL alone — never from a
// request, so an admin viewing as someone (D64) never causes or receives one:
//
//   - a question or an approval: the people who may answer it — the owner
//     and participant members (a team-wide participant role is not a list of
//     people: they see it under Needs you when they look); a grant (D111)
//     only the owner;
//   - a failed automation run (schedule, watcher, channel, trigger): its owner.
//
// The engine hands the moment over after its transaction commits and never
// waits. After a short grace the run is read again and nothing is sent if it
// moved on (answered at once, by someone looking). One per run and state
// within dedupeFor — per question or approval, so a new question in the same
// run is news again, but a run (or a schedule) that keeps failing is one —
// until it ends: the same thing after that is news again. And at most
// userBurst per person, refilled one per userEvery, over every run of this
// tile: past it one goes quiet, but never one that waits for the person
// (D438: what is stuck on them they will see). xbind has its own limits on
// top (per tile, per person). One that waits and wasn't taken is sent again
// (sendRetry).
//
// Each is a row in the person's notification inbox (D347) at its level
// (autoLevel): what finished is quiet, anything else stays in front of them
// until it is done — which is when, for each, is notify_ends.go. An xbind
// without the inbox ignores the level and the group and pushes as before.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	xbin "github.com/xbin-dev/xbin/sdk"
	"github.com/xbin-dev/xbin/sdk/acp"
)

// The needs a push is sent for (GET /needs reasons).
const (
	needQuestion = acp.NeedQuestion
	needApproval = acp.NeedApproval
	needFailed   = "failed"
	needLogin    = acp.NeedLogin // a coding agent waits for a sign-in (D147 §4.3.9)
)

type needsPusher struct {
	send func(ctx context.Context, n xbin.UserNotification) error
	// sendResult, when set, sends as send does and answers what xbind made
	// of it (xbin.NotifyUserResult: the level it stored, a budget's mark) —
	// notify_user's answer; nil: send, with an empty result.
	sendResult func(ctx context.Context, n xbin.UserNotification) (xbin.NotifyResult, error)
	// resolve says a notification is done, or was seen (xbin.ResolveNotification);
	// nil: nothing ever is. probe asks what xbind keeps of a person's
	// notifications (probeInbox); nil: assumed today's.
	resolve func(ctx context.Context, user, ref, state string) error
	probe   func(ctx context.Context) (rev int, ok bool)
	log     *DB           // where what was sent is kept (notify_log); nil: an end xbind didn't take is said once
	grace   time.Duration // wait this long, then send only if the run still needs it
	now     func() time.Time

	dedupeFor time.Duration // the same thing is sent once in this window, unless it ended
	userBurst int           // per person: at most this many at once…
	userEvery time.Duration // …refilled one per this

	mu    sync.Mutex
	sent  map[string]time.Time  // ref|state|fingerprint|person → when
	users map[string]*needsRate // person → their budget
	tries map[string]int        // the same key → how often xbind didn't take it
	// what xbind said of its inbox, and when (notify_wire.go inbox)
	inboxAt  time.Time
	inboxRev int
	lines    map[string]chan struct{} // ref → the last of what is being said about it (notify_wire.go inLine)
	wg       sync.WaitGroup           // background resolves
}

type needsRate struct {
	tokens float64
	at     time.Time
}

func newNeedsPusher(send func(context.Context, xbin.UserNotification) error) *needsPusher {
	return &needsPusher{send: send, grace: 3 * time.Second, now: time.Now,
		dedupeFor: 6 * time.Hour, userBurst: 10, userEvery: 6 * time.Minute,
		sent: map[string]time.Time{}, users: map[string]*needsRate{}, tries: map[string]int{}}
}

// needsMoment tells the pusher that run may need someone now (it started
// waiting, or failed). Called after the transaction that did it committed.
func (ag *Agent) needsMoment(runID int64) {
	if ag == nil || ag.needs == nil {
		return
	}
	p := ag.needs
	if p.grace <= 0 {
		go p.check(ag, runID)
		return
	}
	time.AfterFunc(p.grace, func() { p.check(ag, runID) })
}

// needsPush is one notification to one person. root is the conversation
// it opens (0: a project's page); group and groupTitle are its place in the
// person's inbox (the conversation, c=<root>; a project's digest:
// proj=<id>). ref is its collapse id; place the automation whose failures
// are one (autoPlace).
type needsPush struct {
	state, user, title, body, link, fingerprint string
	acts                                        []xbin.NotificationAction // its buttons (needs_acts.go)
	run, root                                   int64
	group, groupTitle                           string
	ref, place                                  string
	quieted                                     bool // over the person's budget here (admit)
	// its row, when that was written with what raised it (notify_log, pending):
	// it goes only if nothing ended it since. 0: deliver writes one, and what
	// is told is looked at again after it went (stillNeeds)
	id int64
}

func (n needsPush) key() string {
	return strings.Join([]string{n.ref, n.state, n.fingerprint, n.user}, "|")
}

// autoLevel is the inbox level of an automatic notification by its kind,
// and whether it waits for the person (D438). A question, an approval (a
// grant's too), a coding agent's sign-in and a hosted conversation paused for
// its host are stuck on them: important. A project task handed to them or
// blocked on them, a turn that stopped part-way and a pull request that is
// theirs to review and merge (Needs you's review) wait at normal. A failure and
// a project's CI stuck they must know. What finished is quiet: a turn, every
// task of a project. inbox: what
// xbind keeps (needsPusher.inbox); before D438 the levels were others, and a
// quiet one never reached a phone.
func autoLevel(kind string, inbox int) (level string, needs bool) {
	old := inbox < inboxTwo
	switch kind {
	case needQuestion, needApproval, needLogin:
		return xbin.NotificationImportant, true
	case needHosted:
		if !old {
			return xbin.NotificationImportant, true
		}
	case needHanded, needBlocked:
		return xbin.NotificationNormal, true
	case needUnfinished, pushPRReady:
		return xbin.NotificationNormal, !old
	case pushAllDone:
		return xbin.NotificationQuiet, false
	case pushFinished:
		if !old {
			return xbin.NotificationQuiet, false
		}
	}
	return xbin.NotificationNormal, false
}

// note is n as the SDK sends it to an xbind that keeps inbox.
func (n needsPush) note(inbox int) xbin.UserNotification {
	lvl, needs := autoLevel(n.state, inbox)
	if n.quieted {
		lvl = xbin.NotificationQuiet
	}
	return xbin.UserNotification{User: n.user, Title: n.title, Body: n.body, Link: n.link, Kind: n.state, CollapseID: n.ref,
		Level: lvl, Needs: needs, Group: n.group, GroupTitle: clip(n.groupTitle, 100), Actions: n.acts}
}

// deliver sends n and records it (notify_log). ok: xbind took it.
func (p *needsPusher) deliver(ag *Agent, n needsPush) bool {
	wait, leave := p.inLine(n.ref)
	defer leave()
	wait()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	inbox := p.inbox(ctx)
	un := n.note(inbox)
	if n.quieted && inbox == inboxNone { // no levels there: it would interrupt after all
		log.Printf("notify: %s is over %d per %s; dropped %s (%s)", n.user, p.userBurst, p.userEvery, n.ref, n.state)
		ag.db.dropNote(n.id)
		return false
	}
	// kept before it goes: what ends it while it is on its way finds it, and is told after it (inLine)
	id := n.id
	if id == 0 {
		id = ag.db.logNotify(n.row(un, noteSending))
	} else if !ag.db.claimNote(id, n.row(un, noteSending)) {
		return false // over before it went: it would have stood for good
	}
	res, err := p.sendWithResult(ctx, un)
	kept := orStr(res.Level, un.Level)
	if err != nil || res.Suppressed { // (suppressed: nobody was told)
		kept = ""
	}
	ag.db.settleNotify(id, n.ref, n.user, kept)
	if err != nil {
		log.Printf("notify: %s (%s) to %s: %v", n.ref, n.state, n.user, err)
	}
	return err == nil
}

// row is n as notify_log keeps it.
func (n needsPush) row(un xbin.UserNotification, state string) notifyRow {
	return notifyRow{Ref: n.ref, User: n.user, Root: n.root, Run: n.run, Place: n.place, Kind: n.state,
		Level: un.Level, Needs: un.Needs, Title: n.title, FP: n.fingerprint, State: state}
}

// check reads the run as it is now and pushes what it needs, to whom.
func (p *needsPusher) check(ag *Agent, runID int64) {
	for _, n := range ag.needsPushes(runID) {
		if n.state == needFailed {
			// its run alone doesn't say whether it still stands (another run of the schedule may have gone well
			// since, or the schedule is gone): its row does, written as it failed (noteFailure)
			if n.id = ag.db.pendingFailure(runID, n.user); n.id == 0 {
				continue
			}
		}
		if !p.admit(&n) {
			ag.db.dropNote(n.id)
			continue
		}
		if !p.deliver(ag, n) {
			p.sendAgain(ag, runID, n)
			continue
		}
		if n.id == 0 && !ag.stillNeeds(runID, n) {
			// answered while it went out (the status hook saw no row yet): take it back now
			ag.db.endNotes("", `run=? AND kind=? AND user=?`, runID, n.state, n.user)
			continue
		}
		// said to have finished, before it was known that it asks or stopped part-way: one thing is said once
		ag.db.endNotes("", `run=? AND kind='`+pushFinished+`' AND user=?`, runID, n.user)
	}
}

// sendRetry is when one that waits for its person and that xbind didn't take
// (it restarts, this agent is past its flood bound) is tried again.
var sendRetry = []time.Duration{15 * time.Second, time.Minute, 5 * time.Minute, 30 * time.Minute}

func (p *needsPusher) sendAgain(ag *Agent, runID int64, n needsPush) {
	_, needs := autoLevel(n.state, inboxTwo)
	p.mu.Lock()
	try := p.tries[n.key()]
	p.tries[n.key()] = try + 1
	delete(p.sent, n.key()) // it was not said
	p.mu.Unlock()
	if needs && try < len(sendRetry) {
		time.AfterFunc(sendRetry[try], func() { p.check(ag, runID) })
	}
}

// stillNeeds: run still asks n.user what n says.
func (ag *Agent) stillNeeds(runID int64, n needsPush) bool {
	for _, m := range ag.needsPushes(runID) {
		if m.user == n.user && m.state == n.state && m.fingerprint == n.fingerprint {
			return true
		}
	}
	return false
}

// needsPushes is what run needs right now, one entry per person to tell —
// nothing when it no longer waits or failed.
func (ag *Agent) needsPushes(runID int64) []needsPush {
	run, err := ag.db.getRun(runID)
	if err != nil {
		return nil
	}
	root := run
	if run.ParentID != 0 {
		if root, err = ag.db.getRun(rootOf(run)); err != nil {
			return nil
		}
	}
	var state, body, fp string
	agent := agentNameOf(run)
	ownerOnly := false // a grant is the owner's alone to answer (grants.go)
	acts := needActs{run: run.ID}
	switch {
	case run.Status == statusWaiting:
		pend := parsePending(run.Pending)
		acts.pend = pend
		if h := pend.Harness; h != nil { // a coding agent's park, in its own words
			state, body, fp, acts.whole = harnessPush(run, pend)
			break
		}
		if pp := pend.Project; pend.Kind == pendKindProject { // a task's workspace waits for a person (project_gate.go)
			host := "its repository's host"
			if p, err := ag.db.getProject(root.OriginID); err == nil && p.Host != "" {
				host = p.Host
			}
			switch {
			case pp != nil && pp.WS == wsSignin:
				state, agent, body = needLogin, host, "Its workspace waits for you to sign in to "+host+"."
			case pp != nil && pp.WS == wsBlocked:
				state, body = needBlocked, "Its cleanup was refused: it holds work that isn't pushed."
			default: // a failure is told as the project's (task-failed)
				return nil
			}
			fp = pp.WS
			break
		}
		if pend.Kind == "approval" {
			state = needApproval
			body, fp = approvalWords(pend)          // needs_text.go
			if says, ok := approvalSays(pend); ok { // what it is about, and under it all of what would run
				acts.whole = true
				body += "\n" + says
			}
			ownerOnly = pend.Grant != ""
		} else {
			state = needQuestion
			acts.asked = run.Result
			body = acp.Need{Kind: acp.NeedQuestion, What: plainText(run.Result)}.Text() // the question, else "The agent is waiting for your answer."
			fp = run.Result
		}
	case (run.Status == statusIdle || run.Status == statusDone) && run.ParentID == 0:
		v := ag.db.verdictOf(run.ID) // a turn that stopped part-way (judge.go, D198)
		if run.Status != statusIdle || !v.shown() {
			// a project task handed to its person, or blocked on them (project_settle_needs.go)
			var ok bool
			if state, body, fp, ok = ag.db.settleAskPush(run); !ok {
				return nil
			}
			break
		}
		state = needUnfinished
		name := "The agent"
		if h := harnessSummaryOf(run); h != nil {
			if n, _ := h["name"].(string); n != "" {
				name = n
			}
		}
		body = name + " stopped before finishing"
		if v.Reason != "" {
			body += ": " + clip(v.Reason, 200)
		}
		fp = fmt.Sprint(v.JudgedMs)
		acts.mark = v.JudgedMs
	case run.Status == statusError && run.ParentID == 0 && automationOrigin(run.Origin):
		state = needFailed
		body = "The automation's run failed"
		if e := strings.TrimSpace(plainText(run.Result)); e != "" {
			body += ": " + clip(e, 200)
		}
		// no fingerprint: a run that keeps failing (a watcher, a session)
		// is one push per dedupe window, not one per failed turn
	default:
		return nil
	}
	if state == needApproval && ag.db.isProjectTask(root) { // GET /needs says action: no one watches a task's turn
		body = "Action required — " + body
	}
	acl, err := ag.db.loadACL(root.ID) // fresh: who may answer NOW
	if err != nil {
		return nil
	}
	var users []string
	if person(acl.owner) {
		users = append(users, acl.owner)
	}
	if state != needFailed && !ownerOnly {
		for u, role := range acl.members {
			if role == roleParticipant && person(u) && u != acl.owner {
				users = append(users, u)
			}
		}
	}
	// only who may still act on it: a project's run is capped by the
	// project's own levels (a creator removed from it, or made a viewer,
	// is asked nothing)
	kept := users[:0]
	for _, u := range users {
		if acl.level(who{kind: whoUser, user: u}) >= lvParticipant {
			kept = append(kept, u)
		}
	}
	users = kept
	title := clip(strings.TrimSpace(root.Title), 100)
	if title == "" {
		title = fmt.Sprintf("Conversation %d", root.ID)
	}
	title = headed(needHead(state, agent), projectPushTitle(ag.db, root, title)) // a project's run: "<project> — " before its own (projects_coord_push.go)
	sum := sha256.Sum256([]byte(fp))
	acts.kind = state
	buttons := acts.actions()
	ref, place := needsRef(run.ID), ""
	if state == needFailed {
		ref, place = failureRef(run)
	}
	out := make([]needsPush, 0, len(users))
	for _, u := range users {
		out = append(out, needsPush{state: state, user: u, title: title, body: body, acts: buttons, run: run.ID, root: root.ID,
			link: fmt.Sprintf("#c=%d", run.ID), fingerprint: hex.EncodeToString(sum[:8]), ref: ref, place: place,
			group: fmt.Sprintf("c=%d", root.ID), groupTitle: groupTitleOf(ag.db, root)})
	}
	return out
}

// needHead is what a notification is, in the words its title begins with:
// what the person can do about it (acp.Need's, where it is one of those).
func needHead(state, agent string) string {
	switch state {
	case needApproval, needQuestion, needLogin:
		return acp.Need{Kind: state, Agent: agent}.Heading()
	case needUnfinished:
		return "Stopped early"
	case needHanded:
		return "Handed to you"
	case needBlocked:
		return "Blocked on you"
	}
	return "Failed"
}

// agentNameOf is the coding agent that answers run ("" the built-in one).
func agentNameOf(run *Run) string {
	if h := harnessSummaryOf(run); h != nil {
		name, _ := h["name"].(string)
		return name
	}
	return ""
}

// needsRef is the collapse id of what a run needs: one for the run. The
// workspace agent's is the one xbind sends its notices under (it words them
// itself), so that an answer here ends them there.
func needsRef(run int64) string {
	if wsMode() {
		return fmt.Sprintf("agent-conv:%d", run)
	}
	return fmt.Sprintf("needs:%d", run)
}

// admit applies the dedupe and the person's budget: false, it was said
// already; over the budget it goes quiet, unless it waits for them.
func (p *needsPusher) admit(n *needsPush) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now()
	for k, at := range p.sent {
		if now.Sub(at) >= p.dedupeFor {
			delete(p.sent, k)
			delete(p.tries, k)
		}
	}
	key := n.key()
	if _, dup := p.sent[key]; dup {
		return false
	}
	r := p.users[n.user]
	if r == nil {
		r = &needsRate{tokens: float64(p.userBurst), at: now}
		p.users[n.user] = r
	}
	if p.userEvery > 0 {
		r.tokens += float64(now.Sub(r.at)) / float64(p.userEvery)
		if r.tokens > float64(p.userBurst) {
			r.tokens = float64(p.userBurst)
		}
	}
	r.at = now
	if r.tokens >= 1 {
		r.tokens--
	} else if _, needs := autoLevel(n.state, inboxTwo); !needs {
		n.quieted = true
	}
	p.sent[key] = now
	return true
}

// forget: what refs said is over, so the same thing again is news.
func (p *needsPusher) forget(refs ...string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, m := range refs {
		for k := range p.sent {
			if strings.HasPrefix(k, m+"|") {
				delete(p.sent, k)
				delete(p.tries, k)
			}
		}
	}
}

// harnessNeed is a coding agent's park as a push: its state, body and
// fingerprint.
func harnessNeed(run *Run, p pendingState) (state, body, fp string) {
	state, body, fp, _ = harnessPush(run, p)
	return state, body, fp
}

// harnessPush is harnessNeed and whether the body says all of what would run
// (whole) — a command, then said as it is, not by its title. A form's
// question is said by what its fields ask: its message only leads to them.
func harnessPush(run *Run, p pendingState) (state, body, fp string, whole bool) {
	name := "The coding agent"
	if h := harnessSummaryOf(run); h != nil {
		name, _ = h["name"].(string)
	}
	state, body, fp = harnessNeedOf(name, p)
	switch state {
	case needApproval:
		if says, ok := harnessSays(p.Harness); ok {
			return state, name + " needs your approval: " + harnessTitle(p.Harness) + "\n" + says, fp, true
		}
	case needQuestion:
		if q := questionWords(p.Harness); q != "" {
			body = clip(q, needTextMax)
		}
	}
	return state, body, fp, false
}

// harnessNeedOf is harnessNeed for the coding agent called name.
// The words are sdk/acp's (Need: the ones xbind's notifications use for a
// tile agent session).
func harnessNeedOf(name string, p pendingState) (state, body, fp string) {
	n := acp.Need{Kind: acp.NeedQuestion, Agent: name}
	switch p.Kind {
	case "login":
		n.Kind = acp.NeedLogin
	case "approval":
		n.Kind = acp.NeedApproval
		if t := p.Harness.Tool; t != nil {
			n.What = orStr(t.Title, orStr(t.Label, t.Kind))
		}
	default:
		n.What = plainText(p.Harness.Message)
	}
	return n.Kind, n.Text(), p.Park
}

// person: an owner or member that is a person (not unowned, not a component).
func person(u string) bool { return u != "" && !strings.HasPrefix(u, "el:") }

// automationOrigin: runs an automation started — their failures are news
// (GET /needs "failed").
func automationOrigin(o string) bool {
	switch o {
	case "", "chat", "api", "held", "analysis": // an analysis is no automation (trace_analyses.go)
		return false
	}
	return true
}

// plainText is markdown as a notification shows it: no emphasis marks or
// heading hashes, one line.
func plainText(s string) string {
	r := strings.NewReplacer("**", "", "__", "", "`", "")
	lines := strings.Fields(r.Replace(strings.TrimSpace(s)))
	return strings.TrimLeft(strings.Join(lines, " "), "# ")
}
