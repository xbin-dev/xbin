// ws_kids_flow.go — workflows of a workspace agent (D411; workflow_tool.go
// is the tool, workflow_pass.go runs it): offered to the conversation while
// its person's switch is on, its agents children that look and never act
// (ws_kids.go), its result data as theirs is (ws_kids_frame.go).
package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
)

// wsFlowsOff: the person switched workflows off, as xbind last said (GET
// /delegate/state's workflows; false from an xbind before it, and until it
// was read).
var wsFlowsOff atomic.Bool

// wsFlowTokens are the person's two figures for a workflow's tokens: past
// Warn it is called large, past Max it starts no more agents; 0: not set.
type wsFlowTokens struct {
	Warn int `json:"warn,omitempty"`
	Max  int `json:"max,omitempty"`
}

var wsFlowTokensSaid atomic.Pointer[wsFlowTokens]

// wsLearnFlows keeps what st says of the person's switch and figures
// (wsLearnState). "off" is off; a word a later xbind may add is on.
func wsLearnFlows(st wsState) {
	wsFlowsOff.Store(st.Workflows == "off")
	wsFlowTokensSaid.Store(st.WorkflowTokens)
}

// wsFlowRefused is why the conversation may not start a workflow now (nil:
// it may): the switch, from a state read at most a second old. A tool list
// made before it was turned off doesn't decide.
func wsFlowRefused(name string) error {
	if name != workflowToolName {
		return nil
	}
	_ = wsOffCached()
	if wsFlowsOff.Load() {
		return errors.New("workflow: your person switched workflows off (their preferences for coding agents: Let xbin Agent run workflows). Do the work yourself, or with sub-agents (subagent_spawn)")
	}
	return nil
}

// wsFlowWords are what the tool says of a workflow elsewhere and isn't so
// here, and what is.
var wsFlowWords = strings.NewReplacer(
	"No two agents write the same file. ", "Its agents look and never act, as your sub-agents do: what should be done they say, and the result says it to you. ",
	"`Look for bugs in ${f}. Answer with …`", "`Look at the tile ${f}: is anything failing? Answer with …`",
	"['a.js','b.js']", "['apps/a','apps/b']", "Review the change", "Check every tile")

// wsFlowSpec is `workflow` as a workspace agent's conversation is offered it.
func wsFlowSpec(s toolSpec) toolSpec {
	s.Function.Description = wsFlowWords.Replace(s.Function.Description)
	s = wsSpecProps(s, func(props map[string]any) {
		props["path"] = strProp("instead of script: a session file that holds it (file_write)")
	})
	return s
}

// wsSpecProps is s with its arguments changed by f, on a copy.
func wsSpecProps(s toolSpec, f func(props map[string]any)) toolSpec {
	params, props := map[string]any{}, map[string]any{}
	for k, v := range s.Function.Parameters {
		params[k] = v
	}
	if p, ok := params["properties"].(map[string]any); ok {
		for k, v := range p {
			props[k] = v
		}
	}
	f(props)
	params["properties"] = props
	s.Function.Parameters = params
	return s
}

func init() {
	// the tokens, in a workspace agent: its person's figures, not its config's
	ofConfig := workflowTokens
	workflowTokens = func(c Config) (warn, most int64) {
		if wsMode() {
			c.WorkflowWarnTokens, c.MaxWorkflowTokens = 0, 0
			if s := wsFlowTokensSaid.Load(); s != nil {
				c.WorkflowWarnTokens, c.MaxWorkflowTokens = s.Warn, s.Max
			}
		}
		return ofConfig(c)
	}
	// path, in a workspace agent: one of the conversation's session files
	// (ws_files.go), by its name. It has no other file.
	template := workflowFile
	workflowFile = func(ctx context.Context, ag *Agent, run *Run, cfg Config, path string) (string, error) {
		if !wsMode() {
			return template(ctx, ag, run, cfg, path)
		}
		s, err := wsSessionAt(ag.db, run)
		if err != nil {
			return "", err
		}
		f, err := ag.db.wsSessFileOf(s, path)
		if err != nil {
			return "", err
		}
		if f.Bytes > maxWorkflowScript {
			return "", fmt.Errorf("%s is no script: at most %d KiB", f.Name, maxWorkflowScript>>10)
		}
		return f.Text, nil
	}
}
