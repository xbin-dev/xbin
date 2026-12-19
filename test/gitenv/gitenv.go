// Package gitenv keeps the git a test binary runs off the developer's
// configuration.
//
// A test's own git — a helper's init, commit or merge in a temp repository
// — inherits the test process's environment, so it read ~/.gitconfig and
// /etc/gitconfig: a commit.gpgsign or core.hooksPath of the developer's
// failed its commits (a global pre-commit hook ran in every test repo), an
// init.defaultBranch changed the branch it made, and a GIT_DIR or
// GIT_INDEX_FILE left by a git hook that ran the tests would point every
// git at the developer's repository instead. On CI none of that is there,
// so nothing caught it.
//
// Isolate gives the process what xbind's confined git has (internal/confine
// gitEnv, gitFlags): no GIT_* variable of the caller's, no global or system
// configuration, no prompt — and nothing of a git command still running
// once it returned. A fetch, commit or merge starts `git maintenance run
// --auto`, which takes objects/maintenance.lock in the repository and, by
// default, forks into the background and lets the command return while it
// holds it: a test that then listed the repository's files saw the lock in
// one listing and not in the next (TestCreateImportRefusalsLeaveNothing, on
// two busy CPUs), and one that removes the repository races it.
//
// Call it from an init in a test file of a package whose tests run git.
// Not for a package with a test that plants a hostile ~/.gitconfig to check
// the product ignores it (internal/confine, internal/checkpoint): there the
// product's own isolation is what the test is about. The repository a git
// runs in is still found from its working directory: run a test's git in a
// temp directory, never this checkout.
package gitenv

import (
	"os"
	"strconv"
	"strings"
)

// Isolate drops every GIT_* variable from the environment and sets
// GIT_CONFIG_GLOBAL=/dev/null, GIT_CONFIG_NOSYSTEM=1, GIT_TERMINAL_PROMPT=0,
// and noMaintenance as GIT_CONFIG_COUNT and GIT_CONFIG_KEY_n/VALUE_n (a
// test's own pairs, given after these in a command's Env, replace them).
func Isolate() {
	for _, e := range os.Environ() {
		if k, _, _ := strings.Cut(e, "="); strings.HasPrefix(k, "GIT_") {
			os.Unsetenv(k)
		}
	}
	os.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	os.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	os.Setenv("GIT_TERMINAL_PROMPT", "0")
	for i, kv := range noMaintenance {
		os.Setenv("GIT_CONFIG_KEY_"+strconv.Itoa(i), kv[0])
		os.Setenv("GIT_CONFIG_VALUE_"+strconv.Itoa(i), kv[1])
	}
	os.Setenv("GIT_CONFIG_COUNT", strconv.Itoa(len(noMaintenance)))
}

// noMaintenance: no automatic maintenance after a command, and a gc or a
// maintenance a test itself runs with --auto stays inside the call.
var noMaintenance = [][2]string{
	{"maintenance.auto", "false"},
	{"maintenance.autoDetach", "false"},
	{"gc.autoDetach", "false"},
}
