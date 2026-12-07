package imports_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/gitsrc"
	"github.com/xbin-dev/xbin/internal/imports"
)

// The review of 2026-12-07, finding 3: xbind follows a redirect to look,
// never to install unseen, and a record never keeps an address that
// redirects.

const (
	movedURL  = "https://example.com/acme/calendar" // where calURL's repository answers once renamed
	movedSpec = "example.com/acme/calendar"
)

func (r *rig) follow(tile, to string) (imports.Item, error) {
	r.settle()
	return r.svc.FollowMoved(r.ctx(), tile, "user:ana", to)
}

func (r *rig) stay(tile string) (imports.Item, error) {
	r.settle()
	return r.svc.StayMoved(r.ctx(), tile, "user:ana")
}

func (r *rig) pushes(tile, kind string) int {
	n := 0
	for _, p := range r.note.Pushes(tile) {
		if p.Kind == kind {
			n++
		}
	}
	return n
}

// A repository renamed mid-life: the daily check finds the redirect and
// installs nothing — the version published at the new address never enters
// seen, its wait never starts — the managers are told once, and a person's
// Update now is refused. Follow it there rewrites the record (the old spec
// kept in movedFrom), checks at once and the next version installs; a roll
// back to a version the tile ran before the move works.
func TestServiceMovedMidLifeInstallsNothing(t *testing.T) {
	r := newRig(t)
	vs := r.addBranch("apps/a", calURL, atOnce, 0)
	r.start()
	r.remote.Rename(calURL, movedURL)
	c1 := r.remote.Commit(movedURL, "main", "c1") // published after the rename

	it, deploy, err := r.check("apps/a", true)
	m := it.State.Moved
	if err != nil || deploy != 0 || m == nil || m.To != movedSpec || m.URL != movedURL || m.Again || it.Next != nil || len(it.State.Seen) != 0 ||
		it.Import.URL != calURL || it.State.Check.Error != "" || it.State.Check.Failures != 0 {
		t.Fatalf("the check: %+v %+v %v", it, m, err)
	}
	if a, ok := r.note.AlertOf("apps/a"); !ok || a.Kind != imports.AlertMoved ||
		!strings.Contains(a.Message, "The repository moved: example.com/acme/cal answers at example.com/acme/calendar now. Updates wait until you follow it there.") {
		t.Errorf("the alert: %+v %v", a, ok)
	}
	// days of checks: nothing installs, nothing more is pushed
	r.advance(72 * time.Hour)
	if n := len(r.plane.Installs("apps/a")); n != 0 {
		t.Fatalf("%d installs from an address that redirects", n)
	}
	if n := r.pushes("apps/a", "tile."+imports.AlertMoved); n != 1 {
		t.Errorf("%d pushes of the move", n)
	}
	if got, _ := r.svc.Item("apps/a"); got.State.Moved == nil || len(got.State.Seen) != 0 || !got.State.Moved.Since.Equal(m.Since) {
		t.Errorf("after the daily checks: %+v", got.State)
	}
	if _, _, err := r.update("apps/a", imports.UpdateRequest{By: "user:ana"}); refusal(err) != "repository-moved" {
		t.Errorf("Update now: %v", err)
	}
	if _, _, err := r.settings("apps/a", nil, &gitsrc.Follow{Kind: gitsrc.FollowBranch, Name: "dev"}); refusal(err) != "repository-moved" {
		t.Errorf("a changed follow: %v", err)
	}
	for _, c := range r.remote.Calls("") {
		if c.URL == movedURL {
			t.Errorf("a call at the new address before anyone followed it: %+v", c)
		}
	}

	// Follow it there, naming another address: refused, naming where it is
	if _, err := r.follow("apps/a", "example.com/acme/other"); refusal(err) != "moved" || !strings.Contains(err.Error(), "answers at "+movedSpec+" now, not example.com/acme/other") {
		t.Errorf("a stale follow: %v", err)
	}
	var ae *imports.ActError
	if _, err := r.follow("apps/a", "example.com/acme/other"); !errors.As(err, &ae) || ae.To != movedSpec {
		t.Errorf("the refusal names where it answers: %+v", ae)
	}
	it, err = r.follow("apps/a", movedSpec)
	if err != nil || it.Import.URL != movedURL || it.Import.Spec != movedSpec || len(it.Import.MovedFrom) != 1 || it.Import.MovedFrom[0] != "example.com/acme/cal" ||
		it.State.Moved != nil || it.Import.Follow.Name != "main" || it.Import.Policy != atOnce {
		t.Fatalf("followed: %+v %v", it, err)
	}
	r.settle()
	if in := installed(r.plane, true); len(in) != 1 || in[0].Version.Commit != c1.Commit || in[0].Opts.By != imports.By {
		t.Fatalf("after following it there: %+v", in)
	}
	if _, ok := r.note.AlertOf("apps/a"); ok {
		t.Errorf("the alert stays")
	}
	// a roll back to the version it ran before the move
	if _, _, err := r.update("apps/a", imports.UpdateRequest{To: vs[0].Commit, By: "user:ana", Reviewed: true}); err != nil {
		t.Fatalf("roll back: %v", err)
	}
	r.settle()
	if in := installed(r.plane, true); len(in) != 2 || in[1].Version.Commit != vs[0].Commit {
		t.Errorf("the roll back: %+v", in)
	}
}

// The old address answers by itself again while the move was never
// followed: someone may hold that name now. It stays held with its own
// sentence — what the old name publishes now is never installed — and is
// told once more. Stay with it clears the move: updates resume from what it
// publishes now, their waits starting now.
func TestServiceMovedOldNameAnswersAgain(t *testing.T) {
	r := newRig(t)
	r.addBranch("apps/a", calURL, atOnce, 0)
	r.start()
	r.remote.Rename(calURL, movedURL)
	if it, _, err := r.check("apps/a", true); err != nil || it.State.Moved == nil {
		t.Fatalf("%+v %v", it, err)
	}
	r.advance(24 * time.Hour)
	r.remote.Take(calURL)
	squat := r.remote.Commit(calURL, "main", "squatter")
	r.advance(24 * time.Hour)
	it, _ := r.svc.Item("apps/a")
	if m := it.State.Moved; m == nil || !m.Again || m.To != movedSpec || len(it.State.Seen) != 0 {
		t.Fatalf("the old name answers again: %+v", it.State)
	}
	if n := len(r.plane.Installs("apps/a")); n != 0 {
		t.Fatalf("the squatter's version installed (%d)", n)
	}
	a, _ := r.note.AlertOf("apps/a")
	if !strings.Contains(a.Message, "example.com/acme/cal redirected to example.com/acme/calendar since ") ||
		!strings.Contains(a.Message, "and now answers by itself again: someone else may hold that name now. Look at the repository before updates resume.") {
		t.Errorf("the alert: %q", a.Message)
	}
	if r.pushes("apps/a", "tile."+imports.AlertMoved) != 2 {
		t.Errorf("pushes: %+v", r.note.Pushes("apps/a"))
	}
	r.advance(48 * time.Hour)
	if r.pushes("apps/a", "tile."+imports.AlertMoved) != 2 || len(r.plane.Installs("apps/a")) != 0 {
		t.Errorf("held: %+v", r.note.Pushes("apps/a"))
	}
	it, err := r.stay("apps/a")
	if err != nil || it.State.Moved != nil || it.Import.URL != calURL {
		t.Fatalf("stay: %+v %v", it, err)
	}
	r.settle()
	if in := installed(r.plane, true); len(in) != 1 || in[0].Version.Commit != squat.Commit {
		t.Errorf("after staying, the old name's version installs by the policy: %+v", in)
	}
}

// Follow <new> where the old name answers by itself again: the manager
// follows the address the move led to, though no chain leads there now.
func TestServiceMovedFollowAfterTheOldNameAnswers(t *testing.T) {
	r2 := newRig(t)
	r2.addBranch("apps/a", calURL, atOnce, 0)
	r2.start()
	r2.remote.Rename(calURL, movedURL)
	r2.check("apps/a", true)
	r2.remote.Take(calURL)
	r2.remote.Commit(calURL, "main", "squatter")
	c1 := r2.remote.Commit(movedURL, "main", "c1")
	r2.advance(24 * time.Hour) // the daily check
	if it, _ := r2.svc.Item("apps/a"); it.State.Moved == nil || !it.State.Moved.Again {
		t.Fatalf("%+v", it.State)
	}
	it, err := r2.follow("apps/a", movedSpec)
	if err != nil || it.Import.URL != movedURL || it.State.Moved != nil {
		t.Fatalf("follow: %+v %v", it, err)
	}
	r2.settle()
	if in := installed(r2.plane, true); len(in) != 1 || in[0].Version.Commit != c1.Commit {
		t.Errorf("%+v", in)
	}
	// staying with an address that still redirects is refused
	r3 := newRig(t)
	r3.addBranch("apps/a", calURL, atOnce, 0)
	r3.start()
	r3.remote.Rename(calURL, movedURL)
	r3.check("apps/a", true)
	if _, err := r3.stay("apps/a"); refusal(err) != "moved" {
		t.Errorf("stay while it redirects: %v", err)
	}
	if _, err := r3.svc.StayMoved(r3.ctx(), "apps/b", "user:ana"); refusal(err) != "not-imported" {
		t.Errorf("%v", err)
	}
	r4 := newRig(t)
	r4.addBranch("apps/a", calURL, atOnce, 0)
	r4.start()
	if _, err := r4.follow("apps/a", movedSpec); refusal(err) != "not-moved" {
		t.Errorf("follow what didn't move: %v", err)
	}
	if _, err := r4.stay("apps/a"); refusal(err) != "not-moved" {
		t.Errorf("stay with what didn't move: %v", err)
	}
}

// A pinned import (checked only by a person), one in mode notify and a
// held one: the move holds each, is told, and following it keeps what it
// follows, its policy and its hold.
func TestServiceMovedPinnedNotifyHeld(t *testing.T) {
	r := newRig(t)
	vs := r.addBranch("apps/a", calURL, atOnce, 1)
	r.plane.Add("apps/pin", deployments.ImportRecord{Source: source(calURL, gitsrc.Follow{Kind: gitsrc.FollowPin, Name: vs[0].Commit}),
		Current: deployments.ImportVersion{Version: vs[0]}})
	r.plane.Add("apps/n", deployments.ImportRecord{Source: source(calURL, gitsrc.Follow{Kind: gitsrc.FollowBranch, Name: "main"}),
		Policy: deployments.ImportPolicy{Mode: deployments.ImportNotify}, Current: deployments.ImportVersion{Version: vs[0]}})
	r.start()
	if _, err := r.svc.Hold(r.ctx(), "apps/a", "user:ana", "testing"); err != nil {
		t.Fatal(err)
	}
	r.remote.Rename(calURL, movedURL)
	for _, tile := range []string{"apps/a", "apps/pin", "apps/n"} {
		it, _, err := r.check(tile, true)
		if err != nil || it.State.Moved == nil || it.State.Moved.To != movedSpec {
			t.Errorf("%s: %+v %v", tile, it.State, err)
		}
		if a, ok := r.note.AlertOf(tile); !ok || a.Kind != imports.AlertMoved {
			t.Errorf("%s: alert %+v", tile, a)
		}
	}
	if n := len(r.plane.Installs("")); n != 0 {
		t.Fatalf("%d installs", n)
	}
	if _, _, err := r.update("apps/pin", imports.UpdateRequest{By: "user:ana"}); refusal(err) != "repository-moved" {
		t.Errorf("a pin's update: %v", err)
	}
	for _, tile := range []string{"apps/a", "apps/pin", "apps/n"} {
		it, err := r.follow(tile, movedSpec)
		if err != nil || it.Import.URL != movedURL || it.State.Moved != nil {
			t.Fatalf("%s: %+v %v", tile, it, err)
		}
	}
	r.settle()
	if rec, _ := r.plane.Record("apps/a"); rec.Hold == nil || rec.Hold.Why != "testing" {
		t.Errorf("the hold: %+v", rec.Hold)
	}
	if rec, _ := r.plane.Record("apps/pin"); rec.Follow.Kind != gitsrc.FollowPin || rec.Follow.Name != vs[0].Commit {
		t.Errorf("the pin: %+v", rec.Follow)
	}
	if n := len(r.plane.Installs("")); n != 0 {
		t.Errorf("%d installs (held, pinned, notify)", n)
	}
	if a, ok := r.note.AlertOf("apps/n"); !ok || a.Kind != imports.AlertUpdate {
		t.Errorf("notify, once followed: %+v", a)
	}
}

// An act that meets the move first (an Update before any check found it):
// nothing installs, and the move is recorded.
func TestServiceMovedFoundByAnAct(t *testing.T) {
	r := newRig(t)
	vs := r.addBranch("apps/a", calURL, deployments.ImportPolicy{Mode: deployments.ImportNotify}, 1)
	r.start()
	r.check("apps/a", true) // vs[1] seen
	r.remote.Rename(calURL, movedURL)
	if _, _, err := r.update("apps/a", imports.UpdateRequest{To: vs[1].Commit, By: "user:ana", Reviewed: true}); refusal(err) != "repository-moved" {
		t.Fatalf("%v", err)
	}
	if it, _ := r.svc.Item("apps/a"); it.State.Moved == nil || it.State.Moved.URL != movedURL {
		t.Errorf("%+v", it.State)
	}
	if n := len(r.plane.Installs("")); n != 0 {
		t.Errorf("%d installs", n)
	}
	// a look (an agent's check) says it too, recording nothing
	r2 := newRig(t)
	r2.addBranch("apps/a", calURL, atOnce, 0)
	r2.start()
	r2.remote.Rename(calURL, movedURL)
	if it, _, err := r2.check("apps/a", false); err != nil || it.State.Moved == nil || it.State.Moved.To != movedSpec {
		t.Errorf("a look: %+v %v", it.State, err)
	}
	if it, _ := r2.svc.Item("apps/a"); it.State.Moved != nil {
		t.Errorf("a look recorded the move")
	}
}
