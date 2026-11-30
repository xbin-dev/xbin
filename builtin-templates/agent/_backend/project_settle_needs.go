// project_settle_needs.go — a task handed to its person, or blocked on
// them (D272; project_settle.go), is an ask everywhere a task's question
// is: in GET /needs (the template's Needs you, on the web and in the app,
// and what they count) and GET /projects/{pid}/needs — reason handed or
// blocked, the coordinator's (or the platform's) words, who said them —
// and as a push to the people a question of its run reaches (needs_push.go:
// the same grace, dedupe, budget and collapse id), titled as that
// question's would be, the coordinator's words quoted in its body as
// theirs. A task that is its person's without anyone asking — no
// coordinator settles it (settle person), or their own turn's answer —
// is none of these.
package main

import (
	"fmt"
	"unicode"
	"unicode/utf8"
)

// GET /needs reasons (and push kinds) of a task at rest that asks its person.
const (
	needHanded  = "handed"  // its coordinator, or the platform when it didn't decide, handed it to them
	needBlocked = "blocked" // blocked on a person
)

// settleAsk is what a task's rest asks of its person: why (needHanded |
// needBlocked), in whose words (Text, By: srcCoordinator | "platform"),
// since when (unix ms).
type settleAsk struct {
	Reason, Text, By string
	Since            int64
}

// settleAskOf is what task k, its run in status, asks of its person — ok
// false when nothing (it works, waits for something else, is settled, or
// is theirs unasked). taskDerived's order: its workspace and its run come
// first.
func (k *ProjectTask) settleAskOf(status string) (settleAsk, bool) {
	if k.Phase != phaseOpen || k.RunID == 0 || k.WS != wsReady || (status != statusIdle && status != statusDone) {
		return settleAsk{}, false
	}
	if b := k.block(); b != nil {
		if b.On != blockPerson {
			return settleAsk{}, false
		}
		return settleAsk{Reason: needBlocked, Text: b.Why, By: orStr(b.By, srcCoordinator), Since: b.Ms}, true
	}
	if k.Settle != settleYou {
		return settleAsk{}, false
	}
	return settleAsk{Reason: needHanded, Text: k.SettleNote, By: orStr(k.SettleBy, srcCoordinator), Since: k.SettleMs}, true
}

// settleAskNeeds is GET /needs's rows for project tasks at rest that ask
// their person (settleAskOf), among the conversations where (the caller's
// ACL and the list's scope, with args) lets through — for those who may act
// in the task (a participant), each once (listed: in for another reason).
func settleAskNeeds(c who, where string, args []any, listed map[int64]bool) []map[string]any {
	if !agent.db.features {
		return nil
	}
	runs, err := agent.db.queryRuns(`r WHERE r.parent_id=0 AND `+where+` AND r.origin=? AND r.status IN ('idle','done')
		AND r.id IN (SELECT run_id FROM project_tasks WHERE phase='open' AND run_id<>0 AND (settle=? OR blocked<>''))
		ORDER BY r.activity_ms DESC LIMIT 50`, append(append([]any{}, args...), originProject, settleYou)...)
	if err != nil {
		return nil
	}
	var ids []int64
	for _, x := range runs {
		ids = append(ids, x.ID)
	}
	states := agent.db.userStates(c.user, ids)
	var out []map[string]any
	for _, x := range runs {
		if listed[x.ID] {
			continue
		}
		k := agent.db.taskByRun(x.ID)
		if k == nil {
			continue
		}
		ask, ok := k.settleAskOf(x.Status)
		if !ok {
			continue
		}
		if a, err := agent.aclOf(x.ID); err != nil || a.level(c) < lvParticipant {
			continue
		}
		out = append(out, withNeedsProject(agent.db, map[string]any{"run": agent.convItem(x, c, states[x.ID]), "reason": ask.Reason,
			"subRun": 0, "text": clip(ask.Text, needTextMax), "since": ask.Since, "by": ask.By}, x))
	}
	return out
}

// settleAskPush is a push's kind, body and fingerprint for root run (a
// task's conversation at rest) that asks its person — ok false when it
// doesn't. Its body quotes the coordinator's words as theirs; the
// platform's are its own.
func (d *DB) settleAskPush(run *Run) (state, body, fp string, ok bool) {
	if !d.features || run.Origin != originProject || run.ParentID != 0 {
		return "", "", "", false
	}
	k := d.taskByRun(run.ID)
	if k == nil {
		return "", "", "", false
	}
	ask, ok := k.settleAskOf(run.Status)
	if !ok {
		return "", "", "", false
	}
	text := clip(plainText(ask.Text), 200)
	switch {
	case ask.By != srcCoordinator: // the platform's words: the coordinator didn't decide
		body = upperFirst(orStr(text, "It waits for you."))
	case ask.Reason == needBlocked:
		body = "Its coordinator says it is blocked on you: “" + text + "”"
	default:
		body = "Its coordinator handed it to you: “" + text + "”"
	}
	return ask.Reason, body, fmt.Sprintf("%s:%d:%s", ask.Reason, ask.Since, ask.Text), true
}

// settleAskMoment: task k now asks its person (handed to them, blocked on
// them) — the push goes once this transaction commits (needsMoment).
func settleAskMoment(t *DB, k *ProjectTask) {
	if k.RunID == 0 {
		return
	}
	id := k.RunID
	t.AfterCommit(func() { projAg().needsMoment(id) })
}

// upperFirst is s with its first letter a capital.
func upperFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 || !unicode.IsLower(r) {
		return s
	}
	return string(unicode.ToUpper(r)) + s[n:]
}
