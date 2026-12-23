package acp

import (
	"encoding/json"
	"testing"
)

// covers D409, D411 — xbin Agent's namespace on a call: a sub-agent's card
// and what runs under it, as Claude Code's, what it used, a workflow's
// view; a value in a shape this package doesn't know is left out.
func TestToolMetaXbin(t *testing.T) {
	extras := func(meta string) map[string]any {
		d := map[string]any{}
		addToolExtras(d, ToolCallUpdate{Meta: json.RawMessage(meta)})
		b, _ := json.Marshal(d)
		var out map[string]any
		_ = json.Unmarshal(b, &out)
		return out
	}
	d := extras(`{"xbin": {"subagent": true, "stats": {"steps": 3, "tokens": 4100}}}`)
	if st, _ := d["stats"].(map[string]any); d["subagent"] != true || st["steps"] != 3.0 || st["tokens"] != 4100.0 || d["parent"] != nil {
		t.Fatalf("card %v", d)
	}
	if d := extras(`{"xbin": {"subagent": true, "fork": true}}`); d["fork"] != true {
		t.Fatalf("a fork's card %v", d)
	}
	if d := extras(`{"xbin": {"parentToolUseId": "s1"}, "terminal_output_delta": {"data": "x"}}`); d["parent"] != "s1" || d["outputDelta"] != "x" || d["subagent"] != nil {
		t.Fatalf("nested %v", d)
	}
	if d := extras(`{"xbin": {"workflow": {"id": 2, "state": "running"}}}`); d["workflow"].(map[string]any)["state"] != "running" {
		t.Fatalf("workflow %v", d)
	}
	for _, bad := range []string{`{"xbin": {"workflow": "soon"}}`, `{"xbin": {"stats": 7}}`, `{"xbin": []}`} {
		if d := extras(bad); d["workflow"] != nil || d["stats"] != nil {
			t.Errorf("%s: %v", bad, d)
		}
	}
	if d := withParent(map[string]any{"text": "hi"}, json.RawMessage(`{"_meta": {"xbin": {"parentToolUseId": "s1"}}}`)); d["parent"] != "s1" {
		t.Fatalf("text %v", d)
	}
	if ref := toolRef(ToolCallUpdate{ToolCallID: "2-c1", Meta: json.RawMessage(`{"xbin": {"parentToolUseId": "s1"}}`)}); ref.Parent != "s1" {
		t.Fatalf("a permission's call %+v", ref)
	}

	// the record: each replaces what there was, and says so in its JSON
	r := NewToolRecord("s1")
	for _, raw := range []string{`{"id": "s1", "stats": {"steps": 1, "tokens": 10}, "workflow": {"done": 1}}`, `{"id": "s1", "status": "completed"}`, `{"id": "s1", "stats": {"steps": 2, "tokens": 30}, "workflow": {"done": 2}}`} {
		ev, ok := ParseToolEvent(json.RawMessage(raw))
		if !ok {
			t.Fatal(raw)
		}
		if _, chunk := ev.OutputChunk(); chunk {
			t.Fatalf("%s is no output chunk", raw)
		}
		r.Merge(ev, ToolPolicy{})
	}
	if r.Stats.Steps != 2 || string(r.Workflow) != `{"done": 2}` {
		t.Fatalf("record %+v %s", r.Stats, r.Workflow)
	}
}
