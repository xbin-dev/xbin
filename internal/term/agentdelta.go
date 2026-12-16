package term

import "encoding/json"

// delta is a message/thought delta being coalesced (a tool's output run:
// sdk/acp's OutputChunk, agentpage.go).
type delta struct {
	Role        string          `json:"role,omitempty"`
	Text        string          `json:"text"`
	MessageID   string          `json:"messageId,omitempty"`
	Parent      string          `json:"parent,omitempty"`      // a subagent's text never merges into the main thread's
	Attachments json.RawMessage `json:"attachments,omitempty"` // a prompt's files (names, types, sizes): never merged
	Steered     bool            `json:"steered,omitempty"`     // a message the running turn took mid-turn (D197): never merged
	From        string          `json:"from,omitempty"`        // a prompt the person's workspace agent sent (D334)
	Preset      string          `json:"preset,omitempty"`      // …in xbind's own preset words: never merged
	Child       string          `json:"child,omitempty"`       // a sub-agent's result in its parent's conversation (D345): never merged
}

// joins says whether d continues pd — the same role, message and thread, and
// neither a prompt's own (files, mid-turn, the workspace agent's preset):
// agentPump merges them into one event.
func (pd delta) joins(d delta) bool {
	return pd.Role == d.Role && pd.MessageID == d.MessageID && pd.Parent == d.Parent &&
		len(pd.Attachments) == 0 && len(d.Attachments) == 0 && !pd.Steered && !d.Steered &&
		pd.From == d.From && pd.Preset == "" && d.Preset == "" && pd.Child == "" && d.Child == ""
}
