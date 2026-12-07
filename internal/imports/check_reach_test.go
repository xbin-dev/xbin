package imports_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/xbin-dev/xbin/internal/deployments"
	"github.com/xbin-dev/xbin/internal/gitsrc"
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

// covers the review of 2026-12-07, finding 3 (b) — a check or a fetch
// refused for its host keeps the refusal's marker and host as fields of
// the state (state.check.marker/host, state.fetch.marker/host), which the
// Source section's one click reads — never a host read out of a sentence,
// whose words a far end may have written. They go with the error.
func TestARefusedHostIsRecordedAsFields(t *testing.T) {
	r := newRig(t)
	r.addBranch("apps/a", calURL, deployments.ImportPolicy{Mode: "notify"}, 0)
	r.start()
	_, refusal := gitsrc.New(t.TempDir()).Reach(context.Background(), "https://127.0.0.1/acme/x.git")
	if refusal == nil {
		t.Fatal("premise: 127.0.0.1 is refused")
	}
	r.remote.Fail(calURL, refusal)
	it, _, err := r.check("apps/a", true)
	if err != nil || it.State.Check.Error == "" {
		t.Fatalf("premise: the check is refused: %+v %v", it.State.Check, err)
	}
	raw, _ := json.Marshal(it.State)
	var wire struct {
		Check struct{ Marker, Host string } `json:"check"`
	}
	_ = json.Unmarshal(raw, &wire)
	if wire.Check.Marker != gitsrc.MarkerPrivateHost || wire.Check.Host != "127.0.0.1" {
		t.Errorf("the check's state: %s", raw)
	}
	// any other failure carries neither
	r.remote.Fail(calURL, errors.New("github.com/acme/x can't be reached"))
	d := wssettings.DefaultImports()
	d.AllowHosts = &[]string{"127.0.0.1"} // (a check of its own, not the shared refusal)
	r.set.Set(d)
	it, _, _ = r.check("apps/a", true)
	raw, _ = json.Marshal(it.State)
	if it.State.Check.Error == "" || strings.Contains(string(raw), `"marker"`) || strings.Contains(string(raw), `"host"`) {
		t.Errorf("a failure that isn't a host's: %s", raw)
	}
}
