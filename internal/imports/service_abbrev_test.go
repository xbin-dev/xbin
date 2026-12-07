package imports_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/imports"
	"github.com/xbin-dev/xbin/internal/imports/importstest"
)

// twins are two commit names of calURL whose ids start with the same seven
// digits: what whoever writes to a repository can make at will (seven hex
// digits are 28 bits).
func twins(t *testing.T) (a, b string) {
	t.Helper()
	seen := map[string]string{}
	for i := 0; i < 2_000_000; i++ {
		name := fmt.Sprintf("twin%d", i)
		p := importstest.ID(calURL + "\x00" + name)[:7]
		if other, ok := seen[p]; ok {
			return other, name
		}
		seen[p] = name
	}
	t.Fatal("no two commit ids start alike")
	return "", ""
}

// covers D289 D293 — a version is named by its whole commit id, a version
// tag, or the first digits of its id while they name one version: an
// abbreviation that names two of the versions an act could mean is refused,
// for an update, a roll back and a fetch alike, instead of being read as the
// newer one — the one a person did not look at.
func TestUpdateAbbreviationNamingTwoVersions(t *testing.T) {
	r := newRig(t)
	r.addBranch("apps/a", calURL, deployments.ImportPolicy{Mode: "notify"}, 0)
	na, nb := twins(t)
	a := r.remote.Commit(calURL, "main", na)
	r.start()
	if _, _, err := r.check("apps/a", true); err != nil {
		t.Fatal(err)
	}
	b := r.remote.Commit(calURL, "main", nb)
	r.advance(imports.ShareFor)
	if it, _, err := r.check("apps/a", true); err != nil || len(it.State.Seen) != 2 {
		t.Fatalf("premise: both versions seen: %+v %v", it.State.Seen, err)
	}
	short := a.Commit[:7]
	if b.Commit[:7] != short {
		t.Fatal("premise: the two ids start alike")
	}
	for _, act := range []struct {
		name string
		do   func() error
	}{
		{"fetch", func() error { _, err := r.fetch("apps/a", short); return err }},
		{"update", func() error {
			_, _, err := r.update("apps/a", imports.UpdateRequest{To: short, By: "user:ana"})
			return err
		}},
	} {
		err := act.do()
		if refusal(err) != "unknown-version" || !strings.Contains(err.Error(), "more than one version") || !strings.Contains(err.Error(), "whole commit id") {
			t.Errorf("%s by an abbreviation of two versions: %v", act.name, err)
		}
	}
	if len(r.plane.Installs("apps/a")) != 0 {
		t.Fatalf("an ambiguous name installed: %+v", r.plane.Installs("apps/a"))
	}
	// by its whole id: the one that was looked at
	if _, _, err := r.update("apps/a", imports.UpdateRequest{To: a.Commit, By: "user:ana"}); err != nil {
		t.Fatal(err)
	}
	r.settle()
	if rec, _ := r.plane.Record("apps/a"); rec.Current.Commit != a.Commit {
		t.Fatalf("after the update main runs %s, want %s", rec.Current.Commit, a.Commit)
	}
	// and a roll back: a and its twin both ran
	if _, _, err := r.update("apps/a", imports.UpdateRequest{To: b.Commit, By: "user:ana"}); err != nil {
		t.Fatal(err)
	}
	r.settle()
	c := r.remote.Commit(calURL, "main", "later")
	r.advance(imports.ShareFor)
	if _, _, err := r.update("apps/a", imports.UpdateRequest{To: c.Commit, By: "user:ana"}); err != nil {
		t.Fatal(err)
	}
	r.settle()
	if _, _, err := r.update("apps/a", imports.UpdateRequest{To: short, By: "user:ana"}); refusal(err) != "unknown-version" || !strings.Contains(err.Error(), "more than one version") {
		t.Errorf("a roll back by an abbreviation of two versions it ran: %v", err)
	}
}
