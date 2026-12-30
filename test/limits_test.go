//go:build integration

package test

import (
	"path/filepath"
	"testing"
	"time"
)

// A vault that opens by itself at start has the servers of the tiles'
// encrypted volumes running before the rest of xbind is up. They sat in the
// cgroup that xbind gives its tiles their limits from, and the kernel gives
// none from a cgroup with processes in it: after every restart no tile had a
// memory or a process limit, and nothing said so. Nothing xbind starts may
// be in that cgroup, whenever it starts it.
func TestLimitsStandWithAVaultOpenedAtStart(t *testing.T) {
	t.Parallel()
	isolationOrSkip(t)
	if !gocryptfsAvailable() {
		t.Skip("no gocryptfs: no tile can have an encrypted volume")
	}
	d := startIsolatedDaemon(t, isoOpts{Env: []string{"XBIN_VAULT_PASSPHRASE=itest-limits-at-start"}})
	releaseMountsAtEnd(t, d)
	a := d.dl()
	const tile = "apps/limited"
	writeDataProbe(t, d.WS, tile, dataProbe{Marker: "m1", Resources: map[string]string{"db": "sqlite"}, Uses: []string{"res:" + tile + "/db"}})
	a.waitAPI(t, tile, "/v", "m1", 3*time.Minute)

	// The restart has the volume from its first moment on.
	if why := pfDelegated(t, d); why != "" {
		t.Skip("no delegated cgroups: " + why)
	}
	base := pfCgroupBase(t, d)
	if base == "" {
		t.Fatal("xbind's cgroup is delegated and holds nothing else, and no tile has a limit")
	}
	if got := pfRead(t, base, "cgroup.procs"); got != "" {
		t.Errorf("processes %q are in the cgroup itself", got)
	}
	a.waitAPI(t, tile, "/v", "m1", 3*time.Minute)
	leaf := pfLeaf(t, a, base, tile, "")
	if got := pfRead(t, leaf, "memory.max"); got != "2147483648" {
		t.Errorf("%s's memory.max is %s, want 2 GiB", filepath.Base(leaf), got)
	}
	if got := pfRead(t, leaf, "pids.max"); got == "max" {
		t.Errorf("%s has no process limit", filepath.Base(leaf))
	}
}
