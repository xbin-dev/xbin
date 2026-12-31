//go:build linux && integration

// Run with: go test -tags=integration ./internal/gitsrc/ -run TestIsolated
// Needs user namespaces and an unpacked rootfs with git (XBIN_TEST_ROOTFS,
// or the repo's .rootfs from `make rootfs`); skips otherwise. The rootfs's
// git is not the host's: the carrier commit must not depend on which.
package gitsrc

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/xbin-dev/xbin/internal/confine"
	"github.com/xbin-dev/xbin/internal/gitsrc/gittest"
	"github.com/xbin-dev/xbin/internal/sandbox"
)

// TestMain doubles as the sandbox's re-exec init.
func TestMain(m *testing.M) {
	if len(os.Args) > 2 && os.Args[1] == sandbox.InitArg {
		sandbox.RunInit(os.Args[2])
	}
	os.Exit(m.Run())
}

// TestIsolated runs the remote operations with confinement on — every git
// run in a sandbox over the rootfs, on the host's network — as xbind does
// with --isolate. Not parallel: confinement is global, and the direct
// tests (parallel) start only once this one, its cleanup included, is
// done.
func TestIsolated(t *testing.T) {
	fs := os.Getenv("XBIN_TEST_ROOTFS")
	if fs == "" {
		fs, _ = filepath.Abs("../../.rootfs")
	}
	if _, err := os.Stat(filepath.Join(fs, "usr", "bin", "git")); err != nil || !sandbox.Available() {
		t.Skip("no rootfs with git, or no user namespaces")
	}
	// a carrier the host's git made, before confinement is on
	r0, srv := newRemote(t, gittest.Options{})
	tr := newTileRepo(t, srv, "acme/tiles")
	s := src(tr.URL, "tiles/cal", branch("main"))
	direct, err := r0.Fetch(ctx(t), stage(t, r0, key1), s, tr.c3)
	if err != nil {
		t.Fatal(err)
	}

	confine.Configure(fs)
	isolatedTest = true
	t.Cleanup(func() { isolatedTest = false; confine.Configure("") })

	r1 := New(t.TempDir())
	r1.SSHDir = filepath.Join(t.TempDir(), "no-ssh")
	r1.PrivateHosts = func() bool { return true } // the test's server is on this machine
	st := stage(t, r1, key1)
	got, err := r1.Fetch(ctx(t), st, s, tr.c3)
	if err != nil {
		t.Fatal(err)
	}
	if got.Carrier != direct.Carrier || got.Tree != direct.Tree || complete(t, st) != got.Tree {
		t.Errorf("sandboxed %+v\ndirect    %+v", got, direct)
	}
	for _, tc := range []struct {
		name string
		fn   func(*testing.T)
	}{
		{"resolve", TestResolveForms},
		{"probes", TestResolveProbes},
		{"go-style", TestResolveGoStyle},
		{"workspace repository", TestLsRemoteIgnoresTheWorkspaceRepository},
		{"heads", TestHeads},
		{"huge tag list", TestHugeTagList},
		{"fetch folder", TestFetchFolder},
		{"fallbacks", TestFetchFallbacks},
		{"errors", TestFetchErrors},
		{"hostile tree", TestFetchHostileTree},
		{"deterministic", TestCarrierDeterministic},
		{"incremental", TestFetchIncremental},
		{"notes", TestFetchNotes},
		{"read and list", TestReadFileAndList},
		{"publishes", TestPublishes},
		{"history after a whole fetch", TestHistoryAfterAWholeFetch}, // the image's git
		{"serialises", TestStageSerialises},
		{"after a crash", TestStageAfterCrash},
		{"remove", TestRemoveStage},
		{"releases", TestResolveReleases},
		{"pinned commits", TestPinCommitMustBePublished},
		{"pinned commits, no commit by id", TestPinCommitNoByID},
		{"cut off", TestFetchCutOffLeavesNothing},
		{"a dead holder's leftovers", TestStageLeftoversOfADeadHolder},
		{"budget", TestFetchBudget},
		{"the remote's words", TestFetchFallbackIsNotTheRemotesChoice},
		{"a host that serves files", TestFetchRefusesAHostThatServesFiles},
		// sign-ins (D296): the key directory bound into the sandbox, the
		// image's ssh and git
		{"token sign-in", TestTokenSignInNeverLeaks},
		{"token stays with its host", TestTokenSignInStaysWithItsHost},
		{"ssh key sign-in", TestSSHKeySignInRSA},
		{"ssh host key changed", TestSSHHostKeyChanged},
		{"ssh host key asked for first", TestSSHHostKeyAskedForFirst},
		{"ssh key left nowhere", TestSSHKeyLeftNowhere},
		// the review of 2026-12-07: the image's git, curl and ssh dial what
		// the rule judged — an address it can't read, or a numeric spelling,
		// reaches nothing; a run is pinned to the addresses checked
		{"an address xbind can't read", TestNothingIsDialedThroughAnAddressItCantRead},
		{"numeric spellings", TestNumericSpellingsReachNothing},
		{"pinned http run", TestPinnedRunDialsTheCheckedAddress},
		{"pinned ssh run", TestSSHSignInRunDialsTheCheckedAddress},
	} {
		t.Run(tc.name, tc.fn)
	}
}
