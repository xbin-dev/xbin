package acptest

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

// permSetCalls are permset's ten calls: three of them the same command
// (what one "always" covers), edits, other commands, a fetch, and one the
// adapter marks as defaulting to no (claude-agent-acp's
// _meta.permission.defaultToNo) with a description.
var permSetCalls = []struct{ id, title, kind, warn string }{
	{"s1", "npm test", "execute", ""},
	{"s2", "Edit src/app.js", "edit", ""},
	{"s3", "npm test", "execute", ""},
	{"s4", "Edit src/style.css", "edit", ""},
	{"s5", "go vet ./...", "execute", ""},
	{"s6", "npm test", "execute", ""},
	{"s7", "Edit README.md", "edit", ""},
	{"s8", "rm -rf build", "execute", "Deletes the build folder and everything in it."},
	{"s9", "Fetch https://example.com/api", "fetch", ""},
	{"s10", "npm run lint", "execute", ""},
}

// permSetLate is the call permset asks for once its trigger file exists.
var permSetLate = struct{ id, title, kind string }{"s11", "git status", "execute"}

// permSet is ten calls that ask at once, as an agent's parallel tool calls
// do: every tool_call, then every session/request_permission (once /
// always / no; ids "permset-<n>"), all out before any answer. With
// "late <file>" an eleventh asks once <file> exists (polled; relative to
// the agent's directory); with "split <file>" the tenth asks only once
// <file> exists (the burst's tail landing after the page drew the first
// nine). The turn waits for every answer, then each
// allowed call completes, a denied one fails, and it says "permset:" and
// each call's option in order; a cancelled request fails them all and
// ends the turn cancelled (false). Mode yolo asks nothing.
func (f *fake) permSet(text, mode string) bool {
	word := func(w string) string { // the file after " <w> ", "" none
		if i := strings.LastIndex(text, " "+w+" "); i >= 0 {
			if fs := strings.Fields(text[i+len(w)+2:]); len(fs) > 0 {
				return fs[0]
			}
		}
		return ""
	}
	late, split := word("late"), word("split")
	// until(file): polls for it; false when the turn ended or was cancelled meanwhile
	until := func(file string) bool {
		for {
			if _, err := os.Stat(file); err == nil {
				return true
			}
			select {
			case <-f.done:
				return false
			case <-time.After(20 * time.Millisecond):
			}
			f.mu.Lock()
			gone := f.prompt == nil // cancelled meanwhile
			f.mu.Unlock()
			if gone {
				return false
			}
		}
	}
	calls := append([]struct{ id, title, kind, warn string }(nil), permSetCalls...)
	for _, c := range calls {
		f.update(map[string]any{"sessionUpdate": acp.UpToolCall, "toolCallId": c.id, "title": c.title, "kind": c.kind, "status": "pending",
			"rawInput": map[string]string{"command": c.title}})
	}
	if mode == "yolo" {
		f.say("permset: yolo")
		return true
	}
	opts := []acp.PermissionOption{{OptionID: "once", Name: "Allow once", Kind: "allow_once"},
		{OptionID: "always", Name: "Always allow", Kind: "allow_always"}, {OptionID: "no", Name: "Reject", Kind: "reject_once"}}
	var waits []<-chan *acp.Message
	ask := func(id, title, kind, warn string) {
		f.mu.Lock()
		f.asks++
		rid, _ := json.Marshal("permset-" + strconv.Itoa(f.asks))
		f.mu.Unlock()
		p := map[string]any{"sessionId": f.session(), "options": opts,
			"toolCall": map[string]any{"toolCallId": id, "title": title, "kind": kind, "rawInput": map[string]string{"command": title}}}
		if warn != "" {
			p["_meta"] = map[string]any{"permission": map[string]any{"defaultToNo": true, "description": warn}}
		}
		params, _ := json.Marshal(p)
		waits = append(waits, f.conn.Expect(rid))
		_ = f.conn.Send(&acp.Message{ID: rid, Method: acp.MRequestPermission, Params: params})
	}
	for i, c := range calls {
		if split != "" && i == len(calls)-1 && !until(split) {
			return false
		}
		ask(c.id, c.title, c.kind, c.warn)
	}
	if late != "" {
		if !until(late) {
			return false
		}
		l := permSetLate
		f.update(map[string]any{"sessionUpdate": acp.UpToolCall, "toolCallId": l.id, "title": l.title, "kind": l.kind, "status": "pending",
			"rawInput": map[string]string{"command": l.title}})
		calls = append(calls, struct{ id, title, kind, warn string }{l.id, l.title, l.kind, ""})
		ask(l.id, l.title, l.kind, "")
	}
	answers := make([]string, len(calls))
	ok := true
	for i, ch := range waits {
		var res acp.RequestPermissionResult
		m := <-ch // closed when Serve returns
		if m == nil || m.Error != nil || json.Unmarshal(m.Result, &res) != nil || res.Outcome.Outcome != "selected" {
			answers[i], ok = "cancelled", false
			continue
		}
		answers[i] = res.Outcome.OptionID
	}
	for i, c := range calls {
		status := "completed"
		if !ok || answers[i] == "no" {
			status = "failed"
		}
		f.update(map[string]any{"sessionUpdate": acp.UpToolCallUpdate, "toolCallId": c.id, "status": status})
	}
	if !ok {
		f.end("cancelled")
		return false
	}
	f.say("permset: " + strings.Join(answers, " "))
	return true
}
