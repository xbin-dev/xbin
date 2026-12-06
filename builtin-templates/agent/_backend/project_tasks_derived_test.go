package main

import "testing"

func TestTaskDerivedStartWindow(t *testing.T) {
	for _, c := range []struct {
		name          string
		k             ProjectTask
		status        string
		queued        bool
		col, st, wait string
	}{
		{"pending", ProjectTask{WS: wsPending, Phase: phaseOpen}, statusIdle, false, colQueued, taskQueued, ""},
		{"queued for a slot", ProjectTask{WS: wsQueued, Phase: phaseOpen}, statusIdle, true, colQueued, taskQueued, "slot"},
		{"preparing", ProjectTask{WS: wsPreparing, Phase: phaseOpen}, statusIdle, false, colWorking, taskPreparing, ""},
		{"ready, run idle, nothing yet", ProjectTask{WS: wsReady, Phase: phaseOpen}, statusIdle, false, colWorking, taskWorking, ""},
		{"ready, no run status", ProjectTask{WS: wsReady, Phase: phaseOpen}, "", false, colWorking, taskWorking, ""},
		{"turn ended with an answer", ProjectTask{WS: wsReady, Phase: phaseOpen, Last: "done"}, statusIdle, false, colNeedsYou, taskNeedsYou, "you"},
		{"settled to its person", ProjectTask{WS: wsReady, Phase: phaseOpen, Settle: settlePerson}, statusIdle, false, colNeedsYou, taskNeedsYou, "you"},
		{"waiting_input", ProjectTask{WS: wsReady, Phase: phaseOpen}, statusWaiting, false, colNeedsYou, taskNeedsYou, "you"},
		{"run error", ProjectTask{WS: wsReady, Phase: phaseOpen}, statusError, false, colNeedsYou, taskFailed, "you"},
		{"blocked on a person", ProjectTask{WS: wsReady, Phase: phaseOpen, Blocked: `{"on":"person"}`}, statusIdle, false, colNeedsYou, taskBlockedOn, "you"},
		{"signin", ProjectTask{WS: wsSignin, Phase: phaseOpen}, statusIdle, false, colNeedsYou, taskSignin, "signin"},
		{"workspace failed", ProjectTask{WS: wsFailed, Phase: phaseOpen}, statusIdle, false, colNeedsYou, taskFailed, "you"},
	} {
		col, st, wait := taskDerived(&c.k, c.status, nil, c.queued)
		if col != c.col || st != c.st || wait != c.wait {
			t.Errorf("%s: got %s/%s/%s, want %s/%s/%s", c.name, col, st, wait, c.col, c.st, c.wait)
		}
	}
}
