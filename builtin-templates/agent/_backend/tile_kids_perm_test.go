package main

// tile_kids_perm_test.go — "Ask before changes" with sub-agents (D409):
// every run asks for itself, several at once, each said to be whose; a
// verdict reaches the run it is for; what is withdrawn never leaves one
// parked.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/sdk/acp"
)

type permAsk struct {
	PID      string          `json:"pid"`
	ToolCall acp.ToolCallRef `json:"toolCall"`
	Meta     map[string]any  `json:"meta"`
}

// asks waits for n requests from index from on.
func (h *tileHarness) asks(from, n int) []permAsk {
	h.t.Helper()
	var out []permAsk
	for at := from; len(out) < n; {
		ev, i := h.waitEvent(at, 20*time.Second, fmt.Sprintf("permission request %d of %d", len(out)+1, n), func(e acp.Event, _ map[string]any) bool { return e.Type == acp.EvPermissionRequest })
		var p permAsk
		_ = json.Unmarshal(ev.Data, &p)
		out, at = append(out, p), i+1
	}
	return out
}

// answer is the person's, as xbind makes it: an "always" answers what waits
// beside it too (internal/term AgentPermit).
func (h *tileHarness) answer(pid, decision string) {
	h.t.Helper()
	ress, err := h.perms.Answer(pid, "", decision, "user:t")
	if err != nil {
		h.t.Fatal(err)
	}
	for _, res := range ress {
		if err := h.c.RespondPermission(res); err != nil {
			h.t.Fatal(err)
		}
	}
}

func askOf(t *testing.T, asks []permAsk, who string) permAsk {
	t.Helper()
	for _, a := range asks {
		if s, _ := a.Meta["title"].(string); strings.HasPrefix(s, who+": ") || who == "" && s == "" {
			return a
		}
	}
	t.Fatalf("no request of %q in %+v", who, asks)
	return permAsk{}
}

// TestTileKidsPermissions: two sub-agents and the conversation ask at once.
// The answers come in another order than the requests, each reaching its
// own run; a card waits while its sub-agent does; an "always" of one holds
// for the others.
func TestTileKidsPermissions(t *testing.T) {
	tileTest(t)
	cwd := t.TempDir()
	hold := make(chan struct{})
	f := newTileFakeModel(t, nil)
	f.script = func(r *tileReq) tileReply {
		sh := func(cmd string) tileReply {
			return tileReply{Calls: []tileFakeCall{fcall("c1", "bash", map[string]any{"command": cmd, "summary": "Run"})}}
		}
		switch {
		case r.kid() && r.lastTool() == "":
			return sh("echo " + r.task() + " > " + r.task() + ".txt")
		case r.kid() && r.task() == "two" && r.results() == 1:
			rep := sh("echo x > shared.txt")
			rep.Calls[0].ID = "c2"
			return rep
		case r.kid():
			return tileReply{Text: r.task() + ": " + firstLineOf(r.lastTool())}
		case r.has("one: ") && r.has("two: "):
			return tileReply{Text: "All in."}
		case r.has("[subagent results"):
			return tileReply{Text: "One in."}
		case r.lastTool() == "":
			return tileReply{Calls: []tileFakeCall{spawn("a", "first", "one", true), spawn("b", "second", "two", true)}}
		case r.results() == 2:
			return sh("echo x > shared.txt")
		}
		return tileReply{Text: "Mine ran.", Gate: hold}
	}
	h, err := startTile(t, tileTestEnv(t, f), cwd, tileStart{mode: tileModeAsk})
	if err != nil {
		t.Fatal(err)
	}
	from := h.send("go")
	asks := h.asks(from, 3)
	first, second, own := askOf(t, asks, "first"), askOf(t, asks, "second"), askOf(t, asks, "")
	if first.Meta["title"] != "first: echo one > one.txt" || first.ToolCall.Title != "echo one > one.txt" || first.ToolCall.Parent != "a" || !strings.HasSuffix(first.ToolCall.ID, "-c1") {
		t.Fatalf("the first one's request %+v", first)
	}
	h.waitTool(from, "a", "pending")
	for _, name := range []string{"one.txt", "two.txt", "shared.txt"} {
		if _, err := os.Stat(filepath.Join(cwd, name)); err == nil {
			t.Fatalf("%s was made unasked", name)
		}
	}
	h.answer(second.PID, acp.AllowOnce)
	waitFor(t, "the second one's file", func() bool { _, err := os.Stat(filepath.Join(cwd, "two.txt")); return err == nil })
	// the second asks again, for the very command the conversation waits on
	again := askOf(t, h.asks(from, 4)[3:], "second")
	h.answer(first.PID, acp.RejectOnce)
	h.waitTool(from, "a", "completed")
	h.answer(own.PID, acp.AllowAlways) // xbind's rule answers the second one's waiting request too
	h.waitEvent(from, 20*time.Second, "the second one's request answered by the rule", func(e acp.Event, d map[string]any) bool {
		return e.Type == acp.EvPermissionResolved && d["pid"] == again.PID && d["rule"] != nil
	})
	close(hold)
	stop, end := h.turnEnd(from)
	if stop != "end_turn" || !strings.HasSuffix(h.topText(from, end), "All in.") {
		t.Fatalf("stop %q said %q", stop, h.topText(from, end))
	}
	if _, err := os.Stat(filepath.Join(cwd, "one.txt")); err == nil {
		t.Fatal("the rejected call ran")
	}
	if c := h.tool(from, end, "a"); fmt.Sprint(c.statuses) != "[pending in_progress pending in_progress completed]" || !strings.Contains(firstTextOf(c.merged), "the person rejected this call") {
		t.Fatalf("the first one's card %v %v", c.statuses, c.merged)
	}
	if n := h.perms.Count(); n != 0 {
		t.Fatalf("%d requests left waiting", n)
	}
}

// TestTileKidsPermissionSteer: a message withdraws what the conversation
// asks, never what a sub-agent does: that one still waits, and is answered.
func TestTileKidsPermissionSteer(t *testing.T) {
	tileTest(t)
	cwd := t.TempDir()
	f := newTileFakeModel(t, nil)
	f.script = func(r *tileReq) tileReply {
		sh := func(cmd string) tileReply {
			return tileReply{Calls: []tileFakeCall{fcall("c1", "bash", map[string]any{"command": cmd, "summary": "Run"})}}
		}
		switch {
		case r.kid() && r.lastTool() == "":
			return sh("echo kid > kid.txt")
		case r.kid():
			return tileReply{Text: "kid done"}
		case r.has("kid done"):
			return tileReply{Text: "All in."}
		case r.has("not that, please"):
			return tileReply{Text: "Then not."}
		case r.lastTool() == "":
			return tileReply{Calls: []tileFakeCall{spawn("a", "helper", "help", true)}}
		}
		return sh("echo own > own.txt")
	}
	h, err := startTile(t, tileTestEnv(t, f), cwd, tileStart{mode: tileModeAsk})
	if err != nil {
		t.Fatal(err)
	}
	from := h.send("go")
	asks := h.asks(from, 2)
	kid, own := askOf(t, asks, "helper"), askOf(t, asks, "")
	if out, err := h.c.Steer(context.Background(), acp.Prompt{Text: "not that, please"}); err != nil || out != acp.SteerInjected {
		t.Fatalf("steer %q %v", out, err)
	}
	h.said(from, "Then not.")
	resolved := map[string]bool{}
	for _, d := range h.ofType(from, len(h.events()), acp.EvPermissionResolved) {
		resolved[d["pid"].(string)] = true
	}
	if !resolved[own.PID] || resolved[kid.PID] {
		t.Fatalf("resolved %v: the conversation's (%s) and not the sub-agent's (%s)", resolved, own.PID, kid.PID)
	}
	h.answer(kid.PID, acp.AllowOnce)
	stop, end := h.turnEnd(from)
	if stop != "end_turn" || !strings.HasSuffix(h.topText(from, end), "All in.") {
		t.Fatalf("stop %q said %q", stop, h.topText(from, end))
	}
	if _, err := os.Stat(filepath.Join(cwd, "own.txt")); err == nil {
		t.Fatal("the withdrawn call ran")
	}
	if _, err := os.Stat(filepath.Join(cwd, "kid.txt")); err != nil {
		t.Fatal("the allowed call didn't run")
	}
}

// TestTileKidsPermissionAnsweredByMessage: the conversation writes to a
// sub-agent that waits for the person: the engine refuses the parked call,
// so its request is withdrawn — nobody can answer it any more — and the
// sub-agent goes on.
func TestTileKidsPermissionAnsweredByMessage(t *testing.T) {
	tileTest(t)
	asked := make(chan struct{})
	f := newTileFakeModel(t, nil)
	f.script = func(r *tileReq) tileReply {
		switch {
		case r.kid() && r.has("the purple way"):
			return tileReply{Text: "Purple it is."}
		case r.kid():
			return tileReply{Calls: []tileFakeCall{fcall("c1", "bash", map[string]any{"command": "echo x > x.txt", "summary": "Run"})}}
		case r.has("Purple it is."):
			return tileReply{Text: "All in."}
		case r.lastTool() == "":
			return tileReply{Calls: []tileFakeCall{spawn("a", "helper", "help", true)}}
		case strings.HasPrefix(r.lastTool(), "started"):
			return tileReply{Gate: asked, Calls: []tileFakeCall{fcall("m", "subagent_message", map[string]any{"id": 2, "text": "do it the purple way", "summary": "Another way"})}}
		}
		return tileReply{Text: "Told it."}
	}
	h, err := startTile(t, tileTestEnv(t, f), t.TempDir(), tileStart{mode: tileModeAsk})
	if err != nil {
		t.Fatal(err)
	}
	from := h.send("go")
	kid := h.asks(from, 1)[0]
	close(asked)
	stop, end := h.turnEnd(from)
	if stop != "end_turn" || !strings.HasSuffix(h.topText(from, end), "All in.") {
		t.Fatalf("stop %q said %q", stop, h.topText(from, end))
	}
	done := false
	for _, d := range h.ofType(from, end, acp.EvPermissionResolved) {
		done = done || d["pid"] == kid.PID
	}
	if !done || h.perms.Count() != 0 {
		t.Fatal("the request outlived its park")
	}
	if c := h.tool(from, end, "m"); c.merged["subagent"] != nil || c.statuses[len(c.statuses)-1] != "completed" {
		t.Fatalf("a message to a working one: %v %v", c.statuses, c.merged)
	}
}

// TestTileKidsPermissionWithdrawnElsewhere: a sub-agent's request comes back
// withdrawn though its park still waits (a client that gave it up): the
// call is refused, and the sub-agent doesn't wait for ever.
func TestTileKidsPermissionWithdrawnElsewhere(t *testing.T) {
	tileTest(t)
	open := tileOpen(t)
	f := newTileFakeModel(t, nil)
	f.script = func(r *tileReq) tileReply {
		switch {
		case r.kid() && r.lastTool() == "":
			return tileReply{Calls: []tileFakeCall{fcall("c1", "bash", map[string]any{"command": "echo x > x.txt", "summary": "Run"})}}
		case r.kid():
			return tileReply{Text: "It said: " + r.lastTool()}
		case r.lastTool() == "":
			return tileReply{Calls: []tileFakeCall{spawn("a", "helper", "help", false)}}
		}
		return tileReply{Text: "End."}
	}
	h, err := startTile(t, tileTestEnv(t, f), t.TempDir(), tileStart{mode: tileModeAsk})
	if err != nil {
		t.Fatal(err)
	}
	from := h.send("go")
	h.asks(from, 1)
	ss := open()
	ss.mu.Lock()
	for c := range ss.waiting {
		c.withdraw() // what the client answers is what a client that gave up answers
	}
	ss.mu.Unlock()
	stop, end := h.turnEnd(from)
	if c := h.tool(from, end, "a"); stop != "end_turn" || !strings.Contains(firstTextOf(c.merged), "the person rejected this call") {
		t.Fatalf("stop %q card %v", stop, c.merged)
	}
}

// TestTileKidsPermissionStop: Stop with several requests open: all are
// withdrawn, nothing asked for runs.
func TestTileKidsPermissionStop(t *testing.T) {
	tileTest(t)
	open := tileOpen(t)
	cwd := t.TempDir()
	f := newTileFakeModel(t, nil)
	f.script = func(r *tileReq) tileReply {
		if r.kid() {
			return tileReply{Calls: []tileFakeCall{fcall("c1", "bash", map[string]any{"command": "echo x > " + r.task() + ".txt", "summary": "Run"})}}
		}
		return tileReply{Calls: []tileFakeCall{spawn("a", "first", "one", false), spawn("b", "second", "two", false)}}
	}
	h, err := startTile(t, tileTestEnv(t, f), cwd, tileStart{mode: tileModeAsk})
	if err != nil {
		t.Fatal(err)
	}
	from := h.send("go")
	h.asks(from, 2)
	if err := h.c.Cancel(); err != nil {
		t.Fatal(err)
	}
	if stop, _ := h.turnEnd(from); stop != "cancelled" {
		t.Fatalf("stop %q", stop)
	}
	h.quiet(f, open())
	if ents, _ := os.ReadDir(cwd); len(ents) != 0 || h.perms.Count() != 0 {
		t.Fatalf("%d files made, %d requests left", len(ents), h.perms.Count())
	}
}
