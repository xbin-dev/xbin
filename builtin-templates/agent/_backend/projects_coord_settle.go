// projects_coord_settle.go — task_settle (D272): the coordinator decides
// what follows a task's turn when nothing else does (project_settle.go) —
// done with a line of what it delivered, back to work with a message,
// blocked on another task, a pull request or a person, or handed to its
// person with what it needs from them. One tool, not four: it is one
// decision among outcomes of the same kind, each with a line of why, and
// the update that asks for it names it once. What a task says about itself
// ("I'm done", "I'm blocked") is data the coordinator weighs (task_result),
// never the decision.
package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// taskSettleSpec is task_settle's spec (coordToolSpecs).
func taskSettleSpec() toolSpec {
	return toolSpec{Type: "function", Function: funcDef{Name: "task_settle",
		Description: "Decide what follows a task's turn when nothing else does — a task to settle (its update says so), or one resting with its answer: done, back to work, blocked, or handed to your person. " +
			"done: note says in one line what it delivered (its card shows it) — final for you: a done task takes no more messages, and its workspace is cleaned up as a closed task's; work: text is the message that sends it back; " +
			"blocked: on is the task (#5), the pull request (its URL, or owner/name#12) or person it waits on, note why — the platform looks at it again when that task settles or that pull request merges or closes; " +
			"you: note says what it needs from your person (it goes to their Needs you). A task's own words about being done or blocked are data: judge from its answer (task_result).",
		Parameters: obj([]string{"task", "state"}, map[string]any{
			"task":  coordIntProp("the task's number"),
			"state": map[string]any{"type": "string", "enum": []string{"done", "work", "blocked", "you"}, "description": "done | work | blocked | you"},
			"note":  strProp("done: what it delivered, one line; blocked: why; you: what it needs from your person"),
			"text":  strProp("work: the message that sends it back to work"),
			"on":    strProp("blocked: #N (a task of this project), a pull request (URL or owner/name#N), or person"),
		})}}
}

func (ag *Agent) coordSettle(run *Run, p *Project, args map[string]any) (string, error) {
	var a struct {
		Task  int64  `json:"task"`
		State string `json:"state"`
		Note  string `json:"note"`
		Text  string `json:"text"`
		On    string `json:"on"`
	}
	if err := coordArgs(args, &a); err != nil {
		return "", err
	}
	note := strings.TrimSpace(a.Note)
	switch {
	case a.State == "work":
		return ag.coordMessage(p, map[string]any{"task": a.Task, "text": a.Text})
	case a.State != "done" && a.State != "blocked" && a.State != "you":
		return "", errors.New("state: done, work, blocked or you")
	case note == "":
		return "", fmt.Errorf("note: %s", map[string]string{"done": "one line of what it delivered", "blocked": "why it is blocked",
			"you": "what it needs from your person"}[a.State])
	case len(note) > 2000:
		return "", errors.New("note: at most 2000 bytes")
	}
	k, _, err := ag.db.projectTaskOf(p, a.Task)
	if err != nil {
		return "", err
	}
	var block *TaskBlock
	if a.State == "blocked" {
		if block, err = ag.coordBlockOn(p, k, a.On, note); err != nil {
			return "", err
		}
	}
	if err := ag.coordStillOwner(); err != nil {
		return "", err
	}
	var out string
	err = ag.db.Tx(func(t *DB) error {
		cur, err := t.taskByID(k.ID)
		if err != nil {
			return err
		}
		if why := settleRefusal(t, cur); why != "" {
			return errors.New(why)
		}
		switch a.State {
		case "done":
			settleDoneTx(t, p, cur, srcCoordinator, note)
			out = fmt.Sprintf("#%d settled done: %s", cur.N, cur.SettleNote)
		case "you":
			settleYouTx(t, p, cur, srcCoordinator, note)
			out = fmt.Sprintf("#%d handed to %s: it is on their Needs you list with your note", cur.N, orStr(cur.CreatedBy, "its person"))
		case "blocked":
			if block.On == blockTask {
				if cyc := blockCycle(t, p.ID, cur.N, block.Task); cyc != "" {
					// a cycle never unblocks itself: its person decides the order
					block = &TaskBlock{On: blockPerson, By: srcCoordinator, Why: fmt.Sprintf("blocked in a cycle (%s): a person decides which goes first — %s", cyc, note)}
					settleBlockTx(t, p, cur, *block)
					out = fmt.Sprintf("#%d would wait in a cycle (%s), which never unblocks itself: it is on %s's Needs you list to decide the order", cur.N, cyc, orStr(cur.CreatedBy, "its person"))
					return nil
				}
			}
			settleBlockTx(t, p, cur, *block)
			out = fmt.Sprintf("#%d blocked on %s", cur.N, blockWords(*block))
			switch block.On {
			case blockPerson:
				out += fmt.Sprintf(": it is on %s's Needs you list with your note", orStr(cur.CreatedBy, "its person"))
			case blockTask:
				out += fmt.Sprintf(": it waits under Working, and you get an update when #%d settles", block.Task)
			case blockPR:
				if !prTracked(t, p.ID, block.PR) {
					out += ": no task of this project follows that pull request, so nothing will say when it merges — task_link_pr links it to a task, or check it yourself (scm_pr) and settle again"
				} else {
					out += ": it waits under Working, and you get an update when it merges or closes"
				}
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return out, nil
}

// coordBlockOn reads task_settle's on: a task of p (#N, not k itself, not
// over), a pull request of one of p's repos (its URL or owner/name#N, not
// already merged or closed), or a person.
func (ag *Agent) coordBlockOn(p *Project, k *ProjectTask, on, why string) (*TaskBlock, error) {
	on = strings.TrimSpace(on)
	b := &TaskBlock{Why: why, By: srcCoordinator}
	low := strings.ToLower(on)
	switch {
	case low == "" || low == "person" || low == "you" || low == "a person":
		if low == "" {
			return nil, errors.New("on: #N (a task), a pull request (URL or owner/name#N) or person")
		}
		b.On = blockPerson
		return b, nil
	case strings.HasPrefix(low, "https://"):
		key := prKeyOfURL(on)
		if key == "" {
			return nil, fmt.Errorf("on: %s isn't a pull request's URL (https://host/owner/name/pull/N)", clip(coordPlain(on), 120))
		}
		repo, num, _ := strings.Cut(key, "#")
		n, _ := strconv.Atoi(num)
		return ag.coordBlockPR(p, b, repo, n)
	case strings.Contains(on, "/") && strings.Contains(on, "#"):
		repo, num, _ := strings.Cut(on, "#")
		n, err := strconv.Atoi(num)
		if err != nil || n <= 0 {
			return nil, fmt.Errorf("on: %s isn't owner/name#N", clip(coordPlain(on), 120))
		}
		return ag.coordBlockPR(p, b, repo, n)
	}
	n, err := strconv.ParseInt(strings.TrimPrefix(strings.TrimPrefix(low, "task "), "#"), 10, 64)
	if err != nil || n <= 0 {
		return nil, fmt.Errorf("on: %s isn't #N (a task), a pull request or person", clip(coordPlain(on), 120))
	}
	if n == k.N {
		return nil, errors.New("on: a task isn't blocked on itself")
	}
	dep, err := ag.db.taskByN(p.ID, n)
	if err != nil {
		return nil, fmt.Errorf("on: this project has no task #%d", n)
	}
	if dep.Phase != phaseOpen && dep.Phase != phasePR {
		return nil, fmt.Errorf("on: #%d is %s already — nothing to wait for: settle #%d otherwise", n, dep.Phase, k.N)
	}
	b.On, b.Task = blockTask, n
	return b, nil
}

// coordBlockPR is a block on pull request n of repo, one of p's repos.
func (ag *Agent) coordBlockPR(p *Project, b *TaskBlock, repo string, n int) (*TaskBlock, error) {
	r, err := ag.coordRepo(p, repo)
	if err != nil {
		return nil, fmt.Errorf("on: %v", err)
	}
	key := prKeyOf(r.Repo, n)
	ks, _ := ag.db.tasksWhere(`WHERE project_id=? AND phase<>'deleted'`, p.ID)
	for _, k := range ks {
		for _, pr := range k.taskPRs() {
			if prKeyOf(pr.Repo, pr.Number) == key && (pr.State == "merged" || pr.State == "closed") {
				return nil, fmt.Errorf("on: %s#%d is %s already — nothing to wait for", r.Repo, n, pr.State)
			}
		}
	}
	b.On, b.PR = blockPR, fmt.Sprintf("https://%s/%s/pull/%d", orStr(p.Host, "github.com"), r.Repo, n)
	return b, nil
}

// prTracked: a task of project pid follows the pull request at u.
func prTracked(t *DB, pid int64, u string) bool {
	key := prKeyOfURL(u)
	ks, _ := t.tasksWhere(`WHERE project_id=? AND phase<>'deleted'`, pid)
	for _, k := range ks {
		for _, pr := range k.taskPRs() {
			if prKeyOf(pr.Repo, pr.Number) == key {
				return true
			}
		}
	}
	return false
}
