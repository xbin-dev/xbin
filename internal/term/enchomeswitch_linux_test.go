//go:build linux && integration

// Run with: go test -tags=integration -run '^TestEncHomeSwitch' ./internal/term/

package term

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/homestore"
)

// A person whose home is plaintext gets a NEW, empty encrypted home at
// their first session (D262). From then on their previous home is never
// bound, nor seen: not by a session on their own tile, not by one on a
// tile they have not trusted (its fresh home is in the volume). It is
// never written or removed by xbind — through sessions, the note, a seal,
// a tile home forgotten, the switch off and on again. With the operator's
// switch off their sessions use it again and the volume is not mounted.
func TestEncHomeSwitchLive(t *testing.T) {
	x := newEncLive(t)
	stamp := strconv.FormatInt(time.Now().UnixNano(), 36)
	canary := "PREV-" + stamp
	home := x.canaryHome(t, "alice") // a plaintext home, from before
	if err := os.WriteFile(filepath.Join(home, "prev-canary"), []byte(canary+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	was := treeHash(t, home)
	untouched := func(when string) {
		t.Helper()
		if got := treeHash(t, home); got != was {
			t.Fatalf("%s: alice's previous home changed:\n%s\nwas:\n%s", when, got, was)
		}
	}
	look := readsHome(x.root, "alice") + "; " + seesAll(canary, "prev-canary") + "; echo DONE-''OK"

	// (1) her own tile: the first session makes the new home, says so once,
	// and nothing of the previous one is bound or visible
	first := x.once(t, "alice", "apps/alice", look)
	if !strings.Contains(first, "DONE-OK") || !strings.Contains(first, "Your home is new, and encrypted") || !strings.Contains(first, "SSH keys") {
		t.Fatalf("alice's first session:\n%s", first)
	}
	sees := func(when, out string) {
		t.Helper()
		if hits := canaryHits(out); hits != "" {
			t.Fatalf("%s: the previous home's canary is in the session's tree:\n%s", when, hits)
		}
		for _, secret := range []string{"CANARY-alice", "KEY-OF-alice", "alice-REAL"} {
			if strings.Contains(out, secret) {
				t.Fatalf("%s: the session read %q of the previous home:\n%s", when, secret, out)
			}
		}
		if l := realHomeMounted(out, home); l != "" {
			t.Fatalf("%s: the previous home is a mount root in the session: %s", when, l)
		}
	}
	sees("her first session", first)
	acct := x.account("alice")
	if st, err := x.store.StateOf(acct); err != nil || st != homestore.StateEncrypted {
		t.Fatalf("alice's state: %s %v", st, err)
	}
	again := x.once(t, "alice", "apps/alice", look)
	sees("her next session", again)
	if strings.Contains(again, "Your home is new") {
		t.Fatal("the new home's note was said twice")
	}
	untouched("after her own sessions")

	// (2) a tile she has not trusted: its fresh home is in the volume, and
	// the previous home is nowhere in it
	tile := x.once(t, "alice", "apps/bob", "echo TILE-''MARK > ~/tile-mark; "+look)
	if !strings.Contains(tile, "This session has a fresh home for apps/bob") {
		t.Fatalf("the tile session:\n%s", tile)
	}
	sees("a session on bob's tile", tile)
	untouched("after a tile session")
	if _, _, err := x.m.ForgetHomeCopy("alice", x.tileID(t, "alice", "apps/bob"), "a test's forget"); err != nil {
		t.Fatalf("forget the tile home: %v", err)
	}
	untouched("after a tile home was forgotten")

	// a seal, and an unseal
	x.seal(true)
	if _, _, err := x.store.Seal("sealed"); err != nil {
		t.Fatal(err)
	}
	x.seal(false)
	untouched("after a seal")

	// (3) switched off: her sessions use the previous home again; the
	// volume is not mounted (no hold of it)
	x.mu.Lock()
	x.off = true
	x.mu.Unlock()
	lt := x.mustOpen(t, "alice", "apps/alice")
	out, ended := lt.run("cat ~/prev-canary; echo OFF-''DONE")
	if ended || !strings.Contains(out, canary) || !strings.Contains(out, "OFF-DONE") {
		t.Fatalf("switched off, alice's session (her previous home):\n%s", lt.out.String())
	}
	if n := x.store.Open(acct); n != 0 {
		t.Fatalf("switched off, alice's volume has %d lease(s): it was mounted", n)
	}
	for _, m := range hostMounts(x.root) {
		if strings.Contains(m, acct.ID+"."+acct.Instance) {
			t.Fatalf("switched off, the volume is mounted: %s", m)
		}
	}
	lt.exit(x.m)
	x.idle(t, "alice")
	was = treeHash(t, home) // (a session of hers ran in it, which is hers to change)

	// on again: the volume, as she left it; the previous home untouched
	x.mu.Lock()
	x.off = false
	x.mu.Unlock()
	if out := x.once(t, "alice", "apps/alice", "ls ~; "+seesAll(canary, "prev-canary")); canaryHits(out) != "" || strings.Contains(out, "Your home is new") {
		t.Fatalf("on again:\n%s", out)
	}
	untouched("after on again")
}
