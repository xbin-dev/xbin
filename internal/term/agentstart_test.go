package term

import (
	"context"
	"errors"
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
			[]string{"the coding agent's process exited with status 3 before it answered xbin", "the last it wrote: boom: the agent could not make its data directory"}},
		{"killed", "echo 'about to go' >&2\nkill -9 $PPID\nsleep 1\n", 0, // the session's process (the host) killed
			[]string{"the coding agent's process was killed by SIGKILL before it answered xbin", "the last it wrote: about to go"}},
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

// covers logTail: whole lines from the end, about n bytes, the host's
// OpenCode seed notes left out, a single long line cut at its start.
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
	if got := st.logTail(400); !strings.HasPrefix(got, "…xxx") || len(got) > 410 {
		t.Errorf("a long last line: %d bytes %q…", len(got), got[:10])
	}
}
