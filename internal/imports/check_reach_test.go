package imports_test

import (
	"errors"
	"testing"

	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/wssettings"
)

// covers D295 — a check's answer serves the requests of the next 30 s only
// while the hosts imports may reach are what they were when it ran: an
// admin who allows the host after a check was refused for it (the Source
// section's one click, which checks again at once) gets a check of its own,
// not the refusal they just read. Nothing else changes the sharing.
func TestCheckAfterTheHostIsAllowedIsItsOwn(t *testing.T) {
	r := newRig(t)
	r.addBranch("apps/a", calURL, deployments.ImportPolicy{Mode: "notify"}, 0)
	r.start()
	refused := errors.New("example.com (10.0.0.4) is inside this server's own network")
	r.remote.Fail(calURL, refused)
	if it, _, err := r.check("apps/a", true); err != nil || it.State.Check.Error == "" {
		t.Fatalf("premise: the check is refused: %+v %v", it.State.Check, err)
	}
	r.remote.Fail(calURL, nil) // what allowing the host makes of the next run
	// the same hosts: the answer is shared, as before
	if it, _, _ := r.check("apps/a", true); it.State.Check.Error == "" {
		t.Fatalf("a check right after, nothing allowed meanwhile, wasn't the shared answer: %+v", it.State.Check)
	}
	d := wssettings.DefaultImports()
	d.AllowHosts = &[]string{"example.com"}
	r.set.Set(d)
	it, _, err := r.check("apps/a", true)
	if err != nil || it.State.Check.Error != "" {
		t.Errorf("a check after the host was allowed shared the refusal: %+v %v", it.State.Check, err)
	}
}
