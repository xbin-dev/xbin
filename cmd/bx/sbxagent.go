package main

import (
	"fmt"
	"os"
	"strconv"

	"github.com/xbin-dev/xbin/internal/sandbox/agentcore"
)

// cmdSbxAgent is `bx __sbx-agent --fd N [--lock M] [--fuse-pid P]
// [--sessions-cgroup C]`: PID 1 of a namespace-mode tile sandbox, serving
// xbind's connections to it (internal/sandbox/agentcore,
// plans/tile-sandbox-runtime.md §2.4). Not for humans — the sandbox's init
// execs it and appends the fd numbers, the pid of the fuse-overlayfs it
// started when that serves the root, and the sessions' cgroup it made in the
// sandbox's leaf (sandbox.SessionLeaf).
func cmdSbxAgent(args []string) error {
	a, err := sbxAgentArgs(args)
	if err != nil {
		return err
	}
	os.Exit(agentcore.RunNamespace(a.fd, a.lock, a.fusePID, a.sessions))
	return nil
}

// cmdSbxHold is `bx __sbx-hold FD PATH ARGV…`: a tile sandbox's session,
// held until its agent has moved it into the sessions' cgroup, then exec'd
// as PATH ARGV (agentcore.RunHold). Not for humans — the agent starts it
// with everything the session's own start would have.
func cmdSbxHold(args []string) error {
	os.Exit(agentcore.RunHold(args))
	return nil
}

// sbxArgs are `bx __sbx-agent`'s flags (lock, fusePID, sessions 0: none).
type sbxArgs struct{ fd, lock, fusePID, sessions int }

// sbxAgentArgs parses `--fd N [--lock M] [--fuse-pid P] [--sessions-cgroup
// C]`: fds past stdio, each a different one, a pid past the agent's own (1).
func sbxAgentArgs(args []string) (sbxArgs, error) {
	usage := fmt.Errorf("usage: bx __sbx-agent --fd N [--lock M] [--fuse-pid P] [--sessions-cgroup C]")
	var a sbxArgs
	for i := 0; i < len(args); i += 2 {
		if i+1 >= len(args) {
			return sbxArgs{}, usage
		}
		n, err := strconv.Atoi(args[i+1])
		if err != nil || n < 2 {
			return sbxArgs{}, usage
		}
		switch {
		case args[i] == "--fd" && a.fd == 0 && n > 2:
			a.fd = n
		case args[i] == "--lock" && a.lock == 0 && n > 2:
			a.lock = n
		case args[i] == "--fuse-pid" && a.fusePID == 0:
			a.fusePID = n
		case args[i] == "--sessions-cgroup" && a.sessions == 0 && n > 2:
			a.sessions = n
		default:
			return sbxArgs{}, usage
		}
	}
	if a.fd == 0 || a.fd == a.lock || a.sessions != 0 && (a.sessions == a.fd || a.sessions == a.lock) {
		return sbxArgs{}, usage
	}
	return a, nil
}
