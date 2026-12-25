package agentprefs

import "fmt"

// workflows.go — "Let xbin Agent run workflows" (D411): Prefs.Workflows,
// "on" | "off". A workflow is a script the agent writes that runs many
// agents of its own: more tokens than it spends alone, so its person may
// say no — for xbin Agent in their tile sessions (told at the session's
// start: XBIN_AGENT_WORKFLOWS=off) and as their workspace agent (GET
// /delegate/state). A word rather than a flag: a later xbind may add one
// between the two, which this one reads as on and keeps.

// The values of Prefs.Workflows.
const (
	WorkflowsOn  = "on"
	WorkflowsOff = "off"
)

// WorkflowsAllowed reports whether userID's agents may run workflows: yes
// unless they turned them off (a nil store, an unknown person and a file
// that can't be read are yes — the default).
func (s *Store) WorkflowsAllowed(userID string) bool {
	return s == nil || userID == "" || s.Get(userID).Workflows != WorkflowsOff
}

// WorkflowTokens are a person's two figures for the tokens the agents of one
// workflow spend together, output and uncached input (D418): past Warn it is
// marked as large and goes on, past Max it starts no more agents. 0 — not
// set — is the agent's own: large at three million, and no limit.
type WorkflowTokens struct {
	Warn int `json:"warn,omitempty"`
	Max  int `json:"max,omitempty"`
}

// The bounds of either figure.
const (
	workflowTokensLeast = 1000
	workflowTokensMost  = 1_000_000_000
)

// WorkflowTokensOf is what userID set (the zero value: nothing).
func (s *Store) WorkflowTokensOf(userID string) WorkflowTokens {
	if s == nil || userID == "" {
		return WorkflowTokens{}
	}
	if t := s.Get(userID).WorkflowTokens; t != nil {
		return *t
	}
	return WorkflowTokens{}
}

func (t *WorkflowTokens) check() error {
	for _, f := range []struct {
		name string
		n    int
	}{{"warn", t.Warn}, {"max", t.Max}} {
		if f.n != 0 && (f.n < workflowTokensLeast || f.n > workflowTokensMost) {
			return fmt.Errorf("workflowTokens.%s: %d to %d tokens, or null for none set", f.name, workflowTokensLeast, workflowTokensMost)
		}
	}
	return nil
}

// checkWorkflows checks what a patch says of workflows: only that, so a
// word a newer xbind left there stays when something else is changed.
func checkWorkflows(patch map[string]any) error {
	v, has := patch["workflows"]
	if !has || v == nil || v == WorkflowsOn || v == WorkflowsOff {
		return nil
	}
	return fmt.Errorf(`workflows: "on" or "off", not %v`, v)
}
