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
// once it returned. A fetch, commit, merge or am, and a push in the
// repository it pushes to, starts `git maintenance run --auto`, which takes
// objects/maintenance.lock in the repository and, by default (git 2.47 and
// later), forks into the background and lets the command return while it
// holds it: a test that then listed the repository's files saw the lock in
// one listing and not in the next (TestCreateImportRefusalsLeaveNothing, on
// two busy CPUs), and one that removes the repository races it. Nor does
// what the tests start dump core, as nothing in a confined run does
// (sandbox.Spec.NoCore): a git that aborts is held by the kernel until the
// machine's core handler has done with it, and on a busy one that was once
// the whole two minutes two tests of internal/gitsrc had for a fetch.
//
// Call it from an init in a test file of a package whose tests run git.
// Not for a package with a test that plants a hostile ~/.gitconfig to check
// the product ignores it (internal/confine, internal/checkpoint): there the
// product's own isolation is what the test is about, and a test's own git
// takes NoMaintenanceArgs alone. The repository a git runs in is still
// found from its working directory: run a test's git in a temp directory,
// never this checkout.
//
// A push's receiving git (receive-pack, for a local path too) reads neither
// the pushing git's -c options nor its GIT_CONFIG_* pairs: a repository a
// test pushes into gets NoMaintenance in its own configuration.
package gitenv

import (
	"os"
	"slices"
	"strconv"
	"strings"
)

// Isolate drops every GIT_* variable from the environment and sets
// GIT_CONFIG_GLOBAL=/dev/null, GIT_CONFIG_NOSYSTEM=1, GIT_TERMINAL_PROMPT=0
// and NoMaintenanceEnv, and switches core dumps off.
func Isolate() {
	noCoreDumps()
	for _, e := range os.Environ() {
		if k, _, _ := strings.Cut(e, "="); strings.HasPrefix(k, "GIT_") {
			os.Unsetenv(k)
		}
	}
	os.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	os.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	os.Setenv("GIT_TERMINAL_PROMPT", "0")
	for _, e := range NoMaintenanceEnv() {
		k, v, _ := strings.Cut(e, "=")
		os.Setenv(k, v)
	}
}

// NoMaintenance is the configuration under which a git command leaves
// nothing running once it returned: no automatic maintenance after it, and
// a gc or a maintenance a test itself runs with --auto stays inside the
// call. Key and value pairs, for a repository's own configuration (git
// config <key> <value>: a repository a test pushes into).
func NoMaintenance() [][2]string {
	return slices.Clone(noMaintenance)
}

var noMaintenance = [][2]string{
	{"maintenance.auto", "false"},
	{"maintenance.autoDetach", "false"},
	{"gc.autoDetach", "false"},
}

// NoMaintenanceArgs is NoMaintenance as git's -c options, for one command
// of a test's own in a package that isn't isolated: git <these> fetch ….
// The product's git under test, another process, never sees them.
func NoMaintenanceArgs() []string {
	var out []string
	for _, kv := range noMaintenance {
		out = append(out, "-c", kv[0]+"="+kv[1])
	}
	return out
}

// NoMaintenanceEnv is NoMaintenance as GIT_CONFIG_COUNT and
// GIT_CONFIG_KEY_n/VALUE_n, for a command's environment that holds no such
// pairs of its own (pairs given after these replace them).
func NoMaintenanceEnv() []string {
	out := []string{"GIT_CONFIG_COUNT=" + strconv.Itoa(len(noMaintenance))}
	for i, kv := range noMaintenance {
		out = append(out, "GIT_CONFIG_KEY_"+strconv.Itoa(i)+"="+kv[0], "GIT_CONFIG_VALUE_"+strconv.Itoa(i)+"="+kv[1])
	}
	return out
}
