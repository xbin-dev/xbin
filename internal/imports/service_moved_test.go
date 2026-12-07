package imports_test

import (
	"testing"

	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/imports"
)

// D297 — a repository that moved: the check that went through says where it
// answers now (the item's movedTo), the record keeps the address typed, and
// a check after the move is undone says nothing.
func TestServiceMovedTo(t *testing.T) {
	r := newRig(t)
	r.addBranch("apps/a", calURL, deployments.ImportPolicy{}, 1)
	r.start()
	r.remote.Move(calURL, "https://example.com/acme/calendar")
	it, _, err := r.check("apps/a", false)
	if err != nil || it.MovedTo != "https://example.com/acme/calendar" || it.Import.Source.URL != calURL {
		t.Fatalf("a look: %+v %v", it, err)
	}
	it, _, err = r.check("apps/a", true)
	if err != nil || it.MovedTo != "https://example.com/acme/calendar" || it.State.MovedTo != it.MovedTo {
		t.Fatalf("a check: %+v %v", it, err)
	}
	if got, _ := r.svc.Item("apps/a"); got.MovedTo != "https://example.com/acme/calendar" {
		t.Fatalf("kept: %+v", got)
	}
	r.remote.Move(calURL, "")
	r.clk.Advance(imports.ShareFor)
	if it, _, err = r.check("apps/a", true); err != nil || it.MovedTo != "" {
		t.Fatalf("after the move was undone: %+v %v", it.MovedTo, err)
	}
}
