package imports_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/imports"
)

// covers D296 — every run the service makes for a tile is that tile's (its
// sign-in is the tile's, or the workspace's for its address); a sign-in that
// can't be used because the vault is sealed is no failure of the source: no
// check counted as failed, no alert, nothing backs off — state.fetch.error
// says why, xbind looks again within the hour, and installs once the vault
// is open again.
func TestServiceSignInVaultSealed(t *testing.T) {
	t.Run("installs at once", func(t *testing.T) { signInVaultSealed(t, atOnce, 1) })
	// the default policy waits a day (D294): the look that goes through ends
	// the wait for the sign-in though it fetches nothing yet
	t.Run("waits its day", func(t *testing.T) { signInVaultSealed(t, deployments.ImportPolicy{}, 0) })
}

func signInVaultSealed(t *testing.T, pol deployments.ImportPolicy, installs int) {
	r := newRig(t)
	r.addBranch("apps/a", calURL, pol, 0)
	var pq []string
	var mu sync.Mutex
	r.config = func(c *imports.Config) {
		c.PostQuantum = func(_ context.Context, tile, url string) {
			mu.Lock()
			pq = append(pq, tile+" "+url)
			mu.Unlock()
		}
	}
	sealed := fmt.Errorf("the sign-in this import uses for example.com (sg_0123456789ab) is kept in the workspace vault, which is sealed: an admin unseals it (bx vault unseal, or the admin console), and the import is fetched again then%w",
		hidden{fmt.Errorf("%w%w", hidden{gitsrc.ErrUnreachable}, hidden{gitsrc.ErrSignInUnavailable})})
	r.remote.Fail(calURL, sealed)
	r.remote.Commit(calURL, "main", "c1")
	r.start()
	slot := imports.NextCheck(start, day, "ws-e2e", "apps/a")
	r.runUntil(slot.Add(3*day + 30*time.Minute))

	it, _ := r.svc.Item("apps/a")
	if f := it.State.Fetch; f == nil || f.Failures != 0 || !strings.Contains(f.Error, "vault, which is sealed") {
		t.Fatalf("the state's fetch: %+v", f)
	}
	if it.State.Check.Failures != 0 {
		t.Errorf("a sealed vault counted as checks that failed: %+v", it.State.Check)
	}
	if sg := it.State.Check.SignIn; sg == nil || !sg.Unavailable {
		t.Errorf("the check's sign-in word while the vault is sealed: %+v (want unavailable)", sg)
	}
	if a, ok := r.note.AlertOf("apps/a"); ok {
		t.Errorf("an alert for a sealed vault: %+v", a)
	}
	heads := r.remote.Calls("heads")
	if n := len(heads); n < 70 || n > 76 { // hourly for three days, never further apart
		t.Errorf("%d checks in three days while the vault was sealed: it backed off, or ran wild", n)
	}
	for _, c := range r.remote.Calls("") {
		if c.Scope.Tile != "apps/a" {
			t.Errorf("a %s run for apps/a went out as %+v", c.Op, c.Scope)
		}
	}
	mu.Lock()
	if len(pq) != 0 {
		t.Errorf("asked about post-quantum keys after checks that didn't go through: %v", pq)
	}
	mu.Unlock()

	// unsealed: the next look goes through and installs
	r.remote.Fail(calURL, nil)
	r.runUntil(slot.Add(3*day + 2*time.Hour))
	r.settle()
	it, _ = r.svc.Item("apps/a")
	if it.State.Fetch != nil || len(installed(r.plane, true)) != installs {
		t.Fatalf("after the vault opened: fetch %+v, %d installs (want %d)", it.State.Fetch, len(installed(r.plane, true)), installs)
	}
	if it.State.Check.SignIn != nil {
		t.Errorf("a check that went through kept the sign-in word: %+v", it.State.Check.SignIn)
	}
	for _, c := range r.remote.Calls("") {
		if c.Scope.Tile != "apps/a" {
			t.Errorf("a %s run for apps/a went out as %+v", c.Op, c.Scope)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(pq) == 0 || pq[0] != "apps/a "+calURL {
		t.Errorf("the daily check didn't ask about the sign-in's host: %v", pq)
	}
}

// covers D296 — a failed check says, beside its sentence, what a sign-in
// would mend (state.check.signin): one could open the repository, or the
// host refused the one sent (named by its metadata, never a secret); a
// check that goes through drops it.
func TestServiceCheckSaysSignIn(t *testing.T) {
	r := newRig(t)
	r.addBranch("apps/a", calURL, deployments.ImportPolicy{}, 0)
	r.remote.Commit(calURL, "main", "c1")
	need := &gitsrc.NeedsSignIn{Host: "example.com", Prefix: "acme/cal", Kinds: []string{"token"}}
	r.remote.Fail(calURL, &gitsrc.Error{Kind: gitsrc.ErrUnreachable, Msg: "https://example.com/acme/cal can't be read.", NeedsSignIn: need})
	r.start()
	it, _, err := r.svc.Check(context.Background(), "apps/a", true)
	if err != nil {
		t.Fatal(err)
	}
	sg := it.State.Check.SignIn
	if sg == nil || sg.Needs == nil || sg.Needs.Host != "example.com" || sg.Needs.Kinds[0] != "token" || sg.Refused != nil || sg.HostKey || sg.Unavailable {
		t.Fatalf("a check a sign-in would open: %+v", sg)
	}
	ref := &gitsrc.Ref{ID: "sg_0123456789ab", Kind: "token", Scope: "tile", Host: "example.com", Username: "ana"}
	r.remote.Fail(calURL, &gitsrc.Error{Kind: gitsrc.ErrUnreachable, Msg: "example.com refused the token sign-in of ana.", NeedsSignIn: need, SignIn: ref})
	r.clk.Advance(time.Minute) // (past the window a check's answer is shared in)
	it, _, _ = r.svc.Check(context.Background(), "apps/a", true)
	if sg := it.State.Check.SignIn; sg == nil || sg.Refused == nil || *sg.Refused != *ref {
		t.Fatalf("a check whose sign-in the host refused: %+v", sg)
	}
	r.remote.Fail(calURL, nil)
	r.clk.Advance(time.Minute)
	it, _, _ = r.svc.Check(context.Background(), "apps/a", true)
	if it.State.Check.SignIn != nil || it.State.Check.Error != "" {
		t.Fatalf("a check that went through: %+v", it.State.Check)
	}
}

// covers D296 — a sign-in made, replaced or removed ends the sharing of the
// last check: a person who signs in after a check said one was needed, and
// checks again at once, gets a check of their own; without the change the
// answer within the window is shared, as before.
func TestServiceSignInChangedEndsSharing(t *testing.T) {
	r := newRig(t)
	r.addBranch("apps/a", calURL, deployments.ImportPolicy{}, 0)
	r.addBranch("apps/b", calURL+"-b", deployments.ImportPolicy{}, 0)
	r.remote.Commit(calURL, "main", "c1")
	r.remote.Commit(calURL+"-b", "main", "c1")
	r.start()
	heads := func() int { return len(r.remote.Calls("heads")) }
	ctx := context.Background()
	if _, _, err := r.svc.Check(ctx, "apps/a", true); err != nil {
		t.Fatal(err)
	}
	n := heads()
	r.svc.Check(ctx, "apps/a", true)
	if heads() != n {
		t.Fatalf("a check within the window wasn't shared: %d → %d heads", n, heads())
	}
	r.svc.SignInChanged("apps/a")
	r.svc.Check(ctx, "apps/a", true)
	if heads() != n+1 {
		t.Fatalf("after its sign-in changed, a check of its own: %d → %d heads", n, heads())
	}
	// a workspace's sign-in: every tile's sharing ends
	r.svc.Check(ctx, "apps/b", true)
	n = heads()
	r.svc.SignInChanged("")
	r.svc.Check(ctx, "apps/a", true)
	r.svc.Check(ctx, "apps/b", true)
	if heads() != n+2 {
		t.Fatalf("after a workspace's sign-in changed, each tile's check its own: %d → %d heads", n, heads())
	}
}
