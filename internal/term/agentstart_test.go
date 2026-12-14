package term

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/agent"
	"github.com/xbin-dev/xbin/internal/auth"
	"github.com/xbin-dev/xbin/internal/users"
)

// covers the start of an agent session whose coding agent is gone before it
// answers initialize: the start's error says how its process ended and the
// last it wrote — not only that a pipe closed — and keeps the driver's
// error under it; with an OOM kill in its leaf, says that too.
func TestAgentStartSaysWhyTheAgentWentAway(t *testing.T) {
	cases := []struct {
		name, script string
		kills        int64
		want         []string
	}{
		{"exits", "echo 'boom: the agent could not make its data directory' >&2\nexit 3\n", 0,
			[]string{"the coding agent's process exited with status 3 before it answered xbin", "what it wrote: boom: the agent could not make its data directory"}},
		{"killed", "echo 'about to go' >&2\nkill -9 $PPID\nsleep 1\n", 0, // the session's process (the host) killed
			[]string{"the coding agent's process was killed by SIGKILL before it answered xbin", "what it wrote: about to go"}},
		{"oom", "echo 'out of memory, nearly' >&2\nexit 137\n", 2,
			[]string{"exited with status 137", "for using more memory than the session is allowed", "out of memory, nearly"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			script := filepath.Join(t.TempDir(), "agent")
			if err := os.WriteFile(script, []byte("#!/bin/sh\n"+c.script), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv(agent.FakeEnv, script)
			r := newAgentRig(t)
			restricted := false
			if c.kills > 0 {
				r.m.Cgroup = &oomCgroup{kills: c.kills}
				restricted = true
			}
			p := auth.Principal{Owner: true, Via: "token"}
			if restricted { // only a restricted session has a leaf here (startLeaf)
				p = auth.Principal{UserID: "carol", Via: "session",
					User: &users.User{ID: "carol", Role: "user", Tiles: map[string]string{"apps/x": users.LevelTerminal}}}
			}
			info, code, err := r.m.OpenAgent(p, "apps/x", "", "fake", "", "", "", nil)
			if err != nil || code != 200 {
				t.Fatalf("open: %d %v", code, err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			_, err = r.m.AgentQueue(ctx, info.ID, agent.Prompt{Text: "hi"}, false)
			if err == nil {
				t.Fatal("the first prompt went to an agent that exited at its start")
			}
			msg := err.Error()
			if !strings.HasPrefix(msg, "the agent did not start: ") || !errors.Is(err, io.ErrClosedPipe) {
				t.Errorf("the start's error: %q, want the agent that did not start, the driver's closed pipe under it", msg)
			}
			for _, w := range c.want {
				if !strings.Contains(msg, w) {
					t.Errorf("the start's error: %q\nwant it to say %q", msg, w)
				}
			}
			if len(msg) > 900 {
				t.Errorf("the start's error is %d bytes: the log's tail is bounded", len(msg))
			}
		})
	}
}

// covers logTail: what fits is quoted whole, the host's OpenCode seed notes
// left out; past n bytes the first line the agent wrote and then its last
// lines, "…" between; a long first line keeps its start, a long last line
// its end.
func TestAgentLogTail(t *testing.T) {
	st := &agentState{}
	st.logf("[agent-host] opencode: /h/.config/opencode: marked as having its packages, …")
	st.logf("first")
	st.logf("  second   line ")
	if got := st.logTail(400); got != "first | second line" {
		t.Errorf("tail: %q", got)
	}
	// what a reader can't see never reaches the sentence that quotes it: a terminal's colours and title, a bell, a
	// carriage return, bidi overrides and zero-width characters
	st2 := &agentState{}
	st2.logf("\x1b[31merror\x1b[0m:\tno such\x07 file\r \x1b]0;title\x07\u202egnp.exe\u202c a\u200bb")
	if got := st2.logTail(400); got != "error: no such file gnp.exe ab" {
		t.Errorf("a line with escapes and invisible characters: %q", got)
	}
	st.logf(strings.Repeat("x", 1000))
	if got := st.logTail(400); !strings.HasPrefix(got, "first | … | …xxx") || len(got) > 410 {
		t.Errorf("a long last line: %d bytes %q…", len(got), got[:20])
	}
	// a long first line keeps its start, within the cap
	st3 := &agentState{}
	st3.logf("Error: " + strings.Repeat("y", 500))
	st3.logf("the end")
	if got := st3.logTail(400); !strings.HasPrefix(got, "Error: yyy") || !strings.HasSuffix(got, "… | the end") || len(got) > 410 {
		t.Errorf("a long first line: %d bytes %q", len(got), got)
	}
	// a host's note is never the first line: the agent's own is
	st4 := &agentState{}
	st4.logf("[agent-host] the agent was killed by SIGKILL")
	st4.logf("boom: " + strings.Repeat("z", 300))
	st4.logf(strings.Repeat("w", 300))
	if got := st4.logTail(400); !strings.HasPrefix(got, "boom: zzz") {
		t.Errorf("a host note before the agent's first line: %q", got)
	}
}

// covers the start's quote of a broken OpenCode config (a real run,
// 2026-12-14): its first line names the error and the file, coloured, and
// the JSONC dump after it is long. The quote keeps that first line, without
// its escapes, cuts the dump, and ends with the lines it ended with.
func TestAgentLogTailKeepsTheFirstLine(t *testing.T) {
	st := &agentState{}
	st.logf("[agent-host] opencode: /home/ada/.config/opencode: marked as having its packages, so opencode starts no install of its own")
	// xbind's own note in the same log, before the agent wrote anything (the second real run: it was quoted as the
	// "first line" OpenCode wrote, and OpenCode's own fell into the "…")
	st.note("This workspace's LLM connector (LLM by xbin) is offered to the agent as its default model, metered to you. Its own or the project's configuration can still leave it out and use another provider.")
	st.logf("\x1b[91m\x1b[1mError: \x1b[0mConfig file at /home/ada/.config/opencode/opencode.json is not valid JSON(C): ")
	st.logf("--- JSONC Input ---")
	st.logf("{")
	for i := 0; i < 30; i++ {
		st.logf(fmt.Sprintf(`  "option%02d": "a value that someone typed by hand into the config",`, i))
	}
	st.logf(`  "model": "x", `)
	st.logf("--- Errors ---")
	st.logf("PropertyNameExpected at line 33, column 17")
	st.logf(`   Line 33:   "model": "x", `)
	st.logf("                          ^")
	st.logf("CloseBraceExpected at line 33, column 17")
	st.logf(`   Line 33:   "model": "x", `)
	st.logf("                          ^")
	st.logf("--- End ---")
	got := st.logTail(tailBytes)
	const first = "Error: Config file at /home/ada/.config/opencode/opencode.json is not valid JSON(C):"
	if !strings.HasPrefix(got, first+" | … | ") || !strings.HasSuffix(got, "CloseBraceExpected at line 33, column 17 | Line 33: \"model\": \"x\", | ^ | --- End ---") {
		t.Errorf("the quote of a broken config:\n%s", got)
	}
	if strings.Contains(got, "option00") || strings.ContainsRune(got, '\x1b') || strings.Contains(got, "[agent-host]") || strings.Contains(got, "LLM connector") || len(got) > tailBytes+10 {
		t.Errorf("the dump cut, no escapes, no host note, within the cap (%d bytes):\n%s", len(got), got)
	}
	// the run's own output, short as OpenCode wrote it for a one-line config: quoted whole
	short := &agentState{}
	short.note("This workspace's LLM connector (LLM by xbin) is offered to the agent as its default model, metered to you.")
	for _, l := range []string{"\x1b[91m\x1b[1mError: \x1b[0mConfig file at /home/ada/.config/opencode/opencode.json is not valid JSON(C): ",
		"--- JSONC Input ---", `{ "model": "x", `, "--- Errors ---", "PropertyNameExpected at line 1, column 17", `   Line 1: { "model": "x", `, "                          ^",
		"ValueExpected at line 1, column 17", `   Line 1: { "model": "x", `, "                          ^", "CloseBraceExpected at line 1, column 17", `   Line 1: { "model": "x", `,
		"                          ^", "--- End ---"} {
		short.logf(l)
	}
	if got := short.logTail(tailBytes); !strings.HasPrefix(got, first+" | --- JSONC Input --- | ") || strings.Contains(got, "…") || !strings.HasSuffix(got, "--- End ---") {
		t.Errorf("the run's own output, whole:\n%s", got)
	}
}

// covers what a person who opened the session reads when its coding agent
// ended before it answered (D329): the session's last status carries `why`
// — how it ended and what it wrote, its first line among it — before the
// session leaves the directory, with no prompt sent (the start's error used
// to reach only a prompt's refusal, and the tile's Agent tab said "the
// agent process ended" and nothing more). A session that ends after its
// start was over carries none.
func TestAgentStartFailureSaysWhyOnTheEndedState(t *testing.T) {
	script := filepath.Join(t.TempDir(), "agent")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nprintf '\\033[91mError: \\033[0mConfig file at /h/.config/opencode/opencode.json is not valid JSON(C):\\n' >&2\necho '--- End ---' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(agent.FakeEnv, script)
	r := newAgentRig(t)
	info, code, err := r.m.OpenAgent(auth.Principal{Owner: true, Via: "token"}, "apps/x", "", "fake", "", "", "", nil)
	if err != nil || code != 200 {
		t.Fatalf("open: %d %v", code, err)
	}
	var why string
	r.until(t, func(e SessionEvent) bool {
		if e.ID != info.ID || e.Type != agent.EvStatus {
			return false
		}
		d := edata(e.Event)
		why, _ = d["why"].(string)
		return why != "" && d["status"] == agent.StatusExited
	})
	if !strings.Contains(why, "exited with status 1 before it answered xbin") || !strings.Contains(why, "what it wrote: Error: Config file at /h/.config/opencode/opencode.json is not valid JSON(C): | --- End ---") ||
		strings.ContainsRune(why, '\x1b') {
		t.Errorf("why: %q", why)
	}
	// a session whose start was over ends with no why
	t.Setenv(agent.FakeEnv, fakeBin)
	info2, code, err := r.m.OpenAgent(auth.Principal{Owner: true, Via: "token"}, "apps/x", "", "fake", "", "", "", nil)
	if err != nil || code != 200 {
		t.Fatalf("open: %d %v", code, err)
	}
	r.until(t, func(e SessionEvent) bool {
		return e.ID == info2.ID && e.Type == agent.EvStatus && edata(e.Event)["status"] == agent.StatusIdle
	})
	r.m.Kill(info2.ID)
	r.until(t, func(e SessionEvent) bool {
		if e.ID != info2.ID || e.Type != agent.EvStatus {
			return false
		}
		if edata(e.Event)["why"] != nil {
			t.Errorf("a normal end carries a why: %s", e.Data)
		}
		return edata(e.Event)["status"] == agent.StatusExited
	})
}

// covers a workspace agent's approved start whose coding agent ended before
// it answered (OpenAgentPrompted, D329): the error is xbind's sentence for
// how it ended and what it wrote, once — not wrapped in "the session started
// but its first prompt couldn't be handed over … the agent did not start: …"
// with the driver's closed pipe after it, which a real run's update quoted —
// and errors.Is still finds the pipe.
func TestPromptedStartFailureSaysItOnce(t *testing.T) {
	script := filepath.Join(t.TempDir(), "agent")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho 'Error: Config file at /h/.config/opencode/opencode.json is not valid JSON(C):' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(agent.FakeEnv, script)
	r := newAgentRig(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_, _, code, err := r.m.OpenAgentPrompted(ctx, auth.Principal{Owner: true, Via: "token"}, AgentOpen{Cwd: "apps/x", Provider: "fake"}, "Goal: x.")
	if err == nil || code != 502 {
		t.Fatalf("a start whose agent exits: %d %v", code, err)
	}
	msg := err.Error()
	if !strings.HasPrefix(msg, "the coding agent's process exited with status 1 before it answered xbin; what it wrote: Error: Config file at") ||
		strings.Contains(msg, "did not start") || strings.Contains(msg, "handed over") || strings.Contains(msg, "closed pipe") || !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("the start's error: %q (closed pipe under it: %v)", msg, errors.Is(err, io.ErrClosedPipe))
	}
}
