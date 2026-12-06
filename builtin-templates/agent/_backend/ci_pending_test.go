package main

import (
	"strings"
	"testing"
)

// A task whose turn ended with its PR's checks running waits for CI, not
// for a person; red or settled checks keep their words.
func TestTaskDerivedChecksPending(t *testing.T) {
	k := &ProjectTask{WS: wsReady, Phase: phaseOpen, PRs: []byte(`[{"repo":"acme/web","number":42,"state":"open","checks":"pending"}]`)}
	if col, st, wf := taskDerived(k, statusIdle, nil, false); st != taskCI || wf != "ci" || col != colPR {
		t.Fatalf("pending: %s %s %s", col, st, wf)
	}
	k.Settle = settleYou // its coordinator handed it to a person: theirs, whatever the checks do
	if col, st, wf := taskDerived(k, statusIdle, nil, false); st != taskNeedsYou || wf != "you" || col != colNeedsYou {
		t.Fatalf("handed to a person while its checks run: %s %s %s", col, st, wf)
	}
	k.Settle = ""
	k.PRs = []byte(`[{"repo":"acme/web","number":42,"state":"open","checks":"none"}]`)
	k.Last = "pushed the fix" // its turn ended (a task with nothing said yet is starting: TestTaskDerivedStartWindow)
	if _, st, _ := taskDerived(k, statusIdle, nil, false); st != taskNeedsYou {
		t.Fatalf("no checks: %s", st)
	}
}

// The judge is told, while the task's checks run, that reporting only them
// is delivering; the stricter prompt stays otherwise.
func TestJudgeNotesPendingChecks(t *testing.T) {
	if !strings.Contains(judgePendingNote, "delivered=true") || !strings.Contains(judgePendingNote, "has not") {
		t.Fatal("the note must excuse pending checks and still flag abandoned blockers")
	}
	k := &ProjectTask{PRs: []byte(`[{"state":"open","checks":"pending"}]`)}
	if !taskChecksPending(k, nil) || taskChecksPending(k, &CISummary{State: "success"}) {
		t.Fatal("taskChecksPending")
	}
}
