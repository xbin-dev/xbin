package term

import (
	"encoding/json"

	"github.com/xbin-dev/xbin/internal/agent"
	sdkacp "github.com/xbin-dev/xbin/sdk/acp"
)

// endFlows is the last word on the workflows (D411) that ran as the session
// ended: the newest view of each, stopped. The log keeps a running
// workflow's views only until the next one (agent/flowview.go), so without
// it the kept log of a session that crashed or was closed would show the
// call and none of its agents. The pump's, before the session is saved.
func (s *Session) endFlows(m *Manager) {
	for _, e := range s.agent.log.OpenViews() {
		var d map[string]json.RawMessage
		var view map[string]json.RawMessage
		if json.Unmarshal(e.Data, &d) != nil || json.Unmarshal(d["workflow"], &view) != nil {
			continue
		}
		view["state"] = json.RawMessage(`"canceled"`)
		view["error"] = json.RawMessage(`"the session ended while it ran"`)
		data := map[string]any{"id": d["id"], "status": sdkacp.ToolCancelled, "workflow": view}
		if c, ok := d["content"]; ok {
			data["content"] = c
		}
		s.logEvent(m, agent.New(agent.EvToolUpdate, data))
	}
}
