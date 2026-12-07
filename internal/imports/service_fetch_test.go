package imports_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/imports"
	"github.com/xbin-dev/xbin/internal/util"
)

// covers D289 D293 — a repository that lists its versions and can't be
// fetched from (it sends more than a tile may be, it stops answering half
// way) doesn't make xbind fetch from it every hour for ever. A failed fetch
// climbs the ladder a failed check climbs — an hour, four more, then the
// tile's own daily instant — for the tile, whatever it publishes meanwhile:
// a new version every hour gets no fetch of its own. The checks go on (they
// are one ls-remote), say why, and a fetch that goes through ends it.
func TestServiceFetchFailuresBackOff(t *testing.T) {
	r := newRig(t)
	r.addBranch("apps/a", calURL, deployments.ImportPolicy{}, 0)
	tooLarge := fmt.Errorf("What %s sends for this version is larger than a tile may be (4 GiB): it can't be imported.%w", calURL, hidden{gitsrc.ErrUnreachable})
	r.remote.FailOp(calURL, "fetch", tooLarge)
	r.remote.Commit(calURL, "main", "c1")
	r.start()
	slot := imports.NextCheck(start, day, "ws-e2e", "apps/a")
	// a new version every hour, for three days
	for at := slot; at.Before(slot.Add(72 * time.Hour)); at = at.Add(time.Hour) {
		r.runUntil(at)
		r.remote.Commit(calURL, "main", fmt.Sprintf("v-%d", at.Unix()))
	}
	r.runUntil(slot.Add(72 * time.Hour))
	var at []string
	for _, c := range r.remote.Calls("fetch") {
		at = append(at, c.At.Sub(slot).String())
	}
	if got, want := strings.Join(at, " "), "0s 1h0m0s 5h0m0s 24h0m0s 48h0m0s 72h0m0s"; got != want {
		t.Fatalf("fetches at %s after the tile's slot\n            want %s", got, want)
	}
	it, _ := r.svc.Item("apps/a")
	f := it.State.Fetch
	if f == nil || f.Failures != 6 || !f.Next.Equal(slot.Add(96*time.Hour)) || !strings.Contains(f.Error, "larger than a tile may be") {
		t.Fatalf("the state's fetch: %+v", f)
	}
	if !strings.Contains(it.State.Check.Error, "larger than a tile may be") || it.State.Check.Failures != 0 {
		t.Errorf("the check says %+v", it.State.Check)
	}
	if n := len(installed(r.plane, true)); n != 0 {
		t.Fatalf("%d installs", n)
	}
	if st := r.remote.Stages(); len(st) != 0 {
		t.Errorf("stages kept after failed fetches: %v", st)
	}

	// a person may still press Update now: it fetches at once, and counts
	if _, _, err := r.update("apps/a", imports.UpdateRequest{By: "user:ana"}); refusal(err) != "unreachable" || !strings.Contains(err.Error(), "tried again") {
		t.Fatalf("a person's update while fetches fail: %v", err)
	}
	if it, _ := r.svc.Item("apps/a"); it.State.Fetch == nil || it.State.Fetch.Failures != 7 {
		t.Fatalf("after a person's failed update: %+v", it.State.Fetch)
	}

	// the repository answers again: the next fetch that is due goes through and ends it
	r.remote.FailOp(calURL, "fetch", nil)
	r.runUntil(slot.Add(97 * time.Hour))
	r.settle()
	it, _ = r.svc.Item("apps/a")
	if it.State.Fetch != nil || it.State.Check.Error != "" || len(installed(r.plane, true)) != 1 {
		t.Fatalf("after a fetch that went through: fetch %+v, check %+v, %d installs", it.State.Fetch, it.State.Check, len(installed(r.plane, true)))
	}
}

// hidden wraps a kind so that errors.Is finds it and the sentence stays the
// whole message.
type hidden struct{ err error }

func (h hidden) Error() string { return "" }
func (h hidden) Unwrap() error { return h.err }

// covers D293 — a version that was fetched and that the checkpoint store
// then refuses (a file larger than a tile may hold) doesn't stay in the
// stage: the stage is removed with the refusal, and the tile backs off as
// after a fetch that failed.
func TestServiceRefusedVersionLeavesNoStage(t *testing.T) {
	r := newRig(t)
	r.addBranch("apps/a", calURL, deployments.ImportPolicy{}, 0)
	r.plane.RefuseInstall("apps/a", &deployments.Error{Status: 409, Msg: "apps/a: big.bin is 300 MiB, and a file in a checkpoint may be 256 MiB"})
	r.remote.Commit(calURL, "main", "c1")
	r.start()
	slot := imports.NextCheck(start, day, "ws-e2e", "apps/a")
	r.runUntil(slot.Add(time.Minute))
	it, _ := r.svc.Item("apps/a")
	if it.State.Failed == nil || !strings.Contains(it.State.Failed.Error, "256 MiB") {
		t.Fatalf("the refused version: %+v", it.State.Failed)
	}
	if st := r.remote.Stages(); len(st) != 0 {
		t.Errorf("the stage of a version the store refused was kept: %v (key %s)", st, util.TileKey("apps/a"))
	}
	if f := it.State.Fetch; f == nil || f.Failures != 1 || !f.Next.Equal(slot.Add(time.Hour)) {
		t.Errorf("the state's fetch after a refused version: %+v", f)
	}
	if !errors.Is(error(hidden{gitsrc.ErrUnreachable}), gitsrc.ErrUnreachable) {
		t.Fatal("the test's own wrapper")
	}
}
