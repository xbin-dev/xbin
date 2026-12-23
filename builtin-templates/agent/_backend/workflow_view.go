// workflow_view.go — a workflow as people see it (D411, plans/agent-fanout.md
// §4): one JSON for the template's page, the workspace agent's dock, the Agent
// tab (over ACP) and the app.
package main

// workflowView is a workflow's state. The lists are never null.
type workflowView struct {
	ID          int64           `json:"id"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	State       string          `json:"state"` // running | done | failed | canceled
	Phases      []workflowPhase `json:"phases"`
	Log         []workflowLog   `json:"log"` // the last 50 lines
	Agents      int             `json:"agents"`
	Queued      int             `json:"queued"`
	Running     int             `json:"running"`
	Done        int             `json:"done"`
	Failed      int             `json:"failed"`
	Tokens      int64           `json:"tokens"`
	Budget      int64           `json:"budget"`
	Started     int64           `json:"started"`
	Ended       int64           `json:"ended"`
	Result      string          `json:"result"` // at most 4 KiB
	Error       string          `json:"error"`

	Script string `json:"script,omitempty"` // the detail's alone (GET /runs/{id}/workflow)
	Args   string `json:"args,omitempty"`
}

type workflowPhase struct {
	Title  string          `json:"title"` // "" = before any phase()
	Detail string          `json:"detail"`
	Agents []workflowAgent `json:"agents"`
}

type workflowAgent struct {
	Run     int64  `json:"run"` // 0 while queued, and for a reused answer
	Label   string `json:"label"`
	State   string `json:"state"` // queued | running | waiting | done | failed | canceled | reused
	Fork    bool   `json:"fork"`
	Steps   int    `json:"steps"`
	Tokens  int64  `json:"tokens"`
	Last    string `json:"last"` // its last step, at most 120 characters
	Started int64  `json:"started"`
	Ended   int64  `json:"ended"`
	Answer  string `json:"answer,omitempty"` // the detail's alone, at most 2 KiB
}

type workflowLog struct {
	At   int64  `json:"at"`
	Text string `json:"text"`
}
