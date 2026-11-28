package confine

import (
	"context"
	"strings"

	"github.com/xbin-dev/xbin/internal/sandbox"
)

// gitFlags pin the settings a repo's own config could otherwise turn into a
// command. Inside the sandbox that command could only hurt the repo it came
// from; the flags keep a direct run (isolation off) and the common paths
// quiet and deterministic too.
var gitFlags = []string{
	"-c", "core.fsmonitor=false",
	"-c", "core.hooksPath=/dev/null",
	"-c", "core.untrackedCache=false",
	"-c", "safe.directory=*", // the sandbox maps xbind to root: ownership checks would refuse every repo
	"-c", "protocol.ext.allow=never",
	"-c", "commit.gpgsign=false",
	"-c", "tag.gpgsign=false",
	"-c", "core.pager=cat",
	// automatic gc/maintenance runs inside the call, never detached: a
	// background git outliving it would be killed with the throwaway
	// sandbox mid-write, or (unconfined) race whoever touches the repo next
	"-c", "gc.autoDetach=false",
	"-c", "maintenance.autoDetach=false",
}

// gitEnv: no system or global config (the daemon's own ~/.gitconfig must not
// reach a tile), never prompt, never take optional locks, fixed locale so
// callers can parse output.
var gitEnv = []string{
	"GIT_CONFIG_NOSYSTEM=1",
	"GIT_CONFIG_GLOBAL=/dev/null",
	"GIT_TERMINAL_PROMPT=0",
	"GIT_OPTIONAL_LOCKS=0",
	"LC_ALL=C",
}

// Git runs git in dir (a repo's work tree, bound read-write) confined, with
// the hardened flags and environment. binds adds other paths git needs (a
// repo to fetch from, read-only). Returns stdout; a failure's error text is
// git's stderr. dir is a path of xbind's own (Cmd): a tile's repository is
// GitIn's.
func Git(ctx context.Context, dir string, binds []sandbox.Bind, args ...string) (string, error) {
	return GitCmd(ctx, Cmd{Dir: dir, Binds: binds}, args...) // bind-ok: the caller's word, checked at each call by TestNoPlainBind
}

// GitRead is Git with dir bound read-only (log, show, diff, rev-parse, …).
func GitRead(ctx context.Context, dir string, args ...string) (string, error) {
	return GitCmd(ctx, Cmd{Dir: dir, ReadOnlyDir: true}, args...) // bind-ok: the caller's word, checked at each call by TestNoPlainBind
}

// GitIn is Git for a repository that is root or lies in it — a tile's
// directory in the workspace root: dir is bound from root without following
// a symlink (Cmd.Root), so git never runs on what a link swapped onto the
// tile's path leads to.
func GitIn(ctx context.Context, root, dir string, binds []sandbox.Bind, args ...string) (string, error) {
	return GitCmd(ctx, Cmd{Root: root, Dir: dir, Binds: binds}, args...)
}

// GitReadIn is GitIn with dir bound read-only.
func GitReadIn(ctx context.Context, root, dir string, args ...string) (string, error) {
	return GitCmd(ctx, Cmd{Root: root, Dir: dir, ReadOnlyDir: true}, args...)
}

// GitCmd runs git with c's binds, network, timeout (Argv is set from args).
func GitCmd(ctx context.Context, c Cmd, args ...string) (string, error) {
	out, err := GitBytes(ctx, c, args...)
	return string(out), err
}

// GitBytes is GitCmd with stdout as the bytes git wrote — no copy into a
// string, for big outputs (a full patch).
func GitBytes(ctx context.Context, c Cmd, args ...string) ([]byte, error) {
	c.Argv = append(append([]string{"git"}, gitFlags...), args...)
	c.Env = append(append([]string(nil), gitEnv...), c.Env...)
	res, err := Run(ctx, c)
	if err != nil {
		if ee, ok := err.(*ExitError); ok && ee.Stderr == "" {
			ee.Stderr = strings.TrimSpace(string(res.Stdout))
		}
		return res.Stdout, err
	}
	return res.Stdout, nil
}
