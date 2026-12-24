package agent

import (
	"bytes"
	"encoding/json"
	"slices"
	"sort"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// A WORKFLOW'S VIEWS IN THE LOG (D411). A workflow is one tool call whose
// updates each carry the whole of its view (`workflow`: every agent of
// every phase) and the same in words (`content`) — up to tens of KiB, once
// a second, for as long as it runs. Only the newest is worth anything: kept
// like other events, an hour of one would push the conversation out of the
// ring and the kept log many times over. So:
//
//   - in the ring, a view that a later one replaces loses both fields. The
//     event stays — its seq, and what else it said — so a cursor skips
//     nothing, and a fold reads a tool.update that changes nothing;
//   - the journal writes every view that way but the one that says the call
//     is over: a page of a running workflow has its newest view from the
//     ring, an ended one's its last from either. A session that ends with
//     one running logs that last word itself (term's endFlows).
//
// Who follows the log live gets every view whole, as it comes.

var workflowKey = []byte(`"workflow":`)

// flowViewOf reports whether e carries a workflow's view: the call it is of,
// and whether the event says the call is over.
func flowViewOf(e Event) (id string, done, ok bool) {
	if e.Type != EvToolUpdate && e.Type != EvToolCall || !bytes.Contains(e.Data, workflowKey) {
		return "", false, false
	}
	var d struct {
		ID, Status string
		Workflow   json.RawMessage
	}
	if json.Unmarshal(e.Data, &d) != nil || d.ID == "" || len(d.Workflow) == 0 || d.Workflow[0] != '{' {
		return "", false, false
	}
	return d.ID, acp.ToolDone(d.Status), true
}

// withoutView is data less the view and its words.
func withoutView(data json.RawMessage) json.RawMessage {
	var m map[string]json.RawMessage
	if json.Unmarshal(data, &m) != nil {
		return data
	}
	delete(m, "workflow")
	delete(m, "content")
	b, err := json.Marshal(m)
	if err != nil {
		return data
	}
	return b
}

// keepView notes that seq is call id's newest view, and strips the one
// before it (l.mu held). The events are copied, not changed in place: a page
// reads them unlocked (Log.view).
func (l *Log) keepView(id string, seq uint64, done bool) {
	if old, ok := l.views[id]; ok {
		i := sort.Search(len(l.events), func(i int) bool { return l.events[i].Seq >= old })
		if i < len(l.events) && l.events[i].Seq == old {
			evs := slices.Clone(l.events)
			was := len(evs[i].Data)
			evs[i].Data = withoutView(evs[i].Data)
			l.bytes += len(evs[i].Data) - was
			l.events = evs
			if i < len(l.metas) && l.metas[i].ref != nil { // its form by reference had the view too
				l.metas = slices.Clone(l.metas)
				l.metas[i] = metaOf(evs[i])
			}
		}
		delete(l.views, id)
	}
	if done {
		return
	}
	if l.views == nil {
		l.views = map[string]uint64{}
	}
	l.views[id] = seq
}

// OpenViews are the newest views of the workflows whose call isn't over,
// oldest first.
func (l *Log) OpenViews() []Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []Event
	for _, seq := range l.views {
		i := sort.Search(len(l.events), func(i int) bool { return l.events[i].Seq >= seq })
		if i < len(l.events) && l.events[i].Seq == seq {
			out = append(out, l.events[i])
		}
	}
	slices.SortFunc(out, func(a, b Event) int { return int(a.Seq) - int(b.Seq) })
	return out
}
